package community

// 文件职责：处理社区资源市场搜索。使用：按类型、作者和关键词筛选。边界：只读，不发起下载、导入或发布。

import (
	"context"
	"errors"
	"strings"

	"DysonSphereBox/agent/toolkit"
	marketAPI "DysonSphereBox/apiDefinition/market"
	h "DysonSphereBox/helper/market"
)

// normalizeQuery 职责：规范类型、分页和排序。使用：市场查询之前。边界：类型来自市场自身的合法值集合。
func normalizeQuery(in *marketAPI.ResourceQuery) (err error) {
	if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 80); err != nil {
		return
	}
	if in.Sort, err = toolkit.OneOf(in.Sort, "latest", "sort", "latest", "likes", "downloads", "rating"); err != nil {
		return
	}
	resourceType := strings.TrimSpace(in.ResourceType)
	if resourceType != "" {
		kinds := strings.Split(resourceType, ",")
		for i, kind := range kinds {
			kind = strings.TrimSpace(kind)
			if !h.ValidKind(kind) {
				return errors.New("resourceType 必须为 mod、blueprint、save、mecha 或 shell，可用逗号分隔多个类型")
			}
			kinds[i] = kind
		}
		resourceType = strings.Join(kinds, ",")
	}
	in.ResourceType = resourceType
	in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 20, 100)
	return
}

// ToolSearchMarketResources 职责：读取社区资源摘要。使用：分页查询。边界：只返回公开字段，10 KiB 预算。
func (s Tools) ToolSearchMarketResources() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: toolkit.Require(s.Market != nil, "资源市场服务不可用")}, normalizeQuery, func(_ context.Context, in marketAPI.ResourceQuery) (map[string]any, error) {
		result, err := s.Market.SearchResources(in)
		if err != nil {
			return nil, err
		}
		items, cut := toolkit.BudgetItems(result.List, 10*1024, 256, resourceView)
		return pageResult(result.Page, result.PageSize, in.Page, in.PageSize, result.Total, items, cut), nil
	}, nil)
}

// resourceView 职责：输出资源元数据。使用：按条预算。边界：仅对有 Mod 描述的结果加入包统计。
func resourceView(resource marketAPI.ResourceSummaryDTO) map[string]any {
	entry := map[string]any{
		"id": resource.ID, "resourceType": resource.ResourceType, "source": resource.Source,
		"title": resource.Title, "summary": toolkit.Shorten(resource.Summary, 160),
		"categoryId": resource.CategoryID, "categoryName": resource.CategoryName,
		"modCategoryNames": resource.ModCategoryNames, "tags": resource.Tags,
		"versionLabel": resource.VersionLabel, "fileName": resource.FileName, "fileSize": resource.FileSize,
		"author": map[string]any{
			"id": resource.Author.ID, "username": resource.Author.Username, "nickName": resource.Author.NickName,
		},
		"downloadCount": resource.DownloadCount, "likeCount": resource.LikeCount,
		"ratingAvg": resource.RatingAvg, "ratingCount": resource.RatingCount,
		"createdAt": resource.CreatedAt, "updatedAt": resource.UpdatedAt,
	}
	if resource.ModPackage != nil {
		entry["modPackage"] = map[string]any{
			"buckets": resource.ModPackage.Buckets, "dllCount": resource.ModPackage.DLLCount, "subModCount": resource.ModPackage.SubModCount,
			"isMultiMod": resource.ModPackage.IsMultiMod, "hasConfig": resource.ModPackage.HasConfig, "bepInExRequired": resource.ModPackage.BepInExRequired,
			"dependencies": resource.ModPackage.Dependencies,
		}
	}
	return entry
}
