package multiplayer

// 文件职责：编排创建和加入房间。使用：核验建房条件并等待在线状态。边界：通过联机控制链路发起一次操作，密码不记录或回显。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"DysonSphereBox/agent/toolkit"
	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	svc "DysonSphereBox/service/multiplayer"
)

// joinRoomArgs 职责：指定加入目标和密码。使用：复用预览定位条件。边界：不清洗或回传密码。
type joinRoomArgs struct {
	resolveRoomArgs
	Password string `json:"password"` // Password 仅用于本次加入请求，不回显。
}

// beforeRoom 职责：读取并检查当前房间前置条件。使用：建房和进入前调用。边界：已在房间时禁止叠加提交。
func (s Tools) beforeRoom() (svc.State, error) {
	state := s.Multiplayer.GetState()
	if state.Connection.State != mpConstant.ConnOnline {
		return state, errors.New("联机控制链路未连接，请先调用 connect_multiplayer（需先在界面登录）")
	}
	if state.Room != nil {
		return state, errors.New("当前已在房间中，请先调用 leave_room 或 close_room")
	}
	return state, nil
}

// awaitRoom 职责：等待房间投影或管理通知。使用：建房或加入应答后调用。边界：只消费本次请求后变化的通知。
func (s Tools) awaitRoom(ctx context.Context, beforeNotice string, timeout time.Duration) (svc.State, error) {
	return s.waitMultiplayerState(ctx, timeout, func(current svc.State) (bool, error) {
		if current.Room != nil && strings.TrimSpace(current.Room.Snapshot.RoomID) != "" {
			return true, nil
		}
		if noticeChanged(current, beforeNotice) {
			return false, noticeError(current)
		}
		return false, nil
	})
}

// ToolCreateRoom 职责：验证端口、成员上限和密码后创建房间。使用：在原联机服务在线时调用。边界：服务器返回有效房间后才报告成功。
func (s Tools) ToolCreateRoom() toolkit.Handler {
	return toolkit.Adapt(s.writeOptions(), nil, s.createRoom, nil)
}

// createRoom 职责：根据当前账号和会话限制构造请求。使用：创建工具的业务阶段。边界：缺省端口与原客户端一致。
func (s Tools) createRoom(ctx context.Context, input mpAPI.RoomCreateRequest) (map[string]any, error) {
	state, err := s.beforeRoom()
	if err != nil {
		return nil, err
	}
	visibility, err := toolkit.OneOf(strings.ToLower(input.Visibility), "public", "visibility", "public", "private")
	if err != nil {
		return nil, errors.New("visibility 只能为 public 或 private")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		nickname := strings.TrimSpace(state.Account.Nickname)
		if nickname == "" {
			nickname = "我"
		}
		name = sanitizeRoomName(nickname + "的房间")
	}
	if length := len([]rune(name)); length < 1 || length > 32 {
		return nil, errors.New("房间名长度必须为 1 到 32 个字符")
	}
	password := input.Password
	if password != "" {
		if length := len([]rune(password)); length < 4 || length > 32 {
			return nil, errors.New("房间密码长度必须为 4 到 32 个字符")
		}
	}
	maxMembers := input.MaxMembers
	if maxMembers == 0 {
		maxMembers = 8
	}
	limit := 16
	if state.Session != nil && state.Session.Limits.MaxMembers > 0 {
		limit = state.Session.Limits.MaxMembers
	}
	if maxMembers < 2 || maxMembers > limit {
		return nil, fmt.Errorf("maxMembers 必须在 2 到 %d 之间", limit)
	}
	if len(input.Ports) > 8 {
		return nil, errors.New("端口声明最多 8 条")
	}
	if len(input.Ports) == 0 {
		input.Ports = []mpAPI.PortDecl{{Proto: "tcp", Port: 8469, Count: 1, Label: "游戏"}}
	}
	for i := range input.Ports {
		port := &input.Ports[i]
		port.Proto = strings.ToLower(strings.TrimSpace(port.Proto))
		if port.Proto != "tcp" && port.Proto != "udp" && port.Proto != "both" {
			return nil, errors.New("端口协议只能为 tcp、udp 或 both")
		}
		if port.Port < 1 || port.Port > 65535 {
			return nil, errors.New("端口号必须在 1 到 65535 之间")
		}
		if port.Count, err = toolkit.BoundedLimit(port.Count, 1, 32, "端口数量"); err != nil {
			return nil, err
		}
		label := []rune(strings.TrimSpace(port.Label))
		port.Label = string(label[:min(16, len(label))])
	}
	input.Name, input.Visibility, input.MaxMembers = name, visibility, maxMembers
	beforeNotice := noticeKey(state)
	result := s.Multiplayer.CreateRoom(input)
	if err := multiplayerActionError("创建房间", result); err != nil {
		return nil, err
	}
	state, err = s.awaitRoom(ctx, beforeNotice, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": true, "room": roomStateSummary(state)}, nil
}

// ToolJoinRoom 职责：加入目标房间。使用：验证定位参数并等待房间投影。边界：不自动离开已有房间。
func (s Tools) ToolJoinRoom() toolkit.Handler {
	return toolkit.Adapt(s.writeOptions(), func(in *joinRoomArgs) error { return in.normalize() }, func(ctx context.Context, input joinRoomArgs) (map[string]any, error) {
		state, err := s.beforeRoom()
		if err != nil {
			return nil, err
		}
		beforeNotice := noticeKey(state)
		result := s.Multiplayer.JoinRoom(mpAPI.RoomJoinRequest{RoomID: input.RoomID, InviteCode: input.InviteCode, Password: input.Password})
		if err := multiplayerActionError("加入房间", result); err != nil {
			return nil, err
		}
		state, err = s.awaitRoom(ctx, beforeNotice, 25*time.Second)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"joined": true, "room": roomStateSummary(state),
			"localPorts": localPortSummaries(state.LocalPorts), "links": linkSummaries(state.Links),
		}, nil
	}, nil)
}

// sanitizeRoomName 职责：清理房间名称并限制 32 字符。
// 使用：create_room 自动生成默认房名；边界：去除首尾空白与非法控制字符。
func sanitizeRoomName(value string) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > 32 {
		runes = runes[:32]
	}
	text := strings.TrimSpace(string(runes))
	if text == "" {
		return "我的房间"
	}
	return text
}
