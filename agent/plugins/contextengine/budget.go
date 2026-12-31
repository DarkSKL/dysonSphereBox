package contextengine

// 文件职责：按实际选集和授权消息组合并软开销。使用：只限制可选资料。
// 边界：缺少分词器时只做估算，模型硬窗及必留项由宿主核实。
import (
	h "DysonSphereBox/agent/harness"
	"encoding/json"
	"slices"
	"strings"
)

// allowance 职责：同轮共用剩余额；边界：用户显式选择和运行中能力不会被软限撤销。
type allowance struct {
	soft, history, tools int
	hasCurrentRecall     bool
	cost                 map[string]int
	paid                 map[string]bool
}

// newAllowance 职责：把软阈值统一成试验用的估算字节；边界：不能从字节还原供方实测词元。
func newAllowance(in h.ContextInput, plan *h.ContextPlan, adaptive bool) allowance {
	b := allowance{soft: int(^uint(0) >> 1), history: historyCost(in, plan), paid: map[string]bool{}, cost: map[string]int{}}
	if adaptive {
		b.soft = 26400
		if in.Allowance.Soft > 0 {
			b.soft = min(b.soft, min(6600, in.Allowance.Soft)*4)
		}
		if in.Allowance.Window > 0 {
			b.soft = min(b.soft, max(0, min(6600, in.Allowance.Window-in.Allowance.Reserved))*4)
		}
	}
	for _, c := range in.Candidates {
		b.cost[c.ID] = max(c.Bytes, len(c.Schema)+len(c.Description)) + len(c.ToolName) + 48
		if c.Kind == h.ContextMemory || c.ToolName == "read_game_skill" || slices.Contains(in.Pinned, c.ID) || slices.Contains(in.Running, c.Group) || slices.Contains(in.Explicit, c.Group) {
			b.add(c.ID)
		}
	}
	for _, block := range in.Blocks {
		if block.Kind != "exchange" || block.GroupID != in.Scope.GroupID || in.Scope.GroupID == "" {
			continue
		}
		for _, name := range block.Dependencies {
			if name == "context_search" || name == "context_read" || name == "context_manage" {
				b.hasCurrentRecall = true
			}
		}
	}
	return b
}

// add 职责：每个已授权工具只记一次；边界：宿主后续补齐真实依赖。
func (b *allowance) add(id string) {
	if b.paid[id] {
		return
	}
	b.paid[id] = true
	b.tools += b.cost[id]
}

// forEvidence 职责：扣除信号补选的入口；边界：用户消息已含于历史总量。
func (b *allowance) forEvidence(plan *h.ContextPlan) int {
	for _, id := range plan.Capabilities {
		b.add(id)
	}
	return max(0, min(2048, b.soft-b.history-b.tools))
}

// evidenceSize 使用序列化长度衡量增量建议体积。
func evidenceSize(list []h.ContextEvidence) int {
	if len(list) == 0 {
		return 0
	}
	data, _ := json.Marshal(list)
	return len(data)
}

// pick 职责：保留固定、显式与执行中工具，并给出少量单项发现提示；边界：无命中时只留宿主目录入口。
func (w *workspace) pick(in h.ContextInput, plan *h.ContextPlan, b *allowance, explicit bool) {
	active := map[string]bool{}
	requested := identifierSet(in.Objective)
	for _, c := range w.catalog {
		if b.paid[c.ID] {
			active[c.ID] = true
		}
		if requested[strings.ToLower(c.ToolName)] || requested[strings.ToLower(c.ID)] {
			active[c.ID] = true
			b.add(c.ID)
			explicit = true
		}
	}
	var rows []rank
	if !explicit && !b.hasCurrentRecall {
		rows = w.rank(in.Objective, "")
	}
	if len(rows) > 0 && rows[0].tier >= 3 && (len(rows) == 1 || rows[0].tier > rows[1].tier || rows[0].hits > rows[1].hits) {
		for _, c := range w.catalog {
			if c.ID == rows[0].id && (c.Kind == h.BoxRead || c.Kind == h.GameQuery) && b.cost[c.ID] <= b.soft-b.history-b.tools {
				active[c.ID] = true
				b.add(c.ID)
				break
			}
		}
	}
	plan.Capabilities = []string{}
	w.loaded = nil
	available := map[string]h.ContextCandidate{}
	for _, c := range w.catalog {
		if active[c.ID] {
			plan.Capabilities = append(plan.Capabilities, c.ID)
			w.loaded = append(w.loaded, c.ID)
		} else {
			available[c.ID] = c
		}
	}
	if explicit || b.hasCurrentRecall || len(rows) == 0 || rows[0].tier == 0 {
		return
	}
	if active[rows[0].id] && rows[0].tier >= 3 {
		return
	}
	seen := map[string]bool{}
	for _, r := range rows {
		c, ok := available[r.id]
		if !ok || r.tier < 2 || r.hits < 2 && r.tier < 3 || seen[c.Group] || c.ToolName == "" || len(c.ToolName) > 128 || len(c.ID) > 128 {
			continue
		}
		seen[c.Group] = true
		address, _ := json.Marshal([]string{c.ToolName})
		hint := "load_tools {\"tools\":" + string(address) + "} · " + prefix(strings.TrimSpace(c.DisplayName), 64)
		plan.Evidence = append(plan.Evidence, h.ContextEvidence{Ref: c.ID, Kind: "capability", Text: hint, Sources: []string{c.ID}})
		if len(seen) >= 2 {
			break
		}
	}
}
