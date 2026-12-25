package community

// 文件职责：读取登录引导与个人主页聚合数据。
// 使用：CommunityService 及登录预热；边界：参数归一化后再进入会话快照。

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"DysonSphereBox/apiDefinition/community/pages"
	"DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
)

// QueryBootstrap 职责：读取登录后共用的数据；使用：会话引导和预热；边界：仅允许已验证账号。
func QueryBootstrap(ctx context.Context, input forum.SessionRequest) (pages.Bootstrap, error) {
	var age time.Duration
	out, err := DoJSON[pages.Bootstrap](ctx, pages.BootstrapAPI, request.Input{
		SessionKey: input.SessionKey, Force: input.Force, SnapshotOnly: input.SnapshotOnly, SnapshotAge: &age,
	})
	out.SnapshotAgeMs = max(0, age.Milliseconds())
	out.ForumCategories = nonNilSlice(out.ForumCategories)
	if err == nil {
		// 首次引导直接填充前端论坛仓库，同步本机校验可避免首次上传仍使用默认限额。
		out.ForumLimits = forumHelper.CacheLimits(input.SessionKey, out.ForumLimits)
	}
	return out, err
}

// QueryProfileOverview 职责：查询本人档案及帖子分页；使用：个人主页；边界：仅接受本人作品的合法状态。
func QueryProfileOverview(ctx context.Context, input forum.MyPostListRequest) (pages.ProfileOverview, error) {
	if input.Status == "" {
		input.Status = "all"
	}
	switch input.Status {
	case "all", "published", "pending", "rejected", "withdrawn", "hidden":
	default:
		return pages.ProfileOverview{}, failure("invalid", "帖子状态无效")
	}
	if input.PageSize <= 0 {
		input.PageSize = 20
	}
	out, err := DoJSON[pages.ProfileOverview](ctx, pages.ProfileOverviewAPI, request.Input{
		SessionKey: input.SessionKey, Force: input.Force, SnapshotOnly: input.SnapshotOnly,
		Query: url.Values{
			"postPage": {strconv.Itoa(max(1, input.Page))}, "postPageSize": {strconv.Itoa(min(50, input.PageSize))},
			"postStatus": {input.Status},
		},
	})
	out.MyPosts.List = nonNilSlice(out.MyPosts.List)
	return out, err
}
