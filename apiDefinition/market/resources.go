package market

// 文件职责：对齐 Slim 资源市场公开与个性化数据。
// 使用：服务按协议将请求和响应投影到 Wails。
// 边界：忽略未知响应字段，可选的审核信息仅由服务端授权返回。

import moderationAPI "DysonSphereBox/apiDefinition/moderation"

// CategoryDTO 职责：展示与筛选分类；使用：资源市场桥接；边界：不含会话凭据。
type CategoryDTO struct {
	// ID 职责：分类编号；使用：展示与筛选分类；边界：遵循市场协议。
	ID uint `json:"id"`
	// Scope 职责：分类范围；使用：展示与筛选分类；边界：resource或mod。
	Scope string `json:"scope"`
	// Code 职责：稳定编码；使用：展示与筛选分类；边界：遵循市场协议。
	Code string `json:"code"`
	// Name 职责：中文分类名；使用：展示与筛选分类；边界：遵循市场协议。
	Name string `json:"name"`
	// ResourceType 职责：适用资源；使用：展示与筛选分类；边界：空值表示通用。
	ResourceType string `json:"resourceType"`
	// ThunderstoreTags 职责：英文标签；使用：展示与筛选分类；边界：忽略大小写。
	ThunderstoreTags []string `json:"thunderstoreTags"`
	// Sort 职责：排序权重；使用：展示与筛选分类；边界：升序。
	Sort int `json:"sort"`
	// Enabled 职责：启用状态；使用：展示与筛选分类；边界：停用时不可投票。
	Enabled bool `json:"enabled"`
}

// Dictionary 职责：读取分类字典；使用：资源市场桥接；边界：不含会话凭据。
type Dictionary struct {
	// ResourceCategories 职责：资源分类；使用：读取分类字典；边界：遵循市场协议。
	ResourceCategories []CategoryDTO `json:"resourceCategories"`
	// ModCategories 职责：模组分类；使用：读取分类字典；边界：遵循市场协议。
	ModCategories []CategoryDTO `json:"modCategories"`
	// ModVoteThreshold 职责：投票生效阈值；使用：读取分类字典；边界：遵循市场协议。
	ModVoteThreshold int `json:"modVoteThreshold"`
}

// MarketPrecheck 职责：承载有效字符门槛；使用：提交前自检；边界：缺省时前端使用默认值。
type MarketPrecheck struct {
	// TitleMinChars 职责：资源标题门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	TitleMinChars *int `json:"titleMinChars,omitempty"`
	// SummaryMinChars 职责：简介门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	SummaryMinChars *int `json:"summaryMinChars,omitempty"`
	// DescriptionMinChars 职责：详细说明门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	DescriptionMinChars *int `json:"descriptionMinChars,omitempty"`
	// ChangelogMinCharsOnUpdate 职责：新版本更新说明门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	ChangelogMinCharsOnUpdate *int `json:"changelogMinCharsOnUpdate,omitempty"`
}

// LimitsDTO 职责：检查发布限制；使用：资源市场桥接；边界：不含会话凭据。
type LimitsDTO struct {
	// Precheck 职责：提供动态发布前置门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	Precheck *MarketPrecheck `json:"precheck,omitempty"`
	// MaxBytes 职责：文件容量上限；使用：检查发布限制；边界：按类型和封面分组。
	MaxBytes map[string]int64 `json:"maxBytes"`
	// Extensions 职责：后缀白名单；使用：检查发布限制；边界：含前导点。
	Extensions map[string][]string `json:"extensions"`
	// QuotaBytes 职责：账户容量；使用：检查发布限制；边界：字节。
	QuotaBytes int64 `json:"quotaBytes"`
	// ReviewBeforePublish 职责：资源先审后显开关；使用：检查发布限制；边界：遵循市场协议。
	ReviewBeforePublish bool `json:"reviewBeforePublish"`
	// ReviewCommentBeforePublish 职责：评价和回复先审后显开关；使用：检查发布限制；边界：遵循市场协议。
	ReviewCommentBeforePublish bool `json:"reviewCommentBeforePublish"`
	// MaxDescriptionChars 职责：限制正文字符；使用：工作台计数；边界：上限两万字符。
	MaxDescriptionChars int `json:"maxDescriptionChars"`
	// MaxDescriptionImages 职责：限制正文图片；使用：新旧图片合计；边界：最多九张。
	MaxDescriptionImages int `json:"maxDescriptionImages"`
	// MaxReviewImages 职责：限制评价配图；使用：保留与新增合计；边界：最多三张。
	MaxReviewImages int `json:"maxReviewImages"`
	// MaxDescriptionEmojis 职责：限制说明表情；使用：富文本编辑器；边界：最多六十个。
	MaxDescriptionEmojis int `json:"maxDescriptionEmojis"`
	// MaxDescriptionStyles 职责：限制样式标记；使用：富文本编辑器；边界：最多三十处。
	MaxDescriptionStyles int `json:"maxDescriptionStyles"`
	// MaxSummaryEmojis 职责：限制简介表情；使用：发布摘要；边界：最多六个。
	MaxSummaryEmojis int `json:"maxSummaryEmojis"`
	// MaxChangelogEmojis 职责：限制更新日志表情；使用：发版；边界：最多十五个。
	MaxChangelogEmojis int `json:"maxChangelogEmojis"`
	// MaxReviewEmojis 职责：限制评价表情；使用：编辑评价；边界：最多十二个。
	MaxReviewEmojis int `json:"maxReviewEmojis"`
	// MaxReplyEmojis 职责：限制作者回复表情；使用：回复评价；边界：最多八个。
	MaxReplyEmojis int `json:"maxReplyEmojis"`
}

// MediaDTO 职责：描述已保存的市场图片；使用：正文插图及评价配图；边界：不包含存储键、签名或本机路径。
type MediaDTO struct {
	// ID 职责：唯一媒体编号；使用：本地代理和编辑保留；边界：由服务端校验归属。
	ID uint `json:"id"`
	// Name 职责：记录图片名称；使用：展示；边界：不可当作路径。
	Name string `json:"name"`
	// ByteSize 职责：记录图片长度；使用：容量提示；边界：以字节计量。
	ByteSize int64 `json:"byteSize"`
	// ContentType 职责：记录图片格式；使用：预览；边界：不授权读取其他类型。
	ContentType string `json:"contentType"`
	// SHA256 职责：记录内容摘要；使用：图片身份；边界：不作为读取凭据。
	SHA256 string `json:"sha256"`
	// SortOrder 职责：描述显示顺序；使用：配图排序；边界：从零开始。
	SortOrder int `json:"sortOrder"`
}

// ResourceQuery 职责：筛选资源列表；使用：资源市场桥接；边界：不含会话凭据。
type ResourceQuery struct {
	// Page 职责：页码；使用：筛选资源列表；边界：默认一。
	Page int `json:"page"`
	// PageSize 职责：页长；使用：筛选资源列表；边界：最多一百。
	PageSize int `json:"pageSize"`
	// ResourceType 职责：资源类型；使用：筛选资源列表；边界：允许逗号分隔。
	ResourceType string `json:"resourceType"`
	// CategoryID 职责：资源分类；使用：筛选资源列表；边界：零表示全部。
	CategoryID uint `json:"categoryId"`
	// ModCategoryID 职责：模组分类；使用：筛选资源列表；边界：零表示全部。
	ModCategoryID uint `json:"modCategoryId"`
	// Keyword 职责：搜索词；使用：筛选资源列表；边界：最多八十字符。
	Keyword string `json:"keyword"`
	// Sort 职责：排序方式；使用：筛选资源列表；边界：默认最新。
	Sort string `json:"sort"`
	// AuthorID 职责：作者编号；使用：筛选资源列表；边界：零表示不限。
	AuthorID uint `json:"authorId"`
}

// AuthorBriefDTO 职责：展示作者；使用：资源市场桥接；边界：不含会话凭据。
type AuthorBriefDTO struct {
	// ID 职责：作者编号；使用：展示作者；边界：遵循市场协议。
	ID uint `json:"id"`
	// Username 职责：用户名；使用：展示作者；边界：遵循市场协议。
	Username string `json:"username"`
	// NickName 职责：昵称；使用：展示作者；边界：遵循市场协议。
	NickName string `json:"nickName"`
	// Avatar 职责：头像；使用：展示作者；边界：遵循市场协议。
	Avatar string `json:"avatar"`
}

// ResourceSummaryDTO 职责：渲染资源摘要；使用：资源市场桥接；边界：不含会话凭据。
type ResourceSummaryDTO struct {
	// ReviewFeedback 职责：承载作者审核反馈；使用：展示审核结果；边界：历史记录可缺省。
	moderationAPI.ReviewFeedback
	// ID 职责：资源编号；使用：渲染资源摘要；边界：遵循市场协议。
	ID uint `json:"id"`
	// ResourceType 职责：类型；使用：渲染资源摘要；边界：遵循市场协议。
	ResourceType string `json:"resourceType"`
	// Source 职责：来源；使用：渲染资源摘要；边界：仅单蓝图与球壳可内联。
	Source string `json:"source"`
	// Title 职责：资源标题；使用：渲染资源摘要；边界：最多八十字符。
	Title string `json:"title"`
	// Summary 职责：简介；使用：渲染资源摘要；边界：最多两百字符。
	Summary string `json:"summary"`
	// CategoryID 职责：分类编号；使用：渲染资源摘要；边界：遵循市场协议。
	CategoryID uint `json:"categoryId"`
	// CategoryName 职责：分类名称；使用：渲染资源摘要；边界：遵循市场协议。
	CategoryName string `json:"categoryName"`
	// ModCategoryIDs 职责：模组分类编号；使用：渲染资源摘要；边界：最多两个。
	ModCategoryIDs []uint `json:"modCategoryIds"`
	// ModCategoryNames 职责：模组分类名；使用：渲染资源摘要；边界：遵循市场协议。
	ModCategoryNames []string `json:"modCategoryNames"`
	// Tags 职责：自定义标签；使用：渲染资源摘要；边界：最多五个。
	Tags []string `json:"tags"`
	// VersionNumber 职责：递增版本；使用：渲染资源摘要；边界：遵循市场协议。
	VersionNumber int `json:"versionNumber"`
	// VersionLabel 职责：展示版本；使用：渲染资源摘要；边界：遵循市场协议。
	VersionLabel string `json:"versionLabel"`
	// FileName 职责：原始文件名；使用：渲染资源摘要；边界：不直接作为落盘路径。
	FileName string `json:"fileName"`
	// FileSize 职责：文件长度；使用：渲染资源摘要；边界：字节。
	FileSize int64 `json:"fileSize"`
	// SHA256 职责：文件摘要；使用：渲染资源摘要；边界：十六进制。
	SHA256 string `json:"sha256"`
	// CoverPreset 职责：标记官方预选封面；使用：列表、详情与创作台回显；边界：独立封面优先，旧服省略。
	CoverPreset string `json:"coverPreset,omitempty"`
	// HasCover 职责：是否有独立上传封面；使用：渲染资源摘要；边界：遵循市场协议。
	HasCover bool `json:"hasCover"`
	// CoverVersion 职责：封面版本；使用：渲染资源摘要；边界：仅用作缓存键。
	CoverVersion string `json:"coverVersion"`
	// State 职责：上架状态；使用：渲染资源摘要；边界：遵循市场协议。
	State string `json:"state"`
	// DownloadCount 职责：去重下载数；使用：渲染资源摘要；边界：遵循市场协议。
	DownloadCount int64 `json:"downloadCount"`
	// LikeCount 职责：点赞数；使用：渲染资源摘要；边界：遵循市场协议。
	LikeCount int64 `json:"likeCount"`
	// RatingAvg 职责：平均分；使用：渲染资源摘要；边界：无评价时为零。
	RatingAvg float64 `json:"ratingAvg"`
	// RatingCount 职责：有效评价数；使用：渲染资源摘要；边界：遵循市场协议。
	RatingCount int64 `json:"ratingCount"`
	// LikedByMe 职责：是否已赞；使用：渲染资源摘要；边界：游客为假。
	LikedByMe bool `json:"likedByMe"`
	// IsOwner 职责：是否本人；使用：渲染资源摘要；边界：游客为假。
	IsOwner bool `json:"isOwner"`
	// CanWithdraw 职责：标识作者下架权限；使用：我的资源；边界：缺省时不可下架。
	CanWithdraw bool `json:"canWithdraw,omitempty"`
	// CanRestore 职责：标识重新上架权限；使用：我的资源；边界：版务处置不可恢复。
	CanRestore bool `json:"canRestore,omitempty"`
	// CanDelete 职责：标识彻底删除权限；使用：我的资源；边界：缺省时不可删除。
	CanDelete bool `json:"canDelete,omitempty"`
	// Author 职责：发布者；使用：渲染资源摘要；边界：遵循市场协议。
	Author AuthorBriefDTO `json:"author"`
	// ModPackage 职责：描述上传模组的 BepInEx 五路布局和依赖摘要；使用：市场卡片与详情；边界：非模组或历史资源为空。
	ModPackage *ModPackageDTO `json:"modPackage,omitempty"`
	// ReviewReason 职责：审核说明；使用：渲染资源摘要；边界：仅作者。
	ReviewReason string `json:"reviewReason,omitempty"`
	// PendingRevision 职责：待审修订；使用：展示资源详情；边界：仅作者。
	PendingRevision *RevisionStatusDTO `json:"pendingRevision"`
	// CreatedAt 职责：创建时间；使用：渲染资源摘要；边界：RFC3339。
	CreatedAt string `json:"createdAt"`
	// UpdatedAt 职责：更新时间；使用：渲染资源摘要；边界：RFC3339。
	UpdatedAt string `json:"updatedAt"`
}

// ModPackageDTO 描述模组 BepInEx 五路布局和依赖摘要。
type ModPackageDTO struct {
	Buckets         []string `json:"buckets"`
	DLLCount        int      `json:"dllCount"`
	SubModCount     int      `json:"subModCount"`
	IsMultiMod      bool     `json:"isMultiMod"`
	HasConfig       bool     `json:"hasConfig"`
	UnwrappedDepth  int      `json:"unwrappedDepth"`
	BepInExRequired string   `json:"bepinexRequired"`
	Dependencies    []string `json:"dependencies"`
}

// ResourcePage 职责：浏览资源分页；使用：资源市场桥接；边界：不含会话凭据。
type ResourcePage struct {
	// List 职责：本页资源；使用：浏览资源分页；边界：遵循市场协议。
	List []ResourceSummaryDTO `json:"list"`
	// Total 职责：总条目数；使用：浏览资源分页；边界：遵循市场协议。
	Total int64 `json:"total"`
	// Page 职责：当前页；使用：浏览资源分页；边界：从一开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：浏览资源分页；边界：遵循市场协议。
	PageSize int `json:"pageSize"`
}

// Home 职责：返回资源分页与可选字典、限制；使用：市场首屏；边界：仅请求元数据时返回后两项。
type Home struct {
	Resources  ResourcePage `json:"resources"`
	Categories *Dictionary  `json:"categories,omitempty"`
	Limits     *LimitsDTO   `json:"limits,omitempty"`
}

// RevisionStatusDTO 职责：跟踪待审修订；使用：资源市场桥接；边界：不含会话凭据。
type RevisionStatusDTO struct {
	// ReviewFeedback 职责：承载作者审核反馈；使用：展示审核结果；边界：历史记录可缺省。
	moderationAPI.ReviewFeedback
	// CoverPreset 职责：记录待审修订的预选封面；使用：修订状态读取；边界：不覆盖已生效版本的封面。
	CoverPreset string `json:"coverPreset,omitempty"`
	// State 职责：修订状态；使用：跟踪待审修订；边界：遵循市场协议。
	State string `json:"state"`
	// Reason 职责：审核说明；使用：跟踪待审修订；边界：仅作者。
	Reason string `json:"reason"`
	// UpdatedAt 职责：更新时间；使用：跟踪待审修订；边界：RFC3339。
	UpdatedAt string `json:"updatedAt"`
}

// ResourceVersionDTO 职责：描述已发布版本；使用：详情更新日志时间线；边界：顺序和去重由服务端确定。
type ResourceVersionDTO struct {
	// VersionNumber 职责：标识版本序号；使用：历史排序；边界：仅同一资源内有效。
	VersionNumber int `json:"versionNumber"`
	// VersionLabel 职责：展示版本名；使用：时间线标题；边界：不用于比较大小。
	VersionLabel string `json:"versionLabel"`
	// Changelog 职责：记录更新内容；使用：版本详情；边界：不含正文插图。
	Changelog string `json:"changelog"`
	// GameVersion 职责：说明适用游戏版本；使用：历史详情；边界：不参与安装判断。
	GameVersion string `json:"gameVersion"`
	// FileName 职责：展示发布文件名；使用：版本说明；边界：不作为本机路径。
	FileName string `json:"fileName"`
	// FileSize 职责：展示文件字节数；使用：版本说明；边界：不作为下载校验依据。
	FileSize int64 `json:"fileSize"`
	// PublishedAt 职责：标识发布时间；使用：时间线展示；边界：保留服务端时间。
	PublishedAt string `json:"publishedAt"`
}

// ResourceDetailDTO 职责：展示资源详情；使用：资源市场桥接；边界：不含会话凭据。
type ResourceDetailDTO struct {
	// Versions 职责：展示更新历史；使用：资源详情；边界：最多五十条，缺省为空数组。
	Versions []ResourceVersionDTO `json:"versions"`
	// DescriptionImages 职责：提供正文插图；使用：关联数字占位符；边界：不返回本机路径。
	DescriptionImages []MediaDTO `json:"descriptionImages"`
	// ResourceSummaryDTO 职责：列表共享字段；使用：展示资源详情；边界：遵循市场协议。
	ResourceSummaryDTO
	// Description 职责：Markdown 正文；使用：展示资源详情；边界：最多两万字符。
	Description string `json:"description"`
	// Changelog 职责：更新说明；使用：展示资源详情；边界：最多一千字符。
	Changelog string `json:"changelog"`
	// GameVersion 职责：适用游戏版本；使用：展示资源详情；边界：遵循市场协议。
	GameVersion string `json:"gameVersion"`
	// BlueprintPreviewAvailable 职责：标识是否可读取编码；使用：展示资源详情；边界：仅单蓝图和球壳，整合包不可预览。
	BlueprintPreviewAvailable bool `json:"blueprintPreviewAvailable"`
	// RatingDist 职责：星级分布；使用：展示资源详情；边界：一至五星。
	RatingDist map[string]int64 `json:"ratingDist"`
	// MyReview 职责：本人评价；使用：展示资源详情；边界：游客或未评价为空。
	MyReview *ResourceReviewDTO `json:"myReview"`
}

// BlueprintPreview 职责：预览和导入单蓝图或球壳；使用：资源市场桥接；边界：不含会话凭据。
type BlueprintPreview struct {
	// Name 职责：资源名称；使用：预览和导入；边界：不能直接用作路径。
	Name string `json:"name"`
	// BlueprintCode 职责：蓝图或球壳编码；使用：预览和导入；边界：不写入日志。
	BlueprintCode string `json:"blueprintCode"`
}

// ResourceReviewDTO 职责：展示评分与作者回复；使用：资源市场桥接；边界：不含会话凭据。
type ResourceReviewDTO struct {
	// AuthorReplyModeration 职责：单独记录作者回复的反馈；使用：编辑回复；边界：仅对应作者可见。
	AuthorReplyModeration *moderationAPI.ReviewFeedback `json:"authorReplyModeration,omitempty"`
	// ReviewFeedback 职责：承载作者审核反馈；使用：展示审核结果；边界：历史记录可缺省。
	moderationAPI.ReviewFeedback
	// Images 职责：提供评价配图；使用：详情展示与编辑保留；边界：最多三张。
	Images []MediaDTO `json:"images"`
	// ID 职责：评价编号；使用：展示评分与作者回复；边界：遵循市场协议。
	ID uint `json:"id"`
	// ResourceID 职责：资源编号；使用：展示评分与作者回复；边界：遵循市场协议。
	ResourceID uint `json:"resourceId"`
	// Rating 职责：评分；使用：展示评分与作者回复；边界：一至五星。
	Rating int `json:"rating"`
	// Body 职责：正文；使用：展示评分与作者回复；边界：最多一千字符。
	Body string `json:"body"`
	// Author 职责：评价人；使用：展示评分与作者回复；边界：遵循市场协议。
	Author AuthorBriefDTO `json:"author"`
	// AuthorReply 职责：作者回复；使用：展示评分与作者回复；边界：无回复为空。
	AuthorReply string `json:"authorReply"`
	// AuthorReplyAt 职责：回复时间；使用：展示评分与作者回复；边界：无回复为空。
	AuthorReplyAt string `json:"authorReplyAt"`
	// IsMine 职责：是否本人评价；使用：展示评分与作者回复；边界：游客为假。
	IsMine bool `json:"isMine"`
	// State 职责：评价审核状态；使用：展示评分与作者回复；边界：可见性由服务端判定。
	State string `json:"state,omitempty"`
	// ReviewReason 职责：评价审核原因；使用：展示评分与作者回复；边界：仅本人。
	ReviewReason string `json:"reviewReason,omitempty"`
	// AuthorReplyState 职责：回复审核状态；使用：展示评分与作者回复；边界：无回复为空。
	AuthorReplyState string `json:"authorReplyState,omitempty"`
	// AuthorReplyReviewReason 职责：回复审核说明；使用：展示评分与作者回复；边界：仅作者。
	AuthorReplyReviewReason string `json:"authorReplyReviewReason,omitempty"`
	// CreatedAt 职责：创建时间；使用：展示评分与作者回复；边界：RFC3339。
	CreatedAt string `json:"createdAt"`
	// UpdatedAt 职责：更新时间；使用：展示评分与作者回复；边界：RFC3339。
	UpdatedAt string `json:"updatedAt"`
}

// ReviewPage 职责：展示评价分页；使用：资源市场桥接；边界：不含会话凭据。
type ReviewPage struct {
	// List 职责：本页评价；使用：展示评价分页；边界：遵循市场协议。
	List []ResourceReviewDTO `json:"list"`
	// Total 职责：总条目数；使用：展示评价分页；边界：遵循市场协议。
	Total int64 `json:"total"`
	// Page 职责：当前页；使用：展示评价分页；边界：从一开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：展示评价分页；边界：遵循市场协议。
	PageSize int `json:"pageSize"`
}

// Overview 职责：查看我的发布；使用：资源市场桥接；边界：不含会话凭据。
type Overview struct {
	// UsedBytes 职责：已用容量；使用：查看我的发布；边界：字节。
	UsedBytes int64 `json:"usedBytes"`
	// QuotaBytes 职责：总配额；使用：查看我的发布；边界：字节。
	QuotaBytes int64 `json:"quotaBytes"`
	// TotalResources 职责：发布总数；使用：查看我的发布；边界：遵循市场协议。
	TotalResources int64 `json:"totalResources"`
	// VisibleCount 职责：上架数；使用：查看我的发布；边界：遵循市场协议。
	VisibleCount int64 `json:"visibleCount"`
	// PendingCount 职责：待审数；使用：查看我的发布；边界：遵循市场协议。
	PendingCount int64 `json:"pendingCount"`
	// RejectedCount 职责：驳回数；使用：查看我的发布；边界：遵循市场协议。
	RejectedCount int64 `json:"rejectedCount"`
	// WithdrawnCount 职责：记录作者下架资源数；使用：我的资源筛选；边界：不含版务下架。
	WithdrawnCount int64 `json:"withdrawnCount"`
	// TotalDownloads 职责：下载总数；使用：查看我的发布；边界：遵循市场协议。
	TotalDownloads int64 `json:"totalDownloads"`
	// TotalLikes 职责：获赞总数；使用：查看我的发布；边界：遵循市场协议。
	TotalLikes int64 `json:"totalLikes"`
}
