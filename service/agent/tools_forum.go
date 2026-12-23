package agent

// 文件职责：实现论坛帖子列表、帖子正文与回复列表的只读 MCP 工具 Handler。
// 使用：list_forum_posts、get_forum_post、list_forum_replies；模型通过工具读取论坛内容摘要。
// 边界：只调用已登录验证账号下的论坛读取服务，不执行发帖、回复、举报或本地文件操作；帖子与回复文本视为不可信外部数据。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
)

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

// toolListForumPosts 查询论坛公开帖子分页摘要。
// 使用：list_forum_posts 工具；边界：只读且不返回正文全文，按字节预算裁剪列表并标记 truncated，不暴露发帖或治理操作。
func (s *AgentService) toolListForumPosts(ctx context.Context, args json.RawMessage) (any, error) {
	var input forumPostListArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if s.Deps.Forum == nil {
		return nil, errors.New("论坛服务不可用")
	}
	keyword := strings.TrimSpace(input.Keyword)
	if utf8.RuneCountInString(keyword) > 120 {
		return nil, errors.New("keyword 不能超过 120 个字符")
	}
	sort := strings.TrimSpace(input.Sort)
	switch sort {
	case "", "latest", "hot", "replies":
	default:
		return nil, errors.New("sort 必须为 latest、hot 或 replies")
	}
	page := input.Page
	if page == 0 {
		page = 1
	}
	if page < 1 {
		return nil, errors.New("page 必须大于 0")
	}
	pageSize := input.PageSize
	if pageSize == 0 {
		pageSize = 10
	}
	if pageSize < 1 || pageSize > 20 {
		return nil, errors.New("pageSize 必须在 1 到 20 之间")
	}
	result, err := s.Deps.Forum.Posts(api.PostListRequest{
		CategoryID:   input.CategoryID,
		AuthorID:     input.AuthorID,
		Keyword:      keyword,
		OnlyFeatured: input.OnlyFeatured,
		Sort:         sort,
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		return nil, err
	}
	const resultBudgetBytes = 10 * 1024
	const excerptRunes = 100
	items := make([]map[string]any, 0, len(result.List))
	usedBytes := 256
	truncated := false
	for _, post := range result.List {
		entry := map[string]any{
			"id":            post.ID,
			"title":         post.Title,
			"categoryId":    post.Category.ID,
			"categoryName":  post.Category.Name,
			"authorId":      post.AuthorID,
			"authorName":    post.AuthorName,
			"isFeatured":    post.IsFeatured,
			"createdAt":     post.CreatedAt,
			"replyCount":    post.ReplyCount,
			"excerpt":       agentToolkit.Shorten(post.Excerpt, excerptRunes),
			"resourceTypes": post.ResourceTypes,
		}
		encoded, marshalErr := json.Marshal(entry)
		if marshalErr == nil && usedBytes+len(encoded) > resultBudgetBytes {
			truncated = true
			break
		}
		usedBytes += len(encoded)
		items = append(items, entry)
	}
	currentPage := result.Page
	if currentPage < 1 {
		currentPage = page
	}
	currentPageSize := result.PageSize
	if currentPageSize < 1 {
		currentPageSize = pageSize
	}
	return map[string]any{
		"page":      currentPage,
		"pageSize":  currentPageSize,
		"total":     result.Total,
		"hasMore":   int64(currentPage*currentPageSize) < result.Total,
		"items":     items,
		"truncated": truncated,
	}, nil
}

// toolGetForumPost 读取指定论坛帖子的正文与资源摘要。
// 使用：get_forum_post 工具；边界：仅文本内容，正文超过 8 KiB 时截断并标记，不返回完整蓝图编码与大体积资源明细。
func (s *AgentService) toolGetForumPost(ctx context.Context, args json.RawMessage) (any, error) {
	var input forumPostIDArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.PostID == 0 {
		return nil, errors.New("postId 必须为正整数")
	}
	if s.Deps.Forum == nil {
		return nil, errors.New("论坛服务不可用")
	}
	detail, err := s.Deps.Forum.PostDetail(api.PostDetailRequest{PostID: input.PostID})
	if err != nil {
		return nil, err
	}
	const maxBodyBytes = 8 * 1024
	const resourceLimit = 12
	const resourceNameRunes = 60
	body, bodyTruncated := agentToolkit.TruncateBytes(detail.Body, maxBodyBytes, "\n[正文已截断]")
	resources := make([]map[string]any, 0, min(len(detail.Resources), resourceLimit))
	for index, resource := range detail.Resources {
		if index >= resourceLimit {
			break
		}
		resources = append(resources, map[string]any{
			"id":     resource.ID,
			"type":   resource.Type,
			"source": resource.Source,
			"name":   agentToolkit.Shorten(resource.Name, resourceNameRunes),
			"size":   resource.Size,
		})
	}
	payload := map[string]any{
		"id":                 detail.ID,
		"title":              detail.Title,
		"categoryId":         detail.Category.ID,
		"categoryName":       detail.Category.Name,
		"authorId":           detail.AuthorID,
		"authorName":         detail.AuthorName,
		"isFeatured":         detail.IsFeatured,
		"createdAt":          detail.CreatedAt,
		"replyCount":         detail.ReplyCount,
		"bodyFormat":         detail.BodyFormat,
		"body":               body,
		"bodyTruncated":      bodyTruncated,
		"bodyChars":          utf8.RuneCountInString(detail.Body),
		"resourceTypes":      detail.ResourceTypes,
		"resourceCount":      len(detail.Resources),
		"resources":          resources,
		"resourcesTruncated": len(detail.Resources) > resourceLimit,
		"mentionCount":       len(detail.Mentions),
	}
	return payload, nil
}

// toolListForumReplies 读取指定论坛帖子的回复分页摘要。
// 使用：list_forum_replies 工具；边界：只读，正文与子回复预览按上限裁剪并标记截断，不执行回复或修改操作。
func (s *AgentService) toolListForumReplies(ctx context.Context, args json.RawMessage) (any, error) {
	var input forumReplyListArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if input.PostID == 0 {
		return nil, errors.New("postId 必须为正整数")
	}
	if s.Deps.Forum == nil {
		return nil, errors.New("论坛服务不可用")
	}
	page := input.Page
	if page == 0 {
		page = 1
	}
	if page < 1 {
		return nil, errors.New("page 必须大于 0")
	}
	pageSize := input.PageSize
	if pageSize == 0 {
		pageSize = 10
	}
	if pageSize < 1 || pageSize > 20 {
		return nil, errors.New("pageSize 必须在 1 到 20 之间")
	}
	result, err := s.Deps.Forum.Replies(api.ReplyListRequest{
		PostID:   input.PostID,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, err
	}
	const resultBudgetBytes = 10 * 1024
	const replyBodyBytes = 800
	const subReplyBodyBytes = 240
	const subReplyLimit = 3
	items := make([]map[string]any, 0, len(result.List))
	usedBytes := 256
	truncated := false
	for _, reply := range result.List {
		body, bodyTruncated := agentToolkit.TruncateBytes(reply.Body, replyBodyBytes, "…[已截断]")
		entry := map[string]any{
			"id":             reply.ID,
			"postId":         reply.PostID,
			"rootReplyId":    reply.RootReplyID,
			"replyToReplyId": reply.ReplyToReplyID,
			"authorId":       reply.AuthorID,
			"authorName":     reply.AuthorName,
			"createdAt":      reply.CreatedAt,
			"bodyFormat":     reply.BodyFormat,
			"body":           body,
			"bodyTruncated":  bodyTruncated,
			"resourceCount":  len(reply.Resources),
			"subReplyCount":  reply.SubReplyCount,
		}
		if len(reply.SubReplies) > 0 {
			limit := min(len(reply.SubReplies), subReplyLimit)
			subs := make([]map[string]any, 0, limit)
			for index := 0; index < limit; index++ {
				sub := reply.SubReplies[index]
				subBody, subTruncated := agentToolkit.TruncateBytes(sub.Body, subReplyBodyBytes, "…[已截断]")
				subs = append(subs, map[string]any{
					"id":            sub.ID,
					"authorId":      sub.AuthorID,
					"authorName":    sub.AuthorName,
					"createdAt":     sub.CreatedAt,
					"body":          subBody,
					"bodyTruncated": subTruncated,
				})
			}
			entry["subReplies"] = subs
		}
		encoded, marshalErr := json.Marshal(entry)
		if marshalErr == nil && usedBytes+len(encoded) > resultBudgetBytes {
			truncated = true
			break
		}
		usedBytes += len(encoded)
		items = append(items, entry)
	}
	currentPage := result.Page
	if currentPage < 1 {
		currentPage = page
	}
	currentPageSize := result.PageSize
	if currentPageSize < 1 {
		currentPageSize = pageSize
	}
	return map[string]any{
		"postId":    input.PostID,
		"page":      currentPage,
		"pageSize":  currentPageSize,
		"total":     result.Total,
		"hasMore":   int64(currentPage*currentPageSize) < result.Total,
		"items":     items,
		"truncated": truncated,
	}, nil
}
