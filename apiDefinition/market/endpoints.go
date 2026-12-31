package market

// 文件职责：定义资源市场的读写路由与传输策略。
// 使用：启动时统一加载，市场 helper 按会话选择端点。
// 边界：只有明确声明的公开读取允许匿名，所有文件流都禁止适配器自动跳转。

import (
	"net/http"
	"time"

	api "DysonSphereBox/apiDefinition"
	"DysonSphereBox/apiDefinition/community"
)

// 职责：共享市场治理相对路径；使用：端点和缓存来源；边界：仅拼接已验证会话前缀。
const (
	// pathModerateTakeDown 职责：定位治理下架；使用：POST；边界：ID 为资源编号。
	pathModerateTakeDown = "moderation/resources/{{ID}}/take-down"
	// pathModerateHideReview 职责：定位评价区治理；使用：POST；边界：ID 始终为评价编号。
	pathModerateHideReview = "moderation/reviews/{{ID}}/hide"
)

// ReadEndpoint 职责：绑定同一查询的两个身份；使用：调用 For；边界：登录请求失败不回落游客。
type ReadEndpoint struct {
	public, client *api.ApiDesc
}

// For 职责：选择读取路径；使用：传入账号会话键；边界：只有空串表示游客。
func (r ReadEndpoint) For(key string) *api.ApiDesc {
	if key == "" {
		return r.public
	}
	return r.client
}

// endpoint 职责：创建市场请求策略；使用：接口目录；边界：JSON 读取可以复用，媒体、下载和写入走独立传输。
func endpoint(method, path string, auth api.AuthMode) *api.ApiDesc {
	prefix := "/client/market/"
	if auth == api.AuthNone {
		prefix = "/public/market/"
	}
	d := &api.ApiDesc{ID: "market:" + method + ":" + prefix + path, URL: prefix + path, Method: method, Auth: auth,
		Timeout: 15 * time.Second, Sensitive: true, Envelope: api.EnvelopePolicy{RequireData: true, ObjectData: true, RenewOnHTTPError: true, PasswordFlag: true}}
	switch {
	case path == pathModerateTakeDown || path == pathModerateHideReview:
		d.RequestLimit = 16 << 10
	case path == "media/{{ID}}":
		d.Response = api.RangeResponse
		d.OSSRedirect = true
		d.Timeout = time.Minute
	case path == "resources/{{ID}}/download" || path == "resources/{{ID}}/cover":
		d.Response = api.FileResponse
		d.OSSRedirect = true
		d.Timeout = 15 * time.Minute
	case method == http.MethodPost && path == "resources" || method == http.MethodPut && (path == "resources/{{ID}}" || path == "resources/{{ID}}/reviews/me"):
		d.UploadTimeout = 15 * time.Minute
	case path == "mods/meta":
		d.ResponseLimit = 16 << 20
	case path == "resources/{{ID}}/blueprint-preview":
		// 单蓝图和球壳预览均返回完整编码，另为 JSON 外壳与元数据预留空间。
		d.ResponseLimit = 24 << 20
	}
	if method == http.MethodGet && d.Response == api.JSONResponse {
		d.ShareRequest = true
		d.Cache = api.CachePolicy{Mode: api.ViewSnapshot, TTL: 3 * time.Minute, RevalidateAfter: 20 * time.Second}
		switch path {
		case "resources/{{ID}}/blueprint-preview":
			// 正文使用详情版本分区，避免后台重验把新正文写回旧版快照。
			d.Cache.RevalidateAfter = 0
		case "categories", "limits":
			d.Cache.TTL, d.Cache.RevalidateAfter = 10*time.Minute, 2*time.Minute
		case "mods/meta":
			d.Cache.TTL, d.Cache.RevalidateAfter = 5*time.Minute, time.Minute
		}
		if auth == api.AuthVerified {
			d.Cache.HitSource = mutationSources(path)
		}
	} else if auth == api.AuthVerified && d.Response == api.JSONResponse && method != http.MethodGet {
		d.AfterMiddleware = []api.MiddlewareID{community.InvalidateRelatedViews}
	}
	return d
}

// mutationSources 职责：限制写入影响的视图；使用：登录态市场快照；边界：评论回复与作品编号不同，评价分页按域失效。
func mutationSources(path string) []api.CacheSource {
	write := func(method, path string, target bool) api.CacheSource {
		return api.CacheSource{API: "market:" + method + ":/client/market/" + path, MatchTarget: target}
	}
	publish := api.CacheSource{API: community.MarketPublishResourceID}
	// 资源级写入共用同一组来源，详情按资源编号匹配，列表和分享码按整个会话失效。
	resourceChanges := func(target bool) []api.CacheSource {
		return []api.CacheSource{
			{API: community.MarketUpdateResourceID, MatchTarget: target},
			{API: community.MarketWithdrawResourceID, MatchTarget: target},
			{API: community.MarketRestoreResourceID, MatchTarget: target},
			{API: community.MarketDeleteResourceID, MatchTarget: target},
			write(http.MethodPost, pathModerateTakeDown, target),
		}
	}
	// 隐藏请求的路径编号指向评价，不能用它匹配所属资源的详情和评价分页。
	hideReview := write(http.MethodPost, pathModerateHideReview, false)
	switch path {
	case "home", "resources", "my/resources", "my/overview":
		return append(resourceChanges(false), publish, hideReview,
			write("POST", "resources/{{ID}}/like", false),
			write("PUT", "resources/{{ID}}/reviews/me", false), write("DELETE", "resources/{{ID}}/reviews/me", false))
	case "resources/{{ID}}", "resources/{{ID}}/reviews":
		return append(resourceChanges(true), hideReview,
			write("POST", "resources/{{ID}}/like", true),
			write("PUT", "resources/{{ID}}/reviews/me", true), write("DELETE", "resources/{{ID}}/reviews/me", true),
			write("PUT", "reviews/{{ID}}/reply", false), write("DELETE", "reviews/{{ID}}/reply", false))
	case "resources/{{ID}}/blueprint-preview":
		return resourceChanges(true)
	case "mods/meta":
		return append(resourceChanges(false), publish,
			write("POST", "mods/like", false), write("POST", "mods/category-votes", false))
	case "shares/{{Code}}":
		return append(resourceChanges(false), hideReview)
	default:
		return nil
	}
}

// read 职责：按相同相对路径创建双轨读取；使用：公开接口；边界：不构造写接口。
func read(path string) ReadEndpoint {
	return ReadEndpoint{endpoint(http.MethodGet, path, api.AuthNone), endpoint(http.MethodGet, path, api.AuthVerified)}
}

// 职责：固定市场接口实例；使用：适配器按指针复用；边界：运行中禁止改写。
var (
	// CategoriesAPI 职责：查询游客分类与投票阈值；使用：独立游客面板；边界：登录态读取由引导和市场聚合交付。
	CategoriesAPI = endpoint(http.MethodGet, "categories", api.AuthNone)
	// LimitsAPI 职责：上传限制与审核策略；使用：市场查询；边界：按会话区分游客。
	LimitsAPI = read("limits")
	// HomeAPI 职责：聚合资源分页和可选元数据；使用：资源市场；边界：会话区分游客。
	HomeAPI = read("home")
	// DetailAPI 职责：资源详情；使用：市场查询；边界：按会话区分游客。
	DetailAPI = read("resources/{{ID}}")
	// CoverAPI 职责：资源封面；使用：市场查询；边界：按会话区分游客。
	CoverAPI = read("resources/{{ID}}/cover")
	// MediaAPI 职责：读取正文或评价图片；使用：本机媒体代理；边界：仅 GET，按当前会话选路。
	MediaAPI = read("media/{{ID}}")
	// MediaHeadAPI 职责：读取市场图片头；使用：本机媒体代理；边界：HEAD 不返回正文。
	MediaHeadAPI = ReadEndpoint{endpoint(http.MethodHead, "media/{{ID}}", api.AuthNone), endpoint(http.MethodHead, "media/{{ID}}", api.AuthVerified)}
	// PreviewAPI 职责：单蓝图和球壳文本预览；使用：市场查询；边界：按会话区分游客。
	PreviewAPI = read("resources/{{ID}}/blueprint-preview")
	// ReviewsAPI 职责：评价分页；使用：市场查询；边界：按会话区分游客。
	ReviewsAPI = read("resources/{{ID}}/reviews")
	// ResolveAPI 职责：公开分享解析；使用：市场查询；边界：按会话区分游客。
	ResolveAPI = read("shares/{{Code}}")
	// ModMetaAPI 职责：跨版本模组统计；使用：市场查询；边界：按会话区分游客。
	ModMetaAPI = read("mods/meta")
	// MineAPI 职责：本人发布；使用：市场服务；边界：仅登录用户。
	MineAPI = endpoint(http.MethodGet, "my/resources", api.AuthVerified)
	// OverviewAPI 职责：本人配额；使用：市场服务；边界：仅登录用户。
	OverviewAPI = endpoint(http.MethodGet, "my/overview", api.AuthVerified)
	// DownloadAPI 职责：资源下载；使用：市场服务；边界：仅登录用户。
	DownloadAPI = endpoint(http.MethodGet, "resources/{{ID}}/download", api.AuthVerified)
	// PublishAPI 职责：提交新资源；使用：市场服务；边界：仅登录用户。
	PublishAPI = endpoint(http.MethodPost, "resources", api.AuthVerified)
	// UpdateAPI 职责：发布修订；使用：市场服务；边界：仅登录用户。
	UpdateAPI = endpoint(http.MethodPut, "resources/{{ID}}", api.AuthVerified)
	// WithdrawAPI 职责：作者下架；使用：市场服务；边界：保留资源与配额。
	WithdrawAPI = endpoint(http.MethodPost, "resources/{{ID}}/withdraw", api.AuthVerified)
	// RestoreAPI 职责：作者重新上架；使用：市场服务；边界：由服务端校验状态。
	RestoreAPI = endpoint(http.MethodPost, "resources/{{ID}}/restore", api.AuthVerified)
	// DeleteAPI 职责：作者彻底删除资源；使用：市场服务；边界：不能用作临时下架。
	DeleteAPI = endpoint(http.MethodDelete, "resources/{{ID}}", api.AuthVerified)
	// ModerateTakeDownAPI 职责：治理下架资源；使用：市场详情；边界：服务端校验权限与作者保护。
	ModerateTakeDownAPI = endpoint(http.MethodPost, pathModerateTakeDown, api.AuthVerified)
	// ModerateHideReviewAPI 职责：隐藏评价或作者回复；使用：市场评价区；边界：服务端按目标校验权限。
	ModerateHideReviewAPI = endpoint(http.MethodPost, pathModerateHideReview, api.AuthVerified)
	// LikeAPI 职责：设置点赞；使用：市场服务；边界：仅登录用户。
	LikeAPI = endpoint(http.MethodPost, "resources/{{ID}}/like", api.AuthVerified)
	// ReviewAPI 职责：提交评价；使用：市场服务；边界：仅登录用户。
	ReviewAPI = endpoint(http.MethodPut, "resources/{{ID}}/reviews/me", api.AuthVerified)
	// DeleteReviewAPI 职责：撤回评价；使用：市场服务；边界：仅登录用户。
	DeleteReviewAPI = endpoint(http.MethodDelete, "resources/{{ID}}/reviews/me", api.AuthVerified)
	// ReplyAPI 职责：作者回复；使用：市场服务；边界：仅登录用户。
	ReplyAPI = endpoint(http.MethodPut, "reviews/{{ID}}/reply", api.AuthVerified)
	// DeleteReplyAPI 职责：删除回复；使用：市场服务；边界：仅登录用户。
	DeleteReplyAPI = endpoint(http.MethodDelete, "reviews/{{ID}}/reply", api.AuthVerified)
	// ShareAPI 职责：签发短链；使用：市场服务；边界：仅登录用户。
	ShareAPI = endpoint(http.MethodPost, "resources/{{ID}}/share", api.AuthVerified)
	// ReportAPI 职责：内容举报；使用：市场服务；边界：仅登录用户。
	ReportAPI = endpoint(http.MethodPost, "reports", api.AuthVerified)
	// ModLikeAPI 职责：模组点赞；使用：市场服务；边界：仅登录用户。
	ModLikeAPI = endpoint(http.MethodPost, "mods/like", api.AuthVerified)
	// VoteAPI 职责：分类投票；使用：市场服务；边界：仅登录用户。
	VoteAPI = endpoint(http.MethodPost, "mods/category-votes", api.AuthVerified)
)

// Endpoints 职责：交付完整接口目录；使用：启动时校验；边界：不发起请求。
func Endpoints() []*api.ApiDesc {
	all := []*api.ApiDesc{CategoriesAPI, MineAPI, OverviewAPI, DownloadAPI, PublishAPI, UpdateAPI, WithdrawAPI, RestoreAPI, DeleteAPI,
		ModerateTakeDownAPI, ModerateHideReviewAPI, LikeAPI, ReviewAPI, DeleteReviewAPI, ReplyAPI, DeleteReplyAPI,
		ShareAPI, ReportAPI, ModLikeAPI, VoteAPI}
	for _, r := range []ReadEndpoint{LimitsAPI, HomeAPI, DetailAPI, CoverAPI, MediaAPI, MediaHeadAPI, PreviewAPI, ReviewsAPI, ResolveAPI, ModMetaAPI} {
		all = append(all, r.public, r.client)
	}
	return all
}
