package forum

// 文件职责：暴露论坛详情聚合的桌面桥接。
// 使用：首次打开帖子及无计次刷新；边界：私有帖子仍使用作者专用详情。

import (
	api "DysonSphereBox/apiDefinition/forum"
	forumHelper "DysonSphereBox/helper/forum"
)

// PostBundle 职责：返回完整公共阅读视图；使用：论坛详情页面；边界：仅当请求指定时才计浏览。
func (service *ForumService) PostBundle(input api.PostBundleRequest) (api.PostBundle, error) {
	return forumHelper.QueryPostBundle(service.callerContext(), input)
}
