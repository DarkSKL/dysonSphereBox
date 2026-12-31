package harness

// 文件职责：在进程内装配插件和调用管道。
// 使用：每个宿主持有一个 Runtime。边界：插件代码、Hook、参数校验和取消均不占用注册锁。

import (
	"context"
	"errors"
	"slices"
	"sync"

	a "DysonSphereBox/agent/constant"
)

// Runtime 职责：关联插件生命周期、调用管道与目录；使用：由装配层一次创建；边界：只维护插件状态，不加载配置或访问业务资源。
type Runtime struct {
	checking  sync.Map   // 拒绝并发或尚未退出的私有引用校验。
	selecting sync.Map   // 单会话选择互斥。
	batches   batchQueue // 首次观察时启动。
	*Registry
	stop    context.CancelFunc
	mu      sync.Mutex
	plugins map[string]*mount
	closed  bool
}

// mount 职责：保留插件生命周期；使用：串行化同一插件启停；边界：busy 时拒绝并发切换。
type mount struct {
	failed   bool // 可选插件挂载失败。
	plugin   Plugin
	busy     chan struct{} // 非空时有一个切换操作，关闭流程在锁外等待。
	mounting bool
	stop     context.CancelFunc
}

// New 职责：构建空目录；使用：注入宿主作用域与初始权限；边界：不隐式挂载插件。
func New(ctx context.Context, p PolicyEngine, sw Switches, hooks HookPipeline) *Runtime {
	ctx, stop := context.WithCancel(ctx)
	r := &Runtime{Registry: &Registry{ctx: ctx}, stop: stop, plugins: map[string]*mount{}}
	r.current.Store(&snapshot{entries: map[string]*entry{}, hooks: map[string]*HookPipeline{"": &hooks}, policy: p.clone(), switches: sw.clone()})
	return r
}

// Register 职责：按保存的开关或默认值装配插件；使用：宿主初始化；边界：重复标识或已关闭时拒绝。
func (r *Runtime) Register(p Plugin) error {
	meta := p.Manifest()
	id, on := meta.ID, meta.DefaultEnabled
	r.mu.Lock()
	if id == "" || r.closed || r.plugins[id] != nil {
		r.mu.Unlock()
		return errors.New("插件标识无效或已注册")
	}
	r.plugins[id] = &mount{plugin: p}
	r.mu.Unlock()
	if saved, ok := r.current.Load().switches.Plugins[id]; ok {
		on = saved
	}
	r.Registry.SetPluginEnabled(id, false)
	if on {
		return r.SetPluginEnabled(id, true)
	}
	return nil
}

// SetPluginEnabled 职责：热启停插件；使用：先摘除再卸载、先挂载再开放；边界：不复用旧任务的取消域。
func (r *Runtime) SetPluginEnabled(id string, on bool) error {
	r.mu.Lock()
	m := r.plugins[id]
	if m == nil || m.busy != nil || on && r.closed {
		r.mu.Unlock()
		return errors.New("插件不存在、繁忙或已关闭")
	}
	if on == (m.stop != nil) {
		r.mu.Unlock()
		return nil
	}
	m.busy = make(chan struct{})
	m.mounting = on
	r.mu.Unlock()
	defer func() { r.mu.Lock(); close(m.busy); m.busy = nil; m.mounting = false; r.mu.Unlock() }()
	if !on {
		r.Registry.SetPluginEnabled(id, false)
		m.stop()
		m.stop = nil
		return safeUnmount(m.plugin)
	}
	ctx, stop := context.WithCancel(r.ctx)
	if err := safeMount(ctx, m.plugin, r); err != nil || ctx.Err() != nil {
		if err == nil {
			err = ctx.Err()
		}
		stop()
		r.mu.Lock()
		m.failed = m.plugin.Manifest().Optional
		r.mu.Unlock()
		r.Registry.SetPluginEnabled(id, false)
		_ = safeUnmount(m.plugin)
		_ = r.ReplaceCapabilities(id, nil)
		return err
	}
	r.mu.Lock()
	m.failed = false
	r.mu.Unlock()
	m.stop = stop
	r.Registry.SetPluginEnabled(id, true)
	return nil
}

// Close 职责：停止所有插件；使用：宿主退出；边界：重复停止无副作用。
func (r *Runtime) Close() {
	r.mu.Lock()
	r.closed = true
	var ids []string
	var pending []chan struct{}
	for id, m := range r.plugins {
		ids = append(ids, id)
		if m.busy != nil {
			pending = append(pending, m.busy)
		}
	}
	r.mu.Unlock()
	r.stop()
	for _, ch := range pending {
		<-ch
	}
	for _, id := range ids {
		_ = r.SetPluginEnabled(id, false)
	}
}

// BeforeTurn 职责：按当前档位补充轻量提示；使用：构造单轮请求；边界：不携带可执行句柄。
func (r *Runtime) BeforeTurn(ctx context.Context, q InvokeRequest) string {
	defer func() { _ = recover() }()
	if r.ctx.Err() != nil || ctx.Err() != nil {
		return ""
	}
	s := r.current.Load()
	q.Stage, q.RegistryVersion = s.policy.Stage, s.version
	var result string
	for _, pipe := range s.pipelines() {
		if pipe.BeforeTurn != nil {
			result += pipe.BeforeTurn(ctx, q)
		}
	}
	if r.current.Load() != s {
		return ""
	}
	return result
}

// check 职责：先核验身份、开关和策略，再执行附加限制与 Schema 校验；使用：预检和调用共用；边界：Hook 获取副本，不能修改实际参数和授权。
func (r *Runtime) check(ctx context.Context, s *snapshot, q *InvokeRequest) (*entry, *Failure) {
	e := s.resolve(q.CapabilityName)
	reason := s.reason(e, 0)
	if reason == "unavailable" || r.ctx.Err() != nil || !s.visible(e.PluginID, q.SessionID) || q.BackgroundRead && !e.BackgroundReadable() {
		return nil, rejection("unavailable", Capability{})
	}
	if q.SessionID == "" || q.UserID == "" {
		return nil, Denied(a.ToolErrorCodePermissionDenied, Capability{})
	}
	if reason != "" {
		return nil, rejection(reason, e.Capability)
	}
	if e != nil && e.Kind == ContextMemory && (len(q.Arguments) > 8192 || q.BackgroundRead || q.Scope.Role != "fast" || q.Scope.UserID != q.UserID || q.Scope.SessionID != q.SessionID || q.Scope.GroupID != q.GroupID || q.GroupID == "" || q.CallID == "" || q.Round < 1 || q.Revision.Registry != s.version) {
		return nil, rejection("unavailable", Capability{})
	}
	if q.RegistryVersion != 0 && q.RegistryVersion != s.version {
		return nil, rejection("unavailable", Capability{})
	}
	q.Stage, q.RegistryVersion, q.CapabilityName = s.policy.Stage, s.version, e.Name
	if len(q.Arguments) == 0 {
		q.Arguments = []byte("{}")
	}
	if len(q.Arguments) > 1<<20 {
		return nil, Denied(a.ToolErrorCodeInvalidArguments, Capability{})
	}
	q.Arguments = slices.Clone(q.Arguments)
	for _, pipe := range s.pipelines() {
		hook := pipe.BeforeInvoke
		if hook == nil {
			continue
		}
		safe, c := *q, e.Capability.copy()
		safe.Arguments = slices.Clone(q.Arguments)
		if denied := hook(ctx, safe, &c); denied != nil {
			return nil, denied
		}
	}
	if failure := e.validate(q.Arguments, s.catalogNames); failure != nil {
		return nil, failure
	}
	return e, nil
}

// Check 职责：只读预检；使用：未加载工具的拒绝分流或权限诊断；边界：预检结果不能替代实际调用校验。
func (r *Runtime) Check(ctx context.Context, q InvokeRequest) (failure *Failure) {
	defer func() {
		if recover() != nil {
			failure = rejection("unavailable", Capability{})
		}
	}()
	_, failure = r.check(ctx, r.current.Load(), &q)
	return failure
}

// Invoke 职责：完成受控内存调用；使用：宿主提供可信请求；边界：撤销、取消及异常不重试，异步结果原样传递。
// 逻辑流：捕获策略快照，绑定撤销域，校验身份及参数，复核注册项后直调，最后通知观察者。
func (r *Runtime) Invoke(ctx context.Context, q InvokeRequest) (out InvokeResult) {
	defer func() {
		if recover() != nil {
			out = InvokeResult{Err: errors.New("工具执行异常")}
		}
		for _, pipe := range r.current.Load().pipelines() {
			if after := pipe.AfterInvoke; after != nil {
				func() { defer func() { _ = recover() }(); after(ctx, q, out) }()
			}
		}
	}()
	view := r.current.Load()
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	if entry := view.resolve(q.CapabilityName); entry != nil {
		stop := context.AfterFunc(entry.life, cancel)
		defer stop()
	}
	e, failure := r.check(call, view, &q)
	if failure != nil {
		return InvokeResult{Failure: failure}
	}
	if ctx.Err() != nil {
		return InvokeResult{Err: ctx.Err()}
	}
	if r.ctx.Err() != nil || e.life.Err() != nil || r.current.Load().entries[e.Name] != e {
		return InvokeResult{Failure: rejection("unavailable", Capability{})}
	}
	out.Value, out.Err = e.Handler(call, q)
	return out
}
