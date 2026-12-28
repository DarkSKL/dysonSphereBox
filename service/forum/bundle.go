package forum

// 文件职责：编排公开帖子详情及回复查询。
// 使用：详情页可按需读取聚合视图、帖子正文、各层回复或具体楼层位置。
// 边界：浏览计数沿用各接口约定，私有帖子仍通过作者专用接口读取。

import (
	api "DysonSphereBox/apiDefinition/forum"
	forumHelper "DysonSphereBox/helper/forum"
)

// PostBundle 职责：返回完整公共阅读视图；使用：论坛详情页面；边界：仅当请求指定时才计浏览。
func (service *ForumService) PostBundle(input api.PostBundleRequest) (api.PostBundle, error) {
	return forumHelper.QueryPostBundle(service.callerContext(), input)
}

// PostDetail 查询单篇可见帖子的正文、块结构与可见资源列表。
// 职责：调用 GET /client/forum/posts/:id 返回帖子完整阅读数据。
// 使用：用户点击帖子进入详情页或刷新当前帖子时调用。
// 边界：详情在当前会话短时复用，重新向服务端读取时隐藏或不存在的帖子返回 notFound。
// @MCP:tool
// @MCP:name get_forum_post
// @MCP:group community
// @MCP:description 读取指定论坛帖子的标题、作者、正文文本与资源摘要；只读，正文过长时截断并标记
// @MCP:displayName 查询论坛帖子
// @MCP:prompt 适用场景：当用户需要「查询论坛帖子」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain community
// @MCP:access read
// @MCP:handler toolGetForumPost
// @MCP:param postId {"minimum":1,"type":"integer"}
// @MCP:required postId
func (service *ForumService) PostDetail(input api.PostDetailRequest) (api.PostDetail, error) {
	detail, err := forumHelper.QueryPostDetail(service.callerContext(), input)
	if err != nil {
		return api.PostDetail{}, err
	}
	if detail.Resources == nil {
		detail.Resources = []api.Resource{}
	}
	if detail.ResourceTypes == nil {
		detail.ResourceTypes = []string{}
	}
	return detail, nil
}

// Replies 分页查询指定帖子下的可见回复列表。
// 职责：调用 GET /client/forum/posts/:id/replies 返回顶层主楼回复分页结果（含前若干条子回复预览）。
// 使用：帖子详情页加载回复、翻页或发表回复后刷新列表时调用。
// 边界：PostID 必须大于 0；每条回复自带本回复的可见图片资源列表与被提及用户映射。
// @MCP:tool
// @MCP:name list_forum_replies
// @MCP:group community
// @MCP:description 分页读取指定论坛帖子的顶层回复及子回复预览摘要；只读，不执行回复或修改
// @MCP:displayName 查询论坛回复列表
// @MCP:prompt 适用场景：当用户需要「查询论坛回复列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain community
// @MCP:access read
// @MCP:handler toolListForumReplies
// @MCP:param postId {"minimum":1,"type":"integer"}
// @MCP:param page {"default":1,"minimum":1,"type":"integer"}
// @MCP:param pageSize {"default":10,"maximum":20,"minimum":1,"type":"integer"}
// @MCP:required postId
func (service *ForumService) Replies(input api.ReplyListRequest) (api.ReplyPage, error) {
	page, err := forumHelper.QueryReplies(service.callerContext(), input)
	if err != nil {
		return api.ReplyPage{}, err
	}
	if page.List == nil {
		page.List = []api.Reply{}
	}
	return page, nil
}

// ReplyChildren 分页查询指定顶层主楼下的全部可见子回复。
// 职责：调用 GET /client/forum/posts/:id/replies/:replyId/children 返回按时间升序排列的子回复分页。
// 使用：帖子详情页展开更多子回复或定位子回复所在页时调用。
// 边界：PostID 与 ReplyID 必须大于 0 且 ReplyID 为可见顶层主楼；返回非 nil 切片。
func (service *ForumService) ReplyChildren(input api.ReplyChildrenRequest) (api.ReplyPage, error) {
	page, err := forumHelper.QueryReplyChildren(service.callerContext(), input)
	if err != nil {
		return api.ReplyPage{}, err
	}
	if page.List == nil {
		page.List = []api.Reply{}
	}
	return page, nil
}

// LocateReply 定位单条可见回复在帖子主分页与子回复分页中的精确坐标。
// 职责：调用 GET /client/forum/posts/:id/replies/:replyId/locate 获取主楼页码与子回复页码。
// 使用：站内信提及/回复通知或审核通过通知跳转至帖子时调用。
// 边界：目标回复不可见或不存在由服务端返回 notFound。
func (service *ForumService) LocateReply(input api.ReplyLocateRequest) (api.ReplyLocation, error) {
	return forumHelper.QueryReplyLocation(service.callerContext(), input)
}
