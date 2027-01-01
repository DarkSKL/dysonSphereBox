package agent

// 文件职责：装配唯一 Agent 服务。使用：主控与悬浮视图共享。边界：注册阶段不访问数据库，不开启外部连接。

import (
	"DysonSphereBox/agent/dsh"
	"DysonSphereBox/agent/localmodel"
	"DysonSphereBox/agent/plugins/companion"
	"DysonSphereBox/agent/plugins/coordinator"
	"DysonSphereBox/agent/store"
	systemHelper "DysonSphereBox/helper/system"
	"DysonSphereBox/service/environment"
	"DysonSphereBox/service/factory"
	"DysonSphereBox/service/forum"
	"DysonSphereBox/service/market"
	"DysonSphereBox/service/modDependence"
	"DysonSphereBox/service/multiplayer"
	"DysonSphereBox/service/seed"
	"DysonSphereBox/service/system"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Dependencies 聚合 AgentService 需要复用的既有业务服务实例。
// 使用：service/enter.go 在注册阶段注入 Wails 绑定的同一批实例；边界：不自行构造业务服务。
type Dependencies struct {
	// Surface 职责：向独立外窗汇报已授权的内存变更；使用：应用启动注入；边界：只在业务锁外调用。
	Surface func(topic, sessionID string, value any)
	// Factory 职责：量化求解与蓝图生成服务；使用：蓝图工具；边界：复用其 plan 快照与生成串行状态。
	Factory *factory.Service
	// Marketplace 职责：Thunderstore 查询与解析服务；使用：Mod 搜索与安装解析；边界：不绕过来源限制。
	Marketplace *modDependence.MarketplaceService
	// Installer 职责：Mod 安装、更新、卸载与进度服务；使用：Mod 写入工具；边界：不重复实现安装事务。
	Installer *modDependence.InstallerService
	// Headless 职责：无头服务器状态与启停服务；使用：开服工具；边界：不伪造环境准备结果。
	Headless *modDependence.HeadlessService
	// BepInEx 职责：BepInEx 前置框架检测、安装、更新与卸载服务；使用：Mod 前置工具；边界：不越过全局操作锁。
	BepInEx *modDependence.BepInExService
	// Environment 职责：本地资源库管理服务；使用：资源概览、蓝图/存档查询、Mod 启停与蓝图保存；边界：不直接操作文件系统。
	Environment *environment.EnvironmentManagerService
	// Multiplayer 职责：联机控制链路服务；使用：联机查询与房间操作；边界：不处理账号登录与服务器地址。
	Multiplayer *multiplayer.MultiplayerService
	// Logs 职责：系统日志查询与健康服务；使用：系统日志只读工具；边界：不执行删除、导出或打开目录等副作用操作。
	Logs *system.LogService
	// SystemEnvironment 职责：游戏安装目录校验与游戏本体启动服务；使用：open_game 工具；边界：不处理资源库 Mod、蓝图或存档管理。
	SystemEnvironment *system.EnvironmentService
	// Forum 职责：社区论坛业务服务；使用：论坛帖子/回复只读查询与帖子/评论回复写入；边界：不执行发帖、举报、删除或本地文件操作。
	Forum *forum.ForumService
	// Market 职责：社区资源市场业务服务；使用：资源市场筛选查询只读工具；边界：仅调用登录态查询方法，不执行发布、下载或治理操作。
	Market *market.MarketService
	// Seed 职责：地图种子原生计算服务；使用：种子搜索与查询工具；边界：不读取文件或数据库。
	Seed *seed.Service
}

// AgentService 是暴露给 Wails 的 AI 助手服务。
// 职责：管理配置、内存会话缓存与 SQLite 持久化、后台对话循环、插件运行时 与异步蓝图任务。
// 边界：会话写入经 agent/store 落库；蓝图任务和运行上下文仍为进程内状态；注册阶段不访问数据库、不挂载插件。
type AgentService struct {
	contextHost          contextHost                     // 宿主独立管理的上下文状态。
	feedback             atomic.Pointer[companion.State] // 只读伴随输出，发布后不修改。
	companionSlot        atomic.Pointer[planningSlot]    // 未显式配置时始终为空。
	activeChat, lastChat string                          // 前台会话及切离后的最近会话，由 mu 保护。
	proposals            map[string]int64                // 待审批操作与过期时间，由 mu 保护。
	// dshAccount 管理独立账号操作，退出时取消浏览器等待，不影响本地模型。
	dshAccount dsh.Manager
	// local 托管本地模型，供会话按需借用，退出时关闭。
	local localmodel.Manager
	// configBusy 职责：在配置切换期间拒绝并发修改；使用：模型和权限更新；边界：不持锁访问 SQLite。
	configBusy atomic.Bool
	// Deps 职责：保存注入的业务服务指针；使用：工具 Handler；边界：不作为 Wails 方法暴露。
	Deps Dependencies
	// mu 职责：保护会话集合、全局运行槽位与加载状态；使用：会话读写与运行状态切换；边界：网络与工具调用不持锁。
	mu sync.Mutex
	// sessions 职责：保存会话内存缓存；使用：按 ID 查询，首次访问由 ensureSessionsLoadedLocked 从 SQLite 恢复；边界：最多 DefaultMaxSessions 个。
	sessions map[string]*sessionState
	// assistantScopes 供插件无锁复核不可变会话归属，删除时同步撤销。
	assistantScopes sync.Map
	// sessionsLoaded 职责：标识内存会话是否已从 SQLite 恢复；使用：避免重复加载覆盖运行中状态；边界：由 mu 保护。
	sessionsLoaded bool
	// order 职责：保存会话创建顺序；使用：列表排序与上限淘汰；边界：不包含已删除会话。
	order []string
	// runningID 职责：当前运行会话 ID；使用：全局单飞控制；边界：空表示无会话运行。
	runningID string
	// kernel 职责：原子持有运行时；使用：直接调用及事件转发；边界：只在配置就绪后装配。
	kernel atomic.Pointer[agentHarness]
	// initializing 让并发首次调用等待相同实例，初始化在会话锁外进行。
	initializing chan struct{}
	// control 职责：管理游戏动作和撤销代次；使用：审批与急停；边界：不在锁内调用数据库和游戏桥。
	control gameControl
	// 会话冷热交接。loading 只合并首次查询，writer 独占 SQLite 历史写回。
	loading    chan struct{}
	writer     *store.Writer
	generation uint64               // 聊天代次高水位，时钟回退也保持单调。
	coord      coordinator.Sessions // 所有会话的任务生命周期及黑板。
	// changes 只在当前短临界区内生成，锁外按修订顺序发送。
	changes       []sessionChange
	dispatchDone  chan struct{}  // 当前转发批次全部完成时关闭。
	deletions     sync.WaitGroup // 退出前等待已受理的删除屏障。
	planningCalls sync.WaitGroup // 退出时等待已接收的规划控制命令。
	shutdownDone  chan struct{}  // 合并并发退出请求。
	// permissionVersion 职责：执行权限配置版本；使用：权限保存后清理提示词缓存；边界：仅进程内递增。
	permissionVersion atomic.Uint64
	// permissionConfig 职责：缓存一次完整权限读取；使用：单项配置或事务变更后失效；边界：不缓存模型或账号凭据。
	permissionConfig atomic.Pointer[permissionConfig]
	// promptCacheMu 职责：保护系统提示词缓存；使用：PromptBuilder 读写缓存；边界：不与会话锁嵌套。
	promptCacheMu sync.Mutex
	// promptCache 职责：按用户、会话与权限/可见性版本缓存动态系统提示词；使用：避免每轮重复拼接；边界：不返回前端、不跨用户共享。
	promptCache map[string]cachedSystemPrompt
	// lastError 职责：最近一次配置、运行或会话持久化错误；使用：状态展示；边界：不包含密钥。
	lastError string
	// idSeq 职责：生成进程内唯一标识；使用：会话、消息、任务 ID；边界：进程重启后重新计数。
	idSeq atomic.Uint64
	// tasks 职责：管理异步蓝图任务；使用：蓝图工具；边界：受 tasks.mu 保护。
	tasks blueprintTaskStore
	// seedTasks 职责：管理异步种子搜索/查询任务；使用：种子工具与任务卡片；边界：受 seedTasks.mu 保护。
	seedTasks seedTaskStore
	// noticeMu 职责：保护任务归属与终态通知去重元数据；使用：通知路由与自动恢复；边界：不与会话锁嵌套。
	noticeMu sync.Mutex
	// noticeRecords 职责：按任务 ID 保存创建会话归属与终态处理标记；使用：过期后仍能路由通知；边界：有界保留。
	noticeRecords map[string]*taskNoticeRecord
	// noticeOrder 职责：任务通知归属元数据保留顺序；使用：容量裁剪；边界：不包含蓝图内容。
	noticeOrder []string
	// planMu 职责：保护蓝图量化方案缓存；使用：solve_production 登记与后台生成读取；边界：不与会话锁或 tasks 锁嵌套。
	planMu sync.Mutex
	// plans 职责：按 planId 保存最近求解结果副本；使用：构造生成请求；边界：仅进程内，最多 16 个，不发送给模型。
	plans map[string]cachedProductionPlan
	// planOrder 职责：方案缓存创建顺序；使用：容量淘汰最旧方案；边界：删除时同步移除。
	planOrder []string
	// closed 职责：标识服务是否已关闭；使用：拒绝关闭后的新运行；边界：由 mu 保护。
	closed bool
}

// GetBlueprintTask 返回指定异步蓝图任务摘要。
// 使用：聊天页收到 agent:taskUpdated 后刷新任务卡片；边界：任务不存在或已过期返回错误。
func (s *AgentService) GetBlueprintTask(taskID string) (BlueprintTaskDTO, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return BlueprintTaskDTO{}, errors.New("任务 ID 不能为空")
	}
	task, ok := s.tasks.get(id)
	s.processRetiredTasks()
	if !ok {
		return BlueprintTaskDTO{}, errors.New("蓝图任务不存在或已过期")
	}
	return task.taskDTO(), nil
}

// ListBlueprintTasks 返回当前内存中的异步蓝图任务列表。
// 使用：聊天页挂载或激活时恢复任务卡片；边界：最多 MaxBlueprintTasks 条，不含完整蓝图。
func (s *AgentService) ListBlueprintTasks() []BlueprintTaskDTO {
	tasks := s.tasks.list()
	s.processRetiredTasks()
	result := make([]BlueprintTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		result = append(result, task.taskDTO())
	}
	return result
}

// Shutdown 职责：封闭入口并按依赖逆序停止生产者；使用：应用关闭；边界：独立四秒预算排空会话写回，最后卸载 Harness。
// 逻辑流：拒绝新工作并取消所有会话，等待生产者与删除屏障，排空历史写回后再释放执行环境。
func (s *AgentService) Shutdown() {
	s.mu.Lock()
	if s.closed {
		done := s.shutdownDone
		s.mu.Unlock()
		if done != nil {
			<-done
		}
		return
	}
	s.closed = true
	s.shutdownDone = make(chan struct{})
	defer close(s.shutdownDone)
	var cancels []context.CancelFunc
	var states []*sessionState
	for _, state := range s.sessions {
		states = append(states, state)
		if state.cancel != nil {
			cancels = append(cancels, state.cancel)
		}
	}
	initializing, loading := s.initializing, s.loading
	s.mu.Unlock()
	s.contextLifecycle("close", "")
	s.control.stop()
	for _, cancel := range cancels {
		cancel()
	}
	if loading != nil {
		<-loading
	}
	if initializing != nil {
		<-initializing
	}
	s.coord.Shutdown()
	for _, state := range states {
		state.runs.Wait()
	}
	s.deletions.Wait()
	s.planningCalls.Wait()
	s.mu.Lock()
	done, w := s.dispatchDone, s.writer
	s.mu.Unlock()
	if done != nil {
		<-done
	}
	if w != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		err := w.Shutdown(ctx)
		cancel()
		if err != nil {
			s.mu.Lock()
			s.lastError = "会话写回未完成：" + err.Error()
			s.mu.Unlock()
			systemHelper.RecordFailure("agent", "session", "shutdown", "会话写回未完成", err, nil)
		}
	}
	if host := s.kernel.Load(); host != nil {
		host.close()
	}
	s.dshAccount.Stop(true)
	for _, taskID := range s.tasks.cancelAll() {
		s.emitTaskUpdated(taskID)
	}
	for _, taskID := range s.seedTasks.cancelAll() {
		s.emitSeedTaskUpdated(taskID)
	}
	s.processRetiredTasks()
	s.processRetiredSeedTasks()
	_ = s.local.Stop(true)
	s.clearPromptCache()
}
