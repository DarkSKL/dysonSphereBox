package gamebridge

// 文件职责：为按需调用的反射流读取一次样本。
// 使用：插件按当前契约请求首帧或下一条离散事件。边界：复用常驻连接，完成或取消即交给维护协程退订。

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNoEvent 仅表示已成功订阅后等待本地时限内没有样本，不包括建立订阅失败。
var ErrNoEvent = errors.New("等待到期，未收到新事件；不能据此判断当前状态")

// ReadStream 职责：为当前进档绑定独立的一次性订阅；使用：模型读取内置或第三方原生流；边界：不复用全局订阅标识，不额外轮询。
// 逻辑流：复核契约并预留回调，发送订阅，接收首帧或下一事件，最后撤销仍属本连接的订阅。
func (m *Manager) ReadStream(ctx context.Context, expected Capability, args map[string]any) (map[string]any, error) {
	v, err := m.view()
	if err != nil {
		return nil, err
	}
	b, err := v.directory.lookup(expected.Name, "stream")
	if err != nil || !b.capability.SameContract(expected) || v.session.SessionID == "" {
		return nil, errors.New("流契约或游戏会话未就绪")
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	sample := make(chan map[string]any, 1)
	m.mu.Lock()
	if !v.validLocked() {
		m.mu.Unlock()
		return nil, errors.New("进档已变化")
	}
	m.nextStream++
	id := fmt.Sprintf("dsbox-read-%d", m.nextStream)
	sub := &subscription{id: id, session: v.session.SessionID, binding: b, once: sample}
	m.streams[id] = sub
	changed := m.changed
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.streams[id] == sub {
			delete(m.streams, id)
			m.cancelStreams = append(m.cancelStreams, id)
			m.scheduleLocked()
		}
		m.mu.Unlock()
	}()
	if args == nil {
		args = map[string]any{}
	}
	if _, err = v.wire.request(ctx, b.opcode, map[string]any{"sessionId": sub.session, "subscriptionId": id, "args": args}, m.subscriptionGuard(v.wire, sub)); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil {
			return nil, ErrNoEvent
		}
		return nil, ctx.Err()
	case <-v.wire.done:
		return nil, v.wire.readErr
	case <-changed:
		return nil, errors.New("流所属连接或进档已变化")
	case value := <-sample:
		m.mu.RLock()
		valid := v.validLocked() && m.streams[id] == sub
		m.mu.RUnlock()
		if value == nil || !valid {
			return nil, errors.New("流已终止或进档发生变化")
		}
		return value, nil
	}
}
