package build

// 文件职责：给多工序直连的缓坡带在赤道中心留出受控的东西向物理间距。
// 使用：选择一组沿物料连接的连续行，接完带后再按最外侧机器所在纬度校正。
// 边界：只调整本组的装箱高度和坐标。机器、料流、带长上限和球面终检仍由整厂统一校验。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
)

// equatorialRowLimit 职责：把首试机排限制在赤道两侧各约 18 度，控制东西向收缩在约 5% 以内。
// 使用：多工序存在独立的余料交付，且原规格允许更大高度时才试。边界：不跨出选区，不替代最后的真实球面定位。
func (input *PreparedInput) equatorialRowLimit() float64 {
	if input == nil || input.geometry.Strategy != "strict" {
		return 0
	}
	return input.equatorialRowBudget()
}

// equatorialRowBudget 职责：从产品拓扑与已授权选区推导首试纬宽。使用：表面排队和严格窗口共用。
// 边界：解锁垂直运输后仍可优先使用缓坡，余下窗口继续使用原有许可。
func (input *PreparedInput) equatorialRowBudget() float64 {
	r := input.request
	s := r.SurfaceLayout
	if r.search == nil || r.search.LargeLayoutThreshold < 1 ||
		r.Plan.MachineCount < r.search.LargeLayoutThreshold || len(r.productions) < 2 || s == nil || s.polarRoot ||
		s.GridSegment != defaultSurfaceGridSegment || s.Mode != "explicitTropic" || s.LatitudeZone != "equator" ||
		!connectedSerialInputsEligible(input) || hasCascadeOutputs(input.graph) {
		return 0
	}
	rows := s.GridSegment * 5 / 10
	for _, edge := range input.graph.Edges {
		if edge.FlowKind == "leftover" {
			return float64(rows)
		}
	}
	return 0
}

// equatorialRowSpec 职责：构造有固定交付边界的连续机排。使用：枚举和实际装配共同匹配该规格。边界：不混用街道、分区或特定级联。
func equatorialRowSpec(limit float64) ConnectedCandidateSpec {
	return ConnectedCandidateSpec{SerialInputs: true, Limit: limit, GlobalPower: true, Refine: true, DenseOrder: 3,
		ProductionPacking: conveyorLayout(conveyorByLink)}
}

// equatorialRowSeed 职责：直接按真实原料端点匹配进料，适合双排的机器占多数时先让两排共享进出轨。
// 使用：装配前按机型和配方计算覆盖台数。边界：有跨工序共用联产和独立尾机的短排时，保留其一侧的交付空间，避免接驳绕行。
func (input *PreparedInput) equatorialRowSeed(limit float64) ConnectedCandidateSpec {
	s := equatorialRowSpec(limit)
	s.EquatorialRows = true
	s.ProductionPacking.MatchInputs = true
	if limit <= 0 || directTailFor(input.request, input.graph).item != 0 {
		return s
	}
	paired := 0
	for _, line := range input.request.productions {
		recipe, err := datasetRecipeForProduction(input.dataset, line)
		if err == nil && line.MachineCount >= 2 && densePairRecipe(line, recipe) && referenceLowRecipe(line, recipe) && referenceSingleArmsSufficient(line, recipe, input.request.Setting.InserterLv) {
			paired += line.MachineCount
		}
	}
	s.ProductionPacking.PairedRows = paired*2 >= input.request.Plan.MachineCount
	return s
}

// firstEquatorialRows 职责：为物料连续行增加一个窄带试排。使用：从已有的就近串供规格派生。边界：保留原规格及其顺序，不能启用已关闭的拓扑。
func (input *PreparedInput) firstEquatorialRows(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	limit := input.equatorialRowLimit()
	if limit <= 0 {
		return specs
	}
	for _, s := range specs {
		if s.Limit > limit && s == equatorialRowSpec(s.Limit) {
			s = input.equatorialRowSeed(limit)
			return append([]ConnectedCandidateSpec{s}, specs...)
		}
	}
	return specs
}

// correctEquatorialSpacing 职责：按厂内最远机器的纬度，统一补偿同列全部实体的横向间距。
// 使用：传送带提交之后、整厂供电之前。边界：固定厂界，不逐点弯折带路；任何不满足传送带规则的结果都放弃。
func (b *builder) correctEquatorialSpacing(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.polarFrame != nil || b.denseBoundary == nil || len(b.all) == 0 {
		return &blueprint.Error{Code: "GEN_E_DENSITY_LAYOUT", Message: "赤道行阵缺少单带厂界"}
	}
	lo, hi := bounds(b.all)
	if err := alignEquatorialRows(b.all, b.denseBoundary.maximumX, (lo.y+hi.y)/2); err != nil {
		return err
	}
	return b.validateDenseBoundaryRoutes(ctx)
}

// alignEquatorialRows 职责：统一分区和整厂的纬线尺度。使用：传入相对于各自原点的赤道行。边界：生产行不得达到或越过极点。
func alignEquatorialRows(entities []*placed, fixed, equator float64) error {
	far := 0.
	for _, p := range entities {
		if p.record.RecipeID > 0 {
			far = max(far, math.Abs(p.a.y-equator))
		}
	}
	const circumference = defaultSurfaceGridSegment * 5
	if !(far < circumference/4) {
		return &blueprint.Error{Code: "GEN_E_DENSITY_LAYOUT", Message: "机排超出可用纬度"}
	}
	stretchIndependentCell(entities, fixed, 1/math.Cos(far*math.Pi/(circumference/2)))
	return nil
}
