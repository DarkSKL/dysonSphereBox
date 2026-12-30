package build

// 文件职责：在普通直连允许的自动回归线布局内，以实际双面机排和独立进出端布置同纬通道。
// 使用：仅供共享行首试。边界：保持普通节距、真实槽位、供电和单区定位，不能借用原生扩带或密铺豁免。

import (
	"context"
	"math"
)

// standardRailsEligible 职责：筛选大厂中的普通单料直连，复用现有大厂规模与多带外供的下界。
// 使用：枚举和装配各复核一次。边界：多工序、附件、强制分带、回流、特殊选区和自定义星球仍走原候选。
func (input *PreparedInput) standardRailsEligible() bool {
	if input == nil || input.policy == nil || input.policy.density != densityStandard || input.geometry.Strategy != "strict" ||
		input.dataset == nil || input.graph == nil || len(input.graph.Edges) != 2 || input.policy.separateBelts ||
		input.policy.lineAssembly.branchSingleRow || !input.policy.lineAssembly.reverseOutputRows {
		return false
	}
	req := input.request
	layout := req.SurfaceLayout
	if req.Mode != 1 || req.Density != densityStandard || req.search == nil || req.search.LargeLayoutThreshold < 1 ||
		layout == nil || layout.polarRoot || layout.Mode != "autoTropic" || layout.GridSegment != defaultSurfaceGridSegment ||
		len(req.productions) != 1 || len(req.Plan.RawInputs) != 1 || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor ||
		!parallelFactoryImportsAtLeast(req, max(2, req.search.LargeLayoutThreshold-req.Plan.MachineCount)) {
		return false
	}
	p := req.productions[0]
	r, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil || p.MachineCount != req.Plan.MachineCount || p.facts == nil || (p.MachineType != 1 && p.MachineType != 2) || !densePairRecipe(p, r) {
		return false
	}
	var intake, delivery bool
	for _, edge := range input.graph.Edges {
		intake = intake || edge.FlowKind == "external-input" && edge.ItemID == r.Items[0]
		delivery = delivery || edge.FlowKind == "target-output" && edge.ItemID == r.Results[0]
	}
	return intake && delivery
}

// standardRailHeight 职责：取自动回归线策略可用的最长单一纬带。
// 使用：普通行阵装箱前。边界：同一候选必须落在单区内，完整球面校验仍以最终实体为准。
func standardRailHeight() int {
	available := 0
	for _, band := range surfaceLatitudeBands(defaultSurfaceGridSegment) {
		available = max(available, band.high-band.low+1)
	}
	return available
}

// standardRailStep 职责：在原行距能提供的全部整数相位耗尽时，多留出一条跨栏通道。
// 使用：排间供电与进出料轴共同选用。边界：只能加宽行距，不能压窄机器间隙或截短末排。
func standardRailStep(count, available int, step float64) float64 {
	cols := int(math.Floor(step))
	if cols > 0 && directRailHeight((count+cols-1)/cols, cols, step) > available {
		return math.Ceil(step)
	}
	return step
}

// standardRailStagger 职责：计算同轴普通厂北排的横移，使两条轨道上的相邻取放点恰好均分机器节距。
// 使用：仅在真实节距的一半能直接连带、两侧取放点同向偏差相等时允许。边界：若两条轨道不能同时受益或未对齐细格则维持对排。
// 逻辑流：1. 投影现有槽位 => 2. 在进料和产出两轨分别求半节距偏移 => 3. 核实没有额外中间带节。
func (plan standardCompactPair) standardRailStagger(maxStep float64) float64 {
	const d = standardPairDivisions
	half := plan.pitch / 2
	if half <= 0 || half > maxStep || math.Round(half*d) != half*d {
		return 0
	}
	var offset float64
	for track := range plan.geometry.south {
		south := math.Round(plan.geometry.south[track].x*d) / d
		north := math.Round(plan.geometry.north[track].x*d) / d
		shift := half + south - north
		if shift <= 0 || shift >= half || half+shift <= maxStep || track > 0 && offset != shift {
			return 0
		}
		offset = shift
	}
	return offset
}

// standardRailClearance 职责：从原型节距与接头相位推导跨栏净空。使用：普通同轴布局。
// 边界：横向错位不能侵占前一栏尾机，跨栏的坡度和净空仍按真实球面验收。
func (plan standardCompactPair) standardRailClearance() float64 {
	// 普通行保持原节距。尾部至下一栏入口为下降坡保留一个机器节距、两侧错位和一格地面接头。
	clearance := math.Ceil(plan.pitch) + 1
	if plan.stagger > 0 {
		// 错位后的进出料端同列，两者所在的中央轨各占半格相位。
		clearance += math.Abs(plan.railY[1] - plan.railY[0])
	}
	return clearance
}

// gridStandardRails 职责：同一工序按列错开进出端，每一列内部共用步距。
// 使用：在普通布局定位前整块平移。边界：不伸缩设备、传送带或分拣器，不能跨越本轮可用纬高。
func (b *builder) gridStandardRails(ctx context.Context, units []denseSpatialUnit, plan *directRailPlan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	lo, hi := bounds(b.all)
	grid := b.chooseDirectRailGrid(len(units), plan.latitude, hi.x-lo.x, plan.step, plan.pair.standardRailClearance())
	if grid.rows == 0 {
		return directRailFailure("当前单区纬度预算不足")
	}
	for i, u := range units {
		if err := ctx.Err(); err != nil {
			return err
		}
		col, row := i/grid.rows, i%grid.rows
		x := float64(col) * grid.pitch
		y := math.Ceil(-lo.y) + float64(row)*plan.step + float64(col)
		shift(u.entities, x, y, 0)
	}
	return nil
}
