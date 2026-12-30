package agent

// 文件职责：合并任务终态并结束对话轮次。使用：启动有限自动续轮和失败处理。边界：回调与模型请求不占用会话锁。

import (
	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	"context"
	"time"
)

// runLaunch 描述一次已占用全局运行槽位、待启动的会话运行。
// 使用：SendMessage 与自动恢复调度在解锁后启动 goroutine；边界：不包含网络或工具调用。
type runLaunch struct {
	state *sessionState
	ctx   context.Context
	model runModel
}

// flushPendingTaskNoticesLocked 将待处理任务通知合并进会话历史。
// 使用：模型推理前、空闲自动恢复前与会话收尾时调用；边界：仅在不存在未回填 tool_calls 的安全边界调用；写入失败时保留尚未落库的通知并返回错误。
func (s *AgentService) flushPendingTaskNoticesLocked(state *sessionState) error {
	if len(state.pendingTaskNotices) == 0 {
		return nil
	}
	for index, notice := range state.pendingTaskNotices {
		if _, err := s.appendMessageLocked(state, notice); err != nil {
			state.pendingTaskNotices = state.pendingTaskNotices[index:]
			return err
		}
	}
	state.pendingTaskNotices = nil
	return nil
}

// launchEligibleAutoResumeLocked 在持有 AgentService.mu 时选择并启动一个可自动恢复的会话。
// 使用：终态通知到达或会话运行结束；边界：遵守全局单飞、暂停、恢复上限与等待超时；不会修改任务状态。
func (s *AgentService) launchEligibleAutoResumeLocked(now int64, enabled bool, limit int, configured bool) *runLaunch {
	if s.runningID != "" {
		return nil
	}
	if s.closed || !enabled || !configured {
		for _, state := range s.sessions {
			state.autoResumePending = false
			state.autoResumeQueuedAt = 0
		}
		return nil
	}
	for _, id := range s.order {
		state, ok := s.sessions[id]
		if !ok || state == nil || !state.autoResumePending || state.running || state.model.config.Model == "" {
			continue
		}
		if state.autoResumePaused || state.permissionAborted || state.autoResumeCount >= limit {
			state.autoResumePending = false
			state.autoResumeQueuedAt = 0
			continue
		}
		if state.autoResumeQueuedAt > 0 && now-state.autoResumeQueuedAt > agentConstant.AutoResumeMaxWaitMs {
			state.autoResumePending = false
			state.autoResumeQueuedAt = 0
			continue
		}
		if err := s.flushPendingTaskNoticesLocked(state); err != nil {
			s.lastError = "保存待处理任务通知失败：" + err.Error()
			state.autoResumePending = false
			state.autoResumeQueuedAt = 0
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.statusLocked(state, true, agentConstant.StatusAutoResuming)
		state.cancel = cancel
		state.runs.Add(1)
		state.autoResumeCount++
		state.autoResumePending = false
		state.autoResumeQueuedAt = 0
		s.runningID = id
		return &runLaunch{state: state, ctx: ctx, model: state.model}
	}
	return nil
}

// enqueueTerminalTaskNotice 将任务终态通知写入所属会话，并按策略自动恢复模型运行。
// 使用：handleTaskNotification；边界：运行中通知进入待合并队列；用户停止后仅展示不自动恢复。
func (s *AgentService) enqueueTerminalTaskNotice(sessionID string, message ChatMessage) {
	enabled, limit := s.autoResumeSettings()
	configured := s.configured()
	now := time.Now().UnixMilli()
	var launch *runLaunch
	authorized := message.TaskID == "" || s.taskSourceToolExecutable(message.TaskID)
	s.mu.Lock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.lastError = err.Error()
		s.unlockSessions()
		return
	}
	state, ok := s.sessions[sessionID]
	if !ok || state == nil {
		s.unlockSessions()
		return
	}
	if !authorized {
		state.permissionAborted = true
	}
	if state.running {
		state.pendingTaskNotices = append(state.pendingTaskNotices, message)
		s.unlockSessions()
		return
	}
	if err := s.flushPendingTaskNoticesLocked(state); err != nil {
		s.lastError = "保存待处理任务通知失败：" + err.Error()
		s.unlockSessions()
		return
	}
	if _, err := s.appendMessageLocked(state, message); err != nil {
		s.lastError = "保存任务通知失败：" + err.Error()
		s.unlockSessions()
		return
	}
	// 任务来源工具在任务执行期间被关闭或隐藏时，不自动恢复敏感操作的后续推理。
	if !state.permissionAborted && !state.autoResumePaused && enabled && configured && state.autoResumeCount < limit {
		state.autoResumePending = true
		if state.autoResumeQueuedAt == 0 {
			state.autoResumeQueuedAt = now
		}
		launch = s.launchEligibleAutoResumeLocked(now, enabled, limit, configured)
	}
	s.unlockSessions()
	if launch != nil && launch.state != nil {
		go s.runLoop(launch.ctx, launch.state, launch.model)
	}
}

// finishRun 清理会话运行状态并调度等待中的自动恢复。
// 使用：runLoop defer；边界：保留消息历史，清空全局运行槽位、推送事件并可启动下一会话的自动恢复。
func (s *AgentService) finishRun(state *sessionState) {
	var launch *runLaunch
	var enabled, configured bool
	var limit int
	s.mu.Lock()
	// 普通终态不访问配置库。只有任务等待续轮时才在锁外重新核验设置。
	if !s.closed && s.sessions[state.id] == state {
		resume := len(state.pendingTaskNotices) > 0
		for _, pending := range s.sessions {
			resume = resume || pending.autoResumePending
		}
		if resume {
			s.mu.Unlock()
			enabled, limit = s.autoResumeSettings()
			configured = s.configured()
			s.mu.Lock()
		}
	}
	now := time.Now().UnixMilli()
	if s.sessions[state.id] != state {
		state.running = false
		if state.cancel != nil {
			defer state.cancel()
			state.cancel = nil
		}
		if s.runningID == state.id {
			s.runningID = ""
		}
		s.unlockSessions()
		return
	}
	status := state.status
	if status == agentConstant.StatusThinking || status == agentConstant.StatusCallingTool || status == agentConstant.StatusAutoResuming {
		status = agentConstant.StatusIdle
	}
	s.statusLocked(state, false, status)
	if state.cancel != nil {
		defer state.cancel()
		state.cancel = nil
	}
	if s.runningID == state.id {
		s.runningID = ""
	}
	hasPendingNotices := len(state.pendingTaskNotices) > 0
	if err := s.flushPendingTaskNoticesLocked(state); err != nil {
		s.lastError = "保存待处理任务通知失败：" + err.Error()
		state.autoResumePending = false
		state.autoResumeQueuedAt = 0
	} else if hasPendingNotices && !state.permissionAborted && !state.autoResumePaused && enabled && configured && state.autoResumeCount < limit {
		state.autoResumePending = true
		if state.autoResumeQueuedAt == 0 {
			state.autoResumeQueuedAt = now
		}
	}
	launch = s.launchEligibleAutoResumeLocked(now, enabled, limit, configured)
	s.unlockSessions()
	if launch != nil && launch.state != nil {
		go s.runLoop(launch.ctx, launch.state, launch.model)
	}
}

// failRun 记录运行错误并追加助手提示消息。
// 使用：runLoop 遇到不可恢复错误或超过轮数；边界：不泄露请求头与密钥；追加失败时保持错误状态并记录诊断。
func (s *AgentService) failRun(state *sessionState, message string) {
	s.mu.Lock()
	if s.sessions[state.id] != state {
		state.status = agentConstant.StatusIdle
		s.unlockSessions()
		return
	}
	groupID := state.activeGroupID
	_, appendErr := s.appendStreamTerminalLocked(state, ChatMessage{
		Role:    "assistant",
		Content: "执行失败：" + message,
		IsError: true,
		Kind:    "final",
		Status:  "error",
	})
	s.statusLocked(state, state.running, agentConstant.StatusError)
	s.lastError = message
	if appendErr != nil {
		s.lastError = message + "；写入会话历史失败：" + appendErr.Error()
	}
	s.unlockSessions()
	audit.RecordRunFailed(state.id, groupID, message)
}

// cancelRun 追加取消提示并恢复空闲状态。
// 使用：runLoop 检测到 ctx 取消；边界：保留已产生的消息与工具结果；停止提示写入数据库失败时仅记录最近错误。
func (s *AgentService) cancelRun(state *sessionState) {
	s.mu.Lock()
	if s.sessions[state.id] != state {
		state.status = agentConstant.StatusIdle
		s.unlockSessions()
		return
	}
	groupID := state.activeGroupID
	if _, err := s.appendStreamTerminalLocked(state, ChatMessage{
		Role:    "assistant",
		Content: "已停止本次回复。",
		Kind:    "final",
		Status:  "canceled",
	}); err != nil {
		s.lastError = "写入停止提示失败：" + err.Error()
	}
	s.statusLocked(state, state.running, agentConstant.StatusIdle)
	s.unlockSessions()
	audit.RecordCanceled(state.id, groupID)
}
