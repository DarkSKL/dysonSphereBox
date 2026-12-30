package community

// 文件职责：处理帖子与评论回复。使用：写前核验授权及参数。边界：只提交正文和已验证的目标，账号归属由服务端确认。

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"DysonSphereBox/agent/toolkit"
	api "DysonSphereBox/apiDefinition/forum"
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

// commentArgs 职责：增加子回复目标。使用：仅供评论回复。边界：顶层回复不接受此字段。
type commentArgs struct {
	forumReplyArgs
	ReplyToReplyID uint `json:"replyToReplyId"` // ReplyToReplyID 回复的目标评论，必须为正编号。
}

// normalize 职责：检查目标和正文格式。使用：发布前复核。边界：保留 Markdown 原始前后空白和原文长度限制。
func (in *forumReplyArgs) normalize() error {
	if err := toolkit.PositiveUint(in.PostID, "postId"); err != nil {
		return err
	}
	if strings.TrimSpace(in.Body) == "" {
		return errors.New("回复正文不能为空")
	}
	if utf8.RuneCountInString(in.Body) > 20000 {
		return errors.New("回复正文不能超过 20000 个字符")
	}
	format, err := toolkit.OneOf(strings.ToLower(in.BodyFormat), "markdown", "bodyFormat", "markdown", "plain")
	in.BodyFormat = format
	return err
}

// replyOptions 职责：隔离回复权限。使用：写入前检查，未授权时不披露参数。边界：不缓存授权结果。
func (s Tools) replyOptions() toolkit.AdaptOptions {
	return toolkit.AdaptOptions{BeforeDecode: toolkit.Authorized(s.Write), Ready: s.forumReady()}
}

// ToolReplyForumPost 职责：添加主楼回复。使用：仅传帖子标识和正文。边界：不支持图片或附件。
func (s Tools) ToolReplyForumPost() toolkit.Handler {
	return toolkit.Adapt(s.replyOptions(), (*forumReplyArgs).normalize, func(_ context.Context, in forumReplyArgs) (api.Reply, error) { return s.publish(in, 0) }, publishedView)
}

// ToolReplyForumComment 职责：添加二级回复。使用：核验被回复评论。边界：不能省略目标评论。
func (s Tools) ToolReplyForumComment() toolkit.Handler {
	return toolkit.Adapt(s.replyOptions(), func(in *commentArgs) error {
		if err := toolkit.PositiveUint(in.ReplyToReplyID, "replyToReplyId"); err != nil {
			return err
		}
		return in.normalize()
	}, func(_ context.Context, in commentArgs) (api.Reply, error) {
		return s.publish(in.forumReplyArgs, in.ReplyToReplyID)
	}, publishedView)
}

// publish 职责：提交经检查的回复。使用：两种回复共用。边界：不接受模型传入的会话密钥。
func (s Tools) publish(in forumReplyArgs, replyID uint) (api.Reply, error) {
	return s.Forum.PublishReply(api.PublishReplyRequest{PostID: in.PostID, Body: in.Body, BodyFormat: in.BodyFormat, ReplyToReplyID: replyID})
}

// publishedView 职责：裁剪已提交的回执。使用：保留审核标记。边界：不能把待审结果当作已公开。
func publishedView(reply api.Reply) any {
	const maxReplyBodyBytes = 2 * 1024
	const authorNameRunes = 80
	bodyText, bodyTruncated := toolkit.TruncateBytes(reply.Body, maxReplyBodyBytes, "\n[回复正文已截断]")
	payload := map[string]any{
		"id": reply.ID, "postId": reply.PostID,
		"rootReplyId": reply.RootReplyID, "replyToReplyId": reply.ReplyToReplyID,
		"authorId": reply.AuthorID, "authorName": toolkit.Shorten(reply.AuthorName, authorNameRunes),
		"createdAt": reply.CreatedAt, "bodyFormat": reply.BodyFormat, "body": bodyText,
		"bodyTruncated": bodyTruncated, "bodyChars": utf8.RuneCountInString(reply.Body),
		"resourceCount": len(reply.Resources), "subReplyCount": reply.SubReplyCount,
		"mentionCount": len(reply.Mentions), "pendingReview": reply.Review != nil,
	}
	if reply.Review != nil {
		payload["reviewStatus"] = reply.Review.Status
	}
	return payload
}
