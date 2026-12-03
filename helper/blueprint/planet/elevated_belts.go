package planet

// 文件职责：在高架传送带进入已有制造工区时，按真实三维建造盒提前避开碰撞。
// 使用：登记已放电弧炉，查询另一个完整工区；边界：同组连接和最终整星校验使用原路径。
import (
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/placement"
)

type furnaceBeltBounds struct {
	low, high placement.Vector
	box       placement.Box
}

// addFurnaces 按已放工区的真实朝向生成盒。登记范围额外包含带节点的上抬量和探测球半径，查询只取一个体素。
func (idx *obstacleIndex) addFurnaces(objects []Object, catalog *placement.Catalog) {
	const margin = .45 // 原版节点径向抬升 .2 米、检测半径 .23 米。
	for _, object := range objects {
		b := object.Building
		if b.ItemID != 2302 || b.ModelIndex != 62 {
			continue
		}
		point, err := world(object.First)
		if err != nil {
			continue
		}
		shapes, err := catalog.Shapes(b.ItemID, b.ModelIndex)
		if err != nil {
			continue
		}
		for _, shape := range shapes {
			box, err := buildcore.CrossGroupSurfaceBox(placement.Vector{float64(point.X), float64(point.Y), float64(point.Z)}, b.Yaw, shape)
			if err != nil {
				continue
			}
			low, high := box.Bounds()
			for axis := range low {
				low[axis] -= margin
				high[axis] += margin
			}
			if idx.elevatedFurnaces == nil {
				idx.elevatedFurnaces = make(map[[3]int][]furnaceBeltBounds)
			}
			entry := furnaceBeltBounds{low: low, high: high, box: box}
			for x := obstacleCell(low[0]); x <= obstacleCell(high[0]); x++ {
				for y := obstacleCell(low[1]); y <= obstacleCell(high[1]); y++ {
					for z := obstacleCell(low[2]); z <= obstacleCell(high[2]); z++ {
						key := [3]int{x, y, z}
						idx.elevatedFurnaces[key] = append(idx.elevatedFurnaces[key], entry)
					}
				}
			}
		}
	}
}

// elevatedBeltConflict 查询前序工区的炉盒。只有节点球命中后才查找同一带路上的前后节，用终检的缩短胶囊判决。
func (idx obstacleIndex) elevatedBeltConflict(objects []Object) bool {
	if len(idx.elevatedFurnaces) == 0 {
		return false
	}
	var belts map[int32]int
	var incoming map[int32]int32
	vector := func(p Position) (placement.Vector, bool) {
		v, err := world(p)
		return placement.Vector{float64(v.X), float64(v.Y), float64(v.Z)}, err == nil
	}
	for i := range objects {
		object := &objects[i]
		b := &object.Building
		if b.ItemID < 2001 || b.ItemID > 2003 || object.First.Height < 1 {
			continue
		}
		point, valid := vector(object.First)
		if !valid {
			continue
		}
		key := [3]int{obstacleCell(point[0]), obstacleCell(point[1]), obstacleCell(point[2])}
		for _, bound := range idx.elevatedFurnaces[key] {
			if point[0] < bound.low[0] || point[0] > bound.high[0] ||
				point[1] < bound.low[1] || point[1] > bound.high[1] ||
				point[2] < bound.low[2] || point[2] > bound.high[2] ||
				!buildcore.CrossGroupBeltHits(point, point, point, false, bound.box) {
				continue
			}
			if belts == nil {
				belts = make(map[int32]int)
				incoming = make(map[int32]int32)
				for j := range objects {
					link := &objects[j].Building
					if link.ItemID >= 2001 && link.ItemID <= 2003 {
						belts[link.Index] = j
						if link.OutputObjIdx >= 0 {
							incoming[link.OutputObjIdx] = link.Index
						}
					}
				}
			}
			from := b.InputObjIdx
			if previous, ok := incoming[b.Index]; ok {
				from = previous
			}
			previous, hasPrevious := belts[from]
			next, hasNext := belts[b.OutputObjIdx]
			if !hasPrevious || !hasNext {
				return true
			}
			a, okA := vector(objects[previous].First)
			c, okC := vector(objects[next].First)
			if okA && okC && buildcore.CrossGroupBeltHits(point, a, c, true, bound.box) {
				return true
			}
		}
	}
	return false
}
