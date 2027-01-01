package agent

// 文件职责：为唯一主控装配运行时、盒子插件和常驻游戏桥插件。
// 使用：数据库就绪后启动，业务入口可按需初始化。边界：服务只编排生命周期，装配和回调不占用会话锁。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/plugins"
	"DysonSphereBox/agent/plugins/companion"
	"DysonSphereBox/agent/plugins/coordinator"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/gamebridge"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// agentHarness 职责：汇集装配信息；使用：服务实例独占；边界：退出时回收转发和插件，绝不关闭借用的游戏桥。
type agentHarness struct {
	rt      *harness.Runtime
	plugins []harness.Plugin
	cancel  context.CancelFunc
	done    chan struct{}
}

// close 职责：终止转发和插件；使用：退出或装配失败；边界：不持有服务锁。
func (h *agentHarness) close() { h.cancel(); h.rt.Close(); <-h.done }

// StartHarness 职责：在桌面初始化后装配插件；使用：应用启动；边界：配置损坏时拒绝执行并保留诊断，不影响主应用启动。
func (g *ServiceGroup) StartHarness() {
	s := &g.AgentService
	if _, err := s.ensureHarness(); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
	}
}

// gameManager 职责：取得主控、审批和伴随共用的游戏桥。使用：读取当前连接。边界：连接只随应用启停。
func (*AgentService) gameManager() *gamebridge.Manager { return gamebridge.DefaultManager() }

// ensureHarness 职责：合并并发初始化；使用：所有业务入口；边界：等待方释放会话锁，失败可重试。
func (s *AgentService) ensureHarness() (*harness.Runtime, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, errors.New("主控正在关闭")
		}
		if host := s.kernel.Load(); host != nil {
			s.mu.Unlock()
			return host.rt, nil
		}
		if ch := s.initializing; ch != nil {
			s.mu.Unlock()
			<-ch
			continue
		}
		s.initializing = make(chan struct{})
		s.mu.Unlock()
		host, err := s.mountHarness()
		s.mu.Lock()
		if err == nil {
			s.kernel.Store(host)
		}
		close(s.initializing)
		s.initializing = nil
		closed := s.closed
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if closed {
			return nil, errors.New("主控正在关闭")
		}
		return host.rt, nil
	}
}

// mountHarness 职责：从可信配置统一装配插件；使用：仅首次初始化；边界：无游戏连接也可完整使用盒子。
func (s *AgentService) mountHarness() (*agentHarness, error) {
	policy, raw, err := s.readPolicy()
	if err != nil {
		return nil, err
	}
	var switches harness.Switches
	if raw != "" && json.Unmarshal([]byte(raw), &switches) != nil {
		return nil, errors.New("插件配置格式无效")
	}
	if core.GLOBAL.DB != nil {
		_ = s.loadCompanionSlot()
	}
	list := plugins.Build(plugins.Dependencies{
		ContextEngine: s.contextEngineDeps(), Learner: s.contextLearnerDeps(),
		Companion: companion.Deps{Read: s.companionSignals, Completed: s.completedTurn, Configured: s.companionConfigured, Borrow: s.borrowCompanionModel, Publish: s.emitCompanion},
		Visible: func(id, kind string) bool {
			// 全局设置查看完整目录。
			if id == "" {
				return true
			}
			actual, ok := s.assistantScopes.Load(id)
			return ok && actual == kind
		},
		LoadSpecs: s.loadBoxSpecs, Manager: s.gameManager(), Action: s.invokeGameAction, OnEvent: s.handleGameEvent,
		Coordination: coordinator.Deps{Sessions: &s.coord, BorrowModel: s.borrowPlanningModel, Publish: s.publishBoard},
	})
	ctx, cancel := context.WithCancel(context.Background())
	h := &agentHarness{plugins: list, cancel: cancel, done: make(chan struct{})}
	h.rt = harness.New(ctx, policy, switches, harness.HookPipeline{
		BeforeInvoke: s.beforeInvoke,
	})
	for _, p := range h.plugins {
		if err := h.rt.Register(p); err != nil {
			if h.rt.MountFailed(p.Manifest().ID) {
				continue
			}
			cancel()
			h.rt.Close()
			return nil, err
		}
	}
	if desktop := core.GLOBAL.RuntimeContext; desktop != nil {
		go h.forward(ctx, desktop)
	} else {
		close(h.done)
	}
	return h, nil
}

// forward 职责：把版本变化传给 Wails；使用：桌面启动后；边界：无业务锁，慢消费者溢出后重订并补发版本。
func (h *agentHarness) forward(ctx, desktop context.Context) {
	defer close(h.done)
	for ctx.Err() == nil {
		events, stop := h.rt.Events.Subscribe()
		runtime.EventsEmit(desktop, a.EventHarnessChanged, h.rt.Version())
		for {
			select {
			case <-ctx.Done():
				stop()
				return
			case event, ok := <-events:
				if !ok {
					stop()
					goto resubscribe
				}
				if event.Topic == "registry.changed" {
					runtime.EventsEmit(desktop, a.EventHarnessChanged, event.Version)
				}
			}
		}
	resubscribe:
	}
}

// publishHarness 职责：通知进程内订阅者；使用：任务、审批与回执更新；边界：未启动时不为事件创建运行时。
func (s *AgentService) publishHarness(topic, id string) {
	if h := s.kernel.Load(); h != nil {
		h.rt.Events.Publish(harness.Event{Topic: topic, ID: id, Version: h.rt.Version()})
	}
}

// permissionConfig 职责：记录权限配置对应的两个写入代次；使用：并发读取；边界：发布后不再修改。
type permissionConfig struct {
	single, batch uint64
	values        map[string]string
}

// permissionValues 职责：仅在配置改变时批量重读 SQLite；使用：工具和会话执行前；边界：无锁查询，读取期间发生新提交则丢弃旧快照。
func (s *AgentService) permissionValues() (map[string]string, error) {
	for {
		single, batch := core.ConfigRevision(), s.permissionVersion.Load()
		if cached := s.permissionConfig.Load(); cached != nil && cached.single == single && cached.batch == batch {
			return cached.values, nil
		}
		values, err := store.Permissions()
		if err != nil {
			return nil, err
		}
		if single != core.ConfigRevision() || batch != s.permissionVersion.Load() {
			continue
		}
		s.permissionConfig.Store(&permissionConfig{single: single, batch: batch, values: values})
		return values, nil
	}
}

// readPolicy 职责：一次性捕获可信权限和高级隐藏配置；使用：装配及权限刷新；边界：游戏档位与盒子域独立。
func (s *AgentService) readPolicy() (harness.PolicyEngine, string, error) {
	var p harness.PolicyEngine
	visibility, err := s.loadVisibilitySnapshot()
	if err != nil {
		return p, "", err
	}
	// 数据库尚未初始化时只允许展示基础只读工具，写域均为空。
	var values map[string]string
	if core.GLOBAL.DB != nil {
		values, err = s.permissionValues()
		if err != nil {
			return p, "", err
		}
	}
	enabled := func(key string) bool { return strings.EqualFold(strings.TrimSpace(values[key]), "true") }
	p.Stage = s.resolveStage(values[a.ConfigKeyGamePermissionStage], enabled(a.ConfigKeyAllowGameWrite))
	p.AllowBlueprintWrite, p.AllowModWrite = enabled(a.ConfigKeyAllowBlueprintWrite), enabled(a.ConfigKeyAllowModWrite)
	p.AllowMultiplayerWrite, p.AllowCommunity = enabled(a.ConfigKeyAllowMultiplayerWrite), enabled(a.ConfigKeyAllowCommunity)
	p.HiddenTools, p.HiddenGroups = visibility.hiddenTools, visibility.hiddenGroups
	p.RestrictedGroups = map[string]bool{"community": !p.AllowCommunity}
	for group, key := range map[string]string{
		"game": a.ConfigKeyAllowGroupGame, "mod": a.ConfigKeyAllowGroupMod, "seed": a.ConfigKeyAllowGroupSeed, "blueprint": a.ConfigKeyAllowGroupBlueprint,
		"multiplayer": a.ConfigKeyAllowGroupMultiplayer, "system": a.ConfigKeyAllowGroupSystem, "encyclopedia": a.ConfigKeyAllowGroupEncyclopedia,
	} {
		if strings.TrimSpace(values[key]) != "" && !enabled(key) {
			p.RestrictedGroups[group] = true
		}
	}
	return p, values[a.ConfigKeyHarnessPlugins], nil
}

// refreshPolicy 职责：在注册表外读取配置，发布一致权限；使用：模型与授权入口；边界：读失败拒绝执行，变更期间不覆盖较新的策略。
func (s *AgentService) refreshPolicy(rt *harness.Runtime) error {
	for {
		version, config := s.permissionVersion.Load(), core.ConfigRevision()
		policy, _, err := s.readPolicy()
		if err != nil {
			rt.SetPolicy(harness.PolicyEngine{Blocked: true})
			return err
		}
		if version != s.permissionVersion.Load() || config != core.ConfigRevision() {
			continue
		}
		rt.SetPolicy(policy)
		if version == s.permissionVersion.Load() && config == core.ConfigRevision() {
			return nil
		}
	}
}

// policyChanged 职责：保存后立即收紧执行权限并停止无权任务；使用：权限配置修改；边界：未启动时只在下次装配读取。
func (s *AgentService) policyChanged() {
	s.contextLifecycle("revoke", "")
	if h := s.kernel.Load(); h != nil {
		before := h.rt.Stage()
		_ = s.refreshPolicy(h.rt)
		if stage := h.rt.Stage(); stage != before {
			s.surface("stage", "", string(stage))
		}
		s.cancelUnauthorizedAsyncTasks()
		s.revokeStaleProposals(h.rt)
	}
}
