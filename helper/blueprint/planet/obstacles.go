package planet

// 文件职责：检查存量建筑和预建造空间；使用：选址及地基屏蔽；边界：采用已知存量范围的保守球体。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// obstacleBox 职责：保留存档占位及保守半径；使用：球面快速筛选；边界：不修改对象。
type obstacleBox struct {
	center placement.Vector
	radius float64
}

// stationObstacle 职责：保留物流塔中心及原型；使用：原版塔间最小距离核对；边界：不将专用塔距扩成普通设施禁建区。
type stationObstacle struct {
	center  geometry.WorldPoint
	item    int16
	planned bool
}

// plannedPowerNode 保存本图已占用的节点坐标和原型。选址只查相邻工区，工区内部由原版终检复核。
type plannedPowerNode struct {
	center geometry.WorldPoint
	item   int16
}

// obstacleIndex 职责：按世界体素组织实体、地表、物流塔与规划电力节点；使用：筛选候选落点；边界：专用间距按中心登记。
type obstacleIndex struct {
	// quote 只影响制造工区试摆的跨区预筛。成图及存档旧带检查始终使用全套建造盒。
	quote bool
	// manufacturingPrefix 标明此索引含已验证输入及随后按同规则追加的全部制造前缀。
	manufacturingPrefix bool
	beltBuildingBoxes   map[[3]int][]beltBuildingBounds
	elevatedBelts       map[[3]int][]crossGroupBelt
	savedBelts          map[[3]int][]savedBeltNode
	hasSavedElevated    bool
	volume, surface     map[uint32][]obstacleBox
	stations            map[[3]int][]stationObstacle
	powerNodes          map[uint32][]plannedPowerNode
	enemyBoxes          obstacleBoxes
}

// obstacleCell 职责：换算坐标所属体素；使用：空间哈希；边界：负坐标向下取整。
func obstacleCell(value float64) int { return int(math.Floor(value / 16)) }

// stationCell 职责：为稀疏的物流塔使用较宽的体素；使用：登记塔中心和查找站距邻域；边界：只减少查桶次数，不替代原版距离判定。
func stationCell(value float64) int { return int(math.Floor(value / 64)) }

// obstacleCellKey 将原版球面 16 米体素的三个坐标打包。超出 256 格跨度的点即使落入同桶也按实际距离核验。
func obstacleCellKey(x, y, z int) uint32 {
	return uint32(uint8(x))<<16 | uint32(uint8(y))<<8 | uint32(uint8(z))
}

// newObstacleIndex 职责：载入已知存档范围；使用：反复布局查询；边界：无效数据由装配入口拒绝。
func newObstacleIndex(obstacles []Obstacle) obstacleIndex {
	out := obstacleIndex{}
	for _, o := range obstacles {
		out.add(o)
	}
	return out
}

// add 职责：将新占用登记到当前体素索引；使用：递增电网搜索；边界：存档坏数据由装配入口统一拒绝。
func (idx *obstacleIndex) add(o Obstacle) {
	if o.enemyBox != nil {
		idx.enemyBoxes.add(o.enemyBox)
		return
	}
	center, err := world(o.Position)
	if err != nil || o.Radius <= 0 || o.Radius > 100 {
		return
	}
	if o.stationItem >= 2001 && o.stationItem <= 2003 {
		if idx.savedBelts == nil {
			idx.savedBelts = make(map[[3]int][]savedBeltNode)
		}
		p := placement.Vector{float64(center.X), float64(center.Y), float64(center.Z)}
		node := savedBeltNode{point: p, elevated: o.Position.Height > .5}
		if o.beltEnd != nil {
			delta := o.beltEnd.Sub(p)
			if d := delta.Dot(delta); d > 0 && d <= float64(geometry.BeltLinkDistanceSquared) {
				node.after = o.beltEnd
			}
		}
		idx.hasSavedElevated = idx.hasSavedElevated || node.elevated
		key := crossGroupCell(p)
		idx.savedBelts[key] = append(idx.savedBelts[key], node)
	}
	if placement.HasStationSpacing(o.stationItem) {
		if idx.stations == nil {
			idx.stations = make(map[[3]int][]stationObstacle)
		}
		key := [3]int{stationCell(float64(center.X)), stationCell(float64(center.Y)), stationCell(float64(center.Z))}
		idx.stations[key] = append(idx.stations[key], stationObstacle{center, o.stationItem, o.plannedStation})
	}
	if o.plannedPowerItem != 0 {
		if idx.powerNodes == nil {
			idx.powerNodes = make(map[uint32][]plannedPowerNode)
		}
		key := obstacleCellKey(obstacleCell(float64(center.X)), obstacleCell(float64(center.Y)), obstacleCell(float64(center.Z)))
		idx.powerNodes[key] = append(idx.powerNodes[key], plannedPowerNode{center, o.plannedPowerItem})
	}
	target := &idx.volume
	if o.surfaceOnly {
		target = &idx.surface
		center = surfacePoint(center)
	}
	if *target == nil {
		*target = make(map[uint32][]obstacleBox)
	}
	x, y, z := float64(center.X), float64(center.Y), float64(center.Z)
	box := obstacleBox{placement.Vector{x, y, z}, o.Radius}
	x0, x1 := obstacleCell(x-o.Radius), obstacleCell(x+o.Radius)
	y0, y1 := obstacleCell(y-o.Radius), obstacleCell(y+o.Radius)
	z0, z1 := obstacleCell(z-o.Radius), obstacleCell(z+o.Radius)
	for ix := x0; ix <= x1; ix++ {
		for iy := y0; iy <= y1; iy++ {
			for iz := z0; iz <= z1; iz++ {
				key := obstacleCellKey(ix, iy, iz)
				(*target)[key] = append((*target)[key], box)
			}
		}
	}
}

// powerNodeConflict 按同图节点的原版硬阈值提前拒绝跨工区撞对。普通设备和存档障碍仍使用原有占位。
func (idx obstacleIndex) powerNodeConflict(p geometry.WorldPoint, item int16) bool {
	if len(idx.powerNodes) == 0 || !placement.HasPowerNodeSpacing(item) {
		return false
	}
	// 普通节点和蓄电器与异类节点查 3.5 米，风机和地热的同类查更大范围。
	radius := math.Sqrt(float64(max(placement.PowerNodeSpacingSquared(item, item), placement.PowerNodeSpacingSquared(item, 2201))))
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	for ix := obstacleCell(x - radius); ix <= obstacleCell(x+radius); ix++ {
		for iy := obstacleCell(y - radius); iy <= obstacleCell(y+radius); iy++ {
			for iz := obstacleCell(z - radius); iz <= obstacleCell(z+radius); iz++ {
				for _, other := range idx.powerNodes[obstacleCellKey(ix, iy, iz)] {
					squared, err := geometry.DistanceSquared32(p, other.center)
					if err != nil || squared < placement.PowerNodeSpacingSquared(item, other.item) {
						return true
					}
				}
			}
		}
	}
	return false
}

// conflicts 职责：查询候选与存量的包围球冲突；使用：建筑和地基格；边界：高度参与计算。
func (idx obstacleIndex) conflicts(p geometry.WorldPoint, radius float64) bool {
	return overlapsObstacle(idx.volume, p, radius) || idx.surfaceConflict(p, radius) || idx.enemyBoxes.spanConflict(p, p, radius)
}

// stationConflict 按原版单精度核对塔和大型采矿机的独立站距。只对同次施工的设备双向核对。
func (idx obstacleIndex) stationConflict(p geometry.WorldPoint, item int16) bool {
	if !placement.HasStationSpacing(item) || len(idx.stations) == 0 {
		return false
	}
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	for ix := stationCell(x - 29); ix <= stationCell(x+29); ix++ {
		for iy := stationCell(y - 29); iy <= stationCell(y+29); iy++ {
			for iz := stationCell(z - 29); iz <= stationCell(z+29); iz++ {
				for _, other := range idx.stations[[3]int{ix, iy, iz}] {
					limit := placement.StationSpacingSquared(item, other.item, other.planned)
					dx, dy, dz := float32(p.X)-float32(other.center.X), float32(p.Y)-float32(other.center.Y), float32(p.Z)-float32(other.center.Z)
					if dx*dx+dy*dy+dz*dz < limit {
						return true
					}
				}
			}
		}
	}
	return false
}

// surfaceConflict 职责：检查绝对地表占地；使用：虚拟基地区域避让；边界：设备本身的高度不能越过地表限制。
func (idx obstacleIndex) surfaceConflict(p geometry.WorldPoint, radius float64) bool {
	return len(idx.surface) != 0 && overlapsObstacle(idx.surface, surfacePoint(p), radius)
}

// surfaceSpanConflict 职责：检查分拣跨距与带连接的中间占地；使用：最终地表区校验；边界：端点单独检查，中间距以半格余量覆盖。
func (idx obstacleIndex) surfaceSpanConflict(a, b Position, radius float64) bool {
	if len(idx.surface) == 0 || a == b {
		return false
	}
	first, err := world(a)
	if err != nil {
		return false
	}
	second, err := world(b)
	if err != nil {
		return false
	}
	first, second = surfacePoint(first), surfacePoint(second)
	dx, dy, dz := second.X-first.X, second.Y-first.Y, second.Z-first.Z
	length := math.Sqrt(float64(dx*dx + dy*dy + dz*dz))
	steps := min(16, int(math.Ceil(length)))
	for i := 1; i < steps; i++ {
		ratio := geometry.WorldLength(float64(i) / float64(steps))
		p := geometry.WorldPoint{Frame: first.Frame, X: first.X + dx*ratio, Y: first.Y + dy*ratio, Z: first.Z + dz*ratio}
		if idx.surfaceConflict(p, radius+length/float64(steps)/2) {
			return true
		}
	}
	return false
}

// surfaceRouteConflict 职责：找到中间跨进基地的分拣器或带路；使用：候选与最终几何共用；边界：没有区域或模块外带口时忽略。
func (idx obstacleIndex) surfaceRouteConflict(objects []Object, catalog *placement.Catalog) int {
	return idx.surfaceRouteConflictWithRadii(objects, catalog, nil)
}

// surfaceRouteConflictWithRadii 复用已通过端点核验的原型半径，当前敌盒及地表路线照常重验。
func (idx obstacleIndex) surfaceRouteConflictWithRadii(objects []Object, catalog *placement.Catalog, radii []float64) int {
	if len(idx.surface) == 0 && len(idx.enemyBoxes) == 0 {
		return -1
	}
	belts := make(map[int32]Position)
	for _, obj := range objects {
		if b := obj.Building; b.ItemID >= 2001 && b.ItemID <= 2003 {
			belts[b.Index] = obj.First
		}
	}
	for i, obj := range objects {
		b := obj.Building
		var radius float64
		if radii != nil {
			radius = radii[i]
		} else {
			radius = groundRadius(catalog, b)
		}
		if idx.routeSpanConflict(obj.First, obj.Second, radius) {
			return i
		}
		if b.ItemID >= 2001 && b.ItemID <= 2003 && b.OutputObjIdx >= 0 {
			if target, ok := belts[b.OutputObjIdx]; ok && idx.routeSpanConflict(obj.First, target, radius) {
				return i
			}
		}
	}
	return -1
}

// surfacePoint 职责：保留方向并归一至已验证的原版地表半径；使用：球面占地比较；边界：仅接受由原版球面映射产生的非零世界点。
func surfacePoint(p geometry.WorldPoint) geometry.WorldPoint {
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	scale := geometry.WorldLength((200 + float64(geometry.BaseLift)) / math.Sqrt(x*x+y*y+z*z))
	p.X, p.Y, p.Z = p.X*scale, p.Y*scale, p.Z*scale
	return p
}

// overlapsObstacle 职责：执行单一三维体素集合的相交查询；使用：普通占用及已投影地表区；边界：使用游戏米。
func overlapsObstacle(boxes map[uint32][]obstacleBox, p geometry.WorldPoint, radius float64) bool {
	if len(boxes) == 0 {
		return false
	}
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	x0, x1 := obstacleCell(x-radius), obstacleCell(x+radius)
	y0, y1 := obstacleCell(y-radius), obstacleCell(y+radius)
	z0, z1 := obstacleCell(z-radius), obstacleCell(z+radius)
	for ix := x0; ix <= x1; ix++ {
		for iy := y0; iy <= y1; iy++ {
			for iz := z0; iz <= z1; iz++ {
				for _, other := range boxes[obstacleCellKey(ix, iy, iz)] {
					dx, dy, dz := x-other.center[0], y-other.center[1], z-other.center[2]
					r := radius + other.radius
					if dx*dx+dy*dy+dz*dz < r*r {
						return true
					}
				}
			}
		}
	}
	return false
}

// recordRadius 职责：获取原型建造盒的保守球；使用：存量避让；边界：动态建筑最少预留一格，未知原型由最终几何复核。
func recordRadius(catalog *placement.Catalog, building blueprint.Building) float64 {
	radius, _ := catalog.ColliderRadii(building.ItemID, building.ModelIndex)
	return max(.65, radius)
}

// groundRadius 职责：计算原型地表水平投影包围；使用：地基和不占物流塔空间的地面电杆；边界：不把设备高度当横向半径。
func groundRadius(catalog *placement.Catalog, building blueprint.Building) float64 {
	_, radius := catalog.ColliderRadii(building.ItemID, building.ModelIndex)
	return max(.45, radius)
}

// placementIndices 保存分别适用存量建筑规则和矿点规则的只读空间索引。
type placementIndices struct {
	obstacles, minerals obstacleIndex
}

// indexPlacement 为不可变的障碍、矿点各建立一次索引。存量半径和端点在建索引前检查。
func indexPlacement(req Request) (*placementIndices, error) {
	if !validPlacementObstacles(req.Obstacles) {
		return nil, &Error{PlanetID: req.PlanetID, Code: "PLANET_OBSTACLE", Message: "存量建筑位置或占用半径无效"}
	}
	return &placementIndices{newObstacleIndex(req.Obstacles), newObstacleIndex(req.minerals)}, nil
}

// validPlacementObstacles 使用与整星入口相同的索引输入校验，不把无效数据视为可忽略的空桶。
func validPlacementObstacles(obstacles []Obstacle) bool {
	for _, obstacle := range obstacles {
		if !validPlacementObstacle(obstacle) {
			return false
		}
	}
	return true
}

// validPlacementObstacle 对存档、矿区和追加制造工区沿用同一套输入约束。
func validPlacementObstacle(obstacle Obstacle) bool {
	return obstacle.enemyBox != nil && obstacle.enemyBox.Valid() ||
		validPosition(obstacle.Position) && obstacle.Radius > 0 && obstacle.Radius <= 100
}

// validatePlacement 检查实际双端点、地面和已知障碍，保留物品与模块定位。
func validatePlacement(ctx context.Context, req Request, records []blueprint.Building) error {
	if len(req.Obstacles) == 0 && len(req.minerals) == 0 && req.wet == nil && req.groundPad == nil && req.spaceCapsule == nil {
		return nil
	}
	indices := req.placementIndices
	if indices == nil {
		var err error
		indices, err = indexPlacement(req)
		if err != nil {
			return err
		}
	}
	index, minerals := indices.obstacles, indices.minerals
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return err
	}
	relayError := func(obj Object) error {
		return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_RELAY_OCCUPIED", Message: fmt.Sprintf("建筑 %d 的占地触及已知黑雾基地区域", obj.Building.Index)}
	}
	if i := index.surfaceRouteConflict(req.Objects, catalog); i >= 0 {
		return relayError(req.Objects[i])
	}
	if i, err := req.inserterVeinConflict(ctx, req.Objects); err != nil {
		return err
	} else if i >= 0 {
		obj := req.Objects[i]
		return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_VEIN_OCCUPIED", Message: fmt.Sprintf("分拣器 %d 的臂身与需保留的矿点相交", records[i].Index)}
	}
	for i, obj := range req.Objects {
		if err := ctx.Err(); err != nil {
			return err
		}
		ground := groundRadius(catalog, records[i])
		if index.savedBeltConflict(&obj, catalog) {
			if obj.Building.ItemID == 2020 {
				return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_OCCUPIED", Message: fmt.Sprintf("分流器 %d 的建造盒或额外净空与存档带路相交", records[i].Index)}
			}
			return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_OCCUPIED", Message: fmt.Sprintf("建筑 %d 的建造盒与存档高架带相交", records[i].Index)}
		}
		if obj.Building.ItemID == 2213 && (req.geothermal == nil || !req.geothermal(obj.First)) {
			return &Error{PlanetID: req.PlanetID, Item: 2213, Code: "PLANET_GEOTHERMAL_DATA", Message: "地热落点的熔岩类型或三点深度未通过核验"}
		}
		if obj.Building.ItemID == 2306 && req.pumpSite != nil && !req.pumpSite(obj.First, float64(obj.Building.Yaw)) {
			return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_WATER", Message: "抽水站支脚或取水口的实测地形未满足施工条件"}
		}
		if req.terrainConflict([]Object{obj}, catalog) {
			if req.capsuleConflict([]Object{obj}, catalog) {
				return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_SPACE_CAPSULE", Message: fmt.Sprintf("建筑 %d 与母星太空舱的净距不足", obj.Building.Index)}
			}
			return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_WATER", Message: fmt.Sprintf("建筑 %d 的支脚缺少地面支撑，或占地不满足液面条件", obj.Building.Index)}
		}
		for _, position := range []Position{obj.First, obj.Second} {
			p, err := world(position)
			if err != nil {
				return err
			}
			if index.surfaceConflict(p, ground) {
				return relayError(obj)
			}
			if overlapsObstacle(index.volume, p, ground) || index.enemyBoxes.spanConflict(p, p, ground) || index.stationConflict(p, records[i].ItemID) ||
				position == obj.First && index.powerNodeConflict(p, records[i].ItemID) {
				return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_OCCUPIED", Message: fmt.Sprintf("建筑 %d 与存量或预建造占用冲突", obj.Building.Index)}
			}
			item := records[i].ItemID
			if item != 2301 && item != 2316 && item != 2307 && minerals.conflicts(p, ground) {
				return &Error{PlanetID: req.PlanetID, Item: obj.Item, Module: obj.Module, Code: "PLANET_VEIN_OCCUPIED", Message: fmt.Sprintf("建筑 %d 占用了需保留的矿点", obj.Building.Index)}
			}
			if position == obj.Second {
				break
			}
		}
	}
	return nil
}

// capsuleConflict 按原版单精度比较近地非带设施的首端点和太空舱，水平半径取整体建造盒。
func (req *Request) capsuleConflict(objects []Object, catalog *placement.Catalog) bool {
	capsule := req.spaceCapsule
	if capsule == nil {
		return false
	}
	for _, obj := range objects {
		b := obj.Building
		if b.ItemID >= 2001 && b.ItemID <= 2003 {
			continue
		}
		p, err := world(obj.First)
		if err != nil {
			return true
		}
		x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
		if float32(math.Sqrt(float64(x*x+y*y+z*z))) >= 203 {
			continue
		}
		envelope, ok := catalog.BuildEnvelope(b.ItemID, b.ModelIndex)
		if !ok {
			return true
		}
		dx, dy, dz := x-float32(capsule.X), y-float32(capsule.Y), z-float32(capsule.Z)
		distance := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
		ex, ez := envelope.Extents[0], envelope.Extents[2]
		if distance-float32(math.Sqrt(float64(ex*ex+ez*ez))) < 3.7 {
			return true
		}
	}
	return false
}

// terrainConflict 在候选选址和终检共用原版太空舱净距、陆脚及水面规则。
func (req *Request) terrainConflict(objects []Object, catalog *placement.Catalog) bool {
	if req.capsuleConflict(objects, catalog) {
		return true
	}
	wet := req.wet
	if wet == nil && req.groundPad == nil {
		return false
	}
	for _, obj := range objects {
		if obj.Building.ItemID == 2201 && req.groundPad != nil && !req.groundPad(obj.First) {
			return true
		}
		if obj.Building.ItemID == 2104 && req.groundPad != nil {
			pads := [][2]float64{{4, -2}, {-4, -2}, {-4, 2}, {4, 2}, {2, -4}, {-2, -4}, {-2, 4}, {2, 4}}
			if !surfacePoints(obj.First, float64(obj.Building.Yaw), 0, pads, req.groundPad) {
				return true
			}
		}
		if req.groundPad != nil && (req.Foundation == "" || req.Foundation == "none") && !nativeFactoryPadsFit(obj, req.groundPad) {
			return true
		}
		if wet == nil {
			continue
		}
		if obj.Building.ItemID == 2213 {
			for _, p := range geothermalPoints(obj.First) {
				if water, known := wet(p); !known || !water {
					return true
				}
			}
			continue
		}
		if obj.Building.ItemID == 2306 {
			// 抽水站本体必须跨岸，由原版专用陆点和进液点规则复核。
			if !pumpFits(obj.First, float64(obj.Building.Yaw), wet) {
				return true
			}
			continue
		}
		radius := groundRadius(catalog, obj.Building) / 200
		for _, point := range []Position{obj.First, obj.Second} {
			if point.Height > .5 {
				continue
			}
			dlon := radius / max(.01, math.Cos(point.Latitude))
			for _, delta := range [][2]float64{{0, 0}, {radius, 0}, {-radius, 0}, {0, dlon}, {0, -dlon}} {
				p := Position{Latitude: point.Latitude + delta[0], Longitude: point.Longitude + delta[1]}
				if water, known := wet(p); !known || water {
					return true
				}
			}
			if point == obj.Second {
				break
			}
		}
	}
	return false
}
