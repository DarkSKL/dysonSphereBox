package multiplayer

// 文件职责：关联当前会话、房间和用户身份，投递联机诊断。
// 使用：转发、准入和原生打洞回调异步调用，地址观测和成员状态机在各自协程内调用。
// 边界：只在读取房间身份时持有控制器锁，队列、限频和字段裁剪仍由会话追踪器负责。

import (
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/forward"
	"DysonSphereBox/helper/multiplayer/p2p"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/holepunch"
)

// 职责：在同一锁内核对会话并查找对端；使用：转发、房主拒绝与打洞记录；边界：过时会话不投递，未知用户编号为零。
func (c *controller) traceTarget(sess *session, id peer.ID, hostOnly bool) (string, int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess != sess || c.room == nil || (hostOnly && c.room.hostForwarder == nil) {
		return "", 0, false
	}
	return c.room.view.Snapshot.RoomID, c.room.peerUser(id), true
}

// 职责：按快照和过渡名单定位用户；使用：在控制器锁内查询指定房间；边界：房主与正式成员优先于进出中的成员。
func (room *roomState) peerUser(id peer.ID) int64 {
	text := id.String()
	snapshot := room.view.Snapshot
	if snapshot.Host.PeerID == text {
		return snapshot.Host.UserID
	}
	for _, member := range snapshot.Members {
		if member.PeerID == text {
			return member.UserID
		}
	}
	for userID, pending := range room.pendingJoin {
		if pending == id {
			return userID
		}
	}
	for userID, leaving := range room.leaving {
		if leaving == id {
			return userID
		}
	}
	return 0
}

// 职责：关联转发记录；使用：流握手和目标探测结束时；边界：未知用户仍可记录对应房间的事件。
func (c *controller) traceForward(sess *session, event forward.TraceEvent) {
	roomID, peerUserID, ok := c.traceTarget(sess, event.Peer, false)
	if !ok {
		return
	}
	sess.tracer.Trace(mpAPI.LinkTraceRequest{RoomID: roomID, PeerUserID: peerUserID, Stage: event.Stage, OK: event.OK,
		DurationMs: event.DurationMs, Addr: event.Addr, Error: event.Error, Detail: event.Detail})
}

// 职责：记录房主拒绝的入站连接；使用：准入回调；边界：只有当前房主才投递。
func (c *controller) traceGaterReject(sess *session, id peer.ID, remoteAddr string) {
	roomID, peerUserID, ok := c.traceTarget(sess, id, true)
	if !ok {
		return
	}
	sess.tracer.Trace(mpAPI.LinkTraceRequest{RoomID: roomID, PeerUserID: peerUserID, Stage: mpConstant.TraceGaterReject,
		Addr: remoteAddr, Detail: "peer=" + id.String()})
}

// traceDCUtR 投影实际协议事件。职责：关联当前房间身份和原生结果；使用：host tracer 回调异步调用；边界：旧会话或未知游戏对端丢弃，事件不可包含 JWT。
func (c *controller) traceDCUtR(sess *session, evt *holepunch.Event) {
	roomID, remoteUserID, ok := c.traceTarget(sess, evt.Remote, false)
	if !ok || remoteUserID == 0 {
		return
	}
	trace := p2p.HolePunchTrace(sess.host, evt)
	trace.RoomID, trace.PeerUserID = roomID, remoteUserID
	sess.tracer.Trace(trace)
}

// 职责：投递各观测节点及 TCP 恢复结果；使用：地址循环每轮观测后；边界：过期会话忽略，大厅中允许空房间编号。
func (c *controller) traceObserve(sess *session, results []p2p.ObserverResult) {
	if len(results) == 0 {
		return
	}
	c.mu.Lock()
	if c.sess != sess {
		c.mu.Unlock()
		return
	}
	roomID := ""
	if c.room != nil {
		roomID = c.room.view.Snapshot.RoomID
	}
	c.mu.Unlock()
	for _, result := range results {
		sess.tracer.Trace(p2p.ObserveTrace(roomID, result.Transport, result))
		if result.Recovery != nil {
			sess.tracer.Trace(p2p.ObserveTrace(roomID, "恢复TCP观测连接", *result.Recovery))
		}
	}
}

// 职责：为拨号诊断补齐房间与房主身份；使用：成员侧直连或指定中继尝试；边界：只投递追踪，不影响拨号结果。
func (l *memberLink) traceDial(stage string, report p2p.DialReport) {
	trace := p2p.DialTrace(l.sess.host, l.hostID, stage, report)
	trace.RoomID, trace.PeerUserID = l.roomID, l.hostUserID
	l.sess.tracer.Trace(trace)
}

// 职责：记录成员连接、断开和失败；使用：成员链路状态转换；边界：对端为房主，未提供起始时刻时耗时为零。
func (l *memberLink) trace(stage string, ok bool, started time.Time, addr string, errText string, detail string) {
	var duration int64
	if !started.IsZero() {
		duration = time.Since(started).Milliseconds()
	}
	l.sess.tracer.Trace(mpAPI.LinkTraceRequest{RoomID: l.roomID, PeerUserID: l.hostUserID, Stage: stage, OK: ok,
		DurationMs: duration, Addr: addr, Error: errText, Detail: detail})
}
