package task

// 文件职责：维护独立任务表、冲突继续和旧任务迁移。
// 使用：安装工作流登记任务，前端查询进度，启动恢复中断状态。
// 边界：只访问任务表，调用方负责文件归属判断以及稳定安装事务。

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	state "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Intent 职责：保留重建任务计划所需信息；使用：开始安装、暂停冲突、恢复及迁移；边界：调用方必须重新核实根目录和每条文件证据。
type Intent struct {
	// Pack 职责：保存本次请求的目标包；使用：重建计划；边界：具体文件仍由安装流程解析和校验。
	Pack api.RemoteModPackageDTO `json:"pack"`
	// PreviousKey 职责：指向待替换的稳定包；使用：继续原更新；边界：普通安装可为空。
	PreviousKey string `json:"previousKey,omitempty"`
	// ForceRootReinstall 职责：保留重装主包的选择；使用：重建计划；边界：不强制重装共享依赖。
	ForceRootReinstall bool `json:"forceRootReinstall,omitempty"`
	// ConfirmedFiles 职责：保存用户实际看到的冲突证据；使用：逐文件复核已有决策；边界：任何证据变化都需要重新确认。
	ConfirmedFiles []contract.InstallConflictDTO `json:"confirmedFiles,omitempty"`
	// Decisions 职责：保存已确认文件的处理选择；使用：继续安装；边界：只有匹配 ConfirmedFiles 的证据才能复用。
	Decisions []contract.InstallConflictDecisionDTO `json:"decisions,omitempty"`
	// Conflict 职责：保存当前等待决定的文件冲突；使用：继续冲突和失败读取；边界：正常运行时为空。
	Conflict *contract.InstallConflictDTO `json:"conflict,omitempty"`
	// Root 职责：记录任务规划时的目标根；使用：继续前检查目标是否仍有效；边界：历史记录可能缺少该值。
	Root string `json:"root,omitempty"`
}

// ConflictError 职责：标记已持久化并等待用户处理的冲突；使用：服务用 errors.As 区分普通失败；边界：对外文案来自冲突 DTO。
type ConflictError struct {
	// Conflict 职责：携带实际待决证据；使用：错误分流和结果投影；边界：不授权后续直接覆盖。
	Conflict contract.InstallConflictDTO
}

// Error 职责：返回冲突说明；使用：Wails 错误展示；边界：与保存的 DTO 文案一致。
func (err *ConflictError) Error() string { return err.Conflict.Message }

// Start 职责：登记 running 并替换本 key 旧任务；使用：持有 Run 且准备开始实际工作时；边界：需要非事务 DB，失败不会覆盖稳定安装记录。
func (run *Run) Start(db *gorm.DB, intent Intent) error {
	if db == nil || strings.TrimSpace(intent.Pack.Key) != run.key {
		return errors.New("任务数据库或安装包标识无效")
	}
	intent.Pack.Key = run.key
	intent.Conflict = nil
	rootKey, err := validateIntent(intent)
	if err != nil {
		return err
	}
	intentJSON, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	coordinator.Lock()
	if coordinator.active != run || run.terminal || run.sealed || run.starting || run.db != nil {
		coordinator.Unlock()
		return errInactive
	}
	if run.ctx.Err() != nil {
		coordinator.Unlock()
		return fileops.ErrInstallCancelled
	}
	run.starting = true
	snapshot := makeSnapshot(run.key, "prepare", "准备安装", state.StateRunning, 1)
	if latest := coordinator.latest; latest != nil && latest.State == string(state.StateRunning) {
		snapshot = *latest
	}
	revision := run.revision
	coordinator.Unlock()

	snapshotJSON, err := json.Marshal(snapshot)
	if err == nil {
		row := installed.ModInstallTask{PackageKey: run.key, RunID: run.id, RootKey: rootKey, State: snapshot.State, Revision: revision,
			Intent: datatypes.JSON(intentJSON), Snapshot: datatypes.JSON(snapshotJSON)}
		err = db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "package_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"run_id", "root_key", "state", "revision", "intent", "snapshot"})}).Create(&row).Error
	}
	coordinator.Lock()
	run.starting = false
	if err != nil {
		coordinator.Unlock()
		return fmt.Errorf("保存模组任务失败: %w", err)
	}
	run.db, run.rootKey = db, rootKey
	coordinator.generation++
	if coordinator.active != run || run.terminal || run.revision != revision {
		coordinator.Unlock()
		return nil
	}
	ticket := run.stageLocked(snapshot, true)
	coordinator.Unlock()
	run.emit(ticket, snapshot)
	return nil
}

// updateRun 职责：按当前执行身份和顺序更新任务；使用：节流后写进度、暂停或失败；边界：旧回调、已删除任务和旧阶段均无法重建记录。
func updateRun(db *gorm.DB, runID string, revision uint64, snapshot contract.InstallProgressSnapshot, intent *Intent) (bool, error) {
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil {
		return false, err
	}
	values := map[string]any{"snapshot": datatypes.JSON(snapshotJSON), "revision": revision, "state": snapshot.State}
	if intent != nil {
		raw, err := json.Marshal(intent)
		if err != nil {
			return false, err
		}
		values["intent"] = datatypes.JSON(raw)
	}
	result := db.Model(&installed.ModInstallTask{}).
		Where("package_key = ? AND run_id = ? AND state = ? AND revision < ?", snapshot.PackageKey, runID, state.StateRunning, revision).
		Updates(values)
	return result.RowsAffected == 1, result.Error
}

// Forget 职责：删除指定包的未完成状态；使用：与安装或卸载记录一起提交的事务；边界：空列表不执行删除，回滚时保留任务。
func Forget(tx *gorm.DB, keys ...string) error {
	valid := make([]string, 0, len(keys))
	for _, key := range keys {
		if key = strings.TrimSpace(key); key != "" {
			valid = append(valid, key)
		}
	}
	for chunk := range slices.Chunk(valid, 400) {
		if err := tx.Where("package_key IN ?", chunk).Delete(&installed.ModInstallTask{}).Error; err != nil {
			return err
		}
	}
	return nil
}

// KeysForRoot 职责：查出明确绑定到指定 BepInEx 根的任务键；使用：框架状态预览及卸载事务；边界：只读，索引、意图根和包键一致才返回。
func KeysForRoot(tx *gorm.DB, root string) ([]string, error) {
	key, err := absoluteRootKey(root)
	if err != nil {
		return nil, err
	}
	var rows []installed.ModInstallTask
	if err := tx.Select("package_key", "intent").Where("root_key = ?", key).Find(&rows).Error; err != nil {
		return nil, err
	}
	var keys []string
	for _, row := range rows {
		var intent Intent
		if row.PackageKey == "" || strings.TrimSpace(row.PackageKey) != row.PackageKey ||
			json.Unmarshal(row.Intent, &intent) != nil || intent.Pack.Key != row.PackageKey || strings.TrimSpace(intent.Root) != intent.Root {
			continue
		}
		if recorded, err := absoluteRootKey(intent.Root); err == nil && recorded == key {
			keys = append(keys, row.PackageKey)
		}
	}
	return keys, nil
}

// List 职责：读回持久任务与当前任务的最新进度；使用：Wails 页面进入或激活；边界：查询期间不持运行锁，过期 running 不显示为活跃任务。
func List() ([]contract.InstallProgressSnapshot, error) {
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	for {
		coordinator.Lock()
		generation := coordinator.generation
		coordinator.Unlock()
		var rows []installed.ModInstallTask
		if err := db.Select("package_key", "run_id", "root_key", "state", "intent", "snapshot").Find(&rows).Error; err != nil {
			return nil, err
		}
		coordinator.Lock()
		if generation != coordinator.generation {
			coordinator.Unlock()
			continue
		}
		activeID := ""
		if active := coordinator.active; active != nil && !active.terminal {
			activeID = active.id
		}
		var latest *contract.InstallProgressSnapshot
		if coordinator.latest != nil {
			copy := *coordinator.latest
			latest = &copy
		}
		coordinator.Unlock()
		return listSnapshots(rows, activeID, latest), nil
	}
}

// listSnapshots 职责：合并同一次运行的数据库与内存进度；使用：List 取得稳定视图后；边界：开始前的通知不会盖掉上次已持久化的冲突。
func listSnapshots(rows []installed.ModInstallTask, activeID string, latest *contract.InstallProgressSnapshot) []contract.InstallProgressSnapshot {
	items := make([]contract.InstallProgressSnapshot, 0, len(rows)+1)
	for _, row := range rows {
		var item contract.InstallProgressSnapshot
		if err := json.Unmarshal(row.Snapshot, &item); err != nil || item.PackageKey != row.PackageKey || item.State != row.State || row.PackageKey == "" {
			continue
		}
		switch state.State(row.State) {
		case state.StateConflict:
			if _, err := readConflict(row, item); err != nil {
				continue
			}
		case state.StateFailed, state.StateRunning:
			if item.Conflict != nil {
				continue
			}
			if latest != nil && latest.PackageKey == row.PackageKey {
				item = *latest
			} else if row.State == string(state.StateRunning) && (activeID == "" || row.RunID != activeID) {
				item = interrupted(row.PackageKey, item.Stage, item.UpdatedAt)
			}
		default:
			continue
		}
		if latest != nil && latest.PackageKey == row.PackageKey {
			latest = nil
		}
		items = append(items, item)
	}
	if latest != nil {
		items = append(items, *latest)
	}
	slices.SortFunc(items, func(a, b contract.InstallProgressSnapshot) int {
		if order := b.UpdatedAt.Compare(a.UpdatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.PackageKey, b.PackageKey)
	})
	return items
}

// Continue 职责：读取冲突并把本次决策和证据追加到意图末尾；使用：调用方在 Begin 后、Start 前调用；边界：只验证快照，非法覆盖保留原冲突。
func Continue(db *gorm.DB, key string, action contract.InstallConflictAction) (Intent, error) {
	if action != contract.InstallConflictActionOverwrite && action != contract.InstallConflictActionSkip && action != contract.InstallConflictActionFail {
		return Intent{}, fmt.Errorf("不支持的安装冲突操作: %s", action)
	}
	key = strings.TrimSpace(key)
	var row installed.ModInstallTask
	if err := db.Where("package_key = ? AND state = ?", key, state.StateConflict).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Intent{}, errors.New("当前安装包没有待处理的安装冲突")
		}
		return Intent{}, err
	}
	var snapshot contract.InstallProgressSnapshot
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return Intent{}, fmt.Errorf("读取模组冲突快照失败: %w", err)
	}
	intent, err := readConflict(row, snapshot)
	if err != nil || action == contract.InstallConflictActionFail {
		return intent, err
	}
	conflict := *intent.Conflict
	if action == contract.InstallConflictActionOverwrite {
		if err := checkConflictOverwrite(conflict); err != nil {
			return Intent{}, err
		}
	}
	sameFile := func(component, target string) bool {
		return component == conflict.ComponentKey && pathKey(target) == pathKey(conflict.TargetPath)
	}
	intent.Decisions = slices.DeleteFunc(intent.Decisions, func(decision contract.InstallConflictDecisionDTO) bool {
		return sameFile(decision.ComponentKey, decision.TargetPath)
	})
	intent.ConfirmedFiles = slices.DeleteFunc(intent.ConfirmedFiles, func(confirmed contract.InstallConflictDTO) bool {
		return sameFile(confirmed.ComponentKey, confirmed.TargetPath)
	})
	intent.Decisions = append(intent.Decisions, contract.InstallConflictDecisionDTO{TargetPath: conflict.TargetPath, ComponentKey: conflict.ComponentKey, Action: action})
	intent.ConfirmedFiles = append(intent.ConfirmedFiles, conflict)
	intent.Conflict = nil
	return intent, nil
}

// checkedConflict 职责：核对任务和冲突的最小身份；使用：暂停、继续和迁移；边界：路径与摘要的实际有效性由文件计划复核。
func checkedConflict(key string, intent Intent) (contract.InstallConflictDTO, error) {
	if key == "" || strings.TrimSpace(intent.Pack.Key) != key || intent.Conflict == nil ||
		strings.TrimSpace(intent.Conflict.ComponentKey) == "" || strings.TrimSpace(intent.Conflict.TargetPath) == "" {
		return contract.InstallConflictDTO{}, errors.New("没有可继续处理的安装冲突")
	}
	conflict := *intent.Conflict
	if conflict.PackageKey != "" && conflict.PackageKey != key {
		return contract.InstallConflictDTO{}, errors.New("安装冲突与当前安装包不匹配")
	}
	conflict.PackageKey = key
	return conflict, nil
}

// readConflict 职责：核对任务行、意图和快照指向同一份文件证据；使用：继续和列表恢复；边界：不将损坏记录的内容交给前端或写入工作流。
func readConflict(row installed.ModInstallTask, snapshot contract.InstallProgressSnapshot) (Intent, error) {
	var intent Intent
	if err := json.Unmarshal(row.Intent, &intent); err != nil {
		return Intent{}, fmt.Errorf("读取模组任务意图失败: %w", err)
	}
	conflict, err := checkedConflict(row.PackageKey, intent)
	if err != nil {
		return Intent{}, err
	}
	rootKey, err := validateIntent(intent)
	if err != nil {
		return Intent{}, err
	}
	if rootKey != row.RootKey || snapshot.PackageKey != row.PackageKey || snapshot.State != row.State ||
		snapshot.Conflict == nil || *snapshot.Conflict != conflict {
		return Intent{}, errors.New("安装冲突证据与任务记录不一致")
	}
	intent.Conflict = &conflict
	return intent, nil
}

// Import 职责：兼容迁移旧任务；使用：旧数据迁移事务；边界：同包已有新表记录则原样保留，无法继续的记录不会伪造冲突证据。
func Import(tx *gorm.DB, intent Intent, snapshot contract.InstallProgressSnapshot) error {
	key := strings.TrimSpace(snapshot.PackageKey)
	if key == "" {
		key = strings.TrimSpace(intent.Pack.Key)
	}
	if key == "" || (strings.TrimSpace(intent.Pack.Key) != "" && strings.TrimSpace(intent.Pack.Key) != key) {
		return errors.New("待迁移任务的包标识不匹配")
	}
	intent.Pack.Key, snapshot.PackageKey = key, key
	if snapshot.UpdatedAt.IsZero() {
		snapshot.UpdatedAt = time.Now()
	}
	switch state.State(snapshot.State) {
	case state.StateConflict:
		if intent.Conflict == nil {
			intent.Conflict = snapshot.Conflict
		}
		conflict, err := checkedConflict(key, intent)
		if err != nil {
			return err
		}
		intent.Conflict, snapshot.Conflict = &conflict, &conflict
	case state.StateRunning, state.StateFailed:
		intent.Conflict, snapshot.Conflict = nil, nil
	default:
		return fmt.Errorf("不支持迁移模组任务状态: %s", snapshot.State)
	}
	rootKey, err := validateIntent(intent)
	if err != nil {
		return err
	}
	intentJSON, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	row := installed.ModInstallTask{PackageKey: key, RootKey: rootKey, State: snapshot.State, Intent: datatypes.JSON(intentJSON), Snapshot: datatypes.JSON(snapshotJSON)}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "package_key"}}, DoNothing: true}).Create(&row).Error
}

// Recover 职责：逐条收束中断的运行任务；使用：持有共享写入许可的恢复流程；边界：保留损坏证据，不触碰安装文件或稳定登记。
func Recover(db *gorm.DB) error {
	var rows []installed.ModInstallTask
	if err := db.Select("package_key", "run_id", "snapshot").Where("state = ?", state.StateRunning).Find(&rows).Error; err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		var previous contract.InstallProgressSnapshot
		if err := json.Unmarshal(row.Snapshot, &previous); err != nil || strings.TrimSpace(row.PackageKey) == "" ||
			previous.PackageKey != row.PackageKey || previous.State != string(state.StateRunning) || previous.Conflict != nil {
			failures = append(failures, fmt.Errorf("模组任务 %q 的运行快照无法核对，已保留原记录", row.PackageKey))
			continue
		}
		snapshot := interrupted(row.PackageKey, previous.Stage, time.Now())
		raw, err := json.Marshal(snapshot)
		if err == nil {
			// 终态本身就拒绝旧回调，收束无需读写可能已达 SQLite 上限的运行序号。
			result := db.Model(&installed.ModInstallTask{}).
				Where("package_key = ? AND run_id = ? AND state = ?", row.PackageKey, row.RunID, state.StateRunning).
				Updates(map[string]any{"snapshot": datatypes.JSON(raw), "state": snapshot.State})
			err = result.Error
			if err == nil && result.RowsAffected != 1 {
				err = errInactive
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("收束模组任务 %q 失败：%w", row.PackageKey, err))
		}
	}
	return errors.Join(failures...)
}

// interrupted 职责：生成中断快照；使用：启动恢复和失配快照展示；边界：不尝试自动重跑或撤回文件。
func interrupted(key, stage string, at time.Time) contract.InstallProgressSnapshot {
	status := "安装已中断"
	if stage == "uninstall" {
		status = "卸载已中断"
	} else {
		stage = "failed"
	}
	item := makeSnapshot(key, stage, status, state.StateFailed, 100)
	item.ErrorMessage = item.Status
	item.UpdatedAt = at
	return item
}
