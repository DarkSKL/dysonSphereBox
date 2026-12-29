package agent

// 文件职责：实现蓝图任务与 MCP Tasks 扩展之间的查询、更新、取消、订阅归属校验及终态通知路由。
// 使用：helper/agent/mcp.Host 在 tasks/get|update|cancel、subscriptions/listen 过滤与 notifications/tasks 回调中调用。
// 边界：不暴露完整蓝图文本；终态通知只触发一次并路由到创建任务的聊天会话。

import (
	"context"
	"encoding/json"
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/audit"
	agentMCP "DysonSphereBox/helper/agent/mcp"
)

// taskNoticeRecord 保存任务创建会话归属与终态通知去重状态。
// 使用：AgentService.noticeRecords；边界：不保存蓝图内容，超过 TaskNoticeRetention 后裁剪。
type taskNoticeRecord struct {
	sessionID         string
	groupID           string
	mcpID             string
	toolName          string
	terminalProcessed bool
}

// registerTaskNotice 登记任务创建时的聊天会话、MCP 会话归属与来源工具。
// 使用：start_blueprint_generation 等异步工具创建任务后立即调用；边界：先到先得，不覆盖已有归属；终止通知自动恢复前会按来源工具复查当前权限。
func (s *AgentService) registerTaskNotice(taskID, sessionID, groupID, mcpID, toolName string) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	s.noticeMu.Lock()
	if s.noticeRecords == nil {
		s.noticeRecords = make(map[string]*taskNoticeRecord)
	}
	if _, exists := s.noticeRecords[taskID]; !exists {
		s.noticeRecords[taskID] = &taskNoticeRecord{
			sessionID: strings.TrimSpace(sessionID),
			groupID:   strings.TrimSpace(groupID),
			mcpID:     strings.TrimSpace(mcpID),
			toolName:  strings.TrimSpace(toolName),
		}
		s.noticeOrder = append(s.noticeOrder, taskID)
		for len(s.noticeOrder) > agentConstant.TaskNoticeRetention {
			oldest := s.noticeOrder[0]
			s.noticeOrder = s.noticeOrder[1:]
			delete(s.noticeRecords, oldest)
		}
	}
	s.noticeMu.Unlock()
	s.trackDelegatedSeed(sessionID, groupID, taskID)
}

// taskSourceToolExecutable 复查创建异步任务的工具当前是否仍可执行。
// 使用：任务终态通知触发自动恢复前；边界：来源工具未知时为兼容旧任务返回 true；隐藏或权限关闭返回 false，阻止敏感操作自动恢复。
func (s *AgentService) taskSourceToolExecutable(taskID string) bool {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return true
	}
	s.noticeMu.Lock()
	record := s.noticeRecords[taskID]
	toolName := ""
	if record != nil {
		toolName = record.toolName
	}
	s.noticeMu.Unlock()
	if toolName == "" {
		return true
	}
	spec, exists := s.findToolSpec(toolName)
	if !exists {
		return false
	}
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return false
	}
	if snapshot.isHidden(spec) {
		return false
	}
	return s.isToolExecutable(spec)
}

// cancelUnauthorizedAsyncTasks 在权限变更后中止来源工具已不可执行的运行中异步任务。
// 使用：SaveSettings 保存权限后调用；边界：只取消存在来源工具记录且当前隐藏/权限拒绝的任务，终态任务跳过。
func (s *AgentService) cancelUnauthorizedAsyncTasks() {
	for _, task := range s.tasks.list() {
		if task.terminal() {
			continue
		}
		if !s.taskSourceToolExecutable(task.ID) {
			if _, changed := s.tasks.cancel(task.ID); changed {
				s.emitTaskUpdated(task.ID)
				audit.RecordTaskCancel(s.taskSessionOwner(task.ID), s.taskGroupOwner(task.ID), task.ID)
			}
		}
	}
	for _, task := range s.seedTasks.list() {
		if task.terminal() {
			continue
		}
		if !s.taskSourceToolExecutable(task.ID) {
			if _, changed := s.seedTasks.cancel(task.ID); changed {
				s.emitSeedTaskUpdated(task.ID)
				audit.RecordTaskCancel(s.taskSessionOwner(task.ID), s.taskGroupOwner(task.ID), task.ID)
			}
		}
	}
}

// taskGroupOwner 查找任务所属请求组。
// 使用：任务终态通知补充 groupId；边界：历史任务无元数据时返回空字符串。
func (s *AgentService) taskGroupOwner(taskID string) string {
	s.noticeMu.Lock()
	defer s.noticeMu.Unlock()
	if record := s.noticeRecords[taskID]; record != nil {
		return record.groupID
	}
	return ""
}

// taskSessionOwner 查找任务所属聊天会话。
// 使用：终态通知路由；边界：通知元数据缺失时回退任务存储，任务已过期则返回空。
func (s *AgentService) taskSessionOwner(taskID string) string {
	s.noticeMu.Lock()
	if record := s.noticeRecords[taskID]; record != nil && record.sessionID != "" {
		sessionID := record.sessionID
		s.noticeMu.Unlock()
		return sessionID
	}
	s.noticeMu.Unlock()
	if task, ok := s.tasks.get(taskID); ok {
		return task.OwnerSessionID
	}
	if task, ok := s.seedTasks.get(taskID); ok {
		return task.OwnerSessionID
	}
	return ""
}

// markTerminalNoticeProcessed 标记任务终态通知已处理并返回所属会话。
// 使用：handleTaskNotification；边界：同一任务重复终态通知只返回一次 true。
func (s *AgentService) markTerminalNoticeProcessed(taskID string) (string, bool) {
	s.noticeMu.Lock()
	defer s.noticeMu.Unlock()
	if s.noticeRecords == nil {
		s.noticeRecords = make(map[string]*taskNoticeRecord)
	}
	record := s.noticeRecords[taskID]
	if record == nil {
		if task, ok := s.tasks.get(taskID); ok {
			record = &taskNoticeRecord{sessionID: task.OwnerSessionID, mcpID: task.OwnerMCPID}
			s.noticeRecords[taskID] = record
			s.noticeOrder = append(s.noticeOrder, taskID)
			for len(s.noticeOrder) > agentConstant.TaskNoticeRetention {
				oldest := s.noticeOrder[0]
				s.noticeOrder = s.noticeOrder[1:]
				delete(s.noticeRecords, oldest)
			}
		} else if seedTask, ok := s.seedTasks.get(taskID); ok {
			record = &taskNoticeRecord{sessionID: seedTask.OwnerSessionID, mcpID: seedTask.OwnerMCPID}
			s.noticeRecords[taskID] = record
			s.noticeOrder = append(s.noticeOrder, taskID)
			for len(s.noticeOrder) > agentConstant.TaskNoticeRetention {
				oldest := s.noticeOrder[0]
				s.noticeOrder = s.noticeOrder[1:]
				delete(s.noticeRecords, oldest)
			}
		}
	}
	if record == nil || record.terminalProcessed {
		return "", false
	}
	record.terminalProcessed = true
	return record.sessionID, true
}

// ownedBlueprintTask 查询归属当前 MCP 会话的任务。
// 使用：tasks/get、tasks/update、tasks/cancel 与订阅过滤；边界：不存在与无权均返回 false，不泄露任务是否存在。
func (s *AgentService) ownedBlueprintTask(ownerMCPID, taskID string) (blueprintTask, bool) {
	ownerMCPID = strings.TrimSpace(ownerMCPID)
	taskID = strings.TrimSpace(taskID)
	if ownerMCPID == "" || taskID == "" {
		return blueprintTask{}, false
	}
	task, ok := s.tasks.get(taskID)
	if !ok {
		return blueprintTask{}, false
	}
	if task.OwnerMCPID == "" || task.OwnerMCPID != ownerMCPID {
		return blueprintTask{}, false
	}
	return task, true
}

// ownedSeedTask 查询归属当前 MCP 会话的种子任务。
// 使用：tasks/get、tasks/update、tasks/cancel 与订阅过滤；边界：不存在与无权均返回 false，不泄露任务是否存在。
func (s *AgentService) ownedSeedTask(ownerMCPID, taskID string) (seedTask, bool) {
	ownerMCPID = strings.TrimSpace(ownerMCPID)
	taskID = strings.TrimSpace(taskID)
	if ownerMCPID == "" || taskID == "" {
		return seedTask{}, false
	}
	task, ok := s.seedTasks.get(taskID)
	if !ok {
		return seedTask{}, false
	}
	if task.OwnerMCPID == "" || task.OwnerMCPID != ownerMCPID {
		return seedTask{}, false
	}
	return task, true
}

// getMCPTask 处理 MCP tasks/get。
// 使用：Host 任务桥；边界：未知、过期或无权任务返回 ErrTaskNotFound，由 Host 映射为 -32602。
func (s *AgentService) getMCPTask(_ context.Context, ownerMCPID, taskID string) (agentMCP.TaskDetailed, error) {
	if task, ok := s.ownedBlueprintTask(ownerMCPID, taskID); ok {
		return task.toTaskDetailed(), nil
	}
	if task, ok := s.ownedSeedTask(ownerMCPID, taskID); ok {
		return task.toTaskDetailed(), nil
	}
	return agentMCP.TaskDetailed{}, agentMCP.ErrTaskNotFound
}

// updateMCPTask 处理 MCP tasks/update。
// 使用：Host 任务桥；边界：蓝图任务不进入 input_required，仅校验归属后确认。
func (s *AgentService) updateMCPTask(_ context.Context, ownerMCPID, taskID string, _ map[string]any) error {
	if _, ok := s.ownedBlueprintTask(ownerMCPID, taskID); ok {
		return nil
	}
	if _, ok := s.ownedSeedTask(ownerMCPID, taskID); ok {
		return nil
	}
	return agentMCP.ErrTaskNotFound
}

// cancelMCPTask 处理 MCP tasks/cancel。
// 使用：Host 任务桥；边界：协作式标记取消并推送终态通知；终态任务按已终结幂等确认。
func (s *AgentService) cancelMCPTask(_ context.Context, ownerMCPID, taskID string) error {
	if _, ok := s.ownedBlueprintTask(ownerMCPID, taskID); ok {
		if _, changed := s.tasks.cancel(taskID); changed {
			s.emitTaskUpdated(taskID)
			audit.RecordTaskCancel(s.taskSessionOwner(taskID), s.taskGroupOwner(taskID), taskID)
		}
		return nil
	}
	if _, ok := s.ownedSeedTask(ownerMCPID, taskID); ok {
		if _, changed := s.seedTasks.cancel(taskID); changed {
			s.emitSeedTaskUpdated(taskID)
			audit.RecordTaskCancel(s.taskSessionOwner(taskID), s.taskGroupOwner(taskID), taskID)
		}
		return nil
	}
	return agentMCP.ErrTaskNotFound
}

// canSubscribeMCPTask 判断当前 MCP 会话是否可以订阅任务状态通知。
// 使用：Host 传入 SDK subscriptions/listen 的 taskIds 过滤；边界：未知/无权任务不出现在 acknowledged。
func (s *AgentService) canSubscribeMCPTask(_ context.Context, ownerMCPID, taskID string) bool {
	if _, ok := s.ownedBlueprintTask(ownerMCPID, taskID); ok {
		return true
	}
	_, ok := s.ownedSeedTask(ownerMCPID, taskID)
	return ok
}

// handleTaskNotification 处理 Host 收到的任务状态通知（含 tasks/get 对账结果）。
// 使用：Host.OnNotification；边界：中间状态不唤醒模型，终态仅处理一次并写入所属会话。
func (s *AgentService) handleTaskNotification(_ context.Context, task agentMCP.TaskDetailed) {
	if task.TaskID == "" {
		return
	}
	if task.Status != agentMCP.TaskCompleted && task.Status != agentMCP.TaskFailed && task.Status != agentMCP.TaskCancelled {
		return
	}
	sessionID, first := s.markTerminalNoticeProcessed(task.TaskID)
	if !first || sessionID == "" {
		return
	}
	content := taskNotificationContent(task)
	isError := task.ResultIsError || task.Status == agentMCP.TaskFailed
	status := "done"
	if task.Status == agentMCP.TaskFailed {
		status = "error"
	} else if task.Status == agentMCP.TaskCancelled {
		status = "canceled"
	}
	groupID := s.taskGroupOwner(task.TaskID)
	audit.RecordTaskNotification(sessionID, groupID, task.TaskID, task.Status, content, isError)
	if s.routeDelegatedTerminal(sessionID, task) {
		return
	}
	s.enqueueTerminalTaskNotice(sessionID, ChatMessage{
		Role:    "notification",
		Content: content,
		IsError: isError,
		Kind:    "system_notice",
		GroupID: groupID,
		TaskID:  task.TaskID,
		Status:  status,
	})
}

// taskNotificationContent 构造写入聊天历史的系统任务通知摘要。
// 使用：终态通知卡片与模型上下文；边界：只携带任务摘要与错误原因，不携带完整蓝图文本。
func taskNotificationContent(task agentMCP.TaskDetailed) string {
	payload := map[string]any{
		"type":          "task_notification",
		"taskId":        task.TaskID,
		"status":        task.Status,
		"statusMessage": task.StatusMessage,
		"isError":       task.ResultIsError || task.Status == agentMCP.TaskFailed,
	}
	if strings.TrimSpace(task.ResultText) != "" {
		var result any
		if err := json.Unmarshal([]byte(task.ResultText), &result); err == nil {
			payload["result"] = result
		} else {
			payload["result"] = task.ResultText
		}
	}
	if task.Status == agentMCP.TaskFailed || strings.TrimSpace(task.ErrorMessage) != "" {
		payload["error"] = map[string]any{
			"code":    task.ErrorCode,
			"message": task.ErrorMessage,
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return `{"type":"task_notification","taskId":"` + task.TaskID + `"}`
	}
	return string(raw)
}
