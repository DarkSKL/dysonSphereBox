package build

// 文件职责：为大型单工序直连工厂提供完整容量组的球面布局。
// 使用：先把无需多口分流的排作为刚体放入同一个许可窗口，再由通用寻路器接通。
// 边界：保留用户的排长、科技、带宽及相邻纬带设置，初值不替代碰撞、供电和整图复核。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// denseCapacityGridMachines 职责：沿用超大整排专用装箱的起始规模。使用：直连、配送和单排候选共用。
// 边界：仅区分首试策略，机排能否放下由实际球面、静态盒和完整终检判断。
const denseCapacityGridMachines = 1024

// largeDenseLane 职责：识别达到大厂配置且尚未进入整排专用范围的密铺候选。
// 使用：长排首试、接角与边界比较共用。边界：未取得请求快照时保留原候选顺序。
func (p *LayoutSearchPolicy) largeDenseLane(machines int) bool {
	return p != nil && p.LargeLayoutThreshold > 0 && machines >= p.LargeLayoutThreshold && machines < denseCapacityGridMachines
}

// preferDirectCapacityGrid 职责：识别需要多带并行且每排只有一对供需接口的工厂。
// 使用：给已获授权的赤道中心窗口安排首试。边界：设备数量限定试装范围，不作为可行性保证。
func (input *PreparedInput) preferDirectCapacityGrid() bool {
	return input != nil && input.request.Plan.MachineCount >= denseCapacityGridMachines && input.request.SurfaceLayout != nil && input.request.SurfaceLayout.ExpandAdjacent && input.eligibleDirectCapacityRows()
}

// eligibleDirectCapacityRows 职责：识别无附加约束的单进单出密铺直连。
// 使用：比较单带整排与大厂整排的适用条件。边界：仅限赤道中心的球面布局，跨带授权按具体候选单独判断。
func (input *PreparedInput) eligibleDirectCapacityRows() bool {
	if input == nil {
		return false
	}
	req := input.request
	if req.Mode != 1 || req.Density != densityDense || len(req.productions) != 1 ||
		len(req.Plan.RawInputs) != 1 || req.SurfaceLayout == nil || req.SurfaceLayout.Mode == "planar" ||
		!connectedSerialInputsEligible(input) || !parallelFactoryImports(req) {
		return false
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || selection.tier != 1 || selection.position != "center" {
		return false
	}
	p := req.productions[0]
	recipe, err := datasetRecipeForProduction(input.dataset, p)
	return err == nil && p.MachineCount == req.Plan.MachineCount && p.MachineType != 6 && len(recipe.Items) == 1 && len(recipe.Results) == 1
}

// firstDirectCapacityGrid 职责：为大型单链选择容量优先顺序。
// 使用：在多带单工序中提前试装长排短带，超大规模首试整排接线。边界：不改变任一已授权窗口，保留全部原规格。
func (input *PreparedInput) firstDirectCapacityGrid(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	if input == nil || len(specs) == 0 {
		return specs
	}
	if !specs[0].DirectRails && input.standardRailsEligible() {
		// 只复用已有的共享行、全局供电和普通窗口许可，原列表不能删减。
		for _, s := range specs {
			if s.SpatialRows && s.GlobalPower && s.Limit > 0 {
				seed := ConnectedCandidateSpec{Limit: s.Limit, GlobalPower: true, DirectRails: true, LegacyInputs: s.LegacyInputs}
				return append([]ConnectedCandidateSpec{seed}, specs...)
			}
		}
	}
	if input.request.search.largeDenseLane(input.request.Plan.MachineCount) && input.eligibleDirectCapacityRows() {
		// 优先试装现有串接规格中跨度最长的一组，按生产设备聚合机排，保留其原有带宽与工序约束。
		var seed ConnectedCandidateSpec
		for _, s := range specs {
			if s.SerialInputs && !s.Street && !s.GroundRow && !s.CapacityFill && !s.Refine &&
				!s.ProducerSplits && !s.BentRows && s.DenseSpan > seed.DenseSpan {
				seed = s
			}
		}
		if seed.DenseSpan > 0 {
			seed.Limit = input.directClusterWindow(seed.Limit)
			seed.ProductionPacking.ClusterRows = true
			seed.ProductionPacking.CompactPorts = true
			seed.ProductionPacking.ShortBelts = true
			for _, s := range specs {
				if s == seed {
					return specs
				}
			}
			return append([]ConnectedCandidateSpec{seed}, specs...)
		}
		return specs
	}
	if input.geometry.Strategy != "native-window" || !input.preferDirectCapacityGrid() {
		return specs
	}
	if specs[0].DirectRails {
		return specs
	}
	specs = input.originalDirectCapacityGrid(specs)
	if input.directRailsEligible() && specs[0].Limit > 0 {
		seed := ConnectedCandidateSpec{Limit: specs[0].Limit, GlobalPower: true, DirectRails: true, LegacyInputs: specs[0].LegacyInputs}
		return append([]ConnectedCandidateSpec{seed}, specs...)
	}
	return specs
}

// originalDirectCapacityGrid 职责：保留原先的原生整排候选。使用：平行进出料不能装箱时。边界：不改变原规格或排序。
func (input *PreparedInput) originalDirectCapacityGrid(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	for _, s := range specs {
		if s.Street || s.ProducerSplits || s.BentRows || s.SerialInputs || s.SplitterModel != 0 || s.MallCells.MachinesPerCell != 0 || s.MachineDirect != nil || s.Limit < 1 {
			continue
		}
		s.SerialInputs = true
		s.DenseSpan = 0
		for _, old := range specs {
			if s == old {
				return specs
			}
		}
		return append([]ConnectedCandidateSpec{s}, specs...)
	}
	return specs
}

// directClusterWindow 职责：用参考排的相邻设备节距和真实静态盒选择配置内的首试高度。
// 使用：赤道中心的单纬带紧排。边界：原生跨带会逐排缩放，未知姿态或参考臂能力不足沿用原预算。
func (input *PreparedInput) directClusterWindow(limit float64) float64 {
	req := input.request
	if req.SurfaceLayout.polarRoot || req.SurfaceLayout.GridSegment != defaultSurfaceGridSegment || len(req.search.NativeWindowRows) == 0 {
		return limit
	}
	p := req.productions[0]
	recipe, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil || !referenceLowRecipe(p, recipe) || !referenceSingleArmsSufficient(p, recipe, req.Setting.InserterLv) {
		return limit
	}
	template, err := loadReferenceTemplate(denseReferenceSource(p.MachineID))
	if err != nil || len(template.unit.MachineIndices) == 0 {
		return limit
	}
	pitch, err := referenceLineSpacing(p.MachineType, req.Setting.extraSpace(p.MachineType))
	if err != nil {
		return limit
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return limit
	}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return limit
	}
	shapes, err := catalog.Shapes(int16(p.MachineID), facts.models[p.MachineID])
	if err != nil {
		return limit
	}
	row := fixedPreflightEntity{record: template.byIndex[template.unit.MachineIndices[0]], shapes: shapes}
	return directClusterRows(row, pitch, limit, req.search.NativeWindowRows)
}

// directClusterRows 职责：按配置选择不超过当前预算的最大可用行数。使用：试排两台同向机器在赤道两侧外缘的静态盒。
// 边界：候选可能改变方向或实际纬度，估算仅用于首试，保留旧候选与最终原尺寸复核。
func directClusterRows(machine fixedPreflightEntity, pitch, limit float64, rows []int) float64 {
	best := 0
	lon := pitch * math.Pi / 500
	for _, n := range rows {
		if n <= best || float64(n) > limit {
			continue
		}
		edge := float64(n/2) * math.Pi / 500
		if !fixedPreflightOverlap(machine, machine, lon, edge, 0, 0) && !fixedPreflightOverlap(machine, machine, lon, -edge, 0, 0) {
			best = n
		}
	}
	if best > 0 {
		return float64(best)
	}
	return limit
}

// directCapacityGrid 职责：读取当前候选的整排标志。使用：分组、装箱和接驳共用。边界：未选择策略时不改变回退。
func (b *builder) directCapacityGrid() bool {
	return b.policy != nil && b.policy.connectedRows.capacityGrid
}

// directCapacityObstacles 职责：查询已提交的连续带段。使用：整排单元的单标签寻路。边界：普通候选或未预排的路线沿用原方式。
func (env *transportEnvironment) directCapacityObstacles() *conveyorOccupancy {
	if env.densePorts == nil || env.densePorts.boundary == nil || !env.densePorts.boundary.capacityGrid {
		return nil
	}
	return env.densePorts.crossings
}

// alignDirectCapacityGrid 职责：让各排的实际进出口朝向一致。使用：预排供电前整体旋转机器、分拣器和带。
// 边界：中心与连接关系保持不变，含复合设备或分流缓冲区时保留整组原姿态。
func alignDirectCapacityGrid(units []denseSpatialUnit) {
	for _, u := range units {
		if u.row == nil || u.buffer != nil || u.bent || len(u.rows) > 0 || len(u.entities) == 0 {
			return
		}
	}
	for _, u := range units {
		turns := (4 - u.row.quarterTurns) % 4
		if turns == 0 {
			continue
		}
		lo, hi := bounds(u.entities)
		rotatePlacedQuarter(u.entities, turns)
		l, h := bounds(u.entities)
		shift(u.entities, (lo.x+hi.x-l.x-h.x)/2, (lo.y+hi.y-l.y-h.y)/2, 0)
		u.row.quarterTurns = 0
	}
}

// directCapacityOrigins 职责：按刚体宽度、设备跨度及可用纬度为直连整排均衡分列。
// 使用：为各组保留实体净空和坡道接入余地。边界：仅为同向机排给出起点，失败后继续原平面起点和经纬扫描。
// 逻辑流：1. 读取实际机排和供电轮廓 => 2. 确定纬向可用行数 => 3. 均分列负荷并计算各列的经向格距。
func (b *builder) directCapacityOrigins(parts []polarUnitOccupancy) []vector {
	f := b.polarFrame
	if f == nil || len(parts) < 2 {
		return nil
	}
	// 跨纬带时同一端口的球面格距会变化，以完整包络为界保留坡道接入空间。
	// 单纬带内，供电杆位置不应改变机排中心的间距。
	sameBand := longitudeSegmentCount(f.start, defaultSurfaceGridSegment) == f.segments && longitudeSegmentCount(f.start+f.height-1, defaultSurfaceGridSegment) == f.segments
	tall, wide, span, below, above := 0., 0., 0., 0., 0.
	out := make([]vector, len(parts))
	for i, p := range parts {
		if p.unit.row == nil || p.unit.row.quarterTurns != 0 {
			return nil
		}
		low, high := math.Inf(1), math.Inf(-1)
		for _, entity := range p.unit.entities {
			if entity.record.RecipeID > 0 {
				low = min(low, entity.a.y)
				high = max(high, entity.a.y)
			}
		}
		if low > high {
			return nil
		}
		center := (low + high) / 2
		if sameBand {
			out[i].y = p.low.y - center
			below = max(below, center-p.low.y)
			above = max(above, p.high.y-center)
		}
		tall = max(tall, p.high.y-p.low.y)
		wide = max(wide, (p.high.x-p.low.x)/f.unitScale(p.unit, p.low, p.high))
		span = max(span, high-low)
	}
	if !sameBand {
		above = tall
	}
	// 单元中心跨度外预留两侧各两格接驳。供电杆的悬伸可以交错，按半高给出行距下界。
	step := max(.5*tall, span+4)
	free := float64(f.height) - 1 - below - above
	count := 1 + int(math.Floor(free/step))
	if count < 2 {
		return nil
	}
	columns := (len(parts) + count - 1) / count
	rows := (len(parts) + columns - 1) / columns
	if rows <= 1 {
		return nil
	}
	// 给纬度浮点往返留千分之一格，列间的三格用于地面交接与引出。
	step = (free - .001) / float64(rows-1)
	for i, p := range parts {
		y := below + out[i].y + float64(i%rows)*step
		extent := tall
		if sameBand {
			extent = p.high.y - p.low.y
		}
		scale := f.unitScale(p.unit, vector{y: y}, vector{y: y + extent})
		out[i] = vector{x: float64(i/rows) * (wide*scale + 3), y: y}
	}
	return out
}

// directCapacityArrival 职责：复核单标签主路抵达接头后的几何动作。使用：比较后缀与首段及父链的穿越或重合。
// 边界：只增加真实冲突的代价，唯一可行接头仍可选取。接头索引与本次目标列表一一对应。
func (ports *conveyorIntent) directCapacityArrival(current *transportPathNode, index int) float64 {
	var state conveyorBearing
	if current.parent != nil {
		state.advance(current.parent.point, current.point, nil)
	}
	cost := ports.arrival(state, current.point, index)
	if index >= len(ports.suffixes) {
		return cost
	}
	suffix := ports.suffixes[index]
	if !conveyorJoinClear(ports.prefix, suffix) || !conveyorSimplePath(suffix) {
		return cost + conveyorOverlapCost
	}
	for p := current; p.parent != nil; p = p.parent {
		if !conveyorSegmentClear(suffix, p.parent.point, p.point) {
			return cost + conveyorOverlapCost
		}
	}
	return cost
}
