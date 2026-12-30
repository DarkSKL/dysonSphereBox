package build

// 文件职责：在大批已排序的原生分拣器端点之间按原序尝试一条无需回退的完整装配。
// 使用：所有首选组合存在冲突，且候选域已经完整构造。边界：任一端点无解立即放弃整条试排，由原冲突图和回溯器裁决。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// nativeInserterAssignmentLimit 职责：约束同一组完整分拣器端点的赋值次数。
// 使用：顺排的次数还包含独立单臂，因此是一条保守上界。边界：超出上界只退出试排，完整冲突图仍保有原有的回溯预算。
const nativeInserterAssignmentLimit = 20000

// orderedNativeInserters 职责：按原域序和候选序为后续每个端点选择第一个不与已选臂冲突的值。
// 使用：每一对已选动态盒仍做原有的三维碰撞检查。空间桶只缩小候选范围，每个域对在当前尝试中只检查一次。
// 边界：若整组完成，则每个前缀都可延伸到全解，原前向检查也不会回退。无边相连的分量互不影响，
// 各分量内顺序与原排序一致，所以首个完整解与原解相同。中间结果与实体完全隔离。
func orderedNativeInserters(ctx context.Context, domains []nativeInserterDomain) ([]int, error) {
	if len(domains) > nativeInserterAssignmentLimit {
		return nil, ctx.Err()
	}
	cells := make(map[[3]int][]int, len(domains))
	selected := make([]int, len(domains))
	visited := make([]int, len(domains))
	trials := 0
	for i := range domains {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		selected[i] = -1
		for choice := range domains[i].choices {
			if trials >= nativeInserterAssignmentLimit {
				return nil, ctx.Err()
			}
			trials++
			if trials%64 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			boxes := domains[i].choices[choice].boxes
			if len(boxes) == 0 {
				selected[i] = choice
				break
			}
			bounds, valid := nativeInserterChoiceRange(boxes)
			if !valid {
				return nil, nil
			}
			if !bounds.each(func(cell [3]int) bool {
				for _, j := range cells[cell] {
					if visited[j] == trials {
						continue
					}
					visited[j] = trials
					if nativeInserterGeometryConflict(boxes, domains[j].choices[selected[j]].boxes) {
						return false
					}
				}
				return true
			}) {
				continue
			}
			selected[i] = choice
			bounds.each(func(cell [3]int) bool { cells[cell] = append(cells[cell], i); return true })
			break
		}
		if selected[i] < 0 {
			return nil, nil
		}
	}
	return selected, ctx.Err()
}

// nativeInserterChoiceRange 职责：以与完整约束图相同的外扩量包住当前臂的全部动态盒。
// 使用：仅索引真正尝试的端点。边界：非有限、异常大或空的包络不建立空间索引。
func nativeInserterChoiceRange(boxes []placement.OwnedBox) (worldSpatialRange, bool) {
	var low, high placement.Vector
	if len(boxes) == 0 {
		return worldSpatialRange{}, false
	}
	for i := range boxes {
		g := &boxes[i].Geometry
		if !g.Valid() {
			return worldSpatialRange{}, false
		}
		a, b := g.Bounds()
		for axis := range low {
			if i == 0 || a[axis]-1e-6 < low[axis] {
				low[axis] = a[axis] - 1e-6
			}
			if i == 0 || b[axis]+1e-6 > high[axis] {
				high[axis] = b[axis] + 1e-6
			}
		}
	}
	for axis := range low {
		if !(math.Abs(low[axis]) <= 1e6 && math.Abs(high[axis]) <= 1e6 && high[axis]-low[axis] <= 16*packingCellMeters) {
			return worldSpatialRange{}, false
		}
	}
	return worldSpatialBounds(low, high, packingCellMeters), true
}
