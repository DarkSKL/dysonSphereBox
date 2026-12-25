package registry

// 文件职责：计算整包安装、同版修补和版本升级的登记差异。
// 使用：上层传入已准备的组件及已确认登记的目标。
// 边界：只读取数据库，不访问目标文件；Save 由上层纳入事务。

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	installstate "DysonSphereBox/constant/modDependence/install"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"gorm.io/gorm"
)

// PlanInstall 计算一次安装完成后的稳定登记。
// 职责：确定版本替换、引用转移和旧文件退役；使用：目标归属已准备后；边界：不变更数据库或磁盘。
// 逻辑流：1. 校验组件和已知目标 => 2. 迁移受影响根包 => 3. 计算引用和文件差异 => 4. 构造提交计划。
func PlanInstall(db *gorm.DB, root string, pack api.RemoteModPackageDTO, items []domain.Prepared, tracked []domain.File) (*Install, error) {
	receipt, err := domain.InstallReceipt(root)
	if err != nil {
		return nil, err
	}
	g, err := loadInventory(db)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	plan := &Install{}
	selected, refreshed, err := g.planComponents(pack.Key, items)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimRight(paths.NormalizeForCompare(root), "/") + "/"
	for _, file := range tracked {
		if !strings.HasPrefix(paths.NormalizeForCompare(file.TargetPath), prefix) {
			return nil, fmt.Errorf("确认登记的文件不在安装根下：%s", file.TargetPath)
		}
	}
	incoming, err := indexTracked(pack.Key, selected, tracked)
	if err != nil {
		return nil, err
	}
	untracked, err := g.untrackedCandidates(root, items, incoming)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		component := item.Component
		key := component.ComponentKey
		if component.ReuseExisting {
			record, changed, err := restoredComponentRecord(g.components[key], component.Dependencies)
			if err != nil {
				return nil, err
			}
			if changed {
				plan.changes.recoveredComponents = append(plan.changes.recoveredComponents, record)
			}
			continue
		}
		record, err := componentRecord(component, g.components[key], untracked[key], now)
		if err != nil {
			return nil, err
		}
		plan.changes.components = append(plan.changes.components, record)
	}
	plan.Replacements, err = g.planReplacements(root, selected, incoming)
	if err != nil {
		return nil, err
	}
	edits, removedRoots, err := g.planRootEdits(&plan.changes, root, receipt, pack, selected, plan.Replacements, now)
	if err != nil {
		return nil, err
	}
	delta := g.changeReferences(&plan.changes, edits, plan.Replacements, now)
	for _, key := range delta.dropped {
		if _, replaced := plan.Replacements[key]; !replaced {
			plan.Dropped = append(plan.Dropped, key)
		}
	}
	fileChanges, err := g.changeFiles(&plan.changes, delta, removedRoots, refreshed, incoming, now)
	if err != nil {
		return nil, err
	}
	plan.Retired, err = fileChanges.retiredFiles()
	if err != nil {
		return nil, err
	}
	return plan, nil
}

// planComponents 职责：核对组件登记并记录本次刷新组件的完整目标集；使用：安装计划；边界：复用组件必须已存在。
func (g *inventory) planComponents(root string, items []domain.Prepared) (map[string]domain.Component, map[string]map[string]bool, error) {
	selected := make(map[string]domain.Component, len(items))
	refreshed := make(map[string]map[string]bool)
	selectedVersions := make(map[string]string)
	for _, item := range items {
		component := item.Component
		key := component.ComponentKey
		if strings.TrimSpace(key) == "" || (component.PackageKey != "" && component.PackageKey != root) {
			return nil, nil, fmt.Errorf("安装组件与根包不一致：%s", key)
		}
		if _, exists := selected[key]; exists {
			return nil, nil, fmt.Errorf("安装方案重复登记组件：%s", key)
		}
		if parsed, ok := domain.ParseThunderstoreKey(key); ok {
			identity := parsed.Identity()
			if previous := selectedVersions[identity]; previous != "" && previous != key {
				return nil, nil, fmt.Errorf("安装方案包含同一模组的多个版本：%s、%s", previous, key)
			}
			selectedVersions[identity] = key
		}
		selected[key] = component
		if component.ReuseExisting {
			if _, exists := g.components[key]; !exists {
				return nil, nil, fmt.Errorf("待复用的组件登记不存在：%s", key)
			}
			continue
		}
		targets := make(map[string]bool, len(item.Files))
		for _, file := range item.Files {
			targets[paths.NormalizeForCompare(file.TargetPath)] = true
		}
		refreshed[key] = targets
	}
	if _, exists := selected[root]; root == "" || !exists {
		return nil, nil, fmt.Errorf("安装方案缺少根组件：%s", root)
	}
	return selected, refreshed, nil
}

// indexTracked 职责：按规范化目标索引上层授权写入；使用：排除即将写入的退役路径；边界：拒绝跨根或重复登记。
func indexTracked(root string, selected map[string]domain.Component, files []domain.File) (map[string]domain.File, error) {
	tracked := make(map[string]domain.File, len(files))
	for _, file := range files {
		component, exists := selected[file.ComponentKey]
		if file.PackageKey != root || !exists || component.ReuseExisting || strings.TrimSpace(file.TargetPath) == "" {
			return nil, fmt.Errorf("登记目标与本次安装组件不一致：%s", file.TargetPath)
		}
		key := paths.NormalizeForCompare(file.TargetPath)
		if _, exists := tracked[key]; exists {
			return nil, fmt.Errorf("安装登记包含重复目标：%s", file.TargetPath)
		}
		tracked[key] = file
	}
	return tracked, nil
}

// untrackedCandidates 职责：保存预检中未接管的候选并保护不同组件的市场归属；使用：刷新稳定组件登记；边界：只记录非配置目标的相对坐标。
func (g *inventory) untrackedCandidates(root string, items []domain.Prepared, tracked map[string]domain.File) (map[string][]string, error) {
	skipped := make(map[string]domain.File)
	for _, item := range items {
		if item.Component.ReuseExisting {
			continue
		}
		for _, file := range item.Files {
			path := paths.NormalizeForCompare(file.TargetPath)
			if file.Tracked && tracked[path].ComponentKey == "" {
				skipped[path] = file
			}
		}
	}
	for _, row := range g.files {
		file := skipped[paths.NormalizeForCompare(row.TargetPath)]
		owner := fileComponent(row)
		if file.ComponentKey != "" && file.ComponentKey != owner && !domain.SamePackage(file.ComponentKey, owner) &&
			file.Sha256 != "" && strings.EqualFold(file.Sha256, row.Sha256) {
			relative, err := domain.UntrackedInstallPath(root, file.TargetPath)
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("目标文件由其他组件 %s 管理，请先卸载其引用包再安装：%s", owner, relative)
		}
	}
	result := make(map[string][]string)
	for _, path := range slices.Sorted(maps.Keys(skipped)) {
		file := skipped[path]
		relative, err := domain.UntrackedInstallPath(root, file.TargetPath)
		if err != nil {
			return nil, err
		}
		result[file.ComponentKey] = append(result[file.ComponentKey], relative)
	}
	return result, nil
}

// planReplacements 职责：按来源身份索引退役的版本；使用：计算引用和文件差异；边界：依赖复用不合并历史版本，孤立文件仅随本次实际接管的同源目标退役。
func (g *inventory) planReplacements(root string, selected map[string]domain.Component, incoming map[string]domain.File) (map[string]string, error) {
	byIdentity := make(map[string]string)
	for key, component := range selected {
		if parsed, ok := domain.ParseThunderstoreKey(key); ok && component.Source == source.ModSourceThunderstore && !component.ReuseExisting {
			byIdentity[parsed.Identity()] = key
		}
	}
	match := func(key string) string {
		parsed, ok := domain.ParseThunderstoreKey(key)
		if !ok {
			return ""
		}
		next := byIdentity[parsed.Identity()]
		if next == key || !domain.SamePackage(key, next) {
			return ""
		}
		return next
	}
	replacements := make(map[string]string)
	for key := range referenceOwners(g.roots) {
		if next := match(key); next != "" {
			replacements[key] = next
		}
	}
	for key, row := range g.packages {
		if next := match(key); next != "" && stable(row) {
			replacements[key] = next
		}
	}
	for _, row := range g.files {
		key := fileComponent(row)
		if next := match(key); next != "" && incoming[paths.NormalizeForCompare(row.TargetPath)].ComponentKey == next {
			replacements[key] = next
		}
	}
	prefix := strings.TrimRight(paths.NormalizeForCompare(root), "/") + "/"
	for _, row := range g.files {
		if replacements[fileComponent(row)] != "" && !strings.HasPrefix(paths.NormalizeForCompare(row.TargetPath), prefix) {
			return nil, fmt.Errorf("待替换组件的文件属于其他游戏目录：%s", row.TargetPath)
		}
	}
	return replacements, nil
}

// planRootEdits 职责：重算当前根包和版本替换涉及的其他根包；使用：引用差异；边界：不修改无关根记录，拒绝覆盖未迁移状态。
func (g *inventory) planRootEdits(c *changes, gameRoot string, receipt []byte, pack api.RemoteModPackageDTO, selected map[string]domain.Component, replacements map[string]string, now time.Time) (map[string]referenceSet, map[string]bool, error) {
	previous, exists := g.packages[pack.Key]
	if exists && !stable(previous) && !staleFailure(previous.InstallState, previous.InstallManifest) {
		return nil, nil, fmt.Errorf("目标包存在未迁移的安装状态：%s", pack.Key)
	}
	record, err := packageRecord(pack, previous, now)
	if err != nil {
		return nil, nil, err
	}
	fileTargets := g.fileTargetsByRoot()
	if err := g.checkInstallRoot(pack.Key, gameRoot, fileTargets[pack.Key]); err != nil {
		return nil, nil, err
	}
	record.InstallManifest = receipt
	c.packages = append(c.packages, record)
	for root, refs := range g.roots {
		for key := range refs {
			if _, included := selected[key]; included {
				if err := g.checkInstallRoot(root, gameRoot, fileTargets[root]); err != nil {
					return nil, nil, err
				}
				break
			}
		}
	}
	selectedRefs := make(referenceSet, len(selected))
	for key := range selected {
		selectedRefs[key] = g.roots[pack.Key][key]
	}
	edits := map[string]referenceSet{pack.Key: selectedRefs}
	removed := make(map[string]bool)
	inherited := make(map[string]referenceSet)
	current := g.inventoryComponents()
	next := maps.Clone(current)
	maps.Copy(next, selected)
	for _, root := range slices.Sorted(maps.Keys(g.roots)) {
		if root == pack.Key {
			continue
		}
		refs := g.roots[root]
		replacement := replacements[root]
		if replacement == "" && !referencesReplacement(refs, replacements) {
			continue
		}
		oldRoot, exists := g.packages[root]
		if !exists || !stable(oldRoot) {
			return nil, nil, fmt.Errorf("受影响的引用包没有稳定登记：%s", root)
		}
		if err := g.checkInstallRoot(root, gameRoot, fileTargets[root]); err != nil {
			return nil, nil, err
		}
		pinned := exactDependencyVersions(oldRoot.Tags, oldRoot.Raw)
		if replacement == "" {
			if pinned && changesPinnedVersion(refs, replacements) {
				return nil, nil, fmt.Errorf("已安装整合包 %s 固定依赖版本，请更新整合包后再替换其组件", root)
			}
			migrated, err := migrateReferences(root, root, refs, current, next, selectedRefs, replacements, now)
			if err != nil {
				return nil, nil, err
			}
			edits[root] = migrated
			continue
		}
		if replacement != pack.Key && (pinned || !domain.SatisfiesThunderstoreMinimum(replacement, root)) {
			return nil, nil, fmt.Errorf("依赖安装不能自动替换独立安装的模组 %s，请先单独处理该模组版本", root)
		}
		edits[root], removed[root] = nil, true
		c.removePackages = append(c.removePackages, root)
		if replacement == pack.Key {
			continue
		}
		migratedRefs, err := migrateReferences(root, replacement, refs, current, next, selectedRefs, replacements, now)
		if err != nil {
			return nil, nil, err
		}
		if inherited[replacement] == nil {
			inherited[replacement] = make(referenceSet)
		}
		mergeReferences(inherited[replacement], migratedRefs)
		if existing, exists := g.packages[replacement]; exists {
			if !stable(existing) && !staleFailure(existing.InstallState, existing.InstallManifest) {
				return nil, nil, fmt.Errorf("更新目标存在未迁移的安装状态：%s", replacement)
			}
			if stable(existing) {
				if err := g.checkInstallRoot(replacement, gameRoot, fileTargets[replacement]); err != nil {
					return nil, nil, err
				}
				continue
			}
			c.removePackages = append(c.removePackages, replacement)
		}
		if _, exists := edits[replacement]; !exists {
			migrated, err := migratedPackage(oldRoot, selected[replacement], now)
			if err != nil {
				return nil, nil, err
			}
			migrated.InstallManifest = receipt
			c.packages = append(c.packages, migrated)
			edits[replacement] = make(referenceSet)
		}
	}
	for key, refs := range inherited {
		if edits[key] == nil {
			edits[key] = maps.Clone(g.roots[key])
		}
		mergeReferences(edits[key], refs)
	}
	return edits, removed, nil
}

// checkInstallRoot 职责：禁止修改仍属于旧游戏根的安装入口及组件；使用：升级和同版修补；边界：无根的历史记录以已有目标路径为证。
func (g *inventory) checkInstallRoot(key, current string, targets []string) error {
	saved, err := domain.InstalledRoot(g.packages[key].InstallManifest)
	if err != nil {
		return fmt.Errorf("模组 %s 的安装根证据无效：%w", key, err)
	}
	if saved != "" && !paths.Equal(saved, current) {
		return fmt.Errorf("模组 %s 属于其他游戏目录：%s", key, saved)
	}
	prefix := strings.TrimRight(paths.NormalizeForCompare(current), "/") + "/"
	for _, target := range targets {
		if !strings.HasPrefix(paths.NormalizeForCompare(target), prefix) {
			return fmt.Errorf("模组 %s 的文件属于其他游戏目录：%s", key, target)
		}
	}
	return nil
}

// referencesReplacement 职责：判断根包是否受组件版本替换影响；使用：确定局部重算范围；边界：按完整组件键比较。
func referencesReplacement(refs referenceSet, replacements map[string]string) bool {
	for key := range refs {
		if _, changed := replacements[key]; changed {
			return true
		}
	}
	return false
}

// changesPinnedVersion 职责：核对整合包依赖的原始版本段；使用：保护已装整合包；边界：同来源身份的大小写规范化可继续。
func changesPinnedVersion(refs referenceSet, replacements map[string]string) bool {
	for key := range refs {
		if next := replacements[key]; next != "" && !domain.SameThunderstoreVersion(key, next) {
			return true
		}
	}
	return false
}

// exactDependencyVersions 职责：识别明确要求完整版本匹配的整合包；使用：保护受升级影响的其他已安装根；边界：兼容历史包只在原始数据保存标签。
func exactDependencyVersions(tagsJSON, raw []byte) bool {
	var tags []string
	_ = json.Unmarshal(tagsJSON, &tags)
	var previous struct{ Tags []string }
	if json.Unmarshal(raw, &previous) == nil {
		tags = append(tags, previous.Tags...)
	}
	return slices.ContainsFunc(tags, func(tag string) bool {
		return strings.EqualFold(strings.TrimSpace(tag), "Modpacks")
	})
}

// staleFailure 职责：识别没有待恢复清单的历史失败登记；使用：允许新计划复用空失败位置；边界：仍带恢复证据的记录交给启动迁移。
func staleFailure(state string, manifest []byte) bool {
	switch strings.TrimSpace(string(manifest)) {
	case "", "{}", "null":
		return state == string(installstate.StateFailed)
	default:
		return false
	}
}
