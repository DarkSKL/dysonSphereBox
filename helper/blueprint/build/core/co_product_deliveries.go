package build

// 文件职责：按联产设备的共同生产节拍，给不同物料规划可整行供料的最大机器组。
// 使用：密铺直连或限坡布局已确定真实消费机排、仍未创建任何传送带时。
// 边界：不合并原容量组，不增减设备，不改用户档位、原始工序边和需求。仅在完整重分配通过后采用。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// coProductRows 职责：记录有联产物料待核对的实际机排。使用：取回已证明的容量组和消费行。边界：只在本次运输规划的实体建立前有效。
type coProductRows struct {
	// start、end、check 职责：定位当前行区间和原始记录。使用：成功后整体替换。边界：end 为开区间上界。
	start, end, check int
	// groups 职责：保存原容量组内机器数。使用：按组独立整分。边界：不借用相邻组的机器。
	groups []int
	// gradeLimit 职责：限定新增的限坡整分只处理单带可承载的全内耗产物。使用：连同消费行复核。边界：原密铺直连分组为 nil，不增加限制。
	gradeLimit materialRate
}

// coProductMatch 职责：记录多个联产输出可以共用的整机数和仍需分流的物料。使用：比较两次真实行分配。边界：仅供装配前决策，不代替实物验收。
type coProductMatch struct {
	// size、surplus 职责：记录可整除的最大机器数和唯一有余料的物料。使用：保留原容量组分界。边界：零值不重排。
	size, surplus int
	// split 职责：标志全内耗物料是否存在同一出货行供给多个消费行。使用：有必要才细分。边界：合流不算分流。
	split bool
	// unequal 职责：记录同一全内耗机排是否必须向用量不同的接收行分出不相等的份额。使用：只有均分不能匹配的源分叉才需整分。边界：等额接收行沿用原拓扑。
	unequal bool
	// imbalance 职责：保存所有内部供料接点分流缺口之和。使用：防止把压力转移给其他物料。边界：仅比较真实净供份额，不推断游戏分配。
	imbalance materialRate
}

// demandDivisor 职责：按实际消费机排把全内耗物料折成源工序的整机数，取可共用的最大组距。
// 使用：对同一组联产原行和备选行分别计算。边界：用整机满负荷输出核实，消费行有外部补量、份额非整机或多种余料时保留原行。
// 逻辑流：1. 核对原容量组 => 2. 逐物料读取真实行份额 => 3. 全内耗物料求共同组距，余料物料单独核算分流。
func (c coProductRows) demandDivisor(ctx context.Context, graph *quant.FlowGraph, rows []*transportRow, parts []transportRowAllocation) (coProductMatch, error) {
	p := rows[c.start].info
	if p.facts == nil || p.MachineCount <= 0 {
		return coProductMatch{}, nil
	}
	fit := coProductMatch{size: p.MachineCount, imbalance: exact.Zero()}
	sum := 0
	for _, n := range c.groups {
		if n <= 0 {
			return coProductMatch{}, nil
		}
		fit.size = supplyMachineGCD(fit.size, n)
		sum += n
	}
	if sum != p.MachineCount {
		return coProductMatch{}, nil
	}
	for _, output := range p.Outputs {
		item := output.ItemID
		total := p.netOutputs[item]
		if !exact.IsPositive(total) || !exact.Equal(p.facts.ConfiguredGrossOutputs[item], total) {
			return coProductMatch{}, nil
		}
		// 键为实体消费行而非规范边。一个工序可能有多行，每行所需份额必须独立复核。
		type share struct {
			total, minimum materialRate
			count          int
		}
		received := map[int]share{}
		source := map[int]map[int]materialRate{}
		used, rest := exact.Zero(), exact.Zero()
		for _, part := range parts {
			if part.from < c.start || part.from >= c.end {
				continue
			}
			if err := ctx.Err(); err != nil {
				return coProductMatch{}, err
			}
			edge := graph.Edges[part.edge]
			if edge.ItemID != item {
				continue
			}
			if edge.FlowKind == "leftover" && part.to < 0 {
				rest = exact.Add(rest, part.rate)
				continue
			}
			if edge.FlowKind != "internal" || part.to < 0 || part.role != recipeInputRole {
				return coProductMatch{}, nil
			}
			sinks := source[part.from]
			if sinks == nil {
				sinks = map[int]materialRate{}
				source[part.from] = sinks
			}
			if old, ok := sinks[part.to]; ok {
				sinks[part.to] = exact.Add(old, part.rate)
			} else {
				sinks[part.to] = part.rate
			}
			used = exact.Add(used, part.rate)
			v := received[part.to]
			if v.count == 0 || exact.Cmp(part.rate, v.minimum) < 0 {
				v.minimum = part.rate
			}
			v.total = exact.Add(v.total, part.rate)
			v.count++
			received[part.to] = v
		}
		if !exact.IsPositive(used) || !exact.Equal(exact.Add(used, rest), total) {
			return coProductMatch{}, nil
		}
		shared := exact.IsPositive(rest)
		if shared {
			if fit.surplus != 0 {
				return coProductMatch{}, nil
			}
			fit.surplus = item
		} else {
			if c.gradeLimit != nil {
				// 仅拆解同一工序的两行内需，跨工序竞争和多带汇流都保留原路。
				if len(received) != 2 || exact.Cmp(total, c.gradeLimit) > 0 {
					return coProductMatch{}, nil
				}
				owner := -1
				for target := range received {
					if owner >= 0 && rows[target].owner != owner {
						return coProductMatch{}, nil
					}
					owner = rows[target].owner
				}
			}
			// 同一物理出口的均分支路，或用量完全相同的接收行，不足以证明必须重排。
			// 先按真实去向合并同口份额，再同时检查接收行需求和源端各支路比例。
			for _, sinks := range source {
				if len(sinks) < 2 {
					continue
				}
				fit.split = true
				first := -1
				var differentRates, differentNeeds bool
				for target, amount := range sinks {
					if first < 0 {
						first = target
						continue
					}
					differentRates = differentRates || !exact.Equal(amount, sinks[first])
					differentNeeds = differentNeeds || !exact.Equal(received[target].total, received[first].total)
				}
				fit.unequal = fit.unequal || (differentRates && differentNeeds)
			}
		}
		for target, v := range received {
			receiver := rows[target]
			if receiver.info.MachineCount <= 0 {
				return coProductMatch{}, nil
			}
			demand := exact.Mul(receiver.info.netInputs[item], exact.Frac(int64(receiver.count), int64(receiver.info.MachineCount)))
			if !exact.Equal(demand, v.total) {
				return coProductMatch{}, nil
			}
			// 所有内需都按同一接点的最小分支复算相对缺口。余料量本身不计作内部供料。
			equal := exact.Mul(v.minimum, exact.Int(int64(v.count)))
			fit.imbalance = exact.Add(fit.imbalance, exact.Sub(exact.One(), exact.MustQuo(equal, demand)))
			if shared {
				continue
			}
			amount := exact.MustQuo(exact.Mul(demand, exact.Int(int64(p.MachineCount))), total)
			if !amount.IsInt() {
				return coProductMatch{}, nil
			}
			fit.size = supplyMachineGCD(fit.size, rateFloorCount(amount))
		}
	}
	return fit, nil
}

// alignCoProductDeliveries 职责：将同时向多个接点交付整额物料的长行细分为可共同整除的机排。
// 使用：直连密铺或限坡候选完成第一次真实行分配后。边界：无合适分组、原行无需切分、联产压力未下降或重分配不成立，均保留原行。
// 逻辑流：1. 读取真实消费行并确定共同组距 => 2. 按原组构造等量小组 => 3. 复核实际分配和联产压力后提交。
func (b *builder) alignCoProductDeliveries(ctx context.Context, req Request, data *quant.Dataset, rows []*transportRow, parts []transportRowAllocation, choices []coProductRows) ([]*transportRow, []transportRowAllocation, error) {
	for _, c := range choices {
		if c.start < 0 || c.end > len(rows) || c.start >= c.end {
			continue
		}
		original := rows[c.start:c.end]
		first := original[0]
		before, err := c.demandDivisor(ctx, b.flowGraph, rows, parts)
		if err != nil {
			return nil, nil, err
		}
		if !before.unequal || before.size <= 0 || before.surplus == 0 {
			continue
		}
		size := before.size
		valid := true
		for _, r := range original {
			if r.owner != first.owner || r.count <= size {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		counts, err := splitCapacityGroups(c.groups, func(int) (int, error) { return size, nil }, false)
		if err != nil {
			return rows, parts, err
		}
		candidate := make([]*transportRow, 0, len(rows)+len(counts)-len(original))
		candidate = append(candidate, rows[:c.start]...)
		for _, n := range counts {
			row := &transportRow{owner: first.owner, count: n, info: first.info, recipe: first.recipe, inputs: map[int]*placed{}, inputStubs: map[int][]*placed{}}
			candidate = append(candidate, row)
		}
		candidate = append(candidate, rows[c.end:]...)
		aligned, err := b.allocateTransportRows(ctx, req, data, candidate)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		c.end = c.start + len(counts)
		after, err := c.demandDivisor(ctx, b.flowGraph, candidate, aligned)
		if err != nil {
			return nil, nil, err
		}
		if after.split || after.size != size || after.surplus != before.surplus || exact.Cmp(after.imbalance, before.imbalance) >= 0 {
			continue
		}
		message := fmt.Sprintf("配方%d保留%d台机器和原容量组%v，按联产内需整分为%v，已复核全内耗物料的消费行和两端分流压力", first.info.RecipeID, first.info.MachineCount, c.groups, counts)
		if c.check >= 0 {
			b.logistics.Checks[c.check].Message = message
		} else {
			appendUniqueRuleChecks(b, LogisticsCheck{RuleID: "co-product-row-alignment", Status: "passed", Message: message})
		}
		b.alignedCoProductRows = c.gradeLimit != nil
		return candidate, aligned, nil
	}
	return rows, parts, nil
}
