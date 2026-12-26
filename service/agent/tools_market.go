package agent

// 文件职责：实现资源市场筛选查询的只读 MCP 工具 Handler。
// 使用：search_market_resources；模型通过工具按类型、分类、作者、关键词与排序查询资源市场摘要。
// 边界：只调用 MarketService.SearchResources 的登录态查询，不执行发布、下载、导入或治理操作；结果描述文本视为不可信外部数据。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	h "DysonSphereBox/helper/market"
)

// marketResourceSearchArgs 职责：search_market_resources 工具参数；使用：资源市场筛选查询；边界：全部字段可选，分页与类型在 Handler 中二次校验。
type marketResourceSearchArgs struct {
	// ResourceType 职责：资源类型筛选；使用：资源市场查询；边界：逗号分隔，仅允许 mod、blueprint、save、mecha、shell。
	ResourceType string `json:"resourceType"`
	// CategoryID 职责：资源分类编号；使用：资源市场查询；边界：0 表示不限制分类。
	CategoryID uint `json:"categoryId"`
	// ModCategoryID 职责：模组分类编号；使用：资源市场查询；边界：0 表示不限制模组分类。
	ModCategoryID uint `json:"modCategoryId"`
	// Keyword 职责：搜索关键词；使用：资源市场查询；边界：去除首尾空白后最多 80 个字符。
	Keyword string `json:"keyword"`
	// Sort 职责：排序方式；使用：资源市场查询；边界：空默认 latest，仅允许 latest、likes、downloads、rating。
	Sort string `json:"sort"`
	// AuthorID 职责：作者账号编号；使用：资源市场查询；边界：0 表示不限制作者。
	AuthorID uint `json:"authorId"`
	// Page 职责：页码；使用：分页；边界：从 1 开始，默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～100，默认 20。
	PageSize int `json:"pageSize"`
}

// toolSearchMarketResources 按筛选参数查询当前登录账号可见的资源市场资源摘要。
// 使用：search_market_resources 工具；边界：需要先在界面登录并验证账号，未登录由业务服务拒绝；只读并按字节预算裁剪列表，不返回详情正文与文件内容。
func (s *AgentService) toolSearchMarketResources(ctx context.Context, args json.RawMessage) (any, error) {
	var input marketResourceSearchArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(input.Keyword)
	if utf8.RuneCountInString(keyword) > 80 {
		return nil, errors.New("keyword 不能超过 80 个字符")
	}
	sort := strings.TrimSpace(input.Sort)
	if sort == "" {
		sort = "latest"
	}
	switch sort {
	case "latest", "likes", "downloads", "rating":
	default:
		return nil, errors.New("sort 必须为 latest、likes、downloads 或 rating")
	}
	resourceType := strings.TrimSpace(input.ResourceType)
	if resourceType != "" {
		kinds := strings.Split(resourceType, ",")
		normalized := make([]string, 0, len(kinds))
		for _, kind := range kinds {
			kind = strings.TrimSpace(kind)
			if !h.ValidKind(kind) {
				return nil, errors.New("resourceType 必须为 mod、blueprint、save、mecha 或 shell，可用逗号分隔多个类型")
			}
			normalized = append(normalized, kind)
		}
		resourceType = strings.Join(normalized, ",")
	}
	page := input.Page
	if page == 0 {
		page = 1
	}
	if page < 1 {
		return nil, errors.New("page 必须大于 0")
	}
	pageSize := input.PageSize
	if pageSize == 0 {
		pageSize = 20
	}
	if pageSize < 1 || pageSize > 100 {
		return nil, errors.New("pageSize 必须在 1 到 100 之间")
	}
	if s.Deps.Market == nil {
		return nil, errors.New("资源市场服务不可用")
	}
	result, err := s.Deps.Market.SearchResources(api.ResourceQuery{
		Page:          page,
		PageSize:      pageSize,
		ResourceType:  resourceType,
		CategoryID:    input.CategoryID,
		ModCategoryID: input.ModCategoryID,
		Keyword:       keyword,
		Sort:          sort,
		AuthorID:      input.AuthorID,
	})
	if err != nil {
		return nil, err
	}
	const resultBudgetBytes = 10 * 1024
	const summaryRunes = 160
	items := make([]map[string]any, 0, len(result.List))
	usedBytes := 256
	truncated := false
	for _, resource := range result.List {
		entry := map[string]any{
			"id":               resource.ID,
			"resourceType":     resource.ResourceType,
			"source":           resource.Source,
			"title":            resource.Title,
			"summary":          agentToolkit.Shorten(resource.Summary, summaryRunes),
			"categoryId":       resource.CategoryID,
			"categoryName":     resource.CategoryName,
			"modCategoryNames": resource.ModCategoryNames,
			"tags":             resource.Tags,
			"versionLabel":     resource.VersionLabel,
			"fileName":         resource.FileName,
			"fileSize":         resource.FileSize,
			"author": map[string]any{
				"id":       resource.Author.ID,
				"username": resource.Author.Username,
				"nickName": resource.Author.NickName,
			},
			"downloadCount": resource.DownloadCount,
			"likeCount":     resource.LikeCount,
			"ratingAvg":     resource.RatingAvg,
			"ratingCount":   resource.RatingCount,
			"createdAt":     resource.CreatedAt,
			"updatedAt":     resource.UpdatedAt,
		}
		if resource.ModPackage != nil {
			entry["modPackage"] = map[string]any{
				"buckets":         resource.ModPackage.Buckets,
				"dllCount":        resource.ModPackage.DLLCount,
				"subModCount":     resource.ModPackage.SubModCount,
				"isMultiMod":      resource.ModPackage.IsMultiMod,
				"hasConfig":       resource.ModPackage.HasConfig,
				"bepInExRequired": resource.ModPackage.BepInExRequired,
				"dependencies":    resource.ModPackage.Dependencies,
			}
		}
		encoded, marshalErr := json.Marshal(entry)
		if marshalErr == nil && usedBytes+len(encoded) > resultBudgetBytes {
			truncated = true
			break
		}
		usedBytes += len(encoded)
		items = append(items, entry)
	}
	currentPage := result.Page
	if currentPage < 1 {
		currentPage = page
	}
	currentPageSize := result.PageSize
	if currentPageSize < 1 {
		currentPageSize = pageSize
	}
	return map[string]any{
		"page":      currentPage,
		"pageSize":  currentPageSize,
		"total":     result.Total,
		"hasMore":   int64(currentPage*currentPageSize) < result.Total,
		"items":     items,
		"truncated": truncated,
	}, nil
}
