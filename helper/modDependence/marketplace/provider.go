package marketplace

// 文件职责：提供统一 Mod 市场 Provider 分派入口与远端包 key 解析能力。
// 使用：由 MarketplaceService 查询远端包列表，或安装器按依赖 key 回查 Thunderstore 包详情时调用。
// 边界：只分派 Thunderstore 和手动来源，不访问本项目服务器、不安装文件或写安装记录。

import (
	"context"
	"fmt"

	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/marketplace/contract"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
)

// ListRemotePackages 按来源返回统一 Mod 包分页数据。
// 职责：按统一来源分派市场 Provider 并返回统一分页 DTO。
// 使用：MarketplaceService 的加载和刷新方法调用。
// 边界：Thunderstore 使用全量缓存后在本地分页；manual 当前返回空列表。
// 逻辑流：1. 归一化查询参数 => 2. 按 Source 分派 Provider => 3. Thunderstore 本地分页 => 4. 返回统一 RemotePackageListData。
func ListRemotePackages(ctx context.Context, query contract.RemotePackageQuery) (modDependenceResponse.RemotePackageListData, error) {
	query = normalizeRemotePackageQuery(query)
	switch query.Source {
	case sourceConstant.ModSourceThunderstore:
		return listThunderstoreRemotePackages(ctx, query)
	case sourceConstant.ModSourceManual:
		return modDependenceResponse.RemotePackageListData{
			List:     []modDependenceResponse.RemoteModPackageDTO{},
			Total:    0,
			Page:     query.Page,
			PageSize: query.PageSize,
			Source:   query.Source,
		}, nil
	default:
		return modDependenceResponse.RemotePackageListData{}, fmt.Errorf("unsupported mod source: %s", query.Source)
	}
}

// ResolveLatestRemotePackage 职责：解析指定身份的最新 active 包。使用：市场单包查询及旧安装入口。边界：批量查询使用 LoadIndex 复用同一个索引。
func ResolveLatestRemotePackage(ctx context.Context, namespace, name string) (*modDependenceResponse.RemoteModPackageDTO, error) {
	index, err := thunderstoreindex.LoadIndex(ctx, true)
	if err != nil {
		return nil, err
	}
	pack, version, ok := index.Latest(namespace, name)
	if !ok {
		return nil, fmt.Errorf("Thunderstore 包没有可用版本：%s-%s", namespace, name)
	}
	result := index.Remote(pack, version)
	return &result, nil
}

// ResolveRemotePackage 职责：按完整 key 查询指定版本。使用：市场详情和历史恢复。边界：保留查询 inactive 版本的能力。
func ResolveRemotePackage(ctx context.Context, key string) (*modDependenceResponse.RemoteModPackageDTO, error) {
	if domain.Identity(key) == "" {
		return nil, fmt.Errorf("无效的 Thunderstore 包 key：%q", key)
	}
	index, err := thunderstoreindex.LoadIndex(ctx, true)
	if err != nil {
		return nil, err
	}
	pack, version, ok := index.Exact(key)
	if !ok {
		return nil, fmt.Errorf("找不到 Thunderstore 版本：%q", key)
	}
	result := index.Remote(pack, version)
	return &result, nil
}

// normalizeRemotePackageQuery 归一化市场查询参数。
// 职责：为来源、页码和分页大小提供稳定默认值与上限。
// 使用：ListRemotePackages 分派 Provider 前调用。
// 边界：不修改关键字和缓存策略；只返回新的查询值。
func normalizeRemotePackageQuery(query contract.RemotePackageQuery) contract.RemotePackageQuery {
	if query.Source == "" {
		query.Source = sourceConstant.ModSourceThunderstore
	}
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 10
	}
	if query.PageSize > 100 {
		query.PageSize = 100
	}
	return query
}
