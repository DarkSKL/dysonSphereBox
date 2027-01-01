package multiplayer

// 文件职责：处理房间邀请、退出与成员操作。使用：变更前核对成员角色。边界：不重放超时请求，不代替玩家切换账号。

import (
	"context"
	"errors"
	"fmt"
	"time"

	"DysonSphereBox/agent/toolkit"
	mpConstant "DysonSphereBox/constant/multiplayer"
	svc "DysonSphereBox/service/multiplayer"
)

// kickMemberArgs 职责：kick_member 参数；使用：房主踢出成员；边界：必须明确 userId。
type kickMemberArgs struct {
	// UserID 职责：被踢成员账户 ID；使用：KickMember；边界：必须为正整数。
	UserID int64 `json:"userId"`
}

// ToolInviteRoom 职责：为当前房间生成邀请码。使用：经联机写入守卫调用。边界：沿用当前会话身份与业务回执。
func (s Tools) ToolInviteRoom() toolkit.Handler {
	return toolkit.AdaptEmpty(s.writeOptions(), func(ctx context.Context) (map[string]any, error) {
		state := s.Multiplayer.GetState()
		if state.Room == nil {
			return nil, errors.New("当前不在房间中")
		}
		if state.Room.Role != mpConstant.RoleHost {
			return nil, errors.New("只有房主可以生成邀请码")
		}
		previousCode := ""
		if state.Room.Invite != nil {
			previousCode = state.Room.Invite.Code
		}
		result := s.Multiplayer.InviteRoom()
		if err := multiplayerActionError("生成邀请码", result); err != nil {
			return nil, err
		}
		state, err := s.waitMultiplayerState(ctx, 8*time.Second, func(current svc.State) (bool, error) {
			if current.Room == nil || current.Room.Invite == nil {
				return false, nil
			}
			if previousCode == "" {
				return true, nil
			}
			return current.Room.Invite.Code != "" && current.Room.Invite.Code != previousCode, nil
		})
		if err != nil {
			// 服务端可能复用了同一邀请码或请求已成功但事件未产生；优先返回现有邀请码。
			current := s.Multiplayer.GetState()
			if current.Room != nil && current.Room.Invite != nil && current.Room.Invite.Code != "" {
				state = current
			} else {
				return nil, err
			}
		}
		if state.Room == nil || state.Room.Invite == nil {
			return nil, errors.New("未获取到邀请码，请稍后重试")
		}
		return map[string]any{
			"roomId": state.Room.Snapshot.RoomID,
			"invite": map[string]any{
				"code": state.Room.Invite.Code, "link": state.Room.Invite.Link, "expiresAtMs": state.Room.Invite.ExpiresAtMs,
			},
		}, nil
	}, nil)
}

// ToolLeaveRoom 职责：退出当前房间。使用：仅允许非房主。边界：不能隐式关房。
func (s Tools) ToolLeaveRoom() toolkit.Handler { return s.exitRoom(false) }

// ToolCloseRoom 职责：关闭当前房间。使用：仅允许房主。边界：不把普通成员请求升级为关房。
func (s Tools) ToolCloseRoom() toolkit.Handler { return s.exitRoom(true) }

// exitRoom 职责：校验房间身份并等待投影清空。使用：分别转发离开与关闭命令。边界：超时只提示复查，不重试。
func (s Tools) exitRoom(closeRoom bool) toolkit.Handler {
	return toolkit.AdaptEmpty(s.writeOptions(), func(ctx context.Context) (map[string]any, error) {
		state := s.Multiplayer.GetState()
		if state.Room == nil {
			return nil, errors.New("当前不在房间中")
		}
		host := state.Room.Role == mpConstant.RoleHost
		if closeRoom && !host {
			return nil, errors.New("只有房主可以关闭房间")
		}
		if !closeRoom && host {
			return nil, errors.New("当前是房主，请使用 close_room 关闭房间")
		}
		roomID := state.Room.Snapshot.RoomID
		action, key, run := "退出房间", "left", s.Multiplayer.LeaveRoom
		if closeRoom {
			action, key, run = "关闭房间", "closed", s.Multiplayer.CloseRoom
		}
		if err := multiplayerActionError(action, run()); err != nil {
			return nil, err
		}
		_, err := s.waitMultiplayerState(ctx, 10*time.Second, func(current svc.State) (bool, error) { return current.Room == nil, nil })
		if err != nil {
			return nil, fmt.Errorf("已发送%s请求，但等待房间状态更新超时，请调用 get_multiplayer_state 确认", action)
		}
		return map[string]any{key: true, "roomId": roomID}, nil
	}, nil)
}

// ToolKickMember 职责：移出指定成员。使用：核对目标和房主身份。边界：不允许踢出自己。
func (s Tools) ToolKickMember() toolkit.Handler {
	return toolkit.Adapt(s.writeOptions(), func(in *kickMemberArgs) error {
		if toolkit.PositiveInt64(in.UserID, "userId") != nil {
			return errors.New("userId 必须明确指定为正整数，请先调用 get_multiplayer_state 查看成员列表")
		}
		return nil
	}, func(ctx context.Context, input kickMemberArgs) (map[string]any, error) {
		state := s.Multiplayer.GetState()
		if state.Room == nil {
			return nil, errors.New("当前不在房间中")
		}
		if state.Room.Role != mpConstant.RoleHost {
			return nil, errors.New("只有房主可以踢出成员")
		}
		if state.Account.UserID != 0 && state.Account.UserID == input.UserID {
			return nil, errors.New("不能踢出自己")
		}
		roomID := state.Room.Snapshot.RoomID
		result := s.Multiplayer.KickMember(input.UserID)
		if err := multiplayerActionError("踢出成员", result); err != nil {
			return nil, err
		}
		state, err := s.waitMultiplayerState(ctx, 10*time.Second, func(current svc.State) (bool, error) {
			if current.Room == nil {
				return true, nil
			}
			for _, member := range current.Room.Snapshot.Members {
				if member.UserID == input.UserID {
					return false, nil
				}
			}
			return true, nil
		})
		if err != nil {
			return nil, errors.New("已发送踢出成员请求，但等待成员列表更新超时，请调用 get_multiplayer_state 确认")
		}
		return map[string]any{"kicked": true, "userId": input.UserID, "roomId": roomID, "room": roomStateSummary(state)}, nil
	}, nil)
}
