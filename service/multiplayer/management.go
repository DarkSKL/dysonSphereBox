package multiplayer

// 文件职责：应用会话管理策略和中继准入事件。
// 使用：会话事件分派与成员链路重试时调用。
// 边界：应用策略时在锁外等待中继切换，容量诊断与链路状态独立维护。

import (
	"encoding/json"
	"slices"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
)

// applyPolicy 职责：串行替换已提交策略和原生预约；使用：socket 事件循环；边界：不持控制器锁等待网络，过期或已结束会话不应用。
func (c *controller) applyPolicy(sess *session, frame *mpAPI.ActiveFrame) (int, string) {
	var data mpAPI.SessionPolicyEvent
	if json.Unmarshal(frame.Data, &data) != nil || data.Policy == nil {
		return mpConstant.CodeApplyFailed, "bad policy"
	}
	if data.Result != 0 {
		return 0, ""
	}
	c.mu.Lock()
	if c.sess != sess || sess.terminate != 0 || (sess.info.Policy != nil && (data.Policy.Revision < sess.info.Policy.Revision ||
		(*data.Policy == *sess.info.Policy && data.Capabilities == sess.info.Capabilities && slices.Equal(data.Relays, sess.info.Relays)))) {
		c.mu.Unlock()
		return 0, ""
	}
	relayChanged := data.Capabilities != sess.info.Capabilities || !slices.Equal(data.Relays, sess.info.Relays)
	relayGame := false
	if c.room != nil {
		if c.room.link != nil {
			relayGame = c.room.link.current().Path == mpConstant.PathRelay
		}
		for _, member := range c.room.view.Snapshot.Members {
			if member.Link != nil && member.Link.Path == mpConstant.PathRelay {
				relayGame = true
			}
		}
	}
	c.mu.Unlock()
	// 事件队列串行执行，ConfigureRelay 等待旧 worker 退出，旧预约不能污染新策略。
	var err error
	if relayChanged {
		err = sess.host.ConfigureRelay(data.Capabilities, data.Relays, nil)
	}
	c.mu.Lock()
	if c.sess != sess || sess.terminate != 0 {
		c.mu.Unlock()
		return 0, ""
	}
	sess.info.Policy, sess.info.Capabilities, sess.info.Relays = data.Policy, data.Capabilities, data.Relays
	if relayChanged && relayGame {
		c.notice = &NoticeView{Message: "服务器已更新中继策略，原中继游戏连接已结束，正在尝试重新连接。"}
	}
	if data.Policy.MaxMembers > 0 {
		sess.info.Limits.MaxMembers = data.Policy.MaxMembers
	}
	sess.report.Addrs = sess.host.FilterRelayAddrs(sess.report.Addrs, sess.host.ID())
	if c.room != nil && c.room.endpoint != nil && c.room.link != nil {
		endpoint := *c.room.endpoint
		endpoint.Addrs = sess.host.FilterRelayAddrs(endpoint.Addrs, c.room.link.hostID)
		c.room.endpoint = &endpoint
		c.room.link.updateEndpoint(endpoint)
	}
	if c.room != nil && c.room.link != nil {
		c.room.link.wakeUp()
	}
	c.mu.Unlock()
	sess.host.RunReservations()
	c.emit()
	if err != nil {
		return mpConstant.CodeApplyFailed, err.Error()
	}
	return 0, ""
}

// 职责：按协商结果处理服务端中继容量事件；使用：持锁处理准入预通知和提交。
// 边界：预通知只校验数据，提交必须属于当前会话及房间，且为服务端明确给出的容量拒绝。
func (c *controller) applyRelayAdmission(sess *session, frame *mpAPI.ActiveFrame) (int, string, bool) {
	if !sess.relayAdmissionEnabled {
		return mpConstant.CodeUnknownOpcode, "unknown opcode", false
	}
	var data mpAPI.RelayAdmissionEvent
	err := json.Unmarshal(frame.Data, &data)
	if frame.Opcode == mpConstant.EvSessionRelayAdmissionBefore {
		if err != nil {
			return mpConstant.CodePrepareFailed, "bad data", false
		}
		return 0, "", false
	}
	if err != nil {
		return mpConstant.CodeApplyFailed, "bad data", false
	}
	if data.SessionID != sess.info.SessionID || c.sess != sess || c.room == nil || data.RoomID == "" || data.RoomID != c.room.view.Snapshot.RoomID {
		return 0, "", false
	}
	if data.Stage != "connect" || data.Status != "member_limit" || data.ErrorCode != mpConstant.RelayAdmissionServerFull {
		return 0, "", false
	}
	c.relayAdmission = &RelayAdmissionView{SessionID: data.SessionID, RoomID: data.RoomID, Stage: data.Stage,
		Status: data.Status, ErrorCode: data.ErrorCode, RelayPeerID: data.RelayPeerID, AtMs: data.AtMs}
	return 0, "", true
}

// 职责：清理准入诊断；使用：成员连接成功时；边界：只清除同一会话和房间的记录。
func (c *controller) clearRelayAdmission(sess *session, roomID string) {
	c.mu.Lock()
	if c.relayAdmission != nil && c.sess == sess && c.relayAdmission.SessionID == sess.info.SessionID && c.relayAdmission.RoomID == roomID {
		c.relayAdmission = nil
	}
	c.mu.Unlock()
}

// 职责：结束本轮重试；使用：成员链路失败时；边界：只更新当前房间的重试标记，保留服务端原因。
func (c *controller) finishRelayAdmissionRetry(sess *session, roomID string) {
	c.mu.Lock()
	if c.sess == sess && c.relayAdmission != nil && c.relayAdmission.SessionID == sess.info.SessionID &&
		c.relayAdmission.RoomID == roomID && c.relayAdmission.Retrying {
		c.relayAdmission.Retrying = false
	}
	c.mu.Unlock()
}
