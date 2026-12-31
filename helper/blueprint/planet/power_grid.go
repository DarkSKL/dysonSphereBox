package planet

// 文件职责：连通原版火电与新建设施；使用：整星装配前；边界：无法连通则返回具体用电设备。

import (
	"container/heap"
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/transport"
)

// powerNode 职责：保存已接节点的球面位姿和实际原型能力；使用：供电路由；边界：只包含火电和特斯拉塔。
type powerNode struct {
	position       Position
	point          placement.Vector
	connect, cover float64
}

// wireEntry 职责：缓存在原版网格上的搜索路径及代价；使用：故障绕路；边界：父索引由同一搜索产生。
type wireEntry struct {
	node          powerNode
	parent, depth int
	score         float64
}

// wireQueue 职责：按估计余程选候选；使用：有界路径搜索；边界：平分时按登记顺序确定。
type wireQueue struct {
	entries *[]wireEntry
	order   []int
}

// Len 职责：汇报候选数；使用：heap；边界：不含已访问节点。
func (q wireQueue) Len() int { return len(q.order) }

// Less 职责：比较路径优先级；使用：heap；边界：得分相同用登记序。
func (q wireQueue) Less(i, j int) bool {
	a, b := q.order[i], q.order[j]
	left, right := (*q.entries)[a].score, (*q.entries)[b].score
	return left < right || left == right && a < b
}

// Swap 职责：交换堆元素；使用：heap；边界：路径祖先索引不变。
func (q wireQueue) Swap(i, j int) { q.order[i], q.order[j] = q.order[j], q.order[i] }

// Push 职责：将登记索引放入堆；使用：heap；边界：输入必须为 int。
func (q *wireQueue) Push(value any) { q.order = append(q.order, value.(int)) }

// Pop 职责：返回堆尾候选；使用：heap；边界：调用时不允许空堆。
func (q *wireQueue) Pop() any {
	i := len(q.order) - 1
	value := q.order[i]
	q.order = q.order[:i]
	return value
}

// powerNodeRadii 提供同一版原型中的连线和覆盖半径，供布杆与完成图复核共同使用。
func powerNodeRadii() map[int16][2]float64 {
	// 原版 25955035 resources.assets 的 PowerDesc，单位游戏米。
	return map[int16][2]float64{2201: {22.5, 10.5}, 2203: {16.5, 7.7}, 2204: {11.75, 4.5}, 2205: {6.75, 0}, 2206: {4.2, 0}, 2208: {22.5, 10.5}, 2209: {15.5, 7}, 2210: {15, 5}, 2211: {11.75, 4.5}, 2213: {22, 0}}
}

// fixedGridIntact 在设备原址替换后只读复核已有电网。先查电源及所有固定节点的连通分量，
// 再按真实单精度距离核对每个用电点。已经落位的图不得重复铺杆或借用额外电力。
func fixedGridIntact(ctx context.Context, req *Request, devices *facts.Catalog) bool {
	if devices == nil || req == nil || ctx.Err() != nil {
		return false
	}
	radii := powerNodeRadii()
	source := req.externalGrid
	var nodes []powerNode
	for _, o := range req.Objects {
		f, ok := devices.Lookup(int(o.Building.ItemID))
		if !ok || f.Power == nil || !f.Power.Node {
			continue
		}
		r, known := radii[o.Building.ItemID]
		if !known {
			return false
		}
		nodes = append(nodes, powerNode{o.First, powerGridPoint(o.First), r[0], r[1]})
		generator := f.Power.Generator || f.Power.Exchanger && len(o.Building.Parameters) > 0 && o.Building.Parameters[0] == -1
		if f.Power.Gamma && len(o.Building.Parameters) > 0 && o.Building.Parameters[0] == 1208 {
			generator = false
		}
		source = source || generator
	}
	if !source || len(nodes) == 0 {
		return false
	}
	network, _ := fixedPowerComponent(ctx, nil, nodes)
	if len(network) != len(nodes) {
		return false
	}
	var coverage powerCoverageIndex
	for i, o := range req.Objects {
		if i%256 == 0 && search.Checkpoint(ctx) != nil {
			return false
		}
		f, ok := devices.Lookup(int(o.Building.ItemID))
		if ok && f.Power != nil && !f.Power.Node && f.Power.Work > 0 && !coverage.covers(network, powerGridPoint(o.First)) {
			return false
		}
	}
	return ctx.Err() == nil
}

// connectPowerGrid 职责：为离散设备布置真实连通电力节点；使用：已有额定火电；边界：依据原版电力塔半径和连接距离。
func connectPowerGrid(ctx context.Context, req *Request, catalog *placement.Catalog, deviceFacts *facts.Catalog) error {
	cover, err := transport.TeslaPowerCoverRadius()
	if err != nil {
		return err
	}
	reach, err := transport.TeslaPowerConnectDistance()
	if err != nil {
		return err
	}
	point := powerGridPoint
	var network []powerNode
	radii := powerNodeRadii()
	var targets []Object
	for _, object := range req.Objects {
		fact, ok := deviceFacts.Lookup(int(object.Building.ItemID))
		if !ok || fact.Power == nil || !fact.Power.Node {
			continue
		}
		source := fact.Power.Generator || fact.Power.Exchanger && len(object.Building.Parameters) > 0 && object.Building.Parameters[0] == -1
		if fact.Power.Gamma && len(object.Building.Parameters) > 0 && object.Building.Parameters[0] == 1208 {
			source = false
		}
		if source && len(network) == 0 {
			radius := radii[object.Building.ItemID]
			network = append(network, powerNode{object.First, point(object.First), radius[0], radius[1]})
		} else {
			targets = append(targets, object)
		}
	}
	if len(network) == 0 {
		if !req.externalGrid {
			return fmt.Errorf("未生成可供电节点")
		}
		if len(targets) > 0 {
			root := targets[0]
			radius := radii[root.Building.ItemID]
			network = append(network, powerNode{root.First, point(root.First), radius[0], radius[1]})
			targets = targets[1:]
		} else {
			p, ok := req.standaloneSite(extendOccupancy(*req, catalog), catalog)
			if !ok {
				return fmt.Errorf("没有可用的已有电网接入点落位")
			}
			req.Objects = append(req.Objects, Object{First: p, Second: p, Module: "电网接入", Building: blueprint.Building{Index: nextObjectIndex(req.Objects), ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}})
			network = append(network, powerNode{p, point(p), reach, cover})
		}
	}
	fixedNodes := len(targets)
	for _, object := range req.Objects {
		fact, ok := deviceFacts.Lookup(int(object.Building.ItemID))
		if ok && fact.Power != nil && fact.Power.Work > 0 && !fact.Power.Node {
			targets = append(targets, object)
		}
	}
	occupied := newObstacleIndex(append(append([]Obstacle(nil), req.Obstacles...), req.minerals...))
	nodeSpacing := obstacleIndex{}
	poleBuilding := blueprint.Building{ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}
	poleShapes, err := catalog.Shapes(poleBuilding.ItemID, poleBuilding.ModelIndex)
	if err != nil {
		return err
	}
	// 原版杆体从地面延伸到盒顶。带高于盒顶的部分按实际垂直余量判断。
	poleHeight := float64(poleShapes[0].Position[1]+poleShapes[0].Extents[1]) / float64(geometry.LayerPitch)
	var minerBoxes, splitterBoxes obstacleBoxes
	for _, object := range req.Objects {
		if object.Building.ItemID == 2020 {
			// 十字建造盒的水平半径未覆盖分流器选择盒的四角，独立登记，仍保留原占地。
			box, err := splitterSelectionBox(object, catalog)
			if err != nil {
				return err
			}
			splitterBoxes.add(&box)
		}
		if object.Building.ItemID == 2316 {
			// 大矿机向后伸出的机翼超过电杆的供电半径。按本图确定的朝向登记机身和支脚。
			if err := addPowerMinerBoxes(&minerBoxes, object, catalog); err != nil {
				return err
			}
			continue
		}
		radius := groundRadius(catalog, object.Building)
		first, second := object.First, object.Second
		if object.Building.ItemID >= 2001 && object.Building.ItemID <= 2003 {
			first.Height -= min(poleHeight, max(0, first.Height))
			second.Height -= min(poleHeight, max(0, second.Height))
		}
		occupied.add(Obstacle{Position: first, Radius: radius})
		if second != first {
			occupied.add(Obstacle{Position: second, Radius: radius})
		}
		if fact, ok := deviceFacts.Lookup(int(object.Building.ItemID)); ok && fact.Power != nil && fact.Power.Node {
			nodeSpacing.add(Obstacle{Position: object.First, Radius: 3.55})
		}
	}
	index := nextObjectIndex(req.Objects)
	poleRadius := groundRadius(catalog, poleBuilding)
	var joined map[Position]bool
	var supply powerCoverageIndex
	for ordinal, target := range targets {
		if err := search.Checkpoint(ctx); err != nil {
			return err
		}
		targetPoint := point(target.First)
		fact, _ := deviceFacts.Lookup(int(target.Building.ItemID))
		isNode := fact.Power != nil && fact.Power.Node
		if isNode && joined[target.First] {
			continue
		}
		if !isNode && supply.covers(network, targetPoint) {
			continue
		}
		targetReach, targetCover := 0.0, 0.0
		if radius, ok := radii[target.Building.ItemID]; ok {
			targetReach, targetCover = radius[0], radius[1]
		}
		available := func(p Position) bool {
			w, err := world(p)
			if err != nil || occupied.conflicts(w, poleRadius) || nodeSpacing.conflicts(w, 0) ||
				splitterBoxes.staticConflict(w, poleBuilding.Yaw, poleShapes) {
				return false
			}
			if len(minerBoxes) > 0 {
				top := p
				top.Height += poleHeight
				end, err := world(top)
				if err != nil || minerBoxes.spanConflict(w, end, poleRadius) {
					return false
				}
			}
			probe := Object{Building: poleBuilding, First: p, Second: p}
			return !req.terrainConflict([]Object{probe}, catalog)
		}
		path, err := findPowerPath(ctx, network, targetPoint, targetReach, reach, cover, available, point)
		if err != nil && ctx.Err() == nil && target.Building.ItemID == 2306 && reach > 21.5 {
			// 岸线间可能跨过 20 米但仍在原版电杆通电距离内。仅原搜失败的水泵补查较长步幅。
			if alternate, retry := findPowerPathWithRadii(ctx, network, targetPoint, targetReach, reach, cover, available, point,
				[]float64{reach - .25, reach - 1.5, 20, 15, 10, 6, 4.5}); retry == nil {
				path, err = alternate, nil
			}
		}
		var component []powerNode
		if missed, ok := err.(*wireMiss); ok && isNode && targetReach > 0 && ctx.Err() == nil {
			// 设备登记顺序与电线连通无关，工区内部已摆好的杆可能从另一端接入。
			var fixed []powerNode
			for _, other := range targets[ordinal:fixedNodes] {
				if r, ok := radii[other.Building.ItemID]; ok {
					fixed = append(fixed, powerNode{other.First, point(other.First), r[0], r[1]})
				}
			}
			var connected bool
			component, connected = fixedPowerComponent(ctx, network, fixed)
			if !connected && len(component) > 0 {
				var retry error
				path, retry = missed.bridge(ctx, network, component, reach, cover, available)
				if retry != nil {
					return retry
				}
				connected = len(path) > 0
			}
			if stop := search.Checkpoint(ctx); stop != nil {
				return stop
			}
			if connected {
				err = nil
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failure := &Error{PlanetID: req.PlanetID, Item: target.Item, Module: "电网", Code: "PLANET_POWER_GRID", Message: fmt.Sprintf("无法将设备 %d（原型 %d，经纬 %.4f, %.4f）接入火电：%v", target.Building.Index, target.Building.ItemID, target.First.Longitude, target.First.Latitude, err)}
			return liquidGridFailure(req, target, network, failure)
		}
		for _, n := range path {
			pole := Object{Building: poleBuilding, First: n.position, Second: n.position, Item: target.Item, Module: "电网"}
			pole.Building.Index = index
			index++
			req.Objects = append(req.Objects, pole)
			occupied.add(Obstacle{Position: n.position, Radius: poleRadius})
			nodeSpacing.add(Obstacle{Position: n.position, Radius: 3.55})
			network = append(network, n)
		}
		if len(component) > 0 {
			network = append(network, component...)
			if joined == nil {
				joined = map[Position]bool{}
			}
			for _, node := range component {
				joined[node.position] = true
			}
		} else if isNode {
			network = append(network, powerNode{target.First, targetPoint, targetReach, targetCover})
		}
	}
	return nil
}

// powerCoverageIndex 只登记当前已接电节点的供电范围，新增杆在下一次用电设备查询前加入。
// 节点间连线和未获电设备的绕障仍走完整寻路，已有覆盖只需命中一个节点。
type powerCoverageIndex struct {
	indexed int
	cells   map[uint32][]int
}

// covers 按地表归一后的世界点定位 16 米体素，再按原版单精度半径核对命中的节点。
func (idx *powerCoverageIndex) covers(network []powerNode, target placement.Vector) bool {
	if idx.cells == nil {
		idx.cells = make(map[uint32][]int)
	}
	for i := idx.indexed; i < len(network); i++ {
		node := &network[i]
		// 只为分桶向外取整一米，包住单精度相减舍入边界。是否供电仍由下方平方距离判断。
		reach := math.Floor(node.cover) + 1
		for x := obstacleCell(node.point[0] - reach); x <= obstacleCell(node.point[0]+reach); x++ {
			for y := obstacleCell(node.point[1] - reach); y <= obstacleCell(node.point[1]+reach); y++ {
				for z := obstacleCell(node.point[2] - reach); z <= obstacleCell(node.point[2]+reach); z++ {
					key := obstacleCellKey(x, y, z)
					idx.cells[key] = append(idx.cells[key], i)
				}
			}
		}
	}
	idx.indexed = len(network)
	key := obstacleCellKey(obstacleCell(target[0]), obstacleCell(target[1]), obstacleCell(target[2]))
	for _, i := range idx.cells[key] {
		node := &network[i]
		radius := float32(node.cover)
		if powerGridDistanceSquared(node.point, target) <= radius*radius {
			return true
		}
	}
	return false
}

// addPowerMinerBoxes 使用终检的模型与球面旋转登记本图大矿机。电杆整根立柱须避开整体建造盒和伸出盒外的机翼。
func addPowerMinerBoxes(index *obstacleBoxes, miner Object, catalog *placement.Catalog) error {
	b := miner.Building
	origin, err := world(miner.First)
	if err != nil {
		return err
	}
	shapes, err := catalog.Shapes(b.ItemID, b.ModelIndex)
	if err != nil {
		return err
	}
	if envelope, ok := catalog.BuildEnvelope(b.ItemID, b.ModelIndex); ok {
		shapes = append(shapes, envelope)
	}
	point := placement.Vector{float64(origin.X), float64(origin.Y), float64(origin.Z)}
	for _, shape := range shapes {
		box, err := buildcore.CrossGroupSurfaceBox(point, b.Yaw, shape)
		if err != nil {
			return err
		}
		index.add(&box)
	}
	return nil
}

// liquidGridFailure 将本轮未获电的采液点反馈给分工层。只有前面水泵和接驳塔均获电的连续产量可作为重试上限。
func liquidGridFailure(req *Request, target Object, network []powerNode, cause error) error {
	if target.Building.ItemID != 2306 {
		return cause
	}
	supplied := func(position Position) bool {
		p := powerGridPoint(position)
		for _, node := range network {
			radius := float32(node.cover)
			if radius > 0 && powerGridDistanceSquared(node.point, p) <= radius*radius {
				return true
			}
		}
		return false
	}
	for i, failed := range req.mineCoverage {
		if failed.BuildingIndex != int(target.Building.Index) || failed.FacilityID != 2306 || failed.ItemID != target.Item {
			continue
		}
		var available float64
		for _, mine := range req.mineCoverage[:i] {
			if mine.ItemID != failed.ItemID || mine.FacilityID != 2306 {
				continue
			}
			// 采液登记的下一个实体是它直连的接驳塔；后续重分工将重新建泵、铺带和接电。
			if !supplied(mine.Position) || !supplied(req.Objects[mine.BuildingIndex+1].First) {
				break
			}
			available += mine.RatePerMinute
		}
		return &industryplan.SourcePlacementError{ItemID: failed.ItemID, AvailableRatePerMinute: available, Err: cause}
	}
	return cause
}

// fixedPowerComponent 查找首个待接节点的固定分量。未碰到带电网时，分量只作补接候选，不能登记为已供电。
func fixedPowerComponent(ctx context.Context, network, fixed []powerNode) ([]powerNode, bool) {
	if len(fixed) == 0 {
		return nil, false
	}
	linked := func(a, b powerNode) bool {
		r := float32(max(a.connect, b.connect))
		return powerGridDistanceSquared(a.point, b.point) <= r*r
	}
	component := []powerNode{fixed[0]}
	remaining := fixed[1:]
	connected := false
	for i := 0; i < len(component); i++ {
		if search.Checkpoint(ctx) != nil {
			return nil, false
		}
		current := component[i]
		if !connected {
			for _, source := range network {
				if linked(source, current) {
					connected = true
					break
				}
			}
		}
		next := remaining[:0]
		for _, node := range remaining {
			if linked(current, node) {
				component = append(component, node)
			} else {
				next = append(next, node)
			}
		}
		remaining = next
	}
	return component, connected
}

// findPowerPath 职责：寻找可绕过矿区或液面的原版节点链；使用：电网组件连接；边界：按真实半径及单精度平方距离判断连接与覆盖。
func findPowerPath(ctx context.Context, starts []powerNode, target placement.Vector, targetReach, reach, cover float64,
	available func(Position) bool, point func(Position) placement.Vector) ([]powerNode, error) {
	return findPowerPathWithRadii(ctx, starts, target, targetReach, reach, cover, available, point, []float64{20, 15, 10, 6, 4.5})
}

// findPowerPathWithRadii 用相同原版距离、占位与地形规则核对给定步幅。单次搜索中 available 仅由位置决定，吸附后的实际距离必须仍可通电。
func findPowerPathWithRadii(ctx context.Context, starts []powerNode, target placement.Vector, targetReach, reach, cover float64,
	available func(Position) bool, point func(Position) placement.Vector, radii []float64) ([]powerNode, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := func(node powerNode) float32 {
		value := node.cover
		if targetReach > 0 {
			value = max(node.connect, targetReach)
		}
		return float32(value)
	}
	covered := func(node powerNode) bool {
		radius := limit(node)
		return powerGridDistanceSquared(node.point, target) <= radius*radius
	}
	margin := func(node powerNode) float64 {
		return math.Sqrt(float64(powerGridDistanceSquared(node.point, target))) - float64(limit(node))
	}
	targetDirection := unitVector(target)
	estimate := func(p placement.Vector) float64 {
		// 球面弧长用于远距离引导，弦长在接近背面时几乎不给搜索方向。
		cosine := max(-1, min(1, unitVector(p).Dot(targetDirection)))
		return math.Acos(cosine) * (200.0 / 20.0) * 2.5
	}
	var entries []wireEntry
	queue := &wireQueue{entries: &entries}
	best := math.Inf(1)
	for _, start := range starts {
		radius := limit(start)
		squared := powerGridDistanceSquared(start.point, target)
		if squared <= radius*radius {
			return nil, nil
		}
		gap := math.Sqrt(float64(squared)) - float64(radius)
		best = min(best, gap)
	}
	var seen wireVisits
	for _, start := range starts {
		quality := margin(start)
		if quality > best+30 {
			continue
		}
		entries = append(entries, wireEntry{node: start, parent: -1, score: estimate(start.point)})
		heap.Push(queue, len(entries)-1)
		seen.recordStart(start.position)
	}
	for visited := 0; queue.Len() > 0 && visited < 500000; visited++ {
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		i := heap.Pop(queue).(int)
		current := entries[i]
		if covered(current.node) {
			return wirePath(entries, i), nil
		}
		up := unitVector(current.node.point)
		dir := target.Sub(current.node.point)
		along := unitVector(dir.Sub(up.Scale(dir.Dot(up))))
		if along == (placement.Vector{}) {
			along = unitVector(up.Cross(placement.Vector{0, 1, 0}))
		}
		across := along.Cross(up)
		for _, radius := range radii {
			for _, direction := range wireDirections {
				p, row, column := snapWirePoint(current.node.point.Add(along.Scale(radius * direction.cos)).Add(across.Scale(radius * direction.sin)))
				word, bit := seen.cell(row, column)
				if word == nil || *word&bit != 0 {
					continue
				}
				if !available(p) {
					// 本轮占用与地形不变。位图大小受原版网格约束，可记住全部受阻落点。
					*word |= bit
					continue
				}
				v := point(p)
				connection := float32(max(current.node.connect, reach))
				if gap := powerGridDistanceSquared(v, current.node.point); gap < 3.55*3.55 || gap > connection*connection {
					continue
				}
				next := powerNode{p, v, reach, cover}
				if !wirePathClear(entries, current.parent, next) {
					continue
				}
				left := margin(next)
				best = min(best, left)
				*word |= bit
				entries = append(entries, wireEntry{node: next, parent: i, depth: current.depth + 1, score: float64(current.depth+1) + estimate(v)})
				heap.Push(queue, len(entries)-1)
			}
		}
	}
	missed := &wireMiss{gap: max(best, 0)}
	if targetReach > 0 {
		missed.entries = entries
	}
	return nil, missed
}

// powerGridPoint 职责：复现原版电网按实体高度归一到地表的接电点；使用：节点与消费者距离；边界：仅供电判断归一，不改变建筑、碰撞或分拣器端点。
func powerGridPoint(position Position) placement.Vector {
	w, _ := world(position)
	x, y, z := float32(w.X), float32(w.Y), float32(w.Z)
	altitude := float32(math.Sqrt(float64(x*x + y*y + z*z)))
	scale := altitude / (200 + float32(geometry.BaseLift))
	return placement.Vector{float64(x / scale), float64(y / scale), float64(z / scale)}
}

// powerGridDistanceSquared 职责：复用原版逐分量单精度距离运算；使用：供电边界；边界：输入为同一行星的已映射接电点，不附加容差。
func powerGridDistanceSquared(left, right placement.Vector) float32 {
	frame := geometry.PlanetWorldFrame()
	value, _ := geometry.DistanceSquared32(
		geometry.WorldPoint{Frame: frame, X: geometry.WorldLength(left[0]), Y: geometry.WorldLength(left[1]), Z: geometry.WorldLength(left[2])},
		geometry.WorldPoint{Frame: frame, X: geometry.WorldLength(right[0]), Y: geometry.WorldLength(right[1]), Z: geometry.WorldLength(right[2])})
	return value
}

// unitVector 职责：获取稳定方向；使用：电网节点搜索；边界：零长度向量保持零。
func unitVector(v placement.Vector) placement.Vector {
	if length := math.Sqrt(v.Dot(v)); length > 0 {
		return v.Scale(1 / length)
	}
	return v
}
