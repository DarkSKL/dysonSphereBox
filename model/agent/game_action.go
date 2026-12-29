package agent

import "gorm.io/datatypes"

// GameAction 职责：记录经预演的动作意图及原操作回执；使用：游戏助手动作审批和异常恢复；边界：未知结果禁止自动重发。
type GameAction struct {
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
