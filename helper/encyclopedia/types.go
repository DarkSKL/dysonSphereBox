package encyclopedia

// 文件职责：定义离线图鉴数据模型、序列化结构与 MCP 查询结果 DTO。
// 使用：数据集加载、检索逻辑、service/system 业务契约与 service/agent 工具 Handler。
// 边界：只描述只读静态数据与查询摘要，不包含文件路径、前端页面状态或写入能力。

import (
	"encoding/json"
	"fmt"
)

// Source 职责：描述图鉴数据集来源；使用：版本摘要；边界：只在离线清单中出现。
type Source struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	License string   `json:"license"`
	Commit  string   `json:"commit"`
	UsedFor []string `json:"usedFor,omitempty"`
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

// Relation 职责：描述条目关联；使用：实体详情与关联名称解析；边界：只引用已收录的 kind:id。
type Relation struct {
	Type     string  `json:"type"`
	Target   string  `json:"target"`
	Quantity float64 `json:"quantity,omitempty"`
	Unit     string  `json:"unit,omitempty"`
}

// Entry 职责：保存单个图鉴实体原始结构；使用：加载分片与详情查询；边界：不包含可执行内容。
type Entry struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Name        Name       `json:"name"`
	Aliases     []string   `json:"aliases,omitempty"`
	Description string     `json:"description,omitempty"`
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

// AchievementFile 职责：承载成就分组与条目文件结构；使用：加载 achievements.json；边界：只读嵌入数据。
type AchievementFile struct {
	Groups []AchievementGroup `json:"groups"`
	Items  []Achievement      `json:"items"`
}

// UpgradeSeries 职责：保存分级研究说明与各级效果；使用：科技说明查询；边界：效果可为单条或多级列表。
type UpgradeSeries struct {
	Description  string
	SingleEffect string
	Effects      []string
	Multiple     bool
}

// UnmarshalJSON 职责：解析分级研究二元数组结构；使用：加载 technology-notes.json；边界：第二项支持字符串或字符串数组。
func (series *UpgradeSeries) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != 2 {
		return fmt.Errorf("科技分级说明格式无效")
	}
	if err := json.Unmarshal(raw[0], &series.Description); err != nil {
		return err
	}
	var single string
	if err := json.Unmarshal(raw[1], &single); err == nil {
		series.SingleEffect = single
		series.Multiple = false
		return nil
	}
	var effects []string
	if err := json.Unmarshal(raw[1], &effects); err != nil {
		return err
	}
	series.Effects = effects
	series.Multiple = true
	return nil
}

// TechnologyNotesFile 职责：承载科技说明文件结构；使用：加载 technology-notes.json；边界：按实体 ID 与升级系列键索引。
type TechnologyNotesFile struct {
	Research map[string][2]string     `json:"research"`
	Upgrades map[string]UpgradeSeries `json:"upgrades"`
}

// TechnologyNote 职责：返回单条科技的用途与研究效果；使用：科技详情补充；边界：未收录时由调用方省略。
type TechnologyNote struct {
	Description string `json:"description"`
	Effect      string `json:"effect"`
}

// EntrySummary 职责：描述检索命中的图鉴条目摘要；使用：search_encyclopedia 结果；边界：不包含完整属性与关联列表。
type EntrySummary struct {
	Key     string   `json:"key"`
	ID      string   `json:"id"`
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
	Quantity   float64 `json:"quantity,omitempty"`
	Unit       string  `json:"unit,omitempty"`
}

// EntryDetail 职责：描述单个图鉴实体详情；使用：get_encyclopedia_entry 返回；边界：不返回图标坐标与前端展示格式。
type EntryDetail struct {
	Key            string             `json:"key"`
	ID             string             `json:"id"`
	Kind           string             `json:"kind"`
	Name           Name               `json:"name"`
	Aliases        []string           `json:"aliases,omitempty"`
	Description    string             `json:"description,omitempty"`
	Tags           []string           `json:"tags"`
	Group          string             `json:"group"`
	Properties     []Property         `json:"properties"`
	GameVersion    string             `json:"gameVersion"`
	Source         string             `json:"source"`
	Relations      []ResolvedRelation `json:"relations"`
	TechnologyNote *TechnologyNote    `json:"technologyNote,omitempty"`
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
