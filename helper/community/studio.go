package community

// 文件职责：组装创作台查询参数、调用请求适配器并规范化空集合。
// 使用：创作台 Wails 查询；边界：仅透传服务端指标，不补算统计数据。

import (
	"context"
	"net/url"
	"strconv"

	api "DysonSphereBox/apiDefinition/community"
	"DysonSphereBox/core/request"
)

// QueryStudioOverview 职责：按已校验输入查询创作台；使用：CommunityService.StudioOverview；边界：会话与缓存控制仅用于请求适配器。
func QueryStudioOverview(ctx context.Context, input api.StudioOverviewRequest) (api.StudioOverview, error) {
	includeOverview := input.IncludeOverview == nil || *input.IncludeOverview
	query := url.Values{
		"page":            {strconv.Itoa(input.Page)},
		"pageSize":        {strconv.Itoa(input.PageSize)},
		"kind":            {input.Kind},
		"includeOverview": {strconv.FormatBool(includeOverview)},
	}
	if input.Keyword != "" {
		query.Set("keyword", input.Keyword)
	}
	result, err := DoJSON[api.StudioOverview](ctx, api.StudioOverviewAPI, request.Input{
		SessionKey: input.SessionKey, Query: query, Force: input.Force, SnapshotOnly: input.SnapshotOnly,
	})
	result.Dates7d = nonNilSlice(result.Dates7d)
	result.Works.List = nonNilSlice(result.Works.List)
	for i := range result.Works.List {
		item := &result.Works.List[i]
		item.Daily7d = nonNilSlice(item.Daily7d)
	}
	if overview := result.Overview; overview != nil {
		overview.TopStorageConsumers = nonNilSlice(overview.TopStorageConsumers)
		overview.TypeBreakdown = nonNilSlice(overview.TypeBreakdown)
		overview.Timeline30d = nonNilSlice(overview.Timeline30d)
		overview.Timeline6m = nonNilSlice(overview.Timeline6m)
		overview.RejectedQueue = nonNilSlice(overview.RejectedQueue)
	}
	return result, err
}

// nonNilSlice 职责：保留切片中的现有数据；使用：创作台响应规范化；边界：缺省切片序列化为 []。
func nonNilSlice[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// InvalidStudioInput 职责：生成稳定的参数错误；使用：创作台 Wails 入参校验；边界：仅传递本地文案。
func InvalidStudioInput(message string) error {
	return failure("invalid", message)
}
