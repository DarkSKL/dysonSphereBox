package contextengine

// 文件职责：按宿主签发的原子块选择历史。使用：同时处理目标变更与超预算防护。
// 边界：不分析 JSON 成败，不移除用户、操作、未知、未决、来源或当前轮回执。
import (
	h "DysonSphereBox/agent/harness"
	"slices"
	"strings"
	"unicode/utf8"
)

// historyCost 职责：按整批重算真实历史字节；边界：未知区块开销计入原历史，不按比例杜撰。
func historyCost(in h.ContextInput, plan *h.ContextPlan) int {
	if plan.Keep == nil {
		return max(0, in.Allowance.Bytes)
	}
	kept := map[string]bool{}
	for _, id := range plan.Keep {
		kept[id] = true
	}
	cost := 0
	for _, b := range in.Blocks {
		if kept[b.ID] {
			cost += max(0, b.Bytes)
		}
	}
	return cost
}

// containsRead 职责：只认宿主签发的整批旧读；使用：覆盖多项和目录；边界：不要求本轮的重复观测凭据。
func containsRead(b h.ContextBlock) bool {
	return b.Removable && b.Kind == "exchange" && b.ID != "" && b.GroupID != ""
}

type historyPolicy struct {
	locked, important   map[string]bool
	lastUser, lastReply int
}

// historyGuard 职责：收集完整旧块所依赖的工具名、引用、强约束和最近答复；边界：调用内容不参与判权。
func historyGuard(in h.ContextInput) historyPolicy {
	p := historyPolicy{locked: map[string]bool{}, important: map[string]bool{}, lastUser: -1, lastReply: -1}
	for _, id := range in.Protected {
		p.locked[id] = true
	}
	for n, b := range in.Blocks {
		if b.Kind == "user" && b.GroupID == in.Scope.GroupID {
			p.lastUser = n
		}
		if b.Kind == "assistant" && b.GroupID != in.Scope.GroupID {
			p.lastReply = n
		}
		if b.Kind == "exchange" && (b.GroupID == in.Scope.GroupID || p.locked[b.ID]) {
			for _, id := range b.Dependencies {
				p.important[id] = true
			}
		}
	}
	terms := tokens(in.Objective)
	names := identifierSet(in.Objective)
	for _, c := range in.Candidates {
		if c.ID == "" || c.ToolName == "" {
			continue
		}
		// 同一声明在一组内的任意成员命中时保留原子调用组，不以共现关键词保护整张目录。
		named := names[strings.ToLower(c.ToolName)] || names[strings.ToLower(c.ID)] || utf8.RuneCountInString(c.DisplayName) >= 2 && strings.Contains(in.Objective, c.DisplayName)
		related := len(terms) > 1 && similarity(c.DisplayName, terms) >= max(2, len(terms)/2)
		if named || related || slices.Contains(in.Pinned, c.ID) || slices.Contains(in.Explicit, c.Group) || slices.Contains(in.Running, c.Group) || p.important[c.ID] || p.important[c.ToolName] {
			p.important[c.ID], p.important[c.ToolName] = true, true
		}
	}
	return p
}

// retire 职责：先释放已结束且新目标不再需要的回执；边界：保留显式查询、相同定位符与有根据的来源关联。
func (p historyPolicy) retire(in h.ContextInput, b h.ContextBlock, q retrieval) bool {
	if !containsRead(b) || slices.ContainsFunc(b.Dependencies, func(dep string) bool { return p.important[dep] || mentions(in.Objective, dep) }) {
		return false
	}
	if len(q.terms) >= 3 && similarity(b.Text, q.terms) >= max(3, min(6, len(q.terms)*2/3)) && strongOverlap(in.Objective, b.Text) {
		return false
	}
	return true
}

// history 职责：先移除无关已结案批次，超软限时再整块移除早期冗长助手正文；边界：关闭增强压缩时完全沿用宿主路径。
func (w *workspace) history(in h.ContextInput, plan *h.ContextPlan) {
	if !w.options["compression"] || in.Scope.GroupID == "" || in.Scope.SessionID == "" || w.scope != in.Scope || w.rev != in.Revision || len(in.Blocks) == 0 {
		return
	}
	guard := historyGuard(in)
	if guard.lastUser < 0 {
		return
	}
	q := queryFor(in.Objective)
	omit := map[string]bool{}
	reads, bytes, total := 0, 0, 0
	oldAssistant := []h.ContextBlock{}
	for n, b := range in.Blocks {
		cost := max(0, b.Bytes)
		total += cost
		if n >= guard.lastUser || b.GroupID == in.Scope.GroupID || guard.locked[b.ID] || b.ID == "" {
			continue
		}
		if guard.retire(in, b, q) {
			omit[b.ID] = true
			reads++
			bytes += cost
			continue
		}
		if n != guard.lastReply && b.Kind == "assistant" && len(b.Dependencies) == 0 && b.GroupID != "" && cost >= 512 && b.Text != "" {
			oldAssistant = append(oldAssistant, b)
		}
	}
	if w.options["adaptiveBudget"] {
		// 在协议、工具与正文共用的软限内给资料留出少量余地。最新答复和真实回执的保护优先于软限。
		b := newAllowance(in, plan, true)
		left := max(0, b.soft-b.tools-min(2048, b.soft/8))
		for _, block := range oldAssistant {
			if max(in.Allowance.Bytes, total)-bytes <= left {
				break
			}
			omit[block.ID] = true
			bytes += block.Bytes
		}
	}
	if len(omit) == 0 {
		return
	}
	plan.Keep = []string{}
	for _, b := range in.Blocks {
		if !omit[b.ID] {
			plan.Keep = append(plan.Keep, b.ID)
		}
	}
	if plan.Diagnostics != nil {
		plan.Diagnostics["retired_batches"] = reads
		plan.Diagnostics["retired_bytes"] = bytes
		plan.Diagnostics["retired_messages"] = len(omit) - reads
	}
}
