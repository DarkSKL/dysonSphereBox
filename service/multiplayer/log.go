package multiplayer

// 文件职责：在联机状态发生变化时决定日志级别和记录时机。
// 使用：成员链路通知与中继预约回调在这里检查上次签名。
// 边界：只在锁内比较和更新签名，日志组装及写入交给联机辅助层。

import (
	"strconv"
	"time"

	loggingConstant "DysonSphereBox/constant/logging"
	mpConstant "DysonSphereBox/constant/multiplayer"
	"DysonSphereBox/helper/multiplayer/link"
	"DysonSphereBox/helper/multiplayer/p2p"
)

// logRelayReserve 记录中继预约结果的变化。
// 职责：把预约限额和错误写入本地日志；使用：ConfigureRelay 回调；边界：相同结果只记一次，成功续约不重复刷屏。
func (c *controller) logRelayReserve(sess *session, state p2p.RelayState, duration time.Duration) {
	ok := state.ExpiresAtMs > time.Now().UnixMilli()
	signature := "ok"
	if !ok {
		signature = "error:" + state.Error
	}
	c.mu.Lock()
	if c.sess != sess {
		c.mu.Unlock()
		return
	}
	if sess.relayLog == nil {
		sess.relayLog = map[string]string{}
	}
	previous, seen := sess.relayLog[state.PeerID]
	sess.relayLog[state.PeerID] = signature
	c.mu.Unlock()
	if seen && previous == signature {
		return
	}
	level := loggingConstant.Info
	if !ok {
		level = loggingConstant.Warn
	}
	link.RecordState(level, "relay.reserve", "中继预约结果", "原生 Circuit Relay v2 预约成功、续约或失败",
		map[string]interface{}{
			"relayPeerId": state.PeerID, "expiresAtMs": state.ExpiresAtMs,
			"limitDurationSeconds": state.LimitDurationSeconds, "limitDataBytes": state.LimitDataBytes,
			"error": state.Error, "durationMs": duration.Milliseconds(),
		})
}

// logState 在链路状态变化时写一条本地日志。
// 职责：补齐掉线复盘所需的 state/path/error 轨迹；使用：changed；边界：同一签名只记一次，避免 RTT 刷新刷屏。
func (l *memberLink) logState() {
	l.mu.Lock()
	signature := l.state.State + "|" + l.state.Path + "|" + strconv.Itoa(l.state.Error)
	if signature == l.logged {
		l.mu.Unlock()
		return
	}
	l.logged = signature
	state, path, code := l.state.State, l.state.Path, l.state.Error
	roomID, hostUser := l.roomID, l.hostUserID
	l.mu.Unlock()
	level := loggingConstant.Info
	if state == mpConstant.LinkReconnecting || state == mpConstant.LinkFailed {
		level = loggingConstant.Warn
	}
	go link.RecordState(level, "link.state", "成员链路状态变化", "成员到房主的数据链路状态机推进",
		map[string]interface{}{"roomId": roomID, "peerUserId": hostUser, "state": state, "path": path, "error": code})
}
