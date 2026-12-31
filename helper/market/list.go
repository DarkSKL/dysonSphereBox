package market

// 文件职责：构造市场分页读取参数。
// 使用：独立资源列表与市场聚合；边界：只处理已声明的查询条件。

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core/request"
)

// ResourceListInput 职责：验证筛选并规范化分页；使用：市场读取；边界：只有合法类型与排序才能访问上游。
func ResourceListInput(key string, q api.ResourceQuery) (request.Input, error) {
	in := Input(key, 0)
	q.Keyword = strings.TrimSpace(q.Keyword)
	if utf8.RuneCountInString(q.Keyword) > 80 || !slices.Contains([]string{"", "latest", "likes", "downloads", "rating"}, q.Sort) {
		return request.Input{}, Failure("invalid", "关键词过长或排序无效")
	}
	if q.ResourceType != "" {
		for _, kind := range strings.Split(q.ResourceType, ",") {
			if !ValidKind(kind) {
				return request.Input{}, Failure("invalid", "资源类型无效")
			}
		}
	}
	in.Query = Pages(q.Page, q.PageSize, 100)
	for field, v := range map[string]string{"resourceType": q.ResourceType, "sort": q.Sort, "keyword": q.Keyword} {
		if v != "" {
			in.Query.Set(field, v)
		}
	}
	for field, v := range map[string]uint{"categoryId": q.CategoryID, "modCategoryId": q.ModCategoryID, "authorId": q.AuthorID} {
		if v != 0 {
			in.Query.Set(field, strconv.FormatUint(uint64(v), 10))
		}
	}
	return in, nil
}
