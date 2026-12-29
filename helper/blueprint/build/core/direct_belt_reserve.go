package build

// 文件职责：在直连单一转换中比较已有机器分排和额定运力保留方案。
// 使用：通过真实毛流的硬校验后做二次分排；边界：不动机器数、档位，备用独立行不变。

import (
	"slices"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// reserveNumerator、reserveDenominator 职责：定义额定带爪运力的 95% 参考线；使用：只在不改变档位的直连候选中比较；边界：实际验收仍基于已配置的额定能力。
const reserveNumerator, reserveDenominator = 19, 20

// directReserveCapacity 职责：计算带速折减后的比较基准；使用：制造组与整排共享外供；边界：不改动原始运力。
func directReserveCapacity(capacity materialRate) materialRate {
	return exact.Mul(capacity, exact.Frac(reserveNumerator, reserveDenominator))
}

// preferDirectBeltGroups 职责：单料机器行在目标负荷接近满带时重分容量组；使用：精确需求按配置台数均分；边界：不增加任一行的最大机器数，不改其他拓扑和监测设置。
// 逻辑流：1. 复核单机毛输入输出 => 2. 按精确利用率计算带宽阈值 => 3. 一般候选最多增加一排，独立的大型整排布局按同一余量重分全部机器。
func (b *builder) preferDirectBeltGroups(p productionLine, r quant.Recipe, counts []int) []int {
	if !preferDirectHeadroom(b.policy, b.setting, p) || p.MachineType == 6 || p.facts == nil || p.MachineCount < 2 || len(counts) == 0 || len(r.Items) != 1 || len(r.Results) != 1 || recipeHasMachineRecycle(r) || b.logistics == nil {
		return counts
	}
	capacity := b.logistics.beltCapacity
	in, out := p.facts.SingleMachineRecipeInputs[r.Items[0]], p.facts.SingleMachineGrossOutputs[r.Results[0]]
	if !exact.IsPositive(in) || !exact.IsPositive(out) {
		return counts
	}
	peak := exact.Max(in, out)
	if !exact.IsPositive(capacity) || !exact.IsPositive(p.facts.ExactMachineCount) {
		return counts
	}
	load := exact.Mul(peak, p.facts.ExactMachineCount)
	allowed := exact.Mul(capacity, exact.Frac(int64(p.MachineCount)*reserveNumerator, reserveDenominator))
	largest := slices.Max(counts)
	if exact.Cmp(exact.Mul(load, exact.Int(int64(largest))), allowed) <= 0 {
		return counts
	}
	limit := rateFloorCount(exact.MustQuo(allowed, load))
	if limit < 1 {
		return counts
	}
	groups := (p.MachineCount + limit - 1) / limit
	if groups != len(counts)+1 && !b.directCapacityGrid() || len(counts) == 1 && b.dividedDirectOutput(r.Results[0]) {
		return counts
	}
	result := make([]int, groups)
	// 密铺压缩多排前段时，只有单一去向不会引入新的争料分支。
	// 从单排开始或同时喂给多个工序时，短而均衡的行保留相近的到货能力。
	if b.policy.density == densityDense && len(counts) > 1 && !b.dividedDirectOutput(r.Results[0]) {
		for i := range result {
			result[i] = min(limit, p.MachineCount-i*limit)
		}
		return result
	}
	for i := range result {
		result[i] = p.MachineCount / groups
		if i < p.MachineCount%groups {
			result[i]++
		}
	}
	return result
}

// dividedDirectOutput 职责：判断供给的物料是否流向多个去处；使用：拆分前避免引入额外交叉供料；边界：缺少规范流图时视为存在分流风险。
func (b *builder) dividedDirectOutput(item int) bool {
	if b.flowGraph == nil {
		return true
	}
	seen := ""
	for i := range b.flowGraph.Edges {
		edge := &b.flowGraph.Edges[i]
		if edge.ItemID != item || edge.FlowKind == "external-input" {
			continue
		}
		if edge.TargetNodeID == "" || seen != "" && seen != edge.TargetNodeID {
			return true
		}
		seen = edge.TargetNodeID
	}
	return seen == ""
}
