package forum

// 文件职责：承载 forum 领域 MCP 工具契约注释，覆盖共用 PublishReply 业务方法的帖子回复与评论回复两个写入工具。
// 使用：cmd/mcpgen 扫描本文件的 @MCP 注释生成工具注册表并绑定 Agent 手写 Handler。
// 边界：不实现业务行为，回复校验、鉴权、图片限制与请求提交仍由 ForumService.PublishReply 和 Agent Handler 协作完成。

// agentReplyPostContract 职责：承载 reply_forum_post 的工具契约。
// 使用：cmd/mcpgen 读取其 @MCP 注释并绑定手写 Handler toolReplyForumPost。
// 边界：仅声明工具元数据；实际发布顶层回复时由 Handler 调用 PublishReply 且不传图片。
// @MCP:tool
// @MCP:name reply_forum_post
// @MCP:group community
// @MCP:description 在指定论坛帖子下发表顶层主楼回复；仅支持文本或 Markdown，不接收图片、文件路径或会话键
// @MCP:displayName 回复论坛帖子
// @MCP:prompt 适用场景：当用户需要「回复论坛帖子」相关能力时使用。
// @MCP:prompt 使用规则：回复前确认帖子与正文内容；仅提交文本或 Markdown，不包含图片、文件路径或会话凭据，未获成功回执不得宣称已回复。
// @MCP:domain community
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolReplyForumPost
// @MCP:param postId {"minimum":1,"type":"integer"}
// @MCP:param body {"minLength":1,"maxLength":20000,"type":"string"}
// @MCP:param bodyFormat {"default":"markdown","enum":["markdown","plain"],"type":"string"}
// @MCP:required postId,body
func (service *ForumService) agentReplyPostContract() {}

// agentReplyCommentContract 职责：承载 reply_forum_comment 的工具契约。
// 使用：cmd/mcpgen 读取其 @MCP 注释并绑定手写 Handler toolReplyForumComment。
// 边界：仅声明工具元数据；实际回复评论时由 Handler 调用 PublishReply 并传入 replyToReplyId，不传图片。
// @MCP:tool
// @MCP:name reply_forum_comment
// @MCP:group community
// @MCP:description 回复指定论坛帖子下的某条评论并生成子回复；仅支持文本或 Markdown，不接收图片、文件路径或会话键
// @MCP:displayName 回复论坛评论
// @MCP:prompt 适用场景：当用户需要「回复论坛评论」相关能力时使用。
// @MCP:prompt 使用规则：回复前确认帖子、目标评论与正文内容；仅提交文本或 Markdown，未获成功回执不得宣称已回复。
// @MCP:domain community
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolReplyForumComment
// @MCP:param postId {"minimum":1,"type":"integer"}
// @MCP:param replyToReplyId {"minimum":1,"type":"integer"}
// @MCP:param body {"minLength":1,"maxLength":20000,"type":"string"}
// @MCP:param bodyFormat {"default":"markdown","enum":["markdown","plain"],"type":"string"}
// @MCP:required postId,replyToReplyId,body
func (service *ForumService) agentReplyCommentContract() {}
