package modownership

// 文件职责：核验旧组件退出和来源备份的继承关系。
// 使用：安装器计算引用和目标差异后调用，物理移除与新版本写入属于同一事务。
// 边界：只操作当前游戏根中摘要可证明且不再保留的文件。

import (
	"fmt"
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// RetireVersions 职责：登记旧版本的安全移除、备份迁移和最终退出后的原来源恢复。使用：PrepareInstall 成功后、Apply 之前。边界：交叠目标、配置和其他仍有效的归属不会被删除。
// 逻辑流：核对版本映射 => 按实际归属与摘要移除旧文件 => 迁移或恢复持有的来源备份 => 在提交时复核旧引用确实已释放。
func (p *Plan) RetireVersions(files []im.ModInstalledFile, replacements map[string]string, dropped []string) error {
	if p.ctx != nil || p.planning != planningIdle && p.planning != planningInstallReady {
		return fmt.Errorf("旧版本计划尚未就绪或已处理")
	}
	p.planning = planningInvalid
	p.retiring = map[string]bool{}
	for old, next := range replacements {
		if old == next || domain.Identity(old) == "" || !sameMarketIdentity(old, next) {
			return fmt.Errorf("旧组件与新版本身份不一致：%s", old)
		}
		p.retiring[old] = true
	}
	for old, next := range p.versionOverlaps {
		if replacements[old] != next {
			return fmt.Errorf("安装目标仍由旧组件登记，缺少版本迁移：%s", old)
		}
	}
	for _, key := range dropped {
		if key != "" {
			p.retiring[key] = true
		}
	}
	for key := range p.retiring {
		if err := p.guardPendingRemote(key); err != nil {
			return err
		}
		p.trackMarketKey(key)
	}
	for _, file := range files {
		if err := p.retireFile(file); err != nil {
			return err
		}
	}
	for _, j := range p.journals {
		nextComponent := replacements[j.ComponentKey]
		nextPackage := replacements[j.PackageKey]
		droppedComponent := p.retiring[j.ComponentKey] && nextComponent == ""
		if !droppedComponent && nextComponent == "" && nextPackage == "" && !p.refreshed[j.PackageKey] {
			continue
		}
		if !paths.Equal(j.Root, p.Root) {
			return fmt.Errorf("来源备份属于其他游戏目录，请切回原目录：%s", j.ComponentKey)
		}
		if j.Active != remote {
			return fmt.Errorf("旧市场组件已被本机来源暂停：%s", j.ComponentKey)
		}
		if droppedComponent {
			if err := p.restoreSource(j); err != nil {
				return err
			}
			continue
		}
		next := *j
		if nextComponent != "" {
			next.ComponentKey = nextComponent
		}
		if nextPackage != "" {
			next.PackageKey = nextPackage
		}
		p.migrate[j.id] = next
	}
	p.planning = planningRetirementReady
	return nil
}

// retireFile 职责：确认给定文件对应当前有效的旧清单，验证目标仍可安全删除。使用：版本替换及依赖最后一次释放。边界：只向写入计划登记独占且仍存在的非配置文件。
func (p *Plan) retireFile(file im.ModInstalledFile) error {
	component := marketComponent(file)
	if !p.retiring[component] && !p.refreshed[component] {
		return fmt.Errorf("旧文件未随组件退出：%s", file.RelativePath)
	}
	key := paths.NormalizeForCompare(file.TargetPath)
	if p.incoming[key] != "" || p.skipped[key] {
		return nil
	}
	registered, shared := false, false
	for _, owner := range p.marketPaths[key] {
		if sameMarketRecord(owner, file) {
			registered = true
		}
		if owner.ID != file.ID && !p.retiring[marketComponent(owner)] {
			shared = true
		}
	}
	if !registered {
		return fmt.Errorf("旧文件归属已变化：%s", file.RelativePath)
	}
	if shared {
		return nil
	}
	if !p.retiring[component] && len(p.refs[component]) > 1 {
		return fmt.Errorf("旧文件仍被其他模组共享，不能移除：%s", file.RelativePath)
	}
	if p.OldGameTarget(file.TargetPath) {
		return fmt.Errorf("旧文件属于其他游戏目录：%s", file.RelativePath)
	}
	rel, hash, err := p.CheckMarketFile(file)
	if err != nil {
		return err
	}
	if i, found := p.writeIndex[paths.NormalizeForCompare(rel)]; found && p.writes.Files[i].After == "" && strings.EqualFold(p.writes.Files[i].Before, hash) {
		return nil
	}
	return p.remove(rel, hash)
}

// checkRetiredReferences 职责：核对退役范围并确定备份的新承载包。使用：业务落库回调完成后。边界：同一事务内验证引用、重复目标退役和移交证据，失败时撤销文件与登记。
func (p *Plan) checkRetiredReferences(tx *gorm.DB) error {
	for key := range p.retiring {
		var count int64
		if err := tx.Model(&im.ModInstalledPackageComponent{}).Where("component_key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("旧组件仍有安装引用，不能退役：%s", key)
		}
	}
	if len(p.uninstallDuplicatePaths) > 0 {
		var targets []string
		if err := tx.Model(&im.ModInstalledFile{}).Pluck("target_path", &targets).Error; err != nil {
			return err
		}
		for _, path := range targets {
			if target := p.uninstallDuplicatePaths[paths.NormalizeForCompare(path)]; target != "" {
				return fmt.Errorf("同路径的市场文件登记尚未全部退役，已撤销卸载：%s", target)
			}
		}
	}
	for id, next := range p.migrate {
		owner, err := p.backupOwnerAfterSave(tx, next)
		if err != nil {
			return err
		}
		next.PackageKey = owner
		p.migrate[id] = next
	}
	return nil
}

// backupOwnerAfterSave 职责：从已保存的引用和文件登记解析备份承载根包。使用：升级或卸载移交提交前。边界：只接受当前游戏的稳定引用，优先让备份与仍受管理的文件同属一个根包。
func (p *Plan) backupOwnerAfterSave(tx *gorm.DB, next journal) (string, error) {
	refs := tx.Model(&im.ModInstalledPackageComponent{}).Select("package_key").Where("component_key = ?", next.ComponentKey)
	var roots []im.ModInstalledPackage
	if err := tx.Select("package_key", "install_manifest").Where("package_key IN (?)", refs).
		Where("install_state = ? OR install_state = '' OR install_state IS NULL", installstate.StateInstalled).
		Order("package_key").Find(&roots).Error; err != nil {
		return "", err
	}
	if len(roots) == 0 {
		return "", fmt.Errorf("组件 %s 没有可核实的剩余根包引用，已保留原来源备份", reuseName(next.ComponentKey))
	}
	owners := make(map[string]bool, len(roots))
	for _, root := range roots {
		gameRoot, err := domain.InstalledRoot(root.InstallManifest)
		if err != nil || gameRoot != "" && !paths.Equal(gameRoot, next.Root) {
			return "", fmt.Errorf("组件 %s 的引用包 %s 游戏目录证据不一致，已保留原来源备份", reuseName(next.ComponentKey), reuseName(root.PackageKey))
		}
		owners[root.PackageKey] = true
	}
	var files []im.ModInstalledFile
	if err := tx.Select("package_key", "target_path", "relative_path").Where(
		"component_key = ? OR ((component_key = '' OR component_key IS NULL) AND package_key = ?)", next.ComponentKey, next.ComponentKey).
		Find(&files).Error; err != nil {
		return "", err
	}
	holders := make(map[string]bool)
	for _, file := range files {
		if !owners[file.PackageKey] {
			return "", fmt.Errorf("组件 %s 的文件仍登记在未经核实的根包 %s 下，已保留原来源备份", reuseName(next.ComponentKey), reuseName(file.PackageKey))
		}
		if _, err := MarketRelative(next.Root, file); err != nil {
			return "", fmt.Errorf("核对组件 %s 的备份承载文件：%w", reuseName(next.ComponentKey), err)
		}
		holders[file.PackageKey] = true
	}
	if len(holders) == 0 {
		holders = owners
	}
	if holders[next.PackageKey] {
		return next.PackageKey, nil
	}
	for _, root := range roots {
		if holders[root.PackageKey] {
			return root.PackageKey, nil
		}
	}
	return "", fmt.Errorf("无法核实组件 %s 的来源备份承载包", reuseName(next.ComponentKey))
}
