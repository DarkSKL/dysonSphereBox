package agent

// 文件职责：实现异步蓝图任务的内存存储、生命周期更新、取消与过期清理。
// 使用：蓝图工具通过宿主回调启动、查询、取消与保存。
// 边界：任务仅保存在进程内，不持久化；不保存 quant plan 到任务对象；完整蓝图文本仅保存在任务内存中供保存/重试。

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	agentConstant "DysonSphereBox/agent/constant"
	agentTasks "DysonSphereBox/agent/tasks"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// blueprintTask 描述一个异步蓝图生成任务的内存状态。
// 使用：blueprintTaskStore 保存与更新；边界：字段访问必须持有 blueprintTaskStore.mu。
type blueprintTask struct {
	// cancel 职责：终止实际生成任务；使用：撤权、取消和淘汰；边界：只在任务锁外调用。
	cancel context.CancelFunc
	// ID 职责：任务标识；使用：查询、取消、保存与事件载荷；边界：进程内唯一。
	ID string
	// PlanID 职责：来源量化方案指纹；使用：生成请求与结果溯源；边界：不保存完整 plan。
	PlanID string
	// Name 职责：蓝图名称；使用：生成请求与默认保存名；边界：可自动生成。
	Name string
	// SaveName 职责：保存名称；使用：生成完成后自动保存；边界：为空表示不自动保存。
	SaveName string
	// ParentID 职责：蓝图库父目录；使用：自动保存与手动保存；边界：为空表示根目录。
	ParentID string
	// Mode 职责：生成模式 1..4；使用：生成请求；边界：创建时校验。
	Mode int
	// Density 职责：布局密度 standard/dense；使用：生成请求；边界：创建时校验。
	Density string
	// Status 职责：任务状态；使用：前端与模型展示；边界：见 agent/constant 任务状态常量。
	Status string
	// Message 职责：可读进度或结果说明；使用：展示；边界：不包含完整蓝图文本。
	Message string
	// SaveError 职责：最近一次保存失败原因；使用：保存失败重试；边界：保存成功后清空。
	SaveError string
	// Warnings 职责：生成警告摘要；使用：结果展示；边界：最多保留 20 条。
	Warnings []string
	// BuildingCount 职责：生成建筑数量；使用：结果摘要；边界：生成成功前为 0。
	BuildingCount int
	// Areas 职责：生成区域数量；使用：结果摘要；边界：生成成功前为 0。
	Areas int
	// BlueprintLength 职责：完整蓝图文本字节数；使用：结果摘要；边界：不返回蓝图文本。
	BlueprintLength int
	// SourcePlanID 职责：生成结果记录的来源方案指纹；使用：结果摘要；边界：来自 build.Result。
	SourcePlanID string
	// Blueprint 职责：完整蓝图编码；使用：保存与失败重试；边界：最大 MaxBlueprintBytes，不进入模型上下文。
	Blueprint string
	// Saved 职责：是否已成功保存到资源库；使用：结果展示；边界：保存成功才为 true。
	Saved bool
	// BlueprintItemID 职责：保存后的资源库蓝图条目 ID；使用：结果展示；边界：未保存时为空。
	BlueprintItemID string
	// Canceled 职责：是否已请求取消；使用：后台 goroutine 丢弃结果；边界：取消后不可恢复。
	Canceled bool
	// CreatedAt 职责：创建时间戳（毫秒）；使用：排序与过期判断；边界：服务端时间。
	CreatedAt int64
	// UpdatedAt 职责：最近更新时间戳（毫秒）；使用：排序与过期判断；边界：每次更新刷新。
	UpdatedAt int64
	// FinishedAt 职责：终态时间戳（毫秒）；使用：TTL 过期判断；边界：非终态为 0。
	FinishedAt int64
	// OwnerSessionID 职责：创建任务的聊天会话标识；使用：终态通知路由与自动恢复；边界：进程内标识。
	OwnerSessionID string

	// Revision 职责：任务状态修订号；使用：通知去重与进度合并；边界：每次有效变更递增。
	Revision int64
	// ProtocolFailed 职责：标记内部/协议异常；使用：将 failed 映射为 failed 而非业务 completed(isError)；边界：默认 false。
	ProtocolFailed bool
	// TerminalSnapshot 职责：首次进入终态时冻结的终态快照；使用：保证 Tasks终态不可变；边界：保存重试不修改该快照。
	TerminalSnapshot *taskTerminalSnapshot
	// NotifiedRevision 职责：已触发通知的修订号；使用：按 revision 去重；边界：相同修订不重复推送。
	NotifiedRevision int64
	// NotifiedTerminal 职责：是否已触发终态通知；使用：防止终态重复或保存重试后重发；边界：终态只发一次。
	NotifiedTerminal bool
}

// taskTerminalSnapshot 冻结任务首次终态时的 表示。
// 使用：任务查询与通知；边界：记录摘要 JSON 与协议错误，不保存完整蓝图文本。
type taskTerminalSnapshot struct {
	Status        string
	StatusMessage string
	ResultText    string
	ResultIsError bool
	ErrorCode     int64
	ErrorMessage  string
	UpdatedAt     int64
}

// terminal 判断任务是否已进入终态。
// 使用：取消、过期清理与更新保护；边界：succeeded/failed/canceled 为终态。
func (task *blueprintTask) terminal() bool {
	return task.Status == agentConstant.TaskSucceeded || task.Status == agentConstant.TaskFailed || task.Status == agentConstant.TaskCanceled
}

// blueprintTaskStore 管理内存蓝图任务集合。
// 使用：AgentService.tasks；边界：容量与 TTL 由 agent/constant 常量限制。
type blueprintTaskStore struct {
	// mu 职责：保护任务集合；使用：全部读写方法；边界：不调用外部服务或事件发送。
	mu sync.Mutex
	// tasks 职责：任务索引；使用：按 ID 查询；边界：最多 MaxBlueprintTasks 个。
	tasks map[string]*blueprintTask
	// order 职责：创建顺序；使用：容量淘汰最旧任务；边界：删除时同步移除。
	order []string
	// retired 职责：因过期或淘汰而移除、仍待通知清理的任务副本；使用：AgentService 消费；边界：有界队列，不保存蓝图文本。
	retired []blueprintTask
	// releases 只在本次临界区内暂存取消函数，退出临界区立即释放。
	releases []context.CancelFunc
}

// buildTerminalSnapshot 构造任务终态快照。
// 使用：任务首次进入终态时调用；边界：仅含摘要，不含完整蓝图文本。
func buildTerminalSnapshot(task blueprintTask) *taskTerminalSnapshot {
	updatedAt := task.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = time.Now().UnixMilli()
	}
	snapshot := &taskTerminalSnapshot{UpdatedAt: updatedAt}
	summary, _ := json.Marshal(task.taskView())
	switch task.Status {
	case agentConstant.TaskCanceled:
		snapshot.Status = agentTasks.TaskCancelled
		snapshot.StatusMessage = task.Message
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
		snapshot.ResultText = string(summary)
		snapshot.ResultIsError = task.SaveError != ""
	default:
		snapshot.Status = agentTasks.TaskWorking
		snapshot.StatusMessage = task.Message
	}
	return snapshot
}

// finalizeTerminalLocked 在任务进入终态时补齐时间戳并冻结终态快照。
// 使用：Store 写入路径持有锁时调用；边界：已有快照时不覆盖，保证终态不可变。
func finalizeTerminalLocked(task *blueprintTask) {
	if !task.terminal() {
		return
	}
	if task.FinishedAt == 0 {
		task.FinishedAt = task.UpdatedAt
	}
	if task.TerminalSnapshot == nil {
		task.TerminalSnapshot = buildTerminalSnapshot(*task)
	}
}

// taskView 构造任务摘要视图。
// 使用：get_blueprint_generation/start/cancel/save 返回；边界：不包含完整蓝图文本与 plan。
func (task blueprintTask) taskView() map[string]any {
	view := map[string]any{
		"taskId":          task.ID,
		"status":          task.Status,
		"planId":          task.PlanID,
		"mode":            task.Mode,
		"density":         task.Density,
		"name":            task.Name,
		"buildingCount":   task.BuildingCount,
		"areas":           task.Areas,
		"blueprintLength": task.BlueprintLength,
		"sourcePlanId":    task.SourcePlanID,
		"saved":           task.Saved,
		"message":         task.Message,
		"createdAt":       task.CreatedAt,
		"updatedAt":       task.UpdatedAt,
	}
	if task.SaveName != "" {
		view["saveName"] = task.SaveName
	}
	if task.ParentID != "" {
		view["parentId"] = task.ParentID
	}
	if len(task.Warnings) > 0 {
		view["warnings"] = task.Warnings
	}
	if task.BlueprintItemID != "" {
		view["blueprintItemId"] = task.BlueprintItemID
	}
	if task.SaveError != "" {
		view["saveError"] = task.SaveError
	}
	return view
}

// taskDTO 构造前端使用的任务 DTO。
// 使用：GetBlueprintTask 返回与前端任务卡片事件刷新；边界：不包含完整蓝图文本。
func (task blueprintTask) taskDTO() BlueprintTaskDTO {
	warnings := make([]string, len(task.Warnings))
	copy(warnings, task.Warnings)
	return BlueprintTaskDTO{
		TaskID:          task.ID,
		Status:          task.Status,
		PlanID:          task.PlanID,
		Mode:            task.Mode,
		Density:         task.Density,
		Name:            task.Name,
		SaveName:        task.SaveName,
		ParentID:        task.ParentID,
		Message:         task.Message,
		SaveError:       task.SaveError,
		Warnings:        warnings,
		BuildingCount:   task.BuildingCount,
		Areas:           task.Areas,
		BlueprintLength: task.BlueprintLength,
		SourcePlanID:    task.SourcePlanID,
		Saved:           task.Saved,
		BlueprintItemID: task.BlueprintItemID,
		CreatedAt:       task.CreatedAt,
		UpdatedAt:       task.UpdatedAt,
		FinishedAt:      task.FinishedAt,
	}
}

// toTaskDetailed 将内部任务映射为任务状态状态。
// 使用：tasks/get、notifications/tasks 与 CreateTaskResult；边界：终态使用首次冻结的快照，不返回完整蓝图文本。
func (task blueprintTask) toTaskDetailed() agentTasks.TaskDetailed {
	ttlMs := int64(agentConstant.BlueprintTaskTTLSeconds) * 1000
	detailed := agentTasks.TaskDetailed{
		TaskID:         task.ID,
		CreatedAt:      task.CreatedAt,
		LastUpdatedAt:  task.UpdatedAt,
		TTLMs:          &ttlMs,
		PollIntervalMs: agentConstant.BlueprintTaskPollIntervalMs,
	}
	snapshot := task.TerminalSnapshot
	if snapshot == nil && task.terminal() {
		snapshot = buildTerminalSnapshot(task)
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
	switch task.Status {
	case agentConstant.TaskCanceled:
		detailed.Status = agentTasks.TaskCancelled
		detailed.StatusMessage = task.Message
	case agentConstant.TaskFailed:
		if task.ProtocolFailed {
			detailed.Status = agentTasks.TaskFailed
			detailed.StatusMessage = task.Message
			detailed.ErrorCode = -32603
			detailed.ErrorMessage = task.Message
		} else {
			detailed.Status = agentTasks.TaskCompleted
			detailed.StatusMessage = task.Message
			detailed.ResultIsError = true
			summary, _ := json.Marshal(task.taskView())
			detailed.ResultText = string(summary)
		}
	case agentConstant.TaskSucceeded:
		detailed.Status = agentTasks.TaskCompleted
		detailed.StatusMessage = task.Message
		detailed.ResultIsError = task.SaveError != ""
		summary, _ := json.Marshal(task.taskView())
		detailed.ResultText = string(summary)
	default:
		detailed.Status = agentTasks.TaskWorking
		detailed.StatusMessage = task.Message
	}
	return detailed
}

// emitTaskUpdated 通知前端蓝图任务发生变化，并通过内存回调传递状态。
// 使用：任务创建、状态切换与保存后调用；边界：载荷只含 taskId，运行上下文缺失时前端事件静默忽略。
func (s *AgentService) emitTaskUpdated(taskID string) {
	if task, changed := s.tasks.claimNotification(taskID); changed {
		s.pushTaskNotification(task)
	}
	s.processRetiredTasks()
	if core.GLOBAL.RuntimeContext == nil {
		return
	}
	runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventTaskUpdated, map[string]string{"taskId": taskID})
}

// pushTaskNotification 按任务修订号交付进程内状态。
// 使用：emitTaskUpdated 与过期/淘汰清理；边界：没有任务标识时跳过。
func (s *AgentService) pushTaskNotification(task blueprintTask) {
	if task.ID == "" {
		return
	}
	s.handleTaskNotification(context.Background(), task.toTaskDetailed())
}

// processRetiredTasks 为过期或被淘汰任务补发终态通知并清理订阅。
// 使用：任务查询、创建与事件发送后调用；边界：已发送过终态的旧任务不重复通知。
func (s *AgentService) processRetiredTasks() {
	for _, task := range s.tasks.takeRetired() {
		if task.NotifiedTerminal {
			continue
		}
		if task.TerminalSnapshot == nil {
			finalizeTerminalLocked(&task)
		}
		task.NotifiedTerminal = true
		s.pushTaskNotification(task)
		// 任务已被移除，前端刷新时会按不存在处理并移除卡片。
		if core.GLOBAL.RuntimeContext != nil {
			runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventTaskUpdated, map[string]string{"taskId": task.ID})
		}
	}
}
