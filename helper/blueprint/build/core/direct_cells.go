package build

// 文件职责：为多带直连构造整数配比的独立厂区，先按精确工况分配每条物料边，再按实际消费去向分排。
// 使用：大型密铺直连的首个候选，完整保留整厂候选。边界：禁止跨分区借用运力、增加机器或修改量化流图。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// directCellPlan 职责：在各工序台数的公因数中选出满足每区一根成品带及运力余量的最小分区数。
// 使用：枚举和单候选装配共同核验。边界：只处理配置工况可精确还原的单产物链，逐行带爪能力、供电和几何仍由后续规则验证。
func (input *PreparedInput) directCellPlan() directCellPlan {
	if input == nil || input.geometry.Strategy != "strict" {
		return directCellPlan{}
	}
	r := input.request
	if r.search == nil || r.search.LargeLayoutThreshold <= 0 || r.Plan.MachineCount < r.search.LargeLayoutThreshold ||
		len(r.productions) < 2 || r.SurfaceLayout == nil || r.SurfaceLayout.GridSegment != defaultSurfaceGridSegment || r.SurfaceLayout.polarRoot ||
		r.SurfaceLayout.Mode != "explicitTropic" || r.SurfaceLayout.LatitudeZone != "equator" ||
		!connectedSerialInputsEligible(input) || !denseConnectedStreetRequestEligible(r) || hasCascadeOutputs(input.graph) {
		return directCellPlan{}
	}
	for _, p := range r.productions {
		if p.MachineCount < 2 || p.facts == nil || p.Capacity == nil || p.Capacity.Basis != quant.ProductionCapacityBasisConfiguredFullLoad ||
			len(p.Outputs) != 1 {
			return directCellPlan{}
		}
	}
	var target materialRate
	for _, edge := range input.graph.Edges {
		switch edge.FlowKind {
		case "target-output":
			target = edgeAmount(edge)
		case "external-input", "internal":
		default:
			return directCellPlan{}
		}
	}
	capacity, err := transport.BeltCapacityRat(r.Setting.BeltLv)
	if err != nil || !exact.IsPositive(target) || !exact.IsPositive(capacity) {
		return directCellPlan{}
	}
	return fitDirectCells(r.productions, target, directReserveCapacity(capacity))
}

// independentDivisor 职责：只选可整除且不超过器件额定余量的等份数。使用：各工序已取最大公约数。边界：单带已满足或无整数解时返回零。
func independentDivisor(gcd int, target, limit materialRate) int {
	if gcd < 2 || !exact.IsPositive(limit) || exact.Cmp(target, limit) <= 0 {
		return 0
	}
	least, err := exact.CeilIntBounded(exact.MustQuo(target, limit), int64(gcd))
	if err != nil {
		return 0
	}
	for n := least; n <= gcd; n++ {
		if gcd%n == 0 {
			return n
		}
	}
	return 0
}

// firstIndependentCells 职责：按实际配置为分区安排一次沿纬线展开的紧凑街道试装。
// 使用：只在对应顺序、朝向、街道和就近入口均开启时追加。边界：保留已有候选及其相对顺序，分区未通过时继续搜索。
func (input *PreparedInput) firstIndependentCells(specs []ConnectedCandidateSpec, options ConnectedSearchOptions) []ConnectedCandidateSpec {
	if !options.Street || !options.Layout.GlobalPower || !slices.Contains(options.InputGroups, ConnectedNearbyInputs) ||
		!slices.Contains(options.StreetRotations, 0) || !slices.Contains(options.StreetGroups, 0) || !slices.Contains(options.DenseOrders, 0) {
		return specs
	}
	plan := input.directCellPlan()
	n := plan.length()
	if n < 2 {
		return specs
	}
	for _, s := range specs {
		if s.Limit > 0 && !s.LegacyInputs {
			seed := input.independentCellSeed(plan, s.Limit)
			return append([]ConnectedCandidateSpec{seed}, specs...)
		}
	}
	return specs
}

// sharedCellFeeds 职责：只在厂区内同一原料本来就需要多条带时合并能共轨的机排。
// 使用：按规范原料总量和分区数核对入口。边界：单带能覆盖原料时分开送到各行，避免入口短支线互相封闭。
func (input *PreparedInput) sharedCellFeeds(share materialRate) bool {
	capacity, err := transport.BeltCapacityRat(input.request.Setting.BeltLv)
	if err != nil {
		return false
	}
	limit := directReserveCapacity(capacity)
	for _, item := range input.request.Plan.RawInputs {
		rate, err := quant.ItemRateExact(item)
		if err == nil && exact.Cmp(exact.Mul(rate, share), limit) > 0 {
			return true
		}
	}
	return false
}

// independentCellSeed 职责：枚举和装配共用分区参数。使用：按主区原料容量选择入口策略。边界：尾区独立计算，不接受未知的混合布局。
func (input *PreparedInput) independentCellSeed(plan directCellPlan, limit float64) ConnectedCandidateSpec {
	return ConnectedCandidateSpec{IndependentCells: plan.length(), GlobalPower: true, Limit: limit, Street: true, SerialInputs: input.sharedCellFeeds(plan.main)}
}

// configureIndependentCells 职责：绑定独立分区的行与物料工况。使用：每次进入装配均复核候选来源。边界：拒绝与其他局部变换、分流、回流或跨纬带策略叠加。
func (b *builder) configureIndependentCells(input *PreparedInput, spec ConnectedCandidateSpec) error {
	plan := input.directCellPlan()
	if plan.length() < 2 {
		return independentCellError("没有可复用的独立单元")
	}
	want := input.independentCellSeed(plan, spec.Limit)
	want.ObjectiveBound = spec.ObjectiveBound
	if spec != want {
		return fmt.Errorf("独立直连分区要求完整的同配比厂区和同一赤道窗口")
	}
	b.independentCells = spec.IndependentCells
	b.independentCheckStart = len(b.logistics.Checks)
	return nil
}

// equalOutputDestinations 职责：在规范图上识别单产物的等额去向。使用：以生产节点身份统计。边界：任一份额不同即不做等分假设。
func (b *builder) equalOutputDestinations(owner int) int {
	for _, node := range b.flowGraph.Nodes {
		if node.Kind != "production" || node.ProductionIndex != owner {
			continue
		}
		var amount materialRate
		n := 0
		for _, e := range b.flowGraph.Edges {
			if e.SourceNodeID != node.ID {
				continue
			}
			rate := edgeAmount(e)
			if n > 0 && !exact.Equal(rate, amount) {
				return 0
			}
			amount = rate
			n++
		}
		return n
	}
	return 0
}

// independentGroupCounts 职责：在满足满载行上界的前提下均衡排长。使用：全部参数为已验证整数。边界：不以向上取整虚增最后一排。
func independentGroupCounts(count, limit, destinations int) []int {
	groups := (count + limit - 1) / limit
	if destinations > groups && count%destinations == 0 {
		groups = destinations
	}
	counts := make([]int, groups)
	for i := range counts {
		k := groups - i
		counts[i] = (count + k - 1) / k
		count -= counts[i]
	}
	return counts
}

// allocateIndependentCell 职责：在只读整图的边副本上分配单区净流，按边核对精确份额。
// 使用：复用整行匹配、单带毛流和物料角色检查。边界：不写全厂共享行缓存，不能把局部流量当作全厂流量。
func (b *builder) allocateIndependentCell(ctx context.Context, rows []*transportRow) ([]transportRowAllocation, error) {
	local := *b.flowGraph
	local.Digest, local.Balances = "", nil
	local.Edges = slices.Clone(local.Edges)
	for i, edge := range local.Edges {
		part, err := scalePartitionEdge(edge, b.independentShare)
		if err != nil {
			return nil, err
		}
		local.Edges[i] = part
	}
	cap := b.logistics.beltCapacity
	parts, err := planTransportAllocations(ctx, &local, rows, cap, cap, true, true)
	if err != nil {
		return nil, err
	}
	totals := make([]materialRate, len(local.Edges))
	for _, p := range parts {
		totals[p.edge] = exact.Add(totals[p.edge], p.rate)
	}
	for i, edge := range b.flowGraph.Edges {
		if !exact.Equal(totals[i], exact.Mul(edgeAmount(edge), b.independentShare)) {
			return nil, independentCellError("分区合计流量与原边不符：" + edge.ID)
		}
	}
	return parts, nil
}

// independentCellError 职责：将不适用的分区交还普通候选搜索。使用：只描述该分区的几何或份额失败。边界：取消与输入错误由调用处原样传递。
func independentCellError(detail string) error {
	return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "独立直连分区：" + detail}
}
