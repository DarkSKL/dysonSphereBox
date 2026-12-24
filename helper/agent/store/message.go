package store

// 文件职责：实现 AI 会话单条消息的追加、会话元数据同步更新与历史裁剪事务。
// 使用：service/agent 每次向会话追加消息时调用。
// 边界：不管理内存消息列表、不判断消息业务状态；只写入 agent_messages 并刷新 agent_sessions 的标题与更新时间。

import (
	"fmt"

	agentModel "DysonSphereBox/model/agent"

	"gorm.io/gorm"
)

// AppendMessage 在单个事务中追加消息、刷新会话元数据并裁剪超出上限的旧消息。
// 职责：保证消息行、会话标题/自动标题/更新时间与数量上限在数据库侧保持一致。
// 使用：AgentService.appendMessageLocked 在追加用户、助手、工具或通知消息时调用。
// 边界：keep <= 0 时不裁剪；会话行不存在时不自动补建；任一步失败整体回滚。
// 逻辑流：1. 插入消息行 => 2. 更新会话标题与更新时间 => 3. 按 id 倒序保留最近 keep 条并删除更旧消息 => 4. 提交事务。
func AppendMessage(session agentModel.Session, message agentModel.Message, keep int) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&message).Error; err != nil {
			return fmt.Errorf("保存 AI 会话消息失败：%w", err)
		}
		updates := map[string]interface{}{
			"title":              session.Title,
			"auto_title":         session.AutoTitle,
			"system_prompt_sent": session.SystemPromptSent,
			"updated_at":         session.UpdatedAt,
		}
		result := tx.Model(&agentModel.Session{}).Where("id = ?", session.ID).Updates(updates)
		if result.Error != nil {
			return fmt.Errorf("更新 AI 会话摘要失败：%w", result.Error)
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("更新 AI 会话摘要失败：会话不存在")
		}
		if keep > 0 {
			recentIDs := tx.Model(&agentModel.Message{}).
				Select("id").
				Where("session_id = ?", session.ID).
				Order("id DESC").
				Limit(keep)
			if err := tx.Where("session_id = ? AND id NOT IN (?)", session.ID, recentIDs).
				Delete(&agentModel.Message{}).Error; err != nil {
				return fmt.Errorf("裁剪 AI 会话历史失败：%w", err)
			}
		}
		return nil
	})
}
