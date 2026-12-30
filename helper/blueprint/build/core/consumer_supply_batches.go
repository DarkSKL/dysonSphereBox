package build

// 文件职责：给多台并列中间机分配完整上游机排，减少同一出带跨机分流。
// 使用：限坡密铺低速配送器，在原始工序与机排均确定后、装配实物前调用。边界：只改变已有三台独立机器的负荷，禁止引入外部补料或改变档位。

import (
	"context"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// wholeBatchShares 职责：将等额上游机排按一台满载、另外两台等负荷分组。
// 使用：逐台核对原料和产品的配置上限。边界：原本可三等分、首台不能整排进料或余下两台不能整排平分时保留原计划。
func wholeBatchShares(p productionLine, item, count int) (first, rest materialRate) {
	if count <= 3 || count%3 == 0 || p.MachineCount != 3 || p.facts == nil || !p.facts.StrictExact || p.IncreasePoints != 0 {
		return nil, nil
	}
	total := p.netInputs[item]
	full := p.facts.ConfiguredRecipeInputs[item]
	if !exact.IsPositive(total) || !exact.IsPositive(full) || exact.Cmp(total, full) >= 0 {
		return nil, nil
	}
	first = exact.MustQuo(full, exact.Mul(total, exact.Int(3)))
	rest = exact.MustQuo(exact.Sub(exact.One(), first), exact.Int(2))
	n := exact.Int(int64(count))
	if !exact.IsPositive(rest) || !exact.Mul(first, n).IsInt() || !exact.Mul(rest, n).IsInt() || !supplyShareFits(p, first) || !supplyShareFits(p, rest) {
		return nil, nil
	}
	return first, rest
}

// equalBatchCount 职责：验证上游机排等额、下游为同一工序的两个机口。
// 使用：只统计实际配对；重建后要求每个供料机排恰好出货一次。边界：同物品多个来源、额外配方边或特殊取料都不能复用整排分配。
func equalBatchCount(rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph, start int) (groups, lanes int) {
	row := rows[start]
	item := row.recipe.Items[0]
	incoming, outgoing, source, recipient, width := -1, -1, -1, -1, 0
	firstTarget, seenOther := -1, false
	for _, part := range parts {
		input := part.to >= start && part.to < start+3
		output := part.from >= start && part.from < start+3
		if !input && !output {
			continue
		}
		if input == output || part.from < 0 || part.from >= len(rows) || part.to < 0 || part.to >= len(rows) ||
			part.role != recipeInputRole || part.edge < 0 || part.edge >= len(graph.Edges) || !exact.IsPositive(part.rate) {
			return 0, 0
		}
		edge := graph.Edges[part.edge]
		if edge.FlowKind != "internal" {
			return 0, 0
		}
		if output {
			target := rows[part.to]
			if edge.ItemID != row.recipe.Results[0] || target.count != 1 || target.info.MachineCount != 2 ||
				!exact.Equal(target.info.netInputs[edge.ItemID], row.info.netOutputs[edge.ItemID]) || outgoing >= 0 && (part.edge != outgoing || target.owner != recipient) {
				return 0, 0
			}
			outgoing, recipient = part.edge, target.owner
			if firstTarget < 0 {
				firstTarget = part.to
			} else if part.to != firstTarget {
				seenOther = true
			}
			continue
		}
		prev := rows[part.from]
		if edge.ItemID != item || prev.count < 1 || prev.info.expectedMachineShare != nil ||
			incoming >= 0 && (part.edge != incoming || prev.owner != source || prev.count != width) {
			return 0, 0
		}
		if incoming < 0 {
			if prev.info.facts == nil || !prev.info.facts.StrictExact || prev.info.IncreasePoints != 0 || prev.info.MachineCount%prev.count != 0 ||
				!exact.Equal(prev.info.netOutputs[item], prev.info.facts.ConfiguredGrossOutputs[item]) ||
				!exact.Equal(prev.info.netOutputs[item], row.info.netInputs[item]) {
				return 0, 0
			}
			groups = prev.info.MachineCount / prev.count
			incoming, source, width = part.edge, prev.owner, prev.count
		}
		if row.info.expectedMachineShare != nil && !exact.Equal(exact.Mul(part.rate, exact.Int(int64(groups))), row.info.netInputs[item]) {
			return 0, 0
		}
		lanes++
	}
	if !seenOther {
		return 0, 0
	}
	return groups, lanes
}

// alignWholeInputBatches 职责：用真实物料分配验证三台设备不再拆用上游机排。
// 使用：最多重算一次运输计划。边界：未减少供料分支、分配失败或前后机器数不一致时原样返回。
func (b *builder) alignWholeInputBatches(ctx context.Context, req Request, data *quant.Dataset, rows []*transportRow, parts []transportRowAllocation) ([]*transportRow, []transportRowAllocation) {
	if req.search == nil || req.Plan.MachineCount >= req.search.LargeLayoutThreshold || b.flowGraph == nil {
		return rows, parts
	}
	for i, row := range rows {
		if row.info.MachineCount != 3 || row.count != 1 || i+3 > len(rows) || len(row.recipe.Items) != 1 || len(row.recipe.Results) != 1 || recipeHasMachineRecycle(row.recipe) ||
			unassignedSupplyWidth(rows[i:i+3]) != 1 {
			continue
		}
		count, lanes := equalBatchCount(rows, parts, b.flowGraph, i)
		if lanes <= count {
			continue
		}
		first, rest := wholeBatchShares(row.info, row.recipe.Items[0], count)
		if first == nil {
			continue
		}
		candidate := append([]*transportRow(nil), rows...)
		for j, share := range []materialRate{first, rest, rest} {
			clone := *rows[i+j]
			clone.info.expectedMachineShare = share
			clone.inputs, clone.inputStubs = map[int]*placed{}, map[int][]*placed{}
			candidate[i+j] = &clone
		}
		next, err := b.allocateTransportRows(ctx, req, data, candidate)
		if err != nil {
			return rows, parts
		}
		if n, m := equalBatchCount(candidate, next, b.flowGraph, i); n == count && m == count {
			return candidate, next
		}
		return rows, parts
	}
	return rows, parts
}
