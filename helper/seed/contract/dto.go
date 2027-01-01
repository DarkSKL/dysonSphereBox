package seedcontract

// 文件职责：统一状态与星图输入输出。使用：供 Wails 生成类型。边界：不依赖服务和存储层。

import "DysonSphereBox/helper/seed/engine"

// Status 职责：统一接口状态。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type Status struct {
	// Code 稳定状态码。
	Code string `json:"code"`
	// Message 中文提示。
	Message string `json:"message"`
	// Suggestion 处理建议。
	Suggestion string `json:"suggestion,omitempty"`
	// Detail 技术详情。
	Detail string `json:"detail,omitempty"`
}

// Meta 职责：运行时能力与白名单。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type Meta struct {
	// EngineVersion 引擎版本。
	EngineVersion string `json:"engineVersion"`
	// RuleVersion 规则版本。
	RuleVersion int `json:"ruleVersion"`
	// ProtocolVersion 协议版本。
	ProtocolVersion int `json:"protocolVersion"`
	// MaxConcurrency 本机并发上限。
	MaxConcurrency int `json:"maxConcurrency"`
	// DefaultConcurrency 默认并发。
	DefaultConcurrency int `json:"defaultConcurrency"`
	// StarCounts 星数选项。
	StarCounts []int `json:"starCounts"`
	// ResourceMultipliers 矿量倍率。
	ResourceMultipliers []float64 `json:"resourceMultipliers"`
	// HiveInitialColonies 初始占领选项。
	HiveInitialColonies []float64 `json:"hiveInitialColonies"`
	// HiveMaxDensities 密度选项。
	HiveMaxDensities []float64 `json:"hiveMaxDensities"`
	// DefaultParams 默认世界参数。
	DefaultParams engine.GameDesc `json:"defaultParams"`
	// PageSize 分页大小。
	PageSize int `json:"pageSize"`
	// MaxSeed 种子上限。
	MaxSeed int32 `json:"maxSeed"`
	// MaxSeedListLength 列表上限。
	MaxSeedListLength int `json:"maxSeedListLength"`
	// MaxRuleDepth 规则深度。
	MaxRuleDepth int `json:"maxRuleDepth"`
	// MaxRuleLeaves 规则叶子上限。
	MaxRuleLeaves int `json:"maxRuleLeaves"`
	// MaxRuleNodes 规则节点上限。
	MaxRuleNodes int `json:"maxRuleNodes"`
	// MaxSearchGroups 星系条件组上限。
	MaxSearchGroups int `json:"maxSearchGroups"`
}

// GalaxyRequest 职责：星图生成参数。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type GalaxyRequest struct {
	// Seed 星系种子。
	Seed int32 `json:"seed"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// ResourceMode 资源口径。
	ResourceMode engine.ResourceMode `json:"resourceMode"`
}

// StarLandRequest 职责：检验行星适建面积。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type StarLandRequest struct {
	// Seed 星系种子。
	Seed int32 `json:"seed"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// StarIndex 零基恒星序号。
	StarIndex int `json:"starIndex"`
}

// StarLand 职责：按行星顺序返回适建面积。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type StarLand struct {
	// StarIndex 零基恒星序号。
	StarIndex int `json:"starIndex"`
	// LandPercents 适建百分比。
	LandPercents []float64 `json:"landPercents"`
}

// FilterGalaxyRequest 职责：星图规则预览。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type FilterGalaxyRequest struct {
	// Seed 星系种子。
	Seed int32 `json:"seed"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// RuleDraft 展示单位规则。
	RuleDraft map[string]any `json:"ruleDraft,omitempty"`
	// ConditionGroups 可选恒星条件组。
	ConditionGroups [][]SearchGroupDTO `json:"conditionGroups,omitempty"`
}

// FilterGalaxy 职责：筛选结果。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type FilterGalaxy struct {
	// Seed 星系种子。
	Seed int32 `json:"seed"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// Indexes 命中恒星索引。
	Indexes []int `json:"indexes"`
	// EngineVersion 引擎版本。
	EngineVersion string `json:"engineVersion"`
	// RuleVersion 规则版本。
	RuleVersion int `json:"ruleVersion"`
}

// StatusResponse 职责：返回操作状态。使用：供页面解包。边界：失败仅检查状态。
type StatusResponse struct {
	Status
}

// MetaResponse 职责：返回引擎配置。使用：供页面解包。边界：失败仅检查状态。
type MetaResponse struct {
	Status
	// Data 成功时的业务数据。
	Data Meta `json:"data"`
}

// GalaxyResponse 职责：返回星图。使用：供页面解包。边界：失败仅检查状态。
type GalaxyResponse struct {
	Status
	// Data 成功时的业务数据。
	Data *engine.GalaxyView `json:"data"`
}

// StarLandResponse 职责：返回适建面积。使用：供页面解包。边界：失败仅检查状态。
type StarLandResponse struct {
	Status
	// Data 成功时的业务数据。
	Data StarLand `json:"data"`
}

// FilterGalaxyResponse 职责：返回星图筛选。使用：供页面解包。边界：失败仅检查状态。
type FilterGalaxyResponse struct {
	Status
	// Data 成功时的业务数据。
	Data FilterGalaxy `json:"data"`
}

// ProfileListResponse 职责：返回档案列表。使用：供页面解包。边界：失败仅检查状态。
type ProfileListResponse struct {
	Status
	// Data 成功时的业务数据。
	Data []ProfileDTO `json:"data"`
}

// ProfileResponse 职责：返回单份档案。使用：供页面解包。边界：失败仅检查状态。
type ProfileResponse struct {
	Status
	// Data 成功时的业务数据。
	Data ProfileDTO `json:"data"`
}

// SearchStateResponse 职责：返回扫描状态。使用：供页面解包。边界：失败仅检查状态。
type SearchStateResponse struct {
	Status
	// Data 成功时的业务数据。
	Data SearchProgressEvent `json:"data"`
}

// HitPageResponse 职责：返回命中页。使用：供页面解包。边界：失败仅检查状态。
type HitPageResponse struct {
	Status
	// Data 成功时的业务数据。
	Data HitPage `json:"data"`
}

// RuleImportResponse 职责：返回规则导入。使用：供页面解包。边界：失败仅检查状态。
type RuleImportResponse struct {
	Status
	// Data 成功时的业务数据。
	Data RuleImport `json:"data"`
}

// SeedListImportResponse 职责：返回种子表摘要。使用：供页面解包。边界：失败仅检查状态。
type SeedListImportResponse struct {
	Status
	// Data 成功时的业务数据。
	Data SeedListImport `json:"data"`
}

// ExportFileResponse 职责：返回文件导出。使用：供页面解包。边界：失败仅检查状态。
type ExportFileResponse struct {
	Status
	// Data 成功时的业务数据。
	Data ExportFile `json:"data"`
}

// LegacyProfileImportResponse 职责：返回迁移结果。使用：供页面解包。边界：失败仅检查状态。
type LegacyProfileImportResponse struct {
	Status
	// Data 成功时的业务数据。
	Data LegacyProfileImport `json:"data"`
}
