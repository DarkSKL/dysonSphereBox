package encyclopedia

// 文件职责：从嵌入的离线 JSON 加载图鉴 schema v2 分片与成就，并建立只读索引。
// 使用：helper/encyclopedia 查询函数与 service/system 业务契约；边界：不联网、不读取游戏文件、不修改嵌入数据。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	encyclopediaData "DysonSphereBox/frontend/src/data/encyclopedia"
)

// shardKinds 职责：固定图鉴分片类别顺序；使用：稳定加载和展示顺序；边界：与前端 white list 一致。
var shardKinds = []string{"building", "item", "recipe", "technology", "resource"}

// achievementGroups 职责：定义成就阅读分组与展示名；使用：成就搜索筛选；边界：与前端 achievements.ts 保持一致。
var achievementGroups = []AchievementGroup{
	{Key: "gathering", Label: "采集与开局"},
	{Key: "construction", Label: "建造与物流"},
	{Key: "icarus", Label: "伊卡洛斯"},
	{Key: "exploration", Label: "星际探索"},
	{Key: "production", Label: "生产规模"},
	{Key: "power", Label: "电力与戴森球"},
	{Key: "challenge", Label: "通关挑战"},
	{Key: "combat", Label: "黑雾战斗"},
}

// dataset 职责：保存已加载的只读图鉴数据与索引；使用：所有查询共享；边界：加载后不再修改。
type dataset struct {
	manifest               Manifest
	entries                []Entry
	byKey                  map[string]int
	achievements           []Achievement
	achievementGroupLabels map[string]string
}

// 加载缓存：嵌入文件在进程内解析一次。
var (
	loadOnce sync.Once
	cached   *dataset
	loadErr  error
)

// loadDataset 职责：返回进程内只读图鉴数据集；使用：各查询入口；边界：首次加载失败后保持同一错误。
func loadDataset() (*dataset, error) {
	loadOnce.Do(func() {
		cached, loadErr = buildDataset()
	})
	return cached, loadErr
}

// buildDataset 职责：解析全部嵌入 JSON 并建立 kind:id 索引；使用：loadDataset；边界：数据格式错误时返回中文错误。
func buildDataset() (*dataset, error) {
	var manifest Manifest
	if err := readEmbeddedJSON("manifest.json", &manifest); err != nil {
		return nil, err
	}
	result := &dataset{
		manifest:               manifest,
		byKey:                  map[string]int{},
		achievementGroupLabels: map[string]string{},
	}
	for _, kind := range shardKinds {
		var entries []Entry
		if err := readEmbeddedJSON(kind+".json", &entries); err != nil {
			return nil, err
		}
		for _, entry := range entries {
			key := kind + ":" + entry.ID
			if _, exists := result.byKey[key]; exists {
				return nil, fmt.Errorf("图鉴数据包含重复条目：%s", key)
			}
			result.byKey[key] = len(result.entries)
			result.entries = append(result.entries, entry)
		}
	}
	if err := readEmbeddedJSON("achievements.json", &result.achievements); err != nil {
		return nil, err
	}
	for _, group := range achievementGroups {
		result.achievementGroupLabels[group.Key] = group.Label
	}
	return result, nil
}

// readEmbeddedJSON 职责：读取并解析单个嵌入 JSON 文件；使用：buildDataset；边界：数字使用 json.Number 保留原始词法。
func readEmbeddedJSON(name string, target any) error {
	raw, err := encyclopediaData.Assets.ReadFile(name)
	if err != nil {
		return fmt.Errorf("读取图鉴数据 %s 失败：%w", name, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("解析图鉴数据 %s 失败：%w", name, err)
	}
	return nil
}

// entryKey 职责：拼装图鉴实体唯一键；使用：关联解析与详情查询；边界：固定为 kind:id。
func entryKey(entry Entry) string {
	return entry.Kind + ":" + entry.ID
}
