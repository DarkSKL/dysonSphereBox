package contextengine

// 文件职责：以只读投影重排已授权查询。使用：compose 结束前调用。
// 边界：只关联宿主提供的 ID，不读取黑板、游戏状态、接口参数或会话外笔记。

import (
	h "DysonSphereBox/agent/harness"
	"slices"
)

// signals 职责：补充来源可追溯的只读核实入口；使用：动态模式按限额前置，固定模式只重排已有提示；边界：不改变写工具、权限、显式选择和证据终态。
func (w *workspace) signals(in h.ContextInput, plan *h.ContextPlan) {
	if len(in.Signals) == 0 {
		return
	}
	visible := map[string]h.ContextCandidate{}
	for _, c := range in.Candidates {
		if c.Kind == h.BoxRead || c.Kind == h.GameQuery {
			visible[c.ID] = c
		}
	}
	seen := map[string]bool{}
	var hints []h.ContextEvidence
	for _, sig := range in.Signals {
		var label string
		switch {
		case sig.Source == "plan:active" && sig.Kind == "constraint" && w.options["sharedContext"] && in.Revision.PlanEpoch != 0:
			label = "计划验收关联的只读核对入口"
		case sig.Source == "observation:current" && sig.Kind == "scene" && w.options["perception"] && in.Revision.GameSessionID != "":
			label = "当前额外观察关联的只读核对入口"
		default:
			continue
		}
		for _, id := range sig.Terms {
			c, ok := visible[id]
			if !ok || seen[id] || c.ToolName == "" || len(c.ToolName) > 128 || len(c.Group) > 96 {
				continue
			}
			seen[id] = true
			hint := label + "：" + c.ToolName
			if w.options["dynamicTools"] && plan.Capabilities != nil && !slices.Contains(plan.Capabilities, id) {
				if len(in.Explicit) == 0 && len(hints) == 0 && c.Bytes <= 4096 {
					plan.Capabilities = append(plan.Capabilities, id)
					w.loaded = append(w.loaded, id)
				} else {
					hint += "，需先通过 load_tools 选组 " + c.Group
				}
			}
			hints = append(hints, h.ContextEvidence{Kind: "capability", Ref: id, Sources: []string{id}, Text: hint})
			if len(hints) == 3 {
				break
			}
		}
		if len(hints) == 3 {
			break
		}
	}
	if len(hints) == 0 {
		return
	}
	rest := slices.DeleteFunc(plan.Evidence, func(e h.ContextEvidence) bool { return e.Kind == "capability" && seen[e.Ref] })
	plan.Evidence = append(hints, rest...)
	if plan.Diagnostics != nil {
		plan.Diagnostics["signals"] = len(hints)
		plan.Diagnostics["selected"] = len(plan.Capabilities)
	}
}
