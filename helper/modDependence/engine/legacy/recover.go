package legacy

// 文件职责：恢复旧安装器的不完整会话，并将用户仍可操作的状态迁入独立任务表。
// 使用：持有新引擎写锁的启动阶段；边界：不下载或重跑安装，仅请求归属层撤销本包未提交的旧远端切换。

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	state "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// oldStates 职责：定位旧安装器的待处理状态；使用：恢复与写入检查；边界：稳定和已迁移记录不参与。
var oldStates = []string{string(state.StateRunning), string(state.StateFailed), string(state.StateConflict)}

// Recover 职责：逐包撤销旧会话并迁移冲突或失败状态。使用：新写锁内、来源备份恢复之前。边界：错误按包汇总；失败会话保留原始证据。
// 逻辑流：识别待处理会话 => 预检当前根、磁盘和归属 => 回滚本次写入 => 原子提交旧登记恢复、任务及完成标记。
func Recover(db *gorm.DB) error {
	return RecoverWithGameGuard(db, nil)
}

// RecoverWithGameGuard 职责：允许恢复服务暂缓可能与框架重叠的旧会话；使用：与 Recover 相同，但追加当前根门禁；边界：独立、无写入的旧记录照常迁移。
func RecoverWithGameGuard(db *gorm.DB, gameGuard func() error) error {
	if db == nil {
		return errors.New("模组数据库尚未就绪")
	}
	var rows []installed.ModInstalledPackage
	if err := db.Where("install_state IN ?", oldStates).Order("updated_at DESC, id DESC").Find(&rows).Error; err != nil {
		return err
	}
	var failures []error
	blocked := unresolvedWrites{targets: make(map[string]uint), components: make(map[string]uint)}
	for _, row := range rows {
		m, err := readManifest(row.InstallManifest)
		if err != nil {
			err = isolateProgress(db, row, err)
		} else if err = blocked.inspect(m, 0); err == nil {
			err = recoverPackage(db, row, m, gameGuard)
			if errors.Is(err, errInvalidContinuation) {
				err = isolateProgress(db, row, err)
			}
		}
		if err != nil {
			_ = blocked.inspect(m, row.ID)
			failures = append(failures, fmt.Errorf("旧模组 %s（记录 %d）：%w", row.PackageKey, row.ID, err))
		}
	}
	return errors.Join(failures...)
}

// CheckReady 职责：拒绝覆盖恢复范围仍不明的旧会话。使用：安装、禁用或卸载前调用；边界：独立旧条目由恢复入口迁出，当前接口没有新请求的依赖或目标范围，因此未处理条目仍保护共享登记。
func CheckReady(db *gorm.DB) error {
	if db == nil {
		return errors.New("模组数据库尚未就绪")
	}
	var count int64
	if err := db.Model(&installed.ModInstalledPackage{}).Where("install_state IN ?", oldStates).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("有 %d 个旧模组会话尚未完成恢复，请切回原游戏目录、关闭游戏或解除文件占用后重新进入资源页恢复；持续报错时请保留备份并检查恢复详情", count)
	}
	return nil
}

// recoverPackage 职责：分阶段恢复会话登记并原子迁移任务；使用：单包独立调用；边界：磁盘先还原，事务失败后按原摘要可安全重复。
func recoverPackage(db *gorm.DB, row installed.ModInstalledPackage, m manifest, gameGuard func() error) error {
	if row.PackageKey == "" || strings.TrimSpace(row.PackageKey) != row.PackageKey {
		return errors.New("旧会话的包标识无效")
	}
	if m.PreviousPackage != nil && ((m.PreviousPackage.PackageKey != "" && m.PreviousPackage.PackageKey != row.PackageKey) ||
		(m.PreviousPackage.InstallState != "" && m.PreviousPackage.InstallState != string(state.StateInstalled))) {
		return errors.New("旧主包快照不是同一稳定安装")
	}

	intent, snapshot, err := taskSnapshot(db, row, m)
	invalid := errors.Is(err, errInvalidContinuation)
	if err != nil && !invalid {
		return err
	}
	archive := (invalid || m.invalidContinuation) && !marked(m.LegacyProgressArchivedAt)
	if invalid || m.invalidContinuation {
		// 继续安装的请求与撤销文件的凭据独立核验。坏请求不能阻止已能证实的恢复。
		intent, snapshot = archivedProgress(row)
	}
	if conflict := intent.Conflict; conflict != nil {
		current, err := modownership.CurrentRoot()
		if err != nil && !errors.Is(err, gamepath.ErrGameDirNotConfigured) {
			return err
		}
		if current == "" || intent.Root != "" && !paths.Equal(current, intent.Root) {
			return migrateDetachedConflict(db, row, intent, snapshot)
		}
		if intent.Root == "" {
			relative, err := filepath.Rel(current, conflict.TargetPath)
			if err != nil || relative == "." || !filepath.IsLocal(relative) {
				return fmt.Errorf("%w：无法从旧冲突确定原游戏目录", errInvalidContinuation)
			}
			normalized := *conflict
			normalized.RelativePath = filepath.Join("BepInEx", relative)
			if _, err := declaredConflictRoot(normalized); err != nil {
				return err
			}
			intent.Conflict, snapshot.Conflict = &normalized, &normalized
		}
		// 暂停快照只保存历史证据。续办时重新检查目标，回滚也只检查实际写入清单。
		intent.Root = current
	}
	hasOwnership, err := sessionHasOwnership(db, row.PackageKey)
	if err != nil {
		return err
	}
	if gameGuard != nil {
		if hasOwnership || len(m.InstalledFiles)+len(m.UntrackedFiles)+len(m.RemovedVersionFiles) != 0 {
			if err := gameGuard(); err != nil {
				return err
			}
		}
	}
	now := time.Now()
	if !marked(m.CleanedAt) && !marked(m.LegacyFilesRestoredAt) {
		phase, err := markManifest(row.InstallManifest, "legacyFilesRestoredAt", now)
		if err != nil {
			return err
		}
		if archive {
			phase, err = markManifest(phase, "legacyProgressArchivedAt", now)
			if err != nil {
				return err
			}
		}
		writes, err := planRecovery(db, row, m)
		if err != nil {
			return err
		}
		// 先验证登记事务能完成，再在事务外恢复磁盘。文件校验需要通过全局连接读取当前根。
		checked := errors.New("已验证登记变更")
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := restoreRecords(tx, row, m, writes); err != nil {
				return err
			}
			return checked
		})
		if err != checked {
			return err
		}
		if err := applyRecovery(writes); err != nil {
			return err
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := restoreRecords(tx, row, m, writes); err != nil {
				return err
			}
			if archive {
				if err := archiveProgress(tx, row); err != nil {
					return err
				}
			}
			return updateLegacyRow(tx, row, map[string]any{"install_manifest": phase})
		})
		if err != nil {
			return err
		}
		row.InstallManifest = phase
		archive = false
	}
	// 独立提交归属撤销。旧主包此时仍标为待恢复，断电重试不会把刚还原的本机文件视作旧安装器写入。
	if hasOwnership {
		if err := modownership.RollbackLegacy(db, row.PackageKey); err != nil {
			return err
		}
	}
	if intent.Conflict != nil {
		preserveDecisions(&intent, row, m)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if archive {
			if err := archiveProgress(tx, row); err != nil {
				return err
			}
		}
		return finishMigration(tx, row, m, intent, snapshot)
	})
}

// finishMigration 职责：原子迁移任务并恢复稳定安装或结束旧会话；使用：物理和来源回滚成功后；边界：过时的会话条件不得覆盖其他写入。
func finishMigration(tx *gorm.DB, row installed.ModInstalledPackage, m manifest, intent task.Intent, snapshot contract.InstallProgressSnapshot) error {
	if err := task.Import(tx, intent, snapshot); err != nil {
		return err
	}
	guard := tx.Model(&installed.ModInstalledPackage{}).Where("id = ? AND package_key = ? AND install_state = ?", row.ID, row.PackageKey, row.InstallState)
	var result *gorm.DB
	if previous := m.PreviousPackage; previous != nil {
		old := *previous
		old.ID, old.PackageKey, old.InstallManifest = row.ID, row.PackageKey, datatypes.JSON([]byte("{}"))
		result = guard.Select("*").UpdateColumns(&old)
	} else {
		if err := checkReleased(tx, row.PackageKey); err != nil {
			return err
		}
		result = guard.Delete(&installed.ModInstalledPackage{})
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("旧安装记录已变化")
	}
	return nil
}

// checkReleased 职责：确认待删除旧临时主包没有剩余文件、引用或备份；使用：任务迁移事务；边界：任何无法核对的归属都保留旧记录。
func checkReleased(tx *gorm.DB, key string) error {
	for _, table := range []any{&installed.ModInstalledFile{}, &installed.ModInstalledPackageComponent{}} {
		var count int64
		if err := tx.Model(table).Where("package_key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("旧主包仍有安装归属记录")
		}
	}
	status, err := modownership.ReadStatus(tx)
	if err != nil {
		return err
	}
	if status.HasPackage(key) {
		return errors.New("旧主包仍持有来源备份")
	}
	return nil
}

// preserveDecisions 职责：迁移与实际冲突证据逐项准确配对的旧用户选择；使用：磁盘及来源恢复之后；边界：证据缺失、目录冲突及宽泛的组件级决定均需重新确认。
func preserveDecisions(intent *task.Intent, row installed.ModInstalledPackage, m manifest) {
	if len(m.Decisions) == 0 || modownership.CheckRoot(intent.Root) != nil {
		return
	}
	for _, choice := range m.Decisions {
		if choice.Action != contract.InstallConflictActionOverwrite && choice.Action != contract.InstallConflictActionSkip {
			continue
		}
		if !sessionComponent(row.PackageKey, m, choice.ComponentKey) || !filepath.IsAbs(choice.TargetPath) {
			continue
		}
		for _, evidence := range m.ConfirmedFiles {
			if evidence.PackageKey != row.PackageKey || evidence.ComponentKey != choice.ComponentKey || !paths.Equal(evidence.TargetPath, choice.TargetPath) ||
				contract.ConflictTargetKind(evidence) != contract.ConflictTargetFile ||
				!validHash(evidence.IncomingSha256) || !validHash(evidence.ExistingSha256) {
				continue
			}
			rel, err := checkedTarget(intent.Root, evidence.TargetPath, evidence.RelativePath)
			if err != nil || modownership.IsConfig(rel) {
				continue
			}
			if err := modownership.CheckDigest(evidence.TargetPath, evidence.ExistingSha256); err != nil {
				continue
			}
			duplicate := false
			for _, confirmed := range intent.ConfirmedFiles {
				if confirmed.ComponentKey == evidence.ComponentKey && paths.Equal(confirmed.TargetPath, evidence.TargetPath) {
					duplicate = true
					break
				}
			}
			if duplicate {
				break
			}
			choice.TargetPath = evidence.TargetPath
			evidence.RelativePath = filepath.Join("BepInEx", filepath.FromSlash(rel))
			intent.Decisions = append(intent.Decisions, choice)
			intent.ConfirmedFiles = append(intent.ConfirmedFiles, evidence)
			break
		}
	}
}

// updateLegacyRow 职责：保存旧会话阶段证据；使用：标记文件和关系已恢复；边界：不改变旧记录的状态或排序。
func updateLegacyRow(tx *gorm.DB, row installed.ModInstalledPackage, values map[string]any) error {
	result := tx.Model(&installed.ModInstalledPackage{}).Where("id = ? AND package_key = ? AND install_state = ?", row.ID, row.PackageKey, row.InstallState).UpdateColumns(values)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("旧会话记录已变化")
	}
	return nil
}

// taskSnapshot 职责：生成旧失败或待确认的冲突快照；使用：回滚或离线迁移之前；边界：只查询登记和核对路径文本，实际文件证据由调用方复核。
func taskSnapshot(tx *gorm.DB, row installed.ModInstalledPackage, m manifest) (task.Intent, contract.InstallProgressSnapshot, error) {
	intent := task.Intent{Pack: api.RemoteModPackageDTO{Key: row.PackageKey}}
	snapshot := contract.InstallProgressSnapshot{PackageKey: row.PackageKey, Stage: row.InstallStage, Status: row.InstallStatus,
		Percent: min(max(row.InstallProgress, 0), 100), State: row.InstallState, ErrorMessage: row.ErrorMessage, Message: row.ErrorMessage, UpdatedAt: row.UpdatedAt}
	if row.InstallState != string(state.StateConflict) {
		snapshot.State, snapshot.Stage = string(state.StateFailed), "failed"
		if row.InstallState == string(state.StateRunning) {
			snapshot.Status = "上次安装已中断"
			snapshot.Message = "已恢复中断的旧安装，可重新安装"
			snapshot.ErrorMessage = snapshot.Message
		}
		return intent, snapshot, nil
	}

	var pack api.RemoteModPackageDTO
	if len(bytes.TrimSpace(row.Raw)) == 0 || json.Unmarshal(row.Raw, &pack) != nil || pack.Key != row.PackageKey {
		return intent, snapshot, fmt.Errorf("%w：无法读取完整安装请求", errInvalidContinuation)
	}
	if err := domain.Validate(pack); err != nil {
		return intent, snapshot, fmt.Errorf("%w：%v", errInvalidContinuation, err)
	}
	conflict := m.Conflict
	if conflict == nil || (conflict.PackageKey != "" && conflict.PackageKey != pack.Key) || !sessionComponent(pack.Key, m, conflict.ComponentKey) {
		return intent, snapshot, fmt.Errorf("%w：包或组件归属不匹配", errInvalidContinuation)
	}
	if (conflict.IncomingSha256 != "" && !validHash(conflict.IncomingSha256)) ||
		(conflict.ExistingSha256 != "" && !validHash(conflict.ExistingSha256)) {
		return intent, snapshot, fmt.Errorf("%w：文件摘要无效", errInvalidContinuation)
	}
	root, err := declaredConflictRoot(*conflict)
	if err != nil {
		return intent, snapshot, err
	}
	if conflict.RelativePath != "" {
		// 旧数据允许两种相对目标基准，统一成安装计划的游戏目录相对路径。
		relative, err := filepath.Rel(filepath.Dir(root), conflict.TargetPath)
		if err != nil {
			return intent, snapshot, err
		}
		normalized := *conflict
		normalized.RelativePath = relative
		conflict = &normalized
	}
	intent.Pack, intent.Root, intent.Conflict = pack, root, conflict
	intent.ForceRootReinstall = m.ForceRootReinstall
	snapshot.Conflict = conflict

	for _, pair := range m.VersionReplacements {
		if pair.NewComponentKey != pack.Key || !versionPair(pair) {
			continue
		}
		var count int64
		if err := tx.Model(&installed.ModInstalledPackage{}).
			Where("package_key = ? AND (install_state = ? OR install_state IS NULL OR install_state = '')",
				pair.OldComponentKey, string(state.StateInstalled)).Count(&count).Error; err != nil {
			return intent, snapshot, err
		}
		if count == 0 {
			continue
		}
		if intent.PreviousKey != "" && intent.PreviousKey != pair.OldComponentKey {
			return intent, snapshot, fmt.Errorf("%w：对应多个被替换主包", errInvalidContinuation)
		}
		intent.PreviousKey = pair.OldComponentKey
	}
	return intent, snapshot, nil
}
