package modownership

// 文件职责：为远端和兼容手动安装统一核验并规划游戏文件。
// 使用：完整组件批次准备完成后调用；冲突由上层保存并带原快照重试。
// 边界：此阶段仅访问磁盘和数据库的只读数据，任何预检失败都会使本轮无法提交。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/installer/contract"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
)

// installTarget 职责：保存预检时的归属和文件摘要。使用：匹配精确冲突及规划切换。边界：快照本身不授权写盘。
type installTarget struct {
	file             domain.File
	rel, before      string
	localID          string
	owner            im.ModInstalledFile
	owned, directory bool
	// backupBlockedReason 保存恢复坐标的保护证据，冲突可继续选择跳过或终止。
	backupBlockedReason string
}

// PrepareInstall 职责：为完整安装批次预检路径、来源、复用及冲突，输出应登记的文件。使用：取得 Plan 后及 RetireVersions 之前。边界：配置、复用、同内容外部文件和跳过文件不进入结果；任何冲突均无物理变更。
// 逻辑流：核对组件与目标 => 绑定既有冲突决定 => 收集需切换的旧来源 => 登记实际文件与精确归属移交。
func (p *Plan) PrepareInstall(ctx context.Context, items []domain.Prepared, accepted []contract.InstallConflictDTO, decisions []contract.InstallConflictDecisionDTO) ([]domain.File, *contract.InstallConflictDTO, error) {
	if p.ctx != nil || p.planning != planningIdle && p.planning != planningConflict ||
		len(p.writes.Files)+len(p.switches)+len(p.release) > 0 {
		return nil, nil, fmt.Errorf("模组安装计划已使用，请创建新计划")
	}
	p.planning = planningInvalid
	p.incoming = map[string]string{}
	p.refreshed = map[string]bool{}
	p.versionOverlaps = map[string]string{}
	p.skipped = map[string]bool{}
	seen, components := map[string]bool{}, map[string]bool{}
	var rootKey string
	if len(items) > 0 {
		rootKey = items[0].Component.PackageKey
		if err := p.GuardRemote(rootKey); err != nil {
			return nil, nil, err
		}
	}
	var records []domain.File
	var firstConflict *contract.InstallConflictDTO
	batchTargets := make([][]installTarget, len(items))
	for _, item := range items {
		if err := domain.Check(ctx); err != nil {
			return nil, nil, err
		}
		if err := p.checkInstallComponent(item, rootKey, components); err != nil {
			return nil, nil, err
		}
	}
	batch := p.installConflictBatch(rootKey, items, components)
	for i, item := range items {
		targets, conflict, err := p.inspectComponentTargets(ctx, item, batch, seen, accepted, decisions)
		if err != nil {
			return nil, nil, err
		}
		batchTargets[i] = targets
		if firstConflict == nil {
			firstConflict = conflict
		}
	}
	if err := validateTargetTree(seen); err != nil {
		return nil, nil, err
	}
	if firstConflict != nil {
		clear(p.checks)
		p.planning = planningConflict
		return nil, firstConflict, nil
	}
	p.trackMarketKey(rootKey)
	for i, targets := range batchTargets {
		if err := domain.Check(ctx); err != nil {
			return nil, nil, err
		}
		p.trackMarketKey(items[i].Component.ComponentKey)
		if err := p.planLocalSource(items[i].Component, targets); err != nil {
			return nil, nil, err
		}
		for _, target := range targets {
			if err := domain.Check(ctx); err != nil {
				return nil, nil, err
			}
			if err := p.addInstall(target); err != nil {
				return nil, nil, err
			}
			if !IsConfig(target.rel) {
				records = append(records, target.file)
			}
		}
	}
	for _, file := range p.foreign {
		if components[marketComponent(file)] {
			return nil, nil, fmt.Errorf("安装批次仍需要该文件的原组件，不能覆盖：%s", file.RelativePath)
		}
	}
	if err := p.validateSwitches(); err != nil {
		return nil, nil, err
	}
	p.planning = planningInstallReady
	return records, nil, nil
}

// checkInstallComponent 职责：核对批次身份并预检复用或更新；使用：逐组件检查目标前；边界：同一批仅允许每个来源身份出现一次。
func (p *Plan) checkInstallComponent(item domain.Prepared, rootKey string, components map[string]bool) error {
	c := item.Component
	if rootKey == "" || c.PackageKey != rootKey || c.ComponentKey == "" || components[c.ComponentKey] {
		return fmt.Errorf("安装批次含重复或归属无效的组件：%s", c.ComponentKey)
	}
	for key := range components {
		if domain.SamePackage(key, c.ComponentKey) {
			return fmt.Errorf("安装批次同时包含同一模组的多个版本：%s", c.ComponentKey)
		}
	}
	components[c.ComponentKey] = true
	if c.ReuseExisting {
		if len(item.Files) != 0 {
			return fmt.Errorf("复用组件不能同时写入文件：%s", c.ComponentKey)
		}
		return p.CheckComponentReuse(c.ComponentKey)
	}
	if err := p.GuardRemote(c.ComponentKey); err != nil {
		return err
	}
	if err := p.CheckVersion(c.ComponentKey); err != nil {
		return err
	}
	p.refreshed[c.ComponentKey] = true
	return nil
}

// inspectComponentTargets 职责：逐文件核对归属并绑定已有的冲突决定；使用：整批规划文件之前；边界：存在待确认目标时仍完成其他目标的只读校验。
func (p *Plan) inspectComponentTargets(ctx context.Context, item domain.Prepared, batch installConflictBatch, seen map[string]bool, accepted []contract.InstallConflictDTO, decisions []contract.InstallConflictDecisionDTO) ([]installTarget, *contract.InstallConflictDTO, error) {
	var targets []installTarget
	var firstConflict *contract.InstallConflictDTO
	c := item.Component
	for _, f := range item.Files {
		if err := domain.Check(ctx); err != nil {
			return nil, nil, err
		}
		if f.PackageKey != c.PackageKey || f.ComponentKey != c.ComponentKey {
			return nil, nil, fmt.Errorf("安装文件与组件归属不一致：%s", f.RelativePath)
		}
		target, err := p.inspectInstall(f)
		if err != nil {
			return nil, nil, err
		}
		key := paths.NormalizeForCompare(f.TargetPath)
		if seen[key] {
			if IsConfig(target.rel) {
				continue
			}
			return nil, nil, fmt.Errorf("多个安装文件指向同一目标：%s", f.RelativePath)
		}
		seen[key] = true
		apply, conflict, err := p.resolveInstallTarget(c, target, batch, accepted, decisions)
		if err != nil {
			return nil, nil, err
		}
		if firstConflict == nil {
			firstConflict = conflict
		}
		if apply {
			targets = append(targets, target)
		} else if !IsConfig(target.rel) {
			p.skipped[key] = true
		}
	}
	return targets, firstConflict, nil
}

// validateTargetTree 职责：拒绝批次中同时作为文件和目录的坐标；使用：文件决策完成后；边界：不扫描磁盘。
func validateTargetTree(seen map[string]bool) error {
	for key := range seen {
		for parent := filepath.Dir(key); parent != "." && parent != key; parent = filepath.Dir(parent) {
			if seen[paths.NormalizeForCompare(parent)] {
				return fmt.Errorf("同一安装目标同时被用作文件和目录：%s", key)
			}
			if parent == filepath.Dir(parent) {
				break
			}
		}
	}
	return nil
}

// inspectInstall 职责：识别目标的实际状态与所有者。使用：冲突和来源切换预检。边界：拒绝多个归属、悬空的外来归属和已被第三方改动的受管文件。
func (p *Plan) inspectInstall(f domain.File) (installTarget, error) {
	result := installTarget{file: f}
	rel, err := Relative(p.Root, f.TargetPath)
	if err != nil && !errors.Is(err, errTargetDirectory) {
		return result, err
	}
	result.rel, result.directory = rel, errors.Is(err, errTargetDirectory)
	reported := filepath.FromSlash(f.RelativePath)
	if !filepath.IsLocal(reported) || !paths.Equal(reported, rel) && !paths.Equal(reported, filepath.Join("BepInEx", rel)) ||
		!filepath.IsAbs(f.SourcePath) || f.Tracked == IsConfig(rel) || f.Sha256 == "" {
		return result, fmt.Errorf("安装计划路径、摘要或跟踪状态无效：%s", rel)
	}
	if !result.directory {
		result.before, err = Digest(f.TargetPath)
		if err != nil {
			return result, err
		}
		p.checks[f.TargetPath] = result.before
	}
	if err := p.remember(f.SourcePath, f.Sha256); err != nil {
		return result, err
	}
	if IsConfig(rel) {
		return result, nil
	}
	if err := p.checkBackupTarget(f.TargetPath, remote, "", f.ComponentKey); err != nil {
		result.backupBlockedReason = err.Error()
	}
	key := paths.NormalizeForCompare(f.TargetPath)
	for _, r := range p.localPaths[key] {
		if paused, _ := p.LocalState(r.ItemID); paused {
			continue
		}
		if result.localID != "" {
			return result, fmt.Errorf("目标有多个本机归属：%s", rel)
		}
		result.localID = r.ItemID
	}
	owners := p.marketPaths[key]
	if len(owners) > 1 {
		return result, fmt.Errorf("市场目标有多个归属，不能写入：%s", rel)
	}
	if len(owners) == 1 {
		result.owner = owners[0]
		result.owned = sameMarketIdentity(marketComponent(result.owner), f.ComponentKey)
		if result.directory || result.backupBlockedReason != "" {
			return result, nil
		}
		if _, checked, err := p.CheckMarketFile(result.owner); err != nil {
			return result, err
		} else if !strings.EqualFold(checked, result.before) {
			return result, fmt.Errorf("文件在预检期间发生变化：%s", rel)
		}
	}
	return result, nil
}

// sameMarketIdentity 职责：判断同组件或同一 Thunderstore 模组的不同版本。使用：安装归属和来源备份保护。边界：手动组件只按完整 key 匹配。
func sameMarketIdentity(old, next string) bool {
	return old != "" && (old == next || domain.SamePackage(old, next))
}

// planLocalSource 职责：为本轮接管的本机来源保留完整文件。使用：当前组件的文件冲突已经检查后。边界：路径重叠或可信的完整身份均可定位来源，禁止嵌套接管与同批多个组件争用。
func (p *Plan) planLocalSource(c domain.Component, targets []installTarget) error {
	id := domain.Identity(c.ComponentKey)
	localIDs := map[string]bool{}
	hasTracked := false
	for _, target := range targets {
		if !target.file.Tracked {
			continue
		}
		hasTracked = true
		if target.localID != "" {
			localIDs[target.localID] = true
		}
	}
	if !hasTracked {
		return nil
	}
	if id != "" {
		if err := p.loadNames(); err != nil {
			return err
		}
		for localID, name := range p.localNames {
			if name.matches(c.ComponentKey) {
				for _, row := range p.localFiles[localID] {
					if p.hasCurrentRoot(row.TargetPath) {
						localIDs[localID] = true
						break
					}
				}
			}
		}
	}
	ids := make([]string, 0, len(localIDs))
	for localID := range localIDs {
		ids = append(ids, localID)
	}
	slices.Sort(ids)
	var activeCopies []string
	for _, localID := range ids {
		name := p.localNames[localID]
		if paused, _ := p.LocalState(localID); !paused && name.author != "" && name.name != "" && name.matches(c.ComponentKey) {
			activeCopies = append(activeCopies, name.libraryPath)
		}
	}
	if len(activeCopies) > 1 {
		slices.Sort(activeCopies)
		return fmt.Errorf("模组 %s 有多个启用的本机副本：%s。请先在资源页禁用多余副本，再安装", reuseName(c.ComponentKey), strings.Join(activeCopies, "、"))
	}
	for _, localID := range ids {
		if err := p.planOneLocalSource(c, localID, p.localFiles[localID]); err != nil {
			return err
		}
	}
	return nil
}

// planOneLocalSource 职责：核对单个旧来源并收集其物理备份范围。使用：已定位本机条目后。边界：旧来源所有非配置文件均必须可验证。
func (p *Plan) planOneLocalSource(c domain.Component, id string, rows []em.EnvSyncedFile) error {
	if err := p.guardPendingLocal(id); err != nil {
		return err
	}
	for _, j := range p.journals {
		if j.LocalID != id {
			continue
		}
		if j.Active == remote && sameMarketIdentity(j.ComponentKey, c.ComponentKey) && paths.Equal(j.Root, p.Root) {
			return nil
		}
		return fmt.Errorf("本机模组已有其他来源备份：%s", id)
	}
	for _, j := range p.switches {
		if j.LocalID == id {
			return fmt.Errorf("多个安装组件接管同一个本机模组：%s", id)
		}
	}
	j := &journal{Root: p.Root, Active: remote, LocalID: id, PackageKey: c.PackageKey, ComponentKey: c.ComponentKey}
	for _, r := range rows {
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
	return nil
}

// addInstall 职责：登记已授权的新文件以及被换出的旧归属。使用：组件的来源预检完成后。边界：只移交确认文件的精确登记，保留共享保护。
func (p *Plan) addInstall(t installTarget) error {
	f := t.file
	if f.Tracked {
		p.incoming[paths.NormalizeForCompare(f.TargetPath)] = f.ComponentKey
		if t.owned && marketComponent(t.owner) != f.ComponentKey {
			p.versionOverlaps[marketComponent(t.owner)] = f.ComponentKey
		}
	}
	if p.Switching(f.TargetPath) {
		t.before = ""
	} else if t.localID != "" {
		return fmt.Errorf("本机文件未取得整组件切换范围：%s", t.rel)
	}
	if t.owner.ID != 0 && !t.owned {
		p.foreign = append(p.foreign, t.owner)
	}
	if strings.EqualFold(t.before, f.Sha256) {
		return nil
	}
	return p.queue(change{Path: t.rel, Before: t.before, After: f.Sha256, source: f.SourcePath})
}
