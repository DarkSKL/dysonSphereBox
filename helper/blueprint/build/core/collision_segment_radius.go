package build

// 文件职责：在精确线段到盒距离之前应用局部投影的保守距离下界。
// 使用：供电候选的大量胶囊净空判定；边界：仅提前排除明确远离的线段，临界值仍调用原精确公式，不更改碰撞半径。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// collisionSegmentWithinRadius 职责：以逐轴区间下界跳过肯定超出半径的线段；使用：空间桶命中后的胶囊窄相位；边界：仅返回原严格距离比较的结果，浮点临界附近保守回退精确计算。
func collisionSegmentWithinRadius(box placement.Box, first, second placement.Vector, radiusSquared float64) bool {
	relative, displacement := first.Sub(box.Center), second.Sub(first)
	lowerBound := 0.
	for axis := range box.Axes {
		basis := box.Axes[axis]
		origin := relative.Dot(basis)
		end := origin + displacement.Dot(basis)
		gap := collisionSegmentAxisGap(origin, end, box.HalfSize[axis])
		lowerBound += gap * gap
		// 下界等于阈值或非常接近时仍交给原公式，避免浮点投影舍入影响严格小于边界。
		if lowerBound > radiusSquared+1e-8*(1+lowerBound) {
			return false
		}
	}
	return box.SegmentDistanceSquared(first, second) < radiusSquared
}

// collisionSegmentAxisGap 职责：求投影区间到盒半宽的非负间隙；边界：不可排序端点或非物理半宽按原浮点规则计算。
func collisionSegmentAxisGap(low, high, half float64) float64 {
	if low > high {
		low, high = high, low
	}
	if !(low <= high && half >= 0 && half <= math.MaxFloat64) {
		return math.Max(0, math.Max(math.Min(low, high)-half, -math.Max(low, high)-half))
	}
	if low > half {
		return low - half
	}
	if high < -half {
		return -high - half
	}
	return 0
}
