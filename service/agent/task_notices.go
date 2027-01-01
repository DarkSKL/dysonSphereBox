package agent

// 文件职责：路由异步任务终态并复核发起工具的实时授权。
// 使用：蓝图和种子任务通过本地回调交付。边界：不跨会话转发，终态只处理一次。
import (
	"context"
	"strings"

	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	agentTasks "DysonSphereBox/agent/tasks"
)

// taskNoticeRecord 保存任务创建会话归属与终态通知去重状态。
// 使用：AgentService.noticeRecords；边界：不保存蓝图内容，超过 TaskNoticeRetention 后裁剪。
type taskNoticeRecord struct {
	sessionID         string
	groupID           string
	toolName          string
	terminalProcessed bool
}

// registerTaskNotice 登记任务创建时的聊天会话、请求组与来源工具。
// 使用：start_blueprint_generation 等异步工具创建任务后立即调用；边界：先到先得，不覆盖已有归属；终止通知自动恢复前会按来源工具复查当前权限。
func (s *AgentService) registerTaskNotice(taskID, sessionID, groupID, toolName string) {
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
			toolName:  strings.TrimSpace(toolName),
		}
		s.noticeOrder = append(s.noticeOrder, taskID)
		if len(s.noticeOrder) > agentConstant.TaskNoticeRetention {
			// 先淘汰已交付记录，保留运行中任务的授权来源。
			index := 0
			for i, id := range s.noticeOrder {
				if s.noticeRecords[id].terminalProcessed {
					index = i
					break
				}
			}
			delete(s.noticeRecords, s.noticeOrder[index])
			s.noticeOrder = append(s.noticeOrder[:index], s.noticeOrder[index+1:]...)
		}
	}
	s.noticeMu.Unlock()
}

// taskSourceToolExecutable 复查创建异步任务的工具当前是否仍可执行。
// 使用：任务终态通知触发自动恢复前；边界：未登记的任务来源不授予续轮权限；隐藏或权限关闭返回 false，阻止敏感操作自动恢复。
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
		return false
	}
	rt, err := s.ensureHarness()
	if err != nil {
		return false
	}
	if err = s.refreshPolicy(rt); err != nil {
		return false
	}
	return rt.Available(toolName)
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
	record := s.noticeRecords[taskID]
	if record == nil || record.terminalProcessed {
		return "", false
	}
	record.terminalProcessed = true
	return record.sessionID, true
}

// handleTaskNotification 职责：直接接收任务终态；使用：发布内部事件并触发一次会话续轮；边界：中间态不进入对话。
func (s *AgentService) handleTaskNotification(_ context.Context, task agentTasks.TaskDetailed) {
	if task.TaskID == "" {
		return
	}
	s.publishHarness("task.updated", task.TaskID)
	if task.Status != agentTasks.TaskCompleted && task.Status != agentTasks.TaskFailed && task.Status != agentTasks.TaskCancelled {
		return
	}
	sessionID, first := s.markTerminalNoticeProcessed(task.TaskID)
	if !first || sessionID == "" {
		return
	}
	content := agentTasks.NotificationContent(task)
	isError := task.ResultIsError || task.Status == agentTasks.TaskFailed
	status := "done"
	if task.Status == agentTasks.TaskFailed {
		status = "error"
	} else if task.Status == agentTasks.TaskCancelled {
		status = "canceled"
	}
	groupID := s.taskGroupOwner(task.TaskID)
	audit.RecordTaskNotification(sessionID, groupID, task.TaskID, task.Status, content, isError)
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
