package forum

// 文件职责：定义帖子分享、点赞、收藏和内容举报的请求与回执。
// 使用：帖子和回复操作使用服务端结果校准状态，收藏页按条件分页。
// 边界：失效收藏允许缺少帖子摘要，举报只承载提交参数。

// PostShareResult 承载服务端签发的规范短链与复制文案；供公开帖子分享入口使用。
type PostShareResult struct {
	// ShareCode 为保留大小写的 8 位 Base62 短码。
	ShareCode string `json:"shareCode"`
	// PostID 标识分享对应的公开帖子。
	PostID uint `json:"postId"`
	// AuthorUsername 构成官网分享路径的作者段。
	AuthorUsername string `json:"authorUsername"`
	// SharePath 为官网帖子分享的规范相对路径。
	SharePath string `json:"sharePath"`
	// ShareURL 为直接复制和生成二维码使用的规范完整链接。
	ShareURL string `json:"shareUrl"`
	// Title 为生成分享时的帖子标题。
	Title string `json:"title"`
	// CategoryName 为生成分享时的帖子分类名称。
	CategoryName string `json:"categoryName"`
	// CopyText 为可原样写入剪贴板的分享文案。
	CopyText string `json:"copyText"`
}

// ShareResolveResult 承载有效短码关联的公开帖子标识；详情仍经独立接口读取。
type ShareResolveResult struct {
	// ShareCode 是服务端校验过的请求短码。
	ShareCode string `json:"shareCode"`
	// PostID 用于打开公开帖子详情。
	PostID uint `json:"postId"`
	// AuthorUsername 标识规范路径使用的作者账号。
	AuthorUsername string `json:"authorUsername"`
}

// PostLikeRequest 职责：指定点赞目标状态；使用：帖子及回复点赞；边界：必须发送 false。
type PostLikeRequest struct {
	Liked bool `json:"liked"`
}

// PostLikeResult 职责：返回帖子点赞状态；使用：校准乐观更新；边界：以服务端回执为准。
type PostLikeResult struct {
	PostID    uint  `json:"postId"`
	Liked     bool  `json:"liked"`
	LikeCount int64 `json:"likeCount"`
}

// ReplyLikeResult 职责：返回回复点赞状态；使用：校准主楼及子回复；边界：所属帖子由服务器校验。
type ReplyLikeResult struct {
	PostID    uint  `json:"postId"`
	ReplyID   uint  `json:"replyId"`
	Liked     bool  `json:"liked"`
	LikeCount int64 `json:"likeCount"`
}

// PostFavoriteRequest 职责：指定收藏目标状态；使用：帖子收藏；边界：必须发送 false。
type PostFavoriteRequest struct {
	Favorited bool `json:"favorited"`
}

// PostFavoriteResult 职责：返回帖子收藏状态；使用：校准乐观更新；边界：允许对不存在的帖子取消收藏。
type PostFavoriteResult struct {
	PostID        uint  `json:"postId"`
	Favorited     bool  `json:"favorited"`
	FavoriteCount int64 `json:"favoriteCount"`
}

// ListMyFavoritesQuery 职责：携带收藏筛选；使用：Wails 列表绑定；边界：零分类 ID 表示不筛选。
type ListMyFavoritesQuery struct {
	Page       int    `json:"page"`
	PageSize   int    `json:"pageSize"`
	CategoryID uint   `json:"categoryId"`
	Keyword    string `json:"keyword"`
	// Force 职责：绕过 Go 快照；使用：显式刷新；边界：仅用于 Wails 请求策略。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：只读取 Go 快照；使用：后台更新事件；边界：不发送给服务器。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// FavoritePostPage 职责：携带收藏分页；使用：我的收藏；边界：无筛选时包括失效收藏。
type FavoritePostPage struct {
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
	Total    int64              `json:"total"`
	List     []FavoritePostItem `json:"list"`
}

// FavoritePostItem 职责：描述一条收藏记录；使用：我的收藏分页；边界：失效项不含公开帖子摘要。
type FavoritePostItem struct {
	PostID            uint         `json:"postId"`
	FavoritedAt       string       `json:"favoritedAt"`
	Available         bool         `json:"available"`
	UnavailableReason string       `json:"unavailableReason"`
	Post              *PostSummary `json:"post,omitempty"`
}

// ReportRequest 描述提交内容举报的客户端入参。
// 职责：举报帖子、回复或资源。
// 使用：ForumService.Report 接收前端举报弹窗提交。
// 边界：TargetType 仅允许 post、reply、resource。
type ReportRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话守卫；边界：不发送到服务端。
	SessionKey string `json:"sessionKey"`
	// TargetType 职责：举报目标类型（post/reply/resource）；使用：服务端定位目标；边界：必填枚举。
	TargetType string `json:"targetType"`
	// TargetID 职责：举报目标正整数 ID；使用：服务端定位目标；边界：必须为正整数。
	TargetID uint `json:"targetId"`
	// Reason 职责：举报理由；使用：版务审核依据；边界：非空。
	Reason string `json:"reason"`
}
