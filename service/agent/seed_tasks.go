package agent

// 文件职责：实现异步种子查询任务的内存存储、进度更新、终态快照、取消、过期清理与 MCP Tasks 映射。
// 使用：tools_seed.go 创建/更新任务；tasks_mcp.go 统一处理 MCP tasks/get|cancel 与订阅归属。
// 边界：任务仅保存在进程内，不持久化；结果只保存受限 JSON 摘要，不保存原始星图或 Worker 对象。

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// seedTaskProgress 描述种子任务可展示的阶段和区间搜索进度。
type seedTaskProgress struct {
	// Stage 职责：任务阶段；使用：查询任务提示生成/筛选；边界：搜索任务可留空。
	Stage string `json:"stage,omitempty"`
	// StartSeed 职责：区间起始八位种子；使用：搜索进度；边界：仅搜索任务。
	StartSeed string `json:"startSeed,omitempty"`
	// EndSeed 职责：区间结束八位种子；使用：搜索进度；边界：仅搜索任务。
	EndSeed string `json:"endSeed,omitempty"`
	// NextSeed 职责：首个尚未确认的八位种子；使用：搜索进度；边界：取消时保留。
	NextSeed string `json:"nextSeed,omitempty"`
	// Queried 职责：已确认种子数量；使用：进度；边界：非负。
	Queried int `json:"queried"`
	// Total 职责：区间总种子数量；使用：进度；边界：非负。
	Total int `json:"total"`
	// MatchedSeedCount 职责：命中种子总数；使用：进度；边界：非负。
	MatchedSeedCount int `json:"matchedSeedCount"`
	// RetainedHitCount 职责：已保留命中种子数量；使用：进度；边界：非负且不超过保留上限。
	RetainedHitCount int `json:"retainedHitCount"`
	// Truncated 职责：命中或结果是否被裁剪；使用：进度；边界：布尔。
	Truncated bool `json:"truncated"`
}

// seedTask 描述一个异步种子任务的内存状态。
type seedTask struct {
	// ID 职责：任务标识；使用：MCP 与前端任务卡片；边界：进程内唯一，前缀 seed_。
	ID string
	// Kind 职责：任务种类；使用：区分区间搜索和单种子查询；边界：seedSearch/seedQuery。
	Kind string
	// Status 职责：任务状态；使用：展示与 MCP 映射；边界：queued/running/succeeded/failed/canceled。
	Status string
	// Message 职责：可读进度或结果说明；使用：展示；边界：不包含大对象。
	Message string
	// Summary 职责：结果摘要；使用：前端卡片与任务视图；边界：可为空。
	Summary string
	// Progress 职责：结构化进度；使用：任务卡片与 get_seed_task；边界：只含数值和短文本。
	Progress seedTaskProgress
	// Result 职责：最终结果 JSON；使用：任务终态快照；边界：取消区间搜索时可包含部分结果。
	Result json.RawMessage
	// Canceled 职责：取消已请求；使用：后台任务决定终态；边界：区间搜索先收集部分结果再进入终态。
	Canceled bool
	// CreatedAt 职责：创建时间毫秒；使用：排序/TTL；边界：服务端时间。
	CreatedAt int64
	// UpdatedAt 职责：最近更新时间毫秒；使用：展示/TTL/通知合并；边界：每次有效更新刷新。
	UpdatedAt int64
	// FinishedAt 职责：终态时间毫秒；使用：TTL；边界：非终态为 0。
	FinishedAt int64
	// OwnerSessionID 职责：创建任务的聊天会话标识；使用：终态通知路由；边界：进程内标识。
	OwnerSessionID string
	// OwnerMCPID 职责：创建任务的 MCP 会话归属；使用：tasks/get|cancel 与订阅校验；边界：进程内标识。
	OwnerMCPID string
	// Revision 职责：状态修订号；使用：通知去重；边界：每次有效更新递增。
	Revision int64
	// ProtocolFailed 职责：是否内部/协议异常；使用：MCP 映射为 failed 而非业务 completed(isError)；边界：默认 false。
	ProtocolFailed bool
	// MCPTerminal 职责：首次终态冻结快照；使用：MCP 终态不可变；边界：成功后不再改。
	MCPTerminal *taskTerminalSnapshot
	// NotifiedRevision 职责：已通知修订号；使用：进度通知去重；边界：相同修订不重复推送。
	NotifiedRevision int64
	// NotifiedTerminal 职责：是否已通知终态；使用：防止重复终态通知；边界：终态只发一次。
	NotifiedTerminal bool
	// cancel 职责：取消后台 goroutine 的上下文函数；使用：任务取消、淘汰、应用关闭；边界：不持久化。
	cancel context.CancelFunc
	// done 职责：通知后台任务已收尾；使用：取消工具等待部分结果；边界：由后台任务关闭。
	done <-chan struct{}
}

func (task *seedTask) terminal() bool {
	return task.Status == agentConstant.TaskSucceeded || task.Status == agentConstant.TaskFailed || task.Status == agentConstant.TaskCanceled
}

func seedTaskProgressOrZero(progress seedTaskProgress) seedTaskProgress {
	if progress.Total < 0 {
		progress.Total = 0
	}
	if progress.Queried < 0 {
		progress.Queried = 0
	}
	if progress.Queried > progress.Total && progress.Total > 0 {
		progress.Queried = progress.Total
	}
	if progress.MatchedSeedCount < 0 {
		progress.MatchedSeedCount = 0
	}
	if progress.RetainedHitCount < 0 {
		progress.RetainedHitCount = 0
	}
	return progress
}

func seedTaskView(task seedTask) map[string]any {
	view := map[string]any{
		"taskId":    task.ID,
		"kind":      task.Kind,
		"status":    task.Status,
		"message":   task.Message,
		"createdAt": task.CreatedAt,
		"updatedAt": task.UpdatedAt,
	}
	if task.Summary != "" {
		view["summary"] = task.Summary
	}
	if task.Kind == agentConstant.SeedTaskKindSearch || task.Progress != (seedTaskProgress{}) {
		view["progress"] = task.Progress
	}
	if task.FinishedAt > 0 {
		view["finishedAt"] = task.FinishedAt
	}
	if len(task.Result) > 0 {
		var result any
		if err := json.Unmarshal(task.Result, &result); err == nil {
			view["result"] = result
		}
	}
	if task.Status == agentConstant.TaskFailed || task.ProtocolFailed {
		view["error"] = map[string]any{
			"code":    "SEED_TASK_FAILED",
			"message": task.Message,
		}
	}
	return view
}

func (task seedTask) taskView() map[string]any {
	return seedTaskView(task)
}

func buildSeedTerminalSnapshot(task seedTask) *taskTerminalSnapshot {
	updatedAt := task.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = time.Now().UnixMilli()
	}
	snapshot := &taskTerminalSnapshot{UpdatedAt: updatedAt}
	summary, _ := json.Marshal(seedTaskView(task))
	switch task.Status {
	case agentConstant.TaskCanceled:
		snapshot.Status = agentMCP.TaskCancelled
		snapshot.StatusMessage = task.Message
		snapshot.ResultText = string(task.Result)
	case agentConstant.TaskFailed:
		if task.ProtocolFailed {
			snapshot.Status = agentMCP.TaskFailed
			snapshot.StatusMessage = task.Message
			snapshot.ErrorCode = -32603
			snapshot.ErrorMessage = task.Message
		} else {
			snapshot.Status = agentMCP.TaskCompleted
			snapshot.StatusMessage = task.Message
			snapshot.ResultText = string(summary)
			snapshot.ResultIsError = true
		}
	case agentConstant.TaskSucceeded:
		snapshot.Status = agentMCP.TaskCompleted
		snapshot.StatusMessage = task.Message
		if len(task.Result) > 0 {
			snapshot.ResultText = string(task.Result)
		} else {
			snapshot.ResultText = string(summary)
		}
	default:
		snapshot.Status = agentMCP.TaskWorking
		snapshot.StatusMessage = task.Message
	}
	return snapshot
}

func finalizeSeedTerminalLocked(task *seedTask) {
	if !task.terminal() {
		return
	}
	if task.FinishedAt == 0 {
		task.FinishedAt = task.UpdatedAt
	}
	if task.MCPTerminal == nil {
		task.MCPTerminal = buildSeedTerminalSnapshot(*task)
	}
}

// seedTaskStore 管理内存种子任务集合。
// 使用：AgentService.seedTasks；边界：容量与 TTL 由 constant/agent 常量控制。
type seedTaskStore struct {
	mu      sync.Mutex
	tasks   map[string]*seedTask
	order   []string
	retired []seedTask
}

func (store *seedTaskStore) retiredCopyLocked(task *seedTask, reason string) {
	if !task.terminal() {
		now := time.Now().UnixMilli()
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		task.Message = reason
		task.UpdatedAt = now
		task.Revision++
	}
	if task.cancel != nil {
		cancel := task.cancel
		task.cancel = nil
		cancel()
	}
	finalizeSeedTerminalLocked(task)
	store.retired = append(store.retired, *task)
	if len(store.retired) > agentConstant.TaskNoticeRetention {
		store.retired = store.retired[len(store.retired)-agentConstant.TaskNoticeRetention:]
	}
}

func (store *seedTaskStore) cleanupLocked(now int64) {
	ttlMs := int64(agentConstant.SeedTaskTTLSeconds) * 1000
	for id, task := range store.tasks {
		base := task.UpdatedAt
		if task.FinishedAt > 0 {
			base = task.FinishedAt
		}
		if now-base > ttlMs {
			store.retiredCopyLocked(task, "种子任务已过期")
			delete(store.tasks, id)
		}
	}
	kept := store.order[:0]
	for _, id := range store.order {
		if _, ok := store.tasks[id]; ok {
			kept = append(kept, id)
		}
	}
	store.order = kept
}

func (store *seedTaskStore) add(task *seedTask) {
	now := time.Now().UnixMilli()
	task.CreatedAt, task.UpdatedAt = now, now
	task.Revision = 1
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.tasks == nil {
		store.tasks = make(map[string]*seedTask)
	}
	store.cleanupLocked(now)
	for len(store.order) >= agentConstant.MaxSeedTasks {
		oldest := store.order[0]
		store.order = store.order[1:]
		if oldTask, ok := store.tasks[oldest]; ok {
			store.retiredCopyLocked(oldTask, "任务已被新的种子任务淘汰")
			delete(store.tasks, oldest)
		}
	}
	store.tasks[task.ID] = task
	store.order = append(store.order, task.ID)
}

func (store *seedTaskStore) get(id string) (seedTask, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.cleanupLocked(time.Now().UnixMilli())
	task, ok := store.tasks[id]
	if !ok {
		return seedTask{}, false
	}
	view := *task
	return view, true
}

func (store *seedTaskStore) update(id string, fn func(task *seedTask)) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok {
		return false
	}
	if task.terminal() {
		return false
	}
	fn(task)
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	if task.terminal() {
		finalizeSeedTerminalLocked(task)
	}
	return true
}

func (store *seedTaskStore) complete(id string, result json.RawMessage, summary string, message string, progress *seedTaskProgress) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok || task.terminal() {
		return false
	}
	if len(result) > 0 {
		copied := make(json.RawMessage, len(result))
		copy(copied, result)
		task.Result = copied
	}
	task.Status = agentConstant.TaskSucceeded
	task.Message = message
	if progress != nil {
		task.Progress = seedTaskProgressOrZero(*progress)
	}
	if task.Canceled {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子搜索，已保留部分结果"
		task.Progress.Stage = "canceled"
	}
	if summary != "" {
		task.Summary = summary
	}
	if task.Kind == agentConstant.SeedTaskKindQuery {
		task.Progress.Stage = "completed"
	}
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	finalizeSeedTerminalLocked(task)
	return true
}

func (store *seedTaskStore) fail(id string, message string, protocol bool) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok || task.terminal() {
		return false
	}
	task.Status = agentConstant.TaskFailed
	task.Message = message
	task.ProtocolFailed = protocol
	if task.Canceled {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子搜索，未能取回部分结果：" + message
		task.ProtocolFailed = false
		task.Progress.Stage = "canceled"
	}
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	finalizeSeedTerminalLocked(task)
	return true
}

func (store *seedTaskStore) cancel(id string) (bool, bool) {
	store.mu.Lock()
	task, ok := store.tasks[id]
	if !ok {
		store.mu.Unlock()
		return false, false
	}
	if task.terminal() || task.Canceled {
		store.mu.Unlock()
		return true, false
	}
	now := time.Now().UnixMilli()
	task.Canceled = true
	task.Message = "正在整理已命中的种子"
	task.UpdatedAt = now
	task.Revision++
	cancel := task.cancel
	task.cancel = nil
	if task.Kind != agentConstant.SeedTaskKindSearch || task.done == nil {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子任务"
		task.FinishedAt = now
		finalizeSeedTerminalLocked(task)
	}
	store.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true, true
}

func (store *seedTaskStore) cancelAll() []string {
	store.mu.Lock()
	defer store.mu.Unlock()
	now := time.Now().UnixMilli()
	canceled := make([]string, 0)
	for id, task := range store.tasks {
		if task.terminal() {
			continue
		}
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		task.Message = "应用正在关闭，种子任务已取消"
		task.UpdatedAt = now
		task.FinishedAt = now
		task.Revision++
		if task.cancel != nil {
			cancel := task.cancel
			task.cancel = nil
			cancel()
		}
		finalizeSeedTerminalLocked(task)
		canceled = append(canceled, id)
	}
	return canceled
}

func (store *seedTaskStore) takeRetired() []seedTask {
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.retired) == 0 {
		return nil
	}
	result := make([]seedTask, len(store.retired))
	copy(result, store.retired)
	store.retired = nil
	return result
}

func (store *seedTaskStore) claimNotification(id string) (seedTask, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok {
		return seedTask{}, false
	}
	if task.NotifiedTerminal {
		return seedTask{}, false
	}
	if task.Revision <= task.NotifiedRevision {
		return seedTask{}, false
	}
	task.NotifiedRevision = task.Revision
	if task.MCPTerminal != nil {
		task.NotifiedTerminal = true
	}
	return *task, true
}

func (store *seedTaskStore) list() []seedTask {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.cleanupLocked(time.Now().UnixMilli())
	result := make([]seedTask, 0, len(store.order))
	for _, id := range store.order {
		if task, ok := store.tasks[id]; ok {
			result = append(result, *task)
		}
	}
	return result
}

func (task seedTask) toTaskDetailed() agentMCP.TaskDetailed {
	ttlMs := int64(agentConstant.SeedTaskTTLSeconds) * 1000
	detailed := agentMCP.TaskDetailed{
		TaskID:         task.ID,
		CreatedAt:      task.CreatedAt,
		LastUpdatedAt:  task.UpdatedAt,
		TTLMs:          &ttlMs,
		PollIntervalMs: agentConstant.SeedTaskPollIntervalMs,
	}
	snapshot := task.MCPTerminal
	if snapshot == nil && task.terminal() {
		snapshot = buildSeedTerminalSnapshot(task)
	}
	if snapshot != nil {
		detailed.Status = snapshot.Status
		detailed.StatusMessage = snapshot.StatusMessage
		if snapshot.UpdatedAt > 0 {
			detailed.LastUpdatedAt = snapshot.UpdatedAt
		}
		detailed.ResultText = snapshot.ResultText
		detailed.ResultIsError = snapshot.ResultIsError
		detailed.ErrorCode = snapshot.ErrorCode
		detailed.ErrorMessage = snapshot.ErrorMessage
		return detailed
	}
	detailed.Status = agentMCP.TaskWorking
	detailed.StatusMessage = task.Message
	return detailed
}

func (task seedTask) taskDTO() SeedTaskDTO {
	return SeedTaskDTO{
		TaskID:     task.ID,
		Kind:       task.Kind,
		Status:     task.Status,
		Message:    task.Message,
		Summary:    task.Summary,
		Progress:   SeedTaskProgressDTO(task.Progress),
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		FinishedAt: task.FinishedAt,
	}
}

// emitSeedTaskUpdated 通知前端种子任务变化，并通过 MCP 订阅流推送状态通知。
// 使用：任务创建、进度更新、终态与淘汰清理后调用；边界：载荷只含 taskId，运行上下文缺失时前端事件静默忽略。
func (s *AgentService) emitSeedTaskUpdated(taskID string) {
	if task, changed := s.seedTasks.claimNotification(taskID); changed {
		s.pushSeedTaskNotification(task)
	}
	s.processRetiredSeedTasks()
	if !delegatedSessionID(s.taskSessionOwner(taskID)) && core.GLOBAL.RuntimeContext != nil {
		runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventSeedTaskUpdated, map[string]string{"taskId": taskID})
	}
}

func (s *AgentService) pushSeedTaskNotification(task seedTask) {
	if task.ID == "" {
		return
	}
	s.hostMu.Lock()
	host := s.host
	s.hostMu.Unlock()
	if host == nil {
		return
	}
	_ = host.NotifyTask(context.Background(), task.ID, task.toTaskDetailed())
}

func (s *AgentService) processRetiredSeedTasks() {
	for _, task := range s.seedTasks.takeRetired() {
		if task.NotifiedTerminal {
			continue
		}
		if task.MCPTerminal == nil {
			finalizeSeedTerminalLocked(&task)
		}
		task.NotifiedTerminal = true
		s.pushSeedTaskNotification(task)
		if !delegatedSessionID(task.OwnerSessionID) && core.GLOBAL.RuntimeContext != nil {
			runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventSeedTaskUpdated, map[string]string{"taskId": task.ID})
		}
	}
}
