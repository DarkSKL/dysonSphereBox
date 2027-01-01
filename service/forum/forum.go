package forum

// 文件职责：维护论坛服务入口和公开列表查询。
// 使用：论坛首页读取分类、内容限制与帖子分页，各工作流共用桌面生命周期上下文。
// 边界：服务实例由 enter.go 统一注册，详情、发布和资源导入在同包按职责组织。

import (
	"context"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core"
	forumHelper "DysonSphereBox/helper/forum"
)

// ForumService 暴露社区论坛相关的 Wails 业务接口。
// 职责：编排论坛分类、帖子列表/详情、回复、发帖、举报、资源可用性复核与本地环境导入。
// 使用：由 service/forum/enter.go 注册给 Wails，供社区论坛前端服务调用。
// 边界：不缓存账号令牌或远端帖子数据；鉴权、可见性与配额以应用服务器裁定为准。
type ForumService struct{}

// callerContext 返回桌面应用生命周期上下文。
// 职责：为论坛请求提供应用关闭时的取消信号。
// 使用：ForumService 内部网络调用方法复用。
// 边界：单元测试等无运行时场景下回退为 context.Background()。
func (service *ForumService) callerContext() context.Context {
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		return ctx
	}
	return context.Background()
}

// Categories 查询服务端当前启用的论坛分类列表。
// 职责：读取动态分类供列表筛选和发帖分类选择使用。
// 使用：论坛页面加载、刷新或账号切换后调用。
// 边界：失效会话拒绝请求；返回非 nil 切片。
func (service *ForumService) Categories(input api.SessionRequest) ([]api.Category, error) {
	items, err := forumHelper.QueryCategories(service.callerContext(), input)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []api.Category{}
	}
	return items, nil
}

// Limits 查询服务端当前生效的论坛内容与附件限制配置（由服务端 config.yaml 驱动）。
// 职责：拉取并缓存当前服务器下发帖、回复与文件大小上限，供编辑器实时展示与客户端前置校验复用。
// 使用：进入论坛、切服或刷新时调用。
// 边界：连接旧版服务端（返回 404）时静默回退内置默认值，不阻塞论坛使用。
func (service *ForumService) Limits(input api.SessionRequest) (api.ForumLimits, error) {
	return forumHelper.QueryLimits(service.callerContext(), input)
}

// Posts 分页查询可见帖子列表，支持按分类筛选。
// 职责：调用 GET /client/forum/posts 并返回规范化分页结果。
// 使用：论坛首页列表浏览、切换分类和翻页时调用。
// 边界：CategoryID 为 0 时查询全部分类；每页最多 100 条。
// @MCP:tool
// @MCP:name list_forum_posts
// @MCP:group community
// @MCP:description 查询论坛公开帖子分页摘要，支持分类、作者、关键词、精华与排序筛选；只读，不返回帖子正文全文
// @MCP:displayName 查询论坛帖子列表
// @MCP:prompt 适用场景：当用户需要「查询论坛帖子列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain community
// @MCP:access read
// @MCP:handler toolListForumPosts
// @MCP:param categoryId {"default":0,"minimum":0,"type":"integer"}
// @MCP:param authorId {"default":0,"minimum":0,"type":"integer"}
// @MCP:param keyword {"default":"","maxLength":120,"type":"string"}
// @MCP:param onlyFeatured {"default":false,"type":"boolean"}
// @MCP:param sort {"default":"latest","enum":["latest","hot","replies"],"type":"string"}
// @MCP:param page {"default":1,"minimum":1,"type":"integer"}
// @MCP:param pageSize {"default":10,"maximum":20,"minimum":1,"type":"integer"}
func (service *ForumService) Posts(input api.PostListRequest) (api.PostPage, error) {
	page, err := forumHelper.QueryPosts(service.callerContext(), input)
	if err != nil {
		return api.PostPage{}, err
	}
	if page.List == nil {
		page.List = []api.PostSummary{}
	}
	for index := range page.List {
		if page.List[index].ResourceTypes == nil {
			page.List[index].ResourceTypes = []string{}
		}
	}
	return page, nil
}
