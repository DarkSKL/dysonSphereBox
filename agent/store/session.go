package store

// 文件职责：为会话首次恢复提供只读历史与黑板快照。
// 使用：service/agent 在冷加载时读取持久化历史。
// 边界：不管理内存状态、执行模型或记录审计日志。

import (
	"fmt"

	agentModel "DysonSphereBox/agent/model"
	"DysonSphereBox/core"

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
// 边界：只读；会话按 createdAt、id 升序，消息按修订号和自增 id 升序分组；无记录时返回空切片与空映射。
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
	if err := db.Order("revision ASC, id ASC").Find(&messages).Error; err != nil {
		return nil, nil, fmt.Errorf("读取 AI 会话消息失败：%w", err)
	}
	grouped := make(map[string][]agentModel.Message, len(sessions))
	for _, message := range messages {
		grouped[message.SessionID] = append(grouped[message.SessionID], message)
	}
	return sessions, grouped, nil
}

// LoadBlackboards 职责：批量恢复黑板；使用：会话冷加载；边界：不唤醒任何后台模型。
func LoadBlackboards() ([]agentModel.Blackboard, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var boards []agentModel.Blackboard
	err = db.Find(&boards).Error
	return boards, err
}
