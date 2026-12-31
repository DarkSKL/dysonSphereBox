package multiplayer

// 文件职责：维护当前房间资源、成员本地端口记忆及快照更新。
// 使用：创建和加入提交后由控制器持有，退出、关房及断线时统一释放。
// 边界：保留先授权再分配端口的顺序，不改变转发协议与成员白名单。

import (
	"strings"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	loggingConstant "DysonSphereBox/constant/logging"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/forward"
	"DysonSphereBox/helper/multiplayer/link"

	"github.com/libp2p/go-libp2p/core/peer"
)

// roomState 是当前房间的运行期状态。
// 职责：快照、角色、房主连接信息与转发器；使用：事件处理与投影；边界：随离房/关房/断线整体拆除。
type roomState struct {
	view          RoomView
	endpoint      *mpAPI.HostEndpoint
	hostForwarder *forward.HostForwarder
	pendingJoin   map[int64]peer.ID
	leaving       map[int64]peer.ID
	local         *forward.LocalForwarder
	link          *memberLink
}

// 职责：撤销房间转发、链路与白名单；使用：离房、替换房间或结束会话；边界：空房间无操作，关闭对端连接仍在独立协程执行。
func (room *roomState) teardown(sess *session) {
	if room == nil {
		return
	}
	if room.hostForwarder != nil {
		room.hostForwarder.Stop()
	}
	if room.link != nil {
		room.link.close()
	}
	if room.local != nil {
		room.local.Close()
	}
	if sess != nil {
		ids := sess.host.Gater.List()
		sess.host.Gater.Clear()
		// ClosePeer 可能触发 libp2p 通知回调，放到独立 goroutine，避免在持有控制器锁时阻塞
		go func() {
			for _, id := range ids {
				_ = sess.host.Network().ClosePeer(id)
			}
		}()
	}
}

// rememberLocalBases 记住本次分配的本地端口起点。
// 职责：供重进同一房间时复用，避免游戏里的本地地址变化；使用：startMember 成功后（持控制器锁）；
// 边界：最多保留 32 个房间，超出后整体清空重新记录。
func (c *controller) rememberLocalBases(key string, bases []int) {
	if len(bases) == 0 {
		return
	}
	if c.localBases == nil || len(c.localBases) >= 32 {
		c.localBases = map[string][]int{}
	}
	c.localBases[key] = append([]int(nil), bases...)
}

// 职责：在加入提交后为成员分配本地端口并启动链路；使用：仅在持有控制器锁时调用；边界：绑定失败仍保留房间投影。
func (c *controller) startMember(sess *session, data mpAPI.MemberJoinEvent) (int, string, bool) {
	c.notice = nil
	c.relayAdmission = nil
	hostID, err := peer.Decode(data.Host.PeerID)
	if err != nil {
		return mpConstant.CodeApplyFailed, "bad host peerId", false
	}
	data.Host.Addrs = sess.host.FilterRelayAddrs(data.Host.Addrs, hostID)
	room := &roomState{view: RoomView{Snapshot: *data.Room, Role: mpConstant.RoleMember}, endpoint: data.Host,
		pendingJoin: map[int64]peer.ID{}, leaving: map[int64]peer.ID{}}
	// 打洞时房主回拨，成员只放行房主
	sess.host.Gater.Allow(hostID)
	// 重进同一房间时复用上次端口起点，游戏里的本地地址才不会变
	key := data.Room.RoomID + "|" + data.Host.PeerID
	room.local = forward.NewLocalForwarder(sess.host, hostID, data.Room.Ports, c.localBases[key])
	room.local.OnTrace = func(event forward.TraceEvent) { go c.traceForward(sess, event) }
	opened := time.Now()
	local, bases, err := room.local.Open()
	portsTrace := mpAPI.LinkTraceRequest{RoomID: data.Room.RoomID, PeerUserID: data.Room.Host.UserID,
		Stage: mpConstant.TracePortsOpen, OK: err == nil, DurationMs: time.Since(opened).Milliseconds(), Error: link.ErrText(err)}
	if err == nil {
		addrs := make([]string, 0, len(local))
		for _, item := range local {
			addrs = append(addrs, item.Proto+" "+item.Address)
		}
		portsTrace.Detail = strings.Join(addrs, ", ")
		c.rememberLocalBases(key, bases)
		go link.RecordState(loggingConstant.Info, "room.ports", "本地转发端口已分配", "member.join 提交后绑定本地端口",
			map[string]interface{}{"roomId": data.Room.RoomID, "hostPeerId": data.Host.PeerID, "bases": bases, "ports": addrs})
	} else {
		go link.RecordState(loggingConstant.Warn, "room.ports", "本地转发端口分配失败", "member.join 提交后本地端口无法绑定",
			map[string]interface{}{"roomId": data.Room.RoomID, "error": link.ErrText(err)})
	}
	sess.tracer.Trace(portsTrace)
	if err != nil {
		c.room = room
		return mpConstant.CodeApplyFailed, err.Error(), true
	}
	room.link = newMemberLink(c, sess, room, hostID, *data.Host)
	room.local.OnTCPStatus = room.link.onTCPStatus
	c.room = room
	go room.link.run()
	return 0, "", true
}

// 职责：匹配本机房主身份；使用：持锁处理成员事件；边界：必须同时拥有对应房间的房主转发器。
func (c *controller) isHost(roomID string) bool {
	return c.room != nil && c.room.hostForwarder != nil && c.room.view.Snapshot.RoomID == roomID
}

// 职责：按成员编号解析对端；使用：持锁处理缺少预退出记录的提交；边界：未找到或无法解析返回失败。
func (c *controller) memberPeer(userID int64) (peer.ID, bool) {
	for _, member := range c.room.view.Snapshot.Members {
		if member.UserID == userID {
			id, err := peer.Decode(member.PeerID)
			return id, err == nil
		}
	}
	return "", false
}

// 职责：推进房间快照；使用：持锁处理已提交事件；边界：忽略空快照、其他房间及未更新的版本。
func (c *controller) applySnapshot(snapshot *mpAPI.RoomSnapshot) {
	if snapshot == nil || c.room == nil || snapshot.RoomID != c.room.view.Snapshot.RoomID {
		return
	}
	if snapshot.Revision <= c.room.view.Snapshot.Revision {
		return
	}
	c.room.view.Snapshot = *snapshot
}
