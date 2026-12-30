package build

// 文件职责：在大厂配送候选内识别单原料单产物工序，按带、箱臂和实物列上限联合拆排。
// 使用：普通自动球面与获准扩带的密铺赤道中心。边界：仅增加一次候选，原工序、物料图、装备和失败回退保持不变。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// distributorRailGroup 职责：标识进出料同时闭合的独立试装。使用：排序及回退。边界：不复用其它配送组的成功状态。
const distributorRailGroup = "large-distributor-rails"

// ClosedDistributorRails 职责：确认当前规格专用于两条独占地面带。
// 使用：已通过完整验收时不再拆开刚性单元重做接线精修。边界：带其它布局修饰的规格仍走原装配和精修。
func (spec DistributorCandidateSpec) ClosedDistributorRails() bool {
	return spec.GroupID == distributorRailGroup && spec.LargeField && !spec.Street &&
		(spec.Topology == DistributorDenseBlackbox || spec.Topology == DistributorStandardField) &&
		spec.ProductionPacking == (ProductionPackingOptions{LocalSupplyCells: true})
}

// distributorRailsActive 职责：读取当前装配的独立双轨规格。使用：分行、箱口和装箱。边界：没有候选上下文时保持原行为。
func distributorRailsActive(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	spec, ok := largeDistributorAssembly(ctx)
	return ok && spec.ClosedDistributorRails()
}

// preferDistributorRails 职责：筛选可由单工序双排直接对接两座供需箱的计划。
// 使用：原生窗口及大厂首项排序。边界：多目标、回流、混带、喷涂、监测、缓存与不允许共轨的布局均走原链。
func (input *PreparedInput) preferDistributorRails() bool {
	if input == nil || input.graph == nil || input.dataset == nil || len(input.graph.Edges) != 2 ||
		input.policy != nil && input.policy.separateBelts {
		return false
	}
	req := input.request
	surface := req.SurfaceLayout
	if req.Mode != 2 || req.search == nil || surface == nil || surface.GridSegment != defaultSurfaceGridSegment ||
		len(req.productions) != 1 || req.Setting.EnableFlowMonitor || req.Setting.EnableIntermediateBuffer || req.Setting.UseMixed {
		return false
	}
	// 使用原大厂门槛，少量缺口仍按同物料并行入口估算。低流量的大厂同样可能有许多机排。
	missing := req.search.LargeLayoutThreshold - req.Plan.MachineCount
	if missing > 0 && !parallelFactoryImportsAtLeast(req, missing) {
		return false
	}
	switch req.Density {
	case densityDense:
		choice, ok := densityLatitudeSelectionFor(surface.LatitudeZone)
		if surface.Mode == "planar" || !surface.ExpandAdjacent || !ok || choice.tier != 1 || choice.position != "center" || len(req.search.NativeWindowRows) == 0 {
			return false
		}
	case densityStandard:
		if surface.Mode != "autoTropic" {
			return false
		}
	default:
		return false
	}
	p := req.productions[0]
	if p.facts == nil || p.MachineCount != req.Plan.MachineCount || p.MachineType != 1 && p.MachineType != 2 || p.IncreasePoints != 0 {
		return false
	}
	index, ok := input.dataset.RecipeByID[p.RecipeID]
	if !ok || index < 0 || index >= len(input.dataset.Recipes) {
		return false
	}
	r := input.dataset.Recipes[index]
	if len(r.Items) != 1 || len(r.Results) != 1 || recipeHasMachineRecycle(r) {
		return false
	}
	var intake, delivery bool
	for _, edge := range input.graph.Edges {
		intake = intake || edge.FlowKind == "external-input" && edge.ItemID == r.Items[0]
		delivery = delivery || edge.FlowKind == "target-output" && edge.ItemID == r.Results[0]
	}
	if !intake || !delivery {
		return false
	}
	// 两条轨道中较远的一条跨两格，按真实单机毛流核查，不能用整厂平均净流抵扣。
	capacity := directReserveCapacity(inserterCapacityPerMinute(req.Setting.InserterLv, 2))
	for _, rate := range []materialRate{p.facts.SingleMachineRecipeInputs[r.Items[0]], p.facts.SingleMachineGrossOutputs[r.Results[0]]} {
		if !exact.IsPositive(rate) || exact.Cmp(rate, capacity) > 0 {
			return false
		}
	}
	return true
}

// distributorRailCounts 职责：按单面带宽、箱臂的共同余量和实际双排容量决定机排数。
// 使用：同一库存两侧各供一个双排。边界：不跨物料合并、借用对面运力或提高用户设定的单排上限。
// 逻辑流：1. 校验标准双轨和单机毛流 => 2. 收紧单面容量 => 3. 分配偶数机排并把余数先放在同侧。
func (b *builder) distributorRailCounts(p productionLine, r quant.Recipe) ([]int, error) {
	if len(r.Items) != 1 || len(r.Results) != 1 || p.facts == nil {
		return nil, railLayoutError("缺少单进单出工序事实")
	}
	if plan, ok := planStandardRowTracks(p, r, b.setting, false, false, b.policy); !ok || plan.outerFeed || len(plan.ports) != 2 {
		return nil, railLayoutError("当前工序无法使用两条独立地面带")
	}
	limit, err := productionBeltRowLimit(p, r, b.setting, min(10000, 2*b.setting.productionRowLimit(p.MachineType)))
	if err != nil {
		return nil, err
	}
	peak := exact.Max(p.facts.SingleMachineRecipeInputs[r.Items[0]], p.facts.SingleMachineGrossOutputs[r.Results[0]])
	if !exact.IsPositive(peak) || !exact.IsPositive(b.directBoundaryLaneLimit) {
		return nil, railLayoutError("缺少有效的单机或箱臂毛流")
	}
	limit = min(limit, rateFloorCount(exact.MustQuo(directReserveCapacity(b.directBoundaryLaneLimit), peak)))
	if b.denseMaxSpan > 0 {
		facts, err := loadAssemblyFacts()
		if err != nil {
			return nil, err
		}
		pitch := b.setting.productionRowPitch(p.MachineType, facts.geometry[p.MachineType], b.policy)
		limit = min(limit, 2*(1+int(b.denseMaxSpan/pitch)))
	}
	// 普通双排模板至少需要两列，容量不足时保留原单排候选。
	if limit < 4 {
		return nil, railLayoutError("单面满载不能形成两列双排")
	}
	pairs := (p.MachineCount + 2*limit - 1) / (2 * limit)
	n := 2 * pairs
	base, remain := p.MachineCount/n, p.MachineCount%n
	if base < 4 {
		return nil, railLayoutError("均衡后双排缺少真实机器")
	}
	counts := make([]int, n)
	for i := range counts {
		counts[i] = base
		// 先向每个左侧机排各加一台，再分右侧，避免两侧同时多出半列。
		if i/2+i%2*pairs < remain {
			counts[i]++
		}
	}
	return counts, nil
}

// railLayoutError 职责：拒绝不兼容的局部几何。使用：由原候选重新装配。边界：不改写取消、物料错误或权限不足。
func railLayoutError(message string) error {
	return &blueprint.Error{Code: "GEN_E_DENSITY_LAYOUT", Message: "地面双轨配送：" + message}
}
