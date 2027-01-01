package seed

// 文件职责：紧凑有序种子表。使用：由存储层访问。边界：不参与前端传输。

// SeedList 职责：紧凑有序种子表。使用：由种子存储层持久化。边界：不包含界面状态。
type SeedList struct {
	// ProfileID 所属档案。
	ProfileID string `gorm:"primaryKey"`
	// Count 种子总数。
	Count int
	// SeedsBlob 小端序四字节整数列表。
	SeedsBlob []byte
}

// TableName 职责：固定表名。使用：自动迁移和查询共用。边界：不依赖默认命名策略。
func (SeedList) TableName() string { return "seed_lists" }
