package store

// 文件职责：实现 AI 会话与消息的 SQLite 连接校验、快照读取、新建与删除。
// 使用：service/agent 在加载、创建与删除会话时调用本包导出函数。
// 边界：只操作 agent_sessions 与 agent_messages 表；不管理内存状态、不调用 LLM/MCP、不记录审计日志。

import (
	"fmt"

	"DysonSphereBox/core"
	agentModel "DysonSphereBox/model/agent"

	"gorm.io/gorm"
)

// requireDB 获取已初始化的全局 SQLite 连接。
// 职责：统一校验数据库生命周期状态并返回 core.GLOBAL.DB。
// 使用：本包所有导出读写方法入口调用。
// 边界：数据库尚未初始化时返回中文错误，不自行创建连接。
func requireDB() (*gorm.DB, error) {
	if core.GLOBAL.DB == nil {
		return nil, fmt.Errorf("本地数据库尚未就绪")
	}
	return core.GLOBAL.DB, nil
}

// LoadSessions 查询全部会话及其消息，按创建与写入顺序返回。
// 职责：为服务层首次加载会话缓存提供完整持久化快照。
// 使用：AgentService.ensureSessionsLoadedLocked 调用。
// 边界：只读；会话按 createdAt、id 升序，消息按自增 id 升序分组；无记录时返回空切片与空映射。
func LoadSessions() ([]agentModel.Session, map[string][]agentModel.Message, error) {
	db, err := requireDB()
	if err != nil {
		return nil, nil, err
	}
	var sessions []agentModel.Session
	if err := db.Order("created_at ASC, id ASC").Find(&sessions).Error; err != nil {
		return nil, nil, fmt.Errorf("读取 AI 会话列表失败：%w", err)
	}
	var messages []agentModel.Message
	if err := db.Order("id ASC").Find(&messages).Error; err != nil {
		return nil, nil, fmt.Errorf("读取 AI 会话消息失败：%w", err)
	}
	grouped := make(map[string][]agentModel.Message, len(sessions))
	for _, message := range messages {
		grouped[message.SessionID] = append(grouped[message.SessionID], message)
	}
	return sessions, grouped, nil
}

// CreateSession 写入新的 AI 会话元数据。
// 职责：把服务层构造的会话模型持久化到 agent_sessions。
// 使用：AgentService.CreateSession 校验通过后调用。
// 边界：不校验会话数量或标题业务规则；写入失败返回带原因的中文错误。
func CreateSession(session agentModel.Session) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	if err := db.Create(&session).Error; err != nil {
		return fmt.Errorf("保存 AI 会话失败：%w", err)
	}
	return nil
}

// DeleteSession 在事务中删除会话及其全部消息。
// 职责：保证会话记录与消息行同时移除，避免残留孤立消息。
// 使用：AgentService.DeleteSession 校验会话存在后调用。
// 边界：只删除数据库记录，不停止运行中的 goroutine；记录不存在时幂等成功。
func DeleteSession(sessionID string) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("session_id = ?", sessionID).Delete(&agentModel.Message{}).Error; err != nil {
			return fmt.Errorf("删除 AI 会话消息失败：%w", err)
		}
		if err := tx.Where("id = ?", sessionID).Delete(&agentModel.Session{}).Error; err != nil {
			return fmt.Errorf("删除 AI 会话失败：%w", err)
		}
		return nil
	})
}
