package coordinator

// 文件职责：装配长线规划插件、会话钩子和事件订阅。
// 使用：只从 plugins.Build 注入依赖并挂载。边界：构造阶段无网络、数据库和协程，禁用后黑板只读。

import (
	"context"
	"errors"

	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/agent/toolkit"
)

// ID 职责：固定插件身份；使用：宿主开关和注册表；边界：与单次会话标识分离。
const ID = "coordinator"

// 职责：集中声明规划操作；使用：工具定义与 Wails 触发统一核验；边界：模型不得提供会话或代次。
const (
	planTool   = "plan_objective"       // 发起一次后台规划。
	workerTool = "dispatch_read_worker" // 请求一次有界只读查询。
)

// Deps 职责：声明宿主借用资源；使用：统一入口构造插件；边界：只收函数与会话容器，不持有具体服务。
type Deps struct {
	Sessions    *Sessions                                         // 可跨挂载保留的黑板集合。
	BorrowModel func(context.Context) (llm.Config, func(), error) // 规划模型或显式回退到对话模型。
	Publish     func(Blackboard)                                  // 持久化和事件转发。
}

// Plugin 职责：管理本次挂载资源；使用：由 Harness 串行启停；边界：任务线程均归属具体会话。
type Plugin struct {
	Deps
	rt     *harness.Runtime
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// New 职责：构建插件；使用：仅统一装配；边界：不启动协程。
func New(deps Deps) *Plugin {
	if deps.Sessions == nil {
		deps.Sessions = &Sessions{}
	}
	return &Plugin{Deps: deps}
}

// Manifest 职责：声明插件元数据；使用：插件管理；边界：默认启用插件不代表默认授权每个会话调用模型。
func (*Plugin) Manifest() harness.PluginMeta {
	return harness.PluginMeta{ID: ID, Name: "长线规划", Category: "coordination", Description: "在当前会话规划阶段并分派只读工作", DefaultEnabled: true}
}

// Mount 职责：注册会话级发现、上下文和两个工具；使用：首次启动与重新启用；边界：未开启的会话不注入工具或提示。
func (p *Plugin) Mount(ctx context.Context, rt *harness.Runtime) error {
	if err := rt.RegisterHooks(ID, harness.HookPipeline{VisibleInSession: p.Sessions.visible, BeforeTurn: p.beforeTurn}); err != nil {
		return err
	}
	if err := rt.ReplaceCapabilities(ID, p.tools()); err != nil {
		return err
	}
	s := p.Sessions
	s.mu.Lock()
	if s.closed || s.plugin != nil {
		s.mu.Unlock()
		return errors.New("规划协调器不可用")
	}
	if p.rt == nil {
		p.rt = rt
	} else if p.rt != rt {
		s.mu.Unlock()
		return errors.New("插件实例不能跨运行时复用")
	}
	p.ctx, p.cancel = context.WithCancel(ctx)
	p.done = make(chan struct{})
	s.plugin = p
	s.mu.Unlock()
	events, stop := rt.Events.Subscribe()
	go p.watch(events, stop)
	return nil
}

// Unmount 职责：停止事件和在途工作；使用：卸载及退出；边界：等待工作释放后才允许下一次挂载。
func (p *Plugin) Unmount(context.Context) error {
	if p.cancel != nil {
		p.cancel()
		p.Sessions.halt(p, false)
		<-p.done
		p.cancel = nil
	}
	return nil
}

// watch 职责：转发世界变化和目录撤权；使用：挂载期只消费实时事件；边界：溢出时保守暂停并重订，不进行空闲轮询。
func (p *Plugin) watch(events <-chan harness.Event, stop func()) {
	defer close(p.done)
	defer func() { stop() }()
	for {
		select {
		case <-p.ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				stop()
				events, stop = p.rt.Events.Subscribe()
				p.Sessions.preempt("控制事件丢失，需复核计划", 0)
				continue
			}
			switch e.Topic {
			case "game.session", "game.threat":
				if e.Topic == "game.threat" && e.State == "clear" {
					continue
				}
				p.Sessions.preempt("进档、环境或敌情已变化，需复核计划", 0)
			case "registry.changed":
				p.Sessions.preempt("工具权限或能力目录已更新，需复核计划", e.Version)
			}
		}
	}
}

// beforeTurn 职责：生成有界只读摘要；使用：Fast 每轮推理前；边界：仅查询内存，不访问其他插件。
func (p *Plugin) beforeTurn(_ context.Context, q harness.InvokeRequest) string {
	if !p.Sessions.visible(q.SessionID) || !p.rt.Available(planTool) {
		return ""
	}
	b, _ := p.Sessions.Snapshot(q.SessionID)
	return b.contextSlice()
}

// planInput 职责：限定目标参数；使用：强类型调度；边界：不接受任意模型槽位。
type planInput struct {
	Objective string `json:"objective"` // 用户授权范围内的目标文本。
}

// tools 职责：定义供 Fast 调度的工具；使用：通过统一类型适配器；边界：立即返回受理状态，不将后台任务误报为已完成。
func (p *Plugin) tools() []harness.Capability {
	plan := harness.Capability{Group: "planning", GroupName: "长线规划", Kind: harness.Coordination, Domain: "coordination", Name: planTool, DisplayName: "更新规划目标", Description: "异步生成或更新当前会话的阶段计划，返回已受理。",
		InputSchema: toolkit.Schema(map[string]any{"objective": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}}, "objective"),
		Handler: toolkit.TypedHandler(nil, func(ctx context.Context, q harness.InvokeRequest, in planInput) (Blackboard, error) {
			return p.Sessions.trigger(ctx, q.SessionID, in.Objective, q.RegistryVersion)
		}, func(b Blackboard) any {
			return map[string]any{"status": b.Status, "revision": b.Revision, "planEpoch": b.PlanEpoch}
		})}
	worker := harness.Capability{Group: "planning", GroupName: "长线规划", Kind: harness.Coordination, Domain: "coordination", Name: workerTool, DisplayName: "派发只读工作", Description: "异步调用一个已授权只读工具，将结果摘要存入本会话黑板。不可执行写操作。",
		InputSchema: toolkit.Schema(map[string]any{"capability": map[string]any{"type": "string", "minLength": 1, "maxLength": 160}, "arguments": map[string]any{"type": "object"}}, "capability"),
		Handler:     toolkit.TypedHandler(nil, p.dispatch, nil)}
	return []harness.Capability{plan, worker}
}
