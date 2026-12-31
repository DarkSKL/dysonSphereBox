package encyclopedia

// 文件职责：定义离线图鉴 schema v2 数据模型、序列化结构与 MCP 查询结果 DTO。
// 使用：数据集加载、检索逻辑、service/system 业务契约与 service/agent 工具 Handler。
// 边界：只描述只读静态数据与查询摘要，不包含文件路径、前端页面状态或写入能力。

// Source 职责：描述图鉴数据集来源；使用：清单溯源；边界：只记录离线原版数据来源。
type Source struct {
	Name            string   `json:"name"`
	GameVersion     string   `json:"gameVersion,omitempty"`
	SteamBuildID    any      `json:"steamBuildId,omitempty"`
	ResourcesSHA256 string   `json:"resourcesSha256,omitempty"`
	UsedFor         []string `json:"usedFor,omitempty"`
}

// Manifest 职责：描述图鉴数据集版本、来源与分片清单；使用：查询结果附带版本信息；边界：不驱动动态导入。
type Manifest struct {
	SchemaVersion  int               `json:"schemaVersion"`
	DatasetVersion string            `json:"datasetVersion"`
	GameVersion    string            `json:"gameVersion"`
	GeneratedAt    string            `json:"generatedAt"`
	Sources        []Source          `json:"sources"`
	Shards         map[string]string `json:"shards"`
	Counts         map[string]int    `json:"counts"`
}

// Name 职责：保存条目中英文名称；使用：搜索与展示；边界：中文名必有，英文名可为空。
type Name struct {
	Zh string `json:"zh"`
	En string `json:"en,omitempty"`
}

// Property 职责：保存条目属性；使用：实体详情；边界：数值使用 JSON 原始数字词法，单位可为空。
type Property struct {
	Label string `json:"label"`
	Value any    `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

// Relation 职责：描述条目关联；使用：实体详情与关联名称解析；边界：只引用已收录的 kind:id，前置科技可附带等级。
type Relation struct {
	Type     string  `json:"type"`
	Target   string  `json:"target"`
	Level    int     `json:"level,omitempty"`
	Quantity float64 `json:"quantity,omitempty"`
	Unit     string  `json:"unit,omitempty"`
}

// Research 职责：保存科技原型等级区间与哈希系数；使用：科技详情；边界：不计算游戏运行时研究进度。
type Research struct {
	Level     int   `json:"level"`
	MaxLevel  int   `json:"maxLevel"`
	HashBase  int64 `json:"hashBase"`
	HashCoef1 int64 `json:"hashCoef1"`
	HashCoef2 int64 `json:"hashCoef2"`
}

// Entry 职责：保存单个图鉴实体原始结构；使用：加载分片与详情查询；边界：不包含可执行内容。
type Entry struct {
	ID          string     `json:"id"`
	GameID      int        `json:"gameId,omitempty"`
	Kind        string     `json:"kind"`
	Name        Name       `json:"name"`
	Aliases     []string   `json:"aliases,omitempty"`
	Description string     `json:"description,omitempty"`
	Effect      string     `json:"effect,omitempty"`
	Research    *Research  `json:"research,omitempty"`
	Probability *float64   `json:"probability,omitempty"`
	Tags        []string   `json:"tags"`
	Group       string     `json:"group"`
	Order       int        `json:"order"`
	IconKey     string     `json:"iconKey,omitempty"`
	Properties  []Property `json:"properties"`
	GameVersion string     `json:"gameVersion"`
	Source      string     `json:"source"`
	Relations   []Relation `json:"relations"`
}

// AchievementGroup 职责：保存成就阅读分组；使用：成就搜索与标签显示；边界：不代表游戏内分类。
type AchievementGroup struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Achievement 职责：保存单条成就只读数据；使用：成就搜索；边界：不读取 Steam 或存档进度。
type Achievement struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Group      string   `json:"group"`
	Condition  string   `json:"condition"`
	Tip        string   `json:"tip,omitempty"`
	Combat     bool     `json:"combat,omitempty"`
	NoMetadata bool     `json:"noMetadata,omitempty"`
	Related    []string `json:"related,omitempty"`
}

// EntrySummary 职责：描述检索命中的图鉴条目摘要；使用：search_encyclopedia 结果；边界：不包含完整属性与关联列表。
type EntrySummary struct {
	Key     string   `json:"key"`
	ID      string   `json:"id"`
	GameID  int      `json:"gameId,omitempty"`
	Kind    string   `json:"kind"`
	NameZh  string   `json:"nameZh"`
	NameEn  string   `json:"nameEn,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	Tags    []string `json:"tags"`
	Group   string   `json:"group"`
}

// SearchResult 职责：描述图鉴检索结果；使用：search_encyclopedia 返回；边界：items 已按数量上限裁剪，truncated 表示还有更多。
type SearchResult struct {
	DatasetVersion string         `json:"datasetVersion"`
	GameVersion    string         `json:"gameVersion"`
	Items          []EntrySummary `json:"items"`
	Total          int            `json:"total"`
	Truncated      bool           `json:"truncated"`
}

// ResolvedRelation 职责：描述带目标名称的条目关联；使用：实体详情；边界：目标缺失时只返回 target 与 type。
type ResolvedRelation struct {
	Type       string  `json:"type"`
	Target     string  `json:"target"`
	TargetName string  `json:"targetName,omitempty"`
	Level      int     `json:"level,omitempty"`
	Quantity   float64 `json:"quantity,omitempty"`
	Unit       string  `json:"unit,omitempty"`
}

// EntryDetail 职责：描述单个图鉴实体详情；使用：get_encyclopedia_entry 返回；边界：不返回图标坐标与前端展示格式。
type EntryDetail struct {
	Key         string             `json:"key"`
	ID          string             `json:"id"`
	GameID      int                `json:"gameId,omitempty"`
	Kind        string             `json:"kind"`
	Name        Name               `json:"name"`
	Aliases     []string           `json:"aliases,omitempty"`
	Description string             `json:"description,omitempty"`
	Effect      string             `json:"effect,omitempty"`
	Research    *Research          `json:"research,omitempty"`
	Probability *float64           `json:"probability,omitempty"`
	Tags        []string           `json:"tags"`
	Group       string             `json:"group"`
	Properties  []Property         `json:"properties"`
	GameVersion string             `json:"gameVersion"`
	Source      string             `json:"source"`
	Relations   []ResolvedRelation `json:"relations"`
}

// RelatedEntry 职责：描述成就关联的图鉴条目引用；使用：成就搜索结果；边界：名称为空表示目标缺失。
type RelatedEntry struct {
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
}

// AchievementSummary 职责：描述成就搜索结果条目；使用：search_encyclopedia_achievements 返回；边界：不包含 Steam 进度。
type AchievementSummary struct {
	ID         int            `json:"id"`
	Name       string         `json:"name"`
	Group      string         `json:"group"`
	GroupLabel string         `json:"groupLabel,omitempty"`
	Condition  string         `json:"condition"`
	Tip        string         `json:"tip,omitempty"`
	Combat     bool           `json:"combat,omitempty"`
	NoMetadata bool           `json:"noMetadata,omitempty"`
	Related    []RelatedEntry `json:"related,omitempty"`
}

// AchievementSearchResult 职责：描述成就检索结果；使用：search_encyclopedia_achievements 返回；边界：items 已按数量上限裁剪。
type AchievementSearchResult struct {
	Groups    []AchievementGroup   `json:"groups"`
	Items     []AchievementSummary `json:"items"`
	Total     int                  `json:"total"`
	Truncated bool                 `json:"truncated"`
}
