package build

// 文件职责：在单颗星球的闭合工序塔内，给多工序竞争的中间品保留一个不参与塔间配送的物品槽。
// 使用：仅给已验证的普通联产回收模块安排整机供给。边界：不添加外购原料、工厂、跨塔流量或科技，库存不得用作无限物料源。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// localStationStock 职责：冻结一条真实规范边的专用整机数及计划份额。使用：拆排和端口分组。边界：只在同一行星塔内使用。
type localStationStock struct {
	from, to, item, count int
	net, amount           materialRate
}

// stockLocalKey 职责：在局部装配时标记本组同塔库存物品。使用：只读物料槽。边界：不传到另一组。
type stockLocalKey struct{}

// stockError 职责：拒绝本轮不具备物理闭环的方案。使用：供需和端口证明。边界：回退候选独立装配。
func stockError(why string) error {
	return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: "独立工序仓储：" + why}
}

// planLocalStationStock 职责：在普通联产塔中找出一对因整机取整可能抢料的下游工序。
//
// 使用：只在轮廓回填候选、拆分机器行以前，按真实供需边匹配。边界：不改快照、总台数或原单排上限。
// 逻辑流：核实单一生产端与两条内部边 => 验证装机峰值会争抢 => 按整机划出恰好供给该支路的生产排。
func planLocalStationStock(ctx context.Context, req Request, input *contract.StationLayoutInput) *localStationStock {
	skyline, _ := ctx.Value(recoverySkylineKey{}).(bool)
	if !skyline || req.Mode != 3 || req.Density != densityStandard || input == nil || input.FlowGraph == nil || len(input.Productions) != len(req.productions) {
		return nil
	}
	owners := map[string]int{}
	for _, node := range input.FlowGraph.Nodes {
		if node.Kind == "production" {
			owners[node.ID] = node.ProductionIndex
		}
	}
	for i, p := range req.productions {
		if len(p.Outputs) != 1 || len(p.Inputs) != 1 || p.MachineCount < 2 || p.facts == nil || p.IncreasePoints != 0 || p.ProliferatorMode != 0 {
			continue
		}
		item := p.Outputs[0].ItemID
		net, full := p.netOutputs[item], p.facts.ConfiguredGrossOutputs[item]
		if !exact.IsPositive(net) || !exact.IsPositive(full) || exact.Cmp(net, full) > 0 {
			continue
		}
		consumer, ok := stockConsumer(input.FlowGraph, owners, req.productions, i, item, net, full)
		if !ok {
			continue
		}
		amount := req.productions[consumer].netInputs[item]
		unit := exact.MustQuo(full, exact.Int(int64(p.MachineCount)))
		qty := exact.MustQuo(amount, unit)
		if !qty.IsInt() {
			continue
		}
		count := rateFloorCount(qty)
		other := p.MachineCount - count
		old := input.Productions[i].Counts
		if count < 1 || other < 1 || len(old) == 0 || exact.Cmp(exact.Mul(unit, exact.Int(int64(other))), exact.Sub(net, amount)) < 0 {
			continue
		}
		maxRow := slices.Max(old)
		if maxRow < 1 {
			continue
		}
		split, err := splitCapacityGroups([]int{count, other}, func(int) (int, error) { return maxRow, nil }, false)
		if err != nil {
			continue
		}
		input.Productions[i].Counts = split
		return &localStationStock{from: i, to: consumer, item: item, count: count, net: net, amount: amount}
	}
	return nil
}

// stockConsumer 职责：找出唯一具有超额取料能力的支路。使用：依据规范流图逐边核对计划和配置能力。
// 边界：拒绝多源、外口、回流、喷涂、重复边与同时超额的消费者，避免以库存掩盖真实缺料。
func stockConsumer(g *quant.FlowGraph, owners map[string]int, lines []productionLine, source, item int, net, full materialRate) (int, bool) {
	previous, consumer, n := -1, -1, 0
	total, peak := exact.Zero(), exact.Zero()
	for _, edge := range g.Edges {
		if edge.ItemID != item {
			continue
		}
		from, ok := owners[edge.SourceNodeID]
		to, exists := owners[edge.TargetNodeID]
		if !ok || from != source || !exists || edge.FlowKind != "internal" || to == source || to == previous || to < 0 || to >= len(lines) || n >= 2 {
			return -1, false
		}
		c := lines[to]
		rate := edgeAmount(edge)
		if c.facts == nil || c.IncreasePoints != 0 || c.ProliferatorMode != 0 || !exact.IsPositive(rate) || !exact.Equal(c.netInputs[item], rate) {
			return -1, false
		}
		configured := c.facts.ConfiguredGrossInputs[item]
		if !exact.IsPositive(configured) || exact.Cmp(configured, rate) < 0 {
			return -1, false
		}
		if exact.Cmp(configured, rate) > 0 {
			if consumer >= 0 || len(c.Inputs) != 2 || len(c.Outputs) != 1 {
				return -1, false
			}
			consumer = to
		}
		n++
		previous = to
		total = exact.Add(total, rate)
		peak = exact.Add(peak, configured)
	}
	return consumer, n == 2 && consumer >= 0 && exact.Equal(total, net) && exact.Cmp(peak, full) > 0
}

// prepare 职责：将独立供料的上游行和消费行收入同塔，按实际台数核对能力并重分该工序全部出入料。
// 使用：原有机排装配后、生成独立塔前。边界：保留每个 owner 和设备数量，任何被截断的组不作闭环。
func (p *localStationStock) prepare(rows []*denseStationRow, routes []denseStationRoute) ([]*denseStationRow, int, error) {
	if p == nil {
		return rows, len(rows), nil
	}
	kept, source, target := []*denseStationRow{}, []*denseStationRow{}, []*denseStationRow{}
	left := p.count
	for _, r := range rows {
		owner := r.line.machines[0].owner
		switch owner {
		case p.from:
			head := left > 0
			n := len(r.line.machines)
			amount, count := p.amount, p.count
			if head {
				if n > left {
					return nil, 0, stockError("专供整机数跨过机器行边界")
				}
				left -= n
				source = append(source, r)
			} else {
				amount, count = exact.Sub(p.net, amount), r.line.info.MachineCount-count
				kept = append(kept, r)
			}
			r.line.info.expectedMachineShare = exact.MustQuo(amount, exact.Mul(p.net, exact.Int(int64(count))))
			for _, id := range r.routes {
				route := &routes[id]
				route.rate = r.line.info.rowNetRate(route.item, n, !route.output)
			}
		case p.to:
			target = append(target, r)
		default:
			kept = append(kept, r)
		}
	}
	if left != 0 || len(source) == 0 || len(target) == 0 {
		return nil, 0, stockError("供料未成整排")
	}
	start := len(kept)
	kept = append(kept, source...)
	kept = append(kept, target...)
	return kept, start, nil
}

// stationStockTower 职责：只合并同一闭环物品角色。使用：核实同塔原料及产物的库存和带口。边界：不合并其它有冲突的供需物品。
func stationStockTower(item int, routes []denseStationRoute, inventory stationInventory) ([]denseStationTower, error) {
	t := denseStationTower{}
	sent, need := exact.Zero(), exact.Zero()
	if len(routes) > 12 {
		return nil, stockError("超过带口")
	}
	for i, r := range routes {
		if r.leftover || r.sprayRecycle != nil || r.item <= 0 || !exact.IsPositive(r.rate) {
			return nil, stockError("包含回收端或无效流量")
		}
		s := stationItem{id: r.item, provide: r.output}
		if r.item == item {
			s.provide = true
			if r.output {
				sent = exact.Add(sent, r.rate)
			} else {
				need = exact.Add(need, r.rate)
			}
		}
		found := false
		for _, old := range t.items {
			if old.id == s.id {
				if old.provide != s.provide {
					return nil, stockError("其它供需冲突")
				}
				found = true
				break
			}
		}
		if !found {
			t.items = append(t.items, s)
		}
		t.routes = append(t.routes, i)
		routes[i].tower = 0
	}
	if !inventory.fits(t.items) || !exact.IsPositive(sent) || !exact.Equal(sent, need) {
		return nil, stockError("供需不守恒或槽数不符")
	}
	return []denseStationTower{t}, nil
}
