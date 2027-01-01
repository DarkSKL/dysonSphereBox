package seed

// 文件职责：按字段契约检查规则树。使用：搜索规则与恒星选择共用。边界：节点共享叶子预算，递归时只增加深度。

import (
	"fmt"
	"math"
)

// ruleFields 职责：按规则声明允许的字段和校验顺序。使用：先拒绝未知字段，再按序核验值。边界：分组输入和叶子输入严格分开。
var ruleFields = map[string][]string{
	"And": {"rules"}, "Or": {"rules"}, "CompositeAnd": {"rules"}, "CompositeOr": {"rules"},
	"Composite": {"rule", "condition"},
	"Birth":     {},
	"StarType":  {"starType"}, "Spectr": {"spectr"},
	"SpectrDistance": {"spectr", "countCondition", "distanceCondition"},
	"Luminosity":     {"condition"}, "DysonRadius": {"condition"},
	"SatelliteCount": {"condition"}, "TidalLockCount": {"condition"}, "BirthDistance": {"condition"},
	"HiveCount":         {"initial", "condition"},
	"AverageVeinAmount": {"vein", "condition"}, "VeinAmount": {"useActual", "vein", "condition"},
	"PlanetCount": {"excludeGiant", "condition"}, "PlanetInDysonCount": {"includeGiant", "condition"},
	"GasCount": {"ice", "condition"}, "GasRate": {"gasType", "condition"},
	"OceanType": {"oceanType"}, "ThemeId": {"negate", "themeIds"}, "XDistance": {"all", "condition"},
}

// ruleBudget 职责：记录整棵树的剩余容量。使用：每个请求独占。边界：普通规则和复合规则上限不同。
type ruleBudget struct{ leaves, maxLeaves, maxDepth int }

// check 职责：校验节点类型和复杂度。使用：从根节点深度一开始。边界：字段未知、分支过宽和叶子过多都在提交前拒绝。
func (b *ruleBudget) check(node map[string]any, path string, depth int) error {
	if depth > b.maxDepth {
		return fmt.Errorf("%s 规则嵌套层数过多", path)
	}
	if len(node) == 0 {
		return fmt.Errorf("%s 不能为空规则对象", path)
	}
	kind, err := requireSeedRuleString(node, "type", path, nil)
	if err != nil {
		return err
	}
	fields, ok := ruleFields[kind]
	if !ok {
		return fmt.Errorf("%s.type 不在支持范围内：%s", path, kind)
	}
	// 实际矿量的来源标识优先检查，避免在错误路径上降级到平均值。
	if kind == "VeinAmount" {
		if err := requireSeedRuleBool(node, "useActual", path); err != nil {
			return err
		}
	}
	if err := checkSeedRuleKeys(node, path, fields...); err != nil {
		return err
	}
	switch kind {
	case "And", "Or", "CompositeAnd", "CompositeOr":
		children, err := ruleList(node, "rules", path, 16)
		if err != nil {
			return err
		}
		for i, v := range children {
			child, _ := v.(map[string]any)
			key := fmt.Sprintf("%s.rules[%d]", path, i)
			if len(child) == 0 {
				return fmt.Errorf("%s 不能为空规则对象", key)
			}
			if err := b.check(child, key, depth+1); err != nil {
				return err
			}
		}
		return nil
	case "Composite":
		raw, ok := node["rule"]
		if !ok {
			return fmt.Errorf("%s 缺少 rule", path)
		}
		child, _ := raw.(map[string]any)
		if len(child) == 0 {
			return fmt.Errorf("%s.rule 不能为空规则对象", path)
		}
		if err := validateSeedRuleCompositeCondition(node["condition"], path+".condition"); err != nil {
			return err
		}
		return b.check(child, path+".rule", depth+1)
	}
	b.leaves++
	if b.leaves > b.maxLeaves {
		return fmt.Errorf("%s 规则叶节点超过 %d 条", path, b.maxLeaves)
	}
	for _, key := range fields {
		if err := checkLeafField(node, path, kind, key); err != nil {
			return err
		}
	}
	return nil
}

// checkLeafField 职责：校验叶子字段。使用：按声明顺序返回首个错误。边界：距离可为小数，数量必须为非负整数。
func checkLeafField(node map[string]any, path, kind, key string) error {
	switch key {
	case "condition":
		if kind == "HiveCount" {
			return validateSeedRuleThreshold(node[key], path+"."+key, true)
		}
		return validateSeedRuleConditionAt(node[key], path+"."+key)
	case "countCondition", "distanceCondition":
		return validateSeedRuleThreshold(node[key], path+"."+key, key == "countCondition")
	case "starType":
		return requireSeedRuleStringArray(node, key, path, seedRuleStarTypes)
	case "spectr":
		if kind == "Spectr" {
			return requireSeedRuleStringArray(node, key, path, seedRuleSpectrs)
		}
		_, err := requireSeedRuleString(node, key, path, seedRuleSpectrs)
		return err
	case "vein":
		_, err := requireSeedRuleString(node, key, path, seedRuleVeinTypes)
		return err
	case "oceanType":
		return requireSeedRuleInteger(node, key, path, seedRuleOceanTypes)
	case "gasType":
		return requireSeedRuleInteger(node, key, path, seedRuleGasTypes)
	case "initial", "excludeGiant", "includeGiant", "all":
		return requireSeedRuleBool(node, key, path)
	case "ice", "negate":
		if _, ok := node[key]; ok {
			return requireSeedRuleBool(node, key, path)
		}
		return nil
	case "useActual":
		return nil // 已在节点入口校验。
	case "themeIds":
		return themes(node, path)
	default:
		return fmt.Errorf("%s 含不支持的字段 %s", path, key)
	}
}

// themes 职责：验证主题编号集合。使用：限定 1 至 25。边界：拒绝重复、空集和小数。
func themes(node map[string]any, path string) error {
	values, err := ruleList(node, "themeIds", path, 25)
	if err != nil {
		return err
	}
	var seen [26]bool
	for i, v := range values {
		n, ok := v.(float64)
		if !ok || math.Trunc(n) != n || n < 1 || n > 25 {
			return fmt.Errorf("%s.themeIds[%d] 必须为 1 到 25 的整数", path, i)
		}
		if seen[int(n)] {
			return fmt.Errorf("%s.themeIds[%d] 重复", path, i)
		}
		seen[int(n)] = true
	}
	return nil
}
