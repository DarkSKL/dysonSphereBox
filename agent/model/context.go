package model

// 文件职责：声明用户隔离的派生记录和独立用量账本。使用：自动迁移。边界：不保存连接凭据或对话副本。

// ContextRecord 职责：以统一版本头记录知识、检查点、样本和配置；使用：按用户及种类分页；边界：会话来源参加删除屏障。
type ContextRecord struct {
	Owner                                   string `gorm:"primaryKey;index:idx_ctx_list,priority:1"`
	ID                                      string `gorm:"primaryKey"`
	Revision                                uint64 `gorm:"primaryKey;autoIncrement:false"`
	SchemaVersion                           int    `gorm:"default:1"`
	Current                                 bool   `gorm:"index:idx_ctx_list,priority:3"`
	Kind                                    string `gorm:"index:idx_ctx_list,priority:2"`
	Status                                  string
	SessionID                               string `gorm:"index"`
	Generation                              uint64
	Source, SourceRef, Fingerprint          string
	Body, Conditions, Limitations, Evidence string
	CreatedAt, UpdatedAt                    int64 `gorm:"autoCreateTime:milli;autoUpdateTime:false"`
}

// LearningUsage 职责：每个样本只预留一次；使用：按发出日核算；边界：未知用量保持预留。
type LearningUsage struct {
	Owner                  string `gorm:"primaryKey;index:idx_ctx_day,priority:1;uniqueIndex:idx_ctx_job"`
	Sample                 string `gorm:"primaryKey"`
	JobID                  string `gorm:"uniqueIndex:idx_ctx_job"`
	Day                    string `gorm:"index:idx_ctx_day,priority:2"`
	Revision, SlotRevision uint64
	SchemaVersion          int `gorm:"default:1"`
	State                  string
	Reserved               int
	Actual                 *int
	CreatedAt, UpdatedAt   int64 `gorm:"autoCreateTime:milli;autoUpdateTime:milli"`
}
