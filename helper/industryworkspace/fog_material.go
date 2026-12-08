package industryworkspace

// 文件职责：按本单实际供需边换算回收中间物可节省的短缺原料。只沿单产物、非循环的制造段传递比例，以免漏算联产损失。

import (
	"math"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// fogMaterialSaving 同时保存该种物品在本单的产量和对应的原料用量，两者都以每分钟计。
type fogMaterialSaving struct {
	output, raw float64
}

// fogRecoveryOptions 将每一个掉落物都当作单独的替代方案；多个相邻生产环节之间的节省不能相加。
func fogRecoveryOptions(plan quant.Result, graph *quant.FlowGraph, gap industryplan.ResourceGap) []FogRecoveryOption {
	savings := map[int]fogMaterialSaving{gap.ItemID: {output: gap.RequiredPerMinute, raw: gap.RequiredPerMinute}}
	if graph != nil {
		// 上游每件可省的原料经真实配对边分摊；同物品有多个生产点时按原计划比例缩减。
		perUnit := make(map[string]float64)
		nodes := make(map[int]quant.FlowNode)
		cyclic := make(map[string]bool)
		incoming := make(map[string][]quant.FlowEdge)
		for _, component := range graph.Components {
			cyclic[component.ID] = component.Cyclic
		}
		for _, node := range graph.Nodes {
			if node.Kind == "raw-source" && node.ItemID == gap.ItemID {
				perUnit[node.ID] = 1
			}
			if node.Kind == "production" {
				nodes[node.ProductionIndex] = node
			}
		}
		for _, edge := range graph.Edges {
			incoming[edge.TargetNodeID] = append(incoming[edge.TargetNodeID], edge)
		}
		for _, index := range graph.ProductionOrder {
			node := nodes[index]
			p := plan.Productions[index]
			if cyclic[node.ComponentID] || len(p.Outputs) != 1 || p.Outputs[0].ItemID != p.MainItemID || p.Outputs[0].RatePerMinute <= 0 {
				continue
			}
			var raw float64
			for _, edge := range incoming[node.ID] {
				raw += edge.RatePerMinute * perUnit[edge.SourceNodeID]
			}
			if raw <= 0 {
				continue
			}
			out := p.Outputs[0].RatePerMinute
			perUnit[node.ID] = raw / out
			if p.MainItemID == gap.ItemID {
				continue
			} // 直接回收原料已在上方单独计入。
			total := savings[p.MainItemID]
			savings[p.MainItemID] = fogMaterialSaving{output: total.output + out, raw: total.raw + raw}
		}
	}
	var options []FogRecoveryOption
	for item, amount := range savings {
		rule, ok := fogDropRules[item]
		if !ok || amount.raw <= 0 {
			continue
		}
		covered := math.Min(gap.ShortfallPerMinute, amount.raw)
		if covered <= quant.FlowTolerance(covered, 0) {
			continue
		}
		options = append(options, FogRecoveryOption{ItemID: item, CollectPerMinute: amount.output * (covered / amount.raw), ReplacesPerMinute: covered, MinimumLevel: rule.minimumLevel})
	}
	return options
}
