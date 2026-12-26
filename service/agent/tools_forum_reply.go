package agent

// 文件职责：实现论坛帖子回复与评论回复两个写入 MCP 工具 Handler。
// 使用：reply_forum_post、reply_forum_comment；模型通过工具在已登录账号下提交纯文本或 Markdown 回复。
// 边界：不接收图片、文件路径或 sessionKey；不执行发帖、举报、删除或本地文件操作；结果文本视为不可信外部数据。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	agentConstant "DysonSphereBox/constant/agent"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

// forumReplyArgs 职责：reply_forum_post 工具参数；使用：提交帖子顶层主楼回复；边界：仅文本，postId 与 body 必填。
type forumReplyArgs struct {
	// PostID 职责：目标帖子 ID；使用：指定回复所属帖子；边界：必须为正整数。
	PostID uint `json:"postId"`
	// Body 职责：回复正文；使用：提交纯文本或 Markdown；边界：去空白后非空，最长 20000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式；使用：决定渲染方式；边界：空默认 markdown，仅允许 markdown 或 plain。
	BodyFormat string `json:"bodyFormat"`
}

// forumCommentReplyArgs 职责：reply_forum_comment 工具参数；使用：回复帖子下的指定评论；边界：仅文本，需额外指定 replyToReplyId。
type forumCommentReplyArgs struct {
	// PostID 职责：目标帖子 ID；使用：指定回复所属帖子；边界：必须为正整数。
	PostID uint `json:"postId"`
	// ReplyToReplyID 职责：被回复的评论 ID；使用：绑定二级子回复目标；边界：必须为正整数。
	ReplyToReplyID uint `json:"replyToReplyId"`
	// Body 职责：回复正文；使用：提交纯文本或 Markdown；边界：去空白后非空，最长 20000 字符。
	Body string `json:"body"`
	// BodyFormat 职责：正文格式；使用：决定渲染方式；边界：空默认 markdown，仅允许 markdown 或 plain。
	BodyFormat string `json:"bodyFormat"`
}

// toolReplyForumPost 在指定帖子下发表顶层主楼回复。
// 使用：reply_forum_post 工具；边界：受社区开关与 Handler 二次校验保护，仅提交文本/Markdown，不附带图片或文件路径。
func (s *AgentService) toolReplyForumPost(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainCommunity) {
		return nil, errors.New("社区工具未启用")
	}
	var input forumReplyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	return s.publishForumReply(input.PostID, 0, input.Body, input.BodyFormat)
}

// toolReplyForumComment 回复指定帖子下的某条评论并生成子回复。
// 使用：reply_forum_comment 工具；边界：受社区开关与 Handler 二次校验保护，仅提交文本/Markdown，不附带图片或文件路径。
func (s *AgentService) toolReplyForumComment(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainCommunity) {
		return nil, errors.New("社区工具未启用")
	}
	var input forumCommentReplyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.ReplyToReplyID == 0 {
		return nil, errors.New("replyToReplyId 必须为正整数")
	}
	return s.publishForumReply(input.PostID, input.ReplyToReplyID, input.Body, input.BodyFormat)
}

// publishForumReply 校验回复参数并调用论坛服务提交回复。
// 使用：toolReplyForumPost、toolReplyForumComment 共用；边界：不传 SessionKey、RequestID 与 Images，会话由请求适配器与业务服务按当前登录态补齐。
func (s *AgentService) publishForumReply(postID, replyToReplyID uint, body, bodyFormat string) (any, error) {
	if postID == 0 {
		return nil, errors.New("postId 必须为正整数")
	}
	if strings.TrimSpace(body) == "" {
		return nil, errors.New("回复正文不能为空")
	}
	if utf8.RuneCountInString(body) > 20000 {
		return nil, errors.New("回复正文不能超过 20000 个字符")
	}
	format := strings.ToLower(strings.TrimSpace(bodyFormat))
	if format == "" {
		format = "markdown"
	}
	if format != "markdown" && format != "plain" {
		return nil, errors.New("bodyFormat 必须为 markdown 或 plain")
	}
	if s.Deps.Forum == nil {
		return nil, errors.New("论坛服务不可用")
	}
	reply, err := s.Deps.Forum.PublishReply(api.PublishReplyRequest{
		PostID:         postID,
		Body:           body,
		BodyFormat:     format,
		ReplyToReplyID: replyToReplyID,
	})
	if err != nil {
		return nil, err
	}
	const maxReplyBodyBytes = 2 * 1024
	const authorNameRunes = 80
	bodyText, bodyTruncated := agentToolkit.TruncateBytes(reply.Body, maxReplyBodyBytes, "\n[回复正文已截断]")
	payload := map[string]any{
		"id":             reply.ID,
		"postId":         reply.PostID,
		"rootReplyId":    reply.RootReplyID,
		"replyToReplyId": reply.ReplyToReplyID,
		"authorId":       reply.AuthorID,
		"authorName":     agentToolkit.Shorten(reply.AuthorName, authorNameRunes),
		"createdAt":      reply.CreatedAt,
		"bodyFormat":     reply.BodyFormat,
		"body":           bodyText,
		"bodyTruncated":  bodyTruncated,
		"bodyChars":      utf8.RuneCountInString(reply.Body),
		"resourceCount":  len(reply.Resources),
		"subReplyCount":  reply.SubReplyCount,
		"mentionCount":   len(reply.Mentions),
		"pendingReview":  reply.Review != nil,
	}
	if reply.Review != nil {
		payload["reviewStatus"] = reply.Review.Status
	}
	return payload, nil
}
