package multiplayer

// 文件职责：绑定联机控制链路和状态查询。使用：读取同一联机服务投影。边界：不登录账号，不修改服务器地址。

import (
	"context"
	"errors"
	"strings"
	"time"

	"DysonSphereBox/agent/toolkit"
	mpConstant "DysonSphereBox/constant/multiplayer"
	svc "DysonSphereBox/service/multiplayer"
)

// Tools 职责：借用联机业务服务。使用：分离只读查询和写入。边界：不保存凭据或房间密码。
type Tools struct {
	Multiplayer *svc.MultiplayerService // Multiplayer 操作当前控制链路及房间，复用登录态。
	Write       func() error            // Write 每次写入前复核所属权限域，缺席时拒绝。
}

// ready 职责：检查业务依赖。使用：查询和写入共用。边界：不发起网络操作。
func (s Tools) ready() func() error {
	return toolkit.Require(s.Multiplayer != nil, "联机服务不可用")
}

// writeOptions 职责：延续先授权再检查服务的顺序。使用：连接和房间变更。边界：解码前拒绝未授权操作。
func (s Tools) writeOptions() toolkit.AdaptOptions {
	return toolkit.AdaptOptions{BeforeDecode: func() error {
		if err := toolkit.Authorized(s.Write)(); err != nil {
			return err
		}
		if s.Multiplayer == nil {
			return errors.New("联机服务不可用")
		}
		return nil
	}}
}

// ToolGetMultiplayerState 职责：读取联机状态。使用：返回连接、房间和链路摘要。边界：不返回登录令牌。
func (s Tools) ToolGetMultiplayerState() toolkit.Handler {
	return toolkit.AdaptEmpty(toolkit.AdaptOptions{Guard: s.ready()}, func(context.Context) (svc.State, error) {
		return s.Multiplayer.GetState(), nil
	}, func(state svc.State) any {
		result := map[string]any{
			"connection": connectionSummary(state),
			"account": map[string]any{
				"loggedIn": state.Account.LoggedIn, "userId": state.Account.UserID, "nickname": state.Account.Nickname,
			},
			"lobby": map[string]any{
				"watching": state.Lobby.Watching, "total": state.Lobby.Total,
				"items": summarizeRoomList(state.Lobby.List, 20),
			},
			"pending": append([]string{}, state.Pending...),
		}
		if state.Room != nil {
			result["room"] = roomStateSummary(state)
		}
		if len(state.Links) > 0 {
			result["links"] = linkSummaries(state.Links)
		}
		if state.Notice != nil {
			result["notice"] = map[string]any{"code": state.Notice.Code, "message": state.Notice.Message}
		}
		if state.RelayAdmission != nil {
			result["relayAdmission"] = map[string]any{
				"stage": state.RelayAdmission.Stage, "status": state.RelayAdmission.Status,
				"errorCode": state.RelayAdmission.ErrorCode, "retrying": state.RelayAdmission.Retrying,
			}
		}
		return result

	})
}

// ToolConnectMultiplayer 职责：建立联机控制链路并等待在线。使用：经联机写入守卫调用。边界：沿用当前会话身份与业务回执。
func (s Tools) ToolConnectMultiplayer() toolkit.Handler {
	return toolkit.AdaptEmpty(s.writeOptions(), func(ctx context.Context) (map[string]any, error) {
		if state := s.Multiplayer.GetState(); !state.Account.LoggedIn {
			return nil, errors.New("请先在界面登录账号，再使用联机连接")
		}
		result := s.Multiplayer.Connect()
		if err := multiplayerActionError("连接联机", result); err != nil {
			return nil, err
		}
		state, err := s.waitMultiplayerState(ctx, 20*time.Second, func(current svc.State) (bool, error) {
			switch current.Connection.State {
			case mpConstant.ConnOnline:
				return true, nil
			case mpConstant.ConnOffline:
				if current.Connection.LastErrorCode != 0 || strings.TrimSpace(current.Connection.LastErrorMessage) != "" {
					return false, connectionStateError(current)
				}
			}
			return false, nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"connected": true, "connection": connectionSummary(state),
			"account": map[string]any{
				"userId": state.Account.UserID, "nickname": state.Account.Nickname,
			},
		}, nil
	}, nil)
}

// ToolDisconnectMultiplayer 职责：断开联机控制链路。使用：经联机写入守卫调用。边界：沿用当前会话身份与业务回执。
func (s Tools) ToolDisconnectMultiplayer() toolkit.Handler {
	return toolkit.AdaptEmpty(s.writeOptions(), func(ctx context.Context) (map[string]any, error) {
		result := s.Multiplayer.Disconnect()
		if err := multiplayerActionError("断开联机", result); err != nil {
			return nil, err
		}
		state, err := s.waitMultiplayerState(ctx, 3*time.Second, func(current svc.State) (bool, error) {
			return current.Connection.State == mpConstant.ConnOffline, nil
		})
		if err != nil {
			return map[string]any{"disconnected": true, "message": "已请求断开联机，控制链路正在关闭"}, nil
		}
		return map[string]any{"disconnected": true, "connection": connectionSummary(state)}, nil
	}, nil)
}

// ToolRetryLink 职责：手动重试成员数据链路。使用：经联机写入守卫调用。边界：沿用当前会话身份与业务回执。
func (s Tools) ToolRetryLink() toolkit.Handler {
	return toolkit.AdaptEmpty(s.writeOptions(), func(ctx context.Context) (map[string]any, error) {
		state := s.Multiplayer.GetState()
		if state.Room == nil {
			return nil, errors.New("当前不在房间中")
		}
		if state.Room.Role != mpConstant.RoleMember {
			return nil, errors.New("只有加入房间的成员可以重试数据链路")
		}
		result := s.Multiplayer.RetryLink()
		if err := multiplayerActionError("重试数据链路", result); err != nil {
			return nil, err
		}
		current := s.Multiplayer.GetState()
		payload := map[string]any{
			"retried": true,
			"message": "已触发数据链路重试，可稍后调用 get_multiplayer_state 查看链路状态",
			"links":   linkSummaries(current.Links),
		}
		if current.Room != nil {
			payload["roomId"] = current.Room.Snapshot.RoomID
		}
		return payload, nil
	}, nil)
}
