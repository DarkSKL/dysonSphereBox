package registry

// 文件职责：查询稳定安装的根包键和可复用的活动组件。
// 使用：市场列表、依赖解析和环境检查读取已安装登记。
// 边界：通过安装器共享入口读取数据库，不写进度、不扫描游戏文件。

import (
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/modDependence/installed"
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
