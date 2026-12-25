package community

// 文件职责：声明创作台聚合接口的请求、响应和快照策略。
// 使用：社区服务查询已验证账号的全量统计和当页作品。
// 边界：概览可省略；作品与概览各自保持服务端统计口径。

import (
	"net/http"
	"time"

	api "DysonSphereBox/apiDefinition"
	moderationAPI "DysonSphereBox/apiDefinition/moderation"
)

// 创作台写入来源由社区聚合层和写接口共享，避免反向依赖论坛或市场包。
const (
	ForumPublishPostID = "forum.publishPost"
	ForumUpdatePostID  = "forum.updatePost"
	ForumDeletePostID  = "forum.deletePost"
	// ForumWithdrawPostID 职责：标识作者下架帖子；使用：论坛与创作台缓存；边界：不用于版务隐藏。
	ForumWithdrawPostID = "forum.withdrawPost"
	// ForumRestorePostID 职责：标识作者重新上架帖子；使用：论坛与创作台缓存；边界：仅限作者下架的帖子。
	ForumRestorePostID      = "forum.restorePost"
	ForumPublishReplyID     = "forum.publishReply"
	ForumDeleteReplyID      = "forum.deleteReply"
	ForumEquipMyTitleID     = "forum.equipMyTitle"
	ForumSetPostFeaturedID  = "forum.setPostFeatured"
	ForumHideTargetID       = "forum.hideTarget"
	ForumWithdrawReplyID    = "forum.withdrawReplyByModerator"
	MarketPublishResourceID = "market:POST:/client/market/resources"
	MarketUpdateResourceID  = "market:PUT:/client/market/resources/{{ID}}"
	// MarketWithdrawResourceID 职责：标识作者下架资源；使用：市场与创作台缓存；边界：保留资源及配额。
	MarketWithdrawResourceID = "market:POST:/client/market/resources/{{ID}}/withdraw"
	// MarketRestoreResourceID 职责：标识作者重新上架资源；使用：市场与创作台缓存；边界：不解除版务处置。
	MarketRestoreResourceID = "market:POST:/client/market/resources/{{ID}}/restore"
	// MarketDeleteResourceID 职责：标识作者删除资源；使用：市场与创作台缓存；边界：不可用于临时下架。
	MarketDeleteResourceID = "market:DELETE:/client/market/resources/{{ID}}"
	// MarketTakeDownResourceID 职责：保留旧路由标识；使用：兼容历史缓存引用；边界：DELETE 现表示彻底删除。
	MarketTakeDownResourceID = MarketDeleteResourceID
)

// StudioOverviewAPI 职责：声明同会话的创作台快照；使用：创作台总览及筛选分页；边界：关联写入使该会话下的所有分页与概览组合失效。
var StudioOverviewAPI = &api.ApiDesc{
	ID: "community.studioOverview", Description: "查询创作台概览与作品",
	URL: PathStudioOverview, Method: http.MethodGet, Auth: api.AuthVerified,
	ShareRequest: true, Sensitive: true, Timeout: 15 * time.Second,
	Envelope: api.EnvelopePolicy{RequireMessage: true, RequireData: true, ObjectData: true, RenewOnHTTPError: true, PasswordFlag: true},
	Cache: api.CachePolicy{
		Mode: api.ViewSnapshot, TTL: 3 * time.Minute, RevalidateAfter: 20 * time.Second,
		HitSource: []api.CacheSource{
			{API: ForumPublishPostID}, {API: ForumUpdatePostID}, {API: ForumDeletePostID},
			{API: ForumWithdrawPostID}, {API: ForumRestorePostID},
			{API: ForumSetPostFeaturedID}, {API: ForumHideTargetID}, {API: ForumWithdrawReplyID},
			{API: ForumPublishReplyID}, {API: ForumDeleteReplyID}, {API: ForumEquipMyTitleID}, {API: ActivityActionID},
			{API: MarketPublishResourceID}, {API: MarketUpdateResourceID}, {API: MarketDeleteResourceID},
			{API: MarketWithdrawResourceID}, {API: MarketRestoreResourceID},
		},
	},
}

// StudioOverviewRequest 职责：描述作品筛选、分页和概览开关；使用：桌面桥查询；边界：后三项仅用于本地请求控制，概览开关缺省视为 true。
type StudioOverviewRequest struct {
	Page            int    `json:"page,omitempty"`
	PageSize        int    `json:"pageSize,omitempty"`
	Kind            string `json:"kind,omitempty"`
	Keyword         string `json:"keyword,omitempty"`
	IncludeOverview *bool  `json:"includeOverview,omitempty"`
	SessionKey      string `json:"sessionKey"`
	Force           bool   `json:"force,omitempty"`
	SnapshotOnly    bool   `json:"snapshotOnly,omitempty"`
}

// StudioOverview 职责：承载作品日序列、可选概览及当页结果；使用：Wails 返回值；边界：仅作品模式省略 Overview。
type StudioOverview struct {
	Dates7d  []string              `json:"dates7d"`
	Overview *StudioOverviewDetail `json:"overview,omitempty"`
	Works    StudioWorksPage       `json:"works"`
}

// StudioOverviewDetail 职责：保存当前账号的全量创作概览；使用：创作台 KPI 和趋势；边界：与作品筛选及分页无关。
type StudioOverviewDetail struct {
	TotalAllWorks        int                     `json:"totalAllWorks"`
	PostTotalCount       int                     `json:"postTotalCount"`
	ResourceTotalCount   int                     `json:"resourceTotalCount"`
	PublishedPostCount   int                     `json:"publishedPostCount"`
	VisibleResourceCount int                     `json:"visibleResourceCount"`
	ArchivedCount        int                     `json:"archivedCount"`
	FeaturedPostCount    int                     `json:"featuredPostCount"`
	TotalPendingCount    int                     `json:"totalPendingCount"`
	TotalRejectedCount   int                     `json:"totalRejectedCount"`
	ForumQuota           StudioQuota             `json:"forumQuota"`
	MarketQuota          StudioQuota             `json:"marketQuota"`
	TopStorageConsumers  []StudioStorageConsumer `json:"topStorageConsumers"`
	WeightedRating       StudioRating            `json:"weightedRating"`
	LevelProgress        StudioLevelProgress     `json:"levelProgress"`
	TypeBreakdown        []StudioTypeMetric      `json:"typeBreakdown"`
	Timeline30d          []StudioTimelinePoint   `json:"timeline30d"`
	Timeline6m           []StudioTimelinePoint   `json:"timeline6m"`
	RejectedQueue        []StudioRejectedItem    `json:"rejectedQueue"`
}

// StudioQuota 职责：记录已用与总配额；使用：论坛及市场托管空间展示；边界：单位为字节。
type StudioQuota struct {
	UsedBytes  int64 `json:"usedBytes"`
	LimitBytes int64 `json:"limitBytes"`
}

// StudioStorageConsumer 职责：标识高占用作品；使用：配额明细；边界：保留服务端排序与字节数。
type StudioStorageConsumer struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	KindLabel string `json:"kindLabel"`
	Bytes     int64  `json:"bytes"`
}

// StudioRating 职责：保存全量资源评分汇总；使用：评分指标；边界：无评分时平均值与数量均为零。
type StudioRating struct {
	Avg   float64 `json:"avg"`
	Count int     `json:"count"`
}

// StudioLevelProgress 职责：保存等级门槛与佩戴头衔；使用：成长进度；边界：未佩戴时 EquippedTitle 为 null。
type StudioLevelProgress struct {
	Level           int         `json:"level"`
	Exp             int64       `json:"exp"`
	CurrentLevelExp int64       `json:"currentLevelExp"`
	NextLevelExp    int64       `json:"nextLevelExp"`
	TitleName       string      `json:"titleName"`
	IsMax           bool        `json:"isMax"`
	EquippedTitle   *TitleBadge `json:"equippedTitle"`
	UnlockedTitles  int         `json:"unlockedTitles"`
	TotalTitles     int         `json:"totalTitles"`
}

// StudioTypeMetric 职责：汇总一种作品的规模与互动；使用：构成图；边界：占比使用百分数。
type StudioTypeMetric struct {
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	Count     int     `json:"count"`
	Share     float64 `json:"share"`
	Downloads int64   `json:"downloads"`
	Likes     int64   `json:"likes"`
	Replies   int64   `json:"replies"`
}

// StudioTimelinePoint 职责：保存服务端趋势时间桶；使用：发布趋势；边界：标签与计数沿用北京时间的聚合结果。
type StudioTimelinePoint struct {
	Label     string `json:"label"`
	Posts     int    `json:"posts"`
	Resources int    `json:"resources"`
	Total     int    `json:"total"`
}

// StudioRejectedItem 职责：定位待修订作品并提供审核原因；使用：待修订清单；边界：保留服务端提供的排序和时间字符串。
type StudioRejectedItem struct {
	// ReviewFeedback 职责：承载作者审核反馈；使用：展示审核结果；边界：历史记录可缺省。
	moderationAPI.ReviewFeedback
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	TargetID  uint   `json:"targetId"`
	Badge     string `json:"badge"`
	Title     string `json:"title"`
	Reason    string `json:"reason"`
	UpdatedAt string `json:"updatedAt"`
}

// StudioWorksPage 职责：返回筛选后的总数与当页作品；使用：台账与分页控件；边界：页码从 1 开始。
type StudioWorksPage struct {
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
	Total    int              `json:"total"`
	List     []StudioWorkItem `json:"list"`
}

// StudioWorkItem 职责：透传作品身份、状态及累计和近七日指标；使用：作品台账与编辑入口；边界：帖子没有资源类型和版本，空字符串仍保留。
type StudioWorkItem struct {
	// ReviewFeedback 职责：承载作者审核反馈；使用：展示审核结果；边界：历史记录可缺省。
	moderationAPI.ReviewFeedback
	Key          string `json:"key"`
	Kind         string `json:"kind"`
	ResourceType string `json:"resourceType"`
	TargetID     uint   `json:"targetId"`
	Title        string `json:"title"`
	TypeLabel    string `json:"typeLabel"`
	StatusKey    string `json:"statusKey"`
	StatusLabel  string `json:"statusLabel"`
	// RawStatus 职责：保留各域的原始状态；使用：区分作者下架与版务处置；边界：不从聚合状态反推。
	RawStatus     string  `json:"rawStatus"`
	CategoryLabel string  `json:"categoryLabel"`
	VersionLabel  string  `json:"versionLabel"`
	IsFeatured    bool    `json:"isFeatured"`
	Views         int64   `json:"views"`
	Downloads     int64   `json:"downloads"`
	Likes         int64   `json:"likes"`
	Favorites     int64   `json:"favorites"`
	Replies       int64   `json:"replies"`
	RatingAvg     float64 `json:"ratingAvg"`
	RatingCount   int     `json:"ratingCount"`
	CanEdit       bool    `json:"canEdit"`
	// CanWithdraw 职责：标识下架权限；使用：作品菜单；边界：仅公开作品。
	CanWithdraw bool `json:"canWithdraw"`
	// CanRestore 职责：标识恢复权限；使用：作品菜单；边界：仅作者下架的作品。
	CanRestore bool `json:"canRestore"`
	// CanDelete 职责：标识删除权限；使用：作品菜单；边界：最终由服务端校验。
	CanDelete bool                   `json:"canDelete"`
	CreatedAt string                 `json:"createdAt"`
	UpdatedAt string                 `json:"updatedAt"`
	Daily7d   []StudioWorkDailyPoint `json:"daily7d"`
}

// StudioWorkDailyPoint 职责：记录单件作品单日真实增量；使用：七日曲线和提示；边界：日期与 Dates7d 对齐，零增量原样保留。
type StudioWorkDailyPoint struct {
	Date      string `json:"date"`
	Views     int64  `json:"views"`
	Replies   int64  `json:"replies"`
	Likes     int64  `json:"likes"`
	Favorites int64  `json:"favorites"`
	Downloads int64  `json:"downloads"`
	Reviews   int64  `json:"reviews"`
}
