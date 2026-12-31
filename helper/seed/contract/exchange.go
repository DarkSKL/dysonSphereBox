package seedcontract

// 文件职责：定义文件交换和历史迁移载荷。使用：供 Wails 生成类型。边界：不依赖服务和存储层。

// RuleExportRequest 职责：规则导出。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type RuleExportRequest struct {
	// Mode 搜索模式。
	Mode string `json:"mode"`
	// ConditionGroups 规则分组。
	ConditionGroups [][]SearchGroupDTO `json:"conditionGroups"`
}

// RuleImport 职责：规则导入。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type RuleImport struct {
	// Mode 搜索模式。
	Mode string `json:"mode"`
	// ConditionGroups 草稿分组。
	ConditionGroups [][]SearchGroupDTO `json:"conditionGroups"`
	// Canceled 是否关闭对话框。
	Canceled bool `json:"canceled"`
}

// SeedListExportRequest 职责：选择要导出的列表。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SeedListExportRequest struct {
	// ProfileID 已持久化的列表档案。
	ProfileID string `json:"profileId,omitempty"`
	// SeedListToken 暂存列表编号。
	SeedListToken string `json:"seedListToken,omitempty"`
}

// SeedListImport 职责：临时列表凭据。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SeedListImport struct {
	// Token 临时令牌。
	Token string `json:"token"`
	// Count 去重后数量。
	Count int `json:"count"`
	// Start 最小种子。
	Start int32 `json:"start"`
	// End 最大种子。
	End int32 `json:"end"`
	// Canceled 是否取消。
	Canceled bool `json:"canceled"`
}

// ExportFile 职责：导出路径与数量。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type ExportFile struct {
	// Path 用户选择的文件路径。
	Path string `json:"path"`
	// Count 写出条数。
	Count int64 `json:"count"`
	// Canceled 是否取消。
	Canceled bool `json:"canceled"`
}

// LegacyProfileImportRequest 职责：按档案分块导入旧数据。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type LegacyProfileImportRequest struct {
	// Profile 历史档案头。
	Profile map[string]any `json:"profile"`
	// Seeds 首次迁移时分块发送的列表。
	Seeds []int32 `json:"seeds,omitempty"`
	// SeedOffset 列表块起点。
	SeedOffset int `json:"seedOffset"`
	// SeedCount 旧列表总长。
	SeedCount int `json:"seedCount"`
	// Hits 当前命中分块。
	Hits []HitDTO `json:"hits"`
	// Offset 命中序号起点。
	Offset int64 `json:"offset"`
	// Final 全部数据已发送。
	Final bool `json:"final"`
}

// LegacyProfileImport 职责：历史档案迁移进度。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type LegacyProfileImport struct {
	// Imported 本轮完成的档案数。
	Imported int `json:"imported"`
	// Skipped 已导入跳过数。
	Skipped int `json:"skipped"`
}
