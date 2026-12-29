package build

// 文件职责：在建立机排端口之前，用规范供需边评估连续机器组的联产拆行。
// 使用：已有余料出口且存在内需的多产物设备，可以在相同单带容量组内比较短排和连排。
// 边界：不改变机器总数、用户行上限或精确流量。该步骤只选择物理分组，实际配送仍按整网重新分配并完整终检。

import (
	"context"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// chooseCoProductRows 职责：比较联产输出的整行匹配程度。使用：只在通道候选中试用相邻两段的跨度。边界：不越过原始单带容量分组，不改专用供料和分区。
// 逻辑流：1. 识别余料与下游共用的物料 => 2. 在原容量组内按模板重排 => 3. 仅在预期分流失衡下降时采用。
func (b *builder) chooseCoProductRows(ctx context.Context, owner int, p productionLine, r quant.Recipe, capacityGroups, spatial []int) ([]int, error) {
	var source string
	for _, node := range b.flowGraph.Nodes {
		if node.Kind == "production" && node.ProductionIndex == owner {
			source = node.ID
			break
		}
	}
	if source == "" {
		return spatial, nil
	}
	// 一个物料同时供应多个工序时，实际优先级可以改变切点，须先证明重排后有等量整行可用。
	var product int
	var multiple bool
	for _, v := range p.Outputs {
		leftover := false
		sinks := 0
		for _, e := range b.flowGraph.Edges {
			if e.SourceNodeID != source || e.ItemID != v.ItemID {
				continue
			}
			if e.FlowKind == "leftover" {
				leftover = true
			}
			if e.FlowKind == "internal" {
				sinks++
			}
		}
		if leftover && sinks > 0 {
			multiple = sinks > 1
			if product != 0 {
				return spatial, nil
			}
			product = v.ItemID
		}
	}
	if product == 0 {
		return spatial, nil
	}
	alternative, err := b.layoutSpatialRows(p, r, capacityGroups, 2*b.denseMaxSpan)
	if err != nil || len(alternative) >= len(spatial) {
		return spatial, nil
	}
	if multiple {
		ok, err := b.matchesLargeCoProductBranch(source, product, p, spatial, alternative)
		if err != nil || !ok {
			return spatial, err
		}
	}
	before, err := coProductRowPressure(ctx, b.flowGraph, source, p, product, spatial)
	if err != nil || before <= .5 {
		return spatial, err
	}
	after, err := coProductRowPressure(ctx, b.flowGraph, source, p, product, alternative)
	if err != nil {
		return nil, err
	}
	if after+1e-6 < before {
		return alternative, nil
	}
	return spatial, nil
}

// matchesLargeCoProductBranch 职责：识别余料本身跨多条带且能为最大内需提供等量整行的多去向联产。
// 使用：直连密铺机排分配前过筛。边界：所有其余内需之和须可放入另一行，最终取放与供料份额仍由实际接线及全网核验决定。
// 逻辑流：1. 按规范边汇总余料和各内需 => 2. 验证原行不能单独承接最大内需 => 3. 新行统一达到该内需且保持余料容量。
func (b *builder) matchesLargeCoProductBranch(source string, product int, p productionLine, before, after []int) (bool, error) {
	// 与 allocateTransportRows 采用同一精确单带容量。设施、集装和独立缓存不套用直连规则。
	if b.policy == nil || b.policy.mode != 1 || b.policy.density != densityDense || b.directBoundaryUnits != nil ||
		b.setting.UseMixed || b.setting.StationInputPilerLevel > 1 || b.setting.EnableIntermediateBuffer ||
		b.logistics == nil || !exact.IsPositive(b.logistics.beltCapacity) || p.MachineCount <= 0 || len(after) < 2 {
		return false, nil
	}
	output := p.netOutputs[product]
	if !exact.IsPositive(output) {
		return false, nil
	}
	leftover, internal, largest := exact.Zero(), exact.Zero(), exact.Zero()
	for _, e := range b.flowGraph.Edges {
		if e.SourceNodeID != source || e.ItemID != product {
			if e.FlowKind == "leftover" {
				return false, nil
			}
			continue
		}
		rate, err := quant.FlowEdgeExactRate(e)
		if err != nil {
			return false, err
		}
		switch e.FlowKind {
		case "leftover":
			leftover = exact.Add(leftover, rate)
		case "internal":
			internal = exact.Add(internal, rate)
			largest = exact.Max(largest, rate)
		default:
			return false, nil
		}
	}
	if exact.Cmp(leftover, b.logistics.beltCapacity) <= 0 || exact.Cmp(exact.Add(leftover, internal), output) != 0 ||
		exact.Cmp(exact.Sub(internal, largest), largest) > 0 {
		return false, nil
	}
	// 只有新行正好匹配最大需求且原行都装不下时，才允许继续比较分流压力。
	for _, n := range before {
		if n >= after[0] {
			return false, nil
		}
	}
	for _, n := range after[1:] {
		if n != after[0] {
			return false, nil
		}
	}
	row := exact.Mul(output, exact.Frac(int64(after[0]), int64(p.MachineCount)))
	return exact.Cmp(row, largest) == 0, nil
}

// coProductRowPressure 职责：按原顺序把每个输出分配到实际供给行。使用：记录同一内部需求被切到多行的最小份额。边界：逐项使用精确量决定行界，只在预排比较时输出浮点值，不作保证交付的结论。
func coProductRowPressure(ctx context.Context, graph *quant.FlowGraph, source string, p productionLine, product int, counts []int) (float64, error) {
	sum := 0.
	output := p.netOutputs[product]
	if !exact.IsPositive(output) {
		return 0, nil
	}
	line := 0
	pending := exact.Int(0)
	for _, e := range graph.Edges {
		if e.SourceNodeID != source || e.ItemID != product {
			continue
		}
		demand, err := quant.FlowEdgeExactRate(e)
		if err != nil {
			return 0, err
		}
		left, smallest, parts := demand, demand, 0
		for exact.IsPositive(left) {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			if !exact.IsPositive(pending) {
				if line >= len(counts) {
					return 0, nil
				}
				pending = exact.Mul(output, exact.Frac(int64(counts[line]), int64(p.MachineCount)))
				line++
			}
			take := exact.Min(pending, left)
			smallest = exact.Min(smallest, take)
			parts++
			pending, left = exact.Sub(pending, take), exact.Sub(left, take)
		}
		if e.FlowKind == "internal" && parts > 1 {
			sum += max(0, 1-exact.Float64(exact.MustQuo(smallest, demand))*float64(parts))
		}
	}
	return sum, nil
}
