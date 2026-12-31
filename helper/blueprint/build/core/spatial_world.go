package build

// 文件职责：复用世界坐标宽相位的桶范围、登记和稳定查询遍历。
// 使用：极区装箱、带占用、塔距和供电规则各自持有实例；边界：桶边长由调用方指定为世界单位，不接受网格坐标，不缓存精确碰撞结果。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// worldSpatialRange 职责：保存闭合整数桶范围；使用：将坐标换算一次后供登记或查询；边界：不是世界包围盒，遍历顺序固定为 x、y、z。
type worldSpatialRange struct {
	low, high [3]int
}

// worldSpatialBounds 职责：把世界包围盒映射到闭合桶范围；使用：带段和静态盒登记；边界：cellSize 必须为有限正数，负坐标向下取整，阈值外扩由调用方完成。
func worldSpatialBounds(low, high placement.Vector, cellSize float64) worldSpatialRange {
	var cells worldSpatialRange
	for axis := range low {
		cells.low[axis] = int(math.Floor(low[axis] / cellSize))
		cells.high[axis] = int(math.Floor(high[axis] / cellSize))
	}
	return cells
}

// worldSpatialNeighbors 职责：求点所在桶及相邻一圈桶；使用：保留塔距和供电原有 27 桶宽相位；边界：不按查询半径重算范围，不改变单精度窄相位。
func worldSpatialNeighbors(point vector, cellSize float64) worldSpatialRange {
	cell := worldSpatialPoint(point, cellSize).low
	return worldSpatialRange{low: [3]int{cell[0] - 1, cell[1] - 1, cell[2] - 1}, high: [3]int{cell[0] + 1, cell[1] + 1, cell[2] + 1}}
}

// worldSpatialPoint 职责：只换算一次单点桶坐标；使用：点索引登记和邻域查询共用；边界：不重复求相同上下界，不对负坐标截断。
func worldSpatialPoint(point vector, cellSize float64) worldSpatialRange {
	cell := [3]int{int(math.Floor(point.x / cellSize)), int(math.Floor(point.y / cellSize)), int(math.Floor(point.z / cellSize))}
	return worldSpatialRange{low: cell, high: cell}
}

// each 职责：按原宽相位顺序枚举桶；使用：登记和单独桶访问；边界：返回 false 立即终止，包含正好落在桶边界的上界。
func (cells worldSpatialRange) each(visit func([3]int) bool) bool {
	for x := cells.low[0]; x <= cells.high[0]; x++ {
		for y := cells.low[1]; y <= cells.high[1]; y++ {
			for z := cells.low[2]; z <= cells.high[2]; z++ {
				if !visit([3]int{x, y, z}) {
					return false
				}
			}
		}
	}
	return true
}

// worldSpatialBuckets 职责：按插入顺序保存每个空间桶的实体编号。
// 使用：点、跨桶实体和装箱轮廓共享整数键。边界：坐标超出可打包范围时必须保留完整三元组。
type worldSpatialBuckets struct {
	cells map[uint64][]int
	far   map[[3]int][]int
}

// addCell 只向一个已换算的桶追加编号，不修改索引的查询范围与跨桶标记。
func (index *worldSpatialBuckets) addCell(cell [3]int, id int) {
	if key, ok := worldPointKey(cell[0], cell[1], cell[2]); ok {
		if index.cells == nil {
			index.cells = make(map[uint64][]int)
		}
		index.cells[key] = append(index.cells[key], id)
	} else {
		if index.far == nil {
			index.far = make(map[[3]int][]int)
		}
		index.far[cell] = append(index.far[cell], id)
	}
}

// at 查询未必裁剪过的单桶，越界键不能和正常桶共用截断后的坐标。
func (index *worldSpatialBuckets) at(cell [3]int) []int {
	if key, ok := worldPointKey(cell[0], cell[1], cell[2]); ok {
		return index.cells[key]
	}
	return index.far[cell]
}

// visitClipped 只访问已经裁剪到索引范围的桶，沿用 x、y、z 顺序。
// 仅跨桶实体传入本代去重标记，单点和单桶逐条处理。
func (index *worldSpatialBuckets) visitClipped(cells worldSpatialRange, marks *collisionQueryMarks, visit func(int) bool) bool {
	// 无宽坐标时裁剪范围也可打包，Z 键可直接递增。
	within := index.far == nil
	for x := cells.low[0]; x <= cells.high[0]; x++ {
		column := (uint64(x) + worldPointBias) << 42
		for y := cells.low[1]; y <= cells.high[1]; y++ {
			key := column | (uint64(y)+worldPointBias)<<21 | (uint64(cells.low[2]) + worldPointBias)
			for z := cells.low[2]; z <= cells.high[2]; z, key = z+1, key+1 {
				var ids []int
				if within {
					ids = index.cells[key]
				} else if k, ok := worldPointKey(x, y, z); ok {
					ids = index.cells[k]
				} else {
					ids = index.far[[3]int{x, y, z}]
				}
				for _, id := range ids {
					if marks != nil && marks.seen(id) {
						continue
					}
					if visit(id) {
						return true
					}
				}
			}
		}
	}
	return false
}

// worldSpatialIndex 职责：保存对象编号的桶及可复用查询去重缓存；使用：调用内增量追加，零值可用；边界：编号非负且同一对象仅登记一次，实例不能并发或重入查询，几何变更须重建。
type worldSpatialIndex struct {
	worldSpatialBuckets
	query collisionQueryMarks
	// extent 只裁去完全没有登记对象的桶，保留原查询中有可能命中的桶及其顺序。
	extent worldSpatialRange
	// size 职责：记录最大编号加一；使用：查询标记扩容；边界：允许记录下标有空洞。
	size int
	// spanning 职责：标识是否有跨桶对象；使用：纯点索引跳过去重开销；边界：一旦跨桶登记就保持为 true。
	spanning bool
}

// include 扩张本次候选的世界桶范围；在登记编号、更改 size 之前调用。
func (index *worldSpatialIndex) include(cells worldSpatialRange) {
	if index.size == 0 {
		index.extent = cells
		return
	}
	for axis := range cells.low {
		index.extent.low[axis] = min(index.extent.low[axis], cells.low[axis])
		index.extent.high[axis] = max(index.extent.high[axis], cells.high[axis])
	}
}

// add 职责：将对象编号追加到全部覆盖桶；使用：几何确认后；边界：不排序、不变换世界坐标、不保留几何副本。
func (index *worldSpatialIndex) add(cells worldSpatialRange, id int) {
	index.include(cells)
	index.size = max(index.size, id+1)
	index.spanning = index.spanning || cells.low != cells.high
	cells.each(func(cell [3]int) bool {
		index.addCell(cell, id)
		return true
	})
}

// addPoint 职责：只登记点所在桶；使用：塔距和供电增量建图；边界：桶大小由调用方传入世界单位，保留原记录编号。
func (index *worldSpatialIndex) addPoint(point vector, cellSize float64, id int) {
	cells := worldSpatialPoint(point, cellSize)
	index.include(cells)
	index.size = max(index.size, id+1)
	index.addCell(cells.low, id)
}

// any 职责：按首次遇到的桶和插入顺序访问唯一编号；使用：调用方执行原窄相位，返回 true 提前终止；边界：不附加包围盒过滤，不缓存判定，跨桶对象复用现有序号标记。
func (index *worldSpatialIndex) any(cells worldSpatialRange, visit func(int) bool) bool {
	if index.size == 0 {
		return false
	}
	for axis := range cells.low {
		cells.low[axis] = max(cells.low[axis], index.extent.low[axis])
		cells.high[axis] = min(cells.high[axis], index.extent.high[axis])
		if cells.low[axis] > cells.high[axis] {
			return false
		}
	}
	if cells.low == cells.high {
		// 登记时每个对象在同一桶只出现一次，单桶查询可以直接按插入顺序复核。
		for _, id := range index.at(cells.low) {
			if visit(id) {
				return true
			}
		}
		return false
	}
	if !index.spanning {
		return index.visitClipped(cells, nil, visit)
	}
	index.query.begin(index.size)
	return index.visitClipped(cells, &index.query, visit)
}

// worldPointSpatialIndex 用整数键加速只登记单点的宽相位。极大坐标仍以三元组记桶，查询保持原桶序。
type worldPointSpatialIndex struct {
	worldSpatialBuckets
	extent worldSpatialRange
}

const worldPointBias = 1 << 20

// worldPointKey 将三个有符号21位坐标无冲突地打包，超界时保留完整坐标作为原键。
func worldPointKey(x, y, z int) (uint64, bool) {
	a, b, c := uint64(x)+worldPointBias, uint64(y)+worldPointBias, uint64(z)+worldPointBias
	return a<<42 | b<<21 | c, (a | b | c) < 2*worldPointBias
}

// addPoint 仅登记一个桶，因此查询无需给编号加跨桶访问标记。
func (index *worldPointSpatialIndex) addPoint(point vector, cellSize float64, id int) {
	cell := worldSpatialPoint(point, cellSize).low
	if index.cells == nil && index.far == nil {
		index.extent = worldSpatialRange{cell, cell}
	} else {
		for axis, v := range cell {
			index.extent.low[axis] = min(index.extent.low[axis], v)
			index.extent.high[axis] = max(index.extent.high[axis], v)
		}
	}
	index.addCell(cell, id)
}

// any 裁剪空桶范围，按 x/y/z 和桶内原插入顺序调用窄相位；回调命中即返回。
func (index *worldPointSpatialIndex) any(cells worldSpatialRange, visit func(int) bool) bool {
	if index.cells == nil && index.far == nil {
		return false
	}
	for axis := range cells.low {
		cells.low[axis] = max(cells.low[axis], index.extent.low[axis])
		cells.high[axis] = min(cells.high[axis], index.extent.high[axis])
		if cells.low[axis] > cells.high[axis] {
			return false
		}
	}
	return index.visitClipped(cells, nil, visit)
}
