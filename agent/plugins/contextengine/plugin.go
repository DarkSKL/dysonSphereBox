package contextengine

// 文件职责：注册选择器、观察者和私有工作区。使用：宿主唯一入口装配。边界：挂载不读取数据库或借用模型。
import (
	h "DysonSphereBox/agent/harness"
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// ID 是固定的能力所有者。
const ID = "contextengine"

// Deps 职责：由宿主注入只读配置、受控派生写回及生命周期；边界：不传递其他插件。
type Deps struct {
	Settings       func(string) (map[string]bool, uint64)
	Valid          func(h.ContextScope) bool
	Attach         func(func(), func() error)
	Persist        func(h.ContextScope, h.ContextRevision, Derived) bool
	Recall         func(context.Context, h.ContextScope, h.ContextRevision) []Document
	QueryKnowledge func(context.Context, h.ContextScope, h.ContextRevision, string) []Document
	Sample         func(string)
}

// Document 职责：表达已授权文本；使用：证据投影；边界：绑定存储版本及契约。
type Document struct {
	ID, Kind, Body, Fingerprint string
	Version                     uint64
}

// Derived 职责：异步提交派生项；使用：标识去重；边界：仅脱敏计数、推断、来源引用。
type Derived struct {
	ID, Kind, Source, Body, Fingerprint string
	Revision                            uint64
}

// Plugin 职责：独占前台临时工作区；使用：挂载后按投影替换；边界：卸载清空。
type Plugin struct {
	deps    Deps
	mu      sync.Mutex
	space   *workspace
	runtime *h.Runtime
}
type workspace struct {
	scope       h.ContextScope
	rev         h.ContextRevision
	settings    uint64
	options     map[string]bool
	memory      memory
	refs        map[string]item
	documents   map[string]Document
	index       directory
	catalog     []h.ContextCandidate
	seen        map[string]bool
	counts      map[string]int
	failures    map[string]int
	evidence    map[string][]shape
	totals      map[string]measurement
	goal        string
	outcomes    map[string]string
	published   int
	diagnostics string
	statsSeen   map[int]bool
	loaded      []string
	last        string
	pages       map[string]pageLink
	serial      uint64
}

// New 仅捕获依赖，不启动任务。
func New(d Deps) *Plugin { return &Plugin{deps: d} }

// Manifest 声明默认禁用的可选插件。
func (*Plugin) Manifest() h.PluginMeta {
	return h.PluginMeta{ID: ID, Name: "上下文引擎", Category: "context", Description: "按需选择工具、检索已授权资料和管理私有笔记", Optional: true}
}

// Mount 职责：以同版本注册钩子和能力；边界：不吞掉宿主错误。
func (p *Plugin) Mount(_ context.Context, rt *h.Runtime) error {
	if p.deps.Settings == nil || p.deps.Valid == nil {
		return denied
	}
	p.mu.Lock()
	p.runtime = rt
	p.mu.Unlock()
	if err := p.refresh(); err != nil {
		return err
	}
	if err := rt.RegisterHooks(ID, h.HookPipeline{SelectContext: p.selectContext, ObserveBatch: p.observe, ValidateReference: p.validate}); err != nil {
		return err
	}
	if p.deps.Attach != nil {
		p.deps.Attach(p.reset, p.refresh)
	}
	return nil
}

// Unmount 职责：撤销外部回调；使用：热关闭和退出；边界：不删除持久内容。
func (p *Plugin) Unmount(context.Context) error {
	p.mu.Lock()
	p.space = nil
	p.runtime = nil
	p.mu.Unlock()
	if p.deps.Attach != nil {
		p.deps.Attach(nil, nil)
	}
	return nil
}
func (p *Plugin) reset() { p.mu.Lock(); p.space = nil; p.mu.Unlock() }
func (p *Plugin) refresh() error {
	p.mu.Lock()
	p.space = nil
	rt := p.runtime
	p.mu.Unlock()
	if rt == nil {
		return nil
	}
	f, _ := p.deps.Settings("")
	return rt.ReplaceCapabilities(ID, p.tools(f))
}

func (w *workspace) matches(scope h.ContextScope, rev h.ContextRevision, settings uint64) bool {
	return w != nil && w.scope == scope && w.rev == rev && w.settings == settings
}

// validate 职责：所有私有来源复查；使用：发包前和历史回放；边界：不认可模型自报身份或旧文档版本。
func (p *Plugin) validate(ctx context.Context, scope h.ContextScope, rev h.ContextRevision, ref string) bool {
	if ctx.Err() != nil || !p.deps.Valid(scope) {
		return false
	}
	_, settings := p.deps.Settings(scope.UserID)
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.space
	if !w.matches(scope, rev, settings) {
		return false
	}
	if n := w.memory.find(ref); n >= 0 {
		return w.visible(w.memory.items[n])
	}
	i, ok := w.refs[ref]
	return ok && w.canProject(i)
}

// invoke 职责：校验真实会话并限制耗时；边界：调用历史不能补建旧工作区。
func (p *Plugin) invoke(parent context.Context, q h.InvokeRequest) (any, error) {
	ctx, cancel := context.WithTimeout(parent, 100*time.Millisecond)
	defer cancel()
	if q.BackgroundRead || q.Scope.UserID != q.UserID || q.Scope.SessionID != q.SessionID || q.Scope.GroupID != q.GroupID || !p.deps.Valid(q.Scope) {
		return nil, denied
	}
	f, settings := p.deps.Settings(q.UserID)
	if q.CapabilityName == "context_search" && f["localRecall"] {
		return p.searchContext(ctx, q, f, settings)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.space
	if !w.matches(q.Scope, q.Revision, settings) || ctx.Err() != nil {
		return nil, denied
	}
	switch q.CapabilityName {
	case "context_manage":
		if !f["workingMemory"] || !f["agentManage"] {
			return nil, denied
		}
		res, err := w.memory.manage(ctx, q)
		if err == nil {
			// 旧热笔记的持久副本也随释放、归档、编辑即时退出，不能以旧引用绕过笔记版本。
			for ref, doc := range w.documents {
				if doc.Kind == "memory" && slices.ContainsFunc(w.memory.items, func(v item) bool { return v.Text == doc.Body }) {
					delete(w.refs, ref)
					delete(w.documents, ref)
				}
			}
			w.serial++
		}
		return res, err
	case "context_read":
		if f["localRecall"] {
			return w.read(q.Arguments)
		}
	}
	return nil, denied
}

// open 职责：代次变化立即释放数据；使用：同请求跨轮复用；边界：目录变化不能保留原始内容。
func (p *Plugin) open(in h.ContextInput, f map[string]bool, version uint64) *workspace {
	if !p.space.matches(in.Scope, in.Revision, version) {
		prior := p.space
		p.space = &workspace{evidence: map[string][]shape{}, totals: map[string]measurement{}, outcomes: map[string]string{}, statsSeen: map[int]bool{}, scope: in.Scope, rev: in.Revision, settings: version, options: f, seen: map[string]bool{}, counts: map[string]int{}, failures: map[string]int{}, refs: map[string]item{}, pages: map[string]pageLink{}, documents: map[string]Document{}, catalog: slices.Clone(in.Candidates)}
		if prior != nil && prior.rev == in.Revision && prior.settings == version && f["workingMemory"] {
			scope := prior.scope
			scope.GroupID = in.Scope.GroupID
			if scope == in.Scope {
				p.space.memory = prior.memory
				p.space.memory.receipts = nil
				p.space.last = prior.last
				p.space.published = prior.published
			}
		}
	}
	return p.space
}

var errStale = errors.New("stale_view")
