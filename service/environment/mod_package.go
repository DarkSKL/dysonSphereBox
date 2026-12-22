package environment

// 文件职责：提供模组包预览和依赖检查的 Wails 入口。
// 使用：创作台与环境页通过生成绑定调用只读检查。
// 边界：只读取包、资源库、游戏目录和安装记录，不执行启用、安装或删除。

import (
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/environment"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installstore"
	v2Query "DysonSphereBox/helper/modDependence/installer/v2/query"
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
		status := bepinexStatus.CheckBepInExStatus(filepath.Dir(filepath.Dir(root.Path)))
		report.BepInExInstalled, report.BepInExVersion = status.Installed, status.InstalledVersion
	}
	if len(dependencies) == 0 {
		return report, nil
	}

	// 间接安装的组件不一定存在同名主包；有组件时按真实版本判断，旧主包键不能重新证明另一版本。
	components, err := installstore.InstalledThunderstoreComponents()
	if err != nil {
		return report, err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return report, err
	}
	remote, local, managed, err := service.currentDependencyFiles(normalizeBepInExRoot(root.Path))
	if err != nil {
		return report, err
	}
	index := make(environment.ModDependencyIndex)
	for identity, component := range components {
		if !remote[component.ComponentKey] || status.PausedPackage(component.ComponentKey) {
			delete(components, identity)
			continue
		}
		index.AddInstalled(component.ComponentKey, component.Namespace, component.Name, component.Version)
	}
	installed, err := v2Query.ListInstalledPackageKeys()
	if err != nil {
		return report, err
	}
	for _, key := range installed {
		if !remote[key] || status.PausedPackage(key) {
			continue
		}
		if _, ok := components[modownership.Identity(key)]; !ok {
			index.AddInstalled(key, "", "", "")
		}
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
		enabled := mod.State == environment.EnvironmentStateEnabled && !paused && local[mod.ID]
		index.AddFiles(modRoot, mod.ID, enabled, nil)
	}
	index.AddFiles(root.Path, "", true, managed)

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

// currentDependencyFiles 职责：按当前游戏根核对安装组件和本机资源的实际文件，并标记不能当作外部模组重复识别的目录。
// 使用：依赖检查读取一次两类清单。边界：不触碰其它游戏目录，不重新计算全库哈希，缺少记录或目标不能证明已启用。
// 逻辑流：限定当前根 => 排除托管路径的外部回退 => 检查路径证据和普通文件 => 仅完整的组件或库项可用。
func (service *EnvironmentManagerService) currentDependencyFiles(root string) (remote, local, managed map[string]bool, err error) {
	if !filepath.IsAbs(root) {
		return nil, nil, nil, nil
	}
	var installed []installedModel.ModInstalledFile
	if err := core.GLOBAL.DB.Select("package_key", "component_key", "target_path", "relative_path", "file_size").Find(&installed).Error; err != nil {
		return nil, nil, nil, err
	}
	var synced []environmentModel.EnvSyncedFile
	if err := core.GLOBAL.DB.Select("item_id", "kind", "target_path", "target_root_path", "relative_path", "file_size").Where("kind = ?", "mod").Find(&synced).Error; err != nil {
		return nil, nil, nil, err
	}

	remote, local, managed = make(map[string]bool), make(map[string]bool), make(map[string]bool)
	record := func(present map[string]bool, key, target string, size int64, valid bool) {
		managed[installpath.NormalizeForCompare(target)] = true
		// 登记文件即使缺失，目录中的旧清单也不能让暂停或损坏的来源重新成为已安装项。
		if rel, e := filepath.Rel(filepath.Join(root, "plugins"), target); e == nil && filepath.IsLocal(rel) {
			if folder, _, nested := strings.Cut(filepath.ToSlash(rel), "/"); nested {
				managed[installpath.NormalizeForCompare(filepath.Join(root, "plugins", folder))] = true
			}
		}
		if previous, seen := present[key]; seen && !previous {
			return
		}
		if !valid {
			present[key] = false
			return
		}
		info, e := os.Lstat(target)
		present[key] = e == nil && info.Mode().IsRegular() && (size <= 0 || info.Size() == size)
	}
	for _, file := range installed {
		if !filepath.IsAbs(file.TargetPath) || !fileops.IsSubPath(root, file.TargetPath) {
			continue
		}
		key := file.ComponentKey
		if key == "" {
			key = file.PackageKey
		}
		rel, e := modownership.MarketRelative(root, file)
		if !modownership.IsConfig(rel) {
			record(remote, key, file.TargetPath, file.FileSize, e == nil)
		}
	}
	for _, file := range synced {
		if !filepath.IsAbs(file.TargetPath) || !fileops.IsSubPath(root, file.TargetPath) {
			continue
		}
		rel, e := modownership.Relative(root, file.TargetPath)
		if !modownership.IsConfig(rel) {
			record(local, file.ItemID, file.TargetPath, file.FileSize, e == nil && service.syncedRecordTargetMatchesCurrentRoot(file, root))
		}
	}
	return remote, local, managed, nil
}
