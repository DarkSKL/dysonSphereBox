package build

// 文件职责：在同一纬线上构造单调的低坡进出料直线。
// 使用：相位固定且供需独占的双面机排。边界：成品线路仍按原生带距、坡度、障碍、接头及物流约束复核。

import (
	"math"
	"slices"

	buildgeometry "DysonSphereBox/helper/blueprint/build/geometry"
)

// directRailMonotone 职责：复核真实有向路径保持单一纬线和前进方向。使用：完成接线后。
// 边界：仅允许有水平位移的升降，不允许原地垂直、回走和斜向接入。
func directRailMonotone(route *transportRoute) bool {
	if len(route.path) < 2 {
		return false
	}
	for i := 1; i < len(route.path); i++ {
		a, c := route.path[i-1].a, route.path[i].a
		if a.y != c.y || a.x == c.x || (a.x < c.x) != (route.from == nil) {
			return false
		}
	}
	return true
}

// directRailPoints 职责：以最高层纬圈弧长和径向位移上界均分一段。使用：原生同纬直线或连续斜坡的采样。
// 边界：长跨距的整段弦长会低估曲面路径；保留原接头和坡顶，再逐段复核真实单精度坐标。
func (frame *densePolarFrame) directRailPoints(way []vector) []vector {
	const layer = float64(buildgeometry.LayerPitch)
	const radius = 200 + float64(buildgeometry.BaseLift) + .2
	coords := []vector{way[0]}
	latitude := (float64(frame.start) + way[0].y) * float64(frame.latitudeStep)
	angle := float64(frame.longitudeStep) * math.Cos(latitude)
	for i := 1; i < len(way); i++ {
		a, c := way[i-1], way[i]
		outer := radius + math.Max(a.z, c.z)*layer
		length := math.Hypot((c.x-a.x)*outer*angle, (c.z-a.z)*layer)
		n := max(1, int(math.Ceil(length/(denseRouteMaximumSpan-.04))))
		for j := 1; j < n; j++ {
			fraction := float64(j) / float64(n)
			coords = append(coords, vector{a.x + fraction*(c.x-a.x), a.y, a.z + fraction*(c.z-a.z)})
		}
		coords = append(coords, c)
	}
	return coords
}

// tryDirectRail 职责：在独占轨道内尝试近栏直达或跨栏一次起落。使用：端点、边界和静态实体已固定时。
// 边界：两档科技都遵循限坡；任一接头、碰撞或净距失败即换几何，不在窄缝内局部绕行。
// 逻辑流：1. 验证独占端口和纬线 => 2. 分配最长可用的平缓起落 => 3. 用原生世界坐标验证每一段。
func (env *transportEnvironment) tryDirectRail(route *transportRoute) []vector {
	source, target := route.transportSource(), route.end
	index := env.densePorts
	if index != nil && index.polarFrame == nil && index.boundary != nil && index.boundary.parallelRails {
		// 普通模式沿用原有平面跨栏验算，成图仍须逐段核实同一纬线和前进方向。
		return env.tryParallelProductionRail(route)
	}
	if source == nil || target == nil || source.output != nil || index == nil || !index.strictBelts ||
		index.polarFrame == nil || index.boundary == nil || !index.boundary.parallelRails {
		return nil
	}
	input := route.from == nil
	west, east := source.a, target.a
	if !input {
		west, east = east, west
	}
	dx := east.x - west.x
	if dx <= .5 || west.y != east.y || east.z != 0 || input && west.z != 2 || !input && west.z != 0 {
		return nil
	}
	frame := index.polarFrame
	test := func(way []vector) []vector {
		if !input {
			slices.Reverse(way)
		}
		for _, p := range way {
			if p.x < env.minimum.x || p.x > env.maximum.x || p.y < env.minimum.y || p.y > env.maximum.y || p.z < env.minimum.z || p.z > env.maximum.z {
				return nil
			}
		}
		points := frame.directRailPoints(way)
		for i := 1; i < len(points); i++ {
			a, c := index.world(points[i-1]), index.world(points[i])
			if !surfaceGradeOK(vector{a[0], a[1], a[2]}, vector{c[0], c[1], c[2]}, false) {
				return nil
			}
		}
		if !hubStreetRailTurns(points) || !env.denseLongBeltCandidateClear(points, source, target) {
			return nil
		}
		return points[1:]
	}
	// 电塔盒顶 5.8 米，加带半径 0.23 米，能越过电塔的最低整层为第五层。
	const crest = 5.
	if dx < 2*(2*crest-west.z)+.5 {
		return test([]vector{west, east})
	}
	if crest > env.maximum.z {
		return nil
	}
	// 沿经线收缩的反比放长坡道，保留 1.5 格/层的最低水平跨度及投影余量。
	ratio := math.Cos((float64(frame.start) + west.y) * float64(frame.latitudeStep))
	for _, slope := range [...]float64{1.75, 1.625, 1.55, 1.515} {
		stride := slope / ratio
		start, end := west.x+(crest-west.z)*stride, east.x-crest*stride
		if end-start < .5 {
			continue
		}
		if path := test([]vector{west, {start, west.y, crest}, {end, east.y, crest}, east}); len(path) > 0 {
			return path
		}
	}
	return nil
}
