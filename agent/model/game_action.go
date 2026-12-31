package model

// 文件职责：保存跨重启的动作凭据。使用：统一主控审批与恢复。边界：聊天会话和真实进档分别绑定。

import "gorm.io/datatypes"

// GameAction 职责：记录经预演的动作意图及原操作回执；使用：主控动作审批和异常恢复；边界：未知结果禁止自动重发。
type GameAction struct {
	// ChatSessionID 职责：绑定发起对话；使用：双视图按会话筛选；边界：旧记录为空，不与进档 ID 混用。
	ChatSessionID string `gorm:"index"`
	// GroupID 职责：标识用户原始请求；使用：审计与审批；边界：不能替代操作号。
	GroupID     string
	ID          string `gorm:"primaryKey;size:120"`
	Owner       string `gorm:"not null;index"`
	GoalID      string `gorm:"not null;index"`
	SessionID   string `gorm:"not null;index"`
	TaskID      string
	Role        string
	Name        string
	PlanVersion int
	ControlID   string
	Status      string `gorm:"not null;index"`
	Args        datatypes.JSON
	Preview     datatypes.JSON
	World       datatypes.JSON
	Receipt     datatypes.JSON
	Message     string
	ExpiresAt   int64
	CreatedAt   int64 `gorm:"autoCreateTime:false"`
	UpdatedAt   int64 `gorm:"autoUpdateTime:false"`
}

// TableName 职责：指定独立动作台账；使用：迁移；边界：不会修改目标历史表。
func (GameAction) TableName() string { return "agent_game_actions" }
