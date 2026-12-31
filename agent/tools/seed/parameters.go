package seed

// 文件职责：校验种子参数和结果范围。使用：种子工具入口。边界：不创建任务或调用引擎。

import (
	"DysonSphereBox/agent/toolkit"
	seedConfig "DysonSphereBox/constant/seed"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// 职责：约束规则体积和星球明细规模；使用：校验模型参数；边界：不执行种子搜索。
const (
	maxSeedRuleBytes     = 16 * 1024
	maxSeedStarNumbers   = 8
	maxSeedPlanetNumbers = 8
	maxSeedThemeIDs      = 10
)

// Parameters 职责：描述种子生成参数；使用：种子工具收参；边界：仅做结构和业务限制校验。
type Parameters struct {
	StarCount           int     `json:"starCount"`           // StarCount 星系的恒星数量，零值使用引擎上限。
	ResourceMultiplier  float64 `json:"resourceMultiplier"`  // ResourceMultiplier 资源倍率，零值采用标准档位。
	HiveInitialColonize float64 `json:"hiveInitialColonize"` // HiveInitialColonize 初始黑雾殖民倍率，仅允许游戏档位。
	HiveMaxDensity      float64 `json:"hiveMaxDensity"`      // HiveMaxDensity 黑雾密度上限，仅允许游戏档位。
}

// StarSelector 职责：描述恒星编号或筛选条件；使用：种子工具收参；边界：仅做结构和业务限制校验。
type StarSelector struct {
	StarNumbers []int           `json:"starNumbers"` // StarNumbers 显式选择的恒星序号，从一开始且不重复。
	Rule        json.RawMessage `json:"rule"`        // Rule 由工具校验的原始筛选表达式。
}

// PlanetFilter 职责：限定需要展开的星球；使用：种子工具收参；边界：仅做结构和业务限制校验。
type PlanetFilter struct {
	All           bool     `json:"all"`           // All 全部行星，与显式过滤项互斥。
	PlanetNumbers []int    `json:"planetNumbers"` // PlanetNumbers 选择指定编号的行星。
	Types         []string `json:"types"`         // Types 行星类型过滤条件。
	ThemeIDs      []int    `json:"themeIds"`      // ThemeIDs 允许的行星主题编号。
	OceanTypes    []int    `json:"oceanTypes"`    // OceanTypes 限制海洋类型，允许游戏的特殊编号。
	GasTypes      []int    `json:"gasTypes"`      // GasTypes 限制气体种类，使用物品编号。
	VeinTypes     []string `json:"veinTypes"`     // VeinTypes 矿脉类型过滤条件，沿用引擎枚举。
}

// Limits 职责：限制每类明细的返回量；使用：种子工具收参；边界：仅做结构和业务限制校验。
type Limits struct {
	MaxStars          int `json:"maxStars"`          // MaxStars 最多展开的恒星数。
	MaxPlanetsPerStar int `json:"maxPlanetsPerStar"` // MaxPlanetsPerStar 每颗恒星可展开的最大行星数。
	MaxVeinsPerPlanet int `json:"maxVeinsPerPlanet"` // MaxVeinsPerPlanet 单颗行星的矿脉条数上限。
	MaxResourceItems  int `json:"maxResourceItems"`  // MaxResourceItems 资源明细的最大返回数量。
}

// ParseCode 职责：解析八位以内十进制种子并还原补零形式；使用：种子工具收参；边界：仅做结构和业务限制校验。
func ParseCode(raw, field string) (int, string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, "", fmt.Errorf("%s 不能为空", field)
	}
	if len(text) > 8 {
		return 0, "", fmt.Errorf("%s 必须为 1 到 8 位十进制数字", field)
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return 0, "", fmt.Errorf("%s 必须为 1 到 8 位十进制数字", field)
		}
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < 0 || value > 99_999_999 {
		return 0, "", fmt.Errorf("%s 必须在 0 到 99999999 之间", field)
	}
	return value, fmt.Sprintf("%08d", value), nil
}

// NormalizeParams 职责：校验星数、资源和黑雾倍率；使用：种子工具收参；边界：仅做结构和业务限制校验。
func NormalizeParams(in Parameters) (Parameters, error) {
	if in.StarCount == 0 {
		in.StarCount = seedConfig.MaxStarCount
	}
	if in.StarCount < seedConfig.MinStarCount || in.StarCount > seedConfig.MaxStarCount {
		return Parameters{}, errors.New("starCount 必须在 32 到 64 之间")
	}
	resource, initial, density := seedConfig.ResourceMultipliers(), seedConfig.HiveInitialColonies(), seedConfig.HiveMaxDensities()
	for _, item := range []struct {
		name    string
		value   *float64
		allowed []float64
	}{
		{"resourceMultiplier", &in.ResourceMultiplier, resource[:]},
		{"hiveInitialColonize", &in.HiveInitialColonize, initial[:]},
		{"hiveMaxDensity", &in.HiveMaxDensity, density[:]},
	} {
		if *item.value == 0 {
			*item.value = 1
		}
		if !slices.ContainsFunc(item.allowed, func(v float64) bool { return math.Abs(v-*item.value) < 1e-9 }) {
			return Parameters{}, fmt.Errorf("%s 不在支持范围内", item.name)
		}
	}
	return in, nil
}

// NormalizeStars 职责：校验恒星编号和选择规则；使用：种子工具收参；边界：仅做结构和业务限制校验。
func NormalizeStars(input StarSelector, starCount int) ([]int, error) {
	rulePresent := len(bytes.TrimSpace(input.Rule)) > 0 && !bytes.Equal(bytes.TrimSpace(input.Rule), []byte("null"))
	if len(input.StarNumbers) == 0 && !rulePresent {
		return nil, errors.New("starSelector 至少需要提供 starNumbers 或 rule")
	}
	if len(input.StarNumbers) > maxSeedStarNumbers {
		return nil, fmt.Errorf("starSelector.starNumbers 最多支持 %d 个", maxSeedStarNumbers)
	}
	seen := make(map[int]bool, len(input.StarNumbers))
	result := make([]int, 0, len(input.StarNumbers))
	for _, number := range input.StarNumbers {
		if number < 1 || number > starCount {
			return nil, fmt.Errorf("starSelector.starNumbers 必须在 1 到 %d 之间", starCount)
		}
		if seen[number] {
			return nil, errors.New("starSelector.starNumbers 不能重复")
		}
		seen[number] = true
		result = append(result, number)
	}
	if rulePresent {
		if _, err := ValidateRule(input.Rule, "starSelector.rule"); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// NormalizeInclude 职责：剔除重复的查询类别；使用：种子工具收参；边界：仅做结构和业务限制校验。
func NormalizeInclude(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("include 至少需要一项")
	}
	allowed := []string{"galaxyResources", "stars", "planets", "veins", "gases"}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !slices.Contains(allowed, value) {
			return nil, fmt.Errorf("include 包含不支持的值：%s", value)
		}
		if seen[value] {
			return nil, fmt.Errorf("include 包含重复项：%s", value)
		}
		seen[value] = true
		result = append(result, value)
	}
	return result, nil
}

// needsPlanets 职责：判断输出是否需要行星条件。使用：默认构造和显式校验共用。边界：不修改选择列表。
func needsPlanets(include []string) bool {
	return slices.Contains(include, "planets") || slices.Contains(include, "veins") || slices.Contains(include, "gases")
}

// NormalizePlanets 职责：校验显式星球过滤器；使用：种子工具收参；边界：仅做结构和业务限制校验。
func NormalizePlanets(input *PlanetFilter, include []string) (*PlanetFilter, error) {
	if input == nil {
		if needsPlanets(include) {
			return nil, errors.New("include 包含行星内容时必须提供 planetFilter")
		}
		return nil, nil
	}
	hasOther := len(input.PlanetNumbers) > 0 || len(input.Types) > 0 || len(input.ThemeIDs) > 0 || len(input.OceanTypes) > 0 || len(input.GasTypes) > 0 || len(input.VeinTypes) > 0
	if input.All && hasOther {
		return nil, errors.New("planetFilter.all 不能与其他筛选条件同时使用")
	}
	if !input.All && !hasOther {
		return nil, errors.New("planetFilter 至少需要一项筛选条件，或显式设置 all=true")
	}
	if len(input.PlanetNumbers) > maxSeedPlanetNumbers {
		return nil, fmt.Errorf("planetFilter.planetNumbers 最多支持 %d 个", maxSeedPlanetNumbers)
	}
	allowedTypes := map[string]bool{"Vocano": true, "Desert": true, "Gas": true, "Ocean": true, "Ice": true, "None": true}
	for _, value := range input.Types {
		if !allowedTypes[value] {
			return nil, fmt.Errorf("planetFilter.types 包含不支持的值：%s", value)
		}
	}
	if len(input.ThemeIDs) > maxSeedThemeIDs {
		return nil, fmt.Errorf("planetFilter.themeIds 最多支持 %d 个", maxSeedThemeIDs)
	}
	for _, value := range input.ThemeIDs {
		if value < 1 || value > 25 {
			return nil, errors.New("planetFilter.themeIds 必须在 1 到 25 之间")
		}
	}
	for _, value := range input.OceanTypes {
		if !seedRuleOceanTypes[value] {
			return nil, fmt.Errorf("planetFilter.oceanTypes 包含不支持的值：%d", value)
		}
	}
	for _, value := range input.GasTypes {
		if !seedRuleGasTypes[value] {
			return nil, fmt.Errorf("planetFilter.gasTypes 包含不支持的值：%d", value)
		}
	}
	for _, value := range input.VeinTypes {
		if !seedRuleVeinTypes[value] {
			return nil, fmt.Errorf("planetFilter.veinTypes 包含不支持的值：%s", value)
		}
	}
	return input, nil
}

// NormalizeLimits 职责：补齐查询上限并拦截越界值；使用：种子工具收参；边界：仅做结构和业务限制校验。
func NormalizeLimits(in Limits) (Limits, error) {
	for _, item := range []struct {
		field           string
		value           *int
		fallback, limit int
	}{
		{"limits.maxStars", &in.MaxStars, 2, 5},
		{"limits.maxPlanetsPerStar", &in.MaxPlanetsPerStar, 2, 5},
		{"limits.maxVeinsPerPlanet", &in.MaxVeinsPerPlanet, 4, 6},
		{"limits.maxResourceItems", &in.MaxResourceItems, 6, 8},
	} {
		n, err := toolkit.BoundedLimit(*item.value, item.fallback, item.limit, item.field)
		if err != nil {
			return Limits{}, err
		}
		*item.value = n
	}
	return in, nil
}
