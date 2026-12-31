package contextengine

// 文件职责：在授权副本上独立生成本轮建议。使用：按完整块选择。边界：不触发业务读取或模型请求。
import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	h "DysonSphereBox/agent/harness"
	"github.com/google/uuid"
)

// selectContext 职责：复用热目录与授权资料；使用：先复制工作区再做耗时索引；边界：逾时不发布旧投影。
func (p *Plugin) selectContext(ctx context.Context, in h.ContextInput) (h.ContextPlan, error) {
	plan := h.ContextPlan{Version: 1, Revision: in.Revision}
	if in.Version != 1 || !p.deps.Valid(in.Scope) {
		return plan, denied
	}
	f, v := p.deps.Settings(in.Scope.UserID)
	if !slices.ContainsFunc(featureNames, func(k string) bool { return f[k] }) {
		return plan, nil
	}
	p.mu.Lock()
	w := p.open(in, f, v)
	fresh := w.index == nil
	p.mu.Unlock()
	var idx directory
	var docs []Document
	if fresh {
		idx = index(ctx, in.Candidates, f["skillSelection"])
		if in.Scope.UserID != "local" && p.deps.Recall != nil && (f["checkpoints"] || f["longMemory"] || f["experiences"] || f["passiveLearning"]) {
			docs = p.deps.Recall(ctx, in.Scope, in.Revision)
		}
	}
	if ctx.Err() != nil {
		return plan, ctx.Err()
	}
	if !p.deps.Valid(in.Scope) {
		return plan, denied
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.space != w || ctx.Err() != nil {
		return plan, errStale
	}
	if fresh {
		w.index = idx
		w.addCatalog()
		for _, d := range docs {
			w.restore(d)
		}
	}
	w.addHistory(in.Blocks)
	w.compose(in, &plan)
	if ctx.Err() != nil {
		return h.ContextPlan{}, ctx.Err()
	}
	return plan, nil
}

var featureNames = []string{"workingMemory", "autoManage", "agentManage", "checkpoints", "perception", "dynamicTools", "skillSelection", "historySearch", "localRecall", "longMemory", "experiences", "passiveLearning", "compression", "adaptiveBudget", "sharedContext", "diagnostics"}

func (w *workspace) addCatalog() {
	if !w.options["localRecall"] {
		return
	}
	for _, c := range w.catalog {
		if c.Kind == h.ContextMemory {
			continue
		}
		if w.options["dynamicTools"] {
			w.offer("capability", c.ToolName+" ["+c.Group+"] "+c.DisplayName+" "+prefix(c.Description, 768), "load_tools", c.ID)
		}
		if w.options["skillSelection"] && c.Markdown != "" {
			w.offer("skill", c.ToolName+" ["+c.Group+"] "+c.DisplayName+" "+prefix(c.Markdown, 2048), "read_game_skill", c.ID)
		}
	}
}

func (w *workspace) offer(kind, text, reader, source string) string {
	ref := uuid.NewString()
	w.refs[ref] = item{Kind: kind, Text: text, Reader: reader, Ref: ref, Source: source, Freshness: "snapshot", Revision: 1}
	return ref
}

// addHistory 职责：只用受权投影刷新旧引用；边界：历史凭据与分页句柄随来源失效。
func (w *workspace) addHistory(blocks []h.ContextBlock) {
	if !w.options["historySearch"] || !w.options["localRecall"] {
		return
	}
	old := map[string]item{}
	for ref, i := range w.refs {
		if i.Kind == "history" {
			old[i.Source] = i
			delete(w.refs, ref)
		}
	}
	left := 256 << 10
	for n := len(blocks) - 1; n >= 0 && left > 0; n-- {
		b := blocks[n]
		if b.Kind != "user" && b.Kind != "assistant" || len(b.Dependencies) > 0 || strings.TrimSpace(b.Text) == "" {
			continue
		}
		text := prefix(b.Text, min(8192, left))
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(stringID(b.ID, b.Kind, b.Source, b.Text))))
		if prior, ok := old[key]; ok {
			w.refs[prior.Ref] = prior
		} else {
			w.offer("history", text, "context_read", key)
		}
		left -= len(text)
	}
}

// compose 职责：按同一组目标和预算组装建议；使用：先保留显式动作与当前观察，再分配其余入口；边界：只产生一次声明，不改协议或回放。
func (w *workspace) compose(in h.ContextInput, plan *h.ContextPlan) {
	f := w.options
	if f["diagnostics"] {
		plan.Diagnostics = map[string]int{"catalog": len(w.catalog), "before_bytes": in.Allowance.Bytes, "notes": len(w.memory.items)}
	}
	w.annotate(in)
	w.history(in, plan)
	w.compact(in, plan)
	budget := newAllowance(in, plan, f["adaptiveBudget"])
	explicit := len(in.Explicit) > 0 || len(in.Pinned) > 0 || w.contextIntent(in)
	_, recall := w.nearestNote(queryFor(in.Objective))
	if f["dynamicTools"] {
		w.pick(in, plan, &budget, explicit || recall)
	}
	if !recall && !budget.hasCurrentRecall && !explicit {
		w.signals(in, plan)
	}
	if !explicit && !budget.hasCurrentRecall {
		w.project(in, plan, budget.forEvidence(plan))
	}
	coverBudget(plan, budget.forEvidence(plan))
	if plan.Diagnostics != nil {
		plan.Diagnostics["selected"] = len(plan.Capabilities)
		plan.Diagnostics["kept"] = len(in.Blocks)
		if plan.Keep != nil {
			plan.Diagnostics["kept"] = len(plan.Keep)
		}
		plan.Diagnostics["evidence_bytes"] = evidenceSize(plan.Evidence)
		plan.Diagnostics["tool_estimate_bytes"] = budget.tools
	}
}

func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
