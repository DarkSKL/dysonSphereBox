package forum

// 文件职责：声明本人创作概览、配额、帖子管理与状态回执。
// 使用：创作管理按状态分页，作者私读详情用于编辑回填。
// 边界：本人可见的审核和管理信息不属于公开帖子摘要。

// MyOverview 描述当前登录作者的创作概览与配额。
// 职责：映射 GET /client/forum/my/overview 响应。
// 使用：ForumService.MyOverview 返回。
// 边界：仅当前登录会话有效。
type MyOverview struct {
	// FavoriteCount 职责：传递收藏数；使用：论坛互动视图；边界：缺省取零值。
	FavoriteCount int64 `json:"favoriteCount"`
	// Quota 职责：托管空间已用与上限；使用：空间进度条；边界：非空结构体。
	Quota MyQuota `json:"quota"`
	// PostCounts 职责：各状态帖子计数；使用：管理筛选计数与提醒；边界：非空结构体。
	PostCounts MyPostCounts `json:"postCounts"`
}

// MyPostCounts 描述当前账号各生命周期状态的帖子数量。
// 职责：同步筛选标签计数与本人主页「创作管理」卡片数字。
// 使用：MyOverview.PostCounts 字段。
// 边界：各项均为非负整数。
type MyPostCounts struct {
	// All 职责：全部帖子总数；使用：「全部」标签计数；边界：非负整数。
	All int64 `json:"all"`
	// Published 职责：已发布帖子数；使用：「已发布」计数与主页卡片展示；边界：非负整数。
	Published int64 `json:"published"`
	// Pending 职责：审核中帖子数；使用：「审核中」计数；边界：非负整数。
	Pending int64 `json:"pending"`
	// Rejected 职责：审核未通过帖子数；使用：「未通过」计数与顶栏红点判断；边界：非负整数。
	Rejected int64 `json:"rejected"`
	// Withdrawn 职责：作者下架帖子数；使用：「已下架」计数；边界：不包含版务隐藏。
	Withdrawn int64 `json:"withdrawn"`
	// Hidden 职责：版务隐藏帖子数；使用：「版务隐藏」计数；边界：不包含作者下架。
	Hidden int64 `json:"hidden"`
}

// MyQuota 描述当前账号论坛资源存储配额。
// 职责：承载已用字节数与当前账号配额上限。
// 使用：MyOverview.Quota 字段供创作管理左侧空间进度条展示。
// 边界：包括帖子与回复的托管文件和计费内联蓝图；解绑和删帖后立即扣减。
type MyQuota struct {
	// UsedBytes 职责：当前已占用托管字节数；使用：空间展示与进度计算；边界：非负整数。
	UsedBytes int64 `json:"usedBytes"`
	// LimitBytes 职责：账号托管配额上限字节数（2147483648）；使用：空间上限展示；边界：正整数。
	LimitBytes int64 `json:"limitBytes"`
}

// Quota 职责：复用个人总览的配额结构；使用：论坛限制回执；边界：保持旧总览类型兼容。
type Quota = MyQuota

// MyPostListRequest 描述「我的帖子」分页查询参数。
// 职责：携带会话键、状态筛选、关键词搜索与分页参数。
// 使用：ForumService.MyPosts 调用。
// 边界：Status 仅允许空、all、published、pending、rejected、withdrawn、hidden；Keyword 最多 120 字符。
type MyPostListRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// Status 职责：状态筛选枚举；使用：切换全部/已发布/审核中/未通过/已下架；边界：空按 all 处理。
	Status string `json:"status,omitempty"`
	// Keyword 职责：搜索关键词；使用：按标题/正文过滤我的帖子；边界：去首尾空白后最多 120 字符。
	Keyword string `json:"keyword,omitempty"`
	// Page 职责：页码；使用：分页查询；边界：小于 1 时归一化为 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页查询；边界：默认 20，最大 100。
	PageSize int `json:"pageSize"`
	// Force 职责：显式刷新；使用：客户端控制；边界：不发送给服务端。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// MyPostPage 描述「我的帖子」分页结果。
// 职责：映射 GET /client/forum/my/posts 响应。
// 使用：创作管理页面渲染与分页器同步。
// 边界：List 保证初始化为非 nil 切片。
type MyPostPage struct {
	// Page 职责：当前页码；使用：分页器同步；边界：从 1 开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页器同步；边界：1 到 100。
	PageSize int `json:"pageSize"`
	// Total 职责：符合筛选条件的帖子总数；使用：计算总页数；边界：非负整数。
	Total int64 `json:"total"`
	// List 职责：当前页我的帖子摘要列表；使用：列表渲染；边界：无数据时为空数组。
	List []MyPostSummary `json:"list"`
}

// MyPostSummary 描述「我的帖子」全生命周期分页中的单条记录。
// 职责：在 PostSummary 基础上补充状态、审核/下架原因、占用体积与操作权限。
// 使用：MyPostPage.List 供创作管理列表渲染。
// 边界：仅当前登录作者可见。
type MyPostSummary struct {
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
	// CoverResourceID 职责：独立封面或首图 ID；使用：管理列表缩略图；边界：无封面时省略。
	CoverResourceID uint `json:"coverResourceId,omitempty"`
	// ID 职责：帖子稳定正整数 ID；使用：查看、编辑与删除；边界：正整数。
	ID uint `json:"id"`
	// Category 职责：所属分类；使用：分类展示；边界：允许展示停用分类。
	Category Category `json:"category"`
	// Title 职责：帖子标题；使用：列表标题展示；边界：纯文本。
	Title string `json:"title"`
	// IsFeatured 职责：承载服务端精华状态；使用：我的帖子列表展示精华标识；边界：旧服务端缺省时为 false。
	IsFeatured bool `json:"isFeatured"`
	// FeaturedAt 职责：承载设为精华的 RFC3339 UTC 时间；使用：创作管理列表展示设精时间；边界：未设精或缺省时为空串，序列化时省略。
	FeaturedAt string `json:"featuredAt,omitempty"`
	// AuthorID 职责：作者数字 ID；使用：归属标识；边界：正整数。
	AuthorID uint `json:"authorId"`
	// AuthorName 职责：作者展示名；使用：署名展示；边界：服务端返回。
	AuthorName string `json:"authorName"`
	// AuthorAvatar 职责：作者头像地址；使用：展示；边界：可为空。
	AuthorAvatar string `json:"authorAvatar,omitempty"`
	// AuthorTitle 职责：承载作者佩戴的头衔；使用：我的帖子列表署名；边界：未佩戴或旧服务端缺省时省略。
	AuthorTitle *TitleBadge `json:"authorTitle,omitempty"`
	// Excerpt 职责：正文纯文本摘要；使用：列表辅助展示；边界：至多 180 字符。
	Excerpt string `json:"excerpt,omitempty"`
	// CreatedAt 职责：首次创建时间 RFC3339；使用：时间展示；边界：服务端返回。
	CreatedAt string `json:"createdAt"`
	// ReplyCount 职责：可见回复数；使用：列表计数；边界：非负整数。
	ReplyCount int64 `json:"replyCount"`
	// ResourceTypes 职责：可用正文资源类型去重列表；使用：附件类型提示；边界：无资源为空切片。
	ResourceTypes []string `json:"resourceTypes"`
	// Status 职责：帖子生命周期状态（published/pending/rejected/withdrawn/hidden）；使用：状态标签与筛选；边界：服务端枚举。
	Status string `json:"status"`
	// Review 职责：当前关联审核记录；使用：展示审核状态与理由；边界：无审核记录时为空。
	Review *PublicationReview `json:"review,omitempty"`
	// ReviewReason 职责：审核未通过理由；使用：行内驳回原因展示；边界：仅存在时非空。
	ReviewReason string `json:"reviewReason,omitempty"`
	// ModerationReason 职责：版务隐藏/下架说明；使用：行内下架说明展示；边界：仅存在时非空。
	ModerationReason string `json:"moderationReason,omitempty"`
	// StorageBytes 职责：该帖托管文件总字节数（含封面）；使用：占用体积与删帖释放提示；边界：非负整数。
	StorageBytes int64 `json:"storageBytes"`
	// UpdatedAt 职责：最近更新时间 RFC3339；使用：按更新倒序与时间展示；边界：服务端返回。
	UpdatedAt string `json:"updatedAt"`
	// CanEdit 职责：当前是否允许编辑或重提；使用：控制编辑按钮；边界：除 hidden 外为 true。
	CanEdit bool `json:"canEdit"`
	// CanWithdraw 职责：标记作者下架权限；使用：管理列表；边界：仅公开帖子。
	CanWithdraw bool `json:"canWithdraw"`
	// CanRestore 职责：标记重新上架权限；使用：管理列表；边界：版务隐藏时不可恢复。
	CanRestore bool `json:"canRestore"`
	// CanDelete 职责：当前是否允许删除；使用：控制删除按钮；边界：作者本人所有状态均为 true。
	CanDelete bool `json:"canDelete"`
}

// MyPostDetail 描述作者私有帖子完整详情。
// 职责：映射 GET /client/forum/my/posts/:id，供预览待审/隐藏帖和回填编辑画布使用。
// 使用：ForumService.MyPostDetail 返回。
// 边界：他人私有详情由服务端返回 notFound；资源下架保留 takenDown 块。
type MyPostDetail struct {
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
	// CoverResourceID 职责：独立封面资源 ID；使用：编辑态封面回显；边界：无封面时为 0。
	CoverResourceID uint `json:"coverResourceId,omitempty"`
	// ID 职责：帖子稳定正整数 ID；使用：编辑提交与删除；边界：正整数。
	ID uint `json:"id"`
	// Category 职责：所属分类；使用：编辑态板块回填（支持保留已停用分类）；边界：可能为停用分类。
	Category Category `json:"category"`
	// Title 职责：帖子标题；使用：编辑与预览标题；边界：纯文本。
	Title string `json:"title"`
	// IsFeatured 职责：承载服务端精华状态；使用：我的帖子详情展示精华标识；边界：旧服务端缺省时为 false。
	IsFeatured bool `json:"isFeatured"`
	// FeaturedAt 职责：承载设为精华的 RFC3339 UTC 时间；使用：私有预览展示设精时间；边界：未设精或缺省时为空串，序列化时省略。
	FeaturedAt string `json:"featuredAt,omitempty"`
	// AuthorID 职责：作者数字 ID；使用：归属校验；边界：正整数。
	AuthorID uint `json:"authorId"`
	// AuthorName 职责：作者展示名；使用：署名展示；边界：服务端返回。
	AuthorName string `json:"authorName"`
	// AuthorAvatar 职责：作者头像；使用：预览展示；边界：可为空。
	AuthorAvatar string `json:"authorAvatar,omitempty"`
	// AuthorTitle 职责：承载作者佩戴的头衔；使用：私有帖子预览署名；边界：未佩戴或旧服务端缺省时省略。
	AuthorTitle *TitleBadge `json:"authorTitle,omitempty"`
	// Excerpt 职责：正文摘要；使用：辅助展示；边界：至多 180 字符。
	Excerpt string `json:"excerpt,omitempty"`
	// CreatedAt 职责：首次创建时间 RFC3339；使用：时间展示；边界：服务端返回。
	CreatedAt string `json:"createdAt"`
	// ReplyCount 职责：可见回复数；使用：统计展示；边界：非负整数。
	ReplyCount int64 `json:"replyCount"`
	// ResourceTypes 职责：可用正文资源类型列表；使用：同构展示；边界：非 nil 切片。
	ResourceTypes []string `json:"resourceTypes"`
	// Status 职责：帖子状态（published/pending/rejected/withdrawn/hidden）；使用：编辑模式与预览态提示；边界：服务端枚举。
	Status string `json:"status"`
	// Review 职责：当前关联审核记录；使用：展示审核状态与原因；边界：可为空。
	Review *PublicationReview `json:"review,omitempty"`
	// ReviewReason 职责：审核驳回理由；使用：编辑页顶部审核反馈条；边界：可为空。
	ReviewReason string `json:"reviewReason,omitempty"`
	// ModerationReason 职责：版务隐藏说明；使用：隐藏帖私读提示；边界：可为空。
	ModerationReason string `json:"moderationReason,omitempty"`
	// StorageBytes 职责：本帖托管文件总字节数；使用：体积与删除提示；边界：非负整数。
	StorageBytes int64 `json:"storageBytes"`
	// UpdatedAt 职责：最近更新时间 RFC3339；使用：时间展示；边界：服务端返回。
	UpdatedAt string `json:"updatedAt"`
	// CanEdit 职责：是否允许编辑重提；使用：控制编辑入口；边界：hidden 为 false。
	CanEdit bool `json:"canEdit"`
	// CanWithdraw 职责：标记作者下架权限；使用：私有详情；边界：仅公开帖子。
	CanWithdraw bool `json:"canWithdraw"`
	// CanRestore 职责：标记重新上架权限；使用：私有详情；边界：版务隐藏时不可恢复。
	CanRestore bool `json:"canRestore"`
	// CanDelete 职责：是否允许删除；使用：控制删除入口；边界：作者本人为 true。
	CanDelete bool `json:"canDelete"`
	// Body 职责：帖子完整原文；使用：编辑回填与私有预览；边界：最长 10,000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式（plain 或 markdown）；使用：决定编辑保留策略与渲染管线；边界：缺省按 plain 处理。
	BodyFormat string `json:"bodyFormat"`
	// BodyBlocks 职责：Markdown 正文块序列；使用：还原已有资源及 takenDown 下架占位；边界：plain 帖为空。
	BodyBlocks []BodyBlock `json:"bodyBlocks,omitempty"`
	// Resources 职责：帖子可用资源列表；使用：编辑回填远端媒体/附件与私读展示；边界：不包含已下架资源。
	Resources []Resource `json:"resources"`
	// Mentions 职责：帖子正文中有效的被提及用户最新信息（按首次出现顺序）；使用：私读展示与编辑回填最新昵称；边界：已不可用账号由服务端省略。
	Mentions []MentionUser `json:"mentions,omitempty"`
}

// DeletePostRequest 描述作者管理本人帖子的请求参数。
// 职责：携带会话键与目标帖子 ID。
// 使用：ForumService 下架、重新上架和删除帖子时复用。
// 边界：PostID 必须大于 0；服务端校验作者身份。
type DeletePostRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：目标帖子 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
}

// PostStateResult 职责：承接帖子可见性变更回执；使用：作者下架和重新上架；边界：按作者侧状态返回。
type PostStateResult struct {
	// ID 职责：标识目标帖子；使用：写后核对；边界：正整数。
	ID uint `json:"id"`
	// Status 职责：记录变更后状态；使用：操作反馈；边界：取 withdrawn 或 published。
	Status string `json:"status"`
}
