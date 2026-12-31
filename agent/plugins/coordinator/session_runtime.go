package coordinator

// 文件职责：把规划和只读工作绑定到聊天会话。
// 使用：宿主在恢复、切换、取消、删除和退出时调用 Sessions。边界：只在短锁内修改黑板与任务归属，锁外取消、等待和通知。

import (
	"context"
	"errors"
	"sync"
)

// Sessions 职责：维护前台会话和各自的协调器；使用：宿主与统一装配入口共享零值实例；边界：卸载插件保留黑板，删除聊天彻底释放。
type Sessions struct {
	mu     sync.Mutex
	items  map[string]*SessionCoordinator
	active string
	plugin *Plugin
	closed bool
}

// SessionCoordinator 职责：独占一份黑板和在途任务；使用：全部字段由所属 Sessions.mu 保护；边界：不跨会话共享证据和预算。
type SessionCoordinator struct {
	board    Blackboard
	jobs     map[*job]struct{}
	registry uint64 // 任务启动时的目录版本，过滤排队中的旧通知。
}

// job 职责：跟踪一个可取消任务；使用：退出屏障等待 done；边界：注销前已完成最后一次结果发布。
type job struct {
	global bool
	cancel context.CancelFunc
	done   chan struct{}
}

// transition 职责：捕获需要锁外执行的取消与通知；使用：先封入口再执行；边界：只等待切换时已存在的任务。
type transition struct {
	jobs     []*job
	publish  func(Blackboard)
	snapshot Blackboard
}

// finish 职责：在锁外执行级联取消、通知和等待；使用：前台控制等待退出，事件接收协程只触发取消；边界：不在生产者内部等待自身。
func (t transition) finish(wait bool) {
	for _, j := range t.jobs {
		j.cancel()
	}
	if t.publish != nil {
		t.publish(t.snapshot)
	}
	if wait {
		for _, j := range t.jobs {
			<-j.done
		}
	}
}

// Open 职责：建立会话归属并恢复黑板；使用：新建或冷恢复；边界：中断的旧规划只恢复摘要，不自动请求模型。
func (s *Sessions) Open(b Blackboard) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || b.SessionID == "" || s.items[b.SessionID] != nil {
		return
	}
	if s.items == nil {
		s.items = make(map[string]*SessionCoordinator)
	}
	if b.Status == "" {
		b.Status = "idle"
	}
	if b.Status == "planning" {
		b.Status, b.LastError = "paused", "应用已重启，需复核计划"
		b.PlanEpoch++
		b.changed()
	}
	s.items[b.SessionID] = &SessionCoordinator{board: b.clone(), jobs: make(map[*job]struct{})}
}

// Snapshot 职责：获取会话黑板；使用：只读接口与回合钩子；边界：关闭后拒绝访问。
func (s *Sessions) Snapshot(id string) (Blackboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc := s.items[id]
	if s.closed || sc == nil {
		return Blackboard{}, errors.New("会话不存在或已关闭")
	}
	return sc.board.clone(), nil
}

// visible 职责：限制协调工具的作用域；使用：模型发现与执行前校验；边界：只向开启规划的当前会话开放。
func (s *Sessions) visible(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc := s.items[id]
	return !s.closed && s.plugin != nil && s.active == id && sc != nil && sc.board.Enabled
}

// pauseLocked 职责：推进代次并冻结旧计划；使用：中断、撤销、卸载和离开；边界：先生成不可变任务清单，调用方释放锁后执行。
func (s *Sessions) pauseLocked(sc *SessionCoordinator, reason string, disable bool) transition {
	var t transition
	if sc == nil {
		return t
	}
	for j := range sc.jobs {
		t.jobs = append(t.jobs, j)
	}
	b := &sc.board
	if !b.Enabled {
		return t
	}
	b.PlanEpoch++
	b.Enabled = !disable
	b.Status, b.LastError = "paused", reason
	if b.Objective == "" && len(t.jobs) == 0 {
		b.Status, b.LastError = "idle", ""
	}
	t.snapshot = b.changed()
	if s.plugin != nil {
		t.publish = s.plugin.Publish
	}
	return t
}

// Activate 职责：切换前台会话；使用：空标识表示离开聊天；边界：返回时旧会话不再消耗后台资源。
func (s *Sessions) Activate(id string) error {
	s.mu.Lock()
	if s.closed || id != "" && s.items[id] == nil {
		s.mu.Unlock()
		return errors.New("会话不存在或已关闭")
	}
	if s.active == id {
		s.mu.Unlock()
		return nil
	}
	t := s.pauseLocked(s.items[s.active], "已离开会话，恢复前需复核", false)
	s.active = id
	s.mu.Unlock()
	t.finish(true)
	return nil
}

// SetEnabled 职责：显式开启或关闭会话规划；使用：用户设置；边界：启用本身不启动推理，关闭等待全部在途工作。
func (s *Sessions) SetEnabled(id string, enabled bool) (Blackboard, error) {
	s.mu.Lock()
	sc, p := s.items[id], s.plugin
	if s.closed || sc == nil || p == nil {
		s.mu.Unlock()
		return Blackboard{}, errors.New("会话或规划插件不可用")
	}
	if sc.board.Enabled == enabled {
		b := sc.board.clone()
		s.mu.Unlock()
		return b, nil
	}
	var t transition
	if !enabled {
		t = s.pauseLocked(sc, "长线规划已关闭", true)
	} else {
		sc.board.Enabled = true
		sc.board.PlanEpoch++
		t = transition{snapshot: sc.board.changed(), publish: p.Publish}
	}
	s.mu.Unlock()
	t.finish(true)
	return t.snapshot, nil
}

// NewInstruction 职责：淘汰前一指令的任务，保留已验收的阶段和证据；使用：前台接收新消息；边界：立即换代，Fast 不等待旧模型返回。
func (s *Sessions) NewInstruction(id string) {
	s.mu.Lock()
	sc := s.items[id]
	if s.closed || sc == nil || s.plugin == nil || !sc.board.Enabled {
		s.mu.Unlock()
		return
	}
	t := transition{publish: s.plugin.Publish}
	for j := range sc.jobs {
		t.jobs = append(t.jobs, j)
	}
	b := &sc.board
	b.PlanEpoch++
	if b.Status == "planning" {
		b.Status, b.LastError = "paused", "新指令打断了上一轮规划"
	}
	t.snapshot = b.changed()
	s.mu.Unlock()
	t.finish(false)
}

// Interrupt 职责：中止当前规划并保留黑板；使用：用户新指令或手动取消；边界：不改变插件开关。
func (s *Sessions) Interrupt(id, reason string) error {
	s.mu.Lock()
	sc := s.items[id]
	if s.closed || sc == nil {
		s.mu.Unlock()
		return errors.New("会话不存在或已关闭")
	}
	t := s.pauseLocked(sc, reason, false)
	s.mu.Unlock()
	t.finish(true)
	return nil
}

// Remove 职责：摘除会话再等待任务退出；使用：删除屏障之前；边界：不向已登记墓碑的会话再发布黑板。
func (s *Sessions) Remove(id string) {
	s.mu.Lock()
	t := s.pauseLocked(s.items[id], "会话已删除", true)
	t.publish = nil
	delete(s.items, id)
	if s.active == id {
		s.active = ""
	}
	s.mu.Unlock()
	t.finish(true)
}

// halt 职责：撤销挂载或关闭全部后台生产者；使用：卸载、退出；边界：只暂停有实际计划的会话，不触发新推理。
func (s *Sessions) halt(p *Plugin, closing bool) {
	s.mu.Lock()
	if s.closed || (!closing && s.plugin != p) {
		s.mu.Unlock()
		return
	}
	s.closed = closing
	var pending []transition
	for _, sc := range s.items {
		if len(sc.jobs) > 0 || sc.board.Status == "planning" || sc.board.Status == "ready" {
			pending = append(pending, s.pauseLocked(sc, "规划已停止，需复核计划", false))
		}
	}
	s.plugin = nil
	s.mu.Unlock()
	for _, t := range pending {
		t.finish(true)
	}
}

// Shutdown 职责：永久关闭规划入口；使用：应用退出排空队列前；边界：不关闭宿主或其他插件。
func (s *Sessions) Shutdown() { s.halt(nil, true) }

// preempt 职责：淘汰基于过期世界或工具权限的在途工作；使用：事件订阅者；边界：忽略任务启动前的旧目录通知。
func (s *Sessions) preempt(reason string, version uint64) {
	s.mu.Lock()
	sc := s.items[s.active]
	if s.closed || s.plugin == nil || sc == nil || !sc.board.Enabled || version > 0 && (sc.registry >= version || sc.registry == 0) {
		s.mu.Unlock()
		return
	}
	// 世界和权限变化后，旧证据不能再作为新的规划依据。
	sc.board.Evidence = nil
	t := s.pauseLocked(sc, reason, false)
	s.mu.Unlock()
	t.finish(false)
}

// release 职责：归还任务槽；使用：协程最后一步；边界：完成信号涵盖最后一次黑板通知。
func (s *Sessions) release(sc *SessionCoordinator, j *job) {
	j.cancel()
	s.mu.Lock()
	delete(sc.jobs, j)
	close(j.done)
	s.mu.Unlock()
}
