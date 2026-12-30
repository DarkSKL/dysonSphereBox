package build

// 文件职责：为大型球面配送黑盒组织可先试算的地面机排和有限装箱策略。
// 使用：配送候选枚举、装配及球面窗口排序；边界：复用原容量、产量与终检，小厂沿用原搜索。

import (
	"context"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// largeDistributorFieldKey 职责：传递大厂几何策略；使用：单候选装配；边界：生命周期仅限该候选。
type largeDistributorFieldKey struct{}

// largeDistributorAssembly 职责：读取当前候选装箱策略；使用：机器行和装箱；边界：缺省沿用原策略。
func largeDistributorAssembly(ctx context.Context) (DistributorCandidateSpec, bool) {
	field, ok := ctx.Value(largeDistributorFieldKey{}).(DistributorCandidateSpec)
	return field, ok
}

// largeDistributorField 职责：识别适用优先组的大型配送厂；使用：枚举及装配资格检查；边界：不插入极区或高纬小厂候选。
func largeDistributorField(input *PreparedInput) bool {
	req := input.request
	if req.Mode != 2 || req.search == nil || req.SurfaceLayout == nil || req.SurfaceLayout.Mode == "planar" {
		return false
	}
	if req.Plan.MachineCount < req.search.LargeLayoutThreshold && !input.preferDistributorSupplyCells() && !input.preferDistributorRails() {
		return false
	}
	if req.Density == densityStandard {
		return req.SurfaceLayout.Mode == "autoTropic"
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	return ok && selection.tier <= 3 && req.SurfaceLayout.polarRoot && input.geometry.ExpandAdjacent
}

// DistributorRecoveryEligible 职责：识别需并行供送同一种原料的大型普通球面配送；
// 使用：独立保险分支的请求级资格；边界：只读取冻结计划与所选装备，不改变高低纬合法窗口。
func (input *PreparedInput) DistributorRecoveryEligible() bool {
	if input == nil || input.graph == nil {
		return false
	}
	req := input.request
	layout := req.SurfaceLayout
	if req.Mode != 2 || req.Density != densityStandard || req.search == nil ||
		req.Plan.MachineCount < req.search.LargeLayoutThreshold || layout == nil ||
		layout.Mode == "planar" || layout.GridSegment != 200 {
		return false
	}
	belt, err := transport.BeltCapacityRat(req.Setting.BeltLv)
	if err != nil {
		return false
	}
	arm, err := transport.InserterCapacityRat(req.Setting.InserterLv, 1)
	if err != nil {
		return false
	}
	capacity := exact.Min(belt, exact.Mul(exact.Int(3), arm))
	byItem := make(map[int]materialRate)
	for _, edge := range input.graph.Edges {
		if edge.FlowKind != "external-input" {
			continue
		}
		rate, err := quant.FlowEdgeExactRate(edge)
		if err != nil {
			return false
		}
		byItem[edge.ItemID] = exact.Add(byItem[edge.ItemID], rate)
	}
	for _, rate := range byItem {
		if exact.Cmp(rate, capacity) > 0 {
			return true
		}
	}
	return false
}

// distributorRecoverySpecs 职责：派生一份已配置普通全场策略的局部供给与相向双排组合；
// 使用：严格选区保险；边界：不借用行阵或紧凑大厂的额外几何，不省略正常列表或改写用户容量。
func distributorRecoverySpecs(input *PreparedInput, options DistributorSearchOptions) ([]DistributorCandidateSpec, error) {
	if !input.DistributorRecoveryEligible() || len(options.Standard) == 0 {
		return nil, distributorSpecError("当前选区没有合资格的普通配送保险种子")
	}
	const group = "standard-field-recovery"
	spec := distributorStrategySpec(DistributorCandidateSpec{
		ID:       group + "/0",
		GroupID:  group,
		Topology: DistributorStandardField,
		Recovery: true,
		ProductionPacking: ProductionPackingOptions{
			LocalSupplyCells:   true,
			StandardPairedRows: true,
		},
	}, options.Standard[0])
	if err := validateDistributorSpec(input, spec); err != nil {
		return nil, err
	}
	if input.preferDistributorRails() {
		// 同一严格窗口内先核验闭合双轨，失败时仍允许原保险布局独立完成。
		rail := distributorRailCandidate(largeDistributorSeed(DistributorStandardField))
		rail.Recovery, rail.ID = true, distributorRailGroup+"/0"
		if err := validateDistributorSpec(input, rail); err != nil {
			return nil, err
		}
		spec.Fallback = afterDistributorLead(rail.GroupID)
		return []DistributorCandidateSpec{rail, spec}, nil
	}
	return []DistributorCandidateSpec{spec}, nil
}

// distributorSupplyGroup 职责：标识追加的局部供给试装组。
// 使用：保留旧主组的工序网派生资格。边界：只描述调度依赖，不决定几何或规则验收。
const distributorSupplyGroup = "large-distributor-supply"

// afterDistributorLead 职责：建立首项无解后的回退条件。
// 使用：已有组紧跟新增的局部供给组时允许其任意真实失败触发。边界：旧组间的设施排除规则保持不变。
func afterDistributorLead(group string) DistributorFallback {
	fallback := distributorFallback([]string{group})
	if group == distributorSupplyGroup || group == distributorDeliveryGroup || group == distributorRailGroup {
		fallback.ExcludedFailureCode = ""
	}
	return fallback
}

// originalDistributorPrimary 职责：识别新增供给首项前已有的主组。
// 使用：仅为原主组派生完整工序网。边界：不提升原本就有依赖的街道或地面备用组。
func originalDistributorPrimary(spec DistributorCandidateSpec) bool {
	after := spec.Fallback.AfterGroups
	return len(after) == 0 || len(after) == 1 && (after[0] == distributorSupplyGroup || after[0] == distributorRailGroup)
}

// largeDistributorSeed 职责：复用已有的大厂初始参数。使用：原优先组和同窗保险。边界：只适用于普通或密铺独立黑盒。
func largeDistributorSeed(topology DistributorTopology) DistributorCandidateSpec {
	lead := DistributorCandidateSpec{Topology: topology, GroupID: "large-distributor-field", LargeField: true, Scale: 1.2, Order: 3}
	lead.Ground = topology == DistributorDenseBlackbox
	if !lead.Ground {
		lead.LatitudeFactor = .74
	}
	return lead
}

// distributorRailCandidate 职责：从同密度大厂策略派生双轨试装。使用：严格保险和常规候选。边界：不改变设备或许可纬度。
func distributorRailCandidate(lead DistributorCandidateSpec) DistributorCandidateSpec {
	lead.GroupID = distributorRailGroup
	lead.ProductionPacking.LocalSupplyCells = true
	return lead
}

// prioritizeLargeDistributor 职责：先试有限的大厂独立机排，失败时恢复原组；使用：候选规格验证前；边界：仅启用现有密度的黑盒，不覆盖显式禁用的拓扑。
func prioritizeLargeDistributor(input *PreparedInput, specs []DistributorCandidateSpec) []DistributorCandidateSpec {
	if !largeDistributorField(input) {
		return specs
	}
	for _, spec := range specs {
		if spec.Topology != DistributorStandardField && (spec.Topology != DistributorDenseBlackbox || spec.Street || spec.Ground) {
			continue
		}
		lead := largeDistributorSeed(spec.Topology)
		front := largeDistributorLeadingSpecs(input, lead, specs)
		if input.preferDistributorRails() {
			rail := distributorRailCandidate(lead)
			if input.request.Plan.MachineCount < input.request.search.LargeLayoutThreshold && !input.preferDistributorSupplyCells() {
				// 只因双轨资格达到门槛时，失败应直接恢复原普通候选。
				front = []DistributorCandidateSpec{rail}
			} else {
				front[0].Fallback = afterDistributorLead(rail.GroupID)
				front = append([]DistributorCandidateSpec{rail}, front...)
			}
		}
		for i := range specs {
			if len(specs[i].Fallback.AfterGroups) == 0 {
				specs[i].Fallback = afterDistributorLead(front[len(front)-1].GroupID)
			}
		}
		return append(front, specs...)
	}
	return specs
}

// preferDistributorSupplyCells 职责：识别需要多带并行供料的单工序密铺大厂。
// 使用：原生窗口顺序和地面机排首项共享条件。边界：只使用允许扩带的赤道中心，不改变配方、带宽或选区。
func (input *PreparedInput) preferDistributorSupplyCells() bool {
	req := input.request
	if req.Mode != 2 || req.Density != densityDense || req.SurfaceLayout == nil || !req.SurfaceLayout.ExpandAdjacent ||
		req.SurfaceLayout.Mode == "planar" || req.search == nil || len(req.productions) != 1 ||
		len(req.search.NativeWindowRows) == 0 || denseAdjacentIdealRows(input.nativeWorkload) < req.search.NativeWindowRows[0] {
		return false
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	// 每股并行原料至少多出一个带入口。按最大单物料的最少入口数估算装配负担，
	// 不改变真实机器数，不用几何估值证明容量或淘汰其它候选。
	missing := req.search.LargeLayoutThreshold - req.Plan.MachineCount
	return ok && selection.tier == 1 && selection.position == "center" && parallelFactoryImportsAtLeast(req, missing)
}

// distributorDeliveryGroup 职责：单独调度出货箱随供给机排落位的策略。
// 使用：与独立出货箱分组区分。边界：保留原有供给单元及全局接线作为后续回退。
const distributorDeliveryGroup = "large-distributor-delivery"

// preferDeliveryDocks 职责：估算同一目标持续占用的满带出口是否挤占首个纬向窗口。
// 使用：单工序地面供给候选，每个入口与出口各按一格通行宽度估算。
// 边界：只影响策略顺序，不跨物料合并，不读取尚未落位的机排几何。
func (input *PreparedInput) preferDeliveryDocks() bool {
	if input.graph == nil || input.request.search == nil || len(input.request.search.NativeWindowRows) == 0 {
		return false
	}
	belt, err := transport.BeltCapacityRat(input.request.Setting.BeltLv)
	if err != nil {
		return false
	}
	lanes := (input.request.search.NativeWindowRows[0] + 1) / 2
	limit := exact.Mul(belt, exact.Int(int64(lanes-1)))
	for _, edge := range input.graph.Edges {
		if edge.FlowKind != "target-output" {
			continue
		}
		rate, err := quant.FlowEdgeExactRate(edge)
		if err == nil && exact.Cmp(rate, limit) > 0 {
			return true
		}
	}
	return false
}

// largeDistributorLeadingSpecs 职责：为并行供料的密铺大厂派生局部单元，为普通监测产线派生消费端排序。
// 使用：只在旧大厂优先组之前试装。边界：先过装配、全规则和形状校验，未通过仍使用原地面机排及其完整回退链。
func largeDistributorLeadingSpecs(input *PreparedInput, lead DistributorCandidateSpec, specs []DistributorCandidateSpec) []DistributorCandidateSpec {
	if lead.Topology == DistributorDenseBlackbox && input.preferNativeDistributorBoxes() {
		if first, ok := nativeDistributorBoxSeed(specs); ok {
			if input.request.Setting.DisableVerticalBelts {
				short := first
				short.GroupID = distributorShortBoxGroup
				short.ProductionPacking.ShortBelts = true
				short.Fallback = afterDistributorLead(first.GroupID)
				lead.Fallback = afterDistributorLead(short.GroupID)
				return []DistributorCandidateSpec{first, short, lead}
			}
			lead.Fallback = afterDistributorLead(first.GroupID)
			return []DistributorCandidateSpec{first, lead}
		}
	}
	if lead.Topology == DistributorDenseBlackbox && input.preferDistributorSupplyCells() {
		local := lead
		local.GroupID = distributorSupplyGroup
		local.ProductionPacking.LocalSupplyCells = true
		if input.request.Plan.MachineCount < input.request.search.LargeLayoutThreshold {
			// 仅因多带入口达到门槛时，首项失败直接恢复原主组。
			return []DistributorCandidateSpec{local}
		}
		lead.Fallback = afterDistributorLead(local.GroupID)
		if input.preferDeliveryDocks() {
			dock := local
			dock.GroupID = distributorDeliveryGroup
			local.Fallback = afterDistributorLead(dock.GroupID)
			return []DistributorCandidateSpec{dock, local, lead}
		}
		return []DistributorCandidateSpec{local, lead}
	}
	if lead.Topology == DistributorStandardField && input.request.Setting.EnableFlowMonitor {
		for _, spec := range specs {
			if spec.Topology == DistributorStandardField && spec.ConsumerFirst && !spec.RowPacking {
				spec.GroupID = "large-distributor-compact"
				spec.LargeField, spec.Compact = true, true
				spec.Fallback = DistributorFallback{}
				lead.Fallback = distributorFallback([]string{spec.GroupID})
				return []DistributorCandidateSpec{spec, lead}
			}
		}
	}
	return []DistributorCandidateSpec{lead}
}

// assembleCompactLargeDistributor 职责：限制紧凑候选的装配投入；使用：监测流量的大型普通配送；边界：局部超时使用常规候选回退，已完成装配仍需独立终检。
func (b *builder) assembleCompactLargeDistributor(ctx context.Context, input *PreparedInput, scale float64) error {
	trial, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	err := b.assembleDenseFlyBlackbox(trial, input.request, input.dataset, scale, false)
	if trial.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "紧凑配送布局已用尽本轮装配时间"}
	}
	return err
}

// largeDistributorContour 职责：为普通大厂的静态实体及伸缩臂保留球面投影余量；使用：局部单元装箱；边界：仅影响单元间净空，不改变实际碰撞盒。
func largeDistributorContour(contour packingContour, standard bool) packingContour {
	if !standard {
		return paddedHubContour(contour)
	}
	for i, shape := range contour.shapes {
		clearance := 0.
		switch shape.kind {
		case "static":
			clearance = .50
		case "inserter":
			clearance = .22
		default:
			continue
		}
		box := shape.box
		box.HalfSize[0] += clearance
		box.HalfSize[2] += clearance
		contour.shapes[i] = boxPackingShape(shape.kind, box)
	}
	return contour
}

// configureLargeDistributorRows 职责：为大型黑盒设置独立整机容量行；使用：实际机排装配前；边界：紧凑候选保留所选行长，所有候选沿用请求密度和运输容量。
func (b *builder) configureLargeDistributorRows(compact bool) {
	policy := *b.policy
	policy.groundRowGeometry = true
	if policy.density == densityStandard {
		// 大厂独立轨先保留每组真实带端，避免面对面的机器共用同一个贴边抓取点。
		policy.sharedSupply, policy.neighborPacking = false, false
	}
	b.policy = &policy
	if !compact {
		b.denseMaxSpan = 36
	}
}
