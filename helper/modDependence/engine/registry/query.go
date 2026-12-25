package registry

// 文件职责：查询稳定安装及当前游戏目录内的托管路径。
// 使用：市场列表、资源库和依赖解析读取已安装登记。
// 边界：仅兼容查询入口读取全局数据库，不写进度、不扫描游戏文件。

import (
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// ListInstalledPackageKeys 返回活动的已安装根包键。
// 职责：为市场安装状态提供去重后的键；使用：兼容 Wails 查询；边界：排除暂停和临时状态。
func ListInstalledPackageKeys() ([]string, error) {
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	keys := []string{}
	if err := db.Model(&installed.ModInstalledPackage{}).
		Where(stableState, installstate.StateInstalled).Order("package_key ASC").
		Pluck("package_key", &keys).Error; err != nil {
		return nil, err
	}
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return nil, err
	}
	active := keys[:0]
	for _, key := range keys {
		if !status.PausedPackage(key) {
			active = append(active, key)
		}
	}
	return active, nil
}

// InstalledThunderstoreComponents 返回每个模组身份的活动已安装组件。
// 职责：按稳定引用和暂停状态筛选候选，同身份以更新时间排序，保留完整键的历史版本；使用：依赖解析和环境检查；边界：不确认磁盘文件。
func InstalledThunderstoreComponents() (map[string]domain.Component, error) {
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return nil, err
	}
	isStable := strings.ReplaceAll(stableState, "install_state", "mod_installed_packages.install_state")
	var rows []installed.ModInstalledComponent
	query := db.Model(&installed.ModInstalledComponent{}).Distinct("mod_installed_components.*").
		Joins("JOIN mod_installed_package_components ON mod_installed_package_components.component_key = mod_installed_components.component_key").
		Joins("JOIN mod_installed_packages ON mod_installed_packages.package_key = mod_installed_package_components.package_key").
		Where("lower(mod_installed_components.source) = ?", source.ModSourceThunderstore).
		Where(isStable, installstate.StateInstalled)
	if paused := status.PausedKeys(); len(paused) > 0 {
		query = query.Where("mod_installed_packages.package_key NOT IN ? AND mod_installed_components.component_key NOT IN ?", paused, paused)
	}
	err = query.Order("mod_installed_components.updated_at DESC, mod_installed_components.component_key ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.Component)
	for _, row := range rows {
		parsed, ok := domain.ParseThunderstoreKey(row.ComponentKey)
		if !ok {
			continue
		}
		identity := parsed.Identity()
		if _, exists := result[identity]; exists {
			result[row.ComponentKey] = domain.FromInstalledComponent(row)
			continue
		}
		result[identity] = domain.FromInstalledComponent(row)
	}
	return result, nil
}

// currentManagedPaths 职责：限制索引为当前游戏根内的登记；使用：路径与插件目录查询；边界：目录不可用时返回空集合。
func currentManagedPaths(db *gorm.DB) ([]string, error) {
	root, err := modownership.CurrentRoot()
	if err != nil {
		return nil, nil
	}
	var rows []installed.ModInstalledFile
	if err := db.Select("target_path", "relative_path").Find(&rows).Error; err != nil {
		return nil, err
	}
	prefix := strings.TrimRight(paths.NormalizeForCompare(root), "/") + "/"
	result := make([]string, 0, len(rows))
	for _, row := range rows {
		target, inRoot := strings.CutPrefix(paths.NormalizeForCompare(row.TargetPath), prefix)
		if !inRoot {
			continue
		}
		relative := managedRelative(row.RelativePath)
		if relative == "" {
			relative = "bepinex/" + target
		}
		result = append(result, relative)
	}
	return result, nil
}

// managedRelative 职责：统一现行与历史相对路径前缀；使用：摘要和托管索引；边界：空路径保留为空。
func managedRelative(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	relative := strings.TrimLeft(paths.NormalizeForCompare(value), "/")
	if !strings.HasPrefix(relative, "bepinex/") {
		relative = "bepinex/" + relative
	}
	return relative
}
