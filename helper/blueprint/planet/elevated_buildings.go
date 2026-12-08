package planet

// 文件职责：用原版球形节点和缩短胶囊提前验收跨制造工区的高架带与建造盒。
// 使用：完整工区放置前查询两种方向；边界：工区内部仍由整图校验保留连接豁免。

import (
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

type beltBuildingBounds struct {
	low, high placement.Vector
	box       placement.Box
}

type crossGroupBelt struct {
	point, before, after placement.Vector
	through              bool
}

func (b crossGroupBelt) hits(box placement.Box) bool {
	return buildcore.CrossGroupBeltHits(b.point, b.before, b.after, b.through, box)
}

func crossGroupPoint(p Position, projection *geometry.SurfaceProjection32) (placement.Vector, bool) {
	v, err := projection.World32(geometry.Radians(p.Longitude), geometry.Radians(p.Latitude), geometry.HeightLayers(p.Height))
	return placement.Vector{float64(v.X), float64(v.Y), float64(v.Z)}, err == nil
}

func crossGroupCell(v placement.Vector) [3]int {
	return [3]int{obstacleCell(v[0]), obstacleCell(v[1]), obstacleCell(v[2])}
}

// elevatedBeltBuildingBoxes 使用电弧炉、分流器、制造台 Mk.I 和特斯拉塔的真实型号和朝向。
func elevatedBeltBuildingBoxes(object *Object, catalog *placement.Catalog, visit func(beltBuildingBounds) bool) bool {
	b := &object.Building
	if b.ItemID != 2020 && b.ItemID != 2303 && b.ItemID != 2201 && !(b.ItemID == 2302 && b.ModelIndex == 62) {
		return false
	}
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
		belt := crossGroupBelt{point: point}
		from := b.InputObjIdx
		if index, ok := links.incoming[b.Index]; ok {
			from = index
		}
		previous, hasPrevious := links.belts[from]
		next, hasNext := links.belts[b.OutputObjIdx]
		if hasPrevious && hasNext {
			var beforeOK, afterOK bool
			belt.before, beforeOK = crossGroupPoint(objects[previous].First, &projection)
			belt.after, afterOK = crossGroupPoint(objects[next].First, &projection)
			if !beforeOK || !afterOK {
				continue
			}
			belt.through = true
		}
		if visit(belt) {
			return true
		}
	}
	return false
}

// addElevatedBeltObstacles 在区内联接完成后登记已放工区。候选查询在登记前完成。
func (idx *obstacleIndex) addElevatedBeltObstacles(objects []Object, catalog *placement.Catalog) {
	for i := range objects {
		elevatedBeltBuildingBoxes(&objects[i], catalog, func(bounds beltBuildingBounds) bool {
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
			// 电弧炉沿用已落位炉盒筛选新带的方向，新增炉体的整星装配仍有原版终检。
			if objects[i].Building.ItemID == 2302 {
				continue
			}
			if elevatedBeltBuildingBoxes(&objects[i], catalog, func(bounds beltBuildingBounds) bool {
				return visitBeltBuildingCells(bounds, func(cell [3]int) bool {
					for _, belt := range idx.elevatedBelts[cell] {
						if crossGroupBeltBoundsHit(belt.point, bounds) && belt.hits(bounds.box) {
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
			if crossGroupBeltBoundsHit(point, bound) && buildcore.CrossGroupBeltHits(point, point, point, false, bound.box) {
				return true
			}
		}
		return false
	}, func(belt crossGroupBelt) bool {
		for _, bound := range idx.beltBuildingBoxes[crossGroupCell(belt.point)] {
			if crossGroupBeltBoundsHit(belt.point, bound) && belt.hits(bound.box) {
				return true
			}
		}
		return false
	})
}
