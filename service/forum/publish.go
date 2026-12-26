package forum

// 文件职责：编排论坛编辑器的封面、提及检索及帖子与回复发布。
// 使用：编辑器沿用当前账号会话和内容限制，提交前校验正文与附件关联。
// 边界：本地文件选择和预览由附件入口处理，传输、校验与审计复用论坛辅助层。

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
)

// GetCoverPresets 职责：向编辑器提供官方封面清单；使用：按账号会话读取缓存；边界：旧服返回空列表，不影响发布。
func (service *ForumService) GetCoverPresets(input api.SessionRequest) (api.CoverPresetsResult, error) {
	return forumHelper.QueryCoverPresets(service.callerContext(), input)
}

// SearchMentionUsers 按用户昵称关键词检索可供 @ 提及的社区用户列表。
// 职责：调用 GET /client/forum/users/search 并将楼主、本帖参与者与全站匹配用户返回给内联检索器。
// 使用：发帖正文与回复编辑器输入 @ 及非空关键词后防抖或触底懒加载时调用。
// 边界：空关键词在联网前拒绝；仅返回正常未删除账号的公开资料，List 保证非 nil。
func (service *ForumService) SearchMentionUsers(input api.MentionUserSearchRequest) (api.MentionUserSearchPage, error) {
	page, err := forumHelper.QueryMentionUsers(service.callerContext(), input)
	if err != nil {
		return api.MentionUserSearchPage{}, err
	}
	if page.List == nil {
		page.List = []api.MentionUserCandidate{}
	}
	return page, nil
}

// PublishPost 以 multipart/form-data 发布新帖子及绑定的图片、视频和游戏资源。
// 职责：校验草稿字段与本地待上传文件，首段写入 post JSON，随后流式上传各类文件。
// 使用：发帖编辑器点击发布或失败重试时调用；相同草稿重试应复用 RequestID。
// 边界：不同来源可共存但不能复用槽位；上传失败不删除本地文件，由页面保留草稿。
// 逻辑流：1. 校验标题、正文、分类与槽位唯一性 => 2. 逐个检查本地待上传文件 => 3. 流式 multipart 提交 => 4. 记录成功审计日志并返回帖子 ID。
func (service *ForumService) PublishPost(input api.PublishPostRequest) (api.PostPublishResult, error) {
	requestID := strings.TrimSpace(input.RequestID)
	title := strings.TrimSpace(input.Title)
	bodyFormat := strings.TrimSpace(input.BodyFormat)
	if bodyFormat == "" {
		bodyFormat = "markdown"
	}
	limits := forumHelper.ActiveLimits(input.SessionKey)
	if requestID == "" || input.CategoryID == 0 {
		return api.PostPublishResult{}, forumHelper.InvalidInput("请填写分类后再发布")
	}
	if utf8.RuneCountInString(title) > limits.Post.TitleMaxChars {
		return api.PostPublishResult{}, forumHelper.InvalidInput("帖子标题不能超过 " + strconv.Itoa(limits.Post.TitleMaxChars) + " 个字符")
	}
	if utf8.RuneCountInString(input.Body) > limits.Post.BodyMaxChars {
		return api.PostPublishResult{}, forumHelper.InvalidInput("帖子正文不能超过 " + strconv.Itoa(limits.Post.BodyMaxChars) + " 个字符")
	}
	if bodyFormat != "markdown" && bodyFormat != "plain" {
		return api.PostPublishResult{}, forumHelper.InvalidInput("不支持的正文格式")
	}
	if err := forumHelper.ValidatePostCover("", input.CoverJPEG, input.CoverPreset); err != nil {
		return api.PostPublishResult{}, err
	}
	draft := api.PublicationPayload{
		CoverPreset: input.CoverPreset,
		RequestID:   requestID, CategoryID: input.CategoryID, Title: title,
		Body: input.Body, BodyFormat: bodyFormat,
		Blueprint: input.Blueprint, Blueprints: input.Blueprints, Mod: input.Mod, Mods: input.Mods,
		Embeds: input.Embeds, Surveys: input.Surveys,
	}
	if err := forumHelper.ValidateRichPublication(&draft, limits.Post); err != nil {
		return api.PostPublishResult{}, err
	}
	files, err := forumHelper.PublicationFiles(limits, draft, false, input.Media, input.BlueprintFilePath, input.ModFilePath, input.SaveFilePath, input.CoverJPEG)
	if err != nil {
		return api.PostPublishResult{}, err
	}

	call := request.Input{SessionKey: input.SessionKey, Target: strconv.FormatUint(uint64(input.CategoryID), 10)}
	result, err := forumHelper.DoMultipart[api.PostPublishResult](service.callerContext(), api.PublishPostAPI, call, "post", draft, files)
	if err == nil {
		forumHelper.RecordAction("publishPost", "发布论坛帖子", "论坛服务确认发帖成功", map[string]interface{}{
			"postId":     result.ID,
			"categoryId": input.CategoryID,
			"fileCount":  len(files),
		})
	}
	return result, err
}

// PublishReply 提交帖子主楼或楼中楼回复。
// 职责：校验正文与附件，按有无文件选择 multipart 或 JSON 请求。
// 使用：帖子详情页回复编辑器提交或重试时调用，同一草稿复用 RequestID。
// 边界：带附件必须使用 Markdown 并提供请求标识，旧单槽蓝图沿用兼容表单，日志不含编码或本地路径。
// 逻辑流：1. 校验帖子 ID、正文与格式 => 2. 无文件发送 JSON，有文件校验后流式提交 => 3. 成功时记录回复与附件摘要。
func (service *ForumService) PublishReply(input api.PublishReplyRequest) (api.Reply, error) {
	call, err := forumHelper.IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.Reply{}, err
	}
	bodyFormat := strings.TrimSpace(input.BodyFormat)
	if bodyFormat == "" {
		bodyFormat = "markdown"
	}
	limits := forumHelper.ActiveLimits(input.SessionKey)
	if utf8.RuneCountInString(input.Body) > limits.Reply.BodyMaxChars {
		return api.Reply{}, forumHelper.InvalidInput("回复正文不能超过 " + strconv.Itoa(limits.Reply.BodyMaxChars) + " 个字符")
	}
	if bodyFormat != "markdown" && bodyFormat != "plain" {
		return api.Reply{}, forumHelper.InvalidInput("不支持的回复正文格式")
	}

	requestID := strings.TrimSpace(input.RequestID)
	payload := api.PublicationPayload{
		Body: input.Body, BodyFormat: bodyFormat, RequestID: requestID, ReplyToReplyID: input.ReplyToReplyID,
		Blueprint: input.Blueprint, Blueprints: input.Blueprints,
	}
	files, err := forumHelper.PublicationFiles(limits, payload, true, input.Images, input.BlueprintFilePath, "", "", "")
	if err != nil {
		return api.Reply{}, err
	}
	var reply api.Reply
	if len(files) == 0 && (limits.Reply.UnlimitedResources || input.Blueprint == nil) {
		// 内联蓝图可超过通用 JSON 请求上限，按当前会话预算序列化后交给同一请求适配器。
		data, encodeErr := json.Marshal(payload)
		if encodeErr != nil || len(data) > forumHelper.MultipartJSONLimit(limits) {
			return api.Reply{}, forumHelper.InvalidInput("回复内容无效或过大，请检查蓝图及存储配额")
		}
		call.Body, call.ContentType = bytes.NewReader(data), "application/json"
		reply, err = forumHelper.DoJSON[api.Reply](service.callerContext(), api.PublishReplyAPI, call)
	} else {
		reply, err = forumHelper.DoMultipart[api.Reply](service.callerContext(), api.PublishReplyAPI, call, "reply", payload, files)
	}
	if err == nil {
		forumHelper.RecordAction("publishReply", "发表论坛回复", "论坛服务确认回复成功", map[string]interface{}{
			"postId":           input.PostID,
			"replyId":          reply.ID,
			"replyToReplyId":   input.ReplyToReplyID,
			"fileCount":        len(files),
			"inlineBlueprints": len(input.Blueprints),
		})
	}
	return reply, err
}
