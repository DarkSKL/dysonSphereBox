package encyclopedia

// 文件职责：实现离线图鉴条目、详情与成就的只读检索和名称关联解析。
// 使用：service/system 的 MCP 业务函数；边界：只查询嵌入数据，不访问数据库、网络或游戏文件。

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	// defaultSearchLimit 职责：默认返回条数；使用：图鉴与成就搜索；边界：不超过 maxSearchLimit。
	defaultSearchLimit = 20
	// maxSearchLimit 职责：单次搜索最大返回条数；使用：工具结果裁剪；边界：避免模型上下文过大。
	maxSearchLimit = 50
)

// validKinds 职责：保存允许的图鉴类别；使用：搜索过滤与参数校验；边界：与前端图鉴类别一致。
var validKinds = map[string]bool{
	"building":   true,
	"item":       true,
	"recipe":     true,
	"technology": true,
	"resource":   true,
}

// kindRank 职责：定义无关键词时的类别排序；使用：稳定搜索结果顺序；边界：未知类别返回最大值。
func kindRank(kind string) int {
	switch kind {
	case "building":
		return 0
	case "item":
		return 1
	case "recipe":
		return 2
	case "technology":
		return 3
	case "resource":
		return 4
	default:
		return len(validKinds)
	}
}

// normalizeKeyword 职责：归一化搜索关键词；使用：名称、别名、标签与成就匹配；边界：兼容全角 ASCII 并折叠空白。
func normalizeKeyword(value string) string {
	var builder strings.Builder
	for _, char := range value {
		switch {
		case char >= 0xFF01 && char <= 0xFF5E:
			char -= 0xFEE0
		case char == 0x3000:
			char = ' '
		}
		builder.WriteRune(unicode.ToLower(char))
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

// normalizeLimit 职责：校验并填充搜索条数上限；使用：Search 与 SearchAchievements；边界：0 使用默认值，范围 1～50。
func normalizeLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultSearchLimit, nil
	}
	if limit < 1 || limit > maxSearchLimit {
		return 0, fmt.Errorf("limit 必须在 1 到 %d 之间", maxSearchLimit)
	}
	return limit, nil
}

// Search 职责：按关键词、类别与标签检索图鉴条目摘要；使用：search_encyclopedia；边界：只返回摘要，最多 50 条。
func Search(keyword, kind, tag string, limit int) (SearchResult, error) {
	data, err := loadDataset()
	if err != nil {
		return SearchResult{}, err
	}
	kind = strings.TrimSpace(kind)
	if kind != "" && !validKinds[kind] {
		return SearchResult{}, errors.New("kind 必须为 building、item、recipe、technology 或 resource")
	}
	limit, err = normalizeLimit(limit)
	if err != nil {
		return SearchResult{}, err
	}
	query := normalizeKeyword(keyword)
	tag = strings.TrimSpace(tag)
	type match struct {
		entry *Entry
		score int
	}
	matches := make([]match, 0)
	for index := range data.entries {
		entry := &data.entries[index]
		if kind != "" && entry.Kind != kind {
			continue
		}
		if tag != "" && !containsExact(entry.Tags, tag) {
			continue
		}
		score := scoreEntry(entry, query)
		if query != "" && score == 0 {
			continue
		}
		matches = append(matches, match{entry: entry, score: score})
	}
	sort.SliceStable(matches, func(left, right int) bool {
		a, b := matches[left], matches[right]
		if query != "" && a.score != b.score {
			return a.score > b.score
		}
		if query == "" {
			if kindRank(a.entry.Kind) != kindRank(b.entry.Kind) {
				return kindRank(a.entry.Kind) < kindRank(b.entry.Kind)
			}
			if a.entry.Order != b.entry.Order {
				return a.entry.Order < b.entry.Order
			}
			return a.entry.ID < b.entry.ID
		}
		if a.entry.Name.Zh != b.entry.Name.Zh {
			return a.entry.Name.Zh < b.entry.Name.Zh
		}
		return a.entry.ID < b.entry.ID
	})
	total := len(matches)
	count := min(total, limit)
	items := make([]EntrySummary, 0, count)
	for index := 0; index < count; index++ {
		entry := matches[index].entry
		items = append(items, EntrySummary{
			Key:     entryKey(*entry),
			ID:      entry.ID,
			GameID:  entry.GameID,
			Kind:    entry.Kind,
			NameZh:  entry.Name.Zh,
			NameEn:  entry.Name.En,
			Aliases: append([]string(nil), entry.Aliases...),
			Tags:    append([]string(nil), entry.Tags...),
			Group:   entry.Group,
		})
	}
	return SearchResult{
		DatasetVersion: data.manifest.DatasetVersion,
		GameVersion:    data.manifest.GameVersion,
		Items:          items,
		Total:          total,
		Truncated:      total > count,
	}, nil
}

// scoreEntry 职责：按原版 ID、名称、ID、别名与标签计算关键词权重；使用：Search 排序；边界：返回 0 表示未命中。
func scoreEntry(entry *Entry, query string) int {
	if query == "" {
		return 1
	}
	if entry.GameID > 0 && strconv.Itoa(entry.GameID) == query {
		return 1200
	}
	id := normalizeKeyword(entry.ID)
	names := make([]string, 0, 2)
	for _, value := range []string{entry.Name.Zh, entry.Name.En} {
		if normalized := normalizeKeyword(value); normalized != "" {
			names = append(names, normalized)
		}
	}
	if id == query {
		return 1000
	}
	for _, name := range names {
		if name == query {
			return 1000
		}
	}
	for _, name := range names {
		if strings.HasPrefix(name, query) {
			return 800
		}
	}
	aliases := make([]string, 0, len(entry.Aliases))
	for _, alias := range entry.Aliases {
		if normalized := normalizeKeyword(alias); normalized != "" {
			aliases = append(aliases, normalized)
		}
	}
	for _, alias := range aliases {
		if alias == query {
			return 600
		}
	}
	for _, field := range append(append([]string{id}, names...), aliases...) {
		if strings.Contains(field, query) {
			return 400
		}
	}
	for _, entryTag := range entry.Tags {
		if strings.Contains(normalizeKeyword(entryTag), query) {
			return 100
		}
	}
	return 0
}

// containsExact 职责：判断字符串切片是否包含指定值；使用：标签精确筛选；边界：区分大小写保持原始标签语义。
func containsExact(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// Get 职责：按 kind:id 返回图鉴实体详情与解析后的关联名称；使用：get_encyclopedia_entry；边界：未找到时返回中文错误。
func Get(key string) (EntryDetail, error) {
	data, err := loadDataset()
	if err != nil {
		return EntryDetail{}, err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return EntryDetail{}, errors.New("key 不能为空，格式为 kind:id")
	}
	index, exists := data.byKey[key]
	if !exists {
		return EntryDetail{}, fmt.Errorf("未找到图鉴条目 %s，请使用 search_encyclopedia 查询可用 key", key)
	}
	entry := &data.entries[index]
	relations := make([]ResolvedRelation, 0, len(entry.Relations))
	for _, relation := range entry.Relations {
		resolved := ResolvedRelation{Type: relation.Type, Target: relation.Target, Level: relation.Level, Quantity: relation.Quantity, Unit: relation.Unit}
		if targetIndex, ok := data.byKey[relation.Target]; ok {
			resolved.TargetName = data.entries[targetIndex].Name.Zh
		}
		relations = append(relations, resolved)
	}
	properties := entry.Properties
	if properties == nil {
		properties = []Property{}
	}
	tags := entry.Tags
	if tags == nil {
		tags = []string{}
	}
	detail := EntryDetail{
		Key:         key,
		ID:          entry.ID,
		GameID:      entry.GameID,
		Kind:        entry.Kind,
		Name:        entry.Name,
		Aliases:     append([]string(nil), entry.Aliases...),
		Description: entry.Description,
		Effect:      entry.Effect,
		Research:    entry.Research,
		Probability: entry.Probability,
		Tags:        append([]string(nil), tags...),
		Group:       entry.Group,
		Properties:  properties,
		GameVersion: entry.GameVersion,
		Source:      entry.Source,
		Relations:   relations,
	}
	return detail, nil
}

// SearchAchievements 职责：按关键词与分组检索成就并返回图鉴关联摘要；使用：search_encyclopedia_achievements；边界：不读取 Steam 或存档进度。
func SearchAchievements(keyword, group string, limit int) (AchievementSearchResult, error) {
	data, err := loadDataset()
	if err != nil {
		return AchievementSearchResult{}, err
	}
	group = strings.TrimSpace(group)
	if group != "" {
		if _, exists := data.achievementGroupLabels[group]; !exists {
			return AchievementSearchResult{}, fmt.Errorf("未知成就分组：%s", group)
		}
	}
	limit, err = normalizeLimit(limit)
	if err != nil {
		return AchievementSearchResult{}, err
	}
	query := normalizeKeyword(keyword)
	matched := make([]Achievement, 0, len(data.achievements))
	for _, achievement := range data.achievements {
		if group != "" && achievement.Group != group {
			continue
		}
		if query != "" {
			haystack := normalizeKeyword(fmt.Sprintf("%d %03d %s %s %s", achievement.ID, achievement.ID, achievement.Name, achievement.Condition, achievement.Tip))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		matched = append(matched, achievement)
	}
	sort.SliceStable(matched, func(left, right int) bool {
		return matched[left].ID < matched[right].ID
	})
	total := len(matched)
	count := min(total, limit)
	items := make([]AchievementSummary, 0, count)
	for index := 0; index < count; index++ {
		achievement := matched[index]
		related := make([]RelatedEntry, 0, len(achievement.Related))
		for _, key := range achievement.Related {
			entry := RelatedEntry{Key: key}
			if entryIndex, ok := data.byKey[key]; ok {
				entry.Name = data.entries[entryIndex].Name.Zh
			}
			related = append(related, entry)
		}
		items = append(items, AchievementSummary{
			ID:         achievement.ID,
			Name:       achievement.Name,
			Group:      achievement.Group,
			GroupLabel: data.achievementGroupLabels[achievement.Group],
			Condition:  achievement.Condition,
			Tip:        achievement.Tip,
			Combat:     achievement.Combat,
			NoMetadata: achievement.NoMetadata,
			Related:    related,
		})
	}
	groups := append([]AchievementGroup(nil), achievementGroups...)
	return AchievementSearchResult{Groups: groups, Items: items, Total: total, Truncated: total > count}, nil
}
