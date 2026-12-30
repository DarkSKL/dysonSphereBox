package community

// 文件职责：按原有论坛契约读取帖子与回复。使用：通过授权后的业务调用查询。边界：不注入登录凭据，外部内容只作为有界数据返回。

import (
	"context"
	"unicode/utf8"

	"DysonSphereBox/agent/toolkit"
	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/service/forum"
	"DysonSphereBox/service/market"
)

// Tools 职责：注入社区服务和写权限。使用：论坛及资源市场查询共用。边界：读权限由内核按社区域控制，写入再复核开关。
type Tools struct {
	Forum  *forum.ForumService   // Forum 由论坛服务核验账号并处理帖子与回复。
	Market *market.MarketService // Market 只读社区资源列表，身份由服务端核验。
	Write  func() error          // Write 每次写入前复核所属权限域，缺席时拒绝。
}

// forumReady 职责：校验论坛依赖。使用：读取与回复共用。边界：不提前联网。
func (s Tools) forumReady() func() error {
	return toolkit.Require(s.Forum != nil, "论坛服务不可用")
}

// pageResult 职责：合并服务端分页与查询默认值。使用：三种列表共用。边界：服务未返回页码或页大小时才用请求值。
func pageResult(page, size, requested, requestedSize int, total int64, items []map[string]any, cut bool) map[string]any {
	if page < 1 {
		page = requested
	}
	if size < 1 {
		size = requestedSize
	}
	return map[string]any{"page": page, "pageSize": size, "total": total, "hasMore": int64(page)*int64(size) < total, "items": items, "truncated": cut}
}

// forumPostListArgs 职责：list_forum_posts 工具参数；使用：论坛帖子分页查询；边界：筛选字段均可选，pageSize 限制在 1～20。
type forumPostListArgs struct {
	// CategoryID 职责：分类筛选 ID；使用：传给论坛列表查询；边界：0 表示不限制分类。
	CategoryID uint `json:"categoryId"`
	// AuthorID 职责：作者筛选 ID；使用：查询指定作者帖子；边界：0 表示不限制作者。
	AuthorID uint `json:"authorId"`
	// Keyword 职责：标题或正文关键词；使用：论坛搜索；边界：去空白后最多 120 个字符。
	Keyword string `json:"keyword"`
	// OnlyFeatured 职责：是否只看精华帖；使用：精华筛选；边界：false 表示不限制。
	OnlyFeatured bool `json:"onlyFeatured"`
	// Sort 职责：排序方式；使用：列表排序；边界：空、latest、hot 或 replies。
	Sort string `json:"sort"`
	// Page 职责：页码；使用：分页；边界：从 1 开始，默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～20，默认 10。
	PageSize int `json:"pageSize"`
}

// forumPostIDArgs 职责：按帖子 ID 查询的工具参数；使用：get_forum_post；边界：postId 必须为正整数。
type forumPostIDArgs struct {
	// PostID 职责：目标帖子 ID；使用：读取帖子详情；边界：必须大于 0。
	PostID uint `json:"postId"`
}

// forumReplyListArgs 职责：list_forum_replies 工具参数；使用：读取帖子回复分页；边界：postId 必填，pageSize 限制在 1～20。
type forumReplyListArgs struct {
	// PostID 职责：目标帖子 ID；使用：读取该帖回复；边界：必须大于 0。
	PostID uint `json:"postId"`
	// Page 职责：页码；使用：回复分页；边界：从 1 开始，默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：回复分页；边界：1～20，默认 10。
	PageSize int `json:"pageSize"`
}

// ToolListForumPosts 职责：查询公开帖子。使用：关键词与分页过滤。边界：只选摘要，保留 10 KiB 预算。
func (s Tools) ToolListForumPosts() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Guard: s.forumReady()}, func(in *forumPostListArgs) (err error) {
		if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 120); err != nil {
			return
		}
		if in.Sort, err = toolkit.OneOf(in.Sort, "", "sort", "latest", "hot", "replies"); err != nil {
			return
		}
		in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 10, 20)
		return
	}, func(_ context.Context, in forumPostListArgs) (map[string]any, error) {
		result, err := s.Forum.Posts(api.PostListRequest{CategoryID: in.CategoryID, AuthorID: in.AuthorID, Keyword: in.Keyword, OnlyFeatured: in.OnlyFeatured, Sort: in.Sort, Page: in.Page, PageSize: in.PageSize})
		if err != nil {
			return nil, err
		}
		items, cut := toolkit.BudgetItems(result.List, 10*1024, 256, func(post api.PostSummary) map[string]any {
			return map[string]any{
				"id": post.ID, "title": post.Title,
				"categoryId": post.Category.ID, "categoryName": post.Category.Name,
				"authorId": post.AuthorID, "authorName": post.AuthorName,
				"isFeatured": post.IsFeatured, "createdAt": post.CreatedAt, "replyCount": post.ReplyCount,
				"excerpt": toolkit.Shorten(post.Excerpt, 100), "resourceTypes": post.ResourceTypes,
			}
		})
		return pageResult(result.Page, result.PageSize, in.Page, in.PageSize, result.Total, items, cut), nil
	}, nil)
}

// ToolGetForumPost 职责：读取指定帖子。使用：列表拿到正整数主键后查询。边界：限制正文和资源预览长度。
func (s Tools) ToolGetForumPost() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.forumReady()}, func(in *forumPostIDArgs) error { return toolkit.PositiveUint(in.PostID, "postId") },
		func(_ context.Context, in forumPostIDArgs) (api.PostDetail, error) {
			return s.Forum.PostDetail(api.PostDetailRequest{PostID: in.PostID})
		}, postView)
}

// postView 职责：裁剪帖子正文和资源摘要。使用：按 UTF-8 边界截取。边界：不返回完整资源正文和蓝图代码。
func postView(detail api.PostDetail) any {
	body, bodyTruncated := toolkit.TruncateBytes(detail.Body, 8*1024, "\n[正文已截断]")
	resources, cut := toolkit.ClipSlice(detail.Resources, 12, func(resource api.Resource) map[string]any {
		return map[string]any{
			"id": resource.ID, "type": resource.Type, "source": resource.Source,
			"name": toolkit.Shorten(resource.Name, 60), "size": resource.Size,
		}
	})
	return map[string]any{
		"id": detail.ID, "title": detail.Title,
		"categoryId": detail.Category.ID, "categoryName": detail.Category.Name,
		"authorId": detail.AuthorID, "authorName": detail.AuthorName,
		"isFeatured": detail.IsFeatured, "createdAt": detail.CreatedAt, "replyCount": detail.ReplyCount,
		"bodyFormat": detail.BodyFormat, "body": body,
		"bodyTruncated": bodyTruncated, "bodyChars": utf8.RuneCountInString(detail.Body),
		"resourceTypes": detail.ResourceTypes, "resourceCount": len(detail.Resources),
		"resources": resources, "resourcesTruncated": cut,
		"mentionCount": len(detail.Mentions),
	}

}

// ToolListForumReplies 职责：读取回复页。使用：按帖子和页码筛选。边界：每条只预览前三项子回复。
func (s Tools) ToolListForumReplies() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.forumReady()}, func(in *forumReplyListArgs) (err error) {
		if err = toolkit.PositiveUint(in.PostID, "postId"); err != nil {
			return
		}
		in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 10, 20)
		return
	}, func(_ context.Context, in forumReplyListArgs) (map[string]any, error) {
		result, err := s.Forum.Replies(api.ReplyListRequest{PostID: in.PostID, Page: in.Page, PageSize: in.PageSize})
		if err != nil {
			return nil, err
		}
		items, cut := toolkit.BudgetItems(result.List, 10*1024, 256, replyView)
		out := pageResult(result.Page, result.PageSize, in.Page, in.PageSize, result.Total, items, cut)
		out["postId"] = in.PostID
		return out, nil
	}, nil)
}

// replyView 职责：投影楼层与子回复。使用：按条计算输出预算。边界：只保留有限文本和计数。
func replyView(reply api.Reply) map[string]any {
	body, bodyTruncated := toolkit.TruncateBytes(reply.Body, 800, "…[已截断]")
	entry := map[string]any{
		"id": reply.ID, "postId": reply.PostID,
		"rootReplyId": reply.RootReplyID, "replyToReplyId": reply.ReplyToReplyID,
		"authorId": reply.AuthorID, "authorName": reply.AuthorName,
		"createdAt": reply.CreatedAt, "bodyFormat": reply.BodyFormat, "body": body,
		"bodyTruncated": bodyTruncated,
		"resourceCount": len(reply.Resources), "subReplyCount": reply.SubReplyCount,
	}
	if len(reply.SubReplies) > 0 {
		subs, _ := toolkit.ClipSlice(reply.SubReplies, 3, func(sub api.Reply) map[string]any {
			subBody, subTruncated := toolkit.TruncateBytes(sub.Body, 240, "…[已截断]")
			return map[string]any{
				"id":       sub.ID,
				"authorId": sub.AuthorID, "authorName": sub.AuthorName,
				"createdAt": sub.CreatedAt, "body": subBody, "bodyTruncated": subTruncated,
			}
		})
		entry["subReplies"] = subs
	}
	return entry
}
