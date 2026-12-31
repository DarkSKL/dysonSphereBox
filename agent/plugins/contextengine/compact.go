package contextengine

// 文件职责：去掉同一作用域连续查询中已被完整新回执覆盖的早期批次。
// 使用：compose 完成选择和证据关联后，仅调整计划中的完整历史块 ID。
// 边界：不解析 UI 文本，不预测世界状态，不生成差量，不改原始消息或工具定义。

import (
	h "DysonSphereBox/agent/harness"
	"slices"
)

// compact 职责：按可信来源核对同一只读证据；使用：运行时最后一次裁剪；边界：不能跨越缺失轮、受保护来源、行为或不明调用。
func (w *workspace) compact(in h.ContextInput, plan *h.ContextPlan) {
	if !w.options["compression"] || w.scope != in.Scope || w.rev != in.Revision || plan.Revision != in.Revision || len(in.Blocks) < 2 {
		return
	}
	scope := in.Scope
	if scope.GroupID == "" || scope.SessionID == "" || scope.UserID == "" || scope.Generation == 0 || in.Revision.Registry == 0 {
		return
	}
	protected := map[string]bool{}
	for _, id := range in.Protected {
		protected[id] = true
	}
	for _, id := range plan.References {
		protected[id] = true
	}
	for _, set := range [][]h.ContextEvidence{plan.Evidence, plan.Summaries} {
		for _, e := range set {
			protected[e.Ref] = true
			for _, id := range e.Sources {
				protected[id] = true
			}
		}
	}
	allowed := make(map[string]bool, len(in.Candidates))
	for _, c := range in.Candidates {
		allowed[c.ID] = c.Kind == h.BoxRead || c.Kind == h.GameQuery
	}
	used := map[string]int{}
	for _, b := range in.Blocks {
		if b.Proof.CallID != "" {
			used[b.Proof.CallID]++
		}
	}
	// 只比较原始输入相邻轮，避免建议已删掉写入或不同目标后形成虚假的相邻证据。
	omit := map[string]bool{}
	latest := map[string]bool{}
	var prior h.ContextBlock
	for _, b := range in.Blocks {
		p := b.Proof
		if b.Kind != "exchange" || len(b.Dependencies) != 1 || b.ID == "" || p.Scope != scope || p.Revision != in.Revision || p.Round < 1 || p.Round >= in.Round || !allowed[p.Tool] || p.CallID == "" || used[p.CallID] != 1 || p.Arguments == [32]byte{} || p.Result == [32]byte{} {
			prior = h.ContextBlock{}
			continue
		}
		if prior.ID != "" && prior.ID != b.ID && !protected[prior.ID] && sameObservation(prior.Proof, p) {
			omit[prior.ID] = true
			latest[b.ID] = true
			delete(latest, prior.ID)
		}
		prior = b
	}
	if len(omit) == 0 {
		return
	}
	keep := map[string]bool{}
	for _, id := range plan.Keep {
		keep[id] = true
	}
	out := make([]string, 0, len(in.Blocks))
	for _, b := range in.Blocks {
		if omit[b.ID] {
			continue
		}
		if plan.Keep == nil || keep[b.ID] || protected[b.ID] || latest[b.ID] || b.Kind == "user" {
			out = append(out, b.ID)
		}
	}
	if slices.Equal(plan.Keep, out) {
		return
	}
	plan.Keep = out
	if plan.Diagnostics != nil {
		plan.Diagnostics["kept"] = len(out)
		plan.Diagnostics["duplicate_batches"] = len(omit)
	}
}

// sameObservation 职责：确认执行邻接和内容等价；使用：仅对已授权、已签发的完整读回执；边界：同号重放及字段变化均不复用。
func sameObservation(a, b h.ReadProof) bool {
	return a.Round+1 == b.Round && a.CallID != b.CallID && a.Tool == b.Tool && a.Arguments == b.Arguments && a.Result == b.Result
}
