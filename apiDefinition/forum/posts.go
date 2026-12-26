package forum

// 文件职责：描述帖子列表、详情和正文资源位置。
// 使用：论坛列表、作者主页和帖子详情按查询参数读取帖子。
// 边界：列表只携带摘要，详情中的资源按正文块定位。

// PostListRequest 描述公开帖子分页查询参数。
// 职责：携带会话键、可选分类 ID、可选作者 ID、可选搜索关键词、排序方式与分页信息。
// 使用：ForumService.Posts 调用（覆盖论坛广场、社区首页与作者主页）。
// 边界：CategoryID 与 AuthorID 为 0 时省略对应 query；Keyword 去首尾空白后最多 120 字符。
type PostListRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// CategoryID 职责：可选分类筛选 ID；使用：0 时不传 query；边界：正整数有效。
	CategoryID uint `json:"categoryId"`
	// AuthorID 职责：可选作者数字 ID；使用：作者主页查询该作者公开帖；边界：0 时不传 query。
	AuthorID uint `json:"authorId,omitempty"`
	// Keyword 职责：可选标题/正文搜索关键词；使用：作者主页及列表搜索；边界：去首尾空白后最多 120 字符。
	Keyword string `json:"keyword,omitempty"`
	// OnlyFeatured 职责：控制公开列表精华筛选；使用：广场开启只看精华时设为 true；边界：false 时省略查询项以沿用默认缓存键。
	OnlyFeatured bool `json:"onlyFeatured,omitempty"`
	// Page 职责：页码；使用：分页查询；边界：小于 1 时归一化为 1。
	Page int `json:"page"`
	// PageSize 职责：每页数量；使用：分页查询；边界：默认 20，最大 100。
	PageSize int `json:"pageSize"`
	// Sort 职责：可选排序方式（空或 latest 为最新发布，hot 为综合热度）；使用：排序切换；边界：允许 latest、hot、likes、favorites、views、replies，空值使用默认排序。
	Sort string `json:"sort,omitempty"`
	// Force 职责：显式刷新分页；使用：Wails 调用方跳过内存结果；边界：不发送给论坛服务器。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// PostPage 描述帖子分页结果。
// 职责：映射服务端统一分页响应。
// 使用：帖子列表页与作者主页渲染和分页器同步。
// 边界：List 保证初始化为非 nil 切片便于前端遍历。
type PostPage struct {
	// Page 职责：当前页码；使用：分页器同步；边界：从 1 开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页器同步；边界：1 到 100。
	PageSize int `json:"pageSize"`
	// Total 职责：符合条件的可见帖子总数；使用：计算总页数；边界：非负整数。
	Total int64 `json:"total"`
	// List 职责：当前页帖子摘要；使用：列表渲染；边界：无数据时为空数组。
	List []PostSummary `json:"list"`
}

// PostSummary 描述论坛列表中的单条帖子摘要。
// 职责：提供列表分页、作者主页和详情页头所需的公共字段。
// 使用：PostPage.List 与各类列表项渲染。
// 边界：不包含正文全文和资源详情，摘要由服务端截断至最多 180 字符。
type PostSummary struct {
	// ViewCount 职责：传递浏览次数；使用：论坛互动视图；边界：缺省取零值。
	ViewCount int64 `json:"viewCount"`
	// LikeCount 职责：传递获赞数；使用：论坛互动视图；边界：缺省取零值。
	LikeCount int64 `json:"likeCount"`
	// FavoriteCount 职责：传递收藏数；使用：论坛互动视图；边界：缺省取零值。
	FavoriteCount int64 `json:"favoriteCount"`
	// Liked 职责：传递当前账号是否点赞；使用：论坛互动视图；边界：缺省取零值。
	Liked bool `json:"liked"`
	// Favorited 职责：传递当前账号是否收藏；使用：论坛互动视图；边界：缺省取零值。
	Favorited bool `json:"favorited"`
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// CoverSource 职责：保留接口封面来源；使用：识别自动封面；边界：旧版可省略。
	CoverSource string `json:"coverSource,omitempty"`
	// CoverMode 职责：兼容展示模式字段；使用：区分首图与独立封面；边界：首图仅用于摘要。
	CoverMode string `json:"coverMode,omitempty"`
	// CoverResourceID 职责：指向可见的独立封面或正文首图；使用：列表缩略图与详情封面展示；边界：旧帖或无封面时省略。
	CoverResourceID uint `json:"coverResourceId,omitempty"`
	// ID 职责：帖子正整数 ID；使用：进入详情、编辑、删除与举报；边界：投稿时即分配稳定正整数。
	ID uint `json:"id"`
	// Category 职责：帖子所属分类；使用：分类徽章展示；边界：可能为已停用分类。
	Category Category `json:"category"`
	// Title 职责：帖子标题；使用：列表与详情标题展示；边界：纯文本展示。
	Title string `json:"title"`
	// IsFeatured 职责：承载服务端精华状态；使用：公开帖子列表展示精华标识；边界：旧服务端缺省时为 false。
	IsFeatured bool `json:"isFeatured"`
	// FeaturedAt 职责：承载设为精华的 RFC3339 UTC 时间；使用：公开列表展示设精时间；边界：未设精或缺省时为空串，序列化时省略。
	FeaturedAt string `json:"featuredAt,omitempty"`
	// AuthorID 职责：发帖作者的数字用户 ID（对应 AccountUser.ID）；使用：跳转作者主页与判断本人归属；边界：正整数。
	AuthorID uint `json:"authorId"`
	// AuthorName 职责：发帖作者展示名；使用：署名展示；边界：服务端返回。
	AuthorName string `json:"authorName"`
	// AuthorAvatar 职责：保存发帖人的头像地址；使用：作者头像展示；边界：未设置时为空串，客户端回退默认头像。
	AuthorAvatar string `json:"authorAvatar,omitempty"`
	// AuthorTitle 职责：承载作者佩戴的头衔；使用：公开帖子列表署名；边界：未佩戴或旧服务端缺省时省略。
	AuthorTitle *TitleBadge `json:"authorTitle,omitempty"`
	// Excerpt 职责：服务端生成的正文纯文本摘要；使用：列表与作者页卡片摘要展示；边界：至多 180 字符。
	Excerpt string `json:"excerpt,omitempty"`
	// CreatedAt 职责：发帖时间 RFC3339 字符串；使用：时间展示；边界：服务端生成。
	CreatedAt string `json:"createdAt"`
	// ReplyCount 职责：可见回复总数；使用：列表与详情计数；边界：非负整数。
	ReplyCount int64 `json:"replyCount"`
	// ResourceTypes 职责：帖子挂载的可用正文资源类型去重列表（按 blueprint/save/mod/video 固定顺序）；使用：列表与卡片资源提示；边界：无资源返回空切片。
	ResourceTypes []string `json:"resourceTypes"`
}

// PostDetailRequest 描述单篇帖子公开或私有详情查询参数。
// 职责：携带会话键和目标帖子 ID。
// 使用：ForumService.PostDetail 与 ForumService.MyPostDetail 调用。
// 边界：PostID 必须大于 0。
type PostDetailRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：目标帖子 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
	// Force 职责：显式核对最新详情；使用：资源状态变化后重新读取；边界：仅用于客户端请求策略。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// PostDetail 描述单篇公开帖子的完整阅读数据。
// 职责：组合帖子摘要、作者信息、正文格式/块与可见资源列表。
// 使用：帖子详情页渲染。
// 边界：隐藏或未过审帖由公开接口返回 notFound。
type PostDetail struct {
	// Embeds 职责：传递网页数据；使用：按正文块 ID 查找；边界：公开视图不披露下架项。
	Embeds []PostEmbed `json:"embeds"`
	// Surveys 职责：传递收集表数据；使用：按正文块 ID 查找；边界：统计按服务端权限投影。
	Surveys []PostSurvey `json:"surveys"`
	// ViewCount 职责：传递浏览次数；使用：论坛互动视图；边界：缺省取零值。
	ViewCount int64 `json:"viewCount"`
	// LikeCount 职责：传递获赞数；使用：论坛互动视图；边界：缺省取零值。
	LikeCount int64 `json:"likeCount"`
	// FavoriteCount 职责：传递收藏数；使用：论坛互动视图；边界：缺省取零值。
	FavoriteCount int64 `json:"favoriteCount"`
	// Liked 职责：传递当前账号是否点赞；使用：论坛互动视图；边界：缺省取零值。
	Liked bool `json:"liked"`
	// Favorited 职责：传递当前账号是否收藏；使用：论坛互动视图；边界：缺省取零值。
	Favorited bool `json:"favorited"`
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// CoverSource 职责：保留接口封面来源；使用：识别自动封面；边界：旧版可省略。
	CoverSource string `json:"coverSource,omitempty"`
	// CoverMode 职责：兼容展示模式字段；使用：区分首图与独立封面；边界：首图仅用于摘要。
	CoverMode string `json:"coverMode,omitempty"`
	// CoverResourceID 职责：指向可见的独立封面资源；使用：详情页封面展示；边界：旧帖或无封面时省略。
	CoverResourceID uint `json:"coverResourceId,omitempty"`
	// ID 职责：帖子正整数 ID；使用：加载回复、编辑、删除与举报；边界：正整数。
	ID uint `json:"id"`
	// Category 职责：帖子所属分类；使用：展示分类标签；边界：允许展示停用分类。
	Category Category `json:"category"`
	// Title 职责：帖子标题；使用：详情页主标题；边界：纯文本。
	Title string `json:"title"`
	// IsFeatured 职责：承载服务端精华状态；使用：公开帖子详情展示精华标识；边界：旧服务端缺省时为 false。
	IsFeatured bool `json:"isFeatured"`
	// FeaturedAt 职责：承载设为精华的 RFC3339 UTC 时间；使用：公开详情展示设精时间；边界：未设精或缺省时为空串，序列化时省略。
	FeaturedAt string `json:"featuredAt,omitempty"`
	// AuthorID 职责：作者数字用户 ID；使用：跳转作者主页与判断本人操作权限；边界：正整数。
	AuthorID uint `json:"authorId"`
	// AuthorName 职责：作者展示名；使用：署名展示；边界：服务端返回。
	AuthorName string `json:"authorName"`
	// AuthorAvatar 职责：作者头像地址；使用：详情页作者署名头像；边界：缺省为空串。
	AuthorAvatar string `json:"authorAvatar,omitempty"`
	// AuthorTitle 职责：承载作者佩戴的头衔；使用：公开帖子详情署名；边界：未佩戴或旧服务端缺省时省略。
	AuthorTitle *TitleBadge `json:"authorTitle,omitempty"`
	// Excerpt 职责：正文纯文本摘要；使用：与摘要保持同构；边界：至多 180 字符。
	Excerpt string `json:"excerpt,omitempty"`
	// CreatedAt 职责：发帖时间 RFC3339 字符串；使用：时间展示；边界：服务端生成。
	CreatedAt string `json:"createdAt"`
	// ReplyCount 职责：可见回复数；使用：回复区计数；边界：非负整数。
	ReplyCount int64 `json:"replyCount"`
	// ResourceTypes 职责：帖子本体挂载的可用正文资源类型去重列表（按 blueprint/save/mod/video 顺序）；使用：与列表摘要保持同构；边界：无资源返回空切片。
	ResourceTypes []string `json:"resourceTypes"`
	// Body 职责：帖子原文（纯文本或已绑定真实 ID 的 Markdown）；使用：全文解析或纯文本渲染；边界：最长 10,000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式（plain 或 markdown）；使用：决定渲染管线；边界：缺省按 plain 处理。
	BodyFormat string `json:"bodyFormat"`
	// BodyBlocks 职责：Markdown 正文确认后的块序列；使用：按位插入资源与下架提示；边界：plain 帖为空。
	BodyBlocks []BodyBlock `json:"bodyBlocks,omitempty"`
	// Resources 职责：帖子可见资源列表；使用：按 ID 绑定媒体与资源卡，或旧帖附件区展示；边界：不包含已下架资源。
	Resources []Resource `json:"resources"`
	// Mentions 职责：帖子正文中有效的被提及用户最新信息（按首次出现顺序）；使用：阅读态展示最新昵称并跳转作者主页；边界：已不可用账号由服务端省略。
	Mentions []MentionUser `json:"mentions,omitempty"`
}

// BodyBlock 描述服务端解析出的 Markdown 正文或资源块。
// 职责：向前端确认正文资源插入点及资源展示状态。
// 使用：帖子详情、回复渲染与编辑回填时按序定位图片、视频、资源卡或下架占位。
// 边界：仅在 bodyFormat 为 markdown 时由服务端返回。
type BodyBlock struct {
	// EmbedID 职责：定位网页块；使用：读取对应网页配置；边界：仅 embed 块。
	EmbedID uint `json:"embedId,omitempty"`
	// SurveyID 职责：定位收集表；使用：读取对应题目与统计；边界：仅 survey 块。
	SurveyID uint `json:"surveyId,omitempty"`
	// Type 职责：块类型，取值为 markdown、resource、embed 或 survey；使用：区分正文段和资源插入点；边界：严格按契约值判断。
	Type string `json:"type"`
	// Text 职责：markdown 块的文本内容；使用：辅助核对正文；边界：仅 markdown 块存在。
	Text string `json:"text,omitempty"`
	// ResourceID 职责：资源块关联的资源 ID；使用：在 resources 中查找可见资源；边界：仅 resource 块存在。
	ResourceID uint `json:"resourceId,omitempty"`
	// State 职责：块状态；使用：原位展示内容、下架或关闭提示；边界：收集表额外支持 closed。
	State string `json:"state,omitempty"`
}
