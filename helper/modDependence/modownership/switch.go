package modownership

// 文件职责：将两套清单转换成需要用户确认的来源切换范围。
// 使用：所有计划先完成预检，再统一确认、核验、备份和移出旧文件。
// 边界：禁止嵌套切换和接管共享组件，游戏运行中不执行文件变更，纯记录清理不受影响。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	em "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// Plan 职责：收集同一次持锁操作的切换、实际文件变更和待恢复备份。使用：调用方先规划再 Apply。边界：不能跨次复用或并发写入。
type Plan struct {
	*Inventory
	switches []*journal
	writes   *journal
	release  []*journal
	checks   map[string]string
	// preserved 职责：记录退出时因外部修改而保留的目标。使用：生成提示并防止备份覆盖。边界：键为规范化绝对路径。
	preserved map[string]bool
}

// NewPlan 职责：为当前游戏根建立读写计划。使用：安装、卸载、资源启停。边界：预检阶段不改变磁盘。
func NewPlan(db *gorm.DB, root string) (*Plan, error) {
	v, err := Load(db, root)
	if err != nil {
		return nil, err
	}
	return &Plan{Inventory: v, writes: &journal{Root: root}, checks: map[string]string{}}, nil
}

// remember 职责：登记确认后必须再核验的文件。使用：每个目标和来源只接受一种原始摘要。边界：不允许批次内部争用文件。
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

// trackOld 职责：为旧来源收集完整的非配置文件。使用：发现同一模组后同时处理其独有目录。边界：其它活跃归属、缺失文件或摘要不一致均拒绝切换。
func (p *Plan) trackOld(j *journal, path, rel, expected string) error {
	if IsConfig(rel) {
		return nil
	}
	key := installpath.NormalizeForCompare(path)
	if len(p.localPaths[key])+len(p.marketPaths[key]) != 1 || expected == "" {
		return fmt.Errorf("旧版文件存在多个归属或缺少摘要，无法安全切换：%s", rel)
	}
	if err := p.remember(path, expected); err != nil {
		return err
	}
	j.Files = append(j.Files, change{Path: rel, Before: expected})
	return nil
}

// PlanRemote 职责：核对某个安装器组件将替换的环境资源。使用：写入任何组件前汇总。边界：支持不同目录但清单身份一致的旧包，不能只按裸文件名判断。
func (p *Plan) PlanRemote(pkg, component string, files []installplan.File) error {
	if err := p.GuardRemote(component); err != nil {
		return err
	}
	if err := p.loadNames(); err != nil {
		return err
	}
	identity := Identity(component)
	ids := map[string]bool{}
	for _, f := range files {
		rel, err := Relative(p.Root, f.TargetPath)
		if err != nil {
			return err
		}
		if IsConfig(rel) || !f.Tracked {
			continue
		}
		for _, r := range p.localPaths[installpath.NormalizeForCompare(f.TargetPath)] {
			ids[r.ItemID] = true
		}
		for _, j := range p.journals {
			if j.ownsPath(f.TargetPath) && !(j.Active == remote && identity != "" && Identity(j.ComponentKey) == identity) {
				return fmt.Errorf("该目标已有来源备份，不能再次切换：%s", rel)
			}
		}
		for id, rows := range p.localFiles {
			if identity != "" && p.localNames[id] == identity && len(rows) > 0 && p.hasCurrentRoot(rows[0].TargetPath) {
				ids[id] = true
			}
		}
	}
	for id := range ids {
		handled := false
		for _, j := range append(append([]*journal{}, p.journals...), p.switches...) {
			if j.LocalID != id {
				continue
			}
			if j.Active == remote && identity != "" && Identity(j.ComponentKey) == identity {
				handled = true
				continue
			}
			return fmt.Errorf("本机模组已有另一来源备份，请先结束当前切换")
		}
		if handled {
			continue
		}
		j := &journal{Root: p.Root, Active: remote, LocalID: id, PackageKey: pkg, ComponentKey: component}
		for _, r := range p.localFiles[id] {
			rel, err := p.localRelative(r)
			if err != nil {
				return err
			}
			if err := p.trackOld(j, r.TargetPath, rel, r.SHA256); err != nil {
				return err
			}
		}
		if len(j.Files) > 0 {
			p.switches = append(p.switches, j)
		}
	}
	return nil
}

// stageMarketOwner 职责：识别本机计划将替换的安装器组件。使用：同时比较完整作者包名和实际目标。边界：拒绝暂停其他包仍依赖的共享文件。
func (p *Plan) stageMarketOwner(item environment.ModResource, entries []environment.BepInExModSyncEntry) error {
	id := item.ID
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	identity := resourceIdentity(item)
	keys := map[string]bool{}
	for _, entry := range entries {
		if !entry.Tracked {
			continue
		}
		for _, r := range p.marketPaths[installpath.NormalizeForCompare(entry.TargetPath)] {
			keys[r.ComponentKey] = true
		}
		for key, rows := range p.marketFiles {
			if identity != "" && Identity(key) == identity && len(rows) > 0 && p.hasCurrentRoot(rows[0].TargetPath) {
				keys[key] = true
			}
		}
		for _, j := range p.journals {
			if j.ownsPath(entry.TargetPath) && !(j.Active == local && j.LocalID == id) {
				return fmt.Errorf("文件属于其他来源备份，无法启用：%s", entry.RelativePath)
			}
		}
	}
	for key := range keys {
		already := false
		for _, j := range p.journals {
			if j.ComponentKey != key {
				continue
			}
			if j.Active == local && j.LocalID == id {
				already = true
				continue
			}
			return fmt.Errorf("该组件已有另一来源备份，请先结束当前切换")
		}
		if already {
			continue
		}
		if key == "" || len(p.refs[key]) > 1 {
			return fmt.Errorf("组件 %s 仍被其他模组共享或身份不明，不能切换", key)
		}
		j := &journal{Root: p.Root, Active: local, LocalID: id, ComponentKey: key}
		for _, r := range p.marketFiles[key] {
			if j.PackageKey == "" {
				j.PackageKey = r.PackageKey
			}
			if r.PackageKey != j.PackageKey || len(p.refs[key]) > 0 && !p.refs[key][r.PackageKey] {
				return fmt.Errorf("市场组件有多个归属，请先检查安装记录")
			}
			rel, err := MarketRelative(p.Root, r)
			if err != nil {
				return err
			}
			if err := p.trackOld(j, r.TargetPath, rel, r.Sha256); err != nil {
				return err
			}
		}
		if len(j.Files) > 0 {
			p.switches = append(p.switches, j)
		}
	}
	return nil
}

// Switching 职责：判断目标是否会由本次切换先行移出。使用：写入前计算预期磁盘状态。边界：已提交的历史备份不视为本轮移出。
func (p *Plan) Switching(path string) bool {
	for _, j := range p.switches {
		if j.ownsPath(path) {
			return true
		}
	}
	return false
}

// request 职责：汇总真实影响范围。使用：弹窗展示来源和旧文件示例。边界：只传相对路径，最多三条。
func (j *journal) request() request {
	req := request{Name: Identity(j.ComponentKey), From: local, To: j.Active, FileCount: len(j.Files), Paths: []string{}}
	if j.Active == local {
		req.From = remote
	}
	if parts := strings.Split(j.ComponentKey, ":"); len(parts) == 4 {
		req.Name = parts[1] + "-" + parts[2]
	}
	if req.Name == "" {
		req.Name = filepath.Base(j.Files[0].Path)
	}
	for _, f := range j.Files[:min(len(j.Files), 3)] {
		req.Paths = append(req.Paths, f.Path)
	}
	return req
}

// Apply 职责：所有用户确认完成后提交预备文件变更。使用：调用方持锁，失败不进入业务提交。边界：安装器还需通过 V2 成功事务持有备份。
// 逻辑流：切换确认前检查占用，确认后复核归属、文件和游戏占用，依次备份并执行，任一步失败均逆序恢复。
func (p *Plan) Apply(ctx context.Context) error {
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
			return err
		}
	}
	if ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	if err := p.recheck(); err != nil {
		return err
	}
	for path, hash := range p.checks {
		if err := CheckDigest(path, hash); err != nil {
			return err
		}
	}
	if len(p.switches) > 0 || len(p.writes.Files) > 0 {
		if err := CheckGameNotRunning(p.Root); err != nil {
			return err
		}
	}
	for _, j := range p.switches {
		if err := j.stage(ctx, p.db); err != nil {
			return errors.Join(err, p.rollback())
		}
	}
	if len(p.writes.Files) > 0 {
		if err := p.writes.stage(ctx, p.db); err != nil {
			return errors.Join(err, p.rollback())
		}
	}
	return nil
}

// rollback 职责：按变更的逆顺序撤销文件。使用：任何预备步骤或数据库提交失败时调用。边界：新文件撤销失败时不能覆盖仍在使用的目标。
func (p *Plan) rollback() error {
	if err := p.writes.undo(p.db); err != nil {
		return err
	}
	var errs []error
	for i := len(p.switches) - 1; i >= 0; i-- {
		errs = append(errs, p.switches[i].undo(p.db))
	}
	return errors.Join(errs...)
}

// Commit 职责：将本机启停或市场卸载与备份状态在一个事务中提交。使用：Apply 后调用。边界：事务失败恢复到操作前，成功只回收已释放的证据。
func (p *Plan) Commit(save func(*gorm.DB) error) error {
	err := p.db.Transaction(func(tx *gorm.DB) error {
		if err := save(tx); err != nil {
			return err
		}
		for _, j := range p.switches {
			if err := j.transition(tx, held); err != nil {
				return err
			}
		}
		if p.writes.id != 0 {
			if err := p.writes.transition(tx, retired); err != nil {
				return err
			}
		}
		for _, j := range p.release {
			if err := j.transition(tx, retired); err != nil {
				return err
			}
			if j.Active == remote && j.LocalID != "" {
				if err := tx.Model(&em.EnvItem{}).Where("kind = ? AND id = ?", "mod", j.LocalID).Update("state", environment.EnvironmentStateEnabled).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return errors.Join(err, p.rollback())
	}
	_ = p.writes.discard(p.db)
	for _, j := range p.release {
		_ = j.discard(p.db)
	}
	return nil
}
