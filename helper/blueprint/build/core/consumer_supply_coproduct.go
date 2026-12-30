package build

// 文件职责：在现有设备足以让每个消费工序独占一组生产机器时，同时拆分联产物与原料的计划份额。
// 使用：联产工厂运输计划在建立实体前调用。边界：只改行内负荷，所有机器、原配方和规范流量保持不变。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// coproductSupplyChoice 职责：挑选可按下游用量分组的一种联产物，每个消费工序独占自己的源行。
// 使用：只有单原料、双产出、无回流的精确计划参与。边界：另一产物的真实去向照常分配，不能把库存当成余量出口。
func coproductSupplyChoice(base, rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph, policy gradeTerminalPolicy) consumerSupplyPlan {
	var empty consumerSupplyPlan
	if len(base) == 0 || len(parts) < 2 || graph == nil {
		return empty
	}
	first := base[0]
	p := first.info
	if p.facts == nil || !p.facts.StrictExact || p.MachineCount < 2 || p.IncreasePoints != 0 ||
		len(first.recipe.Results) != 2 || len(first.recipe.Items) != 1 || len(p.Inputs) != 1 || len(p.Outputs) != 2 ||
		recipeHasMachineRecycle(first.recipe) {
		return empty
	}
	width := unassignedSupplyWidth(base)
	if width <= 0 {
		return empty
	}
	// 限坡小厂先核实内耗可否独占已配置的机器，其他情形按量化快照顺序选择一种独占分配。
	if policy != internalDemandOnly && p.MainItemID > 0 {
		if plan := splitSupplyByDemand(p, p.MainItemID, width, rows, parts, graph, policy); plan.committed != 0 {
			return plan
		}
	}
	for _, out := range p.Outputs {
		if plan := splitSupplyByDemand(p, out.ItemID, width, rows, parts, graph, internalDemandOnly); plan.committed != 0 {
			return plan
		}
	}
	if policy == allowPartialTerminal {
		return overflowSupplyChoice(p, first.recipe.Results[0], width, rows, parts, graph)
	}
	return empty
}

// unassignedSupplyWidth 职责：核对一个工序的现有机排并返回原最大行宽。使用：独立分组前调用。边界：已分组、非完整或专用产线不参与。
func unassignedSupplyWidth(base []*transportRow) int {
	first := base[0]
	count, width := 0, 0
	for _, row := range base {
		if row.owner != first.owner || row.count < 1 || row.processCell != 0 || row.nativeRatio || row.committedItem != 0 ||
			row.info.expectedMachineShare != nil || row.supplyPartition.item != 0 || row.ribbonPartition.item != 0 || row.priorityPartitionItem != 0 {
			return 0
		}
		count += row.count
		width = max(width, row.count)
	}
	if count != first.info.MachineCount {
		return 0
	}
	return width
}

// splitSupplyByDemand 职责：按一个物品的完整规范边汇总需求，精确计算各组所需机器。
// 使用：将各组单机负荷绑定到实际行宽。边界：任一组需要额外设备或有余置设备均保留原分配。
// 逻辑流：1. 还原每条内部消费边 => 2. 按额定能力向上取整并核验总设备数 => 3. 受既有行宽限制拆行，核对计划份额合计。
func splitSupplyByDemand(p productionLine, item, width int, rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph, policy gradeTerminalPolicy) consumerSupplyPlan {
	var empty consumerSupplyPlan
	net, full := p.netOutputs[item], p.facts.ConfiguredGrossOutputs[item]
	if !exact.IsPositive(net) || exact.Cmp(net, full) >= 0 {
		return empty
	}
	sums := map[int]materialRate{}
	var order []int
	for _, part := range parts {
		if part.edge < 0 || part.edge >= len(graph.Edges) {
			return empty
		}
		edge := graph.Edges[part.edge]
		if edge.ItemID != item {
			continue
		}
		external := policy != internalDemandOnly && edge.FlowKind == "leftover" && part.to < 0
		if !exact.IsPositive(part.rate) || !external && (edge.FlowKind != "internal" || part.role != recipeInputRole || part.to < 0 || part.to >= len(rows)) {
			return empty
		}
		if sums[part.edge] == nil {
			order = append(order, part.edge)
		}
		sums[part.edge] = exact.Add(sums[part.edge], part.rate)
	}
	if len(order) < 2 || len(order) > p.MachineCount {
		return empty
	}
	plan := consumerSupplyPlan{committed: item}
	remaining := p.MachineCount
	unit := exact.MustQuo(full, exact.Int(int64(remaining)))
	if policy != internalDemandOnly {
		if !dedicatedGradeTerminal(graph, rows, parts, order, item, unit, policy) {
			return empty
		}
		plan.terminal = true
	}
	total := exact.Zero()
	uniform := exact.Frac(1, int64(p.MachineCount))
	changed := false
	for _, idx := range order {
		amount := sums[idx]
		if !exact.Equal(amount, edgeAmount(graph.Edges[idx])) {
			return empty
		}
		count := rateCeilCount(exact.MustQuo(amount, unit))
		if count < 1 || count > remaining {
			return empty
		}
		remaining -= count
		share := exact.MustQuo(exact.MustQuo(amount, net), exact.Int(int64(count)))
		if !supplyShareFits(p, share) {
			return empty
		}
		changed = changed || !exact.Equal(share, uniform)
		widths, err := splitCapacityGroups([]int{count}, func(int) (int, error) { return width, nil }, false)
		if err != nil {
			return empty
		}
		for _, n := range widths {
			plan.widths = append(plan.widths, n)
			plan.shares = append(plan.shares, share)
			total = exact.Add(total, exact.Mul(share, exact.Int(int64(n))))
		}
	}
	if !changed || remaining != 0 || !exact.Equal(total, exact.Int(1)) {
		return empty
	}
	return plan
}

// supplyShareFits 职责：按同一工序份额同时核对所有原料和产物。
// 使用：每个需求组拆行前检查单机上限。边界：配置满载不随计划份额调整，毛净不一致时不采用该方案。
func supplyShareFits(p productionLine, share materialRate) bool {
	factor := exact.Mul(share, exact.Int(int64(p.MachineCount)))
	fits := func(net, expected, configured materialRate) bool {
		return exact.IsPositive(net) && exact.Equal(net, expected) && exact.Cmp(exact.Mul(expected, factor), configured) <= 0
	}
	for _, in := range p.Inputs {
		input := in.ItemID
		if !fits(p.netInputs[input], p.facts.ExpectedRecipeInputs[input], p.facts.ConfiguredRecipeInputs[input]) {
			return false
		}
	}
	for _, out := range p.Outputs {
		item := out.ItemID
		if !fits(p.netOutputs[item], p.facts.ExpectedGrossOutputs[item], p.facts.ConfiguredGrossOutputs[item]) {
			return false
		}
	}
	return true
}

// hasCoproductAssignments 职责：识别已固定分组负荷的行。使用：重算原料份额与单带余量。边界：只看当前候选，不读取其他方案的结果。
func hasCoproductAssignments(rows []*transportRow) bool {
	for _, row := range rows {
		if row.info.expectedMachineShare != nil {
			return true
		}
	}
	return false
}

// allowLargeCoproduct 职责：避免将共用同一产物的多源工序误分为相互独立的出货组。
// 使用：普通直连只对单一供给来源重排。边界：密铺直连的原料链单独规划，塔口可接纳多路供料。
func allowLargeCoproduct(req Request, row *transportRow) bool {
	// 可垂直的近地密铺优先沿用公共塔口的既有汇流，限坡的长坡分支仍允许整机分组。
	if req.Mode == 3 && req.Density == densityDense && !req.Setting.DisableVerticalBelts {
		return false
	}
	// 物流配送器共用普通箱的多口出带。任一联产物的配置毛量超过单带时，保留原来的多口分配。
	if req.Mode == 2 && req.Density == densityStandard {
		cap, err := transport.BeltCapacityRat(req.Setting.BeltLv)
		if err != nil || row.info.facts == nil {
			return false
		}
		for _, out := range row.info.Outputs {
			if exact.Cmp(row.info.facts.ConfiguredGrossOutputs[out.ItemID], cap) > 0 {
				return false
			}
		}
	}
	if req.Mode != 1 {
		return true
	}
	return req.Density != densityDense && uniqueCoproductSource(req, row)
}

// uniqueCoproductSource 职责：辨别两种联产物是否都只有本工序供给。使用：直连的普通行与独立短链共用。边界：任何共享产出均保留原供料来源。
func uniqueCoproductSource(req Request, row *transportRow) bool {
	for owner, p := range req.productions {
		if owner == row.owner {
			continue
		}
		for _, o := range p.Outputs {
			if exact.IsPositive(row.info.netOutputs[o.ItemID]) {
				return false
			}
		}
	}
	return true
}

// sharedRampOutputsKey 职责：标识原生宽排的共享余料出口试装。
// 使用：同一候选装配供料行时。边界：原始基础排和非共享出口保留独立联产分组。
type sharedRampOutputsKey struct{}

// sharedRampCoproduct 职责：在两种联产物均需多带且余料也需并行外送时保留原行的出口位置。
// 使用：已获准的共享余料宽排。边界：只保护当前联产工序，其他工序的单料整分和双行分担照常进行。
func sharedRampCoproduct(req Request, row *transportRow) bool {
	if row == nil || row.info.facts == nil || len(row.info.Outputs) != 2 || req.Density != densityDense || !req.Setting.DisableVerticalBelts || (req.Mode != 3 && req.Mode != 4) {
		return false
	}
	capacity, err := transport.BeltCapacityRat(req.Setting.BeltLv)
	if err != nil {
		return false
	}
	overflow := false
	for _, out := range row.info.Outputs {
		gross := row.info.facts.ConfiguredGrossOutputs[out.ItemID]
		if !exact.IsPositive(gross) || exact.Cmp(gross, capacity) <= 0 {
			return false
		}
		for _, left := range req.Plan.Leftovers {
			if left.ItemID != out.ItemID {
				continue
			}
			amount, err := quant.ItemRateExact(left)
			if err == nil && exact.Cmp(amount, capacity) > 0 {
				overflow = true
			}
		}
	}
	return overflow
}
