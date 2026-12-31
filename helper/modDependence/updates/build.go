package updates

// 文件职责：将安装摘要和已加载的 Thunderstore 索引转换为更新列表。
// 使用：InstallerService 单次加载索引后调用 BuildUpdates，也可用于纯数据推导。
// 边界：不访问数据库、缓存、网络或文件系统；不编排安装或记录审计日志。

import (
	"strings"

	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
	"github.com/Masterminds/semver/v3"
)

// BuildUpdates 基于已加载数据构造严格递增的更新列表。
// 职责：按 Owner/Name 匹配安装身份，选择最新 active 版本并复用市场 DTO 转换。
// 使用：服务层传入安装摘要和一次加载的完整索引；返回结果保持安装摘要的顺序。
// 边界：过滤暂停、非 Thunderstore、身份缺失、废弃和框架包，版本无效或未严格递增时跳过。
// 逻辑流：筛选已安装包 => 在现有索引查最新 active 版本 => 校验包和语义版本 => 复用索引转换 DTO。
func BuildUpdates(installed []contract.InstalledPackageSummary, index *thunderstoreview.Index) []PackageUpdate {
	result := make([]PackageUpdate, 0)
	if index == nil {
		return result
	}
	floors := installedVersions(installed)
	for _, local := range installed {
		identity, eligible := installedIdentity(local)
		if !eligible {
			continue
		}
		floor := floors[identity.Identity()]
		pkg, latest, ok := index.Latest(identity.Namespace, identity.Name)
		if !ok || !eligiblePackage(pkg) || floor.blocked {
			continue
		}
		if !floor.accepts(latest.VersionNumber) {
			// 新发布日期可能来自回填的较低版本，继续查找满足安装版本下限的 active 目标。
			var candidates []ts.Version
			for _, candidate := range pkg.Versions {
				if floor.accepts(candidate.VersionNumber) {
					candidates = append(candidates, candidate)
				}
			}
			latest, ok = thunderstoremeta.LatestActiveVersion(candidates)
			if !ok {
				continue
			}
		}
		result = append(result, PackageUpdate{
			PackageKey:     local.PackageKey,
			CurrentVersion: identity.Version,
			LatestVersion:  latest.VersionNumber,
			LatestPackage:  index.Remote(pkg, latest),
		})
	}
	return result
}

// IsUpdateCandidate 职责：判断稳定摘要是否可参与版本查询；使用：服务加载索引前；边界：历史缺字段时读取合法包键，矛盾字段不用于更新。
func IsUpdateCandidate(local contract.InstalledPackageSummary) bool {
	_, eligible := installedIdentity(local)
	return eligible
}

// installedIdentity 职责：解析稳定包的作者、名称及版本；使用：更新检查及更新执行；边界：空字段可从完整键恢复，有冲突则停止。
func installedIdentity(local contract.InstalledPackageSummary) (domain.ThunderstoreKey, bool) {
	key, valid := domain.ParseThunderstoreKey(local.PackageKey)
	if !valid || local.BackedUp || local.Source != string(sourceConstant.ModSourceThunderstore) {
		return domain.ThunderstoreKey{}, false
	}
	for _, pair := range [][2]string{{local.Namespace, key.Namespace}, {local.Name, key.Name}, {local.Version, key.Version}} {
		if saved := strings.TrimSpace(pair[0]); saved != "" && !strings.EqualFold(saved, pair[1]) {
			return domain.ThunderstoreKey{}, false
		}
	}
	return key, true
}

// versionFloor 职责：分别保存同身份稳定入口和共享组件的版本下限；使用：过滤会隐式降级的更新；边界：暂停或无法比较的记录需先处理。
type versionFloor struct {
	rootVersion, componentVersion string
	blocked                       bool
}

// accepts 职责：统一列表和执行的版本比较；使用：挑选更新目标；边界：必须升级独立入口，共享组件可以沿用同一版本。
func (floor versionFloor) accepts(version string) bool {
	return !floor.blocked && thunderstoremeta.IsNewerVersion(version, floor.rootVersion) &&
		!thunderstoremeta.IsNewerVersion(floor.componentVersion, version)
}

// installedVersions 职责：聚合同身份稳定根和共享组件的最高版本；使用：更新列表和执行；边界：以完整来源键为版本依据。
func installedVersions(installed []contract.InstalledPackageSummary) map[string]versionFloor {
	result := make(map[string]versionFloor)
	observe := func(packageKey string, root, paused bool) {
		key, ok := domain.ParseThunderstoreKey(packageKey)
		if !ok {
			return
		}
		id := key.Identity()
		floor := result[id]
		version := key.Version
		current := &floor.componentVersion
		if root {
			current = &floor.rootVersion
		}
		if _, err := semver.NewVersion(version); err != nil || paused {
			floor.blocked = true
		} else if *current == "" || thunderstoremeta.IsNewerVersion(version, *current) {
			*current = version
		}
		result[id] = floor
	}
	for _, local := range installed {
		observe(local.PackageKey, true, local.BackedUp)
		for _, component := range local.Components {
			observe(component.ComponentKey, false, false)
		}
	}
	return result
}

// eligiblePackage 职责：统一远端包的更新资格；使用：列表和执行核验；边界：active 和版本下限由调用方检查。
func eligiblePackage(pkg ts.Package) bool {
	return !pkg.IsDeprecated && !thunderstoreview.IsExternalOrFrameworkPackage(pkg)
}
