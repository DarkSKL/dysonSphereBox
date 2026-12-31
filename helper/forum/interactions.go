package forum

// 文件职责：构造论坛互动与收藏查询的请求参数。
// 使用：论坛 Wails 绑定调用。
// 边界：使用已验证会话和现有请求适配器，服务端裁决可见性与权限。

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"
)

// InteractionInput 职责：校验互动会话键和目标 ID；使用：帖子和回复互动；边界：会话键由请求适配器复核。
func InteractionInput(sessionKey string, postID uint) (request.Input, error) {
	if strings.TrimSpace(sessionKey) == "" {
		return request.Input{}, failure("stale", "账号会话已切换")
	}
	return IDInput(sessionKey, postID)
}

// ReplyLikeInput 职责：绑定回复点赞请求；使用：主楼和子回复；边界：服务端验证回复所属帖子。
func ReplyLikeInput(sessionKey string, postID, replyID uint, liked bool) (request.Input, error) {
	call, err := InteractionInput(sessionKey, postID)
	if err != nil {
		return call, err
	}
	if replyID == 0 {
		return request.Input{}, InvalidInput("缺少有效的回复 ID")
	}
	call.PathParams = api.ReplyPathParams{PostID: postID, ReplyID: replyID}
	call.Payload = api.PostLikeRequest{Liked: liked}
	return call, nil
}

// QueryMyFavorites 职责：读取当前账号的收藏分页；使用：我的收藏；边界：筛选结果和失效项由服务端裁决。
func QueryMyFavorites(ctx context.Context, sessionKey string, input api.ListMyFavoritesQuery) (api.FavoritePostPage, error) {
	if sessionKey == "" {
		return api.FavoritePostPage{}, failure("stale", "账号会话已切换")
	}
	keyword := strings.TrimSpace(input.Keyword)
	if utf8.RuneCountInString(keyword) > 120 {
		return api.FavoritePostPage{}, InvalidInput("搜索关键词不能超过 120 个字符")
	}
	query := pageValues(input.Page, min(input.PageSize, maxPageSize))
	if input.CategoryID > 0 {
		query.Set("categoryId", strconv.FormatUint(uint64(input.CategoryID), 10))
	}
	if keyword != "" {
		query.Set("keyword", keyword)
	}
	return DoJSON[api.FavoritePostPage](ctx, api.MyFavoritesAPI, request.Input{SessionKey: sessionKey, Query: query, Force: input.Force, SnapshotOnly: input.SnapshotOnly})
}
