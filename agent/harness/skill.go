package harness

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Skill 将说明数据与输入 Schema 隔离。提供方不能在此声明权限或处理器。
type Skill struct {
	Guide, Group string
	References   []SkillReference
	Rules        []SkillRule
}
type SkillReference struct{ ID, Text string }
type SkillRule struct {
	Schema  json.RawMessage
	Message string
}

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

// 以完整 ASCII 标识为边界，保留字段路径、大小写混合的参数名和文档文件名。
var catalogToken = regexp.MustCompile(`[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)*`)

// FilterCatalogText 仅转换已知目录名和保留别名，目录历史只参与遮蔽，永不恢复授权。
func (v View) FilterCatalogText(text string, visible map[string]string) string {
	return catalogToken.ReplaceAllStringFunc(text, func(token string) string {
		if alias, ok := visible[token]; ok {
			return alias
		}
		if v.catalogNames[token] || strings.HasPrefix(token, "gb_") {
			return "（未列出）"
		}
		if strings.HasSuffix(token, ".md") {
			return token
		}
		for i := strings.IndexByte(token, '.'); i >= 0; {
			if v.catalogNames[token[:i+1]] {
				return "（未列出）"
			}
			next := strings.IndexByte(token[i+1:], '.')
			if next < 0 {
				break
			}
			i += next + 1
		}
		return token
	})
}
