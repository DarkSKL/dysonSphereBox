package build

// 文件职责：把密铺分数坐标的低层带端口接入整数寻路网格，保留每一段真实带链。
// 使用：密铺全场接线；边界：仅新增经过静态盒、节点净距和带长检查的接驳，不移动机器或借接其它物料。

import (
	"context"
	"math"
	"sort"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// denseRouteNodeClearance 职责：保存独立带节点的米制净距；使用：接驳及整链复核；边界：仅实际复用的端点可豁免自身。
const denseRouteNodeClearance = .35

// denseRouteMaximumSpan 职责：限制相邻真实带段的米制长度；使用：分数端口升降和整数搜索；边界：不允许用长跳绕过中间静态盒。
const denseRouteMaximumSpan = 2.15

// denseSpanLengthAllowed 职责：统一带段净距和长度边界。使用：候选初筛和静态核验共用米制平方值。边界：不使用平面长度拒绝球面投影上的有效线段。
func denseSpanLengthAllowed(lengthSquared float64) bool {
	return lengthSquared >= denseRouteNodeClearance*denseRouteNodeClearance-1e-9 && lengthSquared <= denseRouteMaximumSpan*denseRouteMaximumSpan+1e-9
}

// denseRouteBeltBounds 职责：保留登记带段的半径包围盒；使用：精确带段距离前的宽相位；边界：与 belts 同序，仅排除三轴分离候选。
type denseRouteBeltBounds struct {
	low, high placement.Vector
}

// denseRouteNodeWorld 职责：保留节点坐标及其原生世界点；使用：节点桶净距查询；边界：索引坐标系固定，节点位置改变时重新计算。
type denseRouteNodeWorld struct {
	point vector
	world placement.Vector
}

// denseReversibleRampKey 职责：在独立试装中预检双向可行的原生坡道。
// 使用：含塔口监测直段的新候选。边界：已有布局仍按原方向寻路与逐边核验。
type denseReversibleRampKey struct{}

// denseRoutePortIndex 职责：索引当前真实静态盒和带节点；使用：分数接驳及整数边检查；边界：普通模式额外检查带段交叉，超密度保留原路由规则。
type denseRoutePortIndex struct {
	// disableVerticalBelts 在判定整数或分数接驳的静态净空前检查坡度。
	disableVerticalBelts bool
	// reversibleRamps 标记接驳与主路需共用双向均符合球面限坡的静态边。
	reversibleRamps bool
	// planned 标记当前候选启用有向规划，供无上下文的端口几何试排使用。
	planned bool
	// largeWorkload 职责：读取本次布局策略中大厂的实际设备阈值。使用：全厂接线时评估搜索格数。边界：只调整探索次序，未启用的手工局部索引保持零值。
	largeWorkload bool
	// separateGrades 职责：在已保留跨塔余量的大厂拒绝同轨坡道换位。使用：动态相邻边。边界：不限制合法的垂直升降。
	separateGrades bool
	// crossings 保存厂内已提交的连续带段，严格带宽规则继续由原几何索引执行。
	crossings *conveyorOccupancy
	// portals 职责：复用该索引独占的临时升降前缀及查询缓冲；使用：同候选依次尝试端口；边界：每次重新核验碰撞，返回路径脱离工作区。
	portals densePortalWorkspace
	// footprintLow/High 职责：保存接线前实体包络；使用：外绕软代价；边界：新增路线不扩大此基准，空索引不启用。
	footprintLow, footprintHigh vector
	footprintReady              bool
	// polarFrame 职责：令所有距离及静态盒使用同一原生球面；使用：跨子环接线；边界：nil仍用既有平面预检。
	polarFrame *densePolarFrame
	// worldCache 职责：复用固定球面框架下的纯格点投影；使用：串行候选寻路；边界：有界且不缓存动态占位或规则结论。
	worldCache *denseRouteWorldCache
	denseRouteStaticIndex
	// strictBelts 职责：普通布局寻路时禁止与已提交的独立带段相交；使用：共享塔/配送全场候选；边界：超密度保留原带段规则，最终仍统一验收。
	strictBelts bool
	// boundary 职责：为左侧输入输出区启用严格带段规则；使用：三层独立接口；边界：厂内密铺不因本字段变成普通碰撞模式。
	boundary *denseBoundaryLayout
	belts    []surfaceBeltSpan
	// beltBounds 职责：缓存与 belts 同下标的 .23 米包围盒；使用：宽相位；边界：不替代精确距离或共同端点豁免。
	beltBounds []denseRouteBeltBounds
	beltCells  map[[3]int][]int
	beltEdges  map[[2]*placed]bool
	nodes      map[[3]int][]*placed
	// nodeWorld 职责：为既有节点桶保留世界点；使用：登记时预存，外部直接登记首次查询时补齐；边界：不改变桶类型和实体身份豁免。
	nodeWorld map[*placed]denseRouteNodeWorld
	previous  map[*placed][]*placed
	edges     denseFractionalEdges
	// integerEdges 职责：缓存实际边界内无权限整数邻边；使用：避免稀疏缓存饱和后重复实算；边界：动态节点及原生端口权限始终独立判断。
	integerEdges *denseIntegerEdgeCache
	// beltSpanCache 职责：跨追加复用有向整数边的带段净空；使用：全局路由的严格带段区；边界：带段、框架和整数边槽同属一个索引，重建时不交接。
	beltSpanCache *denseBeltSpanCache
	// singles 保存初始节点桶和前驱表的独立首项，容量受初始带节数限制。发生汇流时按原顺序追加。
	singles []*placed
	// staticQuery/beltQuery 职责：分别去重静态盒与动态带段的宽相位结果；使用：串行路由查询；边界：两阶段独立，不缓存动态碰撞结论。
	staticQuery, beltQuery collisionQueryMarks
}

// newDenseRoutePortIndex 职责：沿用全场真实轮廓的静态模型建立接驳索引；使用：密铺寻路开始；边界：不把分拣器粗矩形加回密铺障碍。
func (b *builder) newDenseRoutePortIndex(ctx context.Context) (*denseRoutePortIndex, error) {
	return b.buildDenseRoutePortIndex(ctx, false)
}

// prepareDenseRoutePortIndex 职责：准备边界接驳并交接已构建的固定占位；使用：同一次主路布线前的边界预检；边界：无准备作用域时只构建当前视图。
func (b *builder) prepareDenseRoutePortIndex(ctx context.Context) (*denseRoutePortIndex, error) {
	return b.buildDenseRoutePortIndex(ctx, true)
}

// buildDenseRoutePortIndex 职责：组装固定盒与当前带节点；使用：边界准备和主路由；边界：准备产物只交接一次，动态状态始终独占。
func (b *builder) buildDenseRoutePortIndex(ctx context.Context, prepare bool) (*denseRoutePortIndex, error) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil, err
	}
	index := &denseRoutePortIndex{disableVerticalBelts: b.setting.DisableVerticalBelts, planned: conveyorPlanning(ctx), strictBelts: b.policy != nil && (b.policy.density == densityStandard || foundryTrackProfile(ctx) == foundrySharedTaps), nodes: map[[3]int][]*placed{}, previous: map[*placed][]*placed{}, beltCells: map[[3]int][]int{}, beltEdges: map[[2]*placed]bool{}}
	if machines, ok := ctx.Value(generationWorkloadKey{}).(int); ok && b.policy != nil {
		index.largeWorkload = !recoveryStationField(ctx) && b.policy.search.LargeLayoutThreshold > 0 && machines >= b.policy.search.LargeLayoutThreshold && b.flowGraph != nil && len(b.flowGraph.ProductionOrder) > 1
	}
	index.separateGrades = index.largeWorkload && b.stationPressure
	if directRailPlanFrom(ctx) != nil {
		// 跨栏固定通道必须同时排除与已提交带段的独立交叉。
		index.strictBelts = true
	}
	if !index.strictBelts && !prepare {
		index.crossings = &conveyorOccupancy{geometry: index, gradeClearance: b.setting.DisableVerticalBelts && b.directCapacityGrid()}
	}
	if len(b.all) > 0 {
		index.footprintLow, index.footprintHigh = bounds(b.all)
		index.footprintReady = true
	}
	if b.polarFrame != nil {
		frame := *b.polarFrame
		index.polarFrame = &frame
		index.reversibleRamps, _ = ctx.Value(denseReversibleRampKey{}).(bool)
	}
	roof := b.policy != nil && b.policy.density == densityDense
	preparation, _ := ctx.Value(denseRouteStaticPreparationKey{}).(*denseRouteStaticPreparation)
	var signatures *[]denseRouteStaticEntity
	if preparation != nil && preparation.owner == b {
		if prepare {
			signatures = new([]denseRouteStaticEntity)
		} else if prepared := preparation.geometry; prepared != nil {
			preparation.geometry = nil
			matches, err := prepared.matches(ctx, b.all, index.polarFrame, roof)
			if err != nil {
				return nil, err
			}
			if matches {
				index.denseRouteStaticIndex = prepared.index
			}
		}
	}
	if index.cells == nil && index.compact == nil {
		if err := index.buildStatic(ctx, catalog, b.all, roof, signatures); err != nil {
			return nil, err
		}
	}
	index.registerBelts(b.all)
	if signatures != nil && ctx.Err() == nil {
		preparation.geometry = &denseRouteStaticGeometry{index: index.denseRouteStaticIndex, entities: *signatures, frame: index.polarFrame, roofs: roof}
	}
	return index, nil
}

// registerBelts 职责：按候选实际带节数建立空间桶、前驱表和连续段索引。
// 使用：固定建筑登记完毕后调用一次。边界：预分配只服务已有实体，后续连接仍可扩容，不跨候选共享。
func (index *denseRoutePortIndex) registerBelts(all []*placed) {
	if len(all) >= 64 {
		belts := 0
		for _, node := range all {
			if surfaceIsBelt(node.record.ItemID) {
				belts++
			}
		}
		if index.crossings != nil {
			index.crossings.prepareBuckets(belts)
		}
		if belts >= 64 {
			index.nodes = make(map[[3]int][]*placed, belts)
			index.previous = make(map[*placed][]*placed, belts)
			index.nodeWorld = make(map[*placed]denseRouteNodeWorld, belts)
			index.singles = make([]*placed, 2*belts)
			if index.strictBelts {
				index.beltEdges = make(map[[2]*placed]bool, belts)
				index.belts = make([]surfaceBeltSpan, 0, belts)
				index.beltBounds = make([]denseRouteBeltBounds, 0, belts)
			}
		}
	}
	for _, p := range all {
		index.addNode(p)
		if surfaceIsBelt(p.record.ItemID) && p.output != nil && surfaceIsBelt(p.output.record.ItemID) {
			index.previous[p.output] = index.appendNode(index.previous[p.output], p)
		}
	}
	index.singles = nil
}

// appendNode 职责：为初始登记中大量只有一个元素的桶分配互不重叠的槽。
// 使用：节点空间桶与前驱列表共用连续存储。边界：每个首项的容量固定为一，追加第二项必须分开，不能覆盖邻桶。
func (index *denseRoutePortIndex) appendNode(group []*placed, node *placed) []*placed {
	if len(group) == 0 && len(index.singles) > 0 {
		group, index.singles = index.singles[:1:1], index.singles[1:]
		group[0] = node
		return group
	}
	return append(group, node)
}

// buildStatic 职责：建立精确静态盒及对应桶；使用：几何准备或失效后的重建；边界：每个建筑仍按原版模型、姿态及取消顺序核对。
func (index *denseRoutePortIndex) buildStatic(ctx context.Context, catalog *placement.Catalog, entities []*placed, roofs bool, signatures *[]denseRouteStaticEntity) error {

	encoding := newPlanarRuleEncoding()
	if index.polarFrame != nil {
		encoding = &surfaceEncoding{}
	}
	for _, entity := range entities {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !denseRouteStaticObstacle(entity) {
			continue
		}
		if signatures != nil {
			*signatures = append(*signatures, denseRouteStaticSignature(entity))
		}
		shapes, err := splitterClearanceShapes(catalog, entity.record.ItemID, entity.record.ModelIndex)
		if err != nil {
			return err
		}
		normalShapes := len(shapes)
		if roofs && expandableStorage(entity.record.ItemID) {
			roof, roofErr := storageRoofCollider(catalog, entity.record.ItemID, entity.record.ModelIndex)
			if roofErr != nil {
				return roofErr
			}
			shapes = append(append([]placement.Collider{}, shapes...), roof)
		}
		origin := placement.Vector{entity.a.x * planarGridLength, entity.a.z*1.3333333 + .2, entity.a.y * planarGridLength}
		if index.polarFrame != nil {
			origin = index.polarFrame.world(entity.a, 0)
		}
		for shapeIndex, collider := range shapes {
			box, err := encoding.colliderBox(vector{origin[0], origin[1], origin[2]}, entity.record.Yaw, collider)
			if err != nil {
				return err
			}
			shape := boxPackingShape("static", box)
			if shapeIndex >= normalShapes {
				shape.kind = "storage-roof"
			}
			index.boxes = append(index.boxes, shape)
			index.origins = append(index.origins, origin)
			index.owners = append(index.owners, entity)
		}
	}
	return index.registerStaticBuckets(ctx)
}

// denseRouteWorld 职责：使用最终平面规则的带中心高度换算米制坐标；使用：接驳距离与碰撞；边界：球面终检仍在编码后独立执行。
func denseRouteWorld(p vector) placement.Vector {
	return placement.Vector{p.x * planarGridLength, p.z*1.3333333 + .4, p.y * planarGridLength}
}

// world 职责：在索引固定坐标系内计算带节点中心；使用：全部边和净距检查；边界：不能混用平面盒和球面点。
func (index *denseRoutePortIndex) world(p vector) placement.Vector {
	if index.polarFrame != nil {
		return index.cachedWorld(p)
	}
	return denseRouteWorld(p)
}

// denseRouteNodeCell 职责：索引带节点所在的两米空间桶；使用：动态占位及路径净距；边界：查询会枚举净距球覆盖的所有桶，实际距离仍逐点核对。
func denseRouteNodeCell(p placement.Vector) [3]int {
	return [3]int{int(math.Floor(p[0] / 2)), int(math.Floor(p[1] / 2)), int(math.Floor(p[2] / 2))}
}

// addNode 职责：登记已提交真实带节点；使用：增量接线；边界：同一实体仅登记一次。
func (index *denseRoutePortIndex) addNode(p *placed) {
	if !surfaceIsBelt(p.record.ItemID) {
		return
	}
	index.addBeltSpan(p)
	if index.crossings != nil {
		index.crossings.add(p)
	}
	if _, exists := index.nodeWorld[p]; exists {
		return
	}
	// 首次登记的密铺带节点已由 nodeWorld 持有。非严格模式不再复制整厂投影到主路的查询缓存。
	var world placement.Vector
	if !index.strictBelts && index.polarFrame != nil && len(index.singles) > 0 {
		world = index.polarFrame.world(p.a, .2)
	} else {
		world = index.world(p.a)
	}
	if index.nodeWorld == nil {
		index.nodeWorld = make(map[*placed]denseRouteNodeWorld)
	}
	index.nodeWorld[p] = denseRouteNodeWorld{point: p.a, world: world}
	cell := denseRouteNodeCell(world)
	index.nodes[cell] = index.appendNode(index.nodes[cell], p)
}

// addBeltSpan 职责：增量登记真实有向带段；使用：普通全场与密铺外部接口寻路；边界：仅供带段避碰，不改变实体连接或厂内密铺规则。
func (index *denseRoutePortIndex) addBeltSpan(p *placed) {
	if p.output == nil || !surfaceIsBelt(p.output.record.ItemID) || !index.strictBelts && !index.boundarySegment(p.a, p.output.a) {
		return
	}
	key := [2]*placed{p, p.output}
	if index.beltEdges[key] {
		return
	}
	index.beltEdges[key] = true
	first, second := index.world(p.a), index.world(p.output.a)
	low, high := beltPackingBounds(first, second)
	index.belts = append(index.belts, surfaceBeltSpan{ends: [2]placement.Vector{first, second}})
	index.beltBounds = append(index.beltBounds, denseRouteBeltBounds{low: low, high: high})
	number := len(index.belts) - 1
	// 每个桶按带段编号追加。跨版本通过项以桶尾号判断是否新增了候选带段。
	worldSpatialBounds(low, high, packingCellMeters).each(func(cell [3]int) bool {
		index.beltCells[cell] = append(index.beltCells[cell], number)
		return true
	})
}

// beltSpanClear 职责：拒绝普通布局及密铺接口区的独立带段交叉；使用：低轨接驳及整数寻路；边界：共同端点由节点身份/连通性检查处理，静态净空另行检查。
func (index *denseRoutePortIndex) beltSpanClear(first, second vector) bool {
	if len(index.belts) == 0 || !index.strictBelts && !index.boundarySegment(first, second) {
		return true
	}
	clear, _ := index.indexedBeltSpanClear(first, second, 0)
	return clear
}

// indexedBeltSpanClear 职责：精确检查指定编号之后登记的带段并返回查询桶范围；使用：完整检查传入 0，命中的通过项传入已检查数量；边界：保留遍历顺序、端点豁免和浮点比较。
func (index *denseRoutePortIndex) indexedBeltSpanClear(first, second vector, checkedCount int) (bool, worldSpatialRange) {
	a, c := index.world(first), index.world(second)
	low, high := beltPackingBounds(a, c)
	candidate := surfaceBeltSpan{ends: [2]placement.Vector{a, c}}
	cells := worldSpatialBounds(low, high, packingCellMeters)
	index.beltQuery.begin(len(index.belts))
	clear := cells.each(func(cell [3]int) bool {
		numbers := index.beltCells[cell]
		if checkedCount > 0 {
			if len(numbers) == 0 || numbers[len(numbers)-1] < checkedCount {
				return true
			}
			numbers = numbers[sort.SearchInts(numbers, checkedCount):]
		}
		for _, number := range numbers {
			if index.beltQuery.seen(number) {
				continue
			}
			bounds := index.beltBounds[number]
			if high[0] < bounds.low[0] || bounds.high[0] < low[0] ||
				high[1] < bounds.low[1] || bounds.high[1] < low[1] ||
				high[2] < bounds.low[2] || bounds.high[2] < low[2] {
				continue
			}
			existing := index.belts[number]
			if a == existing.ends[0] || a == existing.ends[1] || c == existing.ends[0] || c == existing.ends[1] {
				continue
			}
			if surfaceSpanDistanceSquared(candidate, existing) < .46*.46-1e-6 {
				return false
			}
		}
		return true
	})
	return clear, cells
}

// nodeClear 职责：检查新节点不会被现有带自动合并；使用：分数接驳；边界：只豁免明确复用的已有端点自身，不豁免其它同物料节点。
func (index *denseRoutePortIndex) nodeClear(p vector, reused *placed) bool {
	world := index.world(p)
	padding := placement.Vector{denseRouteNodeClearance, denseRouteNodeClearance, denseRouteNodeClearance}
	low, high := denseRouteNodeCell(world.Sub(padding)), denseRouteNodeCell(world.Add(padding))
	for x := low[0]; x <= high[0]; x++ {
		for y := low[1]; y <= high[1]; y++ {
			for z := low[2]; z <= high[2]; z++ {
				for _, existing := range index.nodes[[3]int{x, y, z}] {
					if existing == reused && existing.a == p {
						continue
					}
					cached, known := index.nodeWorld[existing]
					if !known || cached.point != existing.a {
						cached = denseRouteNodeWorld{point: existing.a, world: index.world(existing.a)}
						if index.nodeWorld == nil {
							index.nodeWorld = make(map[*placed]denseRouteNodeWorld)
						}
						index.nodeWorld[existing] = cached
					}
					delta := world.Sub(cached.world)
					if delta.Dot(delta) < denseRouteNodeClearance*denseRouteNodeClearance-1e-9 {
						return false
					}
				}
			}
		}
	}
	return true
}

// spanClear 职责：核对相邻真实带段长度及沿途静态盒；使用：接驳和密铺A*边；边界：不使用只检测两个端点的穿墙近似。
func (index *denseRoutePortIndex) spanClear(first, second vector) bool {
	return index.spanClearWithLinks(first, second, nil)
}

// spanClearWithLinks 职责：只为真实原生端口的有限连接跳数应用逐端点豁免；使用：portal端部；边界：无端口身份时仍按完整静态带段检查，许可不进入无权限缓存。
func (index *denseRoutePortIndex) spanClearWithLinks(first, second vector, links map[*placed][2]bool) bool {
	if (index.disableVerticalBelts && !conveyorGradeOK(first, second)) || ((index.disableVerticalBelts || index.separateGrades) && index.crossings.crossesGrade(first, second)) || !index.boundarySpanAllowed(first, second) {
		return false
	}
	slot, shift := -1, uint(0)
	if len(links) == 0 {
		slot, shift = index.integerEdges.slot(first, second)
		if slot >= 0 {
			if state := index.integerEdges.states[slot] >> shift & 3; state != 0 {
				return state == 2 && index.cachedBeltSpanClear(first, second, slot, shift)
			}
		}
	}
	var key [2]vector
	var packed uint64
	var half bool
	if slot < 0 && len(links) == 0 {
		key = [2]vector{first, second}
		if first.x > second.x || first.x == second.x && (first.y > second.y || first.y == second.y && first.z > second.z) {
			key[0], key[1] = second, first
		}
		var clear, known bool
		packed, half, clear, known = index.edges.lookup(key)
		if known {
			return clear && index.beltSpanClear(first, second)
		}
	}
	a, c := index.world(first), index.world(second)
	delta := a.Sub(c)
	lengthSquared := delta.Dot(delta)
	clear := denseSpanLengthAllowed(lengthSquared)
	if clear && index.reversibleRamps && index.disableVerticalBelts && index.polarFrame != nil && first.z != second.z {
		// 静态缓存的边是无向的，接驳搜索也可能逆向展开。带中心比原生建筑根点高 .2 米；
		// 退回终检使用的根点后再分别计算两个来向，避免高纬经向收缩让网格半层坡过陡。
		rootA, rootC := a.Sub(surfaceUnit(a).Scale(.2)), c.Sub(surfaceUnit(c).Scale(.2))
		from, to := vector{rootA[0], rootA[1], rootA[2]}, vector{rootC[0], rootC[1], rootC[2]}
		clear = surfaceGradeOK(from, to, false) && surfaceGradeOK(to, from, false)
	}
	if clear && len(index.boxes) != 0 {
		// 这里只读取外包，不构造整套装箱轮廓。曲率复核所用端点保持原值。
		low, high := beltPackingBounds(a, c)
		// 曲率只可能把擦顶带向对象局部切平面降低；扩大查询范围以发现跨空间桶的临界顶部，不扩大任何碰撞盒。
		low[1] -= .5
		index.staticQuery.begin(len(index.boxes))
		worldSpatialBounds(low, high, packingCellMeters).each(func(cell [3]int) bool {
			for _, n := range index.obstacles(cell) {
				if index.staticQuery.seen(n) {
					continue
				}
				// 仅在不需要曲率复核时，用带半径的线段外框排除不交的静态盒。
				shape := &index.boxes[n]
				curved := index.polarFrame == nil && n < len(index.origins) && math.Min(a[1], c[1]) > shape.high[1]
				if !curved && (high[0] < shape.low[0] || shape.high[0] < low[0] || high[2] < shape.low[2] || shape.high[2] < low[2] || high[1] < shape.low[1] || shape.high[1] < low[1]) {
					continue
				}
				if len(links) > 0 && n < len(index.owners) && index.boxes[n].kind != "storage-roof" {
					owner := index.owners[n]
					allowed := links[owner]
					if owner.record.ItemID == 2020 && !index.splitterRouteSpanAllowed(owner, first, second, allowed) {
						allowed = [2]bool{}
					}
					if (allowed[0] || allowed[1]) && (allowed[0] || index.boxes[n].box.SegmentDistanceSquared(a, a) >= .23*.23-1e-6) && (allowed[1] || index.boxes[n].box.SegmentDistanceSquared(c, c) >= .23*.23-1e-6) {
						continue
					}
				}
				if index.boxes[n].box.SegmentDistanceSquared(a, c) < .23*.23-1e-6 {
					clear = false
					break
				}
				if curved {
					firstCurved := denseRouteCurvedPoint(a, index.origins[n])
					secondCurved := denseRouteCurvedPoint(c, index.origins[n])
					if index.boxes[n].box.SegmentDistanceSquared(firstCurved, secondCurved) < .23*.23-1e-6 {
						clear = false
						break
					}
				}
			}
			return clear
		})
	}
	// 只缓存静态几何，正反方向共用一个键；大场景达到上限后继续实算，不膨胀为整个三维搜索空间的永久副本。
	if slot >= 0 {
		index.integerEdges.store(slot, shift, clear)
		return clear && index.cachedBeltSpanClear(first, second, slot, shift)
	}
	if len(links) == 0 {
		index.edges.store(key, packed, half, clear)
	}
	return clear && index.beltSpanClear(first, second)
}

// denseRouteCurvedPoint 职责：把候选点投影到建筑原点的200米局部球面切平面；使用：高架擦顶复核；边界：保留真实径向高度和横向展开，最终选区坐标仍由球面终检决定，低轨不走此附加分支。
func denseRouteCurvedPoint(point, origin placement.Vector) placement.Vector {
	dx, dz := point[0]-origin[0], point[2]-origin[2]
	distance := math.Hypot(dx, dz)
	if distance < 1e-9 {
		return point
	}
	angle := distance / 200.2
	radius := 200 + point[1]
	scale := radius * math.Sin(angle) / distance
	return placement.Vector{origin[0] + dx*scale, radius*math.Cos(angle) - 200, origin[2] + dz*scale}
}

// denseTransportStepClear 职责：为密铺整数A*补充整段静态检查；使用：所有共享寻路器；边界：普通模式索引为空时保持原行为。
func (env *transportEnvironment) denseTransportStepClear(first, second vector) bool {
	return env.gradeOK(first, second) && (env.densePorts == nil || env.densePorts.spanClear(first, second))
}

// denseIntegerNode 职责：区分可作为整数A*根的真实节点；使用：合流目标筛选；边界：分数尾链仍保留并参与实际接线。
func denseIntegerNode(p vector) bool {
	return p.x == math.Round(p.x) && p.y == math.Round(p.y) && p.z == math.Round(p.z)
}

// outward 职责：从真实低轨邻居恢复端口向外方向；使用：折排和四向街道；边界：未知或合流端点才回退到调用者已有方向。
func (index *denseRoutePortIndex) outward(endpoint *placed, fallback vector, source bool) vector {
	inner := endpoint.output
	if source {
		inner = endpoint.input
		if previous := index.previous[endpoint]; len(previous) == 1 {
			inner = previous[0]
		}
	}
	if inner != nil && (surfaceIsBelt(inner.record.ItemID) || denseNativeBeltPort(inner.record.ItemID)) {
		dx, dy := endpoint.a.x-inner.a.x, endpoint.a.y-inner.a.y
		if d := conveyorTangent(dx, dy); d != (vector{}) {
			return d
		}
	}
	if d := conveyorTangent(fallback.x, fallback.y); d != (vector{}) {
		return d
	}
	return vector{x: -1}
}

// conveyorTangent 职责：把实物端头的经纬偏移映射到最近的网格轴向。使用：已定模组和备用端点的第一步都按主轴引出。
// 边界：仅竖直的带不提供方向，原有建筑及已建轨道保持原位；等距时固定沿经向，保证可重放。
func conveyorTangent(dx, dy float64) vector {
	if math.Max(math.Abs(dx), math.Abs(dy)) <= conveyorMotionEpsilon {
		return vector{}
	}
	if math.Abs(dx) > math.Abs(dy) {
		return vector{x: math.Copysign(1, dx)}
	}
	return vector{y: math.Copysign(1, dy)}
}

// denseRoutePortal 职责：保存从现有端点到整数格的完整连续带链；使用：源前缀及反向目标后缀；边界：首节点为复用实体，其余节点尚未创建。
type denseRoutePortal struct {
	points []vector
	cost   float64
	height float64
}

// denseRouteLength 职责：计算真实米制接驳长度；使用：最低层内优先短接；边界：不把参考臂端点当成带节点。
func denseRouteLength(points []vector) float64 {
	length := 0.
	for i := 1; i < len(points); i++ {
		delta := denseRouteWorld(points[i]).Sub(denseRouteWorld(points[i-1]))
		length += math.Sqrt(delta.Dot(delta))
	}
	return length
}

// densePortals 职责：先尝试直接短接，再按高度建立连续抬升的有限候选；使用：密铺端口，可按完整整数高度层延迟展开源端；边界：最多保留每高度两个不同出口，省略高度上限时覆盖全部层，所有新增节点逐个验净距。
func (env *transportEnvironment) densePortals(endpoint, source, target *placed, preferred vector, sourceSide, fixedGroundStem bool, heightLimits ...float64) []denseRoutePortal {
	var batch densePortalBatch
	return env.densePortalsInto(&batch, endpoint, source, target, preferred, sourceSide, fixedGroundStem, heightLimits...)
}

// densePortalsInto 职责：在指定的独占工作区构造整批接驳。使用：普通调用持有独立结果，主路按起终点分别复用；边界：同一工作区仅允许串行使用，不能跨轮保留点列。
func (env *transportEnvironment) densePortalsInto(batch *densePortalBatch, endpoint, source, target *placed, preferred vector, sourceSide, fixedGroundStem bool, heightLimits ...float64) []denseRoutePortal {
	index := env.densePorts
	maximumHeight := env.maximum.z
	if len(heightLimits) > 0 {
		maximumHeight = math.Min(maximumHeight, heightLimits[0])
	}
	outward := index.outward(endpoint, preferred, sourceSide)
	linked := index.linkedPortBuildings(endpoint, sourceSide)
	base := []vector{endpoint.a}
	if fixedGroundStem {
		stem := vector{endpoint.a.x + 1, endpoint.a.y, endpoint.a.z}
		if !index.nodeClear(stem, nil) || !index.spanClear(endpoint.a, stem) || env.reservedByOther(stem, source, target) {
			return nil
		}
		base = append(base, stem)
		outward = vector{x: 1}
	}
	inside := func(p vector) bool {
		return p.x >= env.minimum.x && p.x <= env.maximum.x && p.y >= env.minimum.y && p.y <= env.maximum.y && p.z+1e-6 >= env.minimum.z && p.z <= maximumHeight && p.z <= env.routeHeightLimit(p, source, target)
	}
	// 本轮枚举的端口、边界及占位固定，同一候选点只需检查一次，带段和路径自身净距仍逐条核对。
	work := &index.portals
	work.begin()
	pointClear := work.pointClear
	var permissionsByDepth [3]map[*placed][2]bool
	for depth := range permissionsByDepth {
		permissionsByDepth[depth] = densePortalLinkPermissions(linked, depth, depth+1)
	}
	clearNew := func(path []vector, p vector) bool {
		last := path[len(path)-1]
		if env.disableVerticalBelts && len(path) > 1 && gradeJoinReturns(path[len(path)-2], last, p) {
			return false
		}
		if last == p || !inside(p) || !env.gradeOK(last, p) {
			return false
		}
		clear, known := pointClear[p]
		if !known {
			clear = index.nodeClear(p, nil) && !env.reservedByOther(p, source, target)
			pointClear[p] = clear
		}
		if !clear || !env.reservedSpanClear(last, p, source, target) {
			return false
		}
		var permissions map[*placed][2]bool
		if len(path) <= len(permissionsByDepth) {
			permissions = permissionsByDepth[len(path)-1]
		}
		if !index.spanClearWithLinks(last, p, permissions) {
			return false
		}
		return index.densePortalSelfClear(path, p)
	}
	// 未入围的出口只保存不可变前缀，避免为每个邻格和每次改进复制全链。
	byExit := work.byExit
	// 所有后续出口来自非负半格的四舍五入，整格落点即其最高层。第一处端口自身高于落点时仍按原比较器处理。
	var ceilings [transportMaxHeight + 1]densePortalCeiling
	// 同一层只能保留两个出口。在限额生效前比较整条前缀的相交代价，避免两个最近的冲突出口挤掉畅通的邻格。
	// 该值只影响候选保留，进入主路后按实际带链重新计价，不给接驳重复收费。
	// 接头按从现有带链朝外的顺序试排，两端都从内侧读取真实来向，不推测分支入向。
	var portState conveyorBearing
	if env.guidePortalTurns {
		var buf [8]vector
		chain := env.conveyorPortChain(endpoint, sourceSide, buf[:0])
		for i := len(chain) - 1; i > 0; i-- {
			portState.advance(chain[i], chain[i-1], nil)
		}
	}
	placementCost := func(path []vector, end vector) float64 {
		cost := 0.
		if env.guidePortalTurns {
			state := portState
			eighths := state.follow(path)
			eighths += state.advance(path[len(path)-1], end, nil)
			cost = float64(eighths) * planarGridLength / 8
		}
		c := index.crossings
		if c != nil {
			cost += c.cost(path) + c.segment(path[len(path)-1], end)
		}
		return cost
	}
	store := func(candidate densePortalChoice) {
		byExit[candidate.end] = candidate
		if z := candidate.end.z; z >= 0 && z <= transportMaxHeight && z == candidate.height && z >= endpoint.a.z {
			ceilings[int(math.Ceil(z))].accept(candidate.end, candidate.cost)
		}
	}
	acceptExit := func(path []vector, pathCost float64, p vector) {
		// 受限坡道与主路同用横纵整格、标高半层，出口仍按向上取整合并名额。
		if !env.routeGridPoint(p) || path[len(path)-1] == p {
			return
		}
		if len(path) == 1 && (p.x-endpoint.a.x)*outward.x+(p.y-endpoint.a.y)*outward.y < -1e-6 {
			return
		}
		delta := denseRouteWorld(p).Sub(denseRouteWorld(path[len(path)-1]))
		// 端口短链只平移或抬升，末节点已经代表前缀最高层。
		// 普通布局和低纬局部装箱的距离与静态核验完全相同，先排除越界带段，避免为这些接驳查询碰撞表和缓存。
		distance := delta.Dot(delta)
		if index.polarFrame == nil && !denseSpanLengthAllowed(distance) {
			return
		}
		candidate := densePortalChoice{prefix: path, end: p, cost: pathCost + math.Sqrt(distance), height: math.Max(p.z, path[len(path)-1].z)}
		if z := p.z; z >= 0 && z <= transportMaxHeight && z == candidate.height && z >= endpoint.a.z {
			if upper := ceilings[int(math.Ceil(z))].high; upper > 0 && candidate.cost > upper+1e-8 {
				return
			}
		}
		old, exists := byExit[p]
		if exists && (candidate.cost > old.cost+1e-9 || math.Abs(candidate.cost-old.cost) <= 1e-9 && len(path) >= len(old.prefix)) {
			return
		}
		if !clearNew(path, p) {
			return
		}
		candidate.cost += placementCost(path, p)
		if !exists || candidate.cost < old.cost-1e-9 || math.Abs(candidate.cost-old.cost) <= 1e-9 && len(path) < len(old.prefix) {
			store(candidate)
		}
	}

	// 分数端点只需在紧邻的格线上求两个轴向候选。先比较到达格和净距下界，真正有机会被选中时才保留新顶点。
	appendCandidate := func(path []vector, pathCost float64, p vector) {
		last := path[len(path)-1]
		if p.x == last.x || p.y == last.y {
			acceptExit(path, pathCost, p)
			return
		}
		if !inside(p) {
			return
		}
		if !denseIntegerNode(last) {
			dx, dy := math.Abs(last.x-p.x), math.Abs(last.y-p.y)
			cost := pathCost + (dx+dy)*planarGridLength
			try := true
			if old, ok := byExit[p]; ok && old.cost < cost-1e-8 {
				try = false
			}
			if z := p.z; z >= last.z && z >= endpoint.a.z && z >= 0 && z <= transportMaxHeight {
				if high := ceilings[int(math.Ceil(z))].high; high > 0 && cost > high+1e-8 {
					try = false
				}
			}
			if try {
				for _, v := range [...]vector{{last.x, p.y, last.z}, {p.x, last.y, last.z}} {
					if len(path) == 1 && (v.x-last.x)*outward.x+(v.y-last.y)*outward.y < -conveyorMotionEpsilon {
						continue
					}
					length := math.Abs(v.x-last.x) + math.Abs(v.y-last.y)
					if index.polarFrame == nil && (!denseSpanLengthAllowed(length*length*planarGridLength*planarGridLength) || !denseSpanLengthAllowed((dx+dy-length)*(dx+dy-length)*planarGridLength*planarGridLength+(p.z-v.z)*(p.z-v.z)*1.3333333*1.3333333)) {
						continue
					}
					if len(path) > 1 && !transportShortcutForward(path[len(path)-2], last, v) {
						continue
					}
					// 同层折角若先穿过实物带，再试一个按两段长度共同爬坡的接头。保留平角原候选与原有净距验证。
					if env.disableVerticalBelts && p.z > last.z && index.crossings != nil {
						if corner, ok := index.gradePortalCorner(last, v, p); ok && clearNew(path, corner) {
							acceptExit(work.extend(path, corner), pathCost+denseRouteLength([]vector{last, corner}), p)
						}
					}
					if !clearNew(path, v) {
						continue
					}
					acceptExit(work.extend(path, v), pathCost+length*planarGridLength, p)
				}
			}
		}
	}
	last := base[len(base)-1]
	// 老整数口优先保持原有短接，分数口允许邻近整格，但不能退回低轨内部。
	appendCandidate(base, denseRouteLength(base), vector{math.Round(last.x + outward.x), math.Round(last.y + outward.y), math.Round(last.z)})
	stems := [][]vector{base}
	if !fixedGroundStem {
		for _, length := range []float64{.5, 1} {
			stem := vector{last.x + outward.x*length, last.y + outward.y*length, last.z}
			if clearNew(base, stem) {
				stems = append(stems, work.extend(base, stem))
			}
		}
	}
	// 目标接头的前向和直升同时穿带时，先在侧边换列，再以原来的正交爬坡接入上层。
	// 复用主端口的去重、净距与层限，保持固定边界接桩不变，避免沿单一方向补搜整条线路。
	if !env.disableVerticalBelts && !sourceSide && !fixedGroundStem && index.crossings != nil && denseIntegerNode(last) && last.z+1 <= maximumHeight {
		forward := vector{last.x + outward.x, last.y + outward.y, last.z}
		upper := vector{last.x, last.y, last.z + 1}
		if index.crossings.segment(last, forward) >= conveyorCrossCost && index.crossings.segment(last, upper) >= conveyorCrossCost {
			for _, side := range [...]float64{-1, 1} {
				across := vector{last.x - side*outward.y, last.y + side*outward.x, last.z}
				if !clearNew(base, across) || index.crossings.segment(last, across) >= conveyorCrossCost {
					continue
				}
				ramp := vector{across.x + outward.x, across.y + outward.y, last.z + 1}
				if index.crossings.segment(across, ramp) >= conveyorCrossCost {
					continue
				}
				branch := work.extend(base, across)
				acceptExit(branch, denseRouteLength(branch), ramp)
			}
		}
	}
	for _, stem := range stems {
		origin := stem[len(stem)-1]
		// 若沿带头方向的短直段已落到整格，原地竖升可能穿过现有横带。
		// 保留竖直备选，补充沿整数轴前进一格、分两段抬升的连续坡道，端口数和原有高度约束不变。
		if !env.disableVerticalBelts && sourceSide && len(stem) == 2 && denseIntegerNode(origin) && origin.z+2 <= maximumHeight && index.crossings != nil {
			top := origin
			top.z += 2
			if index.crossings.segment(origin, top) >= conveyorCrossCost {
				for _, step := range [...]vector{{x: -1}, {x: 1}, {y: -1}, {y: 1}} {
					if step.x*outward.x+step.y*outward.y < -conveyorMotionEpsilon {
						continue
					}
					ramp := vector{x: origin.x + .5*step.x, y: origin.y + .5*step.y, z: origin.z + 1}
					end := vector{x: origin.x + step.x, y: origin.y + step.y, z: top.z}
					if !clearNew(stem, ramp) || index.crossings.segment(origin, ramp) != 0 || index.crossings.segment(ramp, end) != 0 {
						continue
					}
					path := work.extend(stem, ramp)
					acceptExit(path, denseRouteLength(path), end)
				}
			}
		}
		// 受限时不能在同一平面点逐层爬升。改为以同层和相邻上半层作为正交接头，
		// 让原有的端口净距、预留、转角和分层带路代价共同选择真实路径。
		if env.disableVerticalBelts {
			baseZ := math.Ceil(origin.z*2) / 2
			cost := denseRouteLength(stem)
			for z := baseZ; z <= min(maximumHeight, origin.z+.5); z += .5 {
				if len(stem) > 1 && z == origin.z && env.routeGridPoint(origin) {
					acceptExit(stem[:len(stem)-1], denseRouteLength(stem[:len(stem)-1]), origin)
				}
				for dx := -1.; dx <= 1; dx++ {
					for dy := -1.; dy <= 1; dy++ {
						appendCandidate(stem, cost, vector{math.Round(origin.x) + dx, math.Round(origin.y) + dy, z})
					}
				}
			}
			continue
		}
		reachable := append(work.reachable[:0], stem)
		for z := math.Ceil(origin.z*2) / 2; z <= maximumHeight; z += .5 {
			path := stem
			if z > origin.z+1e-9 {
				point := vector{origin.x, origin.y, z}
				var selected []vector
				for i := len(reachable) - 1; i >= 0; i-- {
					previous := reachable[i]
					if z-previous[len(previous)-1].z > denseRouteMaximumSpan/1.3333333 {
						break
					}
					if (selected == nil || len(previous) < len(selected)) && clearNew(previous, point) {
						selected = previous
					}
				}
				if selected == nil {
					continue
				}
				path = work.extend(selected, point)
				reachable = append(reachable, path)
			}
			point := path[len(path)-1]
			pathCost := denseRouteLength(path)
			if denseIntegerNode(point) && len(path) > 1 {
				candidate := densePortalChoice{prefix: path[:len(path)-1], end: point, cost: pathCost, height: point.z}
				candidate.cost += placementCost(candidate.prefix, point)
				if old, exists := byExit[point]; !exists || candidate.cost < old.cost {
					store(candidate)
				}
			}
			for dx := -1.; dx <= 1; dx++ {
				for dy := -1.; dy <= 1; dy++ {
					appendCandidate(path, pathCost, vector{math.Round(point.x) + dx, math.Round(point.y) + dy, math.Round(z)})
				}
			}
		}
		work.reachable = reachable
	}
	// 塔、分流器或半格机排给出的带头可能横纵都不在整数格上。只在附近没有出口时沿真实朝向短距伸出，
	// 对齐一个轴后再转入主网格。不能借用主网格的纯竖直边，也不能横穿机体对角跳到整格。
	if env.disableVerticalBelts && !fixedGroundStem && len(byExit) == 0 && !env.routeGridPoint(last) {
		for _, exit := range [...]vector{outward, {-outward.y, outward.x, 0}, {outward.y, -outward.x, 0}} {
			env.reachGradeLane(base, exit, maximumHeight, clearNew, work.extend, appendCandidate)
		}
	}
	if cap(work.choices) < len(byExit) {
		work.choices = make([]densePortalChoice, 0, len(byExit))
	}
	portals := work.choices[:0]
	for _, portal := range byExit {
		portals = append(portals, portal)
	}
	work.choices = portals
	knownDirection := env.conveyorNeighbour(endpoint, sourceSide) != nil || sourceSide && index.boundarySegment(endpoint.a, endpoint.a)
	sort.Slice(portals, func(i, j int) bool {
		a, c := portals[i], portals[j]
		if a.height != c.height {
			return a.height < c.height
		}
		if math.Abs(a.cost-c.cost) > 1e-9 {
			return a.cost < c.cost
		}
		if len(a.prefix) != len(c.prefix) {
			return len(a.prefix) < len(c.prefix)
		}
		x, y := a.end, c.end
		// 每层只保留两个出口。距离相同时优先沿接头切线直出，防止坐标排序让两条侧向支路占满名额。
		if knownDirection {
			forwardA := (x.x-endpoint.a.x)*outward.x + (x.y-endpoint.a.y)*outward.y
			forwardC := (y.x-endpoint.a.x)*outward.x + (y.y-endpoint.a.y)*outward.y
			if math.Abs(forwardA-forwardC) > 1e-6 {
				return forwardA > forwardC
			}
		}
		if x.x != y.x {
			return x.x < y.x
		}
		if x.y != y.y {
			return x.y < y.y
		}
		return x.z < y.z
	})
	return batch.selectPortals(portals, work.levels)
}

// densePathClear 职责：复核完整接驳带链的节点、静态盒和距离；使用：提交前；边界：只复用两端实体，跨物料或路径自身近点直接拒绝。
func (env *transportEnvironment) densePathClear(points []vector, source, target *placed) bool {
	if env.gradeDockReturns(points, source, target) {
		return false
	}
	firstLinks := env.densePorts.linkedPortBuildings(source, true)
	lastLinks := env.densePorts.linkedPortBuildings(target, false)
	self := newDenseRouteSelfIndex(len(points))
	// 边界只覆盖入厂部分，同条带的多个折角也会触发独立带段净距检查。
	var inline [8]int
	boundaryEnds := inline[:0]
	for i, point := range points {
		if point.z+1e-6 < env.minimum.z {
			return false
		}
		var reused *placed
		if i == 0 {
			reused = source
		}
		if i == len(points)-1 {
			reused = target
		}
		if reused == nil && !env.densePorts.nodeClear(point, nil) {
			return false
		}
		if i > 0 {
			permissions := densePortalLinkPermissions(firstLinks, i-1, i)
			for owner, allowed := range densePortalLinkPermissions(lastLinks, len(points)-i, len(points)-i-1) {
				if permissions == nil {
					permissions = map[*placed][2]bool{}
				}
				previous := permissions[owner]
				permissions[owner] = [2]bool{previous[0] || allowed[0], previous[1] || allowed[1]}
			}
			if !env.gradeOK(points[i-1], point) || !env.reservedSpanClear(points[i-1], point, source, target) || !env.densePorts.spanClearWithLinks(points[i-1], point, permissions) {
				return false
			}
		}
		if !self.addClear(env.densePorts.world(point)) {
			return false
		}
		if i > 0 && env.densePorts.boundarySegment(points[i-1], point) {
			if !self.boundaryLegClear(boundaryEnds) {
				return false
			}
			boundaryEnds = append(boundaryEnds, i)
		}
	}
	return !env.densePorts.planned || conveyorSimplePath(points)
}

// findDenseTransportPathPrimary 职责：按完整端口路线代价比较低层接驳和避障跨越；使用：密铺直连及配送；边界：返回不含源且包含复用目标的路径，合流索引保持原尾链身份，取消丢弃未提交结果。
func (env *transportEnvironment) findDenseTransportPathPrimary(ctx context.Context, route *transportRoute, tail []*placed, incoming map[*placed]int, preferred vector, visible ...[]vector) (points []vector, tailIndex, expanded, maximum, searches int) {
	tailIndex = -1
	if ctx.Err() != nil {
		return
	}
	source, target := route.transportSource(), route.end
	var targetPortals []denseRoutePortal
	if len(tail) == 0 {
		fallback := vector{x: -1}
		if route.to != nil {
			fallback = denseRotateVector(fallback, route.to.quarterTurns)
		}
		// 裸带回收边界保持既有东向入口；塔/箱黑盒由真实内侧邻居确定方向。
		targetPortals = env.densePortalsInto(&env.densePorts.portals.targets, target, source, target, fallback, false, route.to == nil && route.edge.FlowKind == "leftover" && route.boundary == route.end)
	}
	// 已通过实物净空的直接走廊作为首个可行解，给每个前缀和主路同一上界。不得借用到合流尾段。
	var initial []vector
	initialCost := math.Inf(1)
	if len(tail) == 0 {
		if len(visible) > 0 && len(visible[0]) > 0 {
			initial = make([]vector, len(visible[0])+1)
			initial[0] = source.a
			copy(initial[1:], visible[0])
			intent := env.conveyorEndpoints(source, target, nil)
			initialCost = env.transportPathCost(initial) + intent.complete(initial, -1)
		}
		if len(targetPortals) == 0 {
			if len(initial) > 0 {
				return initial[1:], -1, 0, 0, 0
			}
			return
		}
	}
	tried := map[vector]bool{}
	bounded, excluded := 0, 0
	defer func() {
		if bounded > 0 {
			recordCandidatePlans(ctx, "transport-prefix-cost-floor", bounded, bounded-excluded, 0)
		}
	}()
	initialHeight := math.Min(transportMaxHeight, math.Max(0, math.Ceil(source.a.z)))
	best := initial
	bestIndex, bestLength, bestCost := -1, math.MaxInt, initialCost
	if len(best) > 0 {
		bestLength = len(best)
	}
	top := env.maximum.z
	// 受限接头只能平移或增加半层。更高的主路仍然开放，避免重复生成完全相同的端头。
	if env.disableVerticalBelts {
		top = min(top, math.Ceil(source.a.z+.5))
	}
	for height := initialHeight; height <= top; height++ {
		for _, prefix := range env.densePortalsInto(&env.densePorts.portals.origins, source, source, target, preferred, true, false, height) {
			if ctx.Err() != nil {
				return nil, -1, expanded, maximum, searches
			}
			start := prefix.points[len(prefix.points)-1]
			if tried[start] {
				continue
			}
			tried[start] = true
			prefixCost := env.transportPathCost(prefix.points)
			if env.densePrefixDominated(prefix.points, tail, prefixCost, bestCost) {
				continue
			}
			if len(tail) == 0 && !math.IsInf(bestCost, 1) {
				bounded++
				if !env.densePrefixCanBeat(prefix.points, prefixCost, bestCost, targetPortals) {
					excluded++
					continue
				}
			}
			full, selected, cost, length, steps, peak, calls := env.findDenseTransportPrefixPath(ctx, route, tail, incoming, prefix, targetPortals, bestCost)
			expanded, maximum, searches = expanded+steps, max(maximum, peak), searches+calls
			if len(full) > 0 && (len(initial) > 0 || env.directCapacityObstacles() != nil && len(tail) == 0) && !env.usesConveyorDirections(ctx) {
				cost += env.conveyorEndpoints(source, target, nil).complete(full, -1)
				if env.directCapacityObstacles() != nil && !conveyorSimplePath(full) {
					cost += conveyorOverlapCost
				}
			}
			if len(full) > 0 && (cost < bestCost || cost == bestCost && length < bestLength) {
				best, bestIndex, bestCost, bestLength = full, selected, cost, length
			}
		}
		if ctx.Err() != nil {
			return nil, -1, expanded, maximum, searches
		}
		if len(best) > 0 {
			// 首个可达高度若与已铺轨道相交，继续比较附近两个整数层的首段。原解作为上界，不重复展开已检查的出口。
			// 两层可跨过地面带和紧邻的高架。无冲突、达到局部范围或未启用连续段索引时立即收束。
			top = min(top, height+2)
			c := env.densePorts.crossings
			if c == nil || c.cost(best) < conveyorCrossCost {
				return best[1:], bestIndex, expanded, maximum, searches
			}
			if env.disableVerticalBelts && bestIndex > 0 && source.a.z > 0 {
				if alternative, anchor := env.joinGradeAisle(route, tail, incoming, preferred, bestIndex, bestCost); anchor >= 0 {
					return alternative[1:], anchor, expanded, maximum, searches
				}
			}
			if height+1 > top {
				return best[1:], bestIndex, expanded, maximum, searches
			}
		}
	}
	return
}
