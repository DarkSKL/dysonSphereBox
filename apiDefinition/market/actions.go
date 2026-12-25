package market

// 文件职责：对齐 Slim 资源市场公开与个性化数据。
// 使用：服务按协议将请求和响应投影到 Wails。
// 边界：忽略未知响应字段，可选的审核信息仅由服务端授权返回。

// PublishMeta 职责：提交资源元信息；使用：资源市场桥接；边界：不含会话凭据。
type PublishMeta struct {
	// RequestID 职责：幂等键；使用：提交资源元信息；边界：UUID。
	RequestID string `json:"requestId"`
	// ResourceType 职责：资源类型；使用：提交资源元信息；边界：仅新建。
	ResourceType string `json:"resourceType,omitempty"`
	// Source 职责：资源来源；使用：提交资源元信息；边界：仅新建。
	Source string `json:"source,omitempty"`
	// Title 职责：标题；使用：提交资源元信息；边界：遵循市场协议。
	Title string `json:"title"`
	// Summary 职责：简介；使用：提交资源元信息；边界：遵循市场协议。
	Summary string `json:"summary"`
	// Description 职责：Markdown 正文；使用：提交资源元信息；边界：最多两万字符。
	Description string `json:"description"`
	// CategoryID 职责：分类编号；使用：提交资源元信息；边界：遵循市场协议。
	CategoryID uint `json:"categoryId"`
	// ModCategoryIDs 职责：模组分类；使用：提交资源元信息；边界：最多两个。
	ModCategoryIDs []uint `json:"modCategoryIds"`
	// Tags 职责：自定义标签；使用：提交资源元信息；边界：最多五个。
	Tags []string `json:"tags"`
	// VersionLabel 职责：展示版本号；使用：提交资源元信息；边界：上传新版本必填。
	VersionLabel string `json:"versionLabel"`
	// Changelog 职责：更新日志；使用：提交资源元信息；边界：遵循市场协议。
	Changelog string `json:"changelog"`
	// GameVersion 职责：游戏版本；使用：提交资源元信息；边界：遵循市场协议。
	GameVersion string `json:"gameVersion"`
	// BlueprintCode 职责：资源编码；使用：提交资源元信息；边界：仅内联蓝图或球壳。
	BlueprintCode string `json:"blueprintCode"`
	// CoverPreset 职责：传递官方封面标识；使用：发布和修订共用 meta；边界：不与上传封面同时提交，空值不改变已选预设。
	CoverPreset string `json:"coverPreset,omitempty"`
	// RemoveCover 职责：删除原封面；使用：提交资源元信息；边界：仅更新。
	RemoveCover bool `json:"removeCover,omitempty"`
}

// ReviewRequest 职责：提交评价；使用：JSON 与 multipart 共用；边界：不含会话凭据或本机路径。
type ReviewRequest struct {
	// Rating 职责：星级；使用：提交评价；边界：一至五星。
	Rating int `json:"rating"`
	// Body 职责：正文；使用：提交评价；边界：最多一千字符。
	Body string `json:"body"`
	// KeepImageIDs 职责：列出保留的原图；使用：所有评价提交；边界：空数组表示不保留原图。
	KeepImageIDs []uint `json:"keepImageIds"`
}

// PublishResult 职责：确认发布或下架；使用：资源市场桥接；边界：不含会话凭据。
type PublishResult struct {
	// ID 职责：资源编号；使用：确认发布或下架；边界：遵循市场协议。
	ID uint `json:"id"`
	// State 职责：上架状态；使用：确认发布或下架；边界：遵循市场协议。
	State string `json:"state"`
	// ReviewID 职责：审核编号；使用：确认发布或下架；边界：无审核时为零。
	ReviewID uint `json:"reviewId"`
	// PendingRevisionState 职责：修订审核状态；使用：确认发布或下架；边界：仅更新。
	PendingRevisionState string `json:"pendingRevisionState,omitempty"`
}

// DeleteResourceResult 职责：承接作者彻底删除回执；使用：清理资源详情和编辑标签；边界：不能用下架状态替代删除确认。
type DeleteResourceResult struct {
	// ID 职责：标识已删资源；使用：核对操作目标；边界：正整数。
	ID uint `json:"id"`
	// Deleted 职责：确认资源已删除；使用：判定清理时机；边界：重复删除成功也为 true。
	Deleted bool `json:"deleted"`
}

// LikeResult 职责：回显点赞结果；使用：资源市场桥接；边界：不含会话凭据。
type LikeResult struct {
	// ResourceID 职责：资源编号；使用：回显点赞结果；边界：仅资源。
	ResourceID uint `json:"resourceId,omitempty"`
	// ModKey 职责：模组键；使用：回显点赞结果；边界：仅模组。
	ModKey string `json:"modKey,omitempty"`
	// Liked 职责：本次点赞目标；使用：回显点赞结果；边界：遵循市场协议。
	Liked bool `json:"liked"`
	// LikeCount 职责：最新点赞数；使用：回显点赞结果；边界：遵循市场协议。
	LikeCount int64 `json:"likeCount"`
}

// ReviewResult 职责：回显最新评分；使用：资源市场桥接；边界：不含会话凭据。
type ReviewResult struct {
	// Review 职责：本人评价；使用：回显最新评分；边界：撤回时为空。
	Review *ResourceReviewDTO `json:"review"`
	// RatingAvg 职责：平均分；使用：回显最新评分；边界：遵循市场协议。
	RatingAvg float64 `json:"ratingAvg"`
	// RatingCount 职责：评价数；使用：回显最新评分；边界：遵循市场协议。
	RatingCount int64 `json:"ratingCount"`
	// RatingDist 职责：星级分布；使用：回显最新评分；边界：遵循市场协议。
	RatingDist map[string]int64 `json:"ratingDist"`
}

// ShareResult 职责：创建分享卡片；使用：资源市场桥接；边界：不含会话凭据。
type ShareResult struct {
	// ShareCode 职责：分享短码；使用：创建分享卡片；边界：八位。
	ShareCode string `json:"shareCode"`
	// CanonicalPath 职责：规范路径；使用：创建分享卡片；边界：遵循市场协议。
	CanonicalPath string `json:"canonicalPath"`
	// ShareURL 职责：官网分享地址；使用：创建分享卡片；边界：遵循市场协议。
	ShareURL string `json:"shareUrl"`
	// DeepLink 职责：桌面唤起地址；使用：创建分享卡片；边界：遵循市场协议。
	DeepLink string `json:"deepLink"`
}

// ShareTarget 职责：解析分享短码；使用：资源市场桥接；边界：不含会话凭据。
type ShareTarget struct {
	// ShareCode 职责：分享短码；使用：解析分享短码；边界：保留大小写。
	ShareCode string `json:"shareCode"`
	// ResourceID 职责：资源编号；使用：解析分享短码；边界：遵循市场协议。
	ResourceID uint `json:"resourceId"`
	// ResourceType 职责：资源类型；使用：解析分享短码；边界：遵循市场协议。
	ResourceType string `json:"resourceType"`
	// Title 职责：资源标题；使用：解析分享短码；边界：遵循市场协议。
	Title string `json:"title"`
	// AuthorUsername 职责：作者用户名；使用：解析分享短码；边界：遵循市场协议。
	AuthorUsername string `json:"authorUsername"`
}

// ReportResult 职责：确认举报；使用：资源市场桥接；边界：不含会话凭据。
type ReportResult struct {
	// ID 职责：举报编号；使用：确认举报；边界：遵循市场协议。
	ID uint `json:"id"`
	// Status 职责：受理状态；使用：确认举报；边界：遵循市场协议。
	Status string `json:"status"`
}

// ModMetaItemDTO 职责：聚合模组点赞与分类；使用：资源市场桥接；边界：不含会话凭据。
type ModMetaItemDTO struct {
	// ModKey 职责：跨版本模组键；使用：聚合模组点赞与分类；边界：不含版本。
	ModKey string `json:"modKey"`
	// LikeCount 职责：点赞数；使用：聚合模组点赞与分类；边界：遵循市场协议。
	LikeCount int64 `json:"likeCount"`
	// LikedByMe 职责：本人点赞；使用：聚合模组点赞与分类；边界：游客为假。
	LikedByMe bool `json:"likedByMe"`
	// CategoryIDs 职责：生效分类；使用：聚合模组点赞与分类；边界：自动映射时可为空。
	CategoryIDs []uint `json:"categoryIds"`
	// CategorySource 职责：生效来源；使用：聚合模组点赞与分类；边界：锁定优先。
	CategorySource string `json:"categorySource"`
	// Locked 职责：管理员锁定；使用：聚合模组点赞与分类；边界：锁定后禁止自动补充。
	Locked bool `json:"locked"`
	// VoteCounts 职责：各分类票数；使用：聚合模组点赞与分类；边界：键为分类编号。
	VoteCounts map[string]int64 `json:"voteCounts"`
	// MyVoteCategoryIDs 职责：本人投票；使用：聚合模组点赞与分类；边界：最多两个。
	MyVoteCategoryIDs []uint `json:"myVoteCategoryIds"`
}

// ModMarketMeta 职责：读取模组全量统计；使用：资源市场桥接；边界：不含会话凭据。
type ModMarketMeta struct {
	// Items 职责：模组统计；使用：读取模组全量统计；边界：遵循市场协议。
	Items []ModMetaItemDTO `json:"items"`
	// VoteThreshold 职责：分类生效阈值；使用：读取模组全量统计；边界：遵循市场协议。
	VoteThreshold int `json:"voteThreshold"`
}
