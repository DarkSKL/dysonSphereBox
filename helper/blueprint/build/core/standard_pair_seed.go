package build

// 文件职责：普通全厂只含一条独立生产线且共轨单列明显越出纬带时，在首轮就比较双面分栏。
// 使用：规划已有共享行和统一补电规格，实际机型、槽位及带宽已能确定行数。
// 边界：不修改基线的列高、物料、供电、用户档位及任一旧候选。是否真实分栏仍由实体试摆决定。

import "context"

// needsStandardColumns 职责：比较两侧机器中心跨度之和与可用的最长纬带。
// 使用：沿用满载单带和原行长上限得到的独立生产排。边界：这里只定候选次序，真实行距和端口净空不得由估值代替。
func (plan standardCompactPair) needsStandardColumns(groups []int, latitude int) bool {
	if latitude <= 0 || len(groups) < 2 || len(groups) > latitude {
		return false
	}
	// 一条机排至少占用两侧机器间的垂直距离。只有末排一台时，不把未放置的第二侧计入跨度。
	full := 0
	for _, n := range groups {
		if n <= 0 {
			return false
		}
		if n > 1 {
			full++
		}
	}
	return float64(full)*(plan.machineY[1]-plan.machineY[0]) > float64(latitude)
}

// planStandardColumnsFirst 职责：为高于单区的独立产线补充一个可在整厂寻路前确定通道的分栏规格。
// 使用：直连首轮按既有共享行规格的高度试装。边界：原生窗口、密铺、设施和联产不派发，所有旧规格按原序保留。
// 逻辑流：1. 确认已有共享行许可 => 2. 根据真实物料和原型重算带宽分组 => 3. 只有单列跨度超过纬带时才提前试排。
func planStandardColumnsFirst(ctx context.Context, input *PreparedInput, assembly *builder, base []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	req := input.request
	layout := req.SurfaceLayout
	if req.Mode != 1 || req.Density != densityStandard || len(req.productions) != 1 || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor ||
		layout == nil || layout.Mode != "autoTropic" || layout.GridSegment != defaultSurfaceGridSegment || input.geometry.Strategy == "native-window" || !input.CanPairStandardRows() {
		return base
	}
	var seed ConnectedCandidateSpec
	for _, v := range base {
		if v.SpatialRows && v.GlobalPower && v.Limit > 0 {
			seed = ConnectedCandidateSpec{Limit: v.Limit, GlobalPower: true, SpatialRows: true, ProductionPacking: ProductionPackingOptions{StandardPairedRows: true}}
			break
		}
	}
	if seed.Limit <= 0 {
		return base
	}
	p := req.productions[0]
	r, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil {
		return base
	}
	// 试算不建立任何实体，也不改变后续原装配器的候选上下文。
	probe := *assembly
	probe.generationCtx = seed.ProductionPacking.apply(ctx)
	probe.denseSpatial = true
	plan, ok := probe.planStandardCompactPair(p, r)
	if !ok {
		return base
	}
	groups, err := probe.connectedCapacityGroups(p, r, densityStandard, false)
	if err != nil {
		return base
	}
	groups = probe.preferDirectBeltGroups(p, r, groups)
	latitude := 0
	for _, band := range surfaceLatitudeBands(layout.GridSegment) {
		latitude = max(latitude, band.high-band.low+1)
	}
	if !plan.needsStandardColumns(groups, latitude) {
		return base
	}
	return append([]ConnectedCandidateSpec{seed}, base...)
}

// withPowerMargin 职责：优先让分栏两侧与纬带边缘各留一个行距，避免台区边缘耗电点没有可落塔的空隙。
// 使用：只调整试排的可用高度，不拉大实际机排间距。边界：保留可用单列，较窄的试算不能分栏时仍检查原高度。
func (strip standardPairStrip) withPowerMargin(limit float64, policy *LayoutShapePolicy) (standardPairGrid, bool) {
	if strip.step > 0 && strip.capacity > 2*strip.step {
		if inner := float64(strip.capacity - 2*strip.step); inner < limit {
			if grid, ok := strip.layout(inner, policy); ok {
				return grid, true
			}
		}
	}
	return strip.layout(limit, policy)
}
