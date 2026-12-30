package build

// 文件职责：识别大厂直连中一项产物大部分外送、另一产物仍被多道工序共同使用的联产行。
// 使用：保留完整的余料机排，单独交付最后一台机器的内耗和可用余量。边界：只改机排，不增减机器和物料。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// directCoproductTail 职责：标识已由规范边证明可以独立出货的尾机。使用：候选与机排重用同一判定。边界：零值无效。
type directCoproductTail struct {
	owner, machines, item int
	// internalShare 仅在尾机专职内耗时记录其占整条工序的计划份额，普通余料尾机沿用均摊。
	internalShare materialRate
}

// directTailFor 职责：查找有两个联产源共同生产同一物料、另一个主产物兼有内耗和大宗余料的直连工厂。
// 使用：内耗小于单机计划产出或恰好等于单机额定产出，且完整余料边在先时，前 N−1 台均可外送。边界：回流和专用档位保持原路线，坡道条件另由候选核验。
func directTailFor(req Request, graph *quant.FlowGraph) directCoproductTail {
	var none directCoproductTail
	if req.Mode != 1 || req.search == nil || req.search.LargeLayoutThreshold < 1 || req.Plan.MachineCount < req.search.LargeLayoutThreshold ||
		graph == nil || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor || req.Setting.StationInputPilerLevel > 1 {
		return none
	}
	for _, node := range graph.Nodes {
		owner := node.ProductionIndex
		if node.Kind != "production" || owner < 0 || owner >= len(req.productions) {
			continue
		}
		p := req.productions[owner]
		if p.MachineCount < 2 || len(p.Outputs) != 2 || len(p.Inputs) != 1 || p.IncreasePoints != 0 || p.facts == nil || !p.facts.StrictExact {
			continue
		}
		main := p.MainItemID
		other := p.Outputs[0].ItemID
		if other == main {
			other = p.Outputs[1].ItemID
		}
		total := p.netOutputs[main]
		if !exact.IsPositive(total) || !exact.Equal(total, p.facts.ExpectedGrossOutputs[main]) {
			continue
		}
		shared := false
		for index, source := range req.productions {
			if index != owner && len(source.Outputs) > 1 && exact.IsPositive(source.netOutputs[other]) {
				shared = true
				break
			}
		}
		if !shared {
			continue
		}
		var surplus, used materialRate
		for _, edge := range graph.Edges {
			if edge.SourceNodeID != node.ID || edge.ItemID != main {
				continue
			}
			if edge.FlowKind == "leftover" && surplus == nil && used == nil {
				surplus = edgeAmount(edge)
				continue
			}
			if edge.FlowKind == "internal" && surplus != nil && used == nil {
				used = edgeAmount(edge)
				continue
			}
			surplus = nil
			break
		}
		if !exact.IsPositive(surplus) || !exact.IsPositive(used) || !exact.Equal(exact.Add(surplus, used), total) {
			continue
		}
		cut := directCoproductTail{owner: owner, machines: p.MachineCount, item: main}
		scaled := exact.Mul(used, exact.Int(int64(p.MachineCount)))
		if exact.Cmp(scaled, total) < 0 {
			return cut
		}
		// 若恰好需要一台满负荷设备，可把内耗整机独立并由其余设备专职外送。
		if exact.Equal(scaled, p.facts.ConfiguredGrossOutputs[main]) && exact.Cmp(total, p.facts.ConfiguredGrossOutputs[main]) < 0 {
			cut.internalShare = exact.MustQuo(used, total)
			return cut
		}
	}
	return none
}

// alignDirectCoproductTail 职责：在最后一台机器前切开现有行，重建实际运输份额。
// 使用：仅普通直连、短链外供和限坡赤道机排候选参与。边界：保留所有原始工序、容量限制和规范边，尾行不独占内耗或缺少余料口则撤销。
func (b *builder) alignDirectCoproductTail(ctx context.Context, req Request, data *quant.Dataset, rows []*transportRow, parts []transportRowAllocation) ([]*transportRow, []transportRowAllocation) {

	if req.Setting.DisableVerticalBelts {
		// 限坡保持候选顺序，只在已选中的赤道串供机排内调整交付份额。
		if req.Density != densityDense || b.policy == nil || !b.policy.connectedRows.equatorialRows || !b.policy.connectedRows.serialInputs {
			return rows, parts
		}
	} else if req.Density == densityDense && (b.policy == nil || !b.policy.connectedRows.shortExternalChains) {
		return rows, parts
	}
	cut := directTailFor(req, b.flowGraph)
	if cut.item == 0 {
		return rows, parts
	}
	count := 0
	for _, r := range rows {
		if r.owner != cut.owner {
			continue
		}
		if r.processCell != 0 || r.nativeRatio || r.committedItem != 0 || recipeHasMachineRecycle(r.recipe) || r.info.expectedMachineShare != nil ||
			r.supplyPartition.item != 0 || r.ribbonPartition.item != 0 || r.priorityPartitionItem != 0 {
			return rows, parts
		}
		count += r.count
	}
	if count != cut.machines {
		return rows, parts
	}
	split := coproductSupply{cuts: map[int][]int{cut.owner: {count - 1}}}
	candidate := split.splitRows(rows)
	if len(candidate) != len(rows)+1 && cut.internalShare == nil {
		return rows, parts
	}
	if cut.internalShare != nil {
		share := exact.MustQuo(exact.Sub(exact.Int(1), cut.internalShare), exact.Int(int64(count-1)))
		remaining := count
		for i, r := range candidate {
			if r.owner != cut.owner {
				continue
			}
			remaining -= r.count
			if remaining == 0 {
				share = cut.internalShare
			}
			if !supplyShareFits(r.info, share) {
				return rows, parts
			}
			clone := *r
			clone.info.expectedMachineShare = share
			candidate[i] = &clone
		}
	}
	next, err := b.allocateTransportRows(ctx, req, data, candidate)
	if err != nil {
		return rows, parts
	}
	last := -1
	for i, r := range candidate {
		if r.owner == cut.owner {
			last = i
		}
	}
	if last < 0 || candidate[last].count != 1 {
		return rows, parts
	}
	used, rest := false, false
	for _, part := range next {
		if part.from < 0 || candidate[part.from].owner != cut.owner || b.flowGraph.Edges[part.edge].ItemID != cut.item {
			continue
		}
		if part.to < 0 {
			rest = rest || part.from == last
			continue
		}
		if part.from != last || part.role != recipeInputRole {
			return rows, parts
		}
		used = true
	}
	if !used || rest != (cut.internalShare == nil) {
		return rows, parts
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "direct-coproduct-tail", Status: "passed", Message: fmt.Sprintf("物品 %d 的前 %d 台机器只接余料出口，最后一台独立满足内部需求，设备总数和两种产物的流量不变。", cut.item, count-1)})
	return candidate, next
}
