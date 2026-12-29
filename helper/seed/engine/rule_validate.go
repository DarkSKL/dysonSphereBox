package engine

// 文件职责：检查规则语义及容量。使用：解析与编译共用。边界：编译前拒绝越界数值与重复枚举。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"math"
)

// isRange 职责：判断是否使用区间比较。使用：解析和编译共用。边界：仅支持闭区间及其补集。
func (c Condition) isRange() bool { return c.Type == "Between" || c.Type == "NotBetween" }

// hasCondition 职责：判断是否含单个条件。使用：解析必填字段。边界：邻星使用独立的两种条件。
func (r Rule) hasCondition() bool {
	switch r.Type {
	case "Composite", "Luminosity", "DysonRadius", "AverageVeinAmount", "VeinAmount", "PlanetCount", "SatelliteCount", "TidalLockCount", "PlanetInDysonCount", "GasCount", "GasRate", "BirthDistance", "XDistance", "HiveCount":
		return true
	}
	return false
}

// valid 职责：验证比较阈值。使用：计数要求非负整数。边界：不得超过单精度有限值。
func (c Condition) valid(count bool) bool {
	switch c.Type {
	case "Eq", "Neq", "Lt", "Lte", "Gt", "Gte":
		if c.Max != 0 {
			return false
		}
	case "Between", "NotBetween":
		if c.Value > c.Max {
			return false
		}
	default:
		return false
	}
	for _, x := range [...]float64{c.Value, c.Max} {
		if !(x >= 0 && x <= math.MaxFloat32) || count && math.Trunc(x) != x {
			return false
		}
	}
	return true
}

// unique 职责：检查连续枚举集合。使用：主题、光谱、星型共用。边界：拒绝空列表及重复项。
func unique[T ~uint8 | int](a []T, lo, hi int) bool {
	var seen uint32
	for _, v := range a {
		if int(v) < lo || int(v) > hi || seen&(1<<v) != 0 {
			return false
		}
		seen |= 1 << v
	}
	return len(a) > 0
}

// Validate 职责：检查整棵规则树。使用：原生与 JSON 调用方均可使用。边界：星系统计组与恒星组分层限制。
func (r Rule) Validate() error {
	var nodes, leaves int
	return r.validate(1, &nodes, &leaves, r.composite())
}

// validate 职责：遍历并限制树形结构。使用：逐层检查条件与枚举。边界：不允许混合恒星掩码与星系布尔量。
func (r Rule) validate(depth int, nodes, leaves *int, galaxy bool) error {
	*nodes++
	if depth > seed.MaxRuleDepth {
		return invalid("RULE_DEPTH", r.Type)
	}
	if *nodes > seed.MaxRuleNodes {
		return invalid("RULE_NODES", r.Type)
	}
	if r.composite() != galaxy {
		return invalid("INVALID_GROUP", r.Type)
	}
	if (r.Type != "SpectrDistance" && (r.CountCondition != (Condition{}) || r.DistanceCondition != (Condition{}))) ||
		(r.Type != "StarType" && r.StarType != nil) || (r.Type != "Spectr" && r.Type != "SpectrDistance" && r.Spectr != nil) ||
		(r.Type != "ThemeId" && (r.ThemeIDs != nil || r.Negate)) || (r.Type != "GasCount" && r.Ice != nil) ||
		(r.Type != "GasRate" && r.GasType != 0) || (r.Type != "OceanType" && r.OceanType != 0) ||
		(r.Type != "VeinAmount" && r.UseActual) || (r.Type != "VeinAmount" && r.Type != "AverageVeinAmount" && r.Vein != VeinNone) ||
		(r.Type != "PlanetCount" && r.ExcludeGiant) || (r.Type != "PlanetInDysonCount" && r.IncludeGiant) ||
		(r.Type != "XDistance" && r.All) || (r.Type != "HiveCount" && r.Initial) {
		return invalid("UNKNOWN_FIELD", r.Type)
	}
	if !r.hasCondition() && r.Condition != (Condition{}) {
		return invalid("UNKNOWN_FIELD", "condition")
	}
	if r.Type != "Composite" && r.Rule != nil {
		return invalid("UNKNOWN_FIELD", "rule")
	}
	if r.Type != "And" && r.Type != "Or" && r.Type != "CompositeAnd" && r.Type != "CompositeOr" && r.Rules != nil {
		return invalid("UNKNOWN_FIELD", "rules")
	}
	switch r.Type {
	case "And", "Or", "CompositeAnd", "CompositeOr":
		if len(r.Rules) < 1 || len(r.Rules) > seed.MaxRuleLeaves {
			return invalid("RULE_WIDTH", r.Type)
		}
		for _, c := range r.Rules {
			if err := c.validate(depth+1, nodes, leaves, galaxy); err != nil {
				return err
			}
		}
		return nil
	case "Composite":
		if r.Rule == nil || !r.Condition.valid(true) || r.Condition.Value > seed.MaxStarCount || (r.Condition.Type != "Eq" && r.Condition.Type != "Gte" && r.Condition.Type != "Lte") {
			return invalid("INVALID_GROUP", r.Type)
		}
		*leaves++
		if *leaves > seed.MaxRuleLeaves {
			return invalid("RULE_LEAVES", r.Type)
		}
		a, b := 0, 0
		return r.Rule.validate(1, &a, &b, false)
	}
	*leaves++
	if *leaves > seed.MaxRuleLeaves {
		return invalid("RULE_LEAVES", r.Type)
	}
	count := false
	valid := true
	switch r.Type {
	case "Birth", "Luminosity", "DysonRadius", "BirthDistance", "XDistance":
	case "StarType":
		valid = unique(r.StarType, 0, 4)
	case "Spectr":
		valid = unique(r.Spectr, 0, 7)
	case "SpectrDistance":
		valid = len(r.Spectr) == 1 && r.Spectr[0] <= SpectrX && r.CountCondition.valid(true) && r.DistanceCondition.valid(false)
	case "OceanType":
		valid = oceanBit(r.OceanType) != 0
	case "ThemeId":
		valid = unique(r.ThemeIDs, 1, 25)
	case "GasRate":
		valid = r.GasType == GasHydrogen || r.GasType == GasFireice || r.GasType == GasDeuterium
	case "VeinAmount", "AverageVeinAmount":
		valid = r.Vein >= VeinIron && r.Vein <= VeinMag && (r.Type != "AverageVeinAmount" || !r.UseActual)
	case "PlanetCount", "SatelliteCount", "TidalLockCount", "PlanetInDysonCount", "GasCount", "HiveCount":
		count = true
	default:
		return invalid("UNKNOWN_RULE", r.Type)
	}
	if !valid {
		return invalid("INVALID_ENUM", r.Type)
	}
	if r.hasCondition() && !r.Condition.valid(count) {
		return invalid("INVALID_CONDITION", r.Type)
	}
	return nil
}
