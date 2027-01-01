package multiplayer

// 文件职责：查询房间列表和预览。使用：转发有界分页及单一定位参数。边界：只读，不自动进入房间。

import (
	"context"
	"errors"
	"strings"

	"DysonSphereBox/agent/toolkit"
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
)

// lobbyListArgs 职责：复用大厅公开查询字段。使用：加入工具默认值。边界：无登录凭据或操作身份。
type lobbyListArgs mpAPI.LobbyListRequest

// resolveRoomArgs 职责：复用房间预览字段。使用：查询和加入共同归一化。边界：仅接收房间号和邀请码。
type resolveRoomArgs mpAPI.RoomResolveRequest

// normalize 职责：复核房间列表条件。使用：查询前补默认值。边界：保持排序字段大小写。
func (in *lobbyListArgs) normalize() (err error) {
	if in.Page < 0 {
		return errors.New("page 必须大于等于 1")
	}
	if in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 10, 50); err != nil {
		return
	}
	if in.Sort, err = toolkit.OneOf(in.Sort, "createdAt", "sort", "createdAt", "memberCount"); err != nil {
		return errors.New("sort 只能为 createdAt 或 memberCount")
	}
	if in.Order, err = toolkit.OneOf(strings.ToLower(in.Order), "desc", "order", "asc", "desc"); err != nil {
		return errors.New("order 只能为 asc 或 desc")
	}
	if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 100); err != nil {
		return errors.New("keyword 不能超过 100 字符")
	}
	return nil
}

// ToolListLobbyRooms 职责：读取公开大厅。使用：按页查询。边界：最多展示 50 条房间摘要。
func (s Tools) ToolListLobbyRooms() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Guard: s.ready()}, (*lobbyListArgs).normalize, func(_ context.Context, input lobbyListArgs) (map[string]any, error) {
		result := s.Multiplayer.LobbyList(mpAPI.LobbyListRequest(input))
		if err := multiplayerActionError("查询大厅", result); err != nil {
			return nil, err
		}
		reply := replyData[mpAPI.LobbyListReply](result.Data)
		if reply == nil {
			return nil, errors.New("大厅查询未返回房间列表")
		}
		return map[string]any{
			"items": summarizeRoomList(reply.List, 50), "total": reply.Total,
			"page": input.Page, "pageSize": input.PageSize,
			"truncated": reply.Total > input.Page*input.PageSize,
		}, nil
	}, nil)
}

// normalize 职责：保证房间标识与邀请码二选一。使用：预览或加入前。边界：只清洗定位字段，不处理密码。
func (in *resolveRoomArgs) normalize() error {
	in.RoomID, in.InviteCode = strings.TrimSpace(in.RoomID), strings.TrimSpace(in.InviteCode)
	if (in.RoomID == "") == (in.InviteCode == "") {
		return errors.New("roomId 与 inviteCode 必须且只能提供一个")
	}
	return nil
}

// ToolResolveRoom 职责：读取房间预览。使用：指定房间或邀请码。边界：不自动加入。
func (s Tools) ToolResolveRoom() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.ready()}, (*resolveRoomArgs).normalize, func(_ context.Context, in resolveRoomArgs) (map[string]any, error) {
		result := s.Multiplayer.ResolveRoom(mpAPI.RoomResolveRequest(in))
		if err := multiplayerActionError("预览房间", result); err != nil {
			return nil, err
		}
		reply := replyData[mpAPI.RoomResolveReply](result.Data)
		if reply == nil {
			return nil, errors.New("房间预览未返回数据")
		}
		return map[string]any{"room": roomSummaryMap(reply.Room), "needPassword": reply.NeedPassword}, nil
	}, nil)
}

// replyData 职责：将联机响应还原为期望类型。使用：大厅和房间预览共用。边界：只接受响应原值或其指针，不重编码。
func replyData[T any](data any) *T {
	switch v := data.(type) {
	case *T:
		return v
	case T:
		return &v
	default:
		return nil
	}
}
