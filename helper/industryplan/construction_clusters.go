package industryplan

// 文件职责：把大单的高流量上下游作为一组分配到已开工星球，减少超大工地逐轮迁移。
// 使用：建设偏好集中分工的备选。边界：分组不修改工序、产量、仓储或用户交付地点，最终重新量化并实摆。

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

// factoryClusters 按内部物料流量由大到小合并上、下游，每组设备不超过四个标准制造块。
func factoryClusters(plan quant.Result) [][]int {
	rows := plan.Productions
	graph := plan.FlowGraph
	if graph == nil {
		return nil
	}
	node := make(map[string]int, len(rows))
	for _, n := range graph.Nodes {
		if n.Kind == "production" && n.ProductionIndex >= 0 && n.ProductionIndex < len(rows) {
			node[n.ID] = n.ProductionIndex
		}
	}
	edges := slices.Clone(graph.Edges)
	slices.SortStableFunc(edges, func(a, b quant.FlowEdge) int {
		if c := cmp.Compare(b.RatePerMinute, a.RatePerMinute); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	groupOf := make([]int, len(rows))
	groups := make([][]int, len(rows))
	size := make([]int, len(rows))
	for i, row := range rows {
		groupOf[i], groups[i], size[i] = i, []int{i}, row.MachineCount
	}
	for _, edge := range edges {
		a, aOK := node[edge.SourceNodeID]
		b, bOK := node[edge.TargetNodeID]
		if edge.FlowKind != "internal" || !aOK || !bOK {
			continue
		}
		x, y := groupOf[a], groupOf[b]
		if x == y || size[x]+size[y] > 4*32 {
			continue
		}
		if x > y {
			x, y = y, x
		}
		for _, i := range groups[y] {
			groupOf[i] = x
		}
		size[x] += size[y]
		groups[x] = append(groups[x], groups[y]...)
		groups[y] = nil
	}
	return slices.DeleteFunc(groups, func(g []int) bool { return len(g) == 0 })
}

// clusteredConstructionSeed 先分配占地大的工区，工区自身的内部物料不参与星间选址评分。
// 每颗承接星同时比较原版设备行宽、施工块数和台数；地表估算只生成候选，不能判定能否施工。
func clusteredConstructionSeed(ctx context.Context, seed evaluated, planets map[int64]Planet, world World, req Request, balancePower ...bool) (assignment, bool) {
	book := seed.result
	plan := book.Plan
	if req.Preference != "construction" || world.FactoryLandShare == nil || req.ConstructionBeltLevel <= 0 || req.ConstructionInserterLevel <= 0 ||
		len(book.Planets) < 3 || peakFactoryUnits(book) < max(2048, 2*plan.MachineCount/len(book.Planets)) {
		return seed.policy, false
	}
	data, err := quant.LoadDataset(plan.Dataset)
	if err != nil {
		return seed.policy, false
	}
	rows := plan.Productions
	groups := factoryClusters(plan)
	if len(groups) < 2 {
		return seed.policy, false
	}
	type host struct {
		land, span, power float64
		units, rows       int
		id                int64
		balance           map[int]float64
	}
	var hosts []host
	land := make(map[int64]float64, len(book.Planets))
	var totalLand float64
	for _, site := range book.Planets {
		p := planets[site.PlanetID]
		if !p.Buildable || seed.policy.fullFactories[p.ID] {
			continue
		}
		share, ok := 1., p.DrySurface && !p.HasFactory
		if !ok {
			share, ok = world.FactoryLandShare(ctx, p.ID)
		}
		if !ok || share <= 0 || share > 1 {
			continue
		}
		balance := factoryHostBalance(site)
		for item, rate := range manufacturingBalance(site) {
			balance[item] -= rate
		}
		land[p.ID] = share
		totalLand += share
		hosts = append(hosts, host{id: p.ID, balance: balance, land: share})
	}
	if len(hosts) < 2 || ctx.Err() != nil {
		return seed.policy, false
	}
	spans := buildcore.EstimateFactoryGroundSpans(data, rows, req.ConstructionBeltLevel, req.ConstructionInserterLevel)
	widths := make([]float64, len(rows))
	var totalSpan, totalPower float64
	groupPower := make([]float64, len(rows))
	for _, group := range groups {
		for _, i := range group {
			widths[group[0]] += spans[i]
			mw := rows[i].PowerMW
			if rated := rows[i].Capacity; rated != nil {
				mw = rated.PowerMW
			}
			groupPower[group[0]] += mw
		}
		totalSpan += widths[group[0]]
		totalPower += groupPower[group[0]]
	}
	if totalSpan <= 0 {
		return seed.policy, false
	}
	withPower := len(balancePower) > 0 && balancePower[0] && totalPower > 0 && req.EnablePower
	weight := func(group []int) float64 {
		width := widths[group[0]] / totalSpan
		if withPower {
			return max(width, groupPower[group[0]]/totalPower)
		}
		return width
	}
	slices.SortStableFunc(groups, func(a, b []int) int { return cmp.Compare(weight(b), weight(a)) })
	result := seed.policy
	result.moves = make(map[string]int64, len(rows))
	result.factoryLand = land
	result.estimateLocalPower = true
	ids := productionBlockIDs(rows)
	for _, group := range groups {
		if ctx.Err() != nil {
			return seed.policy, false
		}
		units := 0
		balance := map[int]float64{}
		for _, i := range group {
			units += rows[i].MachineCount
			changeFactoryBalance(balance, rows[i])
		}
		freight := netFactoryFreight(balance)
		best, bestOver, bestFlow := 0, math.Inf(1), -1.
		for i, h := range hosts {
			over := max(0, (h.span+widths[group[0]])*totalLand/(totalSpan*h.land)-1,
				float64((h.units+units)*len(hosts))/float64(plan.MachineCount)-1,
				float64((h.rows+len(group))*len(hosts))/float64(len(rows))-1)
			if withPower {
				over = max(over, (h.power+groupPower[group[0]])*float64(len(hosts))/totalPower-1)
			}
			flow := localFactoryFlow(h.balance, freight)
			if over < bestOver || over == bestOver && (flow > bestFlow || flow == bestFlow && preferFactoryHost(planets[book.CenterPlanetID], planets[h.id], planets[hosts[best].id], nil)) {
				best, bestOver, bestFlow = i, over, flow
			}
		}
		h := &hosts[best]
		h.span += widths[group[0]]
		h.power += groupPower[group[0]]
		h.units += units
		h.rows += len(group)
		changeFactoryBalance(h.balance, freight)
		for _, i := range group {
			result.moves[ids[i]] = h.id
		}
	}
	return result, true
}

// peakFactoryUnits 统计首轮厂区的最大设备量。
func peakFactoryUnits(result Result) int {
	var peak int
	for _, p := range result.Planets {
		peak = max(peak, p.Plan.MachineCount)
	}
	return peak
}

// netFactoryFreight 按物品固定顺序生成组内抵消后的货流。
func netFactoryFreight(net map[int]float64) quant.Production {
	var freight quant.Production
	for _, id := range slices.Sorted(maps.Keys(net)) {
		if net[id] < 0 {
			freight.Inputs = append(freight.Inputs, quant.ItemRate{ItemID: id, RatePerMinute: -net[id]})
		} else if net[id] > 0 {
			freight.Outputs = append(freight.Outputs, quant.ItemRate{ItemID: id, RatePerMinute: net[id]})
		}
	}
	return freight
}
