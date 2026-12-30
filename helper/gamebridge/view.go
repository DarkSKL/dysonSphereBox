package gamebridge

// 文件职责：为一次调用冻结连接、目录、会话和控制代次。
// 使用：所有业务入口共享此视图。边界：常驻桥未就绪时禁止另起监听器。

import (
	"context"
	"errors"
	"fmt"
)

// bridgeView 职责：绑定本次操作的协议前提；使用：读、预演、执行和兼容调用；边界：只保存不可变目录和按值复制的状态。
type bridgeView struct {
	manager           *Manager
	wire              *wire
	directory         *directory
	session           SessionState
	epoch             uint64
	sessionGeneration uint64
}

// view 职责：取得当前可用连接；使用：长连接直通 API；边界：断线或刷新时立即失败，不隐式等待下一进档。
func (m *Manager) view() (bridgeView, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.viewLocked()
}

// viewLocked 职责：在同一锁内获取完整身份；使用：直通及兼容入口；边界：未连接时优先报告端点冲突原因。
func (m *Manager) viewLocked() (bridgeView, error) {
	if !m.ready || m.stale || m.directory == nil || m.connection == nil {
		if m.snapshot.LastError != "" {
			return bridgeView{}, errors.New(m.snapshot.LastError)
		}
		return bridgeView{}, fmt.Errorf("游戏桥未就绪（%s）", m.snapshot.State)
	}
	return bridgeView{manager: m, wire: m.connection, directory: m.directory, session: m.snapshot.Session, epoch: m.snapshot.ControlEpoch, sessionGeneration: m.sessionGeneration}, nil
}

// validLocked 职责：防止跨连接和跨进档使用已解析编号；使用：发包前和只读回包后；边界：调用方必须持锁。
func (v bridgeView) validLocked() bool {
	m := v.manager
	return m.ready && !m.stale && v.wire == m.connection && v.directory == m.directory &&
		v.directory.catalog.generation == v.wire.changes.Load() && v.sessionGeneration == m.sessionGeneration && v.session.SessionID == m.snapshot.Session.SessionID
}

// guard 职责：发送前核对当前连接与契约；使用：普通查询及预演；边界：网络写之前释放读锁，回包后另行核对。
func (v bridgeView) guard(send func() error) error {
	m := v.manager
	m.mu.RLock()
	valid := v.validLocked()
	m.mu.RUnlock()
	if !valid {
		return errors.New("游戏桥连接、目录或进档已变化")
	}
	return send()
}

// Discover 职责：等待常驻连接完成协商并读取当前目录；使用：前端兼容 ListTools；边界：未启动时拒绝临时监听。
func (m *Manager) Discover(ctx context.Context) (Catalog, error) {
	r := m.run.Load()
	if r == nil {
		return Catalog{}, errors.New("游戏桥尚未启动")
	}
	v, err := m.waitView(ctx, r)
	if err != nil {
		return Catalog{}, err
	}
	return v.directory.catalog.clone(), nil
}

// waitView 职责：在指定生命周期内等待握手或热更新；使用：兼容原服务的有限等待；边界：离线、冲突和停止时立即结束。
func (m *Manager) waitView(ctx context.Context, r *managerRun) (bridgeView, error) {
	for {
		if err := ctx.Err(); err != nil {
			return bridgeView{}, err
		}
		if r.ctx.Err() != nil {
			return bridgeView{}, errors.New("游戏桥已停止")
		}
		m.mu.RLock()
		v, err := m.viewLocked()
		wait := m.snapshot.State == BridgeWaiting || m.stale || m.snapshot.UpdatedAt == 0
		changed := m.changed
		m.mu.RUnlock()
		if err == nil {
			return v, nil
		}
		if !wait {
			return bridgeView{}, err
		}
		select {
		case <-ctx.Done():
			return bridgeView{}, ctx.Err()
		case <-r.ctx.Done():
			return bridgeView{}, errors.New("游戏桥已停止")
		case <-changed:
		}
	}
}
