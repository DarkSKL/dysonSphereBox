package forum

// 文件职责：将论坛读取输入绑定到接口描述，注册论坛的分页与写后缓存失效中间件。
// 使用：分类、列表、详情、回复、作者主页、我的帖子、配额概览及发布/编辑/删帖接口。
// 边界：缓存时限和来源由接口声明决定；查询关键词与状态枚举在联网前做基础合法性校验。

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
	"DysonSphereBox/core/requestcache"
	"DysonSphereBox/helper/system/account"
)

// 分页与关键词长度边界沿用服务端论坛契约。
const (
	// defaultPageSize 职责：默认每页条数；使用：分页归一化回退值；边界：与服务端默认 20 一致。
	defaultPageSize = 20
	// maxPageSize 职责：单页最大条数；使用：分页归一化上限；边界：超过 100 时回退默认值。
	maxPageSize = 100
	// maxSearchKeywordRunes 职责：限制标题/正文搜索关键词最大字符数；使用：QueryPosts 与 QueryMyPosts 校验；边界：去首尾空白后不超过 120。
	maxSearchKeywordRunes = 120
)

// init 注册论坛扩展阶段，启动加载器据接口声明选择使用。
// 职责：将分页归一化、公开发布失效和无条件写后失效注册到共享请求加载器。
// 使用：包初始化自动执行。
// 边界：仅注册中间件，不发起网络请求。
func init() {
	loader := account.ServerRequests().Loader
	loader.RegisterBefore(api.NormalizePage, normalizePage)
	loader.RegisterAfter(api.InvalidatePublished, invalidatePublished)
	loader.RegisterAfter(api.InvalidateMutation, invalidateMutation)
}

// QueryCategories 职责：读取论坛分类；使用：列表和发帖表单；边界：Force 跳过进程内视图快照。
func QueryCategories(ctx context.Context, sessionKey string, force bool) ([]api.Category, error) {
	return DoJSON[[]api.Category](ctx, api.CategoriesAPI, request.Input{SessionKey: sessionKey, Force: force})
}

// QueryPosts 职责：按分类、作者、关键词与排序查询公开帖子分页；使用：广场列表、社区首页与作者主页；边界：归一化后再生成缓存键，非法排序或超长关键词在联网前拒绝。
func QueryPosts(ctx context.Context, input api.PostListRequest) (api.PostPage, error) {
	query := pageValues(input.Page, input.PageSize)
	target := ""
	if input.CategoryID > 0 {
		target = strconv.FormatUint(uint64(input.CategoryID), 10)
		query.Set("categoryId", target)
	}
	if input.AuthorID > 0 {
		query.Set("authorId", strconv.FormatUint(uint64(input.AuthorID), 10))
	}
	if keyword := strings.TrimSpace(input.Keyword); keyword != "" {
		if utf8.RuneCountInString(keyword) > maxSearchKeywordRunes {
			return api.PostPage{}, InvalidInput("搜索关键词不能超过 120 个字符")
		}
		query.Set("keyword", keyword)
	}
	switch input.Sort {
	case "", "latest":
	case "hot", "replies":
		query.Set("sort", input.Sort)
	default:
		return api.PostPage{}, InvalidInput("不支持的帖子排序方式")
	}
	return DoJSON[api.PostPage](ctx, api.PostsAPI, request.Input{
		SessionKey: input.SessionKey, Query: query, Force: input.Force, Target: target,
	})
}

// QueryPostDetail 职责：读取单篇公开论坛详情；使用：打开详情或强制复核；边界：按帖子 ID 隔离结果。
func QueryPostDetail(ctx context.Context, input api.PostDetailRequest) (api.PostDetail, error) {
	query, err := IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.PostDetail{}, err
	}
	query.Force = input.Force
	return DoJSON[api.PostDetail](ctx, api.PostDetailAPI, query)
}

// QueryReplies 职责：按帖子读取回复分页；使用：详情评论区；边界：只共享等价在途请求。
func QueryReplies(ctx context.Context, input api.ReplyListRequest) (api.ReplyPage, error) {
	query, err := IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.ReplyPage{}, err
	}
	query.Query = pageValues(input.Page, input.PageSize)
	return DoJSON[api.ReplyPage](ctx, api.RepliesAPI, query)
}

// QueryAuthorProfile 职责：读取指定作者的公开档案与社区统计；使用：作者主页头部与成就卡；边界：AuthorID 为 0 在联网前拒绝。
func QueryAuthorProfile(ctx context.Context, input api.AuthorProfileRequest) (api.AuthorProfile, error) {
	call, err := IDInput(input.SessionKey, input.AuthorID)
	if err != nil {
		return api.AuthorProfile{}, err
	}
	call.Force = input.Force
	return DoJSON[api.AuthorProfile](ctx, api.AuthorProfileAPI, call)
}

// QueryMyPosts 职责：分页查询当前登录作者的全状态帖子列表；使用：「我的帖子」管理台筛选与搜索；边界：校验 status 枚举与 keyword 长度。
func QueryMyPosts(ctx context.Context, input api.MyPostListRequest) (api.MyPostPage, error) {
	query := pageValues(input.Page, input.PageSize)
	status := strings.TrimSpace(input.Status)
	switch status {
	case "", "all":
	case "published", "pending", "rejected", "hidden":
		query.Set("status", status)
	default:
		return api.MyPostPage{}, InvalidInput("不支持的帖子状态筛选")
	}
	if keyword := strings.TrimSpace(input.Keyword); keyword != "" {
		if utf8.RuneCountInString(keyword) > maxSearchKeywordRunes {
			return api.MyPostPage{}, InvalidInput("搜索关键词不能超过 120 个字符")
		}
		query.Set("keyword", keyword)
	}
	return DoJSON[api.MyPostPage](ctx, api.MyPostsAPI, request.Input{
		SessionKey: input.SessionKey, Query: query, Force: input.Force,
	})
}

// QueryMyPostDetail 职责：读取当前登录作者单篇帖子（含待审、驳回、隐藏）完整详情；使用：编辑回填与私有预览；边界：PostID 为 0 在联网前拒绝。
func QueryMyPostDetail(ctx context.Context, input api.PostDetailRequest) (api.MyPostDetail, error) {
	call, err := IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.MyPostDetail{}, err
	}
	call.Force = input.Force
	return DoJSON[api.MyPostDetail](ctx, api.MyPostDetailAPI, call)
}

// QueryMyOverview 职责：读取当前登录作者托管空间配额与各状态帖子计数；使用：创作管理台空间条、状态计数与本人主页创作卡；边界：仅限当前已验证会话。
func QueryMyOverview(ctx context.Context, sessionKey string, force bool) (api.MyOverview, error) {
	return DoJSON[api.MyOverview](ctx, api.MyOverviewAPI, request.Input{SessionKey: sessionKey, Force: force})
}

// IDInput 职责：绑定正整数资源、作者或帖子 ID；使用：论坛动态路由和失效目标；边界：零 ID 在联网前拒绝。
func IDInput(sessionKey string, id uint) (request.Input, error) {
	if id == 0 {
		return request.Input{}, InvalidInput("缺少有效的目标 ID")
	}
	return request.Input{SessionKey: sessionKey, PathParams: api.IDPathParams{ID: id}, Target: strconv.FormatUint(uint64(id), 10)}, nil
}

// pageValues 提供原始分页值，加载的请求准备阶段负责归一化。
// 职责：构造基础分页查询参数。
// 使用：QueryPosts、QueryReplies、QueryMyPosts 复用。
// 边界：不在此处截断，由 normalizePage 统一归一化。
func pageValues(page, pageSize int) url.Values {
	return url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}}
}

// normalizePage 在构造缓存键前归一化省略、非法或越界的分页值。
// 职责：保证同一页的不同入参命中同一缓存键。
// 使用：注册为 NormalizePage 前置中间件。
// 边界：永不返回错误。
func normalizePage(_ context.Context, input *request.Parameters) error {
	page, _ := strconv.Atoi(input.Query.Get("page"))
	size, _ := strconv.Atoi(input.Query.Get("pageSize"))
	if size < 1 || size > maxPageSize {
		size = defaultPageSize
	}
	input.Query.Set("page", strconv.Itoa(max(1, page)))
	input.Query.Set("pageSize", strconv.Itoa(size))
	return nil
}

// invalidatePublished 只有公开发布回执的正整数 ID 才会使相应帖子、分类或个人创作视图失效。
// 职责：在发帖或回复成功后解析回执 ID 并发出缓存失效来源。
// 使用：注册为 InvalidatePublished 后置中间件。
// 边界：回执无正整数 ID 时不触发失效。
func invalidatePublished(_ context.Context, result request.Success) []requestcache.Source {
	var visible api.IDResult
	if json.Unmarshal(result.Data, &visible) != nil || visible.ID == 0 {
		return nil
	}
	return []requestcache.Source{{Method: result.API, Target: result.Target}}
}

// invalidateMutation 在编辑或删除帖子成功后无条件失效关联列表、详情、作者档案和个人创作缓存。
// 职责：即使编辑后帖子进入 pending 暂停公开，也确保旧公开缓存与个人列表立即失效。
// 使用：注册为 InvalidateMutation 后置中间件。
// 边界：仅由 PUT/DELETE 等成功写操作触发。
func invalidateMutation(_ context.Context, result request.Success) []requestcache.Source {
	return []requestcache.Source{{Method: result.API, Target: result.Target}}
}
