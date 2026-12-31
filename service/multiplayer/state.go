package multiplayer

// 文件职责：从同一时刻的会话、房间和成员链路构造页面状态。
// 使用：联机服务读取状态或控制器推送状态时调用。
// 边界：只生成现有 Wails 视图，不在持锁期间调用页面事件回调。

import (
	"slices"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/multiplayer/forward"
	"DysonSphereBox/helper/multiplayer/lobby"
	"DysonSphereBox/helper/multiplayer/p2p"
	accountHelper "DysonSphereBox/helper/system/account"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// 职责：构造一次完整投影并推进序号；使用：GetState 与主动推送共用；边界：锁内完成读取，保持空数组和可选字段语义。
func (c *controller) getState() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision++
	state := State{
		StateRevision: c.revision,
		Connection:    ConnectionView{State: c.connState, LastErrorCode: c.lastErr, LastErrorMessage: c.lastMessage},
		Notice:        c.notice,
		Account:       AccountView{LoggedIn: accountHelper.Token() != ""},
		Lobby:         LobbyView{Watching: c.lobby.Watching, Total: c.lobby.Total, List: lobby.CloneSummaries(c.lobby.List)},
		Links:         []LinkView{},
		LocalPorts:    []forward.LocalPort{},
		Network: NetworkView{ObservedAddrs: []string{}, Targets: []forward.TargetState{}, ReportedAddrs: []p2p.ClassifiedAddr{},
			Observed: []p2p.ClassifiedAddr{}, ObserveErrors: []string{}, HostAddrs: []p2p.ClassifiedAddr{}},
		Pending: []string{},
	}
	for name := range c.pending {
		state.Pending = append(state.Pending, name)
	}
	slices.Sort(state.Pending)
	if sess := c.sess; sess != nil {
		state.Account.UserID, state.Account.Nickname = sess.info.User.UserID, sess.info.User.Nickname
		state.Account.HeaderImg = sess.info.User.HeaderImg
		if sess.info.SessionID != "" {
			state.Session = &SessionView{SessionID: sess.info.SessionID, PeerID: sess.host.ID().String(),
				ListenPort: sess.port, Limits: sess.info.Limits, Policy: sess.info.Policy, Capabilities: sess.info.Capabilities, Relays: sess.host.RelayStates()}
		}
		state.Network.UPnP = sess.report.Net.UPnP
		state.Network.IPv6 = sess.report.Net.IPv6
		state.Network.AutoNATReachability = sess.report.Net.AutoNATReachability
		state.Network.FirewallRule = sess.report.Net.FirewallRule
		state.Network.ObservedAddrs = append(state.Network.ObservedAddrs, sess.report.Observed...)
		state.Network.ReportedAddrs = p2p.ClassifyAddrs(sess.report.Addrs)
		state.Network.Observed = p2p.ClassifyAddrs(sess.report.Observed)
		for _, result := range sess.observeResults {
			if !result.OK && result.Err != "" {
				state.Network.ObserveErrors = append(state.Network.ObserveErrors, p2p.ObserveErrorText(result))
			}
		}
	}
	if room := c.room; room != nil {
		view := room.view
		state.Room = &view
		if room.hostForwarder == nil && room.endpoint != nil {
			state.Network.HostAddrs = p2p.ClassifyAddrs(room.endpoint.Addrs)
			state.Network.HostNoPublic = !p2p.HasPublic(state.Network.HostAddrs)
		}
		if room.hostForwarder != nil {
			state.Network.Targets = room.hostForwarder.Targets()
			for _, member := range room.view.Snapshot.Members {
				link := mpAPI.LinkState{State: mpConstant.LinkConnecting}
				if member.Link != nil {
					link = *member.Link
				}
				state.Links = append(state.Links, LinkView{UserID: member.UserID, LinkState: link})
			}
		}
		if room.link != nil {
			state.Links = append(state.Links, room.link.view(state.Account.UserID))
		}
		if room.local != nil {
			state.LocalPorts = room.local.LocalPorts()
		}
	}
	if c.relayAdmission != nil && c.room != nil && c.relayAdmission.SessionID == c.sess.info.SessionID && c.relayAdmission.RoomID == c.room.view.Snapshot.RoomID {
		admission := *c.relayAdmission
		state.RelayAdmission = &admission
	}
	return state
}

// emit 职责：提交最新状态。使用：连接、房间或链路变化时推进状态版本。边界：解锁后仅向就绪的桌面运行时发送事件。
func (c *controller) emit() {
	state := c.getState()
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		runtime.EventsEmit(ctx, mpConstant.StateEventName, state)
	}
}

// 职责：在同一把锁下读取成员状态和本地详情；使用：生成页面投影；边界：诊断详情不进入链路上报。
func (l *memberLink) view(userID int64) LinkView {
	l.mu.Lock()
	defer l.mu.Unlock()
	return LinkView{UserID: userID, LinkState: l.state, Detail: l.detail}
}
