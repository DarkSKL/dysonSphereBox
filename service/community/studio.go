package community

// 文件职责：暴露创作台聚合查询的桌面桥接方法。
// 使用：创作台共享仓库；边界：参数在联网前归一化，统计与授权由服务端裁决。

import (
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/community"
	communityHelper "DysonSphereBox/helper/community"
)

// StudioOverview 职责：验证查询条件并返回概览和作品分页；使用：创作台首读、刷新及筛选；边界：页长上限为 50，搜索词最多 120 个 Unicode 字符。
func (service *CommunityService) StudioOverview(input api.StudioOverviewRequest) (api.StudioOverview, error) {
	input.Page = max(1, input.Page)
	if input.PageSize <= 0 {
		input.PageSize = 12
	}
	input.PageSize = min(50, input.PageSize)
	if input.Kind == "" {
		input.Kind = "all"
	}
	switch input.Kind {
	case "all", "post", "blueprint", "mod", "save", "mecha", "shell":
	default:
		return api.StudioOverview{}, communityHelper.InvalidStudioInput("创作台作品类型无效")
	}
	input.Keyword = strings.TrimSpace(input.Keyword)
	if utf8.RuneCountInString(input.Keyword) > 120 {
		return api.StudioOverview{}, communityHelper.InvalidStudioInput("搜索词不能超过 120 个字符")
	}
	return communityHelper.QueryStudioOverview(service.callerContext(), input)
}
