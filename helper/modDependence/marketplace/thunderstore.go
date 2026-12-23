package marketplace

// 文件职责：加载 Thunderstore 包索引并转换为统一远端包分页数据。
// 使用：由市场 Provider 在 source=thunderstore 时调用，供前端按关键字、分页和废弃包策略浏览。
// 边界：索引缓存和远端兜底由 thunderstoreindex 负责；本文件不下载 Mod 文件、不写安装记录、不处理冲突。

import (
	"context"
	"math"
	"sort"

	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/marketplace/contract"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
)

// ThunderstoreCatalog 职责：为中文分类和点赞排序交付完整候选集；使用：仅在跨页筛选或重排时调用；边界：沿用原索引、废弃包过滤和关键字匹配，不影响普通分页上限。
func ThunderstoreCatalog(ctx context.Context, keyword string, force bool) ([]modDependenceResponse.RemoteModPackageDTO, error) {
	query := normalizeRemotePackageQuery(contract.RemotePackageQuery{Keyword: keyword, UseCache: !force})
	query.PageSize = math.MaxInt
	page, err := listThunderstoreRemotePackages(ctx, query)
	return page.List, err
}

// listThunderstoreRemotePackages 读取 Thunderstore 包索引并返回统一分页。
// 职责：加载索引、过滤非 DSP Mod、转换统一 DTO 并执行本地分页。
// 使用：ListRemotePackages 在 Source 为 thunderstore 时调用。
// 边界：不下载 Mod 文件，不写安装记录；缓存读取和远端失败兜底由 thunderstoreindex.LoadPackages 处理。
// 逻辑流：1. 加载 Thunderstore 包索引 => 2. 过滤工具/框架/废弃包 => 3. 选择最新 active 版本 => 4. 校验 BepInEx 依赖链 => 5. 转换、搜索过滤并分页。
func listThunderstoreRemotePackages(ctx context.Context, query contract.RemotePackageQuery) (modDependenceResponse.RemotePackageListData, error) {
	index, err := thunderstoreindex.LoadIndex(ctx, query.UseCache)
	if err != nil {
		return modDependenceResponse.RemotePackageListData{}, err
	}

	list := make([]modDependenceResponse.RemoteModPackageDTO, 0, len(index.Packages()))
	for _, pkg := range index.Packages() {
		if err := ctx.Err(); err != nil {
			return modDependenceResponse.RemotePackageListData{}, err
		}
		if thunderstoreview.IsExternalOrFrameworkPackage(pkg) {
			continue
		}
		if pkg.IsDeprecated && !query.IncludeDeprecated {
			continue
		}
		_, version, ok := index.Latest(pkg.Owner, pkg.Name)
		if !ok {
			continue
		}
		if !index.DependsOnBepInEx(pkg, version) {
			continue
		}
		remotePack := index.Remote(pkg, version)
		if matchesPackageKeyword(remotePack, query.Keyword) {
			list = append(list, remotePack)
		}
	}

	sort.SliceStable(list, func(left int, right int) bool {
		return list[left].UpdateTime > list[right].UpdateTime
	})

	total := len(list)
	start, end := pageBounds(total, query.Page, query.PageSize)

	return modDependenceResponse.RemotePackageListData{
		List:     list[start:end],
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
		Source:   query.Source,
	}, nil
}

// 职责：安全计算已归一化的分页切片。使用：普通页面及全量目录。边界：先比较商再相乘，防止极大页码或每页数量溢出。
func pageBounds(total, page, size int) (int, int) {
	offset := page - 1
	if offset > total/size {
		return total, total
	}
	start := offset * size
	return start, start + min(size, total-start)
}
