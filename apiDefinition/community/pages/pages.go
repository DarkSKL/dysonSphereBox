package pages

// 文件职责：声明跨社区、论坛、市场与通知的聚合读取。
// 使用：桌面首页、会话引导和个人主页；边界：复用各业务域已有 DTO。

import (
	"net/http"
	"time"

	api "DysonSphereBox/apiDefinition"
	"DysonSphereBox/apiDefinition/cocreator"
	"DysonSphereBox/apiDefinition/community"
	"DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/apiDefinition/system"
)

// Bootstrap 职责：聚合登录后即用数据；使用：会话引导；边界：公告仍携带原有时钟与主体标识。
type Bootstrap struct {
	UnreadNotifyCount int64                         `json:"unreadNotifyCount"`
	LatestNotice      system.ClientNoticeLatestData `json:"latestNotice"`
	ForumCategories   []forum.Category              `json:"forumCategories"`
	ForumLimits       forum.ForumLimits             `json:"forumLimits"`
	MarketCategories  market.Dictionary             `json:"marketCategories"`
	MarketLimits      market.LimitsDTO              `json:"marketLimits"`
	TitleStylesheet   forum.TitleStylesheet         `json:"titleStylesheet"`
	NoticeSessionID   string                        `json:"noticeSessionId,omitempty"`
	SnapshotAgeMs     int64                         `json:"snapshotAgeMs"`
}

// Home 职责：聚合轮播与热议分页；使用：社区首页；边界：快照年龄仅在桌面桥返回。
type Home struct {
	Banners       []community.BannerItem `json:"banners"`
	HotPosts      forum.PostPage         `json:"hotPosts"`
	ServerTime    string                 `json:"serverTime"`
	NextChangeAt  *string                `json:"nextChangeAt,omitempty"`
	SnapshotAgeMs int64                  `json:"snapshotAgeMs"`
}

// ProfileOverview 职责：聚合本人档案、作品分页与配额；使用：个人主页；边界：不预读收藏、头衔抽屉和资源分页。
type ProfileOverview struct {
	Author         forum.AuthorProfile `json:"author"`
	ForumOverview  forum.MyOverview    `json:"forumOverview"`
	MyPosts        forum.MyPostPage    `json:"myPosts"`
	MarketOverview market.Overview     `json:"marketOverview"`
}

// Endpoint 职责：统一聚合读取的会话与缓存策略；使用：本包接口声明；边界：写入和实时响应依加载策略分别处理。
func endpoint(id, path string, after time.Duration, sources ...api.CacheSource) *api.ApiDesc {
	return &api.ApiDesc{ID: id, URL: path, Method: http.MethodGet, Auth: api.AuthVerified,
		Timeout: 15 * time.Second, Sensitive: true, ShareRequest: true,
		Envelope: api.EnvelopePolicy{RequireMessage: true, RequireData: true, ObjectData: true, RenewOnHTTPError: true, PasswordFlag: true},
		Cache:    api.CachePolicy{Mode: api.ViewSnapshot, TTL: 3 * time.Minute, RevalidateAfter: after, HitSource: sources},
	}
}

// 聚合接口按已验证账号分区，写后失效覆盖会改变聚合结果的操作。
var (
	BootstrapAPI = endpoint("community.bootstrap", "/client/community/bootstrap", 20*time.Second,
		api.CacheSource{API: forum.EquipMyTitleID}, api.CacheSource{API: community.ActivityActionID})
	HomeAPI = endpoint("community.home", "/client/community/home", 45*time.Second,
		api.CacheSource{API: forum.PublishPostID}, api.CacheSource{API: forum.UpdatePostID}, api.CacheSource{API: forum.DeletePostID},
		api.CacheSource{API: forum.WithdrawPostID}, api.CacheSource{API: forum.RestorePostID},
		api.CacheSource{API: forum.SetPostFeaturedID}, api.CacheSource{API: forum.HideTargetID}, api.CacheSource{API: forum.PublishReplyID},
		api.CacheSource{API: forum.DeleteReplyID}, api.CacheSource{API: forum.PostLikeID}, api.CacheSource{API: forum.EquipMyTitleID})
	ProfileOverviewAPI = endpoint("community.profileOverview", "/client/community/profile/overview", 20*time.Second,
		api.CacheSource{API: forum.PublishPostID}, api.CacheSource{API: forum.UpdatePostID}, api.CacheSource{API: forum.DeletePostID},
		api.CacheSource{API: forum.WithdrawPostID}, api.CacheSource{API: forum.RestorePostID},
		api.CacheSource{API: forum.SetPostFeaturedID}, api.CacheSource{API: forum.HideTargetID}, api.CacheSource{API: forum.EquipMyTitleID},
		api.CacheSource{API: forum.PostFavoriteID}, api.CacheSource{API: forum.PublishReplyID}, api.CacheSource{API: forum.DeleteReplyID},
		api.CacheSource{API: forum.UploadMyBannerID}, api.CacheSource{API: forum.DeleteMyBannerID}, api.CacheSource{API: community.ActivityActionID},
		api.CacheSource{API: community.MarketPublishResourceID}, api.CacheSource{API: community.MarketUpdateResourceID},
		api.CacheSource{API: community.MarketWithdrawResourceID}, api.CacheSource{API: community.MarketRestoreResourceID},
		api.CacheSource{API: community.MarketDeleteResourceID}, api.CacheSource{API: cocreator.UpdateProfileID})
)

// Endpoints 职责：返回聚合请求目录；使用：应用启动；边界：每次返回独立切片。
func Endpoints() []*api.ApiDesc {
	return []*api.ApiDesc{BootstrapAPI, HomeAPI, ProfileOverviewAPI}
}
