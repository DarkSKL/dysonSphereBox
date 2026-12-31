package engine

// 文件职责：严格解析条件、草稿和规则输入。使用：用于外部 JSON。边界：逐项消费字段，拒绝未知键和重复键。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"bytes"
	"encoding/json"
	"io"
)

// fields 职责：保存当前层原始字段。使用：按规则类型消耗。边界：解析后必须清空。
type fields map[string]json.RawMessage

// readFields 职责：读取单个对象。使用：限于当前层。边界：拒绝重复、空值与尾随数据。
func readFields(data []byte) (fields, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, invalid("INVALID_JSON", "object")
	}
	o := fields{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok || o[k] != nil {
			return nil, invalid("INVALID_FIELD", k)
		}
		var b json.RawMessage
		if d.Decode(&b) != nil || bytes.Equal(b, []byte("null")) {
			return nil, invalid("INVALID_FIELD", k)
		}
		o[k] = b
	}
	if _, err = d.Token(); err != nil {
		return nil, invalid("INVALID_JSON", "object")
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, invalid("INVALID_JSON", "trailing")
	}
	return o, nil
}

// take 职责：解码并消费必填字段。使用：当前节点使用。边界：枚举错误或空数组元素返回结构化错误。
func (o fields) take(key string, dst any) error {
	b := o[key]
	delete(o, key)
	if b == nil || json.Unmarshal(b, dst) != nil {
		return invalid("INVALID_FIELD", key)
	}
	if b[0] == '[' && bytes.Contains(b, []byte("null")) {
		return invalid("INVALID_FIELD", key)
	}
	return nil
}

// done 职责：校验字段集合。使用：完成当前节点时调用。边界：拒绝多余字段。
func (o fields) done() error {
	for k := range o {
		return invalid("UNKNOWN_FIELD", k)
	}
	return nil
}

// UnmarshalJSON 职责：校验四项参数的输入形状。使用：供调用方接收生成参数。边界：字段名区分大小写。
func (d *GameDesc) UnmarshalJSON(data []byte) error {
	o, err := readFields(data)
	if err != nil {
		return err
	}
	var v GameDesc
	for k, p := range map[string]any{"starCount": &v.StarCount, "resourceMultiplier": &v.ResourceMultiplier, "hiveInitialColonize": &v.HiveInitialColonize, "hiveMaxDensity": &v.HiveMaxDensity} {
		if err = o.take(k, p); err != nil {
			return err
		}
	}
	if err = o.done(); err != nil {
		return err
	}
	if err = v.Validate(); err != nil {
		return err
	}
	*d = v
	return nil
}

// condition 职责：解析条件运算符及阈值。使用：区分区间、标量和展示单位。边界：不接受缺失端点。
func (o fields) condition(key string, draft bool, c *Condition) error {
	m, err := readFields(o[key])
	delete(o, key)
	if err != nil {
		return err
	}
	if err = m.take("type", &c.Type); err != nil {
		return err
	}
	if !c.isRange() {
		err = m.take("value", &c.Value)
	} else if draft {
		if err = m.take("min", &c.Value); err == nil {
			err = m.take("max", &c.Max)
		}
	} else {
		var a []float64
		if m.take("value", &a) != nil || len(a) != 2 {
			return invalid("INVALID_RANGE", key)
		}
		c.Value, c.Max = a[0], a[1]
	}
	if err != nil {
		return err
	}
	return m.done()
}

// parseRule 职责：按标签解析一层输入。使用：嵌套调用前限制深度和宽度。边界：不对草稿进行倍率变换。
// 逻辑流：选择标签，消费专属字段，递归解码子规则，最后拒绝尚未消费的键。
func parseRule(data []byte, draft bool, depth int) (Rule, error) {
	budget := seed.MaxCompositeNodes
	return decodeNode(data, draft, depth, &budget)
}

// decodeNode 职责：在分配子树前扣减解析额度。使用：由根节点共享预算。边界：普通规则另有更小的总量上限。
func decodeNode(data []byte, draft bool, depth int, budget *int) (r Rule, err error) {
	*budget--
	if *budget < 0 {
		return r, invalid("RULE_NODES", "rule")
	}
	if depth > seed.MaxCompositeDepth {
		return r, invalid("RULE_DEPTH", "rule")
	}
	o, err := readFields(data)
	if err != nil {
		return r, err
	}
	tag, group, star, spec := "type", "rules", "starType", "spectr"
	if draft {
		tag, group, star, spec = "kind", "conditions", "starTypes", "spectrs"
		if o["combine"] != nil {
			tag = "combine"
		}
	}
	if err = o.take(tag, &r.Type); err != nil {
		return r, err
	}
	if draft && (r.composite() || (tag == "combine") != (r.Type == "And" || r.Type == "Or")) {
		return r, invalid("INVALID_DRAFT", tag)
	}
	if depth == 1 && !r.composite() {
		*budget = seed.MaxRuleNodes - 1
	}
	switch r.Type {
	case "And", "Or", "CompositeAnd", "CompositeOr":
		var children []json.RawMessage
		if err = o.take(group, &children); err != nil {
			return r, err
		}
		if len(children) == 0 || len(children) > seed.MaxRuleLeaves {
			return r, invalid("RULE_WIDTH", group)
		}
		for _, child := range children {
			v, e := decodeNode(child, draft, depth+1, budget)
			if e != nil {
				return r, e
			}
			r.Rules = append(r.Rules, v)
		}
	case "Composite":
		var sub Rule
		sub, err = decodeNode(o["rule"], false, depth+1, budget)
		delete(o, "rule")
		r.Rule = &sub
	case "StarType":
		err = o.take(star, &r.StarType)
	case "Spectr":
		err = o.take(spec, &r.Spectr)
	case "SpectrDistance":
		var v SpectrType
		err = o.take("spectr", &v)
		r.Spectr = []SpectrType{v}
		if err == nil {
			err = o.condition("distanceCondition", draft, &r.DistanceCondition)
		}
		if err == nil {
			err = o.condition("countCondition", draft, &r.CountCondition)
		}
	case "OceanType":
		err = o.take("oceanType", &r.OceanType)
	case "ThemeId":
		err = o.take("themeIds", &r.ThemeIDs)
		if err == nil && o["negate"] != nil {
			err = o.take("negate", &r.Negate)
		}
	case "GasRate":
		err = o.take("gasType", &r.GasType)
	case "HiveCount":
		err = o.take("initial", &r.Initial)
	case "XDistance":
		err = o.take("all", &r.All)
	case "PlanetCount":
		err = o.take("excludeGiant", &r.ExcludeGiant)
	case "PlanetInDysonCount":
		err = o.take("includeGiant", &r.IncludeGiant)
	case "GasCount":
		if draft {
			var mode string
			err = o.take("iceMode", &mode)
			switch mode {
			case "all":
			case "ice", "nonIce":
				ice := mode == "ice"
				r.Ice = &ice
			default:
				err = invalid("INVALID_ENUM", "iceMode")
			}
		} else if o["ice"] != nil {
			err = o.take("ice", &r.Ice)
		}
	case "VeinAmount", "AverageVeinAmount":
		err = o.take("vein", &r.Vein)
		if err == nil && r.Type == "VeinAmount" {
			if draft {
				r.UseActual = true
			} else {
				err = o.take("useActual", &r.UseActual)
			}
		}
	}
	if err == nil && r.hasCondition() {
		err = o.condition("condition", draft, &r.Condition)
	}
	if err == nil {
		err = o.done()
	}
	return r, err
}
