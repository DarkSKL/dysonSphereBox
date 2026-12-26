package forum

// 文件职责：定义发帖、改帖的客户端参数与回执，以及帖子和回复共用的提交正文。
// 使用：编辑器提交创作内容后，论坛助手组装服务端请求并返回审核结果。
// 边界：会话键与本机文件路径只属于客户端输入，不写入远端正文。

// PublicationPayload 职责：仅携带服务端接受的帖子或回复 JSON；使用：首个表单段或无文件回复；边界：不包含本机路径与会话键。
type PublicationPayload struct {
	// Embeds 职责：提交新的网页块；使用：按正文槽位绑定；边界：保留项由数字 ID 引用。
	Embeds []PublishEmbedInput `json:"embeds,omitempty"`
	// Surveys 职责：提交新的收集表；使用：按正文槽位绑定；边界：已有收集表通过更新字段保持答案。
	Surveys []PublishSurveyInput `json:"surveys,omitempty"`
	// SurveyUpdates 职责：提交保留收集表的变更；使用：按 ID 就地更新；边界：已作答时题型与选项结构锁定。
	SurveyUpdates []UpdateSurveyInput `json:"surveyUpdates,omitempty"`
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// RequestID 职责：标识同一次发布；使用：重试去重；边界：有附件时必填。
	RequestID string `json:"requestId,omitempty"`
	// Body 职责：提供正文；使用：服务端解析资源标签；边界：保留原文。
	Body string `json:"body"`
	// BodyFormat 职责：声明正文格式；使用：控制标签解析；边界：仅支持 plain 和 markdown。
	BodyFormat string `json:"bodyFormat"`
	// CategoryID 职责：标注目标分类；使用：主帖提交；边界：回复省略。
	CategoryID uint `json:"categoryId,omitempty"`
	// Title 职责：提供标题；使用：主帖提交；边界：回复省略。
	Title string `json:"title,omitempty"`
	// CoverAction 职责：控制封面去留；使用：改帖；边界：新帖和回复省略。
	CoverAction string `json:"coverAction,omitempty"`
	// KeepResourceIds 职责：指定保留资源；使用：纯文本改帖；边界：不含封面。
	KeepResourceIds []uint `json:"keepResourceIds,omitempty"`
	// ReplyToReplyID 职责：指定回复目标；使用：楼中楼；边界：其他提交省略。
	ReplyToReplyID uint `json:"replyToReplyId,omitempty"`
	// Blueprint 职责：携带旧内联蓝图；使用：兼容单槽；边界：占用 blueprint。
	Blueprint *PublishBlueprintInput `json:"blueprint,omitempty"`
	// Blueprints 职责：携带内联蓝图；使用：按槽位绑定；边界：与文件去重。
	Blueprints []PublishBlueprintSlot `json:"blueprints,omitempty"`
	// Mod 职责：携带旧市场引用；使用：兼容单槽；边界：占用 mod。
	Mod *PublishModInput `json:"mod,omitempty"`
	// Mods 职责：携带市场引用；使用：按槽位绑定；边界：仅主帖。
	Mods []PublishModSlot `json:"mods,omitempty"`
}

// PublishPostRequest 描述发布论坛帖子的完整客户端入参。
// 职责：聚合发帖元数据、内联资源、本机待上传文件路径及会话键。
// 使用：ForumService.PublishPost 接收前端草稿并构造 multipart 请求。
// 边界：同一草稿重试应复用 RequestID；不直接透传本机路径给服务端。
type PublishPostRequest struct {
	// Embeds 职责：提交新的网页块；使用：按正文槽位绑定；边界：保留项由数字 ID 引用。
	Embeds []PublishEmbedInput `json:"embeds,omitempty"`
	// Surveys 职责：提交新的收集表；使用：按正文槽位绑定；边界：已有收集表通过更新字段保持答案。
	Surveys []PublishSurveyInput `json:"surveys,omitempty"`
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// CoverJPEG 职责：保存裁剪后的 JPEG Base64；使用：桌面桥传递独立封面；边界：960×540，体积不超过 MaxCoverBytes。
	CoverJPEG string `json:"coverJpeg,omitempty"`
	// SessionKey 职责：前端当前账号会话键；使用：本机会话守卫；边界：不发送到服务端。
	SessionKey string `json:"sessionKey"`
	// RequestID 职责：幂等请求 UUID；使用：失败重试防重复建帖；边界：必填。
	RequestID string `json:"requestId"`
	// CategoryID 职责：目标启用分类 ID；使用：服务端校验分类；边界：必须为正整数。
	CategoryID uint `json:"categoryId"`
	// Title 职责：帖子标题；使用：发帖表单提交；边界：非空且不超过 120 字符。
	Title string `json:"title"`
	// Body 职责：帖子正文；使用：含正文标签的 Markdown 或纯文本；边界：非空且不超过 10,000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式，默认 markdown；使用：告知服务端启用标签绑定；边界：plain 或 markdown。
	BodyFormat string `json:"bodyFormat"`
	// Blueprints 职责：汇集内联蓝图；使用：按槽位提交；边界：与旧单项共享唯一性检查。
	Blueprints []PublishBlueprintSlot `json:"blueprints,omitempty"`
	// Blueprint 职责：可选内联蓝图编码；使用：与 BlueprintFilePath 二选一；边界：不可同时提供。
	Blueprint *PublishBlueprintInput `json:"blueprint,omitempty"`
	// BlueprintFilePath 职责：可选本地 .txt 蓝图路径；使用：以 blueprintFile 字段流式上传；边界：旧协议沿用文件大小上限。
	BlueprintFilePath string `json:"blueprintFilePath,omitempty"`
	// Mods 职责：汇集市场模组；使用：按槽位提交；边界：与旧单项共享唯一性检查。
	Mods []PublishModSlot `json:"mods,omitempty"`
	// Mod 职责：可选 Thunderstore 市场引用；使用：与 ModFilePath 二选一；边界：不可同时提供。
	Mod *PublishModInput `json:"mod,omitempty"`
	// ModFilePath 职责：可选本地 .zip 模组路径；使用：以 modFile 字段流式上传；边界：旧协议沿用文件大小上限。
	ModFilePath string `json:"modFilePath,omitempty"`
	// SaveFilePath 职责：可选本地 .dsv 存档路径；使用：以 save 字段流式上传；边界：旧协议沿用文件大小上限。
	SaveFilePath string `json:"saveFilePath,omitempty"`
	// Media 职责：汇集待上传文件；使用：按编号槽位流式发送；边界：图片和视频仅限 Markdown。
	Media []PublishMediaSlot `json:"media,omitempty"`
}

// PostPublishResult 职责：保留发帖后的目标和审核记录；使用：创作台建立轮询；边界：直接公开时无审核记录。
type PostPublishResult struct {
	// IDResult 职责：承载帖子 ID；使用：读取帖子；边界：旧服务器待审时可为零。
	IDResult
	// Review 职责：承载发帖审核回执；使用：区分待审与直接发布；边界：可省略。
	Review *PublicationReview `json:"review,omitempty"`
}

// UpdatePostRequest 描述编辑已发布帖子或修改重提待审/驳回帖的客户端入参。
// 职责：承载增量更新所需的元数据、封面三态操作、纯文本保留资源 ID 列表及新增本地文件。
// 使用：ForumService.UpdatePost 接收前端编辑草稿并构造 multipart PUT 请求。
// 边界：Markdown 通过正文中的 `[[resource:<旧数字ID>]]` 保留旧资源，新资源走槽位键；仅 coverAction=replace 时上传 CoverJPEG。
type UpdatePostRequest struct {
	// Embeds 职责：提交新的网页块；使用：按正文槽位绑定；边界：保留项由数字 ID 引用。
	Embeds []PublishEmbedInput `json:"embeds,omitempty"`
	// Surveys 职责：提交新的收集表；使用：按正文槽位绑定；边界：已有收集表通过更新字段保持答案。
	Surveys []PublishSurveyInput `json:"surveys,omitempty"`
	// SurveyUpdates 职责：提交保留收集表的变更；使用：按 ID 就地更新；边界：已作答时题型与选项结构锁定。
	SurveyUpdates []UpdateSurveyInput `json:"surveyUpdates,omitempty"`
	// CoverPreset 职责：传递官方封面标识；使用：按主题取图；边界：不与独立封面并存。
	CoverPreset string `json:"coverPreset,omitempty"`
	// SessionKey 职责：前端当前账号会话键；使用：本机会话守卫；边界：不发送到服务端。
	SessionKey string `json:"sessionKey"`
	// PostID 职责：目标帖子稳定 ID；使用：替换路径参数；边界：必须为正整数。
	PostID uint `json:"postId"`
	// RequestID 职责：同一帖内幂等请求 UUID；使用：失败重试防重复提交；边界：必填。
	RequestID string `json:"requestId"`
	// CategoryID 职责：目标分类 ID；使用：可保留原已停用分类，但不可改选到其他已停用分类；边界：正整数。
	CategoryID uint `json:"categoryId"`
	// Title 职责：帖子标题；使用：表单提交；边界：非空且不超过 120 字符。
	Title string `json:"title"`
	// Body 职责：帖子正文（可含旧数字资源标签与新槽位标签）；使用：正文更新；边界：非空且不超过 10,000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式（markdown 或 plain）；使用：告知服务端解析模式；边界：缺省按 markdown。
	BodyFormat string `json:"bodyFormat"`
	// CoverAction 职责：封面更新动作（keep/replace/remove）；使用：控制是否沿用、替换或移除封面；边界：必填枚举。
	CoverAction string `json:"coverAction"`
	// CoverJPEG 职责：仅 coverAction=replace 时提交的裁剪后 JPEG Base64；使用：覆盖原封面；边界：960×540，体积不超过 MaxCoverBytes。
	CoverJPEG string `json:"coverJpeg,omitempty"`
	// Blueprints 职责：汇集内联蓝图；使用：按槽位提交；边界：与旧单项共享唯一性检查。
	Blueprints []PublishBlueprintSlot `json:"blueprints,omitempty"`
	// Blueprint 职责：可选新增/替换内联蓝图编码；使用：与 BlueprintFilePath 互斥；边界：不可同时提供。
	Blueprint *PublishBlueprintInput `json:"blueprint,omitempty"`
	// BlueprintFilePath 职责：可选新增/替换本地 .txt 蓝图路径；使用：以 blueprintFile 流式上传；边界：旧协议沿用文件大小上限。
	BlueprintFilePath string `json:"blueprintFilePath,omitempty"`
	// Mods 职责：汇集市场模组；使用：按槽位提交；边界：与旧单项共享唯一性检查。
	Mods []PublishModSlot `json:"mods,omitempty"`
	// Mod 职责：可选新增/替换 Thunderstore 引用；使用：与 ModFilePath 互斥；边界：不可同时提供。
	Mod *PublishModInput `json:"mod,omitempty"`
	// ModFilePath 职责：可选新增/替换本地 .zip 模组路径；使用：以 modFile 流式上传；边界：旧协议沿用文件大小上限。
	ModFilePath string `json:"modFilePath,omitempty"`
	// SaveFilePath 职责：可选新增/替换本地 .dsv 存档路径；使用：以 save 流式上传；边界：旧协议沿用文件大小上限。
	SaveFilePath string `json:"saveFilePath,omitempty"`
	// KeepResourceIds 职责：纯文本帖子保留的已有蓝图/存档/模组资源 ID 列表；使用：plain 编辑保留附件；边界：仅 plain 格式有效。
	KeepResourceIds []uint `json:"keepResourceIds,omitempty"`
	// Media 职责：汇集待上传文件；使用：按编号槽位流式发送；边界：图片和视频仅限 Markdown。
	Media []PublishMediaSlot `json:"media,omitempty"`
}

// UpdatePostResult 描述编辑或驳回重提帖子后的服务端回执。
// 职责：返回帖子 ID、最新状态及可能新生成的审核记录。
// 使用：ForumService.UpdatePost 返回给前端，据此区分「已直接生效」与「已提交审核」。
// 边界：幂等重放可能返回当前最新状态。
type UpdatePostResult struct {
	// ID 职责：被更新帖子的稳定 ID；使用：导航与缓存定位；边界：正整数。
	ID uint `json:"id"`
	// Status 职责：更新后的帖子状态（首次修改为 published 或 pending，重放可能为任意状态）；使用：决定提示文案与视图跳转；边界：非空字符串。
	Status string `json:"status"`
	// Review 职责：若本次更新触发审核则返回关联审核记录；使用：展示审核状态；边界：直接生效时为空。
	Review *PublicationReview `json:"review,omitempty"`
}

// IDResult 描述发帖、删帖或举报成功返回的标识结果。
// 职责：统一承载服务端 `{id}` 响应。
// 使用：发帖成功后跳转详情，删帖或举报成功后反馈确认。
// 边界：ID 为正整数。
type IDResult struct {
	// ID 职责：目标帖子或举报的 ID；使用：后续导航或记录；边界：正整数。
	ID uint `json:"id"`
}
