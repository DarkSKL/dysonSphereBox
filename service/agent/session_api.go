package agent

// 文件职责：管理聊天会话列表和生命周期。使用：Wails 会话操作。边界：不连接模型或操作游戏。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/plugins/coordinator"
	agentStore "DysonSphereBox/agent/store"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// emptySessionLocked 查找最近更新的空白会话。
// 使用：CreateSession 复用空白会话；边界：必须持有 s.mu，仅返回无消息、无待合并任务通知且未运行的会话。
func (s *AgentService) emptySessionLocked(kind string) *sessionState {
	var result *sessionState
	for _, id := range s.order {
		state, ok := s.sessions[id]
		if !ok || state == nil {
			continue
		}
		if state.assistantType != kind || state.running || len(state.messages) > 0 || len(state.pendingTaskNotices) > 0 {
			continue
		}
		if result == nil || state.updatedAt > result.updatedAt {
			result = state
		}
	}
	return result
}

// CreateSession 创建空会话；已有空白会话时直接复用。
// 使用：前端点击新建会话；边界：超过 DefaultMaxSessions 时拒绝，标题为空时先用占位标题并等待首条用户任务命名。
func (s *AgentService) CreateSession(title string) (SessionDTO, error) {
	return s.CreateAssistantSession(title, "box")
}

// CreateAssistantSession 职责：建立固定归属的会话；使用：两个工作区；边界：仅复用同类空会话。
func (s *AgentService) CreateAssistantSession(title, kind string) (SessionDTO, error) {
	if kind != "game" && kind != "box" {
		return SessionDTO{}, errors.New("未知助手类型")
	}
	s.mu.Lock()
	defer s.unlockSessions()
	if s.closed {
		return SessionDTO{}, errors.New("AI 助手正在关闭")
	}
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return SessionDTO{}, err
	}
	if s.sessions == nil {
		s.sessions = map[string]*sessionState{}
	}
	trimmed := strings.TrimSpace(title)
	// 未指定标题的新建请求复用已有空白会话，避免堆积多个空对话。
	if trimmed == "" {
		if existing := s.emptySessionLocked(kind); existing != nil {
			return existing.toDTO(), nil
		}
	}
	if len(s.sessions) >= agentConstant.DefaultMaxSessions {
		return SessionDTO{}, fmt.Errorf("会话数量已达上限（%d 个），请删除旧会话后再试", agentConstant.DefaultMaxSessions)
	}
	now := time.Now().UnixMilli()
	if len([]rune(trimmed)) > 60 {
		trimmed = string([]rune(trimmed)[:60])
	}
	autoTitle := trimmed == ""
	if autoTitle {
		trimmed = fmt.Sprintf("新对话 %d", len(s.order)+1)
	}
	state := &sessionState{
		assistantType: kind,
		id:            s.nextID("session"),
		generation:    s.nextGenerationLocked(0),
		revision:      1,
		sent:          1,
		title:         trimmed,
		autoTitle:     autoTitle,
		status:        agentConstant.StatusIdle,
		createdAt:     now,
		updatedAt:     now,
	}
	if err := s.writer.Open(state.id, state.generation); err != nil {
		return SessionDTO{}, err
	}
	s.coord.Open(coordinator.Blackboard{SessionID: state.id})
	s.changes = append(s.changes, sessionChange{row: state.toModel(now), listID: state.id})
	s.assistantScopes.Store(state.id, kind)
	s.sessions[state.id] = state
	s.order = append(s.order, state.id)
	return state.toDTO(), nil
}

// ListSessions 返回会话摘要列表。
// 使用：前端聊天页侧栏；边界：最近更新在前，不包含消息内容。
func (s *AgentService) ListSessions() []SessionSummaryDTO {
	s.mu.Lock()
	defer s.unlockSessions()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.lastError = err.Error()
		return []SessionSummaryDTO{}
	}
	result := make([]SessionSummaryDTO, 0, len(s.sessions))
	for _, id := range s.order {
		state, ok := s.sessions[id]
		if !ok {
			continue
		}
		result = append(result, SessionSummaryDTO{
			ID: state.id, AssistantType: state.assistantType,
			Title:        state.title,
			Running:      state.running,
			Status:       state.status,
			MessageCount: len(state.messages),
			UpdatedAt:    state.updatedAt,
		})
	}
	// 简单按更新时间倒序，避免依赖数据库排序。
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j].UpdatedAt > result[i].UpdatedAt {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

// GetSession 返回完整会话快照。
// 使用：首屏、切换及版本断档回补；边界：不存在时返回明确错误。
func (s *AgentService) GetSession(sessionID string) (SessionDTO, error) {
	s.mu.Lock()
	defer s.unlockSessions()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return SessionDTO{}, err
	}
	state, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return SessionDTO{}, errors.New("会话不存在")
	}
	s.flushStreamLocked(state)
	return state.toDTO(), nil
}

// CancelSession 取消指定会话的当前运行。
// 使用：前端停止按钮；边界：无进行中任务时幂等成功。
func (s *AgentService) CancelSession(sessionID string) error {
	s.mu.Lock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	state, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		s.mu.Unlock()
		return errors.New("会话不存在")
	}
	state.autoResumePaused = true
	state.autoResumePending = false
	state.autoResumeQueuedAt = 0
	cancel := state.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.coord.Interrupt(state.id, "已停止当前运行")
}

// DeleteSession 职责：永久删除聊天和黑板；使用：用户显式删除；边界：只撤销未提交审批，独立的游戏回执继续按原身份查回。
// 逻辑流：封闭入口并登记墓碑，取消并等待生产者，撤销提案，再等待单消费者删除屏障提交。
func (s *AgentService) DeleteSession(sessionID string) error {
	id := strings.TrimSpace(sessionID)
	s.mu.Lock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	state := s.sessions[id]
	if state == nil {
		s.mu.Unlock()
		return errors.New("会话不存在")
	}
	state.generation++
	state.stopStreamTimerLocked()
	cancel := state.cancel
	state.cancel = nil
	s.assistantScopes.Delete(id)
	delete(s.sessions, id)
	if s.activeChat == id {
		s.activeChat = ""
	}
	if s.lastChat == id {
		s.lastChat = ""
	}
	for i, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	w := s.writer
	s.deletions.Add(1)
	s.mu.Unlock()
	defer s.deletions.Done()
	s.contextLifecycle("delete", id)
	w.Tombstone(id)
	s.publishHarness("chat.deleted", id)
	s.surface("focus", id, nil)
	if cancel != nil {
		cancel()
	}
	s.coord.Remove(id)
	state.runs.Wait()
	s.mu.Lock()
	if s.runningID == id {
		s.runningID = ""
	}
	s.mu.Unlock()
	proposalErr := s.revokeSessionProposals(id)
	ctx, release := context.WithTimeout(context.Background(), 4*time.Second)
	defer release()
	err := w.Delete(ctx, id)
	s.emitSessionUpdated(sessionChange{listID: id, deleted: true})
	return errors.Join(proposalErr, err)
}

// revokeSessionProposals 职责：仅对该聊天的未提交意图执行 CAS 撤销；使用：生产者退出之后；边界：竞态中已提交的动作原样保留。
func (s *AgentService) revokeSessionProposals(id string) error {
	rows, err := agentStore.ProposedActions()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ChatSessionID != id {
			continue
		}
		if _, closeErr := s.closeProposal(row, "revoked"); closeErr != nil {
			current, loadErr := agentStore.LoadGameAction(row.Owner, row.ID)
			if loadErr != nil || current.Status == "proposed" {
				err = errors.Join(err, closeErr, loadErr)
			}
		}
	}
	return err
}
