package modownership

// 文件职责：把归属预检、一次性文件事务和业务落库衔接起来。
// 使用：调用方持有模组操作锁，规划结束后调用 Execute。
// 边界：每个计划只执行一次，事务提交后仅回收备份与空目录。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// Plan 职责：汇总一次文件写入及相应归属变化。使用：由各入口在持锁后构建。边界：禁止并发或跨操作复用。
type Plan struct {
	*Inventory
	switches        []*journal
	writes          *journal
	release         []*journal
	migrate         map[uint]journal
	checks          map[string]string
	writeIndex      map[string]int
	preserved       map[string]bool
	foreign         []im.ModInstalledFile
	incoming        map[string]string
	skipped         map[string]bool
	versionOverlaps map[string]string
	refreshed       map[string]bool
	retiring        map[string]bool
	// planning 职责：跟踪预检进度；使用：安装和退役均由此约束执行顺序；边界：任何不完整的计划不得发布。
	planning  planningState
	ctx       context.Context
	applied   bool
	committed bool
}

// planningState 职责：区分可执行、待确认和无效的预检；使用：安装与版本退役共用；边界：实际发布另由执行阶段管理。
type planningState uint8

// 规划阶段。职责：限定公开方法的调用顺序；使用：编排单次计划；边界：失败时必须重新构建计划。
const (
	// planningIdle 表示尚未预检远端安装或版本退役，适用于本机操作及普通卸载。
	planningIdle planningState = iota
	// planningInvalid 表示预检过程中可能已经登记不完整的决策，必须重建计划。
	planningInvalid
	// planningConflict 表示本轮等待冲突答复，允许重新预检。
	planningConflict
	// planningInstallReady 表示安装预检通过，交叠版本仍需退役。
	planningInstallReady
	// planningRetirementReady 表示版本或组件退役计划已完成。
	planningRetirementReady
)

// NewPlan 职责：取得初始归属并创建写入计划；使用：启停、市场安装及卸载已持有模组写锁时；边界：仅遇到未完成日志时显式重试当前根恢复。
func NewPlan(db *gorm.DB, root string) (*Plan, error) {
	v, err := Load(db, root)
	if errors.Is(err, errRecoveryRequired) {
		retryErr := RecoverForRoot(db, root)
		v, err = Load(db, root)
		if err != nil {
			return nil, errors.Join(err, retryErr)
		}
	}
	if err != nil {
		return nil, err
	}
	return &Plan{Inventory: v, writes: &journal{Root: root, Version: unifiedJournal}, checks: map[string]string{},
		writeIndex: map[string]int{}, migrate: map[uint]journal{}}, nil
}

// remember 职责：登记执行之前需复核的文件摘要。使用：规划来源与目标时。边界：同一文件不能出现不相容的预期状态。
func (p *Plan) remember(path, hash string) error {
	if previous, ok := p.checks[path]; ok && !strings.EqualFold(previous, hash) {
		return fmt.Errorf("模组计划存在重叠或文件已变化：%s", path)
	}
	if err := CheckDigest(path, hash); err != nil {
		return err
	}
	p.checks[path] = hash
	return nil
}

// queue 职责：登记一次目标变更。使用：启停、安装和卸载预检。边界：每个规范化目标只接受一次写入。
func (p *Plan) queue(f change) error {
	key := paths.NormalizeForCompare(f.Path)
	if _, exists := p.writeIndex[key]; exists {
		return fmt.Errorf("模组文件变更目标重复：%s", f.Path)
	}
	p.writeIndex[key] = len(p.writes.Files)
	p.writes.Files = append(p.writes.Files, f)
	return nil
}

// trackLocalItem 职责：登记当前操作涉及的库项；使用：本机写入和恢复暂停来源；边界：只持久化应用已有的库项 ID。
func (p *Plan) trackLocalItem(id string) {
	if id != "" && !slices.Contains(p.writes.LocalItems, id) {
		p.writes.LocalItems = append(p.writes.LocalItems, id)
	}
}

// trackMarketKey 职责：登记当前操作涉及的包和组件；使用：安装、升级、卸载及恢复市场来源；边界：仅用于保护同一身份的其它写入。
func (p *Plan) trackMarketKey(key string) {
	if key != "" && !slices.Contains(p.writes.MarketKeys, key) {
		p.writes.MarketKeys = append(p.writes.MarketKeys, key)
	}
}

// validateSwitches 职责：确保每个来源目标只暂停一次，且未被明确跳过。使用：预检和发出来源切换确认前。边界：仅校验计划，不写入或冻结。
func (p *Plan) validateSwitches() error {
	seen := map[string]bool{}
	for _, source := range p.switches {
		for _, f := range source.Files {
			key := paths.NormalizeForCompare(filepath.Join(p.Root, f.Path))
			if seen[key] {
				return fmt.Errorf("多个来源同时切换同一文件：%s", f.Path)
			}
			if p.skipped[key] {
				return fmt.Errorf("切换来源需要移出现有文件，无法同时跳过：%s", f.Path)
			}
			seen[key] = true
		}
	}
	return nil
}

// mergeSwitches 职责：把来源切换融入同一组文件变更，并标记需长期持有的旧文件。使用：确认并复核归属后。边界：每个目标只备份一次。
func (p *Plan) mergeSwitches() error {
	for _, source := range p.switches {
		p.writes.Switches = append(p.writes.Switches, switchOwner{Active: source.Active, LocalID: source.LocalID,
			PackageKey: source.PackageKey, ComponentKey: source.ComponentKey})
		for i := range source.Files {
			old := &source.Files[i]
			key := paths.NormalizeForCompare(old.Path)
			index, exists := p.writeIndex[key]
			if !exists {
				index = len(p.writes.Files)
				if err := p.queue(*old); err != nil {
					return err
				}
			} else {
				write := &p.writes.Files[index]
				if write.Before != "" {
					return fmt.Errorf("来源切换目标还有其他写入：%s", old.Path)
				}
				write.Before = old.Before
			}
			old.BackupSlot = index + 1
		}
	}
	return nil
}

// Execute 职责：执行一次完整文件与数据库操作。使用：规划成功后调用。边界：事务失败或取消时按日志还原；提交后回收失败由下次恢复重试。
func (p *Plan) Execute(ctx context.Context, save func(*gorm.DB) error) error {
	return p.ExecuteWithProgress(ctx, nil, save)
}

// ExecuteWithProgress 职责：执行计划并报告已完成的文件步骤；使用：需要显示发布进度的安装和卸载；边界：回调同步执行于登记事务前，nil 时沿用普通执行流程。
func (p *Plan) ExecuteWithProgress(ctx context.Context, report func(FileProgress), save func(*gorm.DB) error) error {
	if err := p.applyWithProgress(ctx, report); err != nil {
		return err
	}
	return p.commit(save)
}

// applyWithProgress 职责：确认来源切换、复核快照并发布文件；使用：执行计划；边界：成功之后由调用方立即落库或在隔离测试中模拟中断。
func (p *Plan) applyWithProgress(ctx context.Context, report func(FileProgress)) error {
	if p.ctx != nil || p.planning == planningInvalid || p.planning == planningConflict ||
		len(p.versionOverlaps) > 0 && p.planning != planningRetirementReady {
		return fmt.Errorf("模组计划未就绪或已经执行")
	}
	defer p.rollbackOnPanic()
	p.ctx = ctx
	if err := domain.Check(ctx); err != nil {
		return err
	}
	if err := p.validateSwitches(); err != nil {
		return err
	}
	if len(p.switches) > 0 {
		if err := CheckGameNotRunning(p.Root); err != nil {
			return err
		}
	}
	sort.Slice(p.switches, func(i, k int) bool {
		return p.switches[i].ComponentKey+p.switches[i].LocalID < p.switches[k].ComponentKey+p.switches[k].LocalID
	})
	for _, j := range p.switches {
		if err := confirmSwitch(ctx, j.request()); err != nil {
			return errors.Join(err, domain.Check(ctx))
		}
	}
	if err := p.recheck(); err != nil {
		return err
	}
	for path, hash := range p.checks {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		if err := CheckDigest(path, hash); err != nil {
			return err
		}
	}
	if err := p.mergeSwitches(); err != nil {
		return err
	}
	for _, source := range p.release {
		p.trackLocalItem(source.LocalID)
		p.trackMarketKey(source.PackageKey)
		p.trackMarketKey(source.ComponentKey)
	}
	if len(p.writes.Files) > 0 {
		if err := p.writes.stageWithProgress(ctx, p.db, report); err != nil {
			return fileops.WithRollback(err, p.rollback())
		}
	}
	p.applied = true
	if err := domain.Check(ctx); err != nil {
		p.applied = false
		return fileops.WithRollback(err, p.rollback())
	}
	return nil
}

// commit 职责：原子保存业务清单、原归属移交、备份及本机启停状态；使用：Execute 发布成功后；边界：只清理已释放的日志，失败仍可启动恢复。
func (p *Plan) commit(save func(*gorm.DB) error) error {
	if !p.applied || p.committed {
		return fmt.Errorf("模组文件计划尚未执行或已经提交")
	}
	p.applied = false
	defer p.rollbackOnPanic()
	if err := p.verifyApplied(); err != nil {
		return fileops.WithRollback(err, p.rollback())
	}
	err := p.db.Transaction(func(tx *gorm.DB) error {
		if err := gamepath.VerifyInTransaction(tx, filepath.Dir(p.Root)); err != nil {
			return err
		}
		if err := domain.Check(p.ctx); err != nil {
			return err
		}
		if err := p.recheckInventory(tx, p.writes.id); err != nil {
			return err
		}
		for _, f := range p.foreign {
			var count int64
			if err := tx.Model(&im.ModInstalledFile{}).Where("id = ? AND package_key = ? AND component_key = ? AND target_path = ? AND sha256 = ?",
				f.ID, f.PackageKey, f.ComponentKey, f.TargetPath, f.Sha256).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return fmt.Errorf("已确认文件的归属发生变化：%s", f.RelativePath)
			}
		}
		if save != nil {
			if err := save(tx); err != nil {
				return err
			}
		}
		if err := p.commitOwnership(tx); err != nil {
			return err
		}
		// 回调可能同时发布社区库文件。提交前再核对本日志的固定坐标，避免把回调期间发生的变更登记为成功。
		if err := p.writes.verifyPublishedFiles(p.ctx); err != nil {
			return err
		}
		return domain.Check(p.ctx)
	})
	return p.finishCommit(err)
}

// finishCommit 职责：以持久状态裁定提交结果并收尾；使用：业务事务已退出后；边界：结果不可核对时保留目标和备份，确认已提交时仅回收证据。
func (p *Plan) finishCommit(err error) error {
	if err != nil {
		// 提交返回异常时，在事务外按持久化日志确定结果，避免撤销已提交的文件。
		if p.writes.id == 0 {
			return err
		}
		current, readErr := p.writes.persisted(p.db.WithContext(context.Background()))
		if readErr != nil {
			return fileops.WithRollback(err, readErr)
		}
		if current.status != retired || current.Outcome != committedOutcome {
			return fileops.WithRollback(err, current.undo(p.db.WithContext(context.Background())))
		}
	}
	p.committed = true
	db := p.db.WithContext(context.Background())
	p.writes.reportRetiredCleanup(p.writes.discard(db))
	for _, j := range p.release {
		j.reportRetiredCleanup(j.discard(db))
	}
	p.CleanupRemovedDirs()
	return nil
}

// rollback 职责：在取消信号之外还原当前计划。使用：文件或事务执行失败时。边界：用户取消不会中断撤销的数据库收尾。
func (p *Plan) rollback() error {
	if p.writes.id == 0 {
		return nil
	}
	db := p.db.WithContext(context.Background())
	current, err := p.writes.persisted(db)
	if errors.Is(err, gorm.ErrRecordNotFound) && p.writes.status == preparing {
		// 初次登记未提交，且尚未进入发布。
		return nil
	}
	if err != nil {
		return err
	}
	if current.status == preparing {
		err := p.writes.discard(db)
		if p.writes.status == retired {
			p.writes.reportRetiredCleanup(err)
			return nil
		}
		return err
	}
	return current.undo(db)
}

// rollbackOnPanic 职责：在写入或提交异常时尝试回滚并保留 panic；使用：apply 与 commit 直接 defer；边界：提交后保留稳定结果，回滚失败才附加恢复错误。
func (p *Plan) rollbackOnPanic() {
	cause := recover()
	if cause == nil {
		return
	}
	if !p.committed && p.writes.id != 0 {
		if rollbackErr := p.rollback(); rollbackErr != nil {
			failure, ok := cause.(error)
			if !ok {
				failure = fmt.Errorf("模组文件操作异常：%v", cause)
			}
			panic(fileops.WithRollback(failure, rollbackErr))
		}
	}
	panic(cause)
}

// verifyApplied 职责：复核新文件和计划引用但未改动的文件。使用：业务事务之前。边界：物理证据改变时禁止登记并按日志回滚。
func (p *Plan) verifyApplied() error {
	if err := p.writes.verifyPublished(p.ctx); err != nil {
		return err
	}
	writes := make(map[string]bool, len(p.writes.Files))
	for _, f := range p.writes.Files {
		writes[paths.NormalizeForCompare(filepath.Join(p.writes.storageRoot(), f.Path))] = true
	}
	for path, hash := range p.checks {
		if writes[paths.NormalizeForCompare(path)] {
			continue
		}
		if err := domain.Check(p.ctx); err != nil {
			return err
		}
		if err := CheckDigest(path, hash); err != nil {
			return err
		}
	}
	return nil
}

// commitOwnership 职责：在业务事务内确认持有、迁移和退役。使用：业务清单保存后。边界：只在事务成功后才能移除旧证据。
func (p *Plan) commitOwnership(tx *gorm.DB) error {
	if err := p.checkRetiredReferences(tx); err != nil {
		return err
	}
	for _, j := range p.switches {
		j.token, j.Version = p.writes.token, unifiedJournal
		for i := range j.Files {
			slot := j.Files[i].BackupSlot
			j.Files[i].BackupID = p.writes.Files[slot-1].BackupID
		}
		if err := j.create(tx, held); err != nil {
			return err
		}
		for _, f := range j.Files {
			p.writes.Retained = append(p.writes.Retained, f.BackupSlot)
		}
		if j.Active == remote {
			if err := setLocalState(tx, j.LocalID, environment.EnvironmentStateDisabled); err != nil {
				return err
			}
		}
	}
	for id, next := range p.migrate {
		if err := next.update(tx, held, true); err != nil {
			return fmt.Errorf("迁移模组来源备份 %d：%w", id, err)
		}
	}
	for _, j := range p.release {
		if err := j.update(tx, retired, false); err != nil {
			return err
		}
		if j.Active == remote {
			if err := setLocalState(tx, j.LocalID, environment.EnvironmentStateEnabled); err != nil {
				return err
			}
		}
	}
	if p.writes.id != 0 {
		p.writes.Outcome = committedOutcome
		return p.writes.update(tx, retired, true)
	}
	return nil
}

// setLocalState 职责：随市场接管或回退更新现有本机资源。使用：备份提交事务内。边界：没有库项记录时不新建条目。
func setLocalState(tx *gorm.DB, id, state string) error {
	return tx.Model(&em.EnvItem{}).Where("kind = ? AND id = ?", "mod", id).Update("state", state).Error
}
