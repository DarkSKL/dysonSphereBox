package build

// 文件职责：先用真实机器行和理论满负荷辨别竞争，再把有共享压力的中间品按工序隔离或按源行能力分配。
// 使用：普通容量分组、联产整分和现有整行匹配完成后，在创建实体之前一次处理。
// 边界：单产物仅处理不依赖循环或外部补货的情形，联产仅处理可按现有整机分担的情况。保留原料、目标、额定档位和全部规范边。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// consumerSupplyPlan 职责：保存一条源工序经证明可执行的分组。使用：按 owner 定位，先整分再处理剩余的双行竞争。
// 边界：两种方式互斥，均不更改原始生产记录。
type consumerSupplyPlan struct {
	// widths 职责：记录与下游整机需求对应的机排宽度。使用：只按原最大已核准宽度细分。边界：不调整实际机排时不填。
	widths []int
	// pairedDemand 标识原本共用一条供料带的两条等宽消费行，现在各占一份整机出货。
	pairedDemand bool
	// sharedRow 仅在两端都已分得整机时记录唯一同时排余与内供的行下标，零值表示全部独供。
	sharedRow int
	// committed,shares 职责：记录承诺独供的物品与各行的单机计划份额。使用：同时重算原料与全部产物。边界：不调整计划份额时都为空。
	committed int
	// terminal 表示余料和内部需求各占独立机器行，仅限精确整分的主产物。
	terminal bool
	shares   []materialRate
	// balance 职责：标识两条已有出货行需共同供料。使用：按每条行的机器占比分给所有接收口。边界：不构造新机排。
	balance bool
}

// consumerSupplyChoice 职责：检查逐工序满负荷能否争用同一源行，识别能守恒拆开的完整需求。
// 使用：按原规范边顺序扫描一条源工序的真实出货。边界：只接受完整、无替代补给的配方输入，不让外口或喷涂边参与。
// 逻辑流：1. 核实可分组的源设备 => 2. 比较各消费者的利用率、满载取料和供料上限 => 3. 按整机分排或保留双行分担。
func consumerSupplyChoice(base, rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph, separateEqual bool) consumerSupplyPlan {
	var empty consumerSupplyPlan
	if len(base) == 0 || len(parts) < 2 {
		return empty
	}
	first := base[0]
	p := first.info
	if p.facts == nil || p.MachineCount < 2 || p.IncreasePoints != 0 || len(first.recipe.Results) != 1 || recipeHasMachineRecycle(first.recipe) {
		return empty
	}
	item := first.recipe.Results[0]
	net, full := p.netOutputs[item], p.facts.ConfiguredGrossOutputs[item]
	if !exact.IsPositive(net) || exact.Cmp(net, full) > 0 {
		return empty
	}
	saturated := exact.Equal(net, full)
	if !saturated && len(base) != 2 {
		return empty
	}
	width, count := 0, 0
	for _, row := range base {
		if row.owner != first.owner || row.count <= 0 || row.processCell != 0 || row.nativeRatio {
			return empty
		}
		width = max(width, row.count)
		count += row.count
	}
	if count != p.MachineCount || width <= 1 {
		return empty
	}
	// 同工序的多行出货不是跨配方竞争。优先做只涉及整数编号的检查，避免为单去向工序构造分数。
	sole := make(map[int]int, len(base))
	mixed := false
	for _, part := range parts {
		if part.to < 0 || part.to >= len(rows) || part.from < 0 || part.from >= len(rows) || rows[part.from].owner != first.owner || part.edge < 0 || part.edge >= len(graph.Edges) || part.role != recipeInputRole {
			return empty
		}
		if edge := graph.Edges[part.edge]; edge.FlowKind != "internal" || edge.ItemID != item {
			return empty
		}
		if old, ok := sole[part.from]; ok && old != part.edge {
			mixed = true
			sole[part.from] = -1
		} else {
			sole[part.from] = part.edge
		}
	}
	if len(sole) != len(base) || !mixed && (!saturated || len(base) < 2 || len(parts) <= len(base)) {
		return empty
	}

	// 满载源先逐边匹配整数机器。不能整分时仍核对全部去向、总需求、整机满载负荷和供料守恒。
	unit := exact.MustQuo(full, exact.Int(int64(count)))
	var widths []int
	splitReceiver, fractional, paired := false, false, false
	receiver, destinations := -1, 0
	var prior materialRate
	need, total, subtotal := exact.Zero(), exact.Zero(), exact.Zero()
	different := false
	for k, part := range parts {
		if !exact.IsPositive(part.rate) {
			return empty
		}
		if receiver < 0 {
			receiver = part.to
		}
		subtotal = exact.Add(subtotal, part.rate)
		if k+1 < len(parts) && part.edge == parts[k+1].edge {
			continue
		}
		dst := rows[part.to]
		consumer := dst.info
		if dst.owner == first.owner || consumer.facts == nil || consumer.IncreasePoints != 0 || recipeHasMachineRecycle(dst.recipe) || !exact.Equal(consumer.netInputs[item], subtotal) {
			return empty
		}
		maximum := consumer.facts.ConfiguredGrossInputs[item]
		if exact.Cmp(maximum, subtotal) < 0 {
			return empty
		}
		usage := exact.MustQuo(subtotal, maximum)
		different = different || prior != nil && !exact.Equal(prior, usage)
		prior = usage
		total = exact.Add(total, subtotal)
		need = exact.Add(need, maximum)
		destinations++
		if saturated && !fractional {
			units := exact.MustQuo(subtotal, unit)
			if !units.IsInt() {
				fractional = true
			} else {
				n := rateFloorCount(units)
				if tail := consumerSupplyTail(rows[receiver], dst, n, width, separateEqual); tail > 0 {
					paired = paired || rows[receiver].count == dst.count
					widths = append(widths, n-tail, tail)
					splitReceiver = true
				} else {
					widths = append(widths, n)
				}
			}
		}
		subtotal = exact.Zero()
		receiver = -1
	}
	if !mixed && !splitReceiver || !different || !exact.Equal(total, net) || exact.Cmp(need, full) <= 0 {
		return empty
	}
	// 两条满载行在三个及以上工序之间存在不可整分的竞争时，保留原排，
	// 逐接收行按两条源行的额定能力分担，避免让单侧独担取整剩余。
	if fractional {
		return consumerSupplyPlan{balance: mixed && len(base) == 2 && destinations >= 3}
	}
	if saturated {
		counts, err := splitCapacityGroups(widths, func(int) (int, error) { return width, nil }, false)
		if err != nil {
			return empty
		}
		return consumerSupplyPlan{widths: counts, pairedDemand: paired}
	}
	// 有额定余量的双行只纠正独占末路的单侧竞争。若两行都已有多个去向，保留原走线。
	single := -1
	for _, edge := range sole {
		if edge >= 0 {
			single = edge
		}
	}
	if single < 0 {
		return empty
	}
	for _, part := range parts {
		if part.edge == single && sole[part.from] < 0 {
			return consumerSupplyPlan{balance: true}
		}
	}
	return empty
}

// consumerSupplyTail 职责：当一个供料行能同时覆盖两条消费行时，为末行保留可独供的整机数量。
// 使用：前行保留不足一台的进位，两行仅共享尾量。边界：消费行须完整覆盖接收工序，不得扩大原核准行宽。
func consumerSupplyTail(first, last *transportRow, machines, width int, separateEqual bool) int {
	if first == last || first.owner != last.owner || machines < 2 || machines > width || first.count == last.count && (!separateEqual || machines%2 != 0) ||
		first.count <= 0 || last.count <= 0 || first.count+last.count != last.info.MachineCount {
		return 0
	}
	return rateFloorCount(exact.Mul(exact.Int(int64(machines)), exact.Frac(int64(last.count), int64(last.info.MachineCount))))
}

// alignConsumerSupply 职责：先完成整机拆分与重新分配，再按成品机排处理双行共享。使用：当前候选独占新行，不修改已计算的行或份额。
// 边界：混带、缓存及额外堆叠保留专用策略。监测塔只接受整机分开的等宽消费行。任何未通过的重排均回到原始分配。
func (b *builder) alignConsumerSupply(ctx context.Context, req Request, data *quant.Dataset, rows []*transportRow, parts []transportRowAllocation) ([]*transportRow, []transportRowAllocation) {
	// 普通塔的监测按行绑定。限坡密铺低速箱线受取料速度约束，先避免让等宽的两条输入争用同一分流头。
	monitoredStation := req.Setting.EnableFlowMonitor && (req.Mode == 3 || req.Mode == 4) && req.Density == densityStandard
	slowDistributor := req.Mode == 2 && req.Density == densityDense && req.Setting.DisableVerticalBelts && req.Setting.BeltLv == 1 && req.Setting.InserterLv == 1
	if len(rows) < 3 || len(req.productions) < 3 || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor && !monitoredStation || req.Setting.StationInputPilerLevel > 1 {
		return rows, parts
	}
	if slowDistributor {
		rows, parts = b.alignWholeInputBatches(ctx, req, data, rows, parts)
	}
	rows, parts = b.alignDirectCoproductTail(ctx, req, data, rows, parts)
	byOwner := make([][]transportRowAllocation, len(req.productions))
	for _, part := range parts {
		if part.from >= 0 {
			owner := rows[part.from].owner
			byOwner[owner] = append(byOwner[owner], part)
		}
	}
	var candidate []*transportRow
	var overflow map[int]*overflowRow
	var pairs map[int]*consumerSupplyPair
	aligned, joint, terminal := 0, 0, 0
	pairedDemand := false
	var targets map[int]bool
	if len(req.Plan.Targets) > 1 && req.Mode == 1 && req.Density == densityDense && b.policy != nil && b.policy.connectedRows.serialInputs && b.logistics != nil {
		targets = terminalDemandItems(b.flowGraph, b.logistics.beltCapacity)
	}
	for start := 0; start < len(rows); {
		if ctx.Err() != nil {
			return rows, parts
		}
		row := rows[start]
		end := start + 1
		for end < len(rows) && rows[end].owner == row.owner {
			end++
		}
		choice := consumerSupplyChoice(rows[start:end], rows, byOwner[row.owner], b.flowGraph, monitoredStation || slowDistributor)
		if ctx.Value(distributorBoxKey{}) == true {
			choice = b.matchDistributorFaces(choice, rows[start:end], rows, byOwner[row.owner])
		}
		pairedDemand = pairedDemand || choice.pairedDemand
		if !monitoredStation && len(row.recipe.Results) == 2 && req.search != nil && req.search.LargeLayoutThreshold > 0 {
			large := req.Plan.MachineCount >= req.search.LargeLayoutThreshold
			dedicated := b.policy != nil && (b.policy.connectedRows.shortExternalChains || b.policy.connectedRows.equatorialRows) && req.Mode == 1 && req.Density == densityDense
			allowed := large && allowLargeCoproduct(req, row) && !(ctx.Value(sharedRampOutputsKey{}) == true && sharedRampCoproduct(req, row))
			// 这些共用端口与其他工序共同占用出带，局部重排同样会改变汇流点和压力。保留整套已核对的候选。
			if large && !allowed && !req.Setting.DisableVerticalBelts && (req.Mode == 2 || req.Mode == 3) {
				return rows, parts
			}
			if allowed || large && dedicated && uniqueCoproductSource(req, row) || !large && req.Setting.DisableVerticalBelts {
				policy := internalDemandOnly
				if !large {
					policy = wholeTerminalDemand
					if req.Mode == 1 {
						policy = allowPartialTerminal
					}
				}
				jointChoice := coproductSupplyChoice(rows[start:end], rows, byOwner[row.owner], b.flowGraph, policy)
				if large || jointChoice.terminal || jointChoice.sharedRow > 0 || allowGradeCoproduct(req, row.info, jointChoice.committed, byOwner[row.owner], b.flowGraph) {
					choice = jointChoice
				}
			}
		}
		if len(targets) > 0 {
			if selected := terminalIngredientChoice(rows[start:end], rows, byOwner[row.owner], b.flowGraph, targets); selected.committed != 0 {
				choice = selected
				terminal++
			}
		}
		if candidate == nil && len(choice.widths) > 0 {
			candidate = append(make([]*transportRow, 0, len(rows)+len(choice.widths)), rows[:start]...)
		}
		if len(choice.widths) > 0 {
			if choice.sharedRow > 0 {
				if overflow == nil {
					overflow = map[int]*overflowRow{}
				}
				overflow[row.owner] = &overflowRow{index: len(candidate) + choice.sharedRow}
			}
			for index, n := range choice.widths {
				next := *row
				next.count = n
				next.committedItem = row.recipe.Results[0]
				if choice.committed != 0 {
					next.committedItem = choice.committed
					next.info.expectedMachineShare = choice.shares[index]
				}
				next.inputs, next.inputStubs = map[int]*placed{}, map[int][]*placed{}
				candidate = append(candidate, &next)
			}
			aligned++
			if choice.committed != 0 && len(row.recipe.Results) == 2 {
				joint++
			}
		} else {
			if choice.balance {
				if pairs == nil {
					pairs = make(map[int]*consumerSupplyPair)
				}
				source := start
				if candidate != nil {
					source = len(candidate)
				}
				pairs[row.owner] = &consumerSupplyPair{source: source, fraction: exact.Frac(int64(row.count), int64(row.info.MachineCount)), assigned: exact.Zero()}
			}
			if candidate != nil {
				candidate = append(candidate, rows[start:end]...)
			}
		}
		start = end
	}
	if monitoredStation && !pairedDemand || aligned == 0 && len(pairs) == 0 {
		return rows, parts
	}
	next := parts
	if candidate != nil {
		var err error
		next, err = b.allocateTransportRows(ctx, req, data, candidate)
		if err != nil {
			return rows, parts
		}
		// 整行匹配可能调整同一物料的配对顺序，重算后逐源核对，不接受重新跨工序分流的行。
		destinations := make(map[int]int)
		for _, part := range next {
			if part.from < 0 || candidate[part.from].committedItem == 0 {
				continue
			}
			source := candidate[part.from]
			if item := b.flowGraph.Edges[part.edge].ItemID; item != source.committedItem {
				// 联产行的另一产物仍由完整的规范流边和端口账核验；单产物不得混入其他物料。
				if source.info.expectedMachineShare == nil || !exact.IsPositive(source.info.netOutputs[item]) {
					return rows, parts
				}
				continue
			}
			if mixed := overflow[source.owner]; mixed != nil {
				if !mixed.accepts(part, b.flowGraph.Edges[part.edge].FlowKind) {
					return rows, parts
				}
				continue
			}
			if part.to < 0 && b.flowGraph.Edges[part.edge].FlowKind == "leftover" && source.info.expectedMachineShare != nil && source.info.MainItemID == source.committedItem {
				// 整台外送的行不能再承担任何内部需求，反向重叠同样要拒绝。
				if dst, ok := destinations[part.from]; ok && dst >= 0 {
					return rows, parts
				}
				destinations[part.from] = -1
				continue
			}
			if part.to < 0 || part.role != recipeInputRole {
				return rows, parts
			}
			if dst, ok := destinations[part.from]; ok && candidate[part.to].owner != dst {
				return rows, parts
			}
			destinations[part.from] = candidate[part.to].owner
		}
		for _, mixed := range overflow {
			if !mixed.sent || !mixed.used {
				return rows, parts
			}
		}
	} else {
		candidate = rows
	}
	next = balanceConsumerSupply(candidate, next, pairs, b.flowGraph, b.logistics.beltCapacity)
	if len(next) == 0 || ctx.Err() != nil {
		return rows, parts
	}
	message := fmt.Sprintf("按下游负荷拆分 %d 条满载工序，另有 %d 条双行工序按机器比例共同供料。原机数、工序总流量、物料去向和档位不变，持续产量仍需游戏内验证。", aligned-joint-terminal, len(pairs))
	if terminal > 0 {
		message = fmt.Sprintf("%d 条共享工序按各成品的实际用量分配现有机器，所有原料按相同比例供给。", terminal) + message
	}
	if joint > 0 {
		message = fmt.Sprintf("%d 条联产工序按各消费端的计划份额分配现有设备，所有原料和联产物保持配比。", joint) + message
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "consumer-supply-balance", Status: "passed", Message: message})
	return candidate, next
}

// reserveStationInputCapacity 职责：辨别普通单站已有的空余输入接口。使用：只有按现有独立线路即可装入一塔时才优先保留余量。
// 边界：塔仍由原有容量和实体几何规划决定，堆叠、喷涂、多工序和专用模板保持原策略。
func (b *builder) reserveStationInputCapacity(shared bool, rows []*transportRow) bool {
	if !shared || b.policy == nil || b.policy.density != densityStandard || b.setting.StationInputPilerLevel > 1 || len(rows) < 2 || len(b.transportRoutes) > 12 || b.setting.EnableFlowMonitor {
		return false
	}
	first := rows[0]
	if first.info.IncreasePoints != 0 || len(first.recipe.Results) != 1 || recipeHasMachineRecycle(first.recipe) {
		return false
	}
	for _, r := range rows[1:] {
		if r.owner != first.owner {
			return false
		}
	}
	// 若已有单个原料口接近额定，后续升档预算首先要覆盖这些不可再拆的行。
	// 仅此时限制额外共享主带的负载，避免普通低负荷原料被拆为长距离独立接线。
	if b.logistics == nil || !exact.IsPositive(b.logistics.beltCapacity) {
		return false
	}
	limit := directReserveCapacity(b.logistics.beltCapacity)
	for _, route := range b.transportRoutes {
		if route != nil && route.from == nil && route.to != nil && route.edge.FlowKind == "external-input" && exact.Cmp(route.rate, limit) > 0 {
			return true
		}
	}
	return false
}
