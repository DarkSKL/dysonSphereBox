package engine

// 文件职责：表达规则树和前端草稿。使用：编译前保留编辑顺序。边界：运行计划不引用可变输入。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"encoding/json"
	"slices"
)

// Condition 职责：描述单值或闭区间比较。使用：在规则字段中以协议格式编解码。边界：编译后按单精度比较。
type Condition struct {
	// Type 比较运算符。
	Type string `json:"type"`
	// Value 标量或区间下界。
	Value float64 `json:"value"`
	// Max 区间上界。
	Max float64 `json:"max"`
}

// Rule 职责：表达原生与旧版规则。使用：由 JSON 或原生调用方构造。边界：只读取当前类型声明的字段。
type Rule struct {
	// Type 协议规则名。
	Type string `json:"type"`
	// Rules 并列条件组。
	Rules []Rule `json:"rules"`
	// Rule 星系内待统计的条件。
	Rule *Rule `json:"rule"`
	// Condition 标量或区间条件。
	Condition Condition `json:"condition"`
	// CountCondition 邻星数量。
	CountCondition Condition `json:"countCondition"`
	// DistanceCondition 邻星距离。
	DistanceCondition Condition `json:"distanceCondition"`
	// StarType 恒星类型集合。
	StarType []StarType `json:"starType"`
	// Spectr 光谱集合，邻星规则限单个光谱。
	Spectr []SpectrType `json:"spectr"`
	// ThemeIDs 主题编号。
	ThemeIDs []int `json:"themeIds"`
	// Vein 矿脉编号。
	Vein VeinType `json:"vein"`
	// UseActual 精确模拟开关。
	UseActual bool `json:"useActual"`
	// ExcludeGiant 行星计数排除巨行星。
	ExcludeGiant bool `json:"excludeGiant"`
	// IncludeGiant 戴森球内计数包括巨行星。
	IncludeGiant bool `json:"includeGiant"`
	// Negate 排除指定主题。
	Negate bool `json:"negate"`
	// All 要求所有致密星满足距离。
	All bool `json:"all"`
	// Initial 统计初始巢穴。
	Initial bool `json:"initial"`
	// Ice 空值统计全部，真值仅统计冰巨星。
	Ice *bool `json:"ice"`
	// GasType 气体编号。
	GasType GasItemID `json:"gasType"`
	// OceanType 海洋编号。
	OceanType OceanItemID `json:"oceanType"`
}

// RuleDraft 职责：保存展示单位的草稿树。使用：通过 JSON 编辑或从引擎规则反推。边界：草稿阈值不参与扫描。
type RuleDraft struct{ root Rule }

// CompileRuleDraft 职责：转换草稿为引擎规则。使用：原油阈值只在此处乘倍率。边界：不修改草稿。
func CompileRuleDraft(d RuleDraft) (Rule, error) {
	r := d.root.convert(false)
	if err := r.Validate(); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// DraftFromRule 职责：反推界面草稿。使用：保留组内顺序并还原原油展示单位。边界：星系计数由上层分组表达。
func DraftFromRule(r Rule) (RuleDraft, error) {
	if err := r.Validate(); err != nil {
		return RuleDraft{}, err
	}
	if r.composite() {
		return RuleDraft{}, invalid("INVALID_DRAFT", "Composite")
	}
	if r.Type != "And" && r.Type != "Or" {
		r = Rule{Type: "And", Rules: []Rule{r}}
	}
	return RuleDraft{r.convert(true)}, nil
}

// convert 职责：复制树并转换名称与单位。使用：在两种契约间双向调用。边界：对原油仅做一次换算。
func (r Rule) convert(draft bool) Rule {
	r.StarType = slices.Clone(r.StarType)
	r.Spectr = slices.Clone(r.Spectr)
	r.ThemeIDs = slices.Clone(r.ThemeIDs)
	if r.Ice != nil {
		ice := *r.Ice
		r.Ice = &ice
	}
	if len(r.Rules) > 0 {
		if len(r.Rules) == 1 && !draft {
			return r.Rules[0].convert(false)
		}
		children := make([]Rule, len(r.Rules))
		for i, c := range r.Rules {
			children[i] = c.convert(draft)
		}
		r.Rules = children
	}
	if r.Type == "AverageVeinAmount" || r.Type == "VeinAmount" {
		if draft && !r.UseActual {
			r.Type = "AverageVeinAmount"
		} else {
			r.Type = "VeinAmount"
		}
		if r.Vein == VeinOil {
			if draft {
				r.Condition.Value /= seed.OilRuleMultiplier
				r.Condition.Max /= seed.OilRuleMultiplier
			} else {
				r.Condition.Value *= seed.OilRuleMultiplier
				r.Condition.Max *= seed.OilRuleMultiplier
			}
		}
	}
	return r
}

// composite 职责：判断是否为星系统计。使用：用于层级限制与编译。边界：恒星逻辑组不属于统计。
func (r Rule) composite() bool {
	return r.Type == "Composite" || r.Type == "CompositeAnd" || r.Type == "CompositeOr"
}

// MarshalJSON 职责：输出引擎协议。使用：保留必要的假值与零值。边界：不输出无关字段。
func (r Rule) MarshalJSON() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(r.object(false))
}

// UnmarshalJSON 职责：读取引擎协议。使用：外部导入规则。边界：拒绝多余字段与非法嵌套。
func (r *Rule) UnmarshalJSON(data []byte) error {
	v, err := parseRule(data, false, 1)
	if err == nil {
		err = v.Validate()
	}
	if err == nil {
		*r = v
	}
	return err
}

// MarshalJSON 职责：输出展示草稿。使用：由前端编辑器使用。边界：不换算阈值。
func (d RuleDraft) MarshalJSON() ([]byte, error) { return json.Marshal(d.root.object(true)) }

// UnmarshalJSON 职责：严格读取草稿。使用：保留展示单位。边界：要求最外层为条件组。
func (d *RuleDraft) UnmarshalJSON(data []byte) error {
	r, err := parseRule(data, true, 1)
	if err != nil {
		return err
	}
	if r.Type != "And" && r.Type != "Or" {
		return invalid("INVALID_DRAFT", "combine")
	}
	if err = r.Validate(); err != nil {
		return err
	}
	d.root = r
	return nil
}

// object 职责：构建协议对象。使用：序列化时按类型映射字段。边界：不会重排规则。
func (r Rule) object(draft bool) map[string]any {
	obj := map[string]any{"type": r.Type}
	if draft {
		delete(obj, "type")
		obj["kind"] = r.Type
	}
	switch r.Type {
	case "And", "Or", "CompositeAnd", "CompositeOr":
		children := make([]any, len(r.Rules))
		for i, v := range r.Rules {
			children[i] = v.object(draft)
		}
		if draft {
			return map[string]any{"combine": r.Type, "conditions": children}
		}
		obj["rules"] = children
	case "Composite":
		obj["rule"] = r.Rule
	case "StarType":
		if draft {
			obj["starTypes"] = r.StarType
		} else {
			obj["starType"] = r.StarType
		}
	case "Spectr":
		if draft {
			obj["spectrs"] = r.Spectr
		} else {
			obj["spectr"] = r.Spectr
		}
	case "SpectrDistance":
		obj["spectr"] = r.Spectr[0]
		obj["countCondition"] = r.CountCondition.object(draft)
		obj["distanceCondition"] = r.DistanceCondition.object(draft)
	case "ThemeId":
		obj["themeIds"] = r.ThemeIDs
		obj["negate"] = r.Negate
	case "OceanType":
		obj["oceanType"] = r.OceanType
	case "GasRate":
		obj["gasType"] = r.GasType
	case "HiveCount":
		obj["initial"] = r.Initial
	case "XDistance":
		obj["all"] = r.All
	case "PlanetCount":
		obj["excludeGiant"] = r.ExcludeGiant
	case "PlanetInDysonCount":
		obj["includeGiant"] = r.IncludeGiant
	case "GasCount":
		if draft {
			m := "all"
			if r.Ice != nil {
				m = "ice"
				if !*r.Ice {
					m = "nonIce"
				}
			}
			obj["iceMode"] = m
		} else if r.Ice != nil {
			obj["ice"] = *r.Ice
		}
	case "VeinAmount", "AverageVeinAmount":
		obj["vein"] = r.Vein
		if !draft && r.Type == "VeinAmount" {
			obj["useActual"] = r.UseActual
		}
	}
	if r.Condition.Type != "" {
		obj["condition"] = r.Condition.object(draft)
	}
	return obj
}

// object 职责：映射区间与标量。使用：区分草稿与引擎协议。边界：不修改运算符。
func (c Condition) object(draft bool) map[string]any {
	o := map[string]any{"type": c.Type, "value": c.Value}
	if c.isRange() {
		if draft {
			delete(o, "value")
			o["min"] = c.Value
			o["max"] = c.Max
		} else {
			o["value"] = [2]float64{c.Value, c.Max}
		}
	}
	return o
}
