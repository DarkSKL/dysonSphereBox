package seed

// 文件职责：档案、引擎口径与已确认进度。使用：由存储层访问。边界：不参与前端传输。

import (
	"gorm.io/datatypes"
	"time"
)

// Profile 职责：档案、引擎口径与已确认进度。使用：由种子存储层持久化。边界：不包含界面状态。
type Profile struct {
	// ID 档案唯一编号。
	ID string `gorm:"primaryKey;size:64"`
	// Name 显示名。
	Name string
	// Mode 搜索模式。
	Mode string `gorm:"index"`
	// EngineVersion 引擎版本。
	EngineVersion string
	// RuleVersion 规则版本。
	RuleVersion int
	// PlanJSON 不含列表的规则快照。
	PlanJSON datatypes.JSON
	// Concurrency 扫描并发。
	Concurrency int
	// NextPosition 下一待扫描偏移。
	NextPosition int64
	// TotalCount 来源总长。
	TotalCount int64
	// TotalHits 已提交命中数。
	TotalHits int64
	// Status 扫描状态。
	Status string
	// Cancelled 用户取消标志。
	Cancelled bool
	// LastError 最近失败原因。
	LastError string
	// UpdatedAtMs 排序时间。
	UpdatedAtMs int64 `gorm:"index"`
	// CreatedAt 创建时间。
	CreatedAt time.Time
	// UpdatedAt 更新时间。
	UpdatedAt time.Time
}

// TableName 职责：固定表名。使用：自动迁移和查询共用。边界：不依赖默认命名策略。
func (Profile) TableName() string { return "seed_profiles" }
