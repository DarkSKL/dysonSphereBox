package agent

// 文件职责：实现异步蓝图任务的内存存储、生命周期更新、取消与过期清理。
// 使用：tools_blueprint.go 在启动、查询、取消与保存蓝图时访问。
// 边界：任务仅保存在进程内，不持久化；不保存 quant plan 到任务对象；完整蓝图文本仅保存在任务内存中供保存/重试。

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

// blueprintTask 描述一个异步蓝图生成任务的内存状态。
// 使用：blueprintTaskStore 保存与更新；边界：字段访问必须持有 blueprintTaskStore.mu。
type blueprintTask struct {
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
	// Status 职责：任务状态；使用：前端与模型展示；边界：见 constant/agent 任务状态常量。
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
	// BlueprintRef 职责：生成器返回的分片令牌；使用：大蓝图读取；边界：仅生成阶段内部使用。
	BlueprintRef string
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
	// OwnerMCPID 职责：创建任务的 MCP 会话归属标识；使用：tasks/get|cancel 与订阅归属校验；边界：进程内标识。
	OwnerMCPID string
	// Revision 职责：任务状态修订号；使用：通知去重与进度合并；边界：每次有效变更递增。
	Revision int64
	// ProtocolFailed 职责：标记内部/协议异常；使用：将 failed 映射为 MCP failed 而非业务 completed(isError)；边界：默认 false。
	ProtocolFailed bool
	// MCPTerminal 职责：首次进入终态时冻结的 MCP 终态快照；使用：保证 Tasks 终态不可变；边界：保存重试不修改该快照。
	MCPTerminal *taskTerminalSnapshot
	// NotifiedRevision 职责：已触发通知的修订号；使用：按 revision 去重；边界：相同修订不重复推送。
	NotifiedRevision int64
	// NotifiedTerminal 职责：是否已触发终态通知；使用：防止终态重复或保存重试后重发；边界：终态只发一次。
	NotifiedTerminal bool
}

// taskTerminalSnapshot 冻结任务首次终态时的 MCP 表示。
// 使用：tasks/get 与 notifications/tasks；边界：记录摘要 JSON 与协议错误，不保存完整蓝图文本。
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
// 使用：AgentService.tasks；边界：容量与 TTL 由 constant/agent 常量限制。
type blueprintTaskStore struct {
	// mu 职责：保护任务集合；使用：全部读写方法；边界：不调用外部服务或事件发送。
	mu sync.Mutex
	// tasks 职责：任务索引；使用：按 ID 查询；边界：最多 MaxBlueprintTasks 个。
	tasks map[string]*blueprintTask
	// order 职责：创建顺序；使用：容量淘汰最旧任务；边界：删除时同步移除。
	order []string
	// retired 职责：因过期或淘汰而移除、仍待通知清理的任务副本；使用：AgentService 消费；边界：有界队列，不保存蓝图文本。
	retired []blueprintTask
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
		snapshot.Status = agentMCP.TaskCancelled
		snapshot.StatusMessage = task.Message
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
		snapshot.ResultText = string(summary)
		snapshot.ResultIsError = task.SaveError != ""
	default:
		snapshot.Status = agentMCP.TaskWorking
		snapshot.StatusMessage = task.Message
	}
	return snapshot
}

// finalizeTerminalLocked 在任务进入终态时补齐时间戳并冻结 MCP 终态快照。
// 使用：Store 写入路径持有锁时调用；边界：已有快照时不覆盖，保证终态不可变。
func finalizeTerminalLocked(task *blueprintTask) {
	if !task.terminal() {
		return
	}
	if task.FinishedAt == 0 {
		task.FinishedAt = task.UpdatedAt
	}
	if task.MCPTerminal == nil {
		task.MCPTerminal = buildTerminalSnapshot(*task)
	}
}

// retireLocked 将任务从在线集合移除并放入待通知队列。
// 使用：过期清理与容量淘汰；边界：活跃任务先标记取消并冻结终态；不保留完整蓝图文本。
func (store *blueprintTaskStore) retireLocked(task *blueprintTask, reason string) {
	if !task.terminal() {
		now := time.Now().UnixMilli()
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		task.Message = reason
		task.Blueprint = ""
		task.BlueprintRef = ""
		task.SaveError = ""
		task.UpdatedAt = now
		task.Revision++
	}
	task.Blueprint = ""
	task.BlueprintRef = ""
	finalizeTerminalLocked(task)
	if task.Status == agentConstant.TaskCanceled && task.Message == "" {
		task.Message = reason
	}
	store.retired = append(store.retired, *task)
	if len(store.retired) > agentConstant.TaskNoticeRetention {
		store.retired = store.retired[len(store.retired)-agentConstant.TaskNoticeRetention:]
	}
}

// takeRetired 取出并清空待通知的淘汰/过期任务。
// 使用：AgentService 发送过期或淘汰通知并清理监听；边界：返回副本。
func (store *blueprintTaskStore) takeRetired() []blueprintTask {
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.retired) == 0 {
		return nil
	}
	result := make([]blueprintTask, len(store.retired))
	copy(result, store.retired)
	store.retired = nil
	return result
}

// claimNotification 领取一次待发送的任务状态通知。
// 使用：emitTaskUpdated；边界：同一 revision 只发送一次，终态通知只发送一次，保存重试不重发终态。
func (store *blueprintTaskStore) claimNotification(id string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	if task.NotifiedTerminal {
		return blueprintTask{}, false
	}
	if task.Revision <= task.NotifiedRevision {
		return blueprintTask{}, false
	}
	task.NotifiedRevision = task.Revision
	if task.MCPTerminal != nil {
		task.NotifiedTerminal = true
	}
	return *task, true
}

// cleanupLocked 清理超过 TTL 的任务。
// 使用：在持有 store.mu 时调用；边界：终态任务按 FinishedAt 计算，运行中任务按 UpdatedAt 计算；移除前放入待通知队列。
func (store *blueprintTaskStore) cleanupLocked(now int64) {
	ttlMs := int64(agentConstant.BlueprintTaskTTLSeconds) * 1000
	for id, task := range store.tasks {
		base := task.UpdatedAt
		if task.FinishedAt > 0 {
			base = task.FinishedAt
		}
		if now-base > ttlMs {
			store.retireLocked(task, "任务已过期")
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

// add 登记新任务并淘汰最旧任务。
// 使用：start_blueprint_generation；边界：容量上限为 MaxBlueprintTasks，被淘汰任务结果不可再查询。
func (store *blueprintTaskStore) add(task *blueprintTask) {
	now := time.Now().UnixMilli()
	task.CreatedAt, task.UpdatedAt = now, now
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.tasks == nil {
		store.tasks = map[string]*blueprintTask{}
	}
	store.cleanupLocked(now)
	for len(store.order) >= agentConstant.MaxBlueprintTasks {
		oldest := store.order[0]
		store.order = store.order[1:]
		if oldTask, ok := store.tasks[oldest]; ok {
			store.retireLocked(oldTask, "任务已被新的蓝图任务淘汰")
			delete(store.tasks, oldest)
		}
	}
	task.Revision = 1
	store.tasks[task.ID] = task
	store.order = append(store.order, task.ID)
}

// get 查询任务副本。
// 使用：get_blueprint_generation、保存与取消前检查；边界：清理过期任务后返回；不存在返回 false。
func (store *blueprintTaskStore) get(id string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.cleanupLocked(time.Now().UnixMilli())
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	return *task, true
}

// update 在锁内修改任务。
// 使用：后台生成流程与保存流程；边界：任务不存在或已进入终态时跳过修改并返回 false。
func (store *blueprintTaskStore) update(id string, fn func(task *blueprintTask)) bool {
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
		task.FinishedAt = task.UpdatedAt
		finalizeTerminalLocked(task)
	}
	return true
}

// cancel 标记任务取消并释放蓝图文本。
// 使用：cancel_blueprint_generation 与启动新生成时取消旧任务；边界：底层生成无外部取消，仅标记结果丢弃。
func (store *blueprintTaskStore) cancel(id string) (bool, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok {
		return false, false
	}
	if task.terminal() {
		return true, false
	}
	now := time.Now().UnixMilli()
	task.Status = agentConstant.TaskCanceled
	task.Canceled = true
	task.Message = "已取消蓝图任务"
	task.Blueprint = ""
	task.BlueprintRef = ""
	task.SaveError = ""
	task.UpdatedAt = now
	task.FinishedAt = now
	task.Revision++
	finalizeTerminalLocked(task)
	return true, true
}

// cancelAll 取消所有未结束任务并返回受影响的任务 ID。
// 使用：启动新蓝图生成前与 Shutdown 调用；边界：新生成开始后工厂引擎会终止上一次生成。
func (store *blueprintTaskStore) cancelAll() []string {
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
		task.Message = "已被新的蓝图生成任务取消"
		task.Blueprint = ""
		task.BlueprintRef = ""
		task.SaveError = ""
		task.UpdatedAt = now
		task.FinishedAt = now
		task.Revision++
		finalizeTerminalLocked(task)
		canceled = append(canceled, id)
	}
	return canceled
}

// recordSave 记录蓝图保存结果。
// 使用：后台自动保存与 save_generated_blueprint 重试；边界：仅允许对 succeeded/saving 且未取消的任务生效；成功时释放蓝图文本。
func (store *blueprintTaskStore) recordSave(id string, itemID string, saveErr string, name string, parentID string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	if task.Canceled || (task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving) {
		return blueprintTask{}, false
	}
	now := time.Now().UnixMilli()
	wasTerminal := task.MCPTerminal != nil || task.FinishedAt > 0
	if name != "" {
		task.SaveName = name
	}
	if parentID != "" {
		task.ParentID = parentID
	}
	task.Status = agentConstant.TaskSucceeded
	if saveErr == "" {
		task.Saved = true
		task.BlueprintItemID = itemID
		task.SaveError = ""
		task.Blueprint = ""
		task.BlueprintRef = ""
		task.Message = "蓝图生成完成并已保存到资源库"
	} else {
		task.Saved = false
		task.SaveError = saveErr
		task.Message = "蓝图生成成功，但保存失败：" + saveErr
	}
	task.UpdatedAt = now
	task.Revision++
	if !wasTerminal {
		task.FinishedAt = now
		finalizeTerminalLocked(task)
	}
	return *task, true
}

// list 返回任务副本列表。
// 使用：ListBlueprintTasks 与聊天页刷新；边界：先清理过期任务，按创建顺序返回。
func (store *blueprintTaskStore) list() []blueprintTask {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.cleanupLocked(time.Now().UnixMilli())
	result := make([]blueprintTask, 0, len(store.order))
	for _, id := range store.order {
		if task, ok := store.tasks[id]; ok {
			result = append(result, *task)
		}
	}
	return result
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

// toTaskDetailed 将内部任务映射为 MCP Tasks 状态。
// 使用：tasks/get、notifications/tasks 与 CreateTaskResult；边界：终态使用首次冻结的快照，不返回完整蓝图文本。
func (task blueprintTask) toTaskDetailed() agentMCP.TaskDetailed {
	ttlMs := int64(agentConstant.BlueprintTaskTTLSeconds) * 1000
	detailed := agentMCP.TaskDetailed{
		TaskID:         task.ID,
		CreatedAt:      task.CreatedAt,
		LastUpdatedAt:  task.UpdatedAt,
		TTLMs:          &ttlMs,
		PollIntervalMs: agentConstant.BlueprintTaskPollIntervalMs,
	}
	snapshot := task.MCPTerminal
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
		detailed.Status = agentMCP.TaskCancelled
		detailed.StatusMessage = task.Message
	case agentConstant.TaskFailed:
		if task.ProtocolFailed {
			detailed.Status = agentMCP.TaskFailed
			detailed.StatusMessage = task.Message
			detailed.ErrorCode = -32603
			detailed.ErrorMessage = task.Message
		} else {
			detailed.Status = agentMCP.TaskCompleted
			detailed.StatusMessage = task.Message
			detailed.ResultIsError = true
			summary, _ := json.Marshal(task.taskView())
			detailed.ResultText = string(summary)
		}
	case agentConstant.TaskSucceeded:
		detailed.Status = agentMCP.TaskCompleted
		detailed.StatusMessage = task.Message
		detailed.ResultIsError = task.SaveError != ""
		summary, _ := json.Marshal(task.taskView())
		detailed.ResultText = string(summary)
	default:
		detailed.Status = agentMCP.TaskWorking
		detailed.StatusMessage = task.Message
	}
	return detailed
}

// emitTaskUpdated 通知前端蓝图任务发生变化，并通过 MCP 订阅流推送任务状态通知。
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

// pushTaskNotification 将任务当前状态推送到 Host 的 subscriptions/listen 长连接流。
// 使用：emitTaskUpdated 与过期/淘汰清理；边界：无 Host 或未启用扩展时静默跳过。
func (s *AgentService) pushTaskNotification(task blueprintTask) {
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

// processRetiredTasks 为过期或被淘汰任务补发终态通知并清理订阅。
// 使用：任务查询、创建与事件发送后调用；边界：已发送过终态的旧任务不重复通知。
func (s *AgentService) processRetiredTasks() {
	for _, task := range s.tasks.takeRetired() {
		if task.NotifiedTerminal {
			continue
		}
		if task.MCPTerminal == nil {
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
