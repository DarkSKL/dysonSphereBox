package build

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// 文件职责：为固定的地面供电候选建立有界的互斥宽相位表。
// 使用：共享覆盖结束后只登记一遍合法塔位。边界：仅保存原始编号，塔距及精确盒仍由评分与试探时的窄相位核验。

// indexPowerConflicts 职责：按细桶原序登记塔位。使用：地面供电约束求解前。边界：跨度过大或过疏时使用原坐标映射，不截断任何候选。
// 逻辑流：测量世界平面上的细桶范围，选择稠密表或稀疏表，稠密表按累计数量逆序回填以保留同桶顺序。
func (solver *connectedPowerSolver) indexPowerConflicts() {
	if len(solver.choices) == 0 {
		return
	}
	cell := func(i int) [3]int {
		x, y, _, _ := solver.conflictWindow(solver.choices[i].world)
		key := connectedPowerObstacleCell(x, y)
		return [3]int{key[0], key[1], 0}
	}
	cover := worldSpatialRange{low: cell(0), high: cell(0)}
	for i := range solver.choices {
		p := cell(i)
		for axis := range 2 {
			cover.low[axis] = min(cover.low[axis], p[axis])
			cover.high[axis] = max(cover.high[axis], p[axis])
		}
	}
	table := denseBucketLayout(cover, len(solver.choices))
	if table == nil {
		solver.conflictCells = make(map[[2]int][]int)
		for i := range solver.choices {
			p := cell(i)
			key := [2]int{p[0], p[1]}
			solver.conflictCells[key] = append(solver.conflictCells[key], i)
		}
		return
	}
	for i := range solver.choices {
		table.offsets[table.key(cell(i))]++
	}
	for i := 1; i < len(table.offsets); i++ {
		table.offsets[i] += table.offsets[i-1]
	}
	table.numbers = make([]int, len(solver.choices))
	for i := len(solver.choices) - 1; i >= 0; i-- {
		k := table.key(cell(i))
		table.offsets[k]--
		table.numbers[table.offsets[k]] = i
	}
	solver.conflictGrid = table
}

// powerConflictPlane 职责：存储互斥检索采用的世界坐标轴与每轴半窗。使用：仅决定宽相位索引。边界：不参与真实三维净距或供电覆盖计算。
type powerConflictPlane struct {
	// x 和 y 是世界坐标分量编号。二者相等表示没有选用自适应平面。
	x, y int
	// rx 和 ry 同时包住最小塔距和任何可能相交的两个占位盒。
	rx, ry float64
}

// chooseConflictPlane 职责：避免把同经线或低纬大量塔位投到同一个狭长桶。使用：对最终合法落点选取跨度相对检索窗口最大的两个世界轴。边界：不改变覆盖域和候选顺序，所有可能冲突的点对仍用精确三维规则判断。
// 逻辑流：1. 统计塔位与各轴占位偏移 => 2. 按间距和占位确定保守检索半径 => 3. 选取两个可分性较高的世界轴。
func (s *connectedPowerSolver) chooseConflictPlane() {
	if len(s.choices) == 0 {
		return
	}
	lo, hi := s.choices[0].world, s.choices[0].world
	var deltaLo, deltaHi placement.Vector
	for i := range s.choices {
		c := &s.choices[i]
		for a := range 3 {
			lo[a] = min(lo[a], c.world[a])
			hi[a] = max(hi[a], c.world[a])
			if len(c.boxes) > 0 {
				deltaLo[a] = min(deltaLo[a], c.low[a]-c.world[a])
				deltaHi[a] = max(deltaHi[a], c.high[a]-c.world[a])
			}
		}
	}
	var radius, extent placement.Vector
	// 两盒相交时任意单轴中心距均不超过所有该轴正偏移上界与负偏移下界之差。
	spacing := math.Sqrt(s.spacingSquared)
	for i := range 3 {
		radius[i] = max(spacing, deltaHi[i]-deltaLo[i]) + 1e-6
		extent[i] = (hi[i] - lo[i]) / (radius[i] + connectedPowerObstacleCellSize)
	}
	x, y := 0, 2
	if extent[1] > min(extent[0], extent[2]) {
		if extent[0] < extent[2] {
			x = 1
		} else {
			y = 1
		}
	}
	s.conflictPlane = powerConflictPlane{x, y, radius[x], radius[y]}
}

// conflictWindow 职责：从同一个支持面得到登记坐标和读取半径。使用：建表与候选扩展。边界：独立构造的旧求解器保留原有水平桶。
func (s *connectedPowerSolver) conflictWindow(world placement.Vector) (float64, float64, float64, float64) {
	p := s.conflictPlane
	if p.x == p.y {
		return world[0], world[2], s.conflictRadius, s.conflictRadius
	}
	return world[p.x], world[p.y], p.rx, p.ry
}
