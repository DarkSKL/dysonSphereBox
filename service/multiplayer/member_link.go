package multiplayer

// 文件职责：管理成员到房主的连接状态、断线重试和链路上报。
// 使用：加入提交后独立运行，地址更新与手动重试只投递唤醒信号。
// 边界：不阻塞事件协程，锁顺序保持控制器锁在成员链路锁之前，原生打洞由底层库管理。

import (
	"context"
	"strconv"
	"sync"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
)

// 职责：维护成员到房主的一条数据链路；使用：成员成功分配端口后创建；边界：生命周期和上下文限定在当前房间。
type memberLink struct {
	c      *controller
	sess   *session
	room   *roomState
	roomID string
	hostID peer.ID
	// hostUserID 职责：房主 userId；使用：link.trace peerUserId；边界：加入时的快照值。
	hostUserID int64

	// mu 保护端点、链路状态和本轮本地诊断，不能在持有期间反向获取控制器锁。
	mu            sync.Mutex
	endpoint      mpAPI.HostEndpoint
	state         mpAPI.LinkState
	targetRefused bool
	lastDialErr   error
	detail        string
	detailLines   []string
	attemptFresh  bool
	everConnected bool

	// reportMu 串行提交链路状态并记录上次成功上报内容和延迟上报时刻。
	reportMu   sync.Mutex
	lastReport *mpAPI.LinkState
	lastRTTAt  time.Time

	// wake 合并用户重试和地址刷新，与连接事件分开，避免误唤醒失败状态。
	wake chan struct{}
	// connections 职责：原生连接变化；使用：更新路径；边界：不触发 failed 状态手动重试。
	connections  chan struct{}
	disconnected chan struct{}
	// logged 职责：最近一次写入本地日志的状态签名；使用：只在 state/path/error 变化时记录；边界：由 mu 保护。
	logged string
	// pingFails 职责：连续 RTT 探测失败次数；使用：判断是否需要重连；边界：由 mu 保护，探测成功、重建完成或达到阈值后清零。
	pingFails int
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
}

// 职责：为成员创建独立状态和可取消上下文；使用：加入提交且端口可用时；边界：调用方挂好转发回调后再启动 run。
func newMemberLink(c *controller, sess *session, room *roomState, hostID peer.ID, endpoint mpAPI.HostEndpoint) *memberLink {
	ctx, cancel := context.WithCancel(context.Background())
	return &memberLink{c: c, sess: sess, room: room, roomID: room.view.Snapshot.RoomID, hostID: hostID,
		hostUserID: room.view.Snapshot.Host.UserID, endpoint: endpoint,
		state: mpAPI.LinkState{State: mpConstant.LinkConnecting},
		wake:  make(chan struct{}, 1), connections: make(chan struct{}, 1), disconnected: make(chan struct{}, 1),
		ctx: ctx, cancel: cancel}
}

// 职责：读取链路状态副本；使用：投影和上报；边界：只持有成员锁。
func (l *memberLink) current() mpAPI.LinkState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

// 职责：取消状态机；使用：房间释放时；边界：可重复调用，不等待协程退出。
func (l *memberLink) close() { l.closeOnce.Do(l.cancel) }

// 职责：提前结束重试等待；使用：手动重试与地址更新；边界：非阻塞，合并在途通知。
func (l *memberLink) wakeUp() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// 职责：更新房主端点；使用：房主地址或中继策略更新；边界：仅重连和失败态主动唤醒。
func (l *memberLink) updateEndpoint(endpoint mpAPI.HostEndpoint) {
	l.mu.Lock()
	l.endpoint = endpoint
	state := l.state.State
	l.mu.Unlock()
	if state == mpConstant.LinkReconnecting || state == mpConstant.LinkFailed {
		l.wakeUp()
	}
}

// 职责：同步游戏端口拒绝状态；使用：本地 TCP 握手回调；边界：只作用于已连接链路，异步通知。
func (l *memberLink) onTCPStatus(status byte) {
	l.mu.Lock()
	refused := status == mpConstant.StatusTargetRefused
	if refused == l.targetRefused || l.state.State != mpConstant.LinkConnected {
		l.mu.Unlock()
		return
	}
	l.targetRefused = refused
	if refused {
		l.state.Error = mpConstant.LinkErrTargetRefused
	} else {
		l.state.Error = 0
	}
	l.mu.Unlock()
	go l.changed()
}

// 职责：在成员锁下更新状态；使用：链路转换；边界：上报和通知在解锁后执行。
func (l *memberLink) setState(update func(state *mpAPI.LinkState)) {
	l.mu.Lock()
	update(&l.state)
	l.mu.Unlock()
	l.changed()
}

// 职责：同步上报、状态日志和前端投影；使用：成员链路变化时；边界：失败时仅结束本房间的容量重试标记。
func (l *memberLink) changed() {
	l.report(false)
	l.logState()
	if l.current().State == mpConstant.LinkFailed {
		l.c.finishRelayAdmissionRetry(l.sess, l.roomID)
	}
	l.c.emit()
}

// 职责：提交链路状态；使用：路径、状态、错误变化或延迟到期；边界：串行请求，成功后才更新去重基线。
func (l *memberLink) report(force bool) {
	l.reportMu.Lock()
	defer l.reportMu.Unlock()
	current := l.current()
	if !force && l.lastReport != nil && l.lastReport.State == current.State && l.lastReport.Path == current.Path &&
		l.lastReport.Error == current.Error {
		return
	}
	if l.ctx.Err() != nil {
		return
	}
	reply, err := l.sess.conn.Request(l.ctx, mpConstant.OpLinkReport,
		mpAPI.LinkReportRequest{RoomID: l.roomID, Link: current})
	if err == nil && reply.Code == 0 {
		l.lastReport = &current
	}
}

// 职责：驱动直连、中继、重连和失败等待；使用：每条成员链路独立执行；边界：退出时注销网络通知，取消不计作拨号失败。
func (l *memberLink) run() {
	notifiee := &network.NotifyBundle{ConnectedF: func(_ network.Network, conn network.Conn) {
		if conn.RemotePeer() == l.hostID {
			select {
			case l.connections <- struct{}{}:
			default:
			}
		}
	}, DisconnectedF: func(_ network.Network, conn network.Conn) {
		if conn.RemotePeer() == l.hostID {
			select {
			case l.disconnected <- struct{}{}:
			default:
			}
		}
	}}
	l.sess.host.Network().Notify(notifiee)
	defer l.sess.host.Network().StopNotify(notifiee)
	l.changed()

	var reconnectSince time.Time
	for l.ctx.Err() == nil {
		ok := l.establish()
		if l.ctx.Err() != nil {
			return
		}
		if ok {
			l.onConnected()
			connectedAt := time.Now()
			l.holdConnection()
			if l.ctx.Err() != nil {
				return
			}
			l.trace(mpConstant.TraceDisconnected, false, connectedAt, "", "", "")
			l.room.local.SetAvailable(false)
			reconnectSince = time.Now()
			l.setState(func(state *mpAPI.LinkState) {
				*state = mpAPI.LinkState{State: mpConstant.LinkReconnecting}
			})
			continue
		}

		if l.current().State == mpConstant.LinkReconnecting && time.Since(reconnectSince) < mpConstant.ReconnectGiveUp {
			l.waitRetry(time.Second)
			continue
		}
		l.fail()
		// failed：等待手动重试或房主新地址
		select {
		case <-l.ctx.Done():
			return
		case <-l.wake:
		}
		reconnectSince = time.Now()
		l.setState(func(linkState *mpAPI.LinkState) {
			next := mpConstant.LinkConnecting
			if l.everConnected {
				next = mpConstant.LinkReconnecting
			}
			*linkState = mpAPI.LinkState{State: next}
		})
	}
}

// 职责：控制重连间隔；使用：自动重试等待；边界：上下文取消或显式唤醒均立即返回。
func (l *memberLink) waitRetry(delay time.Duration) {
	select {
	case <-l.ctx.Done():
	case <-l.wake:
	case <-time.After(delay):
	}
}

// onConnected 连通后设置实际路径并开放本地端口；职责：投影可用游戏链路；使用：状态机；边界：仅协商电路不调用。
func (l *memberLink) onConnected() {
	l.c.clearRelayAdmission(l.sess, l.roomID)
	l.pingSucceeded()
	conn := p2p.BestConn(l.sess.host, l.hostID, l.sess.host.RelayFallback())
	l.mu.Lock()
	hostNet := l.endpoint.Net
	l.everConnected = true
	l.mu.Unlock()
	path, family := mpConstant.PathDirect, ""
	if conn != nil {
		path, family = link.PathOf(conn, hostNet)
	}
	l.room.local.SetAvailable(true)
	l.setState(func(state *mpAPI.LinkState) {
		errorCode := 0
		if l.targetRefused {
			errorCode = mpConstant.LinkErrTargetRefused
		}
		*state = mpAPI.LinkState{State: mpConstant.LinkConnected, Path: path, IPFamily: family, Error: errorCode}
	})
	l.trace(mpConstant.TraceConnected, true, time.Time{}, l.remoteAddr(), "", "path="+path+" ipFamily="+family)
	l.measureRTT()
}

// 职责：提取当前对端地址；使用：成功追踪；边界：无连接时返回空字符串。
func (l *memberLink) remoteAddr() string {
	conns := l.sess.host.Network().ConnsToPeer(l.hostID)
	if len(conns) == 0 {
		return ""
	}
	return conns[0].RemoteMultiaddr().String()
}

// 职责：归类链路失败并关闭游戏流入口；使用：拨号失败且自动重试终止；边界：不持成员锁获取控制器锁。
func (l *memberLink) fail() {
	l.c.mu.Lock()
	selfReport := l.sess.report
	l.c.mu.Unlock()
	l.mu.Lock()
	input := link.ClassifyInput{DialErr: l.lastDialErr, TargetRefused: l.targetRefused, SelfAddrs: selfReport.Addrs,
		SelfNet: selfReport.Net, SelfObserved: selfReport.Observed, SelfUPnP: selfReport.UPnPAddrs,
		HostAddrs: l.endpoint.Addrs, HostNet: l.endpoint.Net}
	l.mu.Unlock()
	code := link.Classify(input)
	l.room.local.SetAvailable(false)
	l.setState(func(state *mpAPI.LinkState) {
		*state = mpAPI.LinkState{State: mpConstant.LinkFailed, Error: code}
	})
	l.mu.Lock()
	detail := l.detail
	l.mu.Unlock()
	l.trace(mpConstant.TraceFailed, false, time.Time{}, "", detail, "error="+strconv.Itoa(code))
}
