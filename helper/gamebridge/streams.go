package gamebridge

// 文件职责：维护按需读取的任意反射流。使用：仅由 ReadStream 显式申请和释放。边界：目录更新、进档切换和取消均不能触发自动订流或业务补读。

import (
	"context"
	"encoding/json"
	"errors"
)

// subscription 职责：记录一次按需流的身份；使用：匹配首帧和推送；边界：只交付一个有效样本，不复用标识。
type subscription struct {
	id, session string              // 本机订阅号及进档。
	binding     binding             // 冻结的目录契约。
	index       int64               // 丢弃重复或倒序事件。
	once        chan map[string]any // 首个可用样本。
}

// reconcileLocked 职责：目录换代使旧视图失效；使用：刷新成功后释放按需订阅；边界：调用方只能按新契约重新申请。
func (m *Manager) reconcileLocked() {
	for id := range m.streams {
		delete(m.streams, id)
		m.cancelStreams = append(m.cancelStreams, id)
	}
}

// cancelSubscriptions 职责：异步通知 Mod 释放旧流；使用：维护协程；边界：网络发送不占业务锁，失去确认时关闭本连接回收资源。
func (m *Manager) cancelSubscriptions(ctx context.Context, w *wire) {
	m.mu.Lock()
	cancel := m.cancelStreams
	m.cancelStreams = nil
	m.mu.Unlock()
	for _, id := range cancel {
		if ctx.Err() != nil {
			return
		}
		if _, err := w.request(ctx, 4, map[string]any{"subscriptionId": id}, nil); err != nil {
			// 无法证明旧流已释放，主动断开使插件回收连接级订阅。
			_ = w.conn.Close()
			return
		}
	}
}

// subscriptionGuard 职责：写出前复核预留订阅；使用：取得连接写权后调用；边界：只锁定身份核验，失效样本由接收端过滤。
func (m *Manager) subscriptionGuard(w *wire, sub *subscription) sendGuard {
	return func(send func() error) error {
		m.mu.RLock()
		valid := m.ready && !m.stale && m.connection == w && m.streams[sub.id] == sub && m.snapshot.Session.SessionID == sub.session
		m.mu.RUnlock()
		if !valid {
			return errors.New("订阅已失效")
		}
		return send()
	}
}

// sampleLocked 职责：校验首帧、推送和终止通知；使用：根据订阅号选择唯一处理函数；边界：不会把过期流上的敌情或库存带入新档。
func (m *Manager) sampleLocked(p wirePacket, data map[string]any) error {
	id, _ := data["subscriptionId"].(string)
	if p.MsgType == "ack" && id != p.streamID {
		return errors.New("游戏桥订阅应答标识不匹配")
	}
	sub := m.streams[id]
	if sub == nil || p.Opcode != sub.binding.opcode || sub.session != m.snapshot.Session.SessionID {
		return nil
	}
	value, _ := data["initial"].(map[string]any)
	if p.MsgType == "push" {
		if data["sessionId"] != sub.session {
			return nil
		}
		number, _ := data["index"].(json.Number)
		index, err := number.Int64()
		if err != nil || index <= sub.index {
			return nil
		}
		sub.index = index
		if data["error"] != nil {
			delete(m.streams, id)
			close(sub.once)
			return nil
		}
		value, _ = data["value"].(map[string]any)
	}
	if value != nil {
		select {
		case sub.once <- value:
		default:
		}
	}
	return nil
}
