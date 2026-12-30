package gamebridge

// 文件职责：维护整个应用唯一的游戏桥端点、连接和六态生命周期。
// 使用：桌面宿主启动 DefaultManager，所有服务共用同一连接。边界：不依赖任何助手、Wails 或数据库。

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// 连接维护周期。职责：限制未连接时的探测及普通状态推送。使用：各自的守护协程。边界：建连后停用探测，抢占事件不受节流影响。
const (
	processCheckInterval = 2500 * time.Millisecond // 无连接时复查本机游戏进程。
	statusInterval       = 200 * time.Millisecond  // 合并普通状态与遥测变更。
)

// managerRun 职责：隔离每次启停的上下文和手动复检请求；使用：Start 与 Stop；边界：旧生命周期不会唤醒新连接。
type managerRun struct {
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	reconnect chan chan struct{}
}

// Manager 职责：持有全局游戏桥状态；使用：通过 DefaultManager 获取；边界：life 串行启停，mu 仅保护内存，不能持锁等待 ACK 或调用外部业务。
type Manager struct {
	life sync.Mutex
	run  atomic.Pointer[managerRun]

	mu            sync.RWMutex
	configuredDir string
	snapshot      BridgeSnapshot
	connection    *wire
	directory     *directory
	ready, stale  bool
	minRevision   int64         // opcode 6 已宣告的最新版本，不接受更老的分页结果。
	changed       chan struct{} // 兼容调用等待目录可用。
	work          chan struct{} // 合并刷新目录和撤销按需订阅。
	streams       map[string]*subscription
	cancelStreams []string
	nextStream    uint64

	sessionGeneration uint64 // 隔离同一 sessionId 下时钟回退前发出的读请求。

	knownSession     bool             // 首个协议会话包之前允许暂存遥测基线。
	pendingTelemetry []telemetryFrame // 握手期间的小型有界缓冲。
	dirty            chan struct{}
	statuses         map[chan BridgeSnapshot]struct{}
	events           map[chan BridgeEvent][]EventType
}

// defaultManager 职责：持有应用唯一的管理器。使用：应用与服务共享。边界：初始化只分配内存，不探测、不监听。
var defaultManager = &Manager{
	snapshot: BridgeSnapshot{State: GameOffline},
	changed:  make(chan struct{}), work: make(chan struct{}, 1), dirty: make(chan struct{}, 1),
	statuses: make(map[chan BridgeSnapshot]struct{}), events: make(map[chan BridgeEvent][]EventType),
}

// DefaultManager 职责：获取应用级常驻桥；使用：应用启停、业务调用与状态查询；边界：不隐式启动。
func DefaultManager() *Manager { return defaultManager }

// SetGameDir 职责：更新探测所用的配置回退目录；使用：配置就绪或手动复检前；边界：不覆盖运行中进程的实际路径。
func (m *Manager) SetGameDir(dir string) {
	m.mu.Lock()
	m.configuredDir = dir
	m.mu.Unlock()
}

// Start 职责：幂等启动进程探测和状态发布；使用：数据库就绪后；边界：同一管理器只运行一套守护协程。
func (m *Manager) Start(parent context.Context) {
	m.life.Lock()
	defer m.life.Unlock()
	if current := m.run.Load(); current != nil {
		select {
		case <-current.done:
		default:
			return
		}
	}
	ctx, cancel := context.WithCancel(parent)
	r := &managerRun{ctx: ctx, cancel: cancel, done: make(chan struct{}), reconnect: make(chan chan struct{})}
	m.run.Store(r)
	go func() {
		defer close(r.done)
		published := make(chan struct{})
		go func() { defer close(published); m.publishStatus(ctx) }()
		m.watch(r)
		cancel()
		<-published
		m.mu.Lock()
		m.snapshot = BridgeSnapshot{State: GameOffline, ControlEpoch: m.snapshot.ControlEpoch, UpdatedAt: time.Now().UnixMilli()}
		m.signalLocked()
		for ch := range m.events {
			close(ch)
			delete(m.events, ch)
		}
		for ch := range m.statuses {
			close(ch)
			delete(m.statuses, ch)
		}
		m.mu.Unlock()
	}()
}

// Stop 职责：幂等释放连接、监听器和订阅；使用：调用方停止提交后、关闭数据库前；边界：等待本次所有内部协程退出。
func (m *Manager) Stop() {
	m.life.Lock()
	defer m.life.Unlock()
	if r := m.run.Load(); r != nil {
		r.cancel()
		<-r.done
	}
}

// Reconnect 职责：立即重查进程并允许自定义插件路径反连；使用：用户主动重连；边界：没有游戏进程或外部端点占用时仍拒绝监听。
func (m *Manager) Reconnect(ctx context.Context) error {
	r := m.run.Load()
	if r == nil {
		return errors.New("游戏桥尚未启动")
	}
	checked := make(chan struct{})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.ctx.Done():
		return errors.New("游戏桥已停止")
	case r.reconnect <- checked:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.ctx.Done():
		return errors.New("游戏桥已停止")
	case <-checked:
		return nil
	}
}

// watch 职责：唯一维护端点所有权；使用：每次启动进入一次；边界：一旦接收 WebSocket 就停用检测定时器，直到断线。
// 逻辑流：检测进程和插件，按需发布或保留端点，等待反连，联机期间只等待连接和控制信号，断开后立即复查。
func (m *Manager) watch(r *managerRun) {
	var detector nativeDetector
	var ep *endpoint
	var manual bool
	var checked chan struct{}
	var lastErr error
	defer func() {
		if ep != nil {
			ep.close()
		}
	}()
	for r.ctx.Err() == nil {
		m.mu.RLock()
		dir := m.configuredDir
		m.mu.RUnlock()
		if checked != nil {
			// 显式复检必须重新查盘，即使离线期间只变更了插件而未更改安装路径。
			detector = nativeDetector{}
		}
		proc, err := detector.detect(r.ctx, dir)
		if r.ctx.Err() != nil {
			return
		}
		if !proc.GameRunning {
			manual = false
		}
		listen := proc.GameRunning && (proc.BridgeInstalled || manual)
		if ep != nil && (!listen || !ep.ownsFile()) {
			ep.close()
			ep = nil
		}
		state := GameOffline
		switch {
		case !proc.GameRunning:
			lastErr = nil
		case !listen:
			state = BridgeMissing
			lastErr = nil
		default:
			if ep == nil {
				ep, err = openEndpoint()
			}
			if ep == nil {
				state = EndpointConflict
			} else {
				state = BridgeWaiting
			}
		}
		if err == nil {
			err = lastErr
		}
		m.setWaiting(proc, state, err)
		if checked != nil {
			close(checked)
			checked = nil
		}
		var incoming <-chan *websocket.Conn
		var failed <-chan error
		if ep != nil {
			incoming, failed = ep.incoming, ep.failed
		}
		timer := time.NewTimer(processCheckInterval)
		select {
		case <-r.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			continue
		case checked = <-r.reconnect:
			manual = true
			lastErr = nil
		case lastErr = <-failed:
			ep.close()
			ep = nil
		case conn := <-incoming:
			timer.Stop()
			ctx, cancel := context.WithCancel(r.ctx)
			done := make(chan error, 1)
			go func() { done <- m.serve(ctx, conn) }()
			select {
			case <-r.ctx.Done():
				cancel()
				<-done
				return
			case checked = <-r.reconnect:
				cancel()
				<-done
				manual = true
				lastErr = nil
			case lastErr = <-done:
			}
			cancel()
			ep.busy.Store(false)
		}
		timer.Stop()
	}
}

// setWaiting 职责：发布未连接阶段的变化；使用：每轮进程探测后；边界：状态和诊断未变不唤醒界面。
func (m *Manager) setWaiting(proc ProcessStatus, state BridgeState, err error) {
	message := ""
	if err != nil {
		message = err.Error()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &m.snapshot
	if s.UpdatedAt != 0 && s.State == state && s.LastError == message && s.GameRunning == proc.GameRunning && s.BridgeInstalled == proc.BridgeInstalled && s.GameDir == proc.GameDir && slices.Equal(s.PIDs, proc.PIDs) {
		return
	}
	proc.PIDs = slices.Clone(proc.PIDs)
	s.ProcessStatus = proc
	s.State, s.LastError = state, message
	m.signalLocked()
	m.touchLocked()
}

// signalLocked 职责：通知兼容调用重查连接；使用：连接可用性变化时；边界：只唤醒当前等待者。
func (m *Manager) signalLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// scheduleLocked 职责：合并维护请求；使用：读协程处理推送时；边界：不在读协程中发起等待 ACK 的调用。
func (m *Manager) scheduleLocked() {
	select {
	case m.work <- struct{}{}:
	default:
	}
}

// refreshCatalog 职责：异步构建并一次替换整份目录；使用：首次握手和 opcode 6；边界：刷新期间旧编号不能用于新调用。
func (m *Manager) refreshCatalog(ctx context.Context, w *wire) error {
	for attempt := 0; attempt < 3; attempt++ {
		catalog, err := fetchCatalog(ctx, w)
		if err != nil {
			return err
		}
		next := indexCatalog(catalog)
		m.mu.Lock()
		if catalog.generation != w.changes.Load() || catalog.Revision < m.minRevision {
			m.mu.Unlock()
			continue
		}
		if m.directory != nil && next.catalog.Revision < m.directory.catalog.Revision {
			m.mu.Unlock()
			return errors.New("游戏桥目录修订号回退")
		}
		m.directory, m.stale = next, false
		if m.ready {
			m.snapshot.CatalogRevision = catalog.Revision
			m.snapshot.CapabilityCount = len(next.capabilities)
			m.reconcileLocked()
			m.signalLocked()
			m.touchLocked()
			m.emitLocked(CatalogChanged, "", nil)
		}
		m.mu.Unlock()
		return nil
	}
	return errors.New("游戏桥目录持续变更")
}
