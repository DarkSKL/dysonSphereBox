package modownership

// 文件职责：绑定用户决策与本次读取的冲突快照。
// 使用：远端和兼容手动安装预检；上层只回传实际展示过的快照。
// 边界：不复用同组件其他文件的授权，不按名称或版本显示文本判断归属。

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/installer/contract"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// installConflictBatch 职责：记录完整批次对现有归属的已知影响。使用：生成文件冲突。边界：仅标明明确保留的引用，实际引用退役由登记计划负责。
type installConflictBatch struct {
	root       string
	components map[string]bool
	versions   map[string]string
	// editedRoots 记录可能因某个依赖升级而重算闭包的根包，其旧引用不能直接视为仍有效。
	editedRoots map[string]bool
}

// installConflictBatch 职责：索引明确计划刷新的版本和受影响的引用者。使用：全批次核验组件之后。边界：复用组件不会触发旧版本退役。
func (p *Plan) installConflictBatch(root string, items []domain.Prepared, components map[string]bool) installConflictBatch {
	batch := installConflictBatch{root: root, components: components, versions: map[string]string{}, editedRoots: map[string]bool{}}
	for _, item := range items {
		component := item.Component
		if parsed, ok := domain.ParseThunderstoreKey(component.ComponentKey); ok && !component.ReuseExisting && component.Source == source.ModSourceThunderstore {
			batch.versions[parsed.Identity()] = component.ComponentKey
		}
	}
	for component, roots := range p.refs {
		if batch.replacement(component) != "" {
			for root := range roots {
				batch.editedRoots[root] = true
			}
		}
	}
	return batch
}

// replacement 职责：识别该组件是否有计划刷新的同源版本。使用：判断哪些引用可能退役。边界：作者和包名分别比较，不使用目录名。
func (batch installConflictBatch) replacement(key string) string {
	parsed, ok := domain.ParseThunderstoreKey(key)
	if !ok {
		return ""
	}
	next := batch.versions[parsed.Identity()]
	if next == key {
		return ""
	}
	return next
}

// resolveInstallTarget 职责：核实文件级授权并判断是否纳入安装。使用：实际文件和归属均核验后。边界：旧覆盖决定遇到新保护时重新暂停，跳过仍可继续。
func (p *Plan) resolveInstallTarget(c domain.Component, t installTarget, batch installConflictBatch, accepted []contract.InstallConflictDTO, decisions []contract.InstallConflictDecisionDTO) (bool, *contract.InstallConflictDTO, error) {
	if IsConfig(t.rel) {
		return !t.directory && t.before == "", nil, nil
	}
	f := t.file
	var snapshot *contract.InstallConflictDTO
	for i := len(accepted) - 1; i >= 0; i-- {
		a := &accepted[i]
		if a.PackageKey == f.PackageKey && a.ComponentKey == f.ComponentKey && paths.Equal(a.TargetPath, f.TargetPath) {
			snapshot = a
			break
		}
	}
	blocked := p.overwriteBlockedReason(t, batch)
	if snapshot == nil && !t.directory {
		if blocked == "" && (t.localID != "" || t.owned || t.owner.ID == 0 && t.before == "") {
			return true, nil, nil
		}
		if t.backupBlockedReason == "" && !t.owned && t.localID == "" && strings.EqualFold(t.before, f.Sha256) {
			return false, nil, nil
		}
	}
	conflict, err := p.conflictSnapshot(c, t, blocked)
	if err != nil {
		return false, nil, err
	}
	if snapshot == nil || !sameConflict(*snapshot, *conflict) {
		return false, conflict, nil
	}
	for i := len(decisions) - 1; i >= 0; i-- {
		decision := decisions[i]
		if decision.ComponentKey != f.ComponentKey || decision.TargetPath == "" || !paths.Equal(decision.TargetPath, f.TargetPath) {
			continue
		}
		switch decision.Action {
		case contract.InstallConflictActionSkip:
			return false, nil, nil
		case contract.InstallConflictActionFail:
			return false, nil, fmt.Errorf("用户选择终止安装：%s", t.rel)
		case contract.InstallConflictActionOverwrite:
			if blocked != "" || snapshot.OverwriteBlockedReason != "" {
				return false, conflict, nil
			}
			if !t.owned && t.localID == "" && strings.EqualFold(t.before, f.Sha256) {
				return false, nil, nil
			}
			return true, nil, nil
		default:
			return false, nil, fmt.Errorf("未知的安装冲突选择：%s", decision.Action)
		}
	}
	return false, conflict, nil
}

// overwriteBlockedReason 职责：从实盘和归属证据统一计算不可覆盖原因。使用：冲突快照和旧授权复核。边界：同源升级、未管理文件与本次确可释放的旧引用仍按正常计划处理。
func (p *Plan) overwriteBlockedReason(t installTarget, batch installConflictBatch) string {
	if t.backupBlockedReason != "" {
		return t.backupBlockedReason
	}
	if t.directory {
		return "目标是目录，不能覆盖为模组文件"
	}
	component := marketComponent(t.owner)
	for _, j := range p.journals {
		if j.Active == local && t.localID != "" && j.LocalID == t.localID {
			return fmt.Sprintf("目标 %s 由持有来源备份的本机副本使用，请先禁用该副本以恢复备份", t.rel)
		}
		if t.owner.ID != 0 && !t.owned && j.Active == remote && sameMarketIdentity(j.ComponentKey, component) {
			return fmt.Sprintf("目标 %s 仍由持有来源备份的组件 %s 使用，请先卸载当前版本以恢复备份", t.rel, reuseName(j.ComponentKey))
		}
	}
	if t.owner.ID == 0 {
		return ""
	}
	if t.owned {
		if component == t.file.ComponentKey && t.before != "" && !strings.EqualFold(t.before, t.file.Sha256) && len(p.refs[component]) > 1 {
			return fmt.Sprintf("组件 %s 仍由多个已安装包共享。可跳过保留原件，或先卸载引用该组件的包再重试", reuseName(component))
		}
		return ""
	}
	if batch.components[component] {
		return fmt.Sprintf("本次安装仍需要原组件 %s", reuseName(component))
	}
	if roots, selfOnly := p.retainedConflictRoots(component, batch); len(roots) > 0 {
		if selfOnly && t.owner.PackageKey == component {
			return fmt.Sprintf("已安装的 %s 仍在使用此文件。可跳过保留原件，或先卸载该包再重试", reuseName(component))
		}
		return fmt.Sprintf("原组件 %s 仍由 %s 引用。可跳过保留原件，或先卸载所列引用包再重试", reuseName(component), strings.Join(roots, "、"))
	}
	if t.before == "" {
		return fmt.Sprintf("目标仍由其他组件 %s 登记，不能直接接管", reuseName(component))
	}
	return ""
}

// retainedConflictRoots 职责：列出批次后仍持有原组件的根包，并按完整键识别唯一自身持有。使用：覆盖限制提示。边界：引用闭包会重算的根包由登记层裁定。
func (p *Plan) retainedConflictRoots(component string, batch installConflictBatch) ([]string, bool) {
	if batch.replacement(component) != "" {
		return nil, false
	}
	roots := make(map[string]bool)
	for root := range p.refs[component] {
		roots[root] = true
	}
	receipt, installed := p.packageRoots[component]
	if installed {
		roots[component] = true
	}
	if len(p.refs[component]) == 0 {
		for _, file := range p.marketFiles[component] {
			if _, installed := p.packageRoots[file.PackageKey]; installed {
				roots[file.PackageKey] = true
			}
		}
	}
	var retained []string
	for root := range roots {
		if root == batch.root || batch.replacement(root) == batch.root {
			continue
		}
		if root != component && (batch.editedRoots[root] || batch.replacement(root) != "") {
			continue
		}
		retained = append(retained, reuseName(root))
	}
	slices.Sort(retained)
	selfOnly := installed && receipt.err == nil && (receipt.root == "" || paths.Equal(receipt.root, p.Root)) &&
		len(roots) == 1 && roots[component]
	return retained, selfOnly
}

// sameConflict 职责：匹配待覆盖文件的授权证据；使用：继续安装并兼容旧版冲突快照；边界：目标类型、摘要和归属须相同，覆盖限制另由现场核对。
func sameConflict(a, b contract.InstallConflictDTO) bool {
	return a.PackageKey == b.PackageKey && a.ComponentKey == b.ComponentKey &&
		paths.Equal(a.TargetPath, b.TargetPath) && paths.Equal(a.RelativePath, b.RelativePath) &&
		strings.EqualFold(a.IncomingSha256, b.IncomingSha256) && strings.EqualFold(a.ExistingSha256, b.ExistingSha256) &&
		a.ExistingPackageKey == b.ExistingPackageKey && a.ExistingComponentKey == b.ExistingComponentKey &&
		contract.ConflictTargetKind(a) == contract.ConflictTargetKind(b)
}

// directoryConflictMessage 职责：提供目录占位提示；使用：冲突展示；边界：覆盖许可由目标类型和文件证据决定。
func directoryConflictMessage(rel string) string {
	return fmt.Sprintf("%s 已存在且是目录，请跳过或终止安装", filepath.Base(rel))
}

// conflictSnapshot 职责：记录准确的源与目标证据并补齐可读名称。使用：首次冲突及快照变化时。边界：展示名称不用于授予权限。
func (p *Plan) conflictSnapshot(c domain.Component, t installTarget, blocked string) (*contract.InstallConflictDTO, error) {
	f := t.file
	result := &contract.InstallConflictDTO{
		PackageKey: f.PackageKey, ComponentKey: f.ComponentKey, ComponentName: c.DisplayName, ComponentVersion: c.Version,
		TargetPath: f.TargetPath, RelativePath: f.RelativePath, IncomingSha256: f.Sha256, ExistingSha256: t.before,
		TargetKind: contract.ConflictTargetFile, OverwriteBlockedReason: blocked,
		ExistingPackageKey: t.owner.PackageKey, ExistingComponentKey: t.owner.ComponentKey,
		Message: fmt.Sprintf("%s 的目标文件与安装计划冲突，请选择如何处理", filepath.Base(t.rel)),
	}
	if result.ComponentName == "" {
		result.ComponentName = c.Name
	}
	if t.localID != "" {
		result.ExistingPackageKey = "local:" + t.localID
		result.ExistingComponentKey = result.ExistingPackageKey
	}
	switch {
	case t.directory:
		result.TargetKind = contract.ConflictTargetDirectory
		result.Message = directoryConflictMessage(f.RelativePath)
	case t.before == "":
		result.TargetKind = contract.ConflictTargetMissing
	}
	if t.owner.ID == 0 {
		return result, nil
	}
	var pack im.ModInstalledPackage
	if err := p.db.Where("package_key = ?", t.owner.PackageKey).Take(&pack).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	result.ExistingPackageName = pack.DisplayName
	var component im.ModInstalledComponent
	if err := p.db.Where("component_key = ?", t.owner.ComponentKey).Take(&component).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	result.ExistingComponentName = component.DisplayName
	result.ExistingComponentVersion = component.Version
	return result, nil
}
