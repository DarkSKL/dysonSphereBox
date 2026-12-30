package build

// 文件职责：将同一接收行来自两条供给行的贡献按可用设备比例重排。
// 使用：机排和整机独供已定，物理路线尚未生成。边界：保留每个源行、接收行及规范边的原始总流量，失败时不改原数组。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// consumerSupplyPair 职责：跟踪同一物料两条源行的份额。使用：源行只按原顺序读取。边界：每个 owner 独立计量。
type consumerSupplyPair struct {
	// source 职责：定位两条相邻的供给行。使用：索引为 source 与 source+1。边界：只允许生产归属相同的相邻两行。
	source int
	// fraction 职责：记录第一行应分担的占比。使用：第二行取精确余数。边界：两行机器均超过零台。
	fraction materialRate
	// assigned 职责：核对按接收端分摊后的第一行出货。使用：原额加、分摊额减。边界：非零表示重排不等价。
	assigned materialRate
}

// balanceConsumerSupply 职责：合并同一规范边同一接收行的贡献，再按两条源行的额定能力重分。
// 使用：只处理已有的一对源行，不遍历所有源宿组合。边界：约束检查失败返回 nil，不能修改候选间共享的份额数组。
// 逻辑流：1. 读取原始行贡献 => 2. 逐口合并并在两条源行间等比例分配 => 3. 精确复核出货和单带容量。
func balanceConsumerSupply(rows []*transportRow, parts []transportRowAllocation, pairs map[int]*consumerSupplyPair, graph *quant.FlowGraph, capacity materialRate) []transportRowAllocation {
	if len(pairs) == 0 {
		return parts
	}
	type receive struct{ edge, to int }
	offsets := make(map[receive]int)
	out := make([]transportRowAllocation, 0, len(parts))
	for _, part := range parts {
		if part.from < 0 {
			out = append(out, part)
			continue
		}
		pair := pairs[rows[part.from].owner]
		if pair == nil {
			out = append(out, part)
			continue
		}
		if part.to < 0 || part.role != recipeInputRole || part.from < pair.source || part.from > pair.source+1 {
			return nil
		}
		if part.from == pair.source {
			pair.assigned = exact.Add(pair.assigned, part.rate)
		}
		key := receive{part.edge, part.to}
		if offset, ok := offsets[key]; ok {
			out[offset].rate = exact.Add(out[offset].rate, part.rate)
			continue
		}
		offsets[key] = len(out)
		part.from = pair.source
		out = append(out, part)
		part.from++
		out = append(out, part)
	}
	// 第一条取精确比例，第二条取剩余，接收端额不变。第一条与原总量相等时，第二条也守恒。
	for _, index := range offsets {
		a, b := &out[index], &out[index+1]
		pair := pairs[rows[a.from].owner]
		total := a.rate
		a.rate = exact.Mul(total, pair.fraction)
		b.rate = exact.Sub(total, a.rate)
		if !exact.IsPositive(a.rate) || !exact.IsPositive(b.rate) {
			return nil
		}
		pair.assigned = exact.Sub(pair.assigned, a.rate)
	}
	for _, pair := range pairs {
		if exact.Sign(pair.assigned) != 0 {
			return nil
		}
	}
	if err := verifyTransportAllocationCapacity(graph, rows, out, capacity); err != nil {
		return nil
	}
	return out
}
