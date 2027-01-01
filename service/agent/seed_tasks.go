package agent

// 文件职责：实现异步种子查询任务的内存存储、进度更新、终态快照、取消、过期清理与任务状态映射。
// 使用：种子适配器通过宿主创建任务；task_notices.go 统一处理会话通知归属。
// 边界：任务仅保存在进程内，不持久化；结果只保存受限 JSON 摘要，不保存原始星图或 Worker 对象。

import (
	seedtools "DysonSphereBox/agent/tools/seed"
	"context"
	"encoding/json"
	"time"

	agentConstant "DysonSphereBox/agent/constant"
	agentTasks "DysonSphereBox/agent/tasks"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// seedTask 描述一个异步种子任务的内存状态。
type seedTask struct {
	// ID 职责：任务标识；使用：与前端任务卡片；边界：进程内唯一，前缀 seed_。
	ID string
	// Kind 职责：任务种类；使用：区分区间搜索和单种子查询；边界：seedSearch/seedQuery。
	Kind string
	// Status 职责：任务状态；使用：展示与 映射；边界：queued/running/succeeded/failed/canceled。
	Status string
	// Message 职责：可读进度或结果说明；使用：展示；边界：不包含大对象。
	Message string
	// Summary 职责：结果摘要；使用：前端卡片与任务视图；边界：可为空。
	Summary string
	// Progress 职责：结构化进度；使用：任务卡片与 get_seed_task；边界：只含数值和短文本。
	Progress seedtools.Progress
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

	// Revision 职责：状态修订号；使用：通知去重；边界：每次有效更新递增。
	Revision int64
	// ProtocolFailed 职责：是否内部/协议异常；使用：映射为 failed 而非业务 completed(isError)；边界：默认 false。
	ProtocolFailed bool
	// TerminalSnapshot 职责：首次终态冻结快照；使用：终态不可变；边界：成功后不再改。
	TerminalSnapshot *taskTerminalSnapshot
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

func seedTaskProgressOrZero(progress seedtools.Progress) seedtools.Progress {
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
	if task.Kind == agentConstant.SeedTaskKindSearch || task.Progress != (seedtools.Progress{}) {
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
		snapshot.Status = agentTasks.TaskCancelled
		snapshot.StatusMessage = task.Message
		snapshot.ResultText = string(task.Result)
	case agentConstant.TaskFailed:
		if task.ProtocolFailed {
			snapshot.Status = agentTasks.TaskFailed
			snapshot.StatusMessage = task.Message
			snapshot.ErrorCode = -32603
			snapshot.ErrorMessage = task.Message
		} else {
			snapshot.Status = agentTasks.TaskCompleted
			snapshot.StatusMessage = task.Message
			snapshot.ResultText = string(summary)
			snapshot.ResultIsError = true
		}
	case agentConstant.TaskSucceeded:
		snapshot.Status = agentTasks.TaskCompleted
		snapshot.StatusMessage = task.Message
		if len(task.Result) > 0 {
			snapshot.ResultText = string(task.Result)
		} else {
			snapshot.ResultText = string(summary)
		}
	default:
		snapshot.Status = agentTasks.TaskWorking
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
	if task.TerminalSnapshot == nil {
		task.TerminalSnapshot = buildSeedTerminalSnapshot(*task)
	}
}

func (task seedTask) toTaskDetailed() agentTasks.TaskDetailed {
	ttlMs := int64(agentConstant.SeedTaskTTLSeconds) * 1000
	detailed := agentTasks.TaskDetailed{
		TaskID:         task.ID,
		CreatedAt:      task.CreatedAt,
		LastUpdatedAt:  task.UpdatedAt,
		TTLMs:          &ttlMs,
		PollIntervalMs: agentConstant.SeedTaskPollIntervalMs,
	}
	snapshot := task.TerminalSnapshot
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
	detailed.Status = agentTasks.TaskWorking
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

// emitSeedTaskUpdated 通知前端种子任务变化，并通过内存回调传递状态。
// 使用：任务创建、进度更新、终态与淘汰清理后调用；边界：载荷只含 taskId，运行上下文缺失时前端事件静默忽略。
func (s *AgentService) emitSeedTaskUpdated(taskID string) {
	if task, changed := s.seedTasks.claimNotification(taskID); changed {
		s.pushSeedTaskNotification(task)
	}
	s.processRetiredSeedTasks()
	if core.GLOBAL.RuntimeContext != nil {
		runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventSeedTaskUpdated, map[string]string{"taskId": taskID})
	}
}

func (s *AgentService) pushSeedTaskNotification(task seedTask) {
	if task.ID == "" {
		return
	}
	s.handleTaskNotification(context.Background(), task.toTaskDetailed())
}

func (s *AgentService) processRetiredSeedTasks() {
	for _, task := range s.seedTasks.takeRetired() {
		if task.NotifiedTerminal {
			continue
		}
		if task.TerminalSnapshot == nil {
			finalizeSeedTerminalLocked(&task)
		}
		task.NotifiedTerminal = true
		s.pushSeedTaskNotification(task)
		if core.GLOBAL.RuntimeContext != nil {
			runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventSeedTaskUpdated, map[string]string{"taskId": task.ID})
		}
	}
}
