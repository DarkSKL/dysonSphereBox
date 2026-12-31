package thunderstoreview

// 文件职责：封装 Thunderstore 原始包版本到统一市场 DTO 的转换规则。
// 使用：marketplace 根包在列表分页和按 key 解析包时调用，用于生成前端与安装器共同使用的 Remote DTO。
// 边界：只转换数据形状，不加载远端索引、不读写缓存、不判断列表分页和搜索关键字。

import (
	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	thunderstoreAPI "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	artifactConstant "DysonSphereBox/constant/modDependence/artifact"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"strings"
)

// Remote 职责：复用已解析的依赖转换指定版本。使用：市场列表、精确查询和更新。边界：指定版本的 active 策略由调用方决定。
func (i *Index) Remote(pkg thunderstoreAPI.Package, version thunderstoreAPI.Version) modDependenceResponse.RemoteModPackageDTO {
	dependencies := make([]modDependenceResponse.RemoteModDependencyDTO, 0, len(version.Dependencies))
	for _, dependency := range version.Dependencies {
		resolved, ok := i.deps[dependency]
		if !ok {
			resolved = i.parseDependency(dependency)
		}
		dependencies = append(dependencies, resolved)
	}
	return modDependenceResponse.RemoteModPackageDTO{
		Key:                 PackageKey(pkg, version),
		Source:              sourceConstant.ModSourceThunderstore,
		SourcePackageID:     fullName(pkg),
		Namespace:           pkg.Owner,
		Name:                pkg.Name,
		DisplayName:         pkg.Name,
		Version:             version.VersionNumber,
		Description:         version.Description,
		Author:              pkg.Owner,
		DownloadURL:         version.DownloadURL,
		PackageURL:          pkg.PackageURL,
		CoverURL:            version.Icon,
		DownloadCount:       version.Downloads,
		DependencyCount:     int64(len(version.Dependencies) + 1),
		PackageSize:         version.FileSize,
		Tags:                append([]string(nil), pkg.Categories...),
		Trustworthiness:     pkg.RatingScore,
		UpdateTime:          version.DateCreated,
		Deprecated:          pkg.IsDeprecated,
		ArtifactKind:        artifactConstant.ArtifactKindRemoteZip,
		Dependencies:        dependencies,
		RawDependencySource: "thunderstore",
	}
}

// 职责：跨所有包名分界查找唯一的精确版本。使用：索引构建与 DTO 转换。边界：无精确版本时保留最长包名的历史兼容，歧义只保留原声明。
func (i *Index) parseDependency(raw string) modDependenceResponse.RemoteModDependencyDTO {
	dep := modDependenceResponse.RemoteModDependencyDTO{
		Source: sourceConstant.ModSourceThunderstore, ArtifactKind: artifactConstant.ArtifactKindRemoteZip, Raw: raw,
	}
	fallback, exact := dep, dep
	sawPrefix := false
	for end := len(raw); end > 0; {
		cut := strings.LastIndexByte(raw[:end], '-')
		if cut < 0 {
			break
		}
		prefix, version := raw[:cut], raw[cut+1:]
		end = cut
		candidates := i.prefixes[strings.ToLower(prefix)]
		for _, id := range candidates {
			pack := i.packages[id]
			_, selected, ok := i.Exact(PackageKey(pack, thunderstoreAPI.Version{VersionNumber: version}))
			if !ok {
				continue
			}
			if exact.Key != "" {
				return dep
			}
			setDependency(&exact, pack, fullName(pack), version)
			if selected.IsActive {
				exact.Description, exact.DownloadURL = selected.Description, selected.DownloadURL
			}
		}
		if sawPrefix {
			continue
		}
		// 已下架的框架历史版本仍可通过其固定来源身份识别。
		if owner, name, ok := strings.Cut(prefix, "-"); ok && domain.IsBepInEx(owner, name) {
			setDependency(&fallback, thunderstoreAPI.Package{Owner: owner, Name: name}, prefix, version)
			sawPrefix = true
		} else if len(candidates) > 0 {
			if len(candidates) == 1 {
				pack := i.packages[candidates[0]]
				setDependency(&fallback, pack, fullName(pack), version)
			}
			sawPrefix = true
		}
	}
	if exact.Key != "" {
		return exact
	}
	if sawPrefix {
		return fallback
	}
	// 索引中缺失且形状明确的名字仍可由已安装清单离线恢复。
	parts := strings.Split(raw, "-")
	if len(parts) == 3 {
		pack := thunderstoreAPI.Package{Owner: parts[0], Name: parts[1]}
		setDependency(&dep, pack, fullName(pack), parts[2])
	}
	return dep
}

// 职责：将已识别的依赖身份填入 DTO。使用：目录命中及历史兼容。边界：无效版本保留 Raw，不构造伪 key。
func setDependency(dep *modDependenceResponse.RemoteModDependencyDTO, pkg thunderstoreAPI.Package, full, version string) {
	key := PackageKey(pkg, thunderstoreAPI.Version{VersionNumber: version})
	if domain.Identity(key) == "" {
		return
	}
	dep.Key, dep.SourceDependencyID = key, full
	dep.Namespace, dep.Name, dep.DisplayName, dep.Version = pkg.Owner, pkg.Name, pkg.Name, version
	dep.PackageURL, dep.Deprecated = pkg.PackageURL, pkg.IsDeprecated
}
