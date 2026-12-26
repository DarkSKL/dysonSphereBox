package multiplayer

// 文件职责：分派联机服务器事件，按准备与提交阶段维护房间及成员。
// 使用：由当前控制链路按到达顺序回调，按原事件协议返回结果。
// 边界：事件处理不等待控制请求回复，管理策略的阻塞步骤由独立的锁边界处理。

import (
	"encoding/json"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/forward"
	"DysonSphereBox/helper/multiplayer/lobby"
	"DysonSphereBox/helper/multiplayer/socket"

	"github.com/libp2p/go-libp2p/core/peer"
)

// 职责：等待握手屏障并核对当前会话；使用：控制链路事件协程；边界：策略自行管理锁，其余事件在解锁后按需推送。
func (c *controller) handleEvent(sess *session, frame *mpAPI.ActiveFrame) (int, string) {
	if sess.initialized != nil {
		select {
		case <-sess.initialized:
		case <-sess.stop:
			return 0, ""
		}
	}
	if frame.Opcode == mpConstant.EvSessionPolicyAfter {
		return c.applyPolicy(sess, frame)
	}
	c.mu.Lock()
	if c.sess != sess {
		// 已拆除的旧会话上的残余事件不再应用
		c.mu.Unlock()
		return 0, ""
	}
	code, msg, changed := c.applyEvent(sess, frame)
	c.mu.Unlock()
	if changed {
		c.emit()
	}
	return code, msg
}

// 职责：分派已通过会话检查的主动帧；使用：持锁调用；边界：按每种事件原有约定返回回复码、提示和是否推送。
func (c *controller) applyEvent(sess *session, frame *mpAPI.ActiveFrame) (int, string, bool) {
	switch frame.Opcode {
	case mpConstant.EvSessionRelayAdmissionBefore, mpConstant.EvSessionRelayAdmissionAfter:
		return c.applyRelayAdmission(sess, frame)

	case mpConstant.EvSessionPolicyBefore, mpConstant.EvLobbyChangeBefore, mpConstant.EvRoomCreateBefore,
		mpConstant.EvRoomInviteBefore, mpConstant.EvMemberLinkBefore, mpConstant.EvHostAddrsBefore:
		return 0, "", false

	case mpConstant.EvSessionTerminateBefore:
		// before 只告知终止即将发生，等 after 再拆除数据面，避免过早关闭事件回复所需的控制链路。
		return 0, "", false

	case mpConstant.EvSessionTerminateAfter:
		var data mpAPI.EventBase
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		sess.terminate = data.Reason
		c.lastErr, c.lastMessage = data.Reason, socket.CleanConnectionMessage(data.Message)
		c.notice = &NoticeView{Code: data.Reason, Message: data.Message}
		c.relayAdmission = nil
		c.room.teardown(sess)
		c.room = nil
		c.connState = mpConstant.ConnReconnecting
		// 控制链路仍回复事件；数据面立即撤销，随后由 endSession 完成会话释放。
		go sess.host.Close()
		return 0, "", true

	case mpConstant.EvLobbyChangeAfter:
		var data mpAPI.LobbyChangeEvent
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		c.lobby.List, c.lobby.Total = lobby.Merge(c.lobby.List, c.lobby.Total, data)
		return 0, "", true

	case mpConstant.EvRoomCreateAfter:
		var data mpAPI.RoomEvent
		if json.Unmarshal(frame.Data, &data) != nil || data.Result != 0 || data.Room == nil {
			return 0, "", false
		}
		c.room.teardown(sess)
		forwarder := forward.NewHostForwarder(sess.host, data.Room.Ports)
		forwarder.OnTrace = func(event forward.TraceEvent) { go c.traceForward(sess, event) }
		// 主动探测发现游戏开始/停止监听时推送新投影；emit 需取控制器锁，另起 goroutine 避免阻塞探测循环
		forwarder.OnTargets = func() { go c.emit() }
		forwarder.Start()
		c.room = &roomState{view: RoomView{Snapshot: *data.Room, Role: mpConstant.RoleHost},
			hostForwarder: forwarder, pendingJoin: map[int64]peer.ID{}, leaving: map[int64]peer.ID{}}
		c.relayAdmission = nil
		c.notice = nil
		return 0, "", true

	case mpConstant.EvRoomCloseBefore:
		var data mpAPI.EventBase
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodePrepareFailed, "bad data", false
		}
		if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID {
			if c.room.hostForwarder != nil {
				c.room.hostForwarder.SetClosing()
			}
			if c.room.local != nil {
				c.room.local.SetClosing()
			}
		}
		return 0, "", false

	case mpConstant.EvRoomCloseAfter:
		var data mpAPI.EventBase
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		if data.Result != 0 {
			return 0, "", false
		}
		if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID {
			c.room.teardown(sess)
			c.room = nil
			c.relayAdmission = nil
			c.notice = &NoticeView{Code: data.Reason, Message: data.Message}
			return 0, "", true
		}
		return 0, "", false

	case mpConstant.EvRoomInviteAfter:
		var data mpAPI.RoomInviteEvent
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID {
			c.room.view.Invite = &InviteView{Code: data.InviteCode, Link: data.Link, ExpiresAtMs: data.ExpiresAtMs}
			c.applySnapshot(data.Room)
		}
		return 0, "", true

	case mpConstant.EvMemberJoinBefore, mpConstant.EvMemberJoinAfter:
		return c.applyMemberJoin(sess, frame)
	case mpConstant.EvMemberLeaveBefore, mpConstant.EvMemberLeaveAfter:
		return c.applyMemberLeave(sess, frame)

	case mpConstant.EvMemberLinkAfter:
		var data mpAPI.MemberLinkEvent
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID {
			c.applySnapshot(data.Room)
			return 0, "", true
		}
		return 0, "", false

	case mpConstant.EvHostAddrsAfter:
		var data mpAPI.HostAddrsEvent
		if json.Unmarshal(frame.Data, &data) != nil {
			return mpConstant.CodeApplyFailed, "bad data", false
		}
		if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID && data.Host != nil && c.room.link != nil {
			data.Host.Addrs = sess.host.FilterRelayAddrs(data.Host.Addrs, c.room.link.hostID)
			c.room.endpoint = data.Host
			c.room.link.updateEndpoint(*data.Host)
		}
		return 0, "", true

	}
	return mpConstant.CodeUnknownOpcode, "unknown opcode", false
}

// 职责：处理成员进入的准备和提交；使用：控制器持锁调用；边界：房主只为预授权成员回滚，本人加入成功后才分配端口。
func (c *controller) applyMemberJoin(sess *session, frame *mpAPI.ActiveFrame) (int, string, bool) {
	var data mpAPI.MemberJoinEvent
	if json.Unmarshal(frame.Data, &data) != nil || data.Member == nil {
		if frame.Opcode == mpConstant.EvMemberJoinBefore {
			return mpConstant.CodePrepareFailed, "bad data", false
		}
		return mpConstant.CodeApplyFailed, "bad data", false
	}
	if frame.Opcode == mpConstant.EvMemberJoinBefore {
		if c.isHost(data.RoomID) {
			id, err := peer.Decode(data.Member.PeerID)
			if err != nil {
				return mpConstant.CodePrepareFailed, "bad peerId", false
			}
			// 待定白名单：before 放行，after 已提交转正、已中止移除
			sess.host.Gater.Allow(id)
			c.room.hostForwarder.Unblock(id)
			c.room.pendingJoin[data.Member.UserID] = id
		}
		return 0, "", false
	}
	if c.isHost(data.RoomID) {
		id, pending := c.room.pendingJoin[data.Member.UserID]
		delete(c.room.pendingJoin, data.Member.UserID)
		if data.Result != 0 {
			if pending {
				c.revokeMember(sess, id)
			}
			return 0, "", false
		}
		c.applySnapshot(data.Room)
		return 0, "", true
	}
	if data.Result != 0 {
		c.notice = &NoticeView{Code: data.Result, Message: data.Message}
		return 0, "", true
	}
	if data.Member.UserID == sess.info.User.UserID && c.room == nil && data.Room != nil && data.Host != nil {
		return c.startMember(sess, data)
	}
	if c.room != nil && data.RoomID == c.room.view.Snapshot.RoomID {
		c.applySnapshot(data.Room)
		return 0, "", true
	}
	return 0, "", false
}

// 职责：处理成员离开；使用：控制器持锁调用；边界：预通知沿用宽松解析，提交才真正移除对端或撤销自己的房间。
func (c *controller) applyMemberLeave(sess *session, frame *mpAPI.ActiveFrame) (int, string, bool) {
	var data mpAPI.MemberLeaveEvent
	before := frame.Opcode == mpConstant.EvMemberLeaveBefore
	if err := json.Unmarshal(frame.Data, &data); err != nil && !before {
		return mpConstant.CodeApplyFailed, "bad data", false
	}
	if c.room == nil || data.RoomID != c.room.view.Snapshot.RoomID {
		return 0, "", false
	}
	if before {
		if c.room.hostForwarder != nil {
			if id, err := peer.Decode(data.PeerID); err == nil {
				c.room.hostForwarder.Block(id)
				c.room.leaving[data.UserID] = id
			}
		}
		if data.UserID == sess.info.User.UserID && c.room.local != nil {
			c.room.local.SetClosing()
		}
		return 0, "", false
	}
	if data.UserID == sess.info.User.UserID {
		c.room.teardown(sess)
		c.room = nil
		c.relayAdmission = nil
		c.notice = &NoticeView{Code: data.Reason, Message: data.Message}
		return 0, "", true
	}
	if c.room.hostForwarder != nil {
		id, ok := c.room.leaving[data.UserID]
		delete(c.room.leaving, data.UserID)
		if !ok {
			id, ok = c.memberPeer(data.UserID)
		}
		if ok {
			c.revokeMember(sess, id)
		}
	}
	c.applySnapshot(data.Room)
	return 0, "", true
}

// 职责：撤销房主侧对端授权及转发；使用：加入回滚或成员离开提交时持锁调用；边界：关闭连接异步执行，避免库回调重入控制器。
func (c *controller) revokeMember(sess *session, id peer.ID) {
	sess.host.Gater.Remove(id)
	c.room.hostForwarder.RemovePeer(id)
	go func() { _ = sess.host.Network().ClosePeer(id) }()
}
