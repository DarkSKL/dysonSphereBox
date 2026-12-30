package build

// 文件职责：当联产物的内耗与外送各自向上取整会多占一台设备时，只用一台现有机器同时承担两端尾数。
// 使用：限坡直连小厂在整机独供不可行时尝试。边界：原料、联产物和两路去向均保持计划精确值，不能合并外部输入或增加设备。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// overflowRow 职责：记录允许同时内供和外送的单机行。使用：重建实际配对后检查两种规范边。边界：其他行只能向各自一侧出货。
type overflowRow struct {
	index      int
	sent, used bool
}

// accepts 职责：按规范边和机排序号核对出货方向。使用：仅在候选的第一联产物上调用。边界：不把喷涂视为内部用料。
func (r *overflowRow) accepts(part transportRowAllocation, kind string) bool {
	switch {
	case part.to < 0 && kind == "leftover" && part.from <= r.index:
		r.sent = r.sent || part.from == r.index
	case part.to >= 0 && kind == "internal" && part.role == recipeInputRole && part.from >= r.index:
		r.used = r.used || part.from == r.index
	default:
		return false
	}
	return true
}

// overflowSupplyChoice 职责：找出两端分别能独供的满载设备，将剩余一台单独拆行。
// 使用：配方首项既内用又排余，另一产物作为主供服务多个不同工序时调用。边界：只处理唯一排余和唯一内耗，必须先排余，双方都至少独占一台。
// 逻辑流：1. 核实两种联产物的所有规范用途 => 2. 按实际单机额定产量取完整设备数 => 3. 同步计算两端满载份额和中间一台的剩余份额。
func overflowSupplyChoice(p productionLine, item, width int, rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph) consumerSupplyPlan {
	var empty consumerSupplyPlan
	if item == p.MainItemID || p.MachineCount < 3 {
		return empty
	}
	first, left, inside := -1, -1, -1
	shared := false
	for _, part := range parts {
		if part.edge < 0 || part.edge >= len(graph.Edges) {
			return empty
		}
		e := graph.Edges[part.edge]
		internal := e.FlowKind == "internal" && part.role == recipeInputRole && part.to >= 0 && part.to < len(rows)
		switch {
		case e.ItemID == p.MainItemID && internal:
			target := rows[part.to].owner
			if first < 0 {
				first = target
			}
			shared = shared || first != target
		case e.ItemID == item && e.FlowKind == "leftover" && part.to < 0 && inside < 0 && (left < 0 || left == part.edge):
			left = part.edge
		case e.ItemID == item && internal && left >= 0 && (inside < 0 || inside == part.edge):
			inside = part.edge
		default:
			return empty
		}
	}
	if !shared || left < 0 || inside < 0 {
		return empty
	}
	a, c := edgeAmount(graph.Edges[left]), edgeAmount(graph.Edges[inside])
	net, full := p.netOutputs[item], p.facts.ConfiguredGrossOutputs[item]
	if !exact.IsPositive(a) || !exact.IsPositive(c) || !exact.Equal(exact.Add(a, c), net) || exact.Cmp(net, full) >= 0 {
		return empty
	}
	unit := exact.MustQuo(full, exact.Int(int64(p.MachineCount)))
	outside := rateCeilCount(exact.MustQuo(a, unit)) - 1
	internal := rateCeilCount(exact.MustQuo(c, unit)) - 1
	if outside < 1 || internal < 1 || outside+internal+1 != p.MachineCount {
		return empty
	}
	whole := exact.MustQuo(unit, net)
	remainder := exact.Sub(exact.One(), exact.Mul(whole, exact.Int(int64(outside+internal))))
	if !exact.IsPositive(remainder) || !supplyShareFits(p, whole) || !supplyShareFits(p, remainder) {
		return empty
	}
	plan := consumerSupplyPlan{committed: item}
	for _, count := range []int{outside, internal} {
		widths, err := splitCapacityGroups([]int{count}, func(int) (int, error) { return width, nil }, false)
		if err != nil {
			return empty
		}
		for _, n := range widths {
			plan.widths = append(plan.widths, n)
			plan.shares = append(plan.shares, whole)
		}
		if plan.sharedRow == 0 {
			plan.sharedRow = len(plan.widths)
			plan.widths = append(plan.widths, 1)
			plan.shares = append(plan.shares, remainder)
		}
	}
	return plan
}
