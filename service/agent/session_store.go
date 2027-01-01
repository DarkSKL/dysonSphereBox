package agent

// 文件职责：冷启动恢复和不可变写回行转换。使用：内存会话首次加载和短锁内快照。
// 边界：首次读在锁外执行，热路径不访问数据库，运行器与临时思考内容不入库。

import (
	"DysonSphereBox/agent/plugins/coordinator"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agentConstant "DysonSphereBox/agent/constant"
	agentModel "DysonSphereBox/agent/model"
	agentStore "DysonSphereBox/agent/store"
	"DysonSphereBox/core"

	"gorm.io/datatypes"
)

// ensureSessionsLoadedLocked 职责：合并并发冷启动；使用：持有会话锁进入和返回；边界：等待和数据库访问全程无业务锁，失败不发布部分历史。
func (s *AgentService) ensureSessionsLoadedLocked() error {
	for s.loading != nil {
		done := s.loading
		s.mu.Unlock()
		<-done
		s.mu.Lock()
	}
	if s.closed {
		return errors.New("主控正在关闭")
	}
	if s.sessionsLoaded {
		return nil
	}
	if core.GLOBAL.DB == nil {
		return errors.New("数据库尚未就绪")
	}
	s.loading = make(chan struct{})
	s.mu.Unlock()
	sessions, grouped, err := agentStore.LoadSessions()
	var boards []agentModel.Blackboard
	if err == nil {
		boards, err = agentStore.LoadBlackboards()
	}
	s.mu.Lock()
	close(s.loading)
	s.loading = nil
	if err != nil {
		return err
	}
	if s.closed {
		return errors.New("主控正在关闭")
	}
	if len(sessions) > agentConstant.DefaultMaxSessions {
		return errors.New("持久化会话数量超过写回容量")
	}
	restored := make(map[string]coordinator.Blackboard, len(boards))
	for _, row := range boards {
		var b coordinator.Blackboard
		if json.Unmarshal(row.Payload, &b) != nil || b.SessionID != row.SessionID || b.Revision != row.Revision {
			s.lastError = "黑板恢复失败，已隔离损坏的计划"
			b = coordinator.Blackboard{SessionID: row.SessionID, Revision: row.Revision, Status: "error", LastError: s.lastError}
		}
		restored[row.SessionID] = b
	}
	loadedSessions := make(map[string]*sessionState, len(sessions))
	loadedOrder := make([]string, 0, len(sessions))
	for _, row := range sessions {
		if row.ID == "" {
			return errors.New("持久化会话缺少标识")
		}
		rows := grouped[row.ID]
		if len(rows) > agentConstant.DefaultMaxMessages {
			kept := make([]agentModel.Message, 0, agentConstant.DefaultMaxMessages)
			for _, index := range agentStore.MessageWindow(rows) {
				kept = append(kept, rows[index])
			}
			rows = kept
		}
		if row.AssistantType == "" {
			row.AssistantType = "box"
		}
		state := &sessionState{
			assistantType:    row.AssistantType,
			id:               row.ID,
			generation:       s.nextGenerationLocked(row.Generation),
			revision:         row.Revision,
			sent:             row.Revision,
			title:            row.Title,
			autoTitle:        row.AutoTitle,
			systemPromptSent: row.SystemPromptSent,
			status:           agentConstant.StatusIdle,
			createdAt:        row.CreatedAt,
			updatedAt:        row.UpdatedAt,
		}
		messages := make([]ChatMessage, 0, len(rows))
		for _, messageRow := range rows {
			message, err := s.restoreChatMessage(messageRow)
			if err != nil {
				return fmt.Errorf("恢复 AI 会话消息失败：%w", err)
			}
			messages = append(messages, message)
		}
		state.messages = messages
		loadedSessions[state.id] = state
		loadedOrder = append(loadedOrder, state.id)
	}
	s.writer = agentStore.NewWriter(core.GLOBAL.DB)
	for _, state := range loadedSessions {
		if err := s.writer.Open(state.id, state.generation); err != nil {
			return err
		}
		board := restored[state.id]
		board.SessionID = state.id
		// 旧混合会话保留规划记录，恢复到盒子时禁止重新调度。
		if state.assistantType != "game" {
			board.Enabled = false
		}
		state.boardRevision = board.Revision
		s.coord.Open(board)
	}
	for id, st := range loadedSessions {
		s.assistantScopes.Store(id, st.assistantType)
	}
	s.sessions = loadedSessions
	s.order = loadedOrder
	s.sessionsLoaded = true
	return nil
}

// nextGenerationLocked 职责：分配会话代次；使用：创建与恢复；边界：微秒戳可由前端精确表示，时钟回退也不会复用代次。
func (s *AgentService) nextGenerationLocked(previous uint64) uint64 {
	s.generation = max(s.generation+1, previous+1, uint64(time.Now().UnixMicro()))
	return s.generation
}

// toModel 将内存会话状态转换为会话持久化模型。
// 职责：复制会话标识、标题、自动命名标记与创建时间，并写入指定更新时间。
// 使用：CreateSession 与 appendMessageLocked 在持有 AgentService.mu 时调用。
// 边界：不复制运行态、取消函数、待合并通知或自动恢复字段；updatedAt 由调用方按业务动作传入。
func (state *sessionState) toModel(updatedAt int64) agentModel.Session {
	return agentModel.Session{
		ID: state.id, AssistantType: state.assistantType,
		Generation:       state.generation,
		Revision:         state.revision,
		Title:            state.title,
		AutoTitle:        state.autoTitle,
		SystemPromptSent: state.systemPromptSent,
		CreatedAt:        state.createdAt,
		UpdatedAt:        updatedAt,
	}
}

// messageModel 将前端会话消息转换为数据库消息行。
// 职责：复制消息展示与模型历史字段，并把非空工具调用序列化为 JSON 列。
// 使用：appendMessageLocked 在写入事务前调用。
// 边界：不修改消息内容或裁剪工具参数；序列化失败返回中文错误，不写入数据库。
func (s *AgentService) messageModel(sessionID string, message ChatMessage) (agentModel.Message, error) {
	row := agentModel.Message{
		MessageID:          message.ID,
		SessionID:          sessionID,
		Role:               message.Role,
		Content:            message.Content,
		ReasoningSignature: message.ReasoningSignature,
		ToolName:           message.ToolName,
		ToolCallID:         message.ToolCallID,
		IsError:            message.IsError,
		Kind:               message.Kind,
		GroupID:            message.GroupID,
		TaskID:             message.TaskID,
		Status:             message.Status,
		CreatedAt:          message.CreatedAt,
	}
	if len(message.ToolCalls) > 0 {
		encoded, err := json.Marshal(message.ToolCalls)
		if err != nil {
			return agentModel.Message{}, fmt.Errorf("序列化 AI 工具调用记录失败：%w", err)
		}
		row.ToolCalls = datatypes.JSON(encoded)
	}
	return row, nil
}

// restoreChatMessage 将数据库消息行还原为前端会话消息。
// 职责：恢复消息标识、角色、内容、状态与工具调用 JSON。
// 使用：ensureSessionsLoadedLocked 遍历消息行时调用。
// 边界：工具调用 JSON 损坏时返回错误并中止加载，不静默丢弃消息结构。
func (s *AgentService) restoreChatMessage(row agentModel.Message) (ChatMessage, error) {
	message := ChatMessage{
		ID:                 row.MessageID,
		Role:               row.Role,
		Content:            row.Content,
		ReasoningSignature: row.ReasoningSignature,
		ToolName:           row.ToolName,
		ToolCallID:         row.ToolCallID,
		IsError:            row.IsError,
		Kind:               row.Kind,
		GroupID:            row.GroupID,
		TaskID:             row.TaskID,
		Status:             row.Status,
		CreatedAt:          row.CreatedAt,
	}
	if len(row.ToolCalls) > 0 {
		var calls []ToolCallInfo
		if err := json.Unmarshal([]byte(row.ToolCalls), &calls); err != nil {
			return ChatMessage{}, fmt.Errorf("消息 %s 的工具调用数据无效：%w", row.MessageID, err)
		}
		message.ToolCalls = calls
	}
	return message, nil
}
