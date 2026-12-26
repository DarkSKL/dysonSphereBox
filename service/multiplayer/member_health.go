package multiplayer

// 文件职责：在已连接期间更新数据路径、测量往返延迟并识别失效链路。
// 使用：成员状态机连通后运行，收到连接变化或定时通知后重新确认路径。
// 边界：延迟探测不触发拨号，保留近期仍有中继下行的连接，取消不累计失败。

import (
	"context"
	"errors"
	"fmt"
	"time"

	loggingConstant "DysonSphereBox/constant/logging"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/p2p/protocol/ping"
)

// 职责：维持连通期间的监测；使用：每次连接成功后；边界：取消或失去可用路径后返回，重连由状态机负责。
func (l *memberLink) holdConnection() {
	ticker := time.NewTicker(mpConstant.RTTReportInterval)
	defer ticker.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-l.disconnected:
			if p2p.BestConn(l.sess.host, l.hostID, l.sess.host.RelayFallback()) == nil {
				return
			}
		case <-l.connections:
			l.refreshPath()
		case <-l.wake:
			l.refreshPath()
		case <-ticker.C:
			if p2p.BestConn(l.sess.host, l.hostID, l.sess.host.RelayFallback()) == nil {
				return
			}
			l.refreshPath()
			l.measureRTT()
		}
	}
}

// measureRTT 用 libp2p ping 测 RTT；职责：上报延迟、记录探测失败原因；使用：链路连通期间；边界：离房取消不算探测失败。
func (l *memberLink) measureRTT() {
	pingCtx := network.WithNoDial(l.ctx, "rtt")
	if l.sess.host.RelayFallback() {
		pingCtx = network.WithAllowLimitedConn(pingCtx, "relay-rtt")
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(pingCtx, mpConstant.RTTProbeTimeout)
	defer cancel()
	result, ok := <-ping.Ping(ctx, l.sess.host, l.hostID)
	if l.ctx.Err() != nil {
		return
	}
	if !ok || result.Error != nil {
		reason := "probe_ended"
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(result.Error, context.DeadlineExceeded):
			reason = "timeout"
		case errors.Is(result.Error, network.ErrResourceLimitExceeded):
			reason = "resource_limit"
		case errors.Is(result.Error, network.ErrNoConn):
			reason = "no_connection"
		case errors.Is(result.Error, network.ErrReset):
			reason = "stream_reset"
		case result.Error != nil:
			reason = fmt.Sprintf("%T", result.Error)
		}
		l.pingFailed(started, reason)
		return
	}
	l.pingSucceeded()
	l.mu.Lock()
	l.state.RTTMs = result.RTT.Milliseconds()
	l.mu.Unlock()
	l.reportMu.Lock()
	due := time.Since(l.lastRTTAt) >= mpConstant.RTTReportInterval
	if due {
		l.lastRTTAt = time.Now()
	}
	l.reportMu.Unlock()
	if due {
		l.report(true)
	}
	l.c.emit()
}

// pingSucceeded 清零连续 RTT 失败计数。
// 职责：路径恢复后不沿用旧失败；使用：探测成功或重建完成；边界：只改计数。
func (l *memberLink) pingSucceeded() {
	l.mu.Lock()
	l.pingFails = 0
	l.mu.Unlock()
}

// pingFailed 记录一次 RTT 失败；职责：区分没有应答与游戏数据仍能到达；使用：measureRTT 失败分支；边界：只检查到房主的连接。
// 逻辑流：累计失败 => 检查最近一轮探测周期内的中继下行 => 有数据则保留，否则关闭连接让状态机重连。
func (l *memberLink) pingFailed(started time.Time, reason string) {
	l.mu.Lock()
	l.pingFails++
	fails := l.pingFails
	if fails >= mpConstant.RTTFailureThreshold {
		l.pingFails = 0
	}
	l.mu.Unlock()
	if fails < mpConstant.RTTFailureThreshold || l.ctx.Err() != nil {
		return
	}
	conns := l.sess.host.Network().ConnsToPeer(l.hostID)
	if len(conns) == 0 {
		return
	}
	data := map[string]interface{}{"roomId": l.roomID, "peerUserId": l.hostUserID, "connections": len(conns),
		"probeFailures": fails, "lastProbeReason": reason, "lastProbeMs": link.DurationMs(started)}
	if l.sess.host.RelayFallback() {
		// 按实际承载游戏流的连接判断，避免关闭所有连接时误断仍在传输的中继。
		since := started.Add(-mpConstant.RTTReportInterval)
		for _, conn := range conns {
			if !conn.IsClosed() && l.room.local.HasRecentRelayTCPReceive(conn.ID(), since) {
				go link.RecordState(loggingConstant.Info, "link.probe_deferred", "延迟探测失败，保留联机连接", "中继仍在向游戏交付数据，推迟重连", data)
				return
			}
		}
	}
	go link.RecordState(loggingConstant.Warn, "link.stale", "成员链路数据不通，主动重建", "连续延迟探测失败，未发现活跃的中继下行，关闭到房主的连接", data)
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// refreshPath 投影原生多连接变化。职责：优先直接路径；使用：通知和轮询；边界：不重置已有游戏 stream。
func (l *memberLink) refreshPath() {
	conn := p2p.BestConn(l.sess.host, l.hostID, l.sess.host.RelayFallback())
	if conn == nil {
		return
	}
	l.mu.Lock()
	path, family := link.PathOf(conn, l.endpoint.Net)
	changed := path != l.state.Path || family != l.state.IPFamily
	l.state.Path, l.state.IPFamily = path, family
	l.mu.Unlock()
	if changed {
		l.changed()
	}
}
