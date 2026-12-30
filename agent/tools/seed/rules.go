package seed

// 文件职责：校验种子筛选规则。使用：区间搜索和星系查询。边界：不访问用户存档或模型连接。

import (
	seedConfig "DysonSphereBox/constant/seed"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

// 职责：列出引擎支持的筛选字段；使用：逐节点校验；边界：未知类型不透传给引擎。
var (
	seedRuleStarTypes  = map[string]bool{"MainSeqStar": true, "GiantStar": true, "WhiteDwarf": true, "NeutronStar": true, "BlackHole": true}
	seedRuleSpectrs    = map[string]bool{"M": true, "K": true, "G": true, "F": true, "A": true, "B": true, "O": true, "X": true}
	seedRuleVeinTypes  = map[string]bool{"Iron": true, "Copper": true, "Silicium": true, "Titanium": true, "Stone": true, "Coal": true, "Oil": true, "Fireice": true, "Diamond": true, "Fractal": true, "Crysrub": true, "Grat": true, "Bamboo": true, "Mag": true}
	seedRuleOceanTypes = map[int]bool{0: true, -2: true, -1: true, 1000: true, 1116: true}
	seedRuleGasTypes   = map[int]bool{1011: true, 1120: true, 1121: true}
)

// ValidateRule 职责：校验整体规则并保留合法的原始表达；使用：种子工具收参；边界：仅做结构和业务限制校验。
func ValidateRule(raw json.RawMessage, field string) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%s 不能为空", field)
	}
	if len(trimmed) > maxSeedRuleBytes {
		return nil, fmt.Errorf("%s 超过大小上限", field)
	}
	if !json.Valid(trimmed) {
		return nil, fmt.Errorf("%s 不是合法 JSON", field)
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return nil, fmt.Errorf("%s 必须为 JSON 对象", field)
	}
	object, ok := value.(map[string]any)
	if !ok || len(object) == 0 {
		return nil, fmt.Errorf("%s 不能为空规则对象", field)
	}
	budget := ruleBudget{maxLeaves: seedConfig.MaxRuleLeaves, maxDepth: seedConfig.MaxRuleDepth}
	// 统计规则支持外层与、内层或、单条计数，再容纳条件集的三层组合。
	if seedRuleContainsComposite(object) {
		budget.maxLeaves, budget.maxDepth = seedConfig.MaxCompositeLeaves, seedConfig.MaxCompositeDepth
	}
	if err := budget.check(object, field, 1); err != nil {
		return nil, err
	}
	if budget.leaves == 0 {
		return nil, fmt.Errorf("%s 至少需要一条叶子规则", field)
	}
	return bytes.Clone(trimmed), nil
}

// checkSeedRuleKeys 职责：拒绝节点上未声明的键；使用：种子工具收参；边界：仅做结构和业务限制校验。
func checkSeedRuleKeys(object map[string]any, path string, allowed ...string) error {
	for key := range object {
		if key != "type" && !slices.Contains(allowed, key) {
			return fmt.Errorf("%s 含不支持的字段 %s", path, key)
		}
	}
	return nil
}

// requireSeedRuleString 职责：核验枚举字段；使用：种子工具收参；边界：仅做结构和业务限制校验。
func requireSeedRuleString(object map[string]any, key, path string, allowed map[string]bool) (string, error) {
	raw, exists := object[key]
	if !exists {
		return "", fmt.Errorf("%s 缺少 %s", path, key)
	}
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s.%s 必须为非空字符串", path, key)
	}
	if allowed != nil && !allowed[text] {
		return "", fmt.Errorf("%s.%s 不在支持范围内", path, key)
	}
	return text, nil
}

// requireSeedRuleBool 职责：核验必需的布尔字段；使用：种子工具收参；边界：仅做结构和业务限制校验。
func requireSeedRuleBool(object map[string]any, key, path string) error {
	raw, exists := object[key]
	if !exists {
		return fmt.Errorf("%s 缺少 %s", path, key)
	}
	if _, ok := raw.(bool); !ok {
		return fmt.Errorf("%s.%s 必须为布尔值", path, key)
	}
	return nil
}

// requireSeedRuleInteger 职责：核验整数及枚举范围；使用：种子工具收参；边界：仅做结构和业务限制校验。
func requireSeedRuleInteger(object map[string]any, key, path string, allowed map[int]bool) error {
	raw, exists := object[key]
	if !exists {
		return fmt.Errorf("%s 缺少 %s", path, key)
	}
	number, ok := raw.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
		return fmt.Errorf("%s.%s 必须为整数", path, key)
	}
	value := int(number)
	if allowed != nil && !allowed[value] {
		return fmt.Errorf("%s.%s 不在支持范围内", path, key)
	}
	return nil
}

// ruleList 职责：核验共有的列表结构。使用：子规则、主题和枚举数组。边界：保留原字段名和下标提示。
func ruleList(object map[string]any, key, path string, limit int) ([]any, error) {
	raw, exists := object[key]
	if !exists {
		return nil, fmt.Errorf("%s 缺少 %s", path, key)
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, fmt.Errorf("%s.%s 必须为非空数组", path, key)
	}
	if len(items) > limit {
		return nil, fmt.Errorf("%s.%s 最多包含 %d 项", path, key, limit)
	}
	return items, nil
}

// requireSeedRuleStringArray 职责：校验字符串枚举数组。使用：星型和光谱条件。边界：数组内不允许重复值。
func requireSeedRuleStringArray(object map[string]any, key, path string, allowed map[string]bool) error {
	items, err := ruleList(object, key, path, len(allowed))
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(items))
	for index, item := range items {
		value, ok := item.(string)
		if !ok || !allowed[value] {
			return fmt.Errorf("%s.%s[%d] 不在支持范围内", path, key, index)
		}
		if seen[value] {
			return fmt.Errorf("%s.%s[%d] 重复", path, key, index)
		}
		seen[value] = true
	}
	return nil
}

// validateSeedRuleCompositeCondition 职责：校验组合条件；使用：种子工具收参；边界：仅做结构和业务限制校验。
func validateSeedRuleCompositeCondition(value any, fullPath string) error {
	if err := validateSeedRuleConditionAt(value, fullPath); err != nil {
		return err
	}
	condition := value.(map[string]any)
	kind := condition["type"].(string)
	if kind != "Eq" && kind != "Gte" && kind != "Lte" {
		return fmt.Errorf("%s.type 只支持 Eq、Gte 或 Lte", fullPath)
	}
	number, ok := condition["value"].(float64)
	if !ok || math.Trunc(number) != number || number < 0 {
		return fmt.Errorf("%s.value 必须为非负整数", fullPath)
	}
	return nil
}

// validateSeedRuleConditionAt 职责：沿字段路径检查条件结构；使用：种子工具收参；边界：仅做结构和业务限制校验。
func validateSeedRuleConditionAt(value any, fullPath string) error {
	condition, ok := value.(map[string]any)
	if !ok || len(condition) == 0 {
		return fmt.Errorf("%s 不能为空", fullPath)
	}
	if err := checkSeedRuleKeys(condition, fullPath, "value"); err != nil {
		return err
	}
	kind, ok := condition["type"].(string)
	if !ok {
		return fmt.Errorf("%s.type 必须为比较符", fullPath)
	}
	switch kind {
	case "Eq", "Neq", "Lt", "Lte", "Gt", "Gte", "Between", "NotBetween":
	default:
		return fmt.Errorf("%s.type 不在支持范围内", fullPath)
	}
	rawValue, exists := condition["value"]
	if !exists {
		return fmt.Errorf("%s 缺少 value", fullPath)
	}
	if kind == "Between" || kind == "NotBetween" {
		pair, ok := rawValue.([]any)
		if !ok || len(pair) != 2 {
			return fmt.Errorf("%s.value 必须为两个数字的数组", fullPath)
		}
		minValue, minOK := pair[0].(float64)
		maxValue, maxOK := pair[1].(float64)
		if !minOK || !maxOK || math.IsNaN(minValue) || math.IsInf(minValue, 0) || math.IsNaN(maxValue) || math.IsInf(maxValue, 0) {
			return fmt.Errorf("%s.value 必须为有限数字", fullPath)
		}
		if minValue > maxValue {
			return fmt.Errorf("%s.value 最小值不能大于最大值", fullPath)
		}
		return nil
	}
	number, ok := rawValue.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return fmt.Errorf("%s.value 必须为有限数字", fullPath)
	}
	return nil
}

// validateSeedRuleThreshold 职责：约束周围恒星与黑雾规则的比较值；使用：在规则分派时检查；边界：标量与区间两端均不得为负，数量须为整数。
func validateSeedRuleThreshold(value any, path string, integer bool) error {
	if err := validateSeedRuleConditionAt(value, path); err != nil {
		return err
	}
	raw := value.(map[string]any)["value"]
	values, isRange := raw.([]any)
	if !isRange {
		values = []any{raw}
	}
	for _, item := range values {
		number := item.(float64)
		if number < 0 || (integer && math.Trunc(number) != number) {
			return fmt.Errorf("%s.value 必须符合非负距离或整数数量的要求", path)
		}
	}
	return nil
}

// seedRuleContainsComposite 职责：识别组合规则分支；使用：种子工具收参；边界：仅做结构和业务限制校验。
func seedRuleContainsComposite(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		if kind, ok := typed["type"].(string); ok && strings.HasPrefix(kind, "Composite") {
			return true
		}
		for _, child := range typed {
			if seedRuleContainsComposite(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if seedRuleContainsComposite(child) {
				return true
			}
		}
	}
	return false
}
