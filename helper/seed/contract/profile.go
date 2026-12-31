package seedcontract

// 文件职责：定义搜索档案与连续水位。使用：供 Wails 生成类型。边界：不依赖服务和存储层。

import "DysonSphereBox/helper/seed/engine"

// SearchGroupDTO 职责：一个计数组。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SearchGroupDTO struct {
	// Draft 展示单位草稿。
	Draft map[string]any `json:"draft"`
	// Compare 数量比较符。
	Compare string `json:"compare"`
	// Count 恒星数量。
	Count int `json:"count"`
}

// SearchPlanDTO 职责：不含种子明细的编辑快照。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SearchPlanDTO struct {
	// Mode 恒星或星系模式。
	Mode string `json:"mode"`
	// Start 含首个种子。
	Start int32 `json:"start"`
	// End 含末个种子。
	End int32 `json:"end"`
	// HasSeedList 是否使用独立种子表。
	HasSeedList bool `json:"hasSeedList"`
	// SeedCount 独立列表长度。
	SeedCount int `json:"seedCount"`
	// ConditionGroups 行间且行内或的规则组。
	ConditionGroups [][]SearchGroupDTO `json:"conditionGroups"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
}

// ProfileDTO 职责：档案及连续进度。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type ProfileDTO struct {
	// ID 档案编号。
	ID string `json:"id"`
	// Name 档案名。
	Name string `json:"name"`
	// Mode 搜索模式。
	Mode string `json:"mode"`
	// Plan 条件快照。
	Plan SearchPlanDTO `json:"plan"`
	// EngineVersion 历史引擎版本。
	EngineVersion string `json:"engineVersion"`
	// RuleVersion 历史规则版本。
	RuleVersion int `json:"ruleVersion"`
	// Concurrency 工作并发数。
	Concurrency int `json:"concurrency"`
	// NextPosition 续扫偏移。
	NextPosition int64 `json:"nextPosition"`
	// TotalCount 来源总数。
	TotalCount int64 `json:"totalCount"`
	// TotalHits 命中条数。
	TotalHits int64 `json:"totalHits"`
	// Status 扫描状态。
	Status string `json:"status"`
	// Cancelled 用户取消标志。
	Cancelled bool `json:"cancelled"`
	// LastError 失败说明。
	LastError string `json:"lastError"`
	// UpdatedAtMs 最近更新时间。
	UpdatedAtMs int64 `json:"updatedAtMs"`
}

// SaveProfileRequest 职责：保存或另存搜索计划。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SaveProfileRequest struct {
	// ProfileID 续扫或保存档案编号。
	ProfileID string `json:"profileId,omitempty"`
	// Name 档案名。
	Name string `json:"name"`
	// Concurrency 并发数。
	Concurrency int `json:"concurrency"`
	// SeedListToken 临时列表编号。
	SeedListToken string `json:"seedListToken,omitempty"`
	// SourceProfileID 复制列表的档案。
	SourceProfileID string `json:"sourceProfileId,omitempty"`
	// Plan 条件快照。
	Plan SearchPlanDTO `json:"plan"`
}

// StartSearchRequest 职责：开始或恢复扫描。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type StartSearchRequest struct {
	// ProfileID 续扫或保存档案编号。
	ProfileID string `json:"profileId,omitempty"`
	// Name 档案名。
	Name string `json:"name"`
	// Concurrency 并发数。
	Concurrency int `json:"concurrency"`
	// SeedListToken 临时列表编号。
	SeedListToken string `json:"seedListToken,omitempty"`
	// SourceProfileID 复制列表的档案。
	SourceProfileID string `json:"sourceProfileId,omitempty"`
	// Resume 是否从已保存水位恢复。
	Resume bool `json:"resume"`
	// Plan 新建条件快照。
	Plan *SearchPlanDTO `json:"plan,omitempty"`
}

// SearchProgressEvent 职责：已提交进度和速率遥测。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type SearchProgressEvent struct {
	// ProfileID 档案编号。
	ProfileID string `json:"profileId"`
	// Mode 搜索模式。
	Mode string `json:"mode"`
	// Status 扫描状态。
	Status string `json:"status"`
	// NextPosition 已确认偏移。
	NextPosition int64 `json:"nextPosition"`
	// Total 来源长度。
	Total int64 `json:"total"`
	// TotalHits 已落盘命中数。
	TotalHits int64 `json:"totalHits"`
	// ScanRate 平滑速率。
	ScanRate float64 `json:"scanRate"`
	// RateHistory 最近速率采样。
	RateHistory []float64 `json:"rateHistory"`
	// ETASeconds 预计剩余秒数。
	ETASeconds *float64 `json:"etaSeconds"`
	// Error 失败详情。
	Error string `json:"error"`
	// Done 是否已停止。
	Done bool `json:"done"`
}

// HitDTO 职责：单条命中。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type HitDTO struct {
	// Position 来源内偏移。
	Position int64 `json:"position"`
	// Seed 种子值。
	Seed int32 `json:"seed"`
	// Indexes 命中恒星序号。
	Indexes []int `json:"indexes"`
}

// HitPage 职责：档案分页。使用：桌面服务与页面交换。边界：不直接使用持久化模型。
type HitPage struct {
	// ProfileID 档案编号。
	ProfileID string `json:"profileId"`
	// Page 从一开始的页码。
	Page int `json:"page"`
	// PageSize 每页大小。
	PageSize int `json:"pageSize"`
	// TotalHits 命中总数。
	TotalHits int64 `json:"totalHits"`
	// Items 当前页内容。
	Items []HitDTO `json:"items"`
}
