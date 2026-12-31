package agent

// 文件职责：宿主上下文依赖及缓存代次。使用：只通过 AgentService 运行时绑定。边界：前端不能指定所有者。
import (
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"context"

	"sync"
	"sync/atomic"

	engine "DysonSphereBox/agent/plugins/contextengine"
	learn "DysonSphereBox/agent/plugins/learner"
)

type contextHost struct {
	load             sync.Mutex       // 合并首次读取；不在状态锁内读库。
	publish          sync.Mutex       // 目录刷新与账号投影切换串行。
	identity         settingsIdentity // 内部身份代次，不回传凭据和标识。
	stamp, published string           // 作用域写入校验与插件已应用代次。
	temporary        contextConfig    // 仅待核验的独立偏好，禁给运行时。

	mu                    sync.Mutex
	change                sync.Mutex
	epoch                 atomic.Uint64
	clear                 func()
	refresh               func() error
	cancel                func()
	requests              map[string]learn.Task
	enqueue               func(learn.Task) error
	owner                 string
	config                contextConfig
	initialized           bool
	failed                atomic.Bool
	recentID, recentState string
}

// contextStore 职责：取得受控数据库；边界：匿名用户禁止落盘与读取旧资料。
func (s *AgentService) contextStore(ctx context.Context) (store.ContextStore, error) {
	owner, ok := s.gatewayUserID()
	if !ok || owner == "" || owner == "local" || core.GLOBAL.DB == nil || ctx.Err() != nil {
		return store.ContextStore{}, store.Unavailable
	}
	return store.ContextStore{Owner: owner, DB: core.GLOBAL.DB.WithContext(ctx)}, nil
}

func (s *AgentService) contextAllowed(owner, kind string, write bool) bool {
	user, ok := s.gatewayUserID()
	if !ok || owner == "" || owner == "local" || owner != user {
		return false
	}
	if !write {
		return true
	}
	f, _ := s.contextFlags(user)
	return s.contextEnabled(engine.ID) && (kind == "experience" && f["experiences"] || kind == "knowledge" && f["longMemory"])
}

func (s *AgentService) contextEnabled(id string) bool {
	k := s.kernel.Load()
	return k != nil && k.rt.View().Switches.Plugins[id] && !k.rt.MountFailed(id)
}

// contextInvalidate 职责：先撤请求投影再清工作区并取消队列；边界：锁外调用插件。
func (s *AgentService) contextInvalidate() {
	a := &s.contextHost
	a.epoch.Add(1)

	a.mu.Lock()
	clear, cancel := a.clear, a.cancel
	a.mu.Unlock()
	if clear == nil && cancel == nil {
		return
	}
	if k := s.kernel.Load(); k != nil {
		k.rt.InvalidateContext()
	}
	if clear != nil {
		clear()
	}
	if cancel != nil {
		cancel()
	}
}

// contextLifecycle 职责：处理切换、撤权和删除；边界：不等待模型或访问数据库。
func (s *AgentService) contextLifecycle(event, id string) {
	owner, ok := s.gatewayUserID()
	a := &s.contextHost
	a.mu.Lock()
	if event == "close" || event == "revoke" && (!ok || owner != a.owner) {
		a.config = contextConfig{}
		a.stamp, a.published = "", ""
		a.temporary = contextConfig{}
		a.identity = settingsIdentity{}
		a.initialized = false
		a.requests = nil
		a.recentID, a.recentState = "", ""
	}
	a.mu.Unlock()
	s.contextInvalidate()
}

func (s *AgentService) contextFlags(owner string) (map[string]bool, uint64) {
	a := &s.contextHost
	who := currentSettingsIdentity()
	if owner == "" {
		owner = who.owner
	}
	if owner == "" || owner != who.owner {
		if currentSettingsIdentity() == who {
			s.alignSettings(who)
		}
		return map[string]bool{}, a.epoch.Load()
	}
	cfg, err := s.contextConfigFor(owner)
	if err != nil {
		return map[string]bool{}, a.epoch.Load()
	}
	return cfg.Flags, a.epoch.Load()
}

func (s *AgentService) contextEngineDeps() engine.Deps {
	a := &s.contextHost
	return engine.Deps{
		Settings: s.contextFlags, Valid: s.validContextScope,
		Attach: func(clear func(), refresh func() error) {
			a.mu.Lock()
			a.clear, a.refresh = clear, refresh
			a.published = ""
			a.mu.Unlock()
		},
		Persist:        s.contextSave,
		Recall:         s.contextRecall,
		QueryKnowledge: s.queryKnowledge,
		Sample:         s.contextAutoLearn,
	}
}
