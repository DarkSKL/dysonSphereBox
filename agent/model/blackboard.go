package model

// 文件职责：保存版本化会话黑板。使用：跟随会话异步写回和删除。边界：只存结构化摘要，不保存运行时或原始任务结果。

import "gorm.io/datatypes"

// Blackboard 职责：每个聊天会话保存一份黑板；使用：按修订号条件更新；边界：独立于游戏进档与动作台账。
type Blackboard struct {
	SessionID string         `gorm:"column:session_id;type:varchar(64);primaryKey"`   // 聊天会话主键。
	Revision  uint64         `gorm:"column:revision;not null;default:0"`              // 黑板单调版本。
	Payload   datatypes.JSON `gorm:"column:payload;type:text;not null"`               // 受限的黑板快照。
	UpdatedAt int64          `gorm:"column:updated_at;not null;autoUpdateTime:false"` // 业务变更时间。
}

// TableName 职责：固定表名；使用：迁移和写回；边界：不读取数据库。
func (Blackboard) TableName() string { return "agent_blackboards" }
