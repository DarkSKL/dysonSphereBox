package build

// 文件职责：把大型单工序的带宽、机排、跨栏通道与供电缝作为同一个候选规划。
// 使用：普通自动回归线或密铺原生球面窗口内的独立首试。边界：仅支持双面单进单出行，失败交回原有首试和回退序列。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// directRailFailure 职责：标记同轴机排装配失败。使用：当前候选内。边界：不把该候选的要求视为全局不可满足。
func directRailFailure(msg string) error {
	return &blueprint.Error{Code: "GEN_E_DENSITY_LAYOUT", Message: "同轴机排：" + msg}
}

// directRailsEligible 职责：筛选能使用独立进出料口的单链。使用：首试枚举与装配双检。
// 边界：复用普通或原生大厂窗口、机型、喷涂、回流和监测限制，物料、端口和带宽在排产后再次核实。
func (input *PreparedInput) directRailsEligible() bool {
	if input.standardRailsEligible() {
		return true
	}
	if !input.preferDirectCapacityGrid() || input.geometry.Strategy != "native-window" ||
		input.request.SurfaceLayout.GridSegment != defaultSurfaceGridSegment || len(input.graph.Edges) != 2 {
		return false
	}
	p := input.request.productions[0]
	return denseReferenceSource(p.MachineID) != 0 && p.facts != nil && (p.MachineType == 1 || p.MachineType == 2)
}

// directRailPlan 职责：冻结单条产线的双面几何和容量分组。使用：接入通用物料分配、整场装箱及供电。边界：字段只在创建时赋值。
type directRailPlan struct {
	pair   standardCompactPair
	counts []int
	// latitude 是普通模式允许的单区高度。原生模式使用上层授权的纬带窗口。
	latitude int
	// step 为相邻双面排的周期，poleOffset 是机器中心到排间缝中线的纵向距离。
	step, poleOffset float64
}

// directRailContext 职责：隔离同轴装配计划。使用：当前候选内的调用链。边界：不写入共享请求或缓存。
type directRailContext struct{}

// directRailPlanFrom 职责：取当前候选的同轴装配计划。使用：运输、供电、几何共用。边界：普通候选返回 nil。
func directRailPlanFrom(ctx context.Context) *directRailPlan {
	if ctx == nil {
		return nil
	}
	plan, _ := ctx.Value(directRailContext{}).(*directRailPlan)
	return plan
}

// directRailCounts 职责：在给定排长内用较忙一侧的单机满载毛流分带。使用：先算双面容量上限，再均分尾组。
// 边界：两端都保留 5% 余量；任一侧存在保留余量后仍可合流的两组就交回既有网络，避免为低负载重复铺设长带。
func (b *builder) directRailCounts(p productionLine, r quant.Recipe) ([]int, error) {
	limit, err := productionBeltRowLimit(p, r, b.setting, min(10000, 2*b.setting.productionRowLimit(p.MachineType)))
	if err != nil {
		return nil, err
	}
	input, output := p.facts.SingleMachineRecipeInputs[r.Items[0]], p.facts.SingleMachineGrossOutputs[r.Results[0]]
	belt := b.logistics.beltCapacity
	if !exact.IsPositive(input) || !exact.IsPositive(output) || !exact.IsPositive(belt) {
		return nil, directRailFailure("双向毛流或带宽无效")
	}
	margin := directReserveCapacity(belt)
	limit = min(limit, rateFloorCount(exact.MustQuo(margin, exact.Max(input, output))))
	if limit < 4 {
		return nil, directRailFailure("带宽不足以支持两列相向机器")
	}
	n := (p.MachineCount + limit - 1) / limit
	if n < 2 {
		return nil, directRailFailure("无需跨栏")
	}
	counts := make([]int, n)
	for i := range counts {
		counts[i] = p.MachineCount / n
		if i < p.MachineCount%n {
			counts[i]++
		}
	}
	smallest := exact.Int(int64(counts[n-1] + counts[n-2]))
	if exact.Cmp(exact.Mul(smallest, exact.Min(input, output)), margin) <= 0 {
		return nil, directRailFailure("至少一侧适合共用干线")
	}
	return counts, nil
}

// planDirectRails 职责：从真实槽位、单机分拣能力和参考重复周期建立双面排。使用：装配候选初始化。
// 边界：用户额外排距、臂级和带级均不变，纵向净距留给电塔，仍须逐实体检验。
func (b *builder) planDirectRails(p productionLine, r quant.Recipe) (*directRailPlan, error) {
	counts, err := b.directRailCounts(p, r)
	if err != nil {
		return nil, err
	}
	pair, ok := b.planPairedGroundRails(p, r)
	if !ok {
		return nil, directRailFailure("分拣器或机槽不满足双面进出料")
	}
	rates := [2]materialRate{p.facts.SingleMachineRecipeInputs[r.Items[0]], p.facts.SingleMachineGrossOutputs[r.Results[0]]}
	for _, side := range pair.reach {
		for i, reach := range side {
			if exact.Cmp(rates[i], directReserveCapacity(inserterCapacityPerMinute(b.setting.InserterLv, reach))) > 0 {
				return nil, directRailFailure("分拣器无足够满载余量")
			}
		}
	}
	if b.policy.density == densityDense {
		pair.pitch, err = distributorRailPitch(p.MachineType, b.setting.extraSpace(p.MachineType))
		if err != nil {
			return nil, err
		}
	}
	gap, err := referenceLineSpacing(p.MachineType, 0)
	if err != nil {
		return nil, err
	}
	// 取四分之一格周期，使双轨接口与重复行保持稳定相位。在参考净距外多留 0.35 格试放电塔。
	span := pair.machineY[1] - pair.machineY[0]
	step := math.Ceil((span+gap+.35)*4) / 4
	latitude := 0
	if b.policy.density == densityStandard {
		pair.stagger = pair.standardRailStagger(b.standardTrackStep())
		latitude = standardRailHeight()
		step = standardRailStep(len(counts), latitude, step)
	}
	return &directRailPlan{pair: pair, counts: counts, latitude: latitude, step: step, poleOffset: (step - span) / 2}, nil
}

// assembleDirectRails 职责：按同轴计划装配单个整厂。使用：由候选工作流单独提交或回滚。
// 边界：仍经过规范物料分配、真实球面、占位、交付、供电和物流验收，不修改请求或共用策略。
// 逻辑流：1. 按可用毛能力拆组 => 2. 为各组创建独占双轨 => 3. 同纬装箱和接线 => 4. 对成品路径复查方向。
func (b *builder) assembleDirectRails(ctx context.Context, input *PreparedInput) error {
	if !input.directRailsEligible() {
		return directRailFailure("当前工序或窗口不适用")
	}
	req := input.request
	p := req.productions[0]
	r, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil {
		return err
	}
	plan, err := b.planDirectRails(p, r)
	if err != nil {
		return err
	}
	ctx = context.WithValue(ctx, directRailContext{}, plan)
	b.connectedGlobalPower, b.denseSpatial, b.connectedCompactBelts = true, true, true
	b.generationCtx = ctx
	policy := *b.policy
	policy.connectedRows.serialInputs = true
	b.policy = &policy
	rows, err := b.planTransportRows(ctx, req, input.dataset)
	if err != nil {
		return err
	}
	if len(rows) != len(plan.counts) || len(b.transportRoutes) != 2*len(rows) || b.denseMaterialNetworks != nil {
		return directRailFailure("缺少独占供需端")
	}
	units, err := b.assembleDirectRailUnits(ctx, rows, plan)
	if err != nil {
		return err
	}
	for _, route := range b.transportRoutes {
		if route.from == nil && route.to != nil && route.edge.FlowKind == "external-input" && route.inputRole == recipeInputRole && route.edge.ItemID == r.Items[0] {
			route.end = route.to.inputs[route.edge.ItemID]
			if route.end == nil {
				return directRailFailure("缺少原料轨道")
			}
		} else if route.from == nil || route.to != nil || route.edge.FlowKind != "target-output" || route.start == nil || route.edge.ItemID != r.Results[0] {
			return directRailFailure("出口并非目标独占")
		}
	}
	if err = b.gridDirectRailUnits(ctx, units, req.SurfaceLayout, plan); err != nil {
		return err
	}
	b.standardPairColumns = true
	b.zones = planZones(req.Plan)
	b.previewCheckpoint("layout")
	if err = b.connectedLayoutFloor(ctx, req, false); err != nil {
		return err
	}
	if err = b.completePreparedConnected(ctx, req); err != nil {
		return err
	}
	for _, route := range b.transportRoutes {
		if !directRailMonotone(route) {
			return directRailFailure("成品带偏离预留轴线")
		}
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "direct-parallel-rails", Status: "passed", Message: fmt.Sprintf("%d 组双面排各有一对独占直线进出料通道", len(units))})
	return ctx.Err()
}

// assembleDirectRailUnits 职责：沿用同一套实物槽位和两条地面轨创建各双面排。使用：固定整场坐标前。
// 边界：暂缓单排供电，随后恢复用户设置并在全场统一求解；尾部奇数单机按真实单排登记。
func (b *builder) assembleDirectRailUnits(ctx context.Context, rows []*transportRow, plan *directRailPlan) ([]denseSpatialUnit, error) {
	noPower := false
	original := b.setting.NeedPower
	b.setting.NeedPower = &noPower
	defer func() { b.setting.NeedPower = original }()
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil, err
	}
	units := make([]denseSpatialUnit, 0, len(rows))
	for i, row := range rows {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if row.count != plan.counts[i] || row.count < 2 || len(row.outputs) != 1 {
			return nil, directRailFailure("机排不完整")
		}
		b.owner = row.owner
		begin := len(b.all)
		row.line, err = b.buildStandardCompactPair(row.info, row.recipe, row.count, plan.pair)
		if err != nil {
			return nil, err
		}
		if b.policy.density == densityDense {
			for j, m := range row.line.machines {
				m.densityPattern = "paired-rows"
				if j >= row.count/2*2 {
					m.densityPattern = "single-row"
				}
			}
		}
		if _, err = b.finishMachineTracks(row.line, facts.geometry[row.info.MachineType], 1, i, i == len(rows)-1, begin); err != nil {
			return nil, err
		}
		item, feed := row.recipe.Items[0], row.line.inputs[0][0]
		row.inputs[item] = feed
		row.inputStubs[item] = []*placed{feed}
		if err = b.attachFilteredOutputs(row); err != nil {
			return nil, err
		}
		units = append(units, denseSpatialUnit{row: row, entities: b.all[begin:]})
	}
	return units, nil
}
