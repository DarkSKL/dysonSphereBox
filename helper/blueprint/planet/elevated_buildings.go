package planet

// 文件职责：提前检查跨制造工区的高架带与建造盒、分流器额外净空。
// 使用：完整工区放置前查询两种方向；边界：工区内部仍由整图校验保留连接豁免。

import (
	"math"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

type beltBuildingBounds struct {
	low, high placement.Vector
	box       placement.Box
	selection bool // 分流器选择盒单独检查完整带段，不能沿用原生缩短胶囊。
}

type crossGroupBelt struct {
	point, before, after placement.Vector
	through              bool
	climb                bool // 前驱在高架索引范围外，由当前节点补查上坡边。
}

// hits 职责：根据占位类型复核高架带。使用：两种放置顺序共用。边界：断头带退化为节点，原生胶囊仍要求两侧邻居都存在。
func (b crossGroupBelt) hits(bound beltBuildingBounds) bool {
	if bound.selection {
		return buildcore.CrossGroupSplitterBeltHits(b.point, b.after, bound.box) ||
			b.climb && buildcore.CrossGroupSplitterBeltHits(b.before, b.point, bound.box)
	}
	return buildcore.CrossGroupBeltHits(b.point, b.before, b.after, b.through, bound.box)
}

func crossGroupPoint(p Position, projection *geometry.SurfaceProjection32) (placement.Vector, bool) {
	v, err := projection.World32(geometry.Radians(p.Longitude), geometry.Radians(p.Latitude), geometry.HeightLayers(p.Height))
	return placement.Vector{float64(v.X), float64(v.Y), float64(v.Z)}, err == nil
}

func crossGroupCell(v placement.Vector) [3]int {
	return [3]int{obstacleCell(v[0]), obstacleCell(v[1]), obstacleCell(v[2])}
}

// elevatedBeltBuildingBoxes 按终检的实体类别查询实际型号、朝向和建造盒，不按制造设备的等级筛选。
// 独立工区没有跨区短接。喷涂机另有穿带通道规则，交给保留完整带拓扑的终检。
func (idx *obstacleIndex) elevatedBeltBuildingBoxes(object *Object, catalog *placement.Catalog, visit func(beltBuildingBounds) bool) bool {
	item := object.Building.ItemID
	if item >= 2001 && item <= 2003 || item >= 2011 && item <= 2014 || item == 2313 {
		return false
	}
	// 分工报价先按地面占位和固定设施试排。机器和物流站的高架交叉留到合图投影后
	// 按真实传送带拓扑核对，避免试摆的局部坐标提前排除整块工区，牵动其它星球的分工。
	// 实装时连同预筛一起复核。旧带经过独立的 savedBeltConflict，不受报价影响。
	if idx.quote && (object.Building.RecipeID > 0 || placement.HasStationSpacing(item)) {
		return false
	}
	if visitElevatedBuildingBoxes(object, catalog, visit) {
		return true
	}
	if item != 2020 {
		return false
	}
	box, err := splitterSelectionBox(*object, catalog)
	if err != nil {
		return true
	}
	// 按带起点查桶，需多覆盖一条合法输出边，避免两端都在盒外时漏掉中段。
	low, high := box.Bounds()
	margin := math.Sqrt(float64(geometry.BeltLinkDistanceSquared)) + .45
	for axis := range low {
		low[axis], high[axis] = low[axis]-margin, high[axis]+margin
	}
	return visit(beltBuildingBounds{low: low, high: high, box: box, selection: true})
}

// visitElevatedBuildingBoxes 遍历建筑的真实模型盒。存档中的旧带与新图没有合法的连接豁免。
func visitElevatedBuildingBoxes(object *Object, catalog *placement.Catalog, visit func(beltBuildingBounds) bool) bool {
	origin, valid := crossGroupPoint(object.First, nil)
	shapes, err := catalog.Shapes(object.Building.ItemID, object.Building.ModelIndex)
	if !valid || err != nil {
		return false
	}
	for _, shape := range shapes {
		box, err := buildcore.CrossGroupSurfaceBox(origin, object.Building.Yaw, shape)
		if err != nil {
			continue
		}
		low, high := box.Bounds()
		const margin = .45 // 原版带节点抬升 .2 米、探测半径 .23 米。
		for axis := range low {
			low[axis], high[axis] = low[axis]-margin, high[axis]+margin
		}
		if visit(beltBuildingBounds{low: low, high: high, box: box}) {
			return true
		}
	}
	return false
}

// savedBeltNode 职责：保存旧带的世界坐标和已证实出口。使用：按带起点查桶。边界：普通建造盒仍只检查原有高架节点。
type savedBeltNode struct {
	point    placement.Vector
	after    *placement.Vector
	elevated bool
}

// savedBeltConflict 职责：复核原有高架带占位和分流器额外净空。使用：选址和整星终检共用。
// 边界：跨存档没有短接头豁免，缺少实际连接时仅检节点，不把预建造两端连成带段。
func (idx obstacleIndex) savedBeltConflict(o *Object, catalog *placement.Catalog) bool {
	item := o.Building.ItemID
	if len(idx.savedBelts) == 0 || item >= 2001 && item <= 2014 || item != 2020 && !idx.hasSavedElevated {
		return false
	}
	visit := func(b beltBuildingBounds) bool {
		return visitBeltBuildingCells(b, func(cell [3]int) bool {
			for _, node := range idx.savedBelts[cell] {
				if !crossGroupBeltBoundsHit(node.point, b) {
					continue
				}
				if b.selection {
					end := node.point
					if node.after != nil {
						end = *node.after
					}
					if buildcore.CrossGroupSplitterBeltHits(node.point, end, b.box) {
						return true
					}
				} else if node.elevated && buildcore.CrossGroupBeltHits(node.point, node.point, node.point, false, b.box) {
					return true
				}
			}
			return false
		})
	}
	if item == 2020 {
		// 复用选择盒及一条合法连接的查询余量。试报价不能跳过存档障碍。
		idx.quote = false
		return idx.elevatedBeltBuildingBoxes(o, catalog, visit)
	}
	return visitElevatedBuildingBoxes(o, catalog, visit)
}

func visitBeltBuildingCells(bounds beltBuildingBounds, visit func([3]int) bool) bool {
	lo, hi := crossGroupCell(bounds.low), crossGroupCell(bounds.high)
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				if visit([3]int{x, y, z}) {
					return true
				}
			}
		}
	}
	return false
}

func crossGroupBeltBoundsHit(point placement.Vector, bound beltBuildingBounds) bool {
	return point[0] >= bound.low[0] && point[0] <= bound.high[0] &&
		point[1] >= bound.low[1] && point[1] <= bound.high[1] &&
		point[2] >= bound.low[2] && point[2] <= bound.high[2]
}

// visitElevatedBelts 仅在宽阶段命中后建立候选联网索引，登记已放工区时为反向查询保留真实邻边。
func visitElevatedBelts(objects []Object, probe func(placement.Vector) bool, visit func(crossGroupBelt) bool) bool {
	type edges struct {
		belts    map[int32]int
		incoming map[int32]int32
	}
	var links *edges
	var projection geometry.SurfaceProjection32
	isBelt := func(item int16) bool { return item >= 2001 && item <= 2003 }
	for i := range objects {
		object := &objects[i]
		b := &object.Building
		if !isBelt(b.ItemID) || object.First.Height < 1 {
			continue
		}
		point, valid := crossGroupPoint(object.First, &projection)
		if !valid || !probe(point) {
			continue
		}
		if links == nil {
			links = &edges{make(map[int32]int), make(map[int32]int32)}
			// 原版终检以实体顺序把出口反填为对端的输入边。
			for j := range objects {
				peer := &objects[j].Building
				if isBelt(peer.ItemID) {
					links.belts[peer.Index] = j
					if peer.OutputObjIdx >= 0 {
						links.incoming[peer.OutputObjIdx] = peer.Index
					}
				}
			}
		}
		belt := crossGroupBelt{point: point, after: point}
		from := b.InputObjIdx
		if index, ok := links.incoming[b.Index]; ok {
			from = index
		}
		previous, hasPrevious := links.belts[from]
		next, hasNext := links.belts[b.OutputObjIdx]
		if hasPrevious {
			belt.before, valid = crossGroupPoint(objects[previous].First, &projection)
			if !valid {
				continue
			}
			belt.climb = objects[previous].First.Height < 1 && objects[previous].Building.OutputObjIdx == b.Index
		}
		if hasNext {
			belt.after, valid = crossGroupPoint(objects[next].First, &projection)
			if !valid {
				continue
			}
		}
		belt.through = hasPrevious && hasNext
		if visit(belt) {
			return true
		}
	}
	return false
}

// addElevatedBeltObstacles 在区内联接完成后登记已放工区。候选查询在登记前完成。
func (idx *obstacleIndex) addElevatedBeltObstacles(objects []Object, catalog *placement.Catalog) {
	for i := range objects {
		idx.elevatedBeltBuildingBoxes(&objects[i], catalog, func(bounds beltBuildingBounds) bool {
			if idx.beltBuildingBoxes == nil {
				idx.beltBuildingBoxes = make(map[[3]int][]beltBuildingBounds)
			}
			return visitBeltBuildingCells(bounds, func(cell [3]int) bool {
				idx.beltBuildingBoxes[cell] = append(idx.beltBuildingBoxes[cell], bounds)
				return false
			})
		})
	}
	visitElevatedBelts(objects, func(placement.Vector) bool { return true }, func(belt crossGroupBelt) bool {
		if idx.elevatedBelts == nil {
			idx.elevatedBelts = make(map[[3]int][]crossGroupBelt)
		}
		cell := crossGroupCell(belt.point)
		idx.elevatedBelts[cell] = append(idx.elevatedBelts[cell], belt)
		return false
	})
}

// crossGroupElevatedBeltConflict 只比较双方来自不同独立工区的实体。两者没有跨工区短接边。
func (idx obstacleIndex) crossGroupElevatedBeltConflict(objects []Object, catalog *placement.Catalog) bool {
	if len(idx.elevatedBelts) != 0 {
		for i := range objects {
			if idx.elevatedBeltBuildingBoxes(&objects[i], catalog, func(bounds beltBuildingBounds) bool {
				return visitBeltBuildingCells(bounds, func(cell [3]int) bool {
					for _, belt := range idx.elevatedBelts[cell] {
						if crossGroupBeltBoundsHit(belt.point, bounds) && belt.hits(bounds) {
							return true
						}
					}
					return false
				})
			}) {
				return true
			}
		}
	}
	return len(idx.beltBuildingBoxes) != 0 && visitElevatedBelts(objects, func(point placement.Vector) bool {
		for _, bound := range idx.beltBuildingBoxes[crossGroupCell(point)] {
			if crossGroupBeltBoundsHit(point, bound) && (bound.selection || buildcore.CrossGroupBeltHits(point, point, point, false, bound.box)) {
				return true
			}
		}
		return false
	}, func(belt crossGroupBelt) bool {
		for _, bound := range idx.beltBuildingBoxes[crossGroupCell(belt.point)] {
			if crossGroupBeltBoundsHit(belt.point, bound) && belt.hits(bound) {
				return true
			}
		}
		return false
	})
}
