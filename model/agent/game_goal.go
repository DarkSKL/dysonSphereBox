package agent

// 文件职责：定义游戏助手独立长期目标的持久化记录。
// 使用：SQLite 模型注册、目标恢复及历史列表；边界：不与普通聊天会话共享数据表，不保存模型密钥。

import "gorm.io/datatypes"

// GameGoal 职责：保存目标身份、归属及原子状态快照；使用：游戏助手持久化服务；边界：完整消息、计划和绑定快照均在 Data 中随版本一起保存。
type GameGoal struct {
	// ID 职责：目标标识；使用：主键与恢复选择；边界：创建后保持不变。
	ID string `gorm:"primaryKey;size:120"`
	// Owner 职责：玩家归属；使用：按账号或本地身份查询；边界：不同玩家记录隔离。
	Owner string `gorm:"not null;index:idx_game_goal_owner_active"`
	// Active 职责：是否当前活动目标；使用：恢复时选择；边界：同一归属仅保留一条活动记录。
	Active bool `gorm:"not null;index:idx_game_goal_owner_active"`
	// Objective 职责：玩家原始目标；使用：目标展示及规划输入；边界：保留完整原文。
	Objective string `gorm:"type:text;not null"`
	// Status 职责：最近规划运行状态；使用：重启恢复；边界：运行中状态恢复为中断。
	Status string `gorm:"not null"`
	// PlanVersion 职责：计划版本；使用：变更追踪；边界：仅成功保存新计划时递增。
	PlanVersion int `gorm:"not null;default:0"`
	// Data 职责：状态快照；使用：恢复计划与对话；边界：不包含模型密钥。
	Data datatypes.JSON `gorm:"type:json"`
	// CreatedAt 职责：创建时间；使用：目标历史排序；边界：服务端生成的毫秒时间。
	CreatedAt int64 `gorm:"autoCreateTime:false"`
	// UpdatedAt 职责：最近更新时间；使用：排序与回显；边界：状态提交时更新。
	UpdatedAt int64 `gorm:"autoUpdateTime:false;index"`
}

// TableName 职责：指定目标表名；使用：AutoMigrate 与查询；边界：仅返回固定名称。
func (GameGoal) TableName() string { return "agent_game_goals" }
