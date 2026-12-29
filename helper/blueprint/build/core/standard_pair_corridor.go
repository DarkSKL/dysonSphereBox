package build

// 文件职责：为错位分栏的独立进出料带试算同向直线和缓坡跨越。
// 使用：全场寻路已有真实接口和占位索引时，先沿出货方向检查可见通道。
// 边界：沿用原料与交付的真实端点，跨越高度受本轮限制。失败交回原寻路流程。

import "math"

// standardPairInputRows 职责：核实每个接头独占同相位的原生行。使用：相向机排已经按列错开时。
// 边界：实际进料纬线须相差至少一格，缺行距或混合相位时保留原有槽位分配。
func standardPairInputRows(points []vector) bool {
	if len(points) < 2 {
		return false
	}
	rows := make(map[float64]struct{}, len(points))
	for _, p := range points {
		dy := p.y - points[0].y
		if dy != math.Round(dy) {
			return false
		}
		if _, repeated := rows[dy]; repeated {
			return false
		}
		rows[dy] = struct{}{}
	}
	return true
}

// tryParallelProductionRail 职责：在真实带口切向上寻找直达通道。使用：普通双面分栏独占进出料口。
// 边界：只走西向交付或东向供料，不允许反向或过界。所有路径都复用静态盒、带段、预留接口与自身净距校验。
// 逻辑流：1. 验证真实端头和轴向 => 2. 同轴跨列先留电塔净空，再试直连与低坡 => 3. 返回包含目标的实物点列，不提前写入占位。
func (env *transportEnvironment) tryParallelProductionRail(route *transportRoute) []vector {
	source, target := route.transportSource(), route.end
	if source == nil || target == nil || source.output != nil || env.densePorts == nil || !env.densePorts.strictBelts || env.densePorts.boundary == nil {
		return nil
	}
	input := route.from == nil
	row, west, east := route.from, target.a, source.a
	if input {
		row, west, east = route.to, source.a, target.a
	}
	if !input && route.to != nil || row == nil || row.line == nil || !row.line.standardCompactPaired || row.quarterTurns != 0 || east.z != 0 {
		return nil
	}
	dx, dy := east.x-west.x, math.Abs(east.y-west.y)
	if dx <= .5 || dy > dx {
		return nil
	}
	test := func(way []vector) []vector {
		if !input {
			for i, j := 0, len(way)-1; i < j; i, j = i+1, j-1 {
				way[i], way[j] = way[j], way[i]
			}
		}
		for _, p := range way {
			if p.x < env.minimum.x || p.x > env.maximum.x || p.y < env.minimum.y || p.y > env.maximum.y || p.z < env.minimum.z || p.z > env.maximum.z {
				return nil
			}
		}
		points := throughRailPoints(env, way)
		if len(points) < 2 || !hubStreetRailTurns(points) || !env.denseLongBeltCandidateClear(points, source, target) {
			return nil
		}
		return points[1:]
	}
	// 电力感应塔的建造盒顶为 5.8 米，计入带半径 0.23 米，每层约 1.333 米，首个能跨过塔位的整层为 5。
	// 两向长带都须预留供电空间。缓坡两端之间至少留半格，短接头仍走原直达方案。只抬高厂内跨线，不增加厂界层数。
	const crest = 5.
	if env.densePorts.boundary.parallelPower && dy == 0 && crest <= env.maximum.z && dx >= 2*(2*crest-west.z)+.5 {
		for _, stride := range [...]float64{2, 1.75, 1.625, 1.5, 1.46, 1.375, 1.25, 1, .75} {
			ramp := max(.5, (crest-west.z)*stride)
			if path := test([]vector{west, {west.x + ramp, west.y, crest}, {east.x - crest*stride, east.y, crest}, east}); len(path) > 0 {
				return path
			}
		}
	}
	if path := test([]vector{west, east}); len(path) > 0 {
		return path
	}
	// 每升一层的水平延伸格数，依次为厂界侧和生产侧。先试对称缓坡，再试受端口净距限制的非对称方案。
	// 1.46 格是接近赤道时每层升降仍能保持温和坡度的紧凑备选。穿过相邻列的长距离高架仍要完整检查。
	slopes := [...][2]float64{
		{2, 2}, {1.75, 1.75}, {1.625, 1.625}, {1.5, 1.5}, {1.46, 1.46},
		{1.5, 1.375}, {1.375, 1.5}, {1.25, 1.75},
		{1, 1.5}, {1, 1.46}, {1, 1.375}, {1, 1}, {.75, .75},
	}
	for height := west.z; height <= min(env.maximum.z, 2*(denseBoundaryLevels-1)); height++ {
		for _, ratio := range slopes {
			first := max(.5, ratio[0]*(height-west.z))
			last := max(.5, ratio[1]*height)
			if max(first, dy)+last+.5 <= dx {
				if path := test([]vector{west, {x: west.x + max(first, dy), y: east.y, z: height}, {x: east.x - last, y: east.y, z: height}, east}); len(path) > 0 {
					return path
				}
			}
			if dy > 0 && first+max(last, dy)+.5 <= dx {
				if path := test([]vector{west, {x: west.x + first, y: west.y, z: height}, {x: east.x - max(last, dy), y: west.y, z: height}, east}); len(path) > 0 {
					return path
				}
			}
		}
	}
	return nil
}
