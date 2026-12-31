package modownership

// 文件职责：将两套清单转换成需要用户确认的来源切换范围。
// 使用：所有计划先完成预检，再统一确认、核验、备份和移出旧文件。
// 边界：禁止嵌套切换和接管共享组件，游戏运行中不执行文件变更，纯记录清理不受影响。

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
)

// checkBackupTarget 职责：保护还原所需的文件及目录坐标。使用：两种来源写入前。边界：接替来源只能复用完全相同的文件坐标，不能把该文件变成目录或让其父目录变成文件。
func (p *Plan) checkBackupTarget(path, active, localID, component string) error {
	for _, j := range p.journals {
		for _, file := range j.Files {
			reserved := filepath.Join(j.storageRoot(), file.Path)
			if !overlapPath(reserved, path) {
				continue
			}
			if paths.Equal(reserved, path) && j.Active == active &&
				(active == local && j.LocalID == localID || active == remote && sameMarketIdentity(j.ComponentKey, component)) {
				continue
			}
			return fmt.Errorf("目标 %s 与来源备份的恢复位置 %s 冲突。请先退出当前使用的来源并恢复备份，再重试", path, reserved)
		}
	}
	return nil
}

// checkLocalIdentity 职责：阻止同一作者和组件的另一个库项同时启用。使用：本机启用及社区原地更新预检。边界：仅使用当前根中的同步登记和完整清单，既有库项可保持原身份重试。
func (p *Plan) checkLocalIdentity(item environment.ModResource, identity localIdentity) error {
	if identity.author == "" || identity.name == "" {
		return nil
	}
	var candidates []string
	for id := range p.localFiles {
		if id != item.ID && p.hasLocalTargetsHere(id) {
			candidates = append(candidates, id)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if err := p.loadNames(); err != nil {
		return err
	}
	if identity.sameManifest(p.localNames[item.ID]) && p.hasLocalTargetsHere(item.ID) {
		return nil
	}
	var enabled []string
	var backedUp []string
	for _, id := range candidates {
		existing := p.localNames[id]
		if !identity.sameManifest(existing) {
			continue
		}
		if paused, _ := p.LocalState(id); paused {
			for _, j := range p.journals {
				if j.Active == remote && j.LocalID == id && paths.Equal(j.Root, p.Root) {
					backedUp = append(backedUp, fmt.Sprintf("%s（由 %s 接替）", existing.libraryPath, reuseName(j.PackageKey)))
				}
			}
			continue
		}
		enabled = append(enabled, existing.libraryPath)
	}
	if len(enabled) > 0 {
		slices.Sort(enabled)
		return fmt.Errorf("模组 %s/%s 已有启用的副本：%s。请先在资源页禁用该副本，再启用 %s", identity.author, identity.name, strings.Join(enabled, "、"), item.LibraryPath)
	}
	if len(backedUp) > 0 {
		slices.Sort(backedUp)
		return fmt.Errorf("模组 %s/%s 有来源备份：%s。请先卸载接替版本以恢复副本，在资源页禁用恢复的副本后再启用 %s",
			identity.author, identity.name, strings.Join(backedUp, "、"), item.LibraryPath)
	}
	return nil
}

// trackOld 职责：为旧来源收集完整的非配置文件。使用：发现同一模组后同时处理其独有目录。边界：其它活跃归属、缺失文件或摘要不一致均拒绝切换。
func (p *Plan) trackOld(j *journal, path, rel, expected string) error {
	if IsConfig(rel) {
		return nil
	}
	key := paths.NormalizeForCompare(path)
	if len(p.localPaths[key])+len(p.marketPaths[key]) != 1 || expected == "" {
		return fmt.Errorf("旧版文件存在多个归属或缺少摘要，无法安全切换：%s", rel)
	}
	if err := p.remember(path, expected); err != nil {
		return err
	}
	j.Files = append(j.Files, change{Path: rel, Before: expected})
	return nil
}

// checkMarketPause 职责：确认市场组件可独立暂停。使用：新接管及已有接管的本机更新。边界：即使只有一个引用，也不能用库副本替换其他根包仍需要的市场组件。
func (p *Plan) checkMarketPause(key string, already bool) error {
	if key == "" {
		return fmt.Errorf("目标文件的市场组件身份不明，不能切换")
	}
	roots := map[string]bool{}
	for root := range p.refs[key] {
		if root != key {
			roots[root] = true
		}
	}
	if len(p.refs[key]) == 0 {
		// 历史文件记录可能是唯一能证明承载根包的登记。
		for _, row := range p.marketFiles[key] {
			if row.PackageKey != "" && row.PackageKey != key {
				roots[row.PackageKey] = true
			}
		}
	}
	if len(roots) == 0 {
		return nil
	}
	dependent := slices.Sorted(maps.Keys(roots))
	for i, root := range dependent {
		dependent[i] = reuseName(root)
	}
	if already {
		return fmt.Errorf("组件 %s 仍被 %s 依赖。请先禁用当前本机副本以恢复市场组件，再处理这些依赖包",
			reuseName(key), strings.Join(dependent, "、"))
	}
	return fmt.Errorf("组件 %s 仍被 %s 依赖。请先卸载这些包或更新到无需该组件的版本，再启用本机副本",
		reuseName(key), strings.Join(dependent, "、"))
}

// stageMarketOwner 职责：识别本机计划将替换的安装器组件。使用：同时比较完整作者包名和实际目标。边界：拒绝暂停其他包仍依赖的共享文件。
func (p *Plan) stageMarketOwner(item environment.ModResource, entries []environment.BepInExModSyncEntry) error {
	id := item.ID
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	identity := identifyResource(item)
	keys := map[string]bool{}
	for _, j := range p.journals {
		if j.Active == local && j.LocalID == id {
			keys[j.ComponentKey] = true
		}
	}
	hasTracked := slices.ContainsFunc(entries, func(entry environment.BepInExModSyncEntry) bool { return entry.Tracked })
	if hasTracked {
		if err := p.checkLocalIdentity(item, identity); err != nil {
			return err
		}
	}
	for _, entry := range entries {
		if !entry.Tracked {
			continue
		}
		for _, r := range p.marketPaths[paths.NormalizeForCompare(entry.TargetPath)] {
			keys[marketComponent(r)] = true
		}
		if err := p.checkBackupTarget(entry.TargetPath, local, id, ""); err != nil {
			return err
		}
	}
	if hasTracked {
		for key, rows := range p.marketFiles {
			if !identity.matches(key) {
				continue
			}
			for _, row := range rows {
				if p.hasCurrentRoot(row.TargetPath) {
					keys[key] = true
					break
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if err := p.guardPendingRemote(key); err != nil {
			return err
		}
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
		if err := p.checkMarketPause(key, already); err != nil {
			return err
		}
		if already {
			continue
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
	if strings.HasPrefix(j.ComponentKey, "manual:") {
		req.To = "手动安装"
		if req.From == remote {
			req.From, req.To = req.To, local
		}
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
