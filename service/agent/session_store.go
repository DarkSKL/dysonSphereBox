package agent

// 文件职责：实现 AI 会话缓存从 SQLite 恢复、会话与消息模型转换以及写穿透持久化辅助。
// 使用：service/agent/session.go 与 service/agent/service.go 在持有 AgentService.mu 时调用。
// 边界：不定义 Wails 接口或事件；只负责模型转换、一次性加载与会话表读写；运行态字段不持久化。

import (
	"encoding/json"
	"errors"
	"fmt"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	agentStore "DysonSphereBox/helper/agent/store"
	agentModel "DysonSphereBox/model/agent"

	"gorm.io/datatypes"
)

// ensureSessionsLoadedLocked 首次访问时从 SQLite 恢复全部会话与消息。
// 职责：将持久化会话还原为内存 sessionState 集合，消息按原顺序回填并重置运行态。
// 使用：所有会话读写与状态查询在持有 AgentService.mu 时调用。
// 边界：加载失败不标记 sessionsLoaded 且不覆盖当前内存集合；每个会话最多保留最近 DefaultMaxMessages 条消息。
// 逻辑流：1. 检查已加载标记与数据库 => 2. 查询会话与消息 => 3. 逐会话转换消息并重建状态 => 4. 写入 sessions/order 并标记已加载。
func (s *AgentService) ensureSessionsLoadedLocked() error {
	if s.sessionsLoaded {
		return nil
	}
	if core.GLOBAL.DB == nil {
		return errors.New("数据库尚未就绪")
	}
	sessions, grouped, err := agentStore.LoadSessions()
	if err != nil {
		return err
	}
	loadedSessions := make(map[string]*sessionState, len(sessions))
	loadedOrder := make([]string, 0, len(sessions))
	for _, row := range sessions {
		rows := grouped[row.ID]
		if len(rows) > agentConstant.DefaultMaxMessages {
			rows = rows[len(rows)-agentConstant.DefaultMaxMessages:]
		}
		state := &sessionState{
			id:               row.ID,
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
	s.sessions = loadedSessions
	s.order = loadedOrder
	s.sessionsLoaded = true
	return nil
}

// toModel 将内存会话状态转换为会话持久化模型。
// 职责：复制会话标识、标题、自动命名标记与创建时间，并写入指定更新时间。
// 使用：CreateSession 与 appendMessageLocked 在持有 AgentService.mu 时调用。
// 边界：不复制运行态、取消函数、待合并通知或自动恢复字段；updatedAt 由调用方按业务动作传入。
func (state *sessionState) toModel(updatedAt int64) agentModel.Session {
	return agentModel.Session{
		ID:               state.id,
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
