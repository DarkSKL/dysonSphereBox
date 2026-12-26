package multiplayer

// 文件职责：管理一次联机控制链路的资源和会话握手。
// 使用：连接循环调用 runSession，成功后启动地址观测并等待控制链路结束。
// 边界：不改写凭据和协议，网络回调在初始化屏障后处理，关闭顺序与原会话保持一致。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	mpAPI "DysonSphereBox/apiDefinition/multiplayer"
	loggingConstant "DysonSphereBox/constant/logging"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"
	"DysonSphereBox/helper/multiplayer/socket"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/holepunch"
)

// session 是一次控制链路会话。
// 职责：持有 socket、临时密钥 host 与会话信息；使用：事件处理以指针比较判断是否仍是当前会话；边界：断开后整体丢弃。
type session struct {
	conn *socket.Conn
	host *p2p.Host
	info mpAPI.SessionOpenReply
	port int
	stop chan struct{}
	// initialized 职责：阻止打开会话回复覆盖紧接着到达的策略；使用：事件分发等待初始化；边界：失败时由 stop 解除等待。
	initialized chan struct{}
	// firstReport 在第一次地址上报成功后关闭，供建房等待。
	firstReport chan struct{}
	reportOnce  sync.Once
	terminate   int
	// relayAdmissionEnabled 仅保存本会话协商完成的结果。
	relayAdmissionEnabled bool
	report                p2p.Report
	observed              []p2p.Observation
	// autoNATReachability 职责：官方 AutoNAT 入站判断；使用：地址上报和本地诊断；边界：初始 unknown，事件只影响诊断，不筛除 observed 候选。
	autoNATReachability string
	// observeResults 职责：最近一次观测的逐节点结果；使用：投影中拿不到 observed 地址的原因；边界：每次重新观测整体替换。
	observeResults []p2p.ObserverResult
	// tracer 职责：本会话的 link.trace 上报器；使用：各 stage；边界：socket 建立后创建、endSession 关闭；nil 时上报为空操作。
	tracer *link.Tracer
	// relayLog 职责：中继预约最近一次记录的签名；使用：避免续约成功或同一失败重复写日志；边界：由控制器锁保护。
	relayLog map[string]string
}

// 职责：建立控制链路并等待本次会话结束；使用：重连循环依次读取上线标记、原因码和永久失败标记。
// 边界：新建监听前检查地址，拨号时重新获取原子凭据快照；临时身份冲突最多尝试三轮。
// 逻辑流：预检目标 => 创建监听和控制连接 => 登记会话 => 协商能力 => 等待断开并释放。
func (c *controller) runSession(stop chan struct{}) (bool, int, bool) {
	if _, _, err := c.resolveDialTarget(); err != nil {
		c.setConnectionMessage(stop, "联机服务器地址无效："+err.Error())
		return false, mpConstant.CodeNotConnected, true
	}
	for attempt := 0; attempt < 3; attempt++ {
		h, port, err := c.startHost()
		if err != nil {
			c.setConnectionMessage(stop, "启动本机联机监听失败："+err.Error())
			return false, mpConstant.CodeNotConnected, false
		}
		select {
		case <-stop:
			_ = h.Close()
			return false, 0, true
		default:
		}
		url, token, err := c.resolveDialTarget()
		if err != nil {
			_ = h.Close()
			c.setConnectionMessage(stop, "联机服务器地址无效："+err.Error())
			return false, mpConstant.CodeNotConnected, true
		}
		sess := &session{host: h, port: port, stop: make(chan struct{}), initialized: make(chan struct{}), firstReport: make(chan struct{}), autoNATReachability: "unknown"}
		conn, err := socket.Dial(context.Background(), socket.Config{URL: url, Token: token},
			func(frame *mpAPI.ActiveFrame) (int, string) { return c.handleEvent(sess, frame) })
		if err != nil {
			_ = h.Close()
			var handshake *socket.HandshakeError
			if errors.As(err, &handshake) {
				code, message := socket.HandshakeFailure(handshake)
				c.setConnectionMessage(stop, message)
				return false, code, handshake.Permanent()
			}
			c.setConnectionMessage(stop, "连接联机服务器失败："+err.Error())
			return false, mpConstant.CodeNotConnected, false
		}
		sess.conn = conn
		sess.tracer = link.NewTracer(conn)
		// gater 回调在 libp2p 握手路径中，换算 userId 需要控制器锁，另起 goroutine
		h.Gater.SetOnReject(func(id peer.ID, remoteAddr string) { go c.traceGaterReject(sess, id, remoteAddr) })
		c.mu.Lock()
		select {
		case <-stop:
			c.mu.Unlock()
			sess.tracer.Close()
			conn.Close()
			_ = h.Close()
			return false, 0, false
		default:
		}
		c.sess = sess
		c.mu.Unlock()

		open := mpAPI.SessionOpenRequest{
			ProtocolVersion: mpConstant.ProtocolVersion, ClientVersion: c.opts.clientVersion, PeerID: h.ID().String(),
			ManagementEvents: true, RelayAdmissionEvents: true,
		}
		reply, err := conn.Request(context.Background(), mpConstant.OpSessionOpen, open)
		if err == nil && reply.Code == mpConstant.CodePeerIDInUse {
			c.endSession(sess)
			continue
		}
		if err != nil || reply.Code != 0 {
			code, message := socket.OpenFailure(reply, err)
			c.setConnectionMessage(stop, message)
			c.endSession(sess)
			permanent := code == mpConstant.CodeProtocolVersion || code == mpConstant.CodeClientTooOld || code == mpConstant.CodeAdmissionPaused
			return false, code, permanent
		}
		c.activateSession(sess, open, reply)
		code, permanent := c.waitSession(sess, stop)
		return true, code, permanent
	}
	return false, mpConstant.CodePeerIDInUse, false
}

// 职责：依次提交握手结果、数据面能力与在线状态；使用：会话打开成功后由控制循环执行。
// 边界：协商取请求和回复的交集，初始化完成前不放行排队事件，中继策略错误只影响本次中继。
func (c *controller) activateSession(sess *session, open mpAPI.SessionOpenRequest, reply *mpAPI.ReplyFrame) {
	h := sess.host
	c.mu.Lock()
	_ = json.Unmarshal(reply.Data, &sess.info)
	sess.relayAdmissionEnabled = open.RelayAdmissionEvents && sess.info.Capabilities.RelayAdmissionEvents
	c.relayAdmission = nil
	c.notice = nil
	if sess.info.Policy != nil && sess.info.Policy.MaxMembers > 0 {
		sess.info.Limits.MaxMembers = sess.info.Policy.MaxMembers
	}
	c.mu.Unlock()
	// 官方 AutoNAT 回拨使用独立临时 PeerID；准入仅限 observer
	// 入口与服务端明确配置的公网出口，不授予游戏协议权限。
	h.Gater.SetAutoNATSources(p2p.AutoNATSources(context.Background(), sess.info.Observers, sess.info.AutoNATEgressIPs))
	if err := h.ConfigureRelay(sess.info.Capabilities, sess.info.Relays, func(state p2p.RelayState, duration time.Duration) {
		sess.tracer.Trace(mpAPI.LinkTraceRequest{Stage: mpConstant.TraceRelayReserve, OK: state.ExpiresAtMs > time.Now().UnixMilli(),
			DurationMs: duration.Milliseconds(), Error: state.Error, Detail: fmt.Sprintf("relay=%s expires=%d duration=%ds data=%d", state.PeerID, state.ExpiresAtMs, state.LimitDurationSeconds, state.LimitDataBytes)})
		c.logRelayReserve(sess, state, duration)
	}); err != nil {
		sess.tracer.Trace(mpAPI.LinkTraceRequest{Stage: mpConstant.TraceRelayReserve, Error: err.Error()})
		go link.RecordState(loggingConstant.Warn, "relay.policy", "中继策略应用失败", "session.open 下发的入口无法应用，本会话不使用中继",
			map[string]interface{}{"error": link.ErrText(err)})
	}
	h.SetDCUtRTracer(func(evt *holepunch.Event) { go c.traceDCUtR(sess, evt) })
	h.RunReservations()

	c.mu.Lock()
	c.connState, c.lastErr, c.lastMessage = mpConstant.ConnOnline, 0, ""
	close(sess.initialized)
	c.mu.Unlock()
	go link.RecordState(loggingConstant.Info, "session.online", "联机会话已建立", "session.open 成功，控制链路在线",
		map[string]interface{}{
			"sessionId": sess.info.SessionID, "peerId": h.ID().String(), "listenPort": sess.port,
			"nativeDcutr": sess.info.Capabilities.NativeDCUtR, "relayV2": sess.info.Capabilities.RelayV2,
			"relayFallback": sess.info.Capabilities.RelayFallback, "relays": sess.info.Relays,
		})
	c.emit()
	go c.addrLoop(sess)
}

// 职责：等待控制链路结束并确定重连策略；使用：仅在已上线会话中调用；边界：先清理再读取终止原因，维护停服仍允许重连。
func (c *controller) waitSession(sess *session, stop chan struct{}) (int, bool) {
	conn := sess.conn
	openedAt := time.Now()
	select {
	case <-conn.Done():
	case <-stop:
		conn.Close()
	}
	connectionErr := conn.Err()
	c.endSession(sess)
	c.mu.Lock()
	reason := sess.terminate
	c.mu.Unlock()
	level := loggingConstant.Warn
	if reason == 0 {
		level = loggingConstant.Info
	}
	detail := link.ErrText(connectionErr)
	go link.RecordState(level, "session.closed", "联机会话已断开", "控制链路读循环结束或被服务端断开",
		map[string]interface{}{
			"sessionId": sess.info.SessionID, "reason": reason, "permanent": reason != 0,
			"error": detail, "onlineMs": link.DurationMs(openedAt),
		})
	if reason != 0 {
		return reason, reason != mpConstant.ReasonMaintenance
	}
	select {
	case <-stop:
		return 0, false
	default:
	}
	message := "控制链路已断开"
	if connectionErr != nil {
		message += "：" + connectionErr.Error()
	}
	c.setConnectionMessage(stop, message)
	return mpConstant.CodeDisconnected, false
}

// 职责：拆除指定会话；使用：握手失败或在线连接结束；边界：只清理当前会话，先解锁再关闭运行期资源。
func (c *controller) endSession(sess *session) {
	c.mu.Lock()
	if c.sess != sess {
		c.mu.Unlock()
		return
	}
	c.sess = nil
	c.relayAdmission = nil
	// 新 socket 必未订阅（消息定义：socket 断开即取消订阅），复位后由前端在重连后对齐，避免重连多发一帧。
	c.lobby.Watching = false
	room := c.room
	c.room = nil
	c.mu.Unlock()
	close(sess.stop)
	sess.tracer.Close()
	sess.conn.Close()
	room.teardown(sess)
	_ = sess.host.Close()
	c.emit()
}
