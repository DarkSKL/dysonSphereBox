package encyclopedia

// 文件职责：处理离线图鉴和成就查询。使用：注册时绑定有界查询。边界：仅读取内置数据，不接触玩家存档。

import (
	book "DysonSphereBox/helper/encyclopedia"
	"context"
	"errors"
	"strings"

	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/service/factory"
	"DysonSphereBox/service/system"
)

// Tools 职责：借用数据集服务。使用：离线图鉴直接调用系统查询。边界：不创建业务实例。
type Tools struct {
	Factory *factory.Service // Factory 借用工作台服务，共享量化计划和生成状态。
}

// searchEncyclopediaArgs 职责：search_encyclopedia 参数；使用：按关键词、类别和标签检索图鉴；边界：limit 默认 20，最大 50。
type searchEncyclopediaArgs struct {
	// Keyword 职责：搜索关键词；使用：匹配名称、英文名、ID、别名与标签；边界：可为空，最长 100 字符。
	Keyword string `json:"keyword"`
	// Kind 职责：图鉴类别；使用：缩小检索范围；边界：building/item/recipe/technology/resource 或留空。
	Kind string `json:"kind"`
	// Tag 职责：标签过滤；使用：精确匹配条目标签；边界：可为空，最长 100 字符。
	Tag string `json:"tag"`
	// Limit 职责：返回条数上限；使用：结果裁剪；边界：1～50，默认 20。
	Limit int `json:"limit"`
}

// encyclopediaKeyArgs 职责：get_encyclopedia_entry 参数；使用：按键查询详情；边界：key 必填。
type encyclopediaKeyArgs struct {
	// Key 职责：图鉴实体键；使用：定位详情；边界：格式为 kind:id。
	Key string `json:"key"`
}

// searchEncyclopediaAchievementsArgs 职责：search_encyclopedia_achievements 参数；使用：按关键词和分组检索成就；边界：limit 默认 20，最大 50。
type searchEncyclopediaAchievementsArgs struct {
	// Keyword 职责：搜索关键词；使用：匹配编号、名称、条件与提示；边界：可为空，最长 100 字符。
	Keyword string `json:"keyword"`
	// Group 职责：成就分组；使用：精确筛选成就分组；边界：使用分组键或留空。
	Group string `json:"group"`
	// Limit 职责：返回条数上限；使用：结果裁剪；边界：1～50，默认 20。
	Limit int `json:"limit"`
}

// ToolSearchEncyclopedia 职责：检索离线图鉴。使用：按类型、标签和关键词查找。边界：最多返回 50 条摘要。
func (Tools) ToolSearchEncyclopedia() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{}, func(in *searchEncyclopediaArgs) (err error) {
		if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 100); err != nil {
			return
		}
		if in.Kind, err = toolkit.OneOf(in.Kind, "", "kind", "building", "item", "recipe", "technology", "resource"); err != nil {
			return
		}
		if in.Tag, err = toolkit.TrimText(in.Tag, "tag", false, 100); err != nil {
			return
		}
		in.Limit, err = toolkit.BoundedLimit(in.Limit, 20, 50, "limit")
		return
	}, func(_ context.Context, in searchEncyclopediaArgs) (book.SearchResult, error) {
		return system.SearchEncyclopedia(in.Keyword, in.Kind, in.Tag, in.Limit)
	}, nil)
}

// ToolGetEncyclopediaEntry 职责：读取图鉴详情。使用：接收搜索结果中的键。边界：空键提供查找提示。
func (Tools) ToolGetEncyclopediaEntry() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{}, func(in *encyclopediaKeyArgs) error {
		key, err := toolkit.TrimText(in.Key, "key", false, 200)
		if err != nil {
			return err
		}
		if key == "" {
			return errors.New("key 不能为空，请先调用 search_encyclopedia 获取 kind:id")
		}
		in.Key = key
		return nil
	}, func(_ context.Context, in encyclopediaKeyArgs) (book.EntryDetail, error) {
		return system.GetEncyclopediaEntry(in.Key)
	}, nil)
}

// ToolSearchEncyclopediaAchievements 职责：查询成就规则。使用：按分组与关键词检索。边界：不推算个人进度。
func (Tools) ToolSearchEncyclopediaAchievements() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{}, func(in *searchEncyclopediaAchievementsArgs) (err error) {
		if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 100); err != nil {
			return
		}
		if in.Group, err = toolkit.OneOf(in.Group, "", "group", "gathering", "construction", "icarus", "exploration", "production", "power", "challenge", "combat"); err != nil {
			return
		}
		in.Limit, err = toolkit.BoundedLimit(in.Limit, 20, 50, "limit")
		return
	}, func(_ context.Context, in searchEncyclopediaAchievementsArgs) (book.AchievementSearchResult, error) {
		return system.SearchEncyclopediaAchievements(in.Keyword, in.Group, in.Limit)
	}, nil)
}

// describeDatasetArgs 职责：describe_dataset 参数；使用：数据集摘要查询；边界：key 仅支持原版。
type describeDatasetArgs struct {
	// Key 职责：数据集键；使用：LoadVanillaDataset；边界：默认 Vanilla。
	Key string `json:"key"`
	// Query 职责：物品名称过滤；使用：返回匹配物品；边界：可为空。
	Query string `json:"query"`
	// Limit 职责：返回物品数量上限；使用：结果裁剪；边界：1～50，默认 20。
	Limit int `json:"limit"`
}

// ToolDescribeDataset 职责：检索量化数据集。使用：按关键词输出物品和总量。边界：扫描计数时不构造完整结果切片。
func (s Tools) ToolDescribeDataset() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: toolkit.Require(s.Factory != nil, "量化服务不可用")}, func(in *describeDatasetArgs) error {
		in.Key = strings.TrimSpace(in.Key)
		if in.Key == "" {
			in.Key = "Vanilla"
		}
		if !strings.EqualFold(in.Key, "Vanilla") {
			return errors.New("一期仅支持原版 Vanilla 数据集")
		}
		limit, err := toolkit.BoundedLimit(in.Limit, 20, 50, "limit")
		in.Limit = limit
		return err
	}, func(_ context.Context, input describeDatasetArgs) (map[string]any, error) {
		response := s.Factory.DescribeDataset(input.Key)
		if response.Status.Code != "" && response.Status.Code != "OK" {
			return nil, errors.New(response.Status.Message)
		}
		if response.Data == nil {
			return nil, errors.New("数据集加载失败")
		}
		query := strings.ToLower(strings.TrimSpace(input.Query))
		items := make([]map[string]any, 0, input.Limit)
		total := 0
		for _, item := range response.Data.Items {
			if query != "" && !strings.Contains(strings.ToLower(item.Name), query) {
				continue
			}
			total++
			if len(items) < input.Limit {
				items = append(items, map[string]any{"id": item.ID, "name": item.Name, "type": item.Type})
			}
		}
		return map[string]any{
			"info": response.Data.Info, "items": items, "itemTotal": total,
			"truncated": total > len(items), "recipes": len(response.Data.Recipes),
		}, nil
	}, nil)
}
