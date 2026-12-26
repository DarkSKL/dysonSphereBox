package community

// 文件职责：提供社区轮播列表与活动详情的 Wails 业务服务入口。
// 使用：Vue 社区页面通过生成的 CommunityService 绑定调用。
// 边界：本文件仅包含 CommunityService 结构体及其方法；HTTP 执行、校验和错误映射由 helper/community 承接。

import (
	"context"
	"time"

	api "DysonSphereBox/apiDefinition/community"
	"DysonSphereBox/apiDefinition/community/pages"
	"DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core"
	communityHelper "DysonSphereBox/helper/community"
	"DysonSphereBox/helper/system/announcement"
)

// CommunityService 暴露社区首页相关的 Wails 业务方法。
// 职责：向前端提供社区首页轮播与活动详情读取能力，并隔离底层请求细节。
// 使用：由 service/community/enter.go 注册给 Wails，供 frontend/src/services/community/community.ts 调用。
// 边界：不缓存账号凭据或用户状态；可见性与排期裁剪以应用服务器裁定为准。
type CommunityService struct{}

// callerContext 返回应用生命周期取消上下文。
// 职责：使在途网络请求在桌面应用关闭时及时取消。
// 使用：CommunityService 内部网络调用方法复用。
// 边界：无桌面运行时上下文时回退为 context.Background()。
func (service *CommunityService) callerContext() context.Context {
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		return ctx
	}
	return context.Background()
}

// Home 职责：读取轮播和热门帖子；使用：社区首页；边界：排期与帖子分页由同一快照返回。
func (service *CommunityService) Home(input forum.SessionRequest, page, pageSize int) (pages.Home, error) {
	return communityHelper.QueryHome(service.callerContext(), input, page, pageSize)
}

// Bootstrap 职责：聚合登录引导；使用：已验证会话建立；边界：沿用原会话的快照。
func (service *CommunityService) Bootstrap(input forum.SessionRequest) (pages.Bootstrap, error) {
	result, err := communityHelper.QueryBootstrap(service.callerContext(), input)
	if err == nil {
		sampledAt := time.Now().Add(-time.Duration(result.SnapshotAgeMs) * time.Millisecond)
		result.NoticeSessionID, _ = announcement.BindBootstrapLatest(input.SessionKey, result.LatestNotice, sampledAt)
	}
	return result, err
}

// ProfileOverview 职责：聚合本人主页；使用：个人入口；边界：分页只影响本人帖子结果。
func (service *CommunityService) ProfileOverview(input forum.MyPostListRequest) (pages.ProfileOverview, error) {
	return communityHelper.QueryProfileOverview(service.callerContext(), input)
}

// GetActivity 职责：查询可访问的活动详情；使用：活动承载页与社区轮播；边界：校验 Slug 并保留不可见与旧版服务器错误的区别。
func (service *CommunityService) GetActivity(slug string) (*api.ActivityPageDTO, error) {
	return communityHelper.QueryActivity(service.callerContext(), slug)
}

// InvokeActivityAction 提交当前页面显式触发的操作。
// 使用：前端携带发起时的会话标识和操作载荷；边界：最终权限、字段与幂等性由服务端复核。
func (service *CommunityService) InvokeActivityAction(slug, sessionKey string, input api.ActivityActionRequest) (*api.ActivityActionResult, error) {
	return communityHelper.InvokeActivityAction(service.callerContext(), slug, sessionKey, input)
}
