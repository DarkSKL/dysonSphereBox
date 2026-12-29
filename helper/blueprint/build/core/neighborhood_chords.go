package build

// 文件职责：在给定的带路控制点之间按实际米制跨度等分采样。
// 使用：密铺塔组的横纵带路和配送单元接线。边界：只生成真实带节点，不寻找跨厂直连捷径。

import (
	"math"
	"slices"
)

// hubFreeBeltShortcutsKey 职责：启用独占带的采样优化。使用：界定重采样和可选工作量。边界：不授予跨越已有折角的权限。
type hubFreeBeltShortcutsKey struct{}

// sampleNeighborhoodChord 职责：等分控制点之间的各段。使用：按实际米制带距保留球面投影余量。边界：坡度、场地和转向必须同时通过。
func (env *transportEnvironment) sampleNeighborhoodChord(prefix, middle, suffix []vector) ([]vector, float64) {
	points := slices.Clone(prefix)
	distance := 0.
	for _, endpoint := range middle {
		start := points[len(points)-1]
		if endpoint == start {
			continue
		}
		horizontal := math.Hypot(endpoint.x-start.x, endpoint.y-start.y)
		if horizontal < math.Abs(endpoint.z-start.z) ||
			endpoint.x < env.minimum.x || endpoint.x > env.maximum.x ||
			endpoint.y < env.minimum.y || endpoint.y > env.maximum.y {
			return nil, 0
		}
		span := transportShortcutLength(transportShortcutCenter(env.densePorts, start), transportShortcutCenter(env.densePorts, endpoint))
		distance += span
		maxSpan := (denseRouteMaximumSpan - .035) / (1 + max(start.z, endpoint.z)/150)
		points = neighborhoodSubdivide(points, start, endpoint, max(1, int(math.Ceil(span/maxSpan))))
	}
	points = append(points, suffix...)
	if !hubStreetRailTurns(points) {
		return nil, 0
	}
	return points, distance
}

// neighborhoodSubdivide 职责：将一段等分为给定数量的带边。使用：调用者已核对跨度。边界：包含终点并保留原坐标，不重复起点。
func neighborhoodSubdivide(points []vector, a, z vector, count int) []vector {
	for i := 1; i < count; i++ {
		f := float64(i) / float64(count)
		points = append(points, vector{a.x + f*(z.x-a.x), a.y + f*(z.y-a.y), a.z + f*(z.z-a.z)})
	}
	return append(points, z)
}
