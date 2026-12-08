package placement

// 文件职责：为三维定向碰撞盒提供空间哈希宽相位。
// 使用：把适用同一碰撞规则的对象一起登记，寻找首个冲突。
// 边界：不决定建筑类别豁免；不同规则的对象应由调用方分开或另行筛选。

import (
	"context"
	"fmt"
	"math"
)

// OwnedBox 职责：把碰撞盒关联到最终建筑编号；使用：占位验证；边界：同一建筑的多个盒不会彼此构成冲突。
type OwnedBox struct {
	// Owner 职责：保存最终建筑编号；使用：冲突诊断；边界：须非负。
	Owner int
	// Geometry 职责：保存世界定向盒；使用：宽窄相位；边界：必须通过 Valid。
	Geometry Box
}

// cellKey 将三个世界格坐标无损打包。已核验的范围为每轴 ±125000，各占 18 位。
func cellKey(x, y, z int) uint64 {
	const bias = 1 << 17
	return uint64(x+bias)<<36 | uint64(y+bias)<<18 | uint64(z+bias)
}

// ConflictStatistics 职责：记录一次索引检查的真实工作；使用：FirstConflictWithStatistics 性能诊断；边界：候选按局部去重后的不同建筑形状对计数，不跨调用去重。
type ConflictStatistics struct {
	// CandidatePairs 职责：累计宽相位返回的有效形状对；使用：索引效率诊断；边界：同建筑和重复哈希桶命中不计入。
	CandidatePairs uint64
	// NarrowPhaseChecks 职责：累计真实 OBB Overlaps 调用；使用：窄相位诊断；边界：本索引每个有效候选执行一次。
	NarrowPhaseChecks uint64
}

// FirstConflict 职责：寻找两个不同建筑的正体积碰撞；使用：静态对象模型验证；边界：无冲突返回 -1/-1，未知或过大几何返回错误，取消立即终止。
func FirstConflict(ctx context.Context, boxes []OwnedBox) (int, int, error) {
	return firstConflict(ctx, boxes, nil)
}

// FirstConflictWithStatistics 职责：保留相同碰撞顺序并附带实际计数；使用：生成诊断；边界：统计不放宽几何、取消或索引上限，失败也返回已执行计数。
func FirstConflictWithStatistics(ctx context.Context, boxes []OwnedBox) (left, right int, statistics ConflictStatistics, err error) {
	left, right, err = firstConflict(ctx, boxes, &statistics)
	return
}

// firstConflict 职责：执行共享的空间哈希和 OBB 窄相位；使用：两种公开入口；边界：可选计数器不参与碰撞判断。
func firstConflict(ctx context.Context, boxes []OwnedBox, statistics *ConflictStatistics) (int, int, error) {
	occupied := map[uint64][]int{}
	// 以当前盒编号加一作访问标记；同一对盒跨多个格时只运行一次窄相位。
	visited := make([]int, len(boxes))
	for i := range boxes {
		box := &boxes[i]
		if err := ctx.Err(); err != nil {
			return -1, -1, err
		}
		if box.Owner < 0 || !box.Geometry.Valid() {
			return -1, -1, fmt.Errorf("建筑 %d 的碰撞盒无效", box.Owner)
		}
		low, high := box.Geometry.Bounds()
		var minimum, maximum [3]int
		cellCount := 1
		for dimension := 0; dimension < 3; dimension++ {
			if math.Abs(low[dimension]) > 1e6 || math.Abs(high[dimension]) > 1e6 {
				return -1, -1, fmt.Errorf("建筑 %d 的碰撞范围超限", box.Owner)
			}
			minimum[dimension] = int(math.Floor(low[dimension] / 8))
			maximum[dimension] = int(math.Floor(high[dimension] / 8))
			count := maximum[dimension] - minimum[dimension] + 1
			if count > 256 || cellCount > 4096/count {
				return -1, -1, fmt.Errorf("建筑 %d 的碰撞盒覆盖格数超限", box.Owner)
			}
			cellCount *= count
		}
		for x := minimum[0]; x <= maximum[0]; x++ {
			for y := minimum[1]; y <= maximum[1]; y++ {
				for z := minimum[2]; z <= maximum[2]; z++ {
					key := cellKey(x, y, z)
					bucket := occupied[key]
					for _, j := range bucket {
						if visited[j] == i+1 || box.Owner == boxes[j].Owner {
							continue
						}
						visited[j] = i + 1
						if statistics != nil {
							statistics.CandidatePairs++
							statistics.NarrowPhaseChecks++
						}
						if BoxesOverlap(&box.Geometry, &boxes[j].Geometry) {
							return boxes[j].Owner, box.Owner, nil
						}
					}
					occupied[key] = append(bucket, i)
				}
			}
		}
	}
	return -1, -1, nil
}
