package forum

// 文件职责：提供论坛互动与个人收藏的 Wails 绑定。
// 使用：论坛前端数据层。
// 边界：仅接受当前已验证会话，互动结果以服务端为准。

import (
	api "DysonSphereBox/apiDefinition/forum"
	forumHelper "DysonSphereBox/helper/forum"
)

// SetPostLike 职责：设置公开帖的点赞状态；使用：点赞与取消点赞；边界：服务端执行幂等写入。
func (service *ForumService) SetPostLike(sessionKey string, postID uint, liked bool) (api.PostLikeResult, error) {
	call, err := forumHelper.InteractionInput(sessionKey, postID)
	if err != nil {
		return api.PostLikeResult{}, err
	}
	call.Payload = api.PostLikeRequest{Liked: liked}
	return forumHelper.DoJSON[api.PostLikeResult](service.callerContext(), api.PostLikeAPI, call)
}

// SetPostFavorite 职责：设置帖子收藏状态；使用：收藏与移除；边界：允许移除已失效收藏。
func (service *ForumService) SetPostFavorite(sessionKey string, postID uint, favorited bool) (api.PostFavoriteResult, error) {
	call, err := forumHelper.InteractionInput(sessionKey, postID)
	if err != nil {
		return api.PostFavoriteResult{}, err
	}
	call.Payload = api.PostFavoriteRequest{Favorited: favorited}
	return forumHelper.DoJSON[api.PostFavoriteResult](service.callerContext(), api.PostFavoriteAPI, call)
}

// ListMyFavorites 职责：查询我的收藏；使用：个人主页筛选与翻页；边界：绑定到传入的已验证会话。
func (service *ForumService) ListMyFavorites(sessionKey string, query api.ListMyFavoritesQuery) (api.FavoritePostPage, error) {
	return forumHelper.QueryMyFavorites(service.callerContext(), sessionKey, query)
}

// SetReplyLike 职责：设置公开回复点赞状态；使用：主楼和子回复；边界：必须传入所属帖子与回复 ID。
func (service *ForumService) SetReplyLike(sessionKey string, postID, replyID uint, liked bool) (api.ReplyLikeResult, error) {
	call, err := forumHelper.ReplyLikeInput(sessionKey, postID, replyID, liked)
	if err != nil {
		return api.ReplyLikeResult{}, err
	}
	return forumHelper.DoJSON[api.ReplyLikeResult](service.callerContext(), api.PostReplyLikeAPI, call)
}
