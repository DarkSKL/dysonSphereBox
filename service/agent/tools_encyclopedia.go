package agent

// 文件职责：实现离线游戏图鉴与成就查询工具 Handler。
// 使用：search_encyclopedia、get_encyclopedia_entry、search_encyclopedia_achievements；边界：只调用 system 图鉴契约，不直接读取嵌入文件或前端代码。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/service/system"
)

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

// toolSearchEncyclopedia 检索离线图鉴条目摘要。
// 使用：search_encyclopedia；边界：校验类别与条数，不返回完整属性与关联详情。
func (s *AgentService) toolSearchEncyclopedia(ctx context.Context, args json.RawMessage) (any, error) {
	var input searchEncyclopediaArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(input.Keyword)
	if len([]rune(keyword)) > 100 {
		return nil, errors.New("keyword 不能超过 100 个字符")
	}
	kind := strings.TrimSpace(input.Kind)
	switch kind {
	case "", "building", "item", "recipe", "technology", "resource":
	default:
		return nil, errors.New("kind 必须为 building、item、recipe、technology 或 resource")
	}
	tag := strings.TrimSpace(input.Tag)
	if len([]rune(tag)) > 100 {
		return nil, errors.New("tag 不能超过 100 个字符")
	}
	limit := input.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 50 {
		return nil, errors.New("limit 必须在 1 到 50 之间")
	}
	return system.SearchEncyclopedia(keyword, kind, tag, limit)
}

// toolGetEncyclopediaEntry 返回指定图鉴条目详情。
// 使用：get_encyclopedia_entry；边界：要求 key 来自搜索或文档格式，缺失条目返回明确错误。
func (s *AgentService) toolGetEncyclopediaEntry(ctx context.Context, args json.RawMessage) (any, error) {
	var input encyclopediaKeyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(input.Key)
	if key == "" {
		return nil, errors.New("key 不能为空，请先调用 search_encyclopedia 获取 kind:id")
	}
	if len([]rune(key)) > 200 {
		return nil, errors.New("key 不能超过 200 个字符")
	}
	return system.GetEncyclopediaEntry(key)
}

// toolSearchEncyclopediaAchievements 检索离线成就说明。
// 使用：search_encyclopedia_achievements；边界：校验分组与条数，不读取玩家进度。
func (s *AgentService) toolSearchEncyclopediaAchievements(ctx context.Context, args json.RawMessage) (any, error) {
	var input searchEncyclopediaAchievementsArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(input.Keyword)
	if len([]rune(keyword)) > 100 {
		return nil, errors.New("keyword 不能超过 100 个字符")
	}
	group := strings.TrimSpace(input.Group)
	switch group {
	case "", "gathering", "construction", "icarus", "exploration", "production", "power", "challenge", "combat":
	default:
		return nil, errors.New("group 必须为 gathering、construction、icarus、exploration、production、power、challenge 或 combat")
	}
	limit := input.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 50 {
		return nil, errors.New("limit 必须在 1 到 50 之间")
	}
	return system.SearchEncyclopediaAchievements(keyword, group, limit)
}
