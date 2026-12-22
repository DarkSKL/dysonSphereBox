package installstore

// 文件职责：读取普通 Mod 依赖复用所需的已安装组件快照。
// 使用：artifactresolve 在展开依赖前调用，按本地真实版本建立组件关联。
// 边界：只读取稳定主包及当前重装包安装前的有效引用，不查询市场、不修改组件记录。

import (
	installConstant "DysonSphereBox/constant/modDependence/install"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/installer/shared"
	v2Artifact "DysonSphereBox/helper/modDependence/installer/v2/artifact"
	"DysonSphereBox/helper/modDependence/installer/v2/sessionstate"
	"DysonSphereBox/helper/modDependence/modownership"
	installedModel "DysonSphereBox/model/modDependence/installed"
	"encoding/json"
	"gorm.io/gorm"
	"strings"
)

// InstalledThunderstoreComponents 返回按 Owner-Name 索引的本地组件快照。
// 职责：保留实际安装版本、组件 key 和依赖清单，避免复用时关联到远端最新版本。
// 使用：没有指定重装会话时读取全局稳定组件。
// 边界：只包含稳定主包引用的组件；历史重复版本优先选择最近更新的组件，查询失败返回错误。
func InstalledThunderstoreComponents() (map[string]v2Artifact.Artifact, error) {
	return InstalledThunderstoreComponentsForPackage("")
}

// InstalledThunderstoreComponentsForPackage 职责：按主包选择可复用的已安装组件，优先保留重装前实际使用的版本。
// 使用：依赖解析在主包已转为运行中后调用，避免同版本修复重新选择远端最新依赖。
// 边界：旧快照只提供候选键，必须仍有关联和组件记录，暂停项和其他未完成会话均不可复用。
// 逻辑流：1. 读取暂停范围 => 2. 核对当前会话的旧引用 => 3. 用稳定包的组件补全其余身份。
func InstalledThunderstoreComponentsForPackage(packageKey string) (map[string]v2Artifact.Artifact, error) {
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return nil, err
	}
	installed := make(map[string]v2Artifact.Artifact)
	paused := status.PausedKeys()
	if packageKey != "" {
		var current installedModel.ModInstalledPackage
		if err := db.Select("install_manifest").Where("package_key = ? AND install_state = ?", packageKey, installConstant.StateRunning).
			Find(&current).Error; err != nil {
			return nil, err
		}
		var manifest sessionstate.Manifest
		if len(current.InstallManifest) > 0 {
			if err := json.Unmarshal(current.InstallManifest, &manifest); err != nil {
				return nil, err
			}
		}
		previous := manifest.PreviousPackage
		if previous != nil && (previous.InstallState == "" || previous.InstallState == string(installConstant.StateInstalled)) &&
			manifest.CleanedAt == "" && len(manifest.PreviousPackageComponents) > 0 {
			query := db.Where("mod_installed_packages.package_key = ? AND mod_installed_packages.install_state = ? AND mod_installed_components.component_key IN ?",
				packageKey, installConstant.StateRunning, manifest.PreviousPackageComponents)
			if err := addReferencedComponents(query, paused, installed); err != nil {
				return nil, err
			}
		}
	}
	stable := db.Where("(mod_installed_packages.install_state = ? OR mod_installed_packages.install_state = '' OR mod_installed_packages.install_state IS NULL)", installConstant.StateInstalled)
	if err := addReferencedComponents(stable, paused, installed); err != nil {
		return nil, err
	}
	return installed, nil
}

// addReferencedComponents 职责：从限定主包范围的查询中补充未选定的 Thunderstore 组件。
// 使用：重装前引用和其他稳定包共用相同的关联与暂停过滤。边界：同一来源身份优先保留先选中的版本。
func addReferencedComponents(query *gorm.DB, paused []string, installed map[string]v2Artifact.Artifact) error {
	var components []installedModel.ModInstalledComponent
	query = query.Model(&installedModel.ModInstalledComponent{}).Distinct("mod_installed_components.*").
		Joins("JOIN mod_installed_package_components ON mod_installed_package_components.component_key = mod_installed_components.component_key").
		Joins("JOIN mod_installed_packages ON mod_installed_packages.package_key = mod_installed_package_components.package_key").
		Where("lower(mod_installed_components.source) = ?", string(sourceConstant.ModSourceThunderstore))
	if len(paused) > 0 {
		query = query.Where("mod_installed_packages.package_key NOT IN ? AND mod_installed_components.component_key NOT IN ?", paused, paused)
	}
	if err := query.Order("mod_installed_components.updated_at DESC, mod_installed_components.component_key ASC").
		Find(&components).Error; err != nil {
		return err
	}
	for _, component := range components {
		artifact := v2Artifact.FromInstalledComponent(component)
		identity := strings.ToLower(artifactlayout.ModName(artifact.Descriptor()))
		if identity == "" {
			continue
		}
		if _, exists := installed[identity]; !exists {
			installed[identity] = artifact
		}
	}
	return nil
}
