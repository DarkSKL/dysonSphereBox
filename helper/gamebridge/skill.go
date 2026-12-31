package gamebridge

// 文件职责：验证可选的技能资料。规则只允许内联断言，畸形契约隔离到本能力。
import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Skill struct {
	Guide      string           `json:"guide,omitempty"`
	Group      string           `json:"group,omitempty"`
	References []SkillReference `json:"references,omitempty"`
	Rules      []SkillRule      `json:"rules,omitempty"`
}

type SkillReference struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type SkillRule struct {
	Schema  json.RawMessage `json:"schema"`
	Message string          `json:"message"`
}

var referenceID = regexp.MustCompile(`^[a-z0-9_-]{1,48}$`)

func (s *Skill) clone() *Skill {
	if s == nil {
		return nil
	}
	out := *s
	out.References = slices.Clone(s.References)
	out.Rules = slices.Clone(s.Rules)
	for i, r := range out.Rules {
		out.Rules[i].Schema = slices.Clone(r.Schema)
	}
	return &out
}

// decodeService 单独保留技能中的精确数字，旧连接丢弃未协商的扩展。
func decodeService(raw []byte, negotiated bool) (map[string]any, error) {
	var item map[string]any
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	for key := range item {
		if strings.EqualFold(key, "skill") && (!negotiated || key != "skill") {
			delete(item, key)
		}
	}
	if _, present := item["skill"]; present {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if _, err := d.Token(); err != nil {
			return nil, err
		}
		found := false
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			var part json.RawMessage
			if err = d.Decode(&part); err != nil {
				return nil, err
			}
			if key != "skill" {
				continue
			}
			if found {
				item["skill"] = nil
				break
			}
			found = true
			dec := json.NewDecoder(bytes.NewReader(part))
			dec.UseNumber()
			value, ok := skillValue(dec, 0)
			if !ok {
				item["skill"] = nil
				break
			}
			item["skill"] = value
		}
	}
	return item, nil
}

// skillValue 保留重复键检测，避免后值覆盖原有规则。
func skillValue(d *json.Decoder, depth int) (any, bool) {
	if depth > 160 {
		return nil, false
	}
	t, err := d.Token()
	if err != nil {
		return nil, false
	}
	switch t {
	case json.Delim('{'):
		obj := map[string]any{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if _, dup := obj[key]; err != nil || !ok || dup {
				return nil, false
			}
			child, ok := skillValue(d, depth+1)
			if !ok {
				return nil, false
			}
			obj[key] = child
		}
		_, err = d.Token()
		return obj, err == nil
	case json.Delim('['):
		list := []any{}
		for d.More() {
			child, ok := skillValue(d, depth+1)
			if !ok {
				return nil, false
			}
			list = append(list, child)
		}
		_, err = d.Token()
		return list, err == nil
	}
	return t, true
}

func decodeSkill(value any) *Skill {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	known := map[string]any{}
	for _, key := range []string{"guide", "group", "references", "rules"} {
		if v, present := raw[key]; present {
			known[key] = v
		}
	}
	data, err := json.Marshal(known)
	var s Skill
	if err != nil || json.Unmarshal(data, &s) != nil || !validSkill(known, &s) {
		return nil
	}
	return &s
}

func validSkill(value any, s *Skill) bool {
	obj, ok := value.(map[string]any)
	if !ok || s == nil || len(s.Guide) > 6144 || len(s.Group) > 4096 || len(s.References) > 3 || len(s.Rules) > 64 {
		return false
	}
	for k, v := range obj {
		switch k {
		case "guide", "group":
			if _, ok := v.(string); !ok {
				return false
			}
		case "references", "rules":
			if _, ok := v.([]any); !ok {
				return false
			}
		}
	}
	refs, _ := obj["references"].([]any)
	if len(refs) != len(s.References) {
		return false
	}
	seen := map[string]bool{}
	for i, r := range s.References {
		fields, _ := refs[i].(map[string]any)
		if fields["id"] != r.ID || fields["text"] != r.Text || !referenceID.MatchString(r.ID) || seen[r.ID] || len(r.Text) > 6144 {
			return false
		}
		seen[r.ID] = true
	}
	rules, _ := obj["rules"].([]any)
	if len(rules) != len(s.Rules) {
		return false
	}
	for i, r := range s.Rules {
		fields, _ := rules[i].(map[string]any)
		if len(fields) != 2 || fields["message"] != r.Message || strings.TrimSpace(r.Message) == "" || utf8.RuneCountInString(r.Message) > 256 || !assertion(fields["schema"], 0) {
			return false
		}
	}
	return true
}

// assertion 只沿 Schema 位置递归。属性名和 const、enum 中的 JSON 值均为数据。
func assertion(value any, depth int) bool {
	obj, ok := value.(map[string]any)
	if !ok || depth > 64 {
		return false
	}
	for k, v := range obj {
		switch k {
		case "required", "enum", "const", "minProperties", "minItems", "maxItems":
		// 值类型、整数边界等交由 Draft 2020-12 编译器验证。
		case "properties":
			props, ok := v.(map[string]any)
			if !ok {
				return false
			}
			for _, child := range props {
				if !assertion(child, depth+1) {
					return false
				}
			}
		case "allOf", "anyOf", "oneOf":
			list, ok := v.([]any)
			if !ok {
				return false
			}
			for _, child := range list {
				if !assertion(child, depth+1) {
					return false
				}
			}
		case "items", "not", "if", "then", "else":
			if !assertion(v, depth+1) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
