package quant

// 文件职责：加载授权内置数据并建立保序名称索引；使用：量化、检查与布局；边界：只读 go:embed，无运行时联网。
// 数据基于 dsp-calc（神不在的黄昏提供，MulanPSL-2.0），原版原型字段与本地游戏提取结果对齐。

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// dataFiles 职责：携带原版量化数据；使用：离线量化与蓝图生成；边界：不嵌入外部数据集、不联网、不读取用户 Mod 数据。
//
//go:embed data/Vanilla.json
var dataFiles embed.FS

// datasetCache 职责：保存只读缓存；使用：多次求解；边界：不得修改缓存内的切片或 map。
var datasetCache sync.Map

// Dataset 职责：保存归一后的数据与名称键索引；使用：量化及生成；边界：仅加载时初始化。
type Dataset struct {
	// Info 职责：摘要；使用：版本提示；边界：不代表当前安装游戏版本。
	Info DatasetInfo
	// Items 职责：原型序列；使用：选项和检查；边界：保源顺序。
	Items []Item
	// Recipes 职责：原配方序列；使用：方案序号对应；边界：不排序。
	Recipes []Recipe
	// ByID 职责：物品索引；使用：边界转换；边界：不驱动遍历顺序。
	ByID map[int]Item
	// ByName 职责：名称索引；使用：图模型；边界：名称区分 Unicode。
	ByName map[string]Item
	// RecipeByID 职责：配方反查序号；使用：生成与检查；边界：返回序号而非指针。
	RecipeByID map[int]int
	// Choices 职责：每个产物的可选配方序号；使用：一基选项转换；边界：按配方输入顺序。
	Choices map[string][]int
	// ExternalOnly 职责：标记没有真实生产配方的原料；使用：作为外部供应节点；边界：不以无中生有伪配方参与求解或菜单。
	ExternalOnly map[string]bool
	// groundSources 从原版来源设施识别可用矿机或抽水站采集的物品，供核对直接采集选项。
	groundSources map[int]bool
	// Order 职责：产物首次出现顺序；使用：复刻 JS 对象顺序；边界：不使用 map 遍历替代。
	Order []string
}

// IsVanillaDatasetKey 职责：判断数据集键是否属于原版数据；使用：服务层阻断外部 Mod 进入蓝图工作流；边界：只按稳定键判断，不检查文件内容。
func IsVanillaDatasetKey(key string) bool {
	return strings.TrimSpace(key) == "" || strings.EqualFold(strings.TrimSpace(key), "Vanilla")
}

// LoadVanillaDataset 职责：读取唯一允许进入用户量化/生成流程的原版数据；使用：Wails factory 服务边界；边界：外部数据集键明确失败。
func LoadVanillaDataset(key string) (*Dataset, error) {
	if !IsVanillaDatasetKey(key) {
		return nil, qerror("Q_E_DATASET_MOD_UNSUPPORTED", "蓝图生成仅支持原版游戏数据集")
	}
	return LoadDataset("Vanilla")
}

// LoadDataset 职责：读取并缓存唯一内置原版数据；使用：量化与生成内部统一入口；边界：非原版键明确失败，不保留外部数据回放通道。
func LoadDataset(key string) (*Dataset, error) {
	if !IsVanillaDatasetKey(key) {
		return nil, qerror("Q_E_DATASET_MOD_UNSUPPORTED", "蓝图生成仅支持原版游戏数据集")
	}
	key = "Vanilla"
	if v, ok := datasetCache.Load(key); ok {
		return v.(*Dataset), nil
	}
	raw, err := dataFiles.ReadFile("data/" + key + ".json")
	if err != nil {
		return nil, qerror("Q_E_DATASET", "原版内置数据集不存在")
	}
	var input struct {
		GameVersion string `json:"gameVersion"`
		Items       []Item
		Recipes     []Recipe
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{239, 187, 191}), &input); err != nil {
		return nil, qerror("Q_E_DATASET", "内置数据损坏")
	}
	if input.GameVersion == "" || len(input.Items) == 0 || len(input.Recipes) == 0 {
		return nil, qerror("Q_E_DATASET", "数据集缺少游戏版本、物品或配方")
	}
	sum := sha256.Sum256(raw)
	d := &Dataset{Info: DatasetInfo{Key: key, Name: key, GameVersion: input.GameVersion, DataVersion: hex.EncodeToString(sum[:8]) + "-sources-v2", ItemCount: len(input.Items)}, Items: input.Items, ByID: map[int]Item{}, ByName: map[string]Item{}, RecipeByID: map[int]int{}, Choices: map[string][]int{}, ExternalOnly: map[string]bool{}}
	d.Info.Name = "原版游戏"
	d.groundSources = make(map[int]bool)
	for _, item := range d.Items {
		d.ByID[item.ID] = item
		d.ByName[item.Name] = item
	}
	// 数据源尾部的虚拟供给仅声明可采集/外部原料，不再进入配方列表。制造品的外供统一由 MineralizeList 表达。
	for _, recipe := range input.Recipes {
		if recipe.Type == -1 {
			for _, id := range recipe.Results {
				d.ExternalOnly[d.ByID[id].Name] = true
				for _, facility := range recipe.Factories {
					if facility == 2301 || facility == 2316 || facility == 2306 || facility == 2307 {
						d.groundSources[id] = true
					}
				}
			}
			continue
		}
		d.Recipes = append(d.Recipes, recipe)
	}
	d.Info.RecipeCount = len(d.Recipes)
	for i, r := range d.Recipes {
		if len(r.Items) != len(r.ItemCounts) || len(r.Results) != len(r.ResultCounts) || r.TimeSpend <= 0 {
			return nil, qerror("Q_E_DATASET", fmt.Sprintf("配方 %d 结构无效", r.ID))
		}
		d.RecipeByID[r.ID] = i
		for _, id := range append(append([]int{}, r.Items...), r.Results...) {
			if _, ok := d.ByID[id]; !ok {
				return nil, qerror("Q_E_DATASET", fmt.Sprintf("配方 %d 引用未知物品 %d", r.ID, id))
			}
		}
		for _, id := range r.Results {
			name := d.ByID[id].Name
			delete(d.ExternalOnly, name)
			if _, ok := d.Choices[name]; !ok {
				d.Order = append(d.Order, name)
			}
			d.Choices[name] = append(d.Choices[name], i)
		}
	}
	for _, item := range d.Items {
		if d.ExternalOnly[item.Name] {
			d.Order = append(d.Order, item.Name)
		}
	}
	actual, _ := datasetCache.LoadOrStore(key, d)
	return actual.(*Dataset), nil
}

// HasGroundSource 判断原版物品能否由矿机、抽水站或原油萃取站采集。供全星区缺口核算识别零矿源，不表示本存档含有这种矿。
func (d *Dataset) HasGroundSource(itemID int) bool { return d.groundSources[itemID] }

// ListDatasets 职责：返回唯一可供用户选择的原版数据集；使用：工作区初始化；边界：不扫描目录或暴露外部数据组合。
func ListDatasets() ([]DatasetInfo, error) {
	d, err := LoadVanillaDataset("Vanilla")
	if err != nil {
		return nil, err
	}
	return []DatasetInfo{d.Info}, nil
}
