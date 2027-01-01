package seed

// 文件职责：按档案连续编号的命中。使用：由存储层访问。边界：不参与前端传输。

import "gorm.io/datatypes"

// Hit 职责：按档案连续编号的命中。使用：由种子存储层持久化。边界：不包含界面状态。
type Hit struct {
	// ID 自增主键。
	ID uint `gorm:"primaryKey"`
	// ProfileID 所属档案。
	ProfileID string `gorm:"uniqueIndex:idx_seed_hits_profile_seq"`
	// Seq 零基命中序号。
	Seq int64 `gorm:"uniqueIndex:idx_seed_hits_profile_seq"`
	// Position 来源内偏移。
	Position int64
	// Seed 种子值。
	Seed int32
	// IndexesJSON 恒星索引列表。
	IndexesJSON datatypes.JSON
}

// TableName 职责：固定表名。使用：自动迁移和查询共用。边界：不依赖默认命名策略。
func (Hit) TableName() string { return "seed_hits" }
