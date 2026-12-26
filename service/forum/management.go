package forum

// 文件职责：提供作者资料、作品管理及本人回复撤回能力。
// 使用：论坛个人主页、作者编辑器和回复操作共用同一 ForumService 绑定。
// 边界：只编排作者操作，版务撤回由 moderation.go 处理，身份与权限由服务端复核。

import (
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	forumHelper "DysonSphereBox/helper/forum"
)

// AuthorProfile 查询指定作者的公开档案、创作统计与成长摘要。
// 职责：返回作者资料、封面、创作统计及公开成长信息，归一化已获得头衔列表。
// 使用：用户点击任意帖子或回复的作者头像/昵称进入作者首页时调用。
// 边界：沿用请求层的错误规则，缺省的头衔列表初始化为空切片。
func (service *ForumService) AuthorProfile(input api.AuthorProfileRequest) (api.AuthorProfile, error) {
	profile, err := forumHelper.QueryAuthorProfile(service.callerContext(), input)
	if err != nil {
		return api.AuthorProfile{}, err
	}
	if profile.Titles == nil {
		profile.Titles = []api.AuthorTitleItem{}
	}
	return profile, nil
}

// UploadMyBanner 上传或替换当前登录作者的个人主页封面图片。
// 职责：校验图片体积/格式/尺寸并通过 POST /client/forum/my/banner 提交，成功后记录审计日志。
// 使用：用户在本人主页顶部封面区选择并裁剪封面图片确认后调用。
// 边界：仅支持 JPEG/PNG/WebP、≤ 2 MiB、≤ 2560×1024；独立于帖子审核与 2 GiB 托管配额；限频返回 rateLimited。
func (service *ForumService) UploadMyBanner(input api.UploadMyBannerRequest) (api.AuthorBannerResult, error) {
	result, err := forumHelper.UploadMyBanner(service.callerContext(), input.SessionKey, input.FileName, input.ContentBase64)
	if err == nil {
		forumHelper.RecordAction("uploadMyBanner", "更新个人主页封面", "论坛服务确认个人主页封面已更新", map[string]interface{}{
			"banner": result.Banner,
		})
	}
	return result, err
}

// DeleteMyBanner 移除当前登录作者的个人主页封面并恢复默认背景。
// 职责：调用 DELETE /client/forum/my/banner 清空自定义封面，成功后记录审计日志。
// 使用：用户在本人主页封面区点击「恢复默认」时调用。
// 边界：可安全重复执行，返回结果中的 Banner 为空串。
func (service *ForumService) DeleteMyBanner(input api.SessionRequest) (api.AuthorBannerResult, error) {
	result, err := forumHelper.DeleteMyBanner(service.callerContext(), input.SessionKey)
	if err == nil {
		forumHelper.RecordAction("deleteMyBanner", "移除个人主页封面", "论坛服务确认个人主页封面已恢复默认", nil)
	}
	return result, err
}

// MyPosts 分页查询当前登录作者的全生命周期帖子列表。
// 职责：按状态筛选与关键词搜索拉取我的帖子，并保证切片字段非 nil。
// 使用：「我的帖子」创作管理台加载、切换状态筛选、搜索与翻页时调用。
// 边界：仅返回当前已验证账号本人帖子；默认按最近更新时间倒序。
func (service *ForumService) MyPosts(input api.MyPostListRequest) (api.MyPostPage, error) {
	page, err := forumHelper.QueryMyPosts(service.callerContext(), input)
	if err != nil {
		return api.MyPostPage{}, err
	}
	if page.List == nil {
		page.List = []api.MyPostSummary{}
	}
	for index := range page.List {
		if page.List[index].ResourceTypes == nil {
			page.List[index].ResourceTypes = []string{}
		}
	}
	return page, nil
}

// MyPostDetail 查询当前登录作者单篇帖子（含待审、驳回与版务隐藏）的私有详情。
// 职责：调用 GET /client/forum/my/posts/:id 返回完整正文、资源列表与审核状态信息。
// 使用：作者在「我的帖子」打开编辑画布或私读待审/隐藏帖时调用。
// 边界：他人私有详情由服务端返回 notFound；保证 Resources 与 ResourceTypes 非 nil。
func (service *ForumService) MyPostDetail(input api.PostDetailRequest) (api.MyPostDetail, error) {
	detail, err := forumHelper.QueryMyPostDetail(service.callerContext(), input)
	if err != nil {
		return api.MyPostDetail{}, err
	}
	if detail.Resources == nil {
		detail.Resources = []api.Resource{}
	}
	if detail.ResourceTypes == nil {
		detail.ResourceTypes = []string{}
	}
	return detail, nil
}

// MyOverview 查询当前登录作者的托管空间配额与各状态帖子计数。
// 职责：调用 GET /client/forum/my/overview 返回 2 GiB 配额占用及状态统计。
// 使用：「我的帖子」空间进度卡、筛选计数、顶栏未通过提醒红点及本人主页「创作管理」卡调用。
// 边界：仅反映当前已验证账号，写操作后自动失效缓存并可实时刷新。
func (service *ForumService) MyOverview(input api.SessionRequest) (api.MyOverview, error) {
	return forumHelper.QueryMyOverview(service.callerContext(), input)
}

// UpdatePost 以 multipart/form-data 编辑已发布帖子或修改重提待审/驳回帖。
// 职责：校验标题、正文、封面三态操作、新增本地文件与保留资源参数，发起 PUT /client/forum/posts/:id 并记录审计日志。
// 使用：编辑画布点击「保存修改」或「重新提交审核」时调用；同一草稿重试复用 RequestID。
// 边界：Markdown 通过正文中的 [[resource:<旧数字ID>]] 保留旧资源；纯文本通过 KeepResourceIds 保留旧附件；隐藏帖编辑由服务端返回 conflict。
// 逻辑流：1. 校验帖子 ID、封面动作与文本上限 => 2. 校验互斥资源与新增本地文件 => 3. 流式 multipart PUT 提交 => 4. 记录操作日志并返回最新状态。
func (service *ForumService) UpdatePost(input api.UpdatePostRequest) (api.UpdatePostResult, error) {
	call, err := forumHelper.IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.UpdatePostResult{}, err
	}
	requestID := strings.TrimSpace(input.RequestID)
	title := strings.TrimSpace(input.Title)
	bodyFormat := strings.TrimSpace(input.BodyFormat)
	if bodyFormat == "" {
		bodyFormat = "markdown"
	}
	coverAction := strings.TrimSpace(input.CoverAction)
	limits := forumHelper.ActiveLimits(input.SessionKey)
	if requestID == "" || input.CategoryID == 0 {
		return api.UpdatePostResult{}, forumHelper.InvalidInput("请填写分类后再提交")
	}
	if utf8.RuneCountInString(title) > limits.Post.TitleMaxChars {
		return api.UpdatePostResult{}, forumHelper.InvalidInput("帖子标题不能超过 " + strconv.Itoa(limits.Post.TitleMaxChars) + " 个字符")
	}
	if utf8.RuneCountInString(input.Body) > limits.Post.BodyMaxChars {
		return api.UpdatePostResult{}, forumHelper.InvalidInput("帖子正文不能超过 " + strconv.Itoa(limits.Post.BodyMaxChars) + " 个字符")
	}
	if bodyFormat != "markdown" && bodyFormat != "plain" {
		return api.UpdatePostResult{}, forumHelper.InvalidInput("不支持的正文格式")
	}
	if coverAction == "" {
		return api.UpdatePostResult{}, forumHelper.InvalidInput("缺少封面更新方式")
	}
	if err := forumHelper.ValidatePostCover(coverAction, input.CoverJPEG, input.CoverPreset); err != nil {
		return api.UpdatePostResult{}, err
	}
	payload := api.PublicationPayload{
		RequestID: requestID, CategoryID: input.CategoryID, Title: title,
		Body: input.Body, BodyFormat: bodyFormat, CoverAction: coverAction, CoverPreset: input.CoverPreset,
		Blueprint: input.Blueprint, Blueprints: input.Blueprints, Mod: input.Mod, Mods: input.Mods,
		Embeds: input.Embeds, Surveys: input.Surveys, SurveyUpdates: input.SurveyUpdates,
	}
	if bodyFormat == "plain" {
		seen := make(map[uint]bool, len(input.KeepResourceIds))
		for _, id := range input.KeepResourceIds {
			if id == 0 || seen[id] {
				return api.UpdatePostResult{}, forumHelper.InvalidInput("保留的资源编号无效或重复")
			}
			seen[id] = true
		}
		payload.KeepResourceIds = input.KeepResourceIds
	}
	cover := ""
	if coverAction == "replace" {
		cover = input.CoverJPEG
	}
	if err := forumHelper.ValidateRichPublication(&payload, limits.Post); err != nil {
		return api.UpdatePostResult{}, err
	}
	files, err := forumHelper.PublicationFiles(limits, payload, false, input.Media, input.BlueprintFilePath, input.ModFilePath, input.SaveFilePath, cover)
	if err != nil {
		return api.UpdatePostResult{}, err
	}

	result, err := forumHelper.DoMultipart[api.UpdatePostResult](service.callerContext(), api.UpdatePostAPI, call, "post", payload, files)
	if err == nil {
		forumHelper.RecordAction("updatePost", "更新论坛帖子", "论坛服务确认帖子更新完成", map[string]interface{}{
			"postId":      result.ID,
			"status":      result.Status,
			"categoryId":  input.CategoryID,
			"coverAction": coverAction,
			"fileCount":   len(files),
		})
	}
	return result, err
}

// WithdrawPost 职责：下架本人公开帖子；使用：创作台与我的帖子通过论坛请求助手提交；边界：校验会话键和编号，仅成功后记录日志。
func (service *ForumService) WithdrawPost(input api.DeletePostRequest) (api.PostStateResult, error) {
	call, err := forumHelper.InteractionInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.PostStateResult{}, err
	}
	result, err := forumHelper.DoJSON[api.PostStateResult](service.callerContext(), api.WithdrawPostAPI, call)
	if err == nil {
		forumHelper.RecordAction("withdrawPost", "下架论坛帖子", "论坛服务确认作者已下架帖子", map[string]interface{}{
			"postId": input.PostID, "status": result.Status,
		})
	}
	return result, err
}

// RestorePost 职责：重新上架本人帖子；使用：创作台与我的帖子通过论坛请求助手提交；边界：校验会话键和编号，版务隐藏或审核冲突由服务端拒绝。
func (service *ForumService) RestorePost(input api.DeletePostRequest) (api.PostStateResult, error) {
	call, err := forumHelper.InteractionInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.PostStateResult{}, err
	}
	result, err := forumHelper.DoJSON[api.PostStateResult](service.callerContext(), api.RestorePostAPI, call)
	if err == nil {
		forumHelper.RecordAction("restorePost", "重新上架论坛帖子", "论坛服务确认帖子已重新公开", map[string]interface{}{
			"postId": input.PostID, "status": result.Status,
		})
	}
	return result, err
}

// DeletePost 删除当前登录作者的指定帖子并释放托管文件配额。
// 职责：调用 DELETE /client/forum/posts/:id 并在成功后记录审计日志。
// 使用：「我的帖子」管理台与帖子详情页删除本人帖子时调用。
// 边界：仅作者本人可删除；服务端幂等处理重复删除，成功后立即失效关联缓存。
func (service *ForumService) DeletePost(input api.DeletePostRequest) (api.IDResult, error) {
	call, err := forumHelper.InteractionInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.IDResult{}, err
	}
	result, err := forumHelper.DoJSON[api.IDResult](service.callerContext(), api.DeletePostAPI, call)
	if err == nil {
		forumHelper.RecordAction("deletePost", "删除论坛帖子", "论坛服务确认帖子已删除并归还配额", map[string]interface{}{
			"postId": input.PostID,
		})
	}
	return result, err
}

// DeleteReply 撤回当前登录作者本人发布的单条可见评论（顶层主楼或二级子回复）。
// 职责：校验帖子与评论 ID，调用 DELETE /client/forum/posts/:id/replies/:replyId 并在成功后记录审计日志。
// 使用：帖子详情页评论作者点击「撤回」并确认后调用。
// 边界：仅评论作者本人可操作已公开可见回复；重复撤回由服务端幂等返回相同结果，成功后立即失效同帖及统计视图缓存。
func (service *ForumService) DeleteReply(input api.DeleteReplyRequest) (api.DeleteReplyResult, error) {
	if input.PostID == 0 || input.ReplyID == 0 {
		return api.DeleteReplyResult{}, forumHelper.InvalidInput("缺少有效的帖子或评论 ID")
	}
	call := request.Input{
		SessionKey: input.SessionKey,
		PathParams: api.ReplyPathParams{PostID: input.PostID, ReplyID: input.ReplyID},
		Target:     strconv.FormatUint(uint64(input.PostID), 10),
	}
	result, err := forumHelper.DoJSON[api.DeleteReplyResult](service.callerContext(), api.DeleteReplyAPI, call)
	if err == nil {
		forumHelper.RecordAction("deleteReply", "撤回论坛评论", "论坛服务确认评论已撤回", map[string]interface{}{
			"postId":      input.PostID,
			"replyId":     input.ReplyID,
			"rootReplyId": result.RootReplyID,
		})
	}
	return result, err
}
