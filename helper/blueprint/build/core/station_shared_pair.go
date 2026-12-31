package build

// 文件职责：为普通跨星球塔模块派生一次同源双行原料分流精修。
// 使用：仅在已通过全量验证的基线上尝试，保留原来的独立带方案。
// 边界：不改设备、喷涂、供剂、缓冲、内部直连及矿权，只合并两条完整的同用途纯外供边。

import (
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// stationPairKey 传递已选基线第一条规范份额的一基序号。仅在本次塔候选装配阶段读取，终检独立重建实物证据。
type stationPairKey struct{}

// StationPairOnly 判断首验优先的跨星模板是否只允许一次共享精修。使用：生成器派发；边界：常规工作台仍走已有精修策略。
func StationPairOnly(base VerifiedSnapshot) bool {
	g := base.geometry.data
	return g != nil && g.request.Mode == 4 && g.request.CompactMachineRows && g.request.FirstVerifiedLayout
}

// stationPairInputs 选择两条规范份额。使用：枚举与装配分别重算；边界：只接受单来源、同一配方相邻行及完整配置毛流。
func stationPairInputs(routes []*transportRoute, first int, capacity materialRate) ([]*transportRow, map[denseMaterialInputKey][]*transportRoute, bool) {
	if first < 0 || first >= len(routes)-1 || !exact.IsPositive(capacity) {
		return nil, nil, false
	}
	left, right := routes[first], routes[first+1]
	if left == nil || right == nil || left.to == nil || right.to == nil || left.to == right.to || left.to.owner != right.to.owner || left.to.recipe.ID != right.to.recipe.ID || left.edge.ID == "" || !quant.EqualFlowEdge(left.edge, right.edge) || left.edge.FlowKind != "external-input" {
		return nil, nil, false
	}
	item := left.edge.ItemID
	pair := []*transportRow{left.to, right.to}
	inputs := make(map[denseMaterialInputKey][]*transportRoute, 2)
	total := exact.Zero()
	for _, r := range []*transportRoute{left, right} {
		row := r.to
		if r.from != nil || r.inputRole != recipeInputRole || r.priorityInput != nil || !exact.IsPositive(r.rate) || recipeHasMachineRecycle(row.recipe) || item == productionSprayItem(row.info) || row.count < 1 || row.count > row.info.MachineCount {
			return nil, nil, false
		}
		full, err := configuredRoleInputRate(row.info, row.recipe, item, recipeInputRole)
		full = exact.Mul(full, exact.Frac(int64(row.count), int64(row.info.MachineCount)))
		if err != nil || !exact.IsPositive(full) || exact.Cmp(full, r.rate) < 0 {
			return nil, nil, false
		}
		total = exact.Add(total, full)
		inputs[denseMaterialInputKey{row, item}] = []*transportRoute{r}
	}
	if exact.Cmp(total, capacity) > 0 || exact.Cmp(exact.Add(left.rate, right.rate), capacity) > 0 {
		return nil, nil, false
	}
	for _, r := range routes {
		if r != nil && r != left && r != right && (r.to == left.to || r.to == right.to) && r.edge.ItemID == item {
			return nil, nil, false
		}
	}
	return pair, inputs, true
}

// StationPairRefinement 为已验证的同塔长原料线提供至多一个共带候选。使用：includeCurrent 精修；边界：估计节省只决定是否试装，不能代替实物比较。
func StationPairRefinement(base VerifiedSnapshot, spec StationCandidateSpec) (StationCandidateSpec, bool) {
	g := base.geometry.data
	if g == nil || base.validation.data == nil || base.validation.data.geometry != g || g.evidence == nil || !g.request.CompactMachineRows || !g.request.AllowStationPair || g.request.Mode != 4 || g.request.Density != densityStandard || spec.Kind != "blackbox" || spec.Density != densityStandard || spec.StationID != 2104 || spec.Street || spec.MaterialNetworks || spec.SharedInputs || spec.NearbyInputPorts || spec.PairInput != 0 {
		return spec, false
	}
	e := g.evidence
	if len(e.byproductInputs) > 0 || e.denseMaterialNetworks != nil || len(e.transportRoutes) > 128 {
		return spec, false
	}
	capacity, err := transport.BeltCapacityRat(g.request.Setting.BeltLv)
	if err != nil {
		return spec, false
	}
	best, score := 0, 0.
	for i := 0; i+1 < len(e.transportRoutes); i++ {
		a, c := e.transportRoutes[i], e.transportRoutes[i+1]
		if a == nil || c == nil || a.end == nil || c.end == nil || a.boundary == nil || a.boundary != c.boundary || a.boundary.record.ItemID != 2104 || a.start == c.start {
			continue
		}
		// 一座两出分流器占九个短接点及本体。以较短旧线减消费端间距和十件成本作为保守试装排序。
		saving := float64(min(len(a.path), len(c.path))) - math.Abs(a.end.a.x-c.end.a.x) - math.Abs(a.end.a.y-c.end.a.y) - math.Abs(a.end.a.z-c.end.a.z) - 10
		if saving <= score {
			continue
		}
		// 完整单源审查会遍历所有线路，仅对有可能成为首选的组合执行。
		if _, _, ok := stationPairInputs(e.transportRoutes, i, capacity); !ok {
			continue
		}
		best, score = i+1, saving
	}
	if best == 0 {
		return spec, false
	}
	spec.PairInput = best
	return spec, true
}

// planStationPair 保留原始规范贡献和所有输出，物理图仅把所选两路交给单入口分流树。使用：装配前；边界：拒绝跨桶、改行及纯外供资格变化。
func (b *builder) planStationPair(rows []*transportRow, first int) error {
	fail := func() error {
		return &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: "同源共享原料需要两行相邻且配置毛需求合计不超过一条带的独立纯外供"}
	}
	if b.policy == nil || b.policy.mode != 4 || b.policy.density != densityStandard || b.directBoundaryUnits == nil || !b.denseSpatial || len(byproductPriorityGroups(b.transportRoutes)) > 0 {
		return fail()
	}
	pair, incoming, ok := stationPairInputs(b.transportRoutes, first, b.logistics.beltCapacity)
	if !ok {
		return fail()
	}
	adjacent := false
	for i := 1; i < len(rows); i++ {
		if rows[i-1] == pair[0] && rows[i] == pair[1] {
			adjacent = true
			break
		}
	}
	if !adjacent {
		return fail()
	}
	plan := &denseMaterialNetworkPlan{canonical: append([]*transportRoute{}, b.transportRoutes...), bindings: map[*transportRoute]denseMaterialNetworkBinding{}, members: map[*transportRoute][]*transportRoute{}, originalOutputs: map[*transportRow][]*transportRoute{}, physicalOutputs: map[*transportRow][]*transportRoute{}}
	if err := b.planDenseInputSlices(plan, pair, incoming); err != nil {
		return err
	}
	if len(plan.groups) != 1 || len(plan.physical) != 1 || len(plan.canonical) != len(b.transportRoutes) || len(plan.bindings) != 2 || len(plan.groups[0].splitInput.branches) != 2 {
		return fail()
	}
	source := plan.physical[0]
	// 保持其它塔口和原行出货顺序，不能同时登记共享源和两个原入口。
	plan.physical = append([]*transportRoute{}, b.transportRoutes[:first]...)
	plan.physical = append(plan.physical, source)
	plan.physical = append(plan.physical, b.transportRoutes[first+2:]...)
	for _, row := range rows {
		plan.originalOutputs[row] = append([]*transportRoute{}, row.outputs...)
		plan.physicalOutputs[row] = append([]*transportRoute{}, row.outputs...)
	}
	b.denseMaterialNetworks, b.transportRoutes = plan, plan.physical
	return nil
}

// registerPairTowerPrefix 核对共享塔带的真实库存、槽位和物品身份。使用：分流树终检；边界：只将连接塔到外头的短带额外计一次，外头本身仍按原两支毛流累计。
func (b *builder) registerPairTowerPrefix(source *transportRoute, slice *denseInputSlice, alive, allowed map[*placed]bool, gross map[*placed]materialRate) bool {
	if source.boundary == nil || !alive[source.boundary] || source.boundary.record.ItemID != 2104 || source.start == nil || len(slice.branches) != 2 || !exact.IsPositive(slice.configured) {
		return false
	}
	for i := range b.stationLinks {
		l := &b.stationLinks[i]
		if l.head != source.start {
			continue
		}
		if l.output || l.tower != source.boundary || l.item != source.edge.ItemID || l.belt == nil || l.belt.input != l.tower || int(l.belt.record.InputFromSlot) != l.slot || len(l.path) == 0 || l.path[len(l.path)-1] != l.belt || !exact.Equal(l.rate, source.rate) {
			return false
		}
		next := l.head
		for _, node := range l.path {
			if !alive[node] || allowed[node] || node == l.head || !surfaceIsBelt(node.record.ItemID) || node.output != next {
				return false
			}
			allowed[node] = true
			gross[node] = exact.Add(gross[node], slice.configured)
			next = node
		}
		return true
	}
	return false
}

// stationPairMember 区分塔分流支路和普通直连。使用：塔头匹配与完整路线展示；边界：只读已提交组，不能将独立路线改挂另一塔。
func (b *builder) stationPairMember(route *transportRoute) *transportRoute {
	plan := b.denseMaterialNetworks
	if plan == nil || !plan.committed || b.policy == nil || b.policy.mode != 4 || route.from != nil {
		return nil
	}
	binding, ok := plan.bindings[route]
	if !ok || binding.group == nil || binding.group.splitInput == nil {
		return nil
	}
	return binding.source
}

// StationPairImproves 验证精修对原有独立带的实物收益。使用：两份完整已验证方案比较；边界：保留原塔数、占地和实际总带长规则，另要求建筑数量严格减少。
func StationPairImproves(candidate, base VerifiedSnapshot) bool {
	a, c := candidate.geometry.data, base.geometry.data
	return a != nil && c != nil && a.evidence != nil && a.evidence.denseMaterialNetworks != nil && a.evidence.denseMaterialNetworks.committed && len(a.document.Buildings) < len(c.document.Buildings)
}
