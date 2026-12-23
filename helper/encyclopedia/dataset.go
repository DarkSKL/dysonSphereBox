package encyclopedia

// 文件职责：从嵌入的离线 JSON 加载图鉴分片、成就与科技说明，并建立只读索引。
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

// dataset 职责：保存已加载的只读图鉴数据与索引；使用：所有查询共享；边界：加载后不再修改。
type dataset struct {
	manifest               Manifest
	entries                []Entry
	byKey                  map[string]int
	notes                  TechnologyNotesFile
	achievements           AchievementFile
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
	if err := readEmbeddedJSON("technology-notes.json", &result.notes); err != nil {
		return nil, err
	}
	for _, group := range result.achievements.Groups {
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

// technologyNote 职责：按实体 ID 与末尾等级匹配科技说明；使用：科技详情；边界：未收录的新等级不复用相邻等级效果。
func (data *dataset) technologyNote(id string) (TechnologyNote, bool) {
	if note, ok := data.notes.Research[id]; ok {
		return TechnologyNote{Description: note[0], Effect: note[1]}, note[0] != "" || note[1] != ""
	}
	index := len(id) - 1
	for index >= 0 && id[index] >= '0' && id[index] <= '9' {
		index--
	}
	if index <= 0 || index >= len(id)-1 || id[index] != '-' {
		return TechnologyNote{}, false
	}
	level := 0
	for _, char := range id[index+1:] {
		level = level*10 + int(char-'0')
		if level > 1000 {
			return TechnologyNote{}, false
		}
	}
	series, ok := data.notes.Upgrades[id[:index]]
	if !ok || level < 1 {
		return TechnologyNote{}, false
	}
	if !series.Multiple {
		if series.SingleEffect == "" {
			return TechnologyNote{}, false
		}
		return TechnologyNote{Description: series.Description, Effect: series.SingleEffect}, true
	}
	if level > len(series.Effects) || series.Effects[level-1] == "" {
		return TechnologyNote{}, false
	}
	return TechnologyNote{Description: series.Description, Effect: series.Effects[level-1]}, true
}
