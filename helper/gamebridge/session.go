package gamebridge

// 文件职责：托管一次连接，按协议顺序处理事件、进档迁移和现场读数。
// 使用：读协程处理会话、目录和回执推送，查询与流回调共享读数更新。边界：持锁期间只更新内存，订阅维护由后台协程执行。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"

	"github.com/gorilla/websocket"
)

// serve 职责：托管单一连接和维护工作；使用：watch 在反连后调用；边界：所有连接私有数据在退出时一起失效。
func (m *Manager) serve(ctx context.Context, conn *websocket.Conn) error {
	w := newWire(conn, m.receive)
	m.mu.Lock()
	m.connection = w
	m.streams = make(map[string]*subscription)
	m.stale = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		s := m.snapshot
		if m.ready {
			m.snapshot.ControlEpoch++
			m.emitLocked(Disconnected, "", nil)
		}
		m.snapshot = BridgeSnapshot{ProcessStatus: s.ProcessStatus, State: BridgeWaiting, ControlEpoch: m.snapshot.ControlEpoch}
		m.connection, m.directory = nil, nil
		m.minRevision = 0
		m.ready, m.stale, m.knownSession = false, false, false
		m.pendingTelemetry = nil
		m.streams, m.cancelStreams = nil, nil
		m.signalLocked()
		m.touchLocked()
	}()
	return w.run(ctx, func() error {
		m.mu.Lock()
		m.snapshot.TelemetrySupported = w.telemetry
		m.mu.Unlock()
		if err := m.refreshCatalog(ctx, w); err != nil {
			return err
		}
		// Bridge 仅推送会话变化，首帧必须主动读取一次，ACK 在读协程内按线序更新状态。
		if _, err := w.request(ctx, 3, map[string]any{}, nil); err != nil {
			return err
		}
		m.mu.Lock()
		for m.stale {
			m.mu.Unlock()
			if err := m.refreshCatalog(ctx, w); err != nil {
				return err
			}
			m.mu.Lock()
		}
		m.ready = true
		m.snapshot.LastError = ""
		m.snapshot.CatalogRevision = m.directory.catalog.Revision
		m.snapshot.CapabilityCount = len(m.directory.capabilities)
		m.updatePhaseLocked()
		m.signalLocked()
		m.touchLocked()
		m.emitLocked(CatalogChanged, "", nil)
		m.scheduleLocked()
		m.mu.Unlock()
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-w.done:
				return w.readErr
			case <-m.work:
				m.mu.RLock()
				stale := m.stale
				m.mu.RUnlock()
				if stale {
					if err := m.refreshCatalog(ctx, w); err != nil {
						return fmt.Errorf("游戏桥目录刷新失败：%w", err)
					}
				}
				m.cancelSubscriptions(ctx, w)
			}
		}
	})
}

// receive 职责：严格按线序处理初始样本、会话和离散推送；使用：仅由 wire.readLoop 调用；边界：绝不阻塞等待本连接的下一条 ACK。
func (m *Manager) receive(w *wire, p wirePacket) error {
	if p.MsgType == "push" && p.Opcode == 9 {
		if !w.telemetry {
			return nil
		}
		frame, ok := decodeTelemetry(p.Data)
		if !ok {
			return nil
		}
		m.mu.Lock()
		if w == m.connection {
			m.applyTelemetryLocked(frame)
		}
		m.mu.Unlock()
		return nil
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(p.Data))
	if p.Opcode == 8 || p.Opcode >= 2000 {
		decoder.UseNumber()
	}
	if err := decoder.Decode(&data); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if w != m.connection {
		return errors.New("游戏桥连接已更换")
	}
	switch {
	case p.MsgType == "push" && p.Opcode == 6:
		if rev, ok := data["revision"].(float64); ok && int64(rev) > m.minRevision {
			m.minRevision = int64(rev)
		}
		if !m.stale {
			m.snapshot.ControlEpoch++
		}
		m.stale = true
		m.scheduleLocked()
		m.touchLocked()
	case p.MsgType == "push" && p.Opcode == 7 || p.MsgType == "ack" && p.Opcode == 3:
		current, err := decodeWorldSession(data)
		if err != nil {
			return err
		}
		m.applySessionLocked(current, data)
		if !m.knownSession {
			m.knownSession = true
			for _, f := range m.pendingTelemetry {
				m.applyTelemetryLocked(f)
			}
			m.pendingTelemetry = nil
		}
	case p.MsgType == "push" && p.Opcode == 8:
		session, _ := data["sessionId"].(string)
		operation, _ := data["operationId"].(string)
		if _, err := verifyReceipt(data, nil, session, operation); ValidActionIdentity(session, operation) && err == nil {
			m.emitLocked(ActionCompleted, "", data)
		}
	case p.Opcode >= 2000:
		return m.sampleLocked(p, data)
	}
	return nil
}

// updatePhaseLocked 职责：区分握手就绪和有效进档；使用：安装目录并收到会话后；边界：菜单与加载态不能触发订阅。
func (m *Manager) updatePhaseLocked() {
	m.snapshot.State = ConnectedMenu
	session := m.snapshot.Session
	if session.SessionID != "" && (session.Phase == "running" || session.Phase == "paused") {
		m.snapshot.State = ConnectedIngame
	}
}

// applySessionLocked 职责：核对进档、时钟和位置；使用：opcode 3、7 共用；边界：读档即清除旧快照，暂停和换星同样使旧动作失效。
// 逻辑流：判定读档或回退，推进控制代次，撤销旧订阅，替换会话，再唤醒异步维护。
func (m *Manager) applySessionLocked(world SessionState, data map[string]any) {
	s := &m.snapshot
	old := s.Session
	next := world
	if reflect.DeepEqual(old, next) {
		return
	}
	before, _ := strconv.ParseInt(old.Tick, 10, 64)
	after, _ := strconv.ParseInt(next.Tick, 10, 64)
	reset := old.SessionID != next.SessionID || after < before || old.SaveRef != next.SaveRef
	moved := !samePlanet(old.PlanetID, next.PlanetID)
	changed := reset || moved || old.Phase != next.Phase || old.Mode != next.Mode
	if changed && (old.SessionID != "" || next.SessionID != "") {
		s.ControlEpoch++
	}
	s.Session = next
	if reset || moved {
		// 进档切换由 Mod 回收订阅；同一标识下的读档回退和换星由客户端显式撤销。
		for id := range m.streams {
			if old.SessionID == next.SessionID {
				m.cancelStreams = append(m.cancelStreams, id)
			}
			delete(m.streams, id)
		}
		s.Summary = nil
		if reset {
			s.Threat = nil
		} // 同进档换星不解除跨星球敌情。
		m.sessionGeneration++
		m.signalLocked()
		if len(m.cancelStreams) > 0 {
			m.scheduleLocked()
		}
	}
	if !m.ready {
		return
	}
	m.updatePhaseLocked()
	if changed {
		m.emitLocked(SessionChanged, "", data)
	}
	m.touchLocked()
}
