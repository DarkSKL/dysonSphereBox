package forum

// 文件职责：定义帖子回复的读取、定位、发布与撤回契约。
// 使用：详情页加载主楼和子回复，通知跳转时查询回复位置。
// 边界：主楼分页与子回复分页独立，预览不代表完整子回复列表。

// ReplyListRequest 描述回复分页查询参数。
// 职责：携带会话键、帖子 ID 和分页信息。
// 使用：ForumService.Replies 调用。
// 边界：PostID 必须大于 0。
type ReplyListRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：目标帖子 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
	// Page 职责：页码；使用：分页查询；边界：小于 1 时归一化为 1。
	Page int `json:"page"`
	// PageSize 职责：每页数量；使用：分页查询；边界：默认 20，最大 100。
	PageSize int `json:"pageSize"`
	// Force 职责：绕过已保存的快照；使用：手动刷新或写后重新读取；边界：不发送给服务端。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：回读 Go 快照；使用：轻事件投影；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// ReplyChildrenRequest 描述指定顶层主楼下的子回复分页查询参数。
// 职责：携带会话键、帖子 ID、主楼回复 ID 与子回复分页参数。
// 使用：ForumService.ReplyChildren 调用。
// 边界：PostID 与 ReplyID 均必须大于 0，且 ReplyID 必须为顶层主楼 ID。
type ReplyChildrenRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：所属帖子 ID；使用：替换路径参数与失效范围绑定；边界：必须为正整数。
	PostID uint `json:"postId"`
	// ReplyID 职责：目标顶层主楼回复 ID；使用：替换路径参数；边界：必须为正整数。
	ReplyID uint `json:"replyId"`
	// Page 职责：子回复页码；使用：分页查询；边界：小于 1 时归一化为 1。
	Page int `json:"page"`
	// PageSize 职责：每页子回复数量；使用：分页查询；边界：默认 10，最大 100。
	PageSize int `json:"pageSize"`
	// Force 职责：绕过进程内视图快照；使用：强制刷新子回复；边界：不发送给服务端。
	Force bool `json:"force,omitempty"`
	// SnapshotOnly 职责：仅回读 Go 快照；使用：静默同步；边界：未命中不联网。
	SnapshotOnly bool `json:"snapshotOnly,omitempty"`
}

// ReplyPage 描述回复分页结果。
// 职责：映射服务端回复分页响应。
// 使用：帖子详情回复区渲染。
// 边界：List 保证初始化为非 nil 切片。
type ReplyPage struct {
	// Page 职责：当前页码；使用：分页器同步；边界：从 1 开始。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页器同步；边界：1 到 100。
	PageSize int `json:"pageSize"`
	// Total 职责：可见回复总数；使用：计算总页数；边界：非负整数。
	Total int64 `json:"total"`
	// List 职责：当前页回复列表；使用：回复渲染；边界：无数据时为空数组。
	List []Reply `json:"list"`
}

// Reply 描述帖子下的单条可见回复（主楼或主楼下的二级子回复）。
// 职责：承载回复上下层归属、作者信息、正文、Markdown 块、图片与蓝图、被提及用户及主楼子回复预览。
// 使用：帖子详情主楼回复分页、子回复分页及提交回复后的返回展示。
// 边界：回复图片与蓝图仅出现在本回复的 Resources 中；仅顶层主楼携带 SubReplyCount 与 SubReplies。
type Reply struct {
	// LikeCount 职责：传递获赞数；使用：论坛互动视图；边界：缺省取零值。
	LikeCount int64 `json:"likeCount"`
	// Liked 职责：传递当前账号是否点赞；使用：论坛互动视图；边界：缺省取零值。
	Liked bool `json:"liked"`
	// ID 职责：回复正整数 ID；使用：列表键、回复目标绑定与举报；边界：正整数。
	ID uint `json:"id"`
	// PostID 职责：所属帖子 ID；使用：归属核对；边界：正整数。
	PostID uint `json:"postId"`
	// RootReplyID 职责：所属顶层主楼回复 ID；使用：区分主楼（0）与二级子回复归属；边界：顶层主楼为 0，子回复为正整数。
	RootReplyID uint `json:"rootReplyId"`
	// ReplyToReplyID 职责：直接回复的目标回复 ID；使用：隐式记录上下层回复链；边界：顶层主楼为 0，子回复为正整数。
	ReplyToReplyID uint `json:"replyToReplyId"`
	// AuthorID 职责：回复作者数字用户 ID；使用：点击回复作者进入主页；边界：正整数。
	AuthorID uint `json:"authorId"`
	// AuthorName 职责：回复作者展示名；使用：署名展示；边界：服务端返回。
	AuthorName string `json:"authorName"`
	// AuthorAvatar 职责：回复作者头像地址；使用：回复列表头像展示；边界：缺省为空串。
	AuthorAvatar string `json:"authorAvatar,omitempty"`
	// AuthorTitle 职责：承载作者佩戴的头衔；使用：回复署名；边界：未佩戴或旧服务端缺省时省略。
	AuthorTitle *TitleBadge `json:"authorTitle,omitempty"`
	// CreatedAt 职责：回复时间 RFC3339 字符串；使用：时间展示；边界：服务端生成。
	CreatedAt string `json:"createdAt"`
	// Body 职责：回复原文；使用：纯文本或 Markdown 全文解析；边界：最长 2,000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式（plain 或 markdown）；使用：决定渲染方式；边界：缺省按 plain 处理。
	BodyFormat string `json:"bodyFormat"`
	// BodyBlocks 职责：Markdown 回复的块序列；使用：按位插入图片、蓝图或下架占位；边界：plain 回复为空。
	BodyBlocks []BodyBlock `json:"bodyBlocks,omitempty"`
	// Resources 职责：本回复可见资源列表；使用：按 ID 绑定图片与蓝图；边界：不包含已下架资源。
	Resources []Resource `json:"resources,omitempty"`
	// Mentions 职责：本回复正文中有效的被提及用户最新信息（按首次出现顺序）；使用：渲染最新 @ 昵称并跳转作者主页；边界：已不可用账号由服务端省略。
	Mentions []MentionUser `json:"mentions,omitempty"`
	// SubReplyCount 职责：顶层主楼下的可见子回复总数；使用：决定是否展示「展开更多回复」；边界：子回复或无子回复时省略按 0 处理。
	SubReplyCount int64 `json:"subReplyCount,omitempty"`
	// SubReplies 职责：顶层主楼默认附带的前若干条预览子回复（最多 3 条，按时间升序）；使用：减少首屏二级请求；边界：子回复或无子回复时省略。
	SubReplies []Reply `json:"subReplies,omitempty"`
	// Review 职责：承载发布后触发审核或人工复核时的审核记录；使用：前端识别待审态并避免误当作已公开回复插入列表；边界：直接公开或普通列表读取时省略。
	Review *PublicationReview `json:"review,omitempty"`
}

// ReplyLocateRequest 描述按回复 ID 定位页码的查询参数。
// 职责：携带会话键、帖子 ID、目标回复 ID 以及客户端主分页与子分页大小。
// 使用：ForumService.LocateReply 调用，供站内信与审核通知精准跳至目标回复。
// 边界：PostID 与 ReplyID 均必须大于 0；PageSize 默认 20，ChildPageSize 默认 10。
type ReplyLocateRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：所属帖子 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
	// ReplyID 职责：待定位的目标回复 ID（主楼或子回复均可）；使用：替换路径参数；边界：必须为正整数。
	ReplyID uint `json:"replyId"`
	// PageSize 职责：主回复列表每页条数；使用：换算主楼所在页码；边界：1 到 100，默认 20。
	PageSize int `json:"pageSize"`
	// ChildPageSize 职责：子回复列表每页条数；使用：换算子回复所在页码；边界：1 到 100，默认 10。
	ChildPageSize int `json:"childPageSize"`
}

// ReplyLocation 描述指定回复在帖子回复分页中的精确坐标。
// 职责：映射 GET /client/forum/posts/:id/replies/:replyId/locate 响应。
// 使用：站内信或审核通知跳转至帖子时一次性定位主楼页码与子回复页码。
// 边界：顶层主楼回复的 RootReplyID 与 ChildPage 均为 0。
type ReplyLocation struct {
	// PostID 职责：目标回复所属帖子 ID；使用：归属核对；边界：正整数。
	PostID uint `json:"postId"`
	// ReplyID 职责：目标回复 ID；使用：高亮聚焦；边界：正整数。
	ReplyID uint `json:"replyId"`
	// RootReplyID 职责：目标子回复所属主楼 ID；使用：定位并展开对应主楼的子回复列表；边界：顶层主楼时为 0。
	RootReplyID uint `json:"rootReplyId"`
	// Page 职责：目标主楼所在的主回复列表页码；使用：直接切换主分页；边界：从 1 开始。
	Page int `json:"page"`
	// ChildPage 职责：目标子回复在主楼子列表中的页码；使用：自动展开并定位子回复页；边界：顶层主楼时为 0，子回复从 1 开始。
	ChildPage int `json:"childPage"`
}

// PublishReplyRequest 描述提交帖子回复的客户端入参。
// 职责：承载主楼或楼中楼回复正文、幂等 UUID、图片槽位与可选蓝图。
// 使用：ForumService.PublishReply 无文件时发送 JSON，上传文件时发送 multipart。
// 边界：回复只支持图片和蓝图，同一草稿重试时复用 RequestID。
type PublishReplyRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话守卫；边界：不发送到服务端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：目标帖子 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
	// RequestID 职责：幂等请求 UUID；使用：同一回复重试防重；边界：带附件时必填。
	RequestID string `json:"requestId"`
	// Body 职责：回复正文；使用：允许仅以独立行 [[resource:blueprint]] 引用蓝图；边界：非空且不超过当前回复字数上限。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式，默认 markdown；使用：带附件时必须为 markdown；边界：plain 或 markdown。
	BodyFormat string `json:"bodyFormat"`
	// ReplyToReplyID 职责：可选直接回复的目标回复 ID；使用：隐式绑定回复上下层关系并由服务端推导主楼归属；边界：0 或省略表示发布顶层主楼。
	ReplyToReplyID uint `json:"replyToReplyId,omitempty"`
	// Images 职责：承载回复的图片和蓝图文件；使用：按槽位流式上传；边界：禁止其他文件类型。
	Images []PublishMediaSlot `json:"images,omitempty"`
	// Blueprints 职责：汇集内联蓝图；使用：按槽位提交；边界：与旧单项共享唯一性检查。
	Blueprints []PublishBlueprintSlot `json:"blueprints,omitempty"`
	// Blueprint 职责：可选内联蓝图；使用：写入 reply JSON 的 blueprint 字段；边界：与 BlueprintFilePath 互斥。
	Blueprint *PublishBlueprintInput `json:"blueprint,omitempty"`
	// BlueprintFilePath 职责：可选本地 .txt 蓝图路径；使用：校验后以 blueprintFile 流式上传；边界：与 Blueprint 互斥，路径仅供本机读取。
	BlueprintFilePath string `json:"blueprintFilePath,omitempty"`
}

// DeleteReplyRequest 描述作者本人撤回指定评论的客户端入参。
// 职责：携带会话键、所属帖子 ID 与目标回复 ID，供 DELETE /client/forum/posts/:id/replies/:replyId 构造请求。
// 使用：ForumService.DeleteReply 调用。
// 边界：PostID 与 ReplyID 均必须大于 0；仅允许评论作者本人操作已公开可见回复。
type DeleteReplyRequest struct {
	// SessionKey 职责：前端当前账号会话键；使用：本机会话隔离；边界：不透传远端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：所属帖子 ID；使用：替换路径参数并绑定同帖缓存失效目标；边界：必须为正整数。
	PostID uint `json:"postId"`
	// ReplyID 职责：待撤回的评论 ID（主楼或子回复均可）；使用：替换路径参数；边界：必须为正整数。
	ReplyID uint `json:"replyId"`
}

// DeleteReplyResult 描述评论撤回成功后的服务端回执。
// 职责：返回已撤回评论的 ID、所属帖子 ID 与顶层主楼 ID，便于客户端精确收敛主楼或子回复列表状态。
// 使用：ForumService.DeleteReply 返回，供前端刷新对应楼层分页与帖子计数。
// 边界：撤回顶层主楼时 RootReplyID 为 0；同一作者重复撤回同一回复幂等返回相同结果。
type DeleteReplyResult struct {
	// ID 职责：已撤回评论 ID；使用：核对目标与审计日志；边界：正整数。
	ID uint `json:"id"`
	// PostID 职责：所属帖子 ID；使用：核对帖子范围；边界：正整数。
	PostID uint `json:"postId"`
	// RootReplyID 职责：子回复所属顶层主楼 ID；使用：区分撤回子回复与撤回主楼；边界：顶层主楼为 0。
	RootReplyID uint `json:"rootReplyId"`
}
