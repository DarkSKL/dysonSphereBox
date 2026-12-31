package environment

// 文件职责：提供模组包预览和依赖检查的 Wails 入口。
// 使用：创作台与环境页通过生成绑定调用只读检查。
// 边界：只读取包、资源库、游戏目录和安装记录，不执行启用、安装或删除。

import (
	"fmt"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	environmentModel "DysonSphereBox/model/environment"
	installedModel "DysonSphereBox/model/modDependence/installed"
)

// ModDependencyItem 描述单条依赖的本机状态。
type ModDependencyItem struct {
	Raw           string `json:"raw"`
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Status        string `json:"status"`
	Source        string `json:"source"`
	LibraryItemID string `json:"libraryItemId"`
}

// ModDependencyReport 汇总 BepInEx 状态和模组依赖状态。
type ModDependencyReport struct {
	BepInExInstalled bool                `json:"bepinexInstalled"`
	BepInExVersion   string              `json:"bepinexVersion"`
	BepInExRequired  string              `json:"bepinexRequired"`
	Items            []ModDependencyItem `json:"items"`
	MissingCount     int                 `json:"missingCount"`
	DisabledCount    int                 `json:"disabledCount"`
}

// InspectModPackage 读取模组包结构，供创作台实时预览。
func (service *EnvironmentManagerService) InspectModPackage(path string) (environment.ModPackageInspection, error) {
	return environment.InspectModSource(path)
}

// CheckModDependencies 职责：比对安装器、客户端库和游戏侧真实文件，返回依赖状态报告。
// 使用：资源页在启用 Mod 前检查所需框架及依赖；边界：不安装依赖，库路径无效时停止检查。
// 逻辑流：1. 核实框架 => 2. 优先读取已安装组件，兼容历史主包 => 3. 索引库和游戏清单 => 4. 比较身份及版本。
func (service *EnvironmentManagerService) CheckModDependencies(required string, dependencies []string) (ModDependencyReport, error) {
	resolver := environment.Resolver{}
	root := resolver.ResolveModRoot()
	report := ModDependencyReport{BepInExRequired: required, Items: []ModDependencyItem{}}
	if root.Path != "" {
		status := bepinexStatus.CheckBepInExStatus(filepath.Dir(envpath.BepInExRoot(root.Path)))
		report.BepInExInstalled, report.BepInExVersion = status.Installed, status.InstalledVersion
	}
	if len(dependencies) == 0 {
		return report, nil
	}

	bepRoot := envpath.BepInExRoot(root.Path)
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return report, err
	}
	files, err := service.currentDependencyFiles(bepRoot)
	if err != nil {
		return report, err
	}
	index := make(environment.ModDependencyIndex)
	if err := service.addInstalledDependencies(index, files.remote, status); err != nil {
		return report, err
	}

	mods, err := service.ListMods("")
	if err != nil {
		return report, err
	}
	for _, mod := range mods {
		if !mod.Supported {
			continue
		}
		modRoot, err := resolver.ResolveLibraryPath("mod", mod.LibraryPath)
		if err != nil {
			return report, err
		}
		paused, _ := status.LocalState(mod.ID)
		enabled := mod.State == environment.EnvironmentStateEnabled && !paused && files.local[mod.ID]
		index.AddFiles(modRoot, mod.ID, enabled, nil, files.sources[mod.ID])
	}
	if bepRoot != "" {
		for _, bucket := range []string{"plugins", "patchers", "monomod"} {
			index.AddFiles(filepath.Join(bepRoot, bucket), "", true, files.managed, nil)
		}
	}

	for _, raw := range dependencies {
		id := environment.ParseModRequirement(raw)
		item := ModDependencyItem{Raw: raw, Owner: id.Owner, Name: id.Name, Version: id.Version}
		item.Status, item.Source, item.LibraryItemID = index.Lookup(id)
		switch item.Status {
		case "disabled":
			report.DisabledCount++
		case "missing", "versionMismatch", "unverified":
			// 保持旧界面的未满足提示，新界面可按每项状态区分缺失、版本不符与证据不足。
			report.MissingCount++
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}

// dependencyFiles 保存当前游戏目录下的依赖证据。
// 职责：按完整组件键、库项和目标路径索引；使用：依赖报告；边界：内容核验失败的来源不计为安装。
type dependencyFiles struct {
	// remote 按完整组件键记录市场文件是否全部可核实。
	remote map[string]bool
	// local 按库项记录所有已同步文件是否仍匹配。
	local map[string]bool
	// managed 记录注册目标及归属目录，避免按裸文件再次识别。
	managed map[string]bool
	// sources 记录每个库项实际同步到游戏侧并仍匹配的来源文件。
	sources map[string]map[string]bool
}

// addInstalledDependencies 职责：本根可核实文件还需有活动稳定引用；使用：依赖报告；边界：历史空组件键仅以本包登记兜底。
func (service *EnvironmentManagerService) addInstalledDependencies(index environment.ModDependencyIndex, present map[string]bool, status modownership.Status) error {
	if len(present) == 0 {
		return nil
	}
	installed, err := registry.ListInstalledPackageKeys()
	if err != nil {
		return err
	}
	active := make(map[string]bool, len(installed))
	for _, key := range installed {
		active[key] = true
	}
	var refs []installedModel.ModInstalledPackageComponent
	if err := core.GLOBAL.DB.Select("package_key", "component_key").Order("component_key, package_key").Find(&refs).Error; err != nil {
		return err
	}
	added := make(map[string]bool)
	for _, ref := range refs {
		key := ref.ComponentKey
		if !added[key] && active[ref.PackageKey] && present[key] && !status.PausedPackage(key) {
			index.AddInstalled(key, "", "", "")
			added[key] = true
		}
	}
	for _, key := range installed {
		if present[key] && !added[key] && !status.PausedPackage(key) {
			index.AddInstalled(key, "", "", "")
		}
	}
	return nil
}

// currentDependencyFiles 职责：批量检查当前根的目标路径和摘要；使用：依赖报告；边界：跨根登记、已修改文件和现有配置均不能证明依赖就绪。
// 逻辑流：先登记已保护的完整目标，再逐组件或库项核对非配置文件；任意缺失或不匹配的文件使该组不可用。
func (service *EnvironmentManagerService) currentDependencyFiles(root string) (dependencyFiles, error) {
	files := dependencyFiles{
		remote: make(map[string]bool), local: make(map[string]bool),
		managed: make(map[string]bool), sources: make(map[string]map[string]bool),
	}
	if !filepath.IsAbs(root) {
		return files, nil
	}
	db := core.GLOBAL.DB
	if db == nil {
		return files, fmt.Errorf("环境管理数据库未初始化")
	}
	var marketFiles []installedModel.ModInstalledFile
	if err := db.Select("package_key", "component_key", "target_path", "relative_path", "sha256").Find(&marketFiles).Error; err != nil {
		return files, err
	}
	var synced []environmentModel.EnvSyncedFile
	if err := db.Select("item_id", "kind", "source_path", "target_path", "target_root_path", "relative_path", "sha256").Where("kind = ?", "mod").Find(&synced).Error; err != nil {
		return files, err
	}
	hashes := make(map[string]string)
	library, libraryErr := (environment.Resolver{}).LibraryRoot("plugins")
	for _, file := range marketFiles {
		key := file.ComponentKey
		if key == "" {
			key = file.PackageKey
		}
		rel, err := modownership.MarketRelative(root, file)
		if modownership.IsConfig(rel) {
			continue
		}
		service.markDependencyManaged(root, file.TargetPath, files.managed)
		valid := err == nil && service.dependencyDigestMatches(file.TargetPath, file.Sha256, hashes)
		service.recordDependencyCheck(files.remote, key, valid)
	}
	for _, file := range synced {
		rel, err := modownership.Relative(root, file.TargetPath)
		if modownership.IsConfig(rel) {
			continue
		}
		service.markDependencyManaged(root, file.TargetPath, files.managed)
		valid := err == nil && envpath.MatchesSyncTarget(file, root) &&
			service.dependencyDigestMatches(file.TargetPath, file.SHA256, hashes)
		service.recordDependencyCheck(files.local, file.ItemID, valid)
		if valid && libraryErr == nil && modownership.CheckLibraryFile(library, file.SourcePath) == nil {
			if files.sources[file.ItemID] == nil {
				files.sources[file.ItemID] = make(map[string]bool)
			}
			files.sources[file.ItemID][paths.NormalizeForCompare(file.SourcePath)] =
				service.dependencyDigestMatches(file.SourcePath, file.SHA256, hashes)
		}
	}
	return files, nil
}

// markDependencyManaged 职责：排除当前根下已有登记的路径和所在模组目录；使用：独立游戏扫描；边界：不把旧根路径收入当前索引。
func (service *EnvironmentManagerService) markDependencyManaged(root, target string, managed map[string]bool) {
	if !filepath.IsAbs(target) || !fileops.IsSubPath(root, target) {
		return
	}
	managed[paths.NormalizeForCompare(target)] = true
	if relative, err := filepath.Rel(root, target); err == nil {
		bucket, within, _ := strings.Cut(filepath.ToSlash(relative), "/")
		if dir, _, nested := strings.Cut(within, "/"); nested {
			managed[paths.NormalizeForCompare(filepath.Join(root, bucket, dir))] = true
		}
	}
}

// recordDependencyCheck 职责：合并同一组件的文件检查；使用：依赖证据索引；边界：后续正确文件不能掩盖先前失败。
func (service *EnvironmentManagerService) recordDependencyCheck(index map[string]bool, key string, valid bool) {
	previous, exists := index[key]
	index[key] = valid && (!exists || previous)
}

// dependencyDigestMatches 职责：按文件完整摘要验证实际内容并复用当次读取；使用：市场文件和本机同步证据；边界：缺少摘要或文件视为不可用。
func (service *EnvironmentManagerService) dependencyDigestMatches(target, expected string, hashes map[string]string) bool {
	if !filepath.IsAbs(target) || expected == "" {
		return false
	}
	key := paths.NormalizeForCompare(target)
	actual, found := hashes[key]
	if !found {
		var err error
		actual, err = modownership.Digest(target)
		if err != nil {
			actual = ""
		}
		hashes[key] = actual
	}
	return strings.EqualFold(actual, expected)
}
