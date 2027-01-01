package exchange

// 文件职责：双向转换界面草稿与规则文件。使用：搜索、预览和文件导入共用。边界：只在草稿编译时换算展示单位。

import (
	"DysonSphereBox/constant/seed"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/engine"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// format 职责：标识原有规则交换文件。使用：本地导出和导入。边界：不代表引擎版本。
const format = "dsbox-seed-rules-v1"

// Draft 职责：编译一份展示草稿。使用：规则组和单星系筛选共用。边界：保留引擎的严格字段检查。
func Draft(v map[string]any) (engine.Rule, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return engine.Rule{}, err
	}
	var draft engine.RuleDraft
	if err = json.Unmarshal(data, &draft); err != nil {
		return engine.Rule{}, err
	}
	return engine.CompileRuleDraft(draft)
}

// combine 职责：按固定连接符组合。使用：单项自动折叠。边界：调用者确保非空。
func combine(kind string, items []engine.Rule) engine.Rule {
	if len(items) == 1 {
		return items[0]
	}
	return engine.Rule{Type: kind, Rules: items}
}

// CompileGroups 职责：编译恒星或星系统计规则。使用：用于页面与导出。边界：组内或，组间且，恒星只接受一组。
func CompileGroups(mode string, groups [][]contract.SearchGroupDTO) (engine.Rule, error) {
	var empty engine.Rule
	if mode != "star" && mode != "galaxy" || len(groups) == 0 || len(groups) > seed.MaxRuleLeaves {
		return empty, errors.New("搜索模式或规则组数无效")
	}
	count := 0
	rows := make([]engine.Rule, 0, len(groups))
	for _, row := range groups {
		count += len(row)
		if len(row) == 0 || count > seed.MaxRuleLeaves || mode == "star" && count != 1 {
			return empty, errors.New("恒星搜索仅支持一组条件，星系搜索最多支持十六组")
		}
		items := make([]engine.Rule, 0, len(row))
		for _, g := range row {
			r, err := Draft(g.Draft)
			if err != nil {
				return empty, err
			}
			if mode == "galaxy" {
				items = append(items, engine.Rule{Type: "Composite", Rule: &r, Condition: engine.Condition{Type: g.Compare, Value: float64(g.Count)}})
			} else {
				items = append(items, r)
			}
		}
		rows = append(rows, combine("CompositeOr", items))
	}
	rule := combine("CompositeAnd", rows)
	return rule, rule.Validate()
}

// group 职责：反推展示草稿。使用：恒星与统计规则共用。边界：文件中的原油已经使用引擎单位。
func group(r engine.Rule, op string, n int) (g contract.SearchGroupDTO, err error) {
	draft, err := engine.DraftFromRule(r)
	if err != nil {
		return g, err
	}
	data, err := json.Marshal(draft)
	if err != nil {
		return g, err
	}
	g.Compare, g.Count = op, n
	err = json.Unmarshal(data, &g.Draft)
	return g, err
}

// normalizeGas 职责：兼容上游空冰巨星选项。使用：递归处理规则节点。边界：其余字段交给引擎校验。
func normalizeGas(v map[string]any, depth int) error {
	if depth > seed.MaxCompositeDepth {
		return errors.New("规则嵌套过深")
	}
	if v["type"] == "GasCount" && v["ice"] == nil {
		delete(v, "ice")
	}
	if child, ok := v["rule"].(map[string]any); ok {
		if err := normalizeGas(child, depth+1); err != nil {
			return err
		}
	}
	if children, ok := v["rules"].([]any); ok {
		for _, c := range children {
			if child, ok := c.(map[string]any); ok {
				if err := normalizeGas(child, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ImportRule 职责：解析原生或上游规则文件。使用：根据目标模式提取规则。边界：拒绝混用模式或无法表示的树形。
// 逻辑流：校验大小和容器，兼容空冰巨星字段，校验引擎树，按原顺序逆向投影。
func ImportRule(data []byte, mode string) (out contract.RuleImport, err error) {
	if len(data) > seed.FileLimit {
		return out, errors.New("规则文件超过 10 MiB")
	}
	var root map[string]json.RawMessage
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if err = json.Unmarshal(data, &root); err != nil {
		return out, err
	}
	if root["format"] != nil {
		var version, kind string
		if json.Unmarshal(root["format"], &version) != nil || version != format || json.Unmarshal(root["mode"], &kind) != nil || kind != mode {
			return out, errors.New("规则文件格式或搜索模式不匹配")
		}
		data = root["rule"]
	} else if root["engineStarRule"] != nil || root["engineGalaxyRule"] != nil {
		data = root["engineStarRule"]
		if mode == "galaxy" {
			data = root["engineGalaxyRule"]
		}
	}
	var r engine.Rule
	if err = json.Unmarshal(data, &r); err != nil {
		var v map[string]any
		if !bytes.Contains(data, []byte("null")) || json.Unmarshal(data, &v) != nil {
			return out, err
		}
		if err = normalizeGas(v, 1); err != nil {
			return out, err
		}
		data, err = json.Marshal(v)
		if err != nil {
			return out, err
		}
		if err = json.Unmarshal(data, &r); err != nil {
			return out, err
		}
	}
	out.Mode = mode
	if mode == "star" {
		g, err := group(r, "Gte", 1)
		if err != nil {
			return out, err
		}
		out.ConditionGroups = [][]contract.SearchGroupDTO{{g}}
		return out, nil
	}
	if mode != "galaxy" {
		return out, errors.New("无效搜索模式")
	}
	rows := []engine.Rule{r}
	if r.Type == "CompositeAnd" {
		rows = r.Rules
	}
	for _, row := range rows {
		alternatives := []engine.Rule{row}
		if row.Type == "CompositeOr" {
			alternatives = row.Rules
		}
		var groups []contract.SearchGroupDTO
		for _, node := range alternatives {
			if node.Type != "Composite" || node.Rule == nil {
				return out, errors.New("找星系仅支持块间且、块内或的数量统计")
			}
			g, err := group(*node.Rule, node.Condition.Type, int(node.Condition.Value))
			if err != nil {
				return out, err
			}
			groups = append(groups, g)
		}
		out.ConditionGroups = append(out.ConditionGroups, groups)
	}
	return out, nil
}

// ExportRule 职责：编码兼容的规则文件。使用：保存原始编辑顺序。边界：不写入用户档案和种子表。
func ExportRule(req contract.RuleExportRequest) ([]byte, error) {
	rule, err := CompileGroups(req.Mode, req.ConditionGroups)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(map[string]any{"format": format, "mode": req.Mode, "rule": rule}, "", "  ")
}

// ValidatePlan 职责：检查来源、参数及规则。使用：保存或恢复前调用。边界：数量阈值可大于当前星数。
func ValidatePlan(plan contract.SearchPlanDTO, seeds []int32) (*engine.Plan, int64, error) {
	if err := plan.Params.Validate(); err != nil {
		return nil, 0, err
	}
	if plan.Start < 0 || plan.End < plan.Start || plan.End > seed.MaxSeed {
		return nil, 0, errors.New("种子范围应为 00000000 至 99999999 的有效闭区间")
	}
	total := int64(plan.End-plan.Start) + 1
	if plan.HasSeedList {
		if len(seeds) == 0 || len(seeds) > seed.MaxSeedListLength || plan.SeedCount != len(seeds) || plan.Start != seeds[0] || plan.End != seeds[len(seeds)-1] {
			return nil, 0, errors.New("种子表摘要与已导入内容不匹配")
		}
		total = int64(len(seeds))
	} else if len(seeds) != 0 || plan.SeedCount != 0 {
		return nil, 0, fmt.Errorf("区间计划不能携带 %d 条列表记录", plan.SeedCount)
	}
	r, err := CompileGroups(plan.Mode, plan.ConditionGroups)
	if err != nil {
		return nil, 0, err
	}
	compiled, err := engine.Compile(r)
	return compiled, total, err
}
