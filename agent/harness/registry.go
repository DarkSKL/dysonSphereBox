package harness

// 文件职责：发布不可变能力目录和撤销调用生命周期。
// 使用：插件整批替换，宿主按层级关闭。边界：写锁内只操作内存，编译、取消及通知均在锁外。

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"sort"
	"sync"
	"sync/atomic"

	a "DysonSphereBox/agent/constant"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Switches 职责：保存插件、组和单能力开关；使用：装配和持久化；边界：省略项默认启用，插件另有自身默认值。
type Switches struct {
	Plugins      map[string]bool `json:"plugins"`
	Groups       map[string]bool `json:"groups"`
	Capabilities map[string]bool `json:"capabilities"`
}

// clone 职责：隔离配置副本；使用：写时复制；边界：空表可直接写入。
func (s Switches) clone() Switches {
	out := Switches{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	maps.Copy(out.Plugins, s.Plugins)
	maps.Copy(out.Groups, s.Groups)
	maps.Copy(out.Capabilities, s.Capabilities)
	return out
}

// entry 职责：保存私有处理器、契约和撤销域；使用：同一次发布共享；边界：撤销后不复活原上下文。
type entry struct {
	Capability
	schema *jsonschema.Schema
	rules  []*jsonschema.Schema
	life   context.Context
	cancel context.CancelFunc
}

// snapshot 职责：将名称映射、开关与权限保持在同一版本；使用：读路径原子加载；边界：发布后禁止修改。
type snapshot struct {
	version      uint64
	hooks        map[string]*HookPipeline
	entries      map[string]*entry
	aliases      map[string]string
	catalogNames map[string]bool // 仅供参考文本遮蔽，保留曾发布标识，不参与解析或授权。
	switches     Switches
	policy       PolicyEngine
}

// Registry 职责：串行提交变更并提供无锁读取；使用：Runtime 持有；边界：不调用业务处理器。
type Registry struct {
	contextEpoch atomic.Uint64   // 私有建议和工作区代次。
	ctx          context.Context // 注册项随宿主关闭而作废。
	mu           sync.Mutex
	current      atomic.Pointer[snapshot]
	cache        schemaCache
	Events       EventBus
}

// View 职责：导出一致的可管理目录与可调用状态；使用：宿主分组和生成模型工具；边界：不含高级隐藏项与处理器。
type View struct {
	entries      map[string]*entry // 内部只用于示例复核，不导出执行入口。
	catalogNames map[string]bool
	Version      uint64
	Stage        GamePermissionStage
	Switches     Switches
	Capabilities []Capability
	Enabled      map[string]bool
}

// Exposed 职责：区分停用和域权限受限；使用：仅管理页保留已停用项；边界：高级隐藏项在 View 生成前已移除。
func (v View) Exposed(c Capability) bool {
	return enabled(v.Switches.Plugins, c.PluginID) && enabled(v.Switches.Groups, c.Group) && enabled(v.Switches.Capabilities, c.Name)
}

// enabled 职责：判断显式开关；使用：三层过滤；边界：未声明视为启用。
func enabled(m map[string]bool, key string) bool { v, ok := m[key]; return !ok || v }

// resolve 职责：按原名或唯一别名查找；使用：调用和管理共用；边界：不做模糊匹配。
func (s *snapshot) resolve(name string) *entry {
	if real, ok := s.aliases[name]; ok {
		name = real
	}
	return s.entries[name]
}

// reason 职责：检查开关、权限和递归依赖；使用：发现、执行及变更撤销；边界：循环或缺失依赖一律拒绝。
func (s *snapshot) reason(e *entry, depth int) string {
	if e == nil || e.CatalogCurrent != nil && !e.CatalogCurrent() || s.policy.hidden(e.Capability) || !enabled(s.switches.Plugins, e.PluginID) || !enabled(s.switches.Groups, e.Group) || !enabled(s.switches.Capabilities, e.Name) {
		return "unavailable"
	}
	if s.policy.RestrictedGroups[e.Group] || e.game() && s.policy.RestrictedGroups["game"] {
		return "group_permission_denied"
	}
	if !s.policy.allows(e.Capability) {
		return "tool_permission_denied"
	}
	if e.schema == nil {
		return "unavailable"
	}
	if depth > len(s.entries) {
		return "dependency_permission_denied"
	}
	for _, name := range e.Dependencies {
		if s.reason(s.resolve(name), depth+1) != "" {
			return "dependency_permission_denied"
		}
	}
	return ""
}

// View 职责：构造有序元数据副本；使用：管理页保留禁用项，模型只取 Enabled；边界：不对外提供可执行函数。
func (r *Registry) View() View { return r.current.Load().view() }

// view 职责：复制同一代目录；使用：管理页和模型目录；边界：返回值可独立裁剪。
func (s *snapshot) view() View {
	out := View{entries: s.entries, catalogNames: s.catalogNames, Version: s.version, Stage: s.policy.Stage, Switches: s.switches.clone(), Enabled: map[string]bool{}}
	for _, e := range s.entries {
		if s.policy.hidden(e.Capability) {
			continue
		}
		out.Capabilities = append(out.Capabilities, e.Capability.copy())
		out.Enabled[e.Name] = s.reason(e, 0) == ""
	}
	sort.Slice(out.Capabilities, func(i, j int) bool { return out.Capabilities[i].Name < out.Capabilities[j].Name })
	return out
}

// Stage 职责：读取最近一次有效权限；使用：跨视图切档校准；边界：不复制整份动态目录，也不替代调用时鉴权。
func (r *Registry) Stage() GamePermissionStage { return r.current.Load().policy.Stage }

// InvalidateContext 职责：推进独立上下文代次；使用：清缓存或修改设置前；边界：不撤销无关调用。
func (r *Registry) InvalidateContext() { r.contextEpoch.Add(1) }

// ContextEpoch 职责：读取增强配置代次；使用：记忆、建议与证据复核；边界：不影响基础授权目录。
func (r *Registry) ContextEpoch() uint64 { return r.contextEpoch.Load() }

// Version 职责：读取当前发布代次；使用：授权复核；边界：不代替调用校验。
func (r *Registry) Version() uint64 { return r.current.Load().version }

// Available 职责：快速检查能力当前是否可调用；使用：任务权限复核；边界：不代替 Invoke。
func (r *Registry) Available(name string) bool {
	s := r.current.Load()
	return s.reason(s.resolve(name), 0) == ""
}

// edit 职责：集中写时复制和撤销；使用：所有变更；边界：无变化或校验失败不递增版本。
// 逻辑流：生成候选版本，重建受影响的撤销域，原子发布，释放锁后取消旧调用并通知。
func (r *Registry) edit(change func(*snapshot) error) error {
	r.mu.Lock()
	old := r.current.Load()
	next := *old
	next.entries = maps.Clone(old.entries)
	next.hooks = maps.Clone(old.hooks)
	next.switches = old.switches.clone()
	if err := change(&next); err != nil {
		r.mu.Unlock()
		return err
	}
	if maps.Equal(old.hooks, next.hooks) && maps.Equal(old.entries, next.entries) && reflect.DeepEqual(old.switches, next.switches) && reflect.DeepEqual(old.policy, next.policy) {
		r.mu.Unlock()
		return nil
	}
	var cancel []context.CancelFunc
	for name, e := range old.entries {
		if n := next.entries[name]; n != e {
			cancel = append(cancel, e.cancel)
		} else if (e.Kind == GameAction && old.policy.Stage != next.policy.Stage) || old.reason(e, 0) == "" && next.reason(n, 0) != "" {
			cancel = append(cancel, e.cancel)
			changed := *e
			changed.life, changed.cancel = context.WithCancel(r.ctx)
			next.entries[name] = &changed
		}
	}
	next.version++
	r.current.Store(&next)
	r.mu.Unlock()
	for _, stop := range cancel {
		stop()
	}
	r.Events.Publish(Event{Topic: "registry.changed", Version: next.version})
	return nil
}

func reservedName(name, id string) bool {
	if memoryName(name) {
		return id != "contextengine"
	}
	return name == "load_tools" || name == "read_tool_result" || name == "read_game_skill" && id != "gamebridge"
}

// ReplaceCapabilities 职责：原子替换指定插件全部能力；使用：首次挂载、热刷新与断线；边界：同名冲突拒绝整批，非法 Schema 在调用时拒绝。
func (r *Registry) ReplaceCapabilities(id string, caps []Capability) error {
	var assertions schemaCache // 仅在本批次去重，热替换后旧规则可释放。
	built := make([]*entry, 0, len(caps))
	for _, c := range caps {
		if id == "" || c.Name == "" || c.Group == "" || c.Handler == nil || c.PluginID != "" && c.PluginID != id {
			return errors.New("能力声明无效")
		}
		if c.ToolName == "" {
			c.ToolName = c.Name
		}
		if c.Kind == ContextMemory || memoryName(c.Name) || memoryName(c.ToolName) {
			if id != "contextengine" || c.Kind != ContextMemory || !memoryName(c.Name) || c.ToolName != c.Name || c.Domain != "context" || c.Group != "context" || !c.ForegroundOnly {
				return errors.New("会话工具声明无效")
			}
		}
		e := &entry{Capability: c.copy()}
		e.PluginID, e.Handler = id, c.Handler
		e.schema, _ = r.cache.compile(c.InputSchema)
		if e.Skill != nil {
			for _, rule := range e.Skill.Rules {
				compiled, err := assertions.compile(rule.Schema)
				if err != nil {
					e.schema = nil
					break
				}
				e.rules = append(e.rules, compiled)
			}
		}
		built = append(built, e)
	}
	return r.edit(func(s *snapshot) error {
		s.aliases = map[string]string{}
		if id == "gamebridge" {
			s.catalogNames = maps.Clone(s.catalogNames)
			if s.catalogNames == nil {
				s.catalogNames = map[string]bool{}
			}
			for _, e := range built {
				if e.Provider != "" {
					s.catalogNames[e.Name] = true
					s.catalogNames[e.ToolName] = true
					s.catalogNames[e.Provider+"."] = true
				}
			}
		}
		for name, e := range s.entries {
			if e.PluginID == id {
				delete(s.entries, name)
			} else {
				s.aliases[e.ToolName] = name
			}
		}
		for _, e := range built {
			if s.resolve(e.Name) != nil || s.resolve(e.ToolName) != nil || reservedName(e.Name, id) || reservedName(e.ToolName, id) {
				return errors.New("重复或保留的能力名称")
			}
			s.entries[e.Name] = e
			s.aliases[e.ToolName] = e.Name
		}
		for _, e := range built {
			e.life, e.cancel = context.WithCancel(r.ctx)
		}
		return nil
	})
}

// SetPolicy 职责：发布新授权；使用：配置复查后；边界：收回权限即取消对应在途调用。
func (r *Registry) SetPolicy(p PolicyEngine) {
	p = p.clone()
	if reflect.DeepEqual(r.current.Load().policy, p) {
		return
	}
	_ = r.edit(func(s *snapshot) error { s.policy = p; return nil })
}

// SetPluginEnabled 职责：切换插件可见性；使用：Runtime 生命周期；边界：不持锁调用插件。
func (r *Registry) SetPluginEnabled(id string, on bool) {
	_ = r.edit(func(s *snapshot) error {
		s.switches.Plugins[id] = on
		if !on {
			delete(s.hooks, id)
		}
		return nil
	})
}

// SetGroupEnabled 职责：切换工具组；使用：宿主配置；边界：不覆盖上级开关。
func (r *Registry) SetGroupEnabled(group string, on bool) {
	_ = r.edit(func(s *snapshot) error { s.switches.Groups[group] = on; return nil })
}

// SetCapabilityEnabled 职责：切换单项；使用：真实名称或模型别名；边界：保存真实名称。
func (r *Registry) SetCapabilityEnabled(name string, on bool) {
	_ = r.edit(func(s *snapshot) error {
		if e := s.resolve(name); e != nil {
			name = e.Name
		}
		s.switches.Capabilities[name] = on
		return nil
	})
}

// rejection 职责：映射内部原因；使用：调用检查；边界：不可用和隐藏不可区分。
func rejection(reason string, c Capability) *Failure {
	if reason == "unavailable" {
		return Denied(a.ToolErrorCodeToolUnavailable, Capability{})
	}
	return Denied(a.ToolErrorCodePermissionDenied, c)
}
