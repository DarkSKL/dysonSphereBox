package build

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/utils/exact"
)

// periodicNearDirectPath 先尝试实际同料接缝直线。连续校验保留首尾节点、带距、路径净空和端点身份。
func periodicNearDirectPath(ctx context.Context, env *transportEnvironment, from, to *placed) []vector {
	a, c := from.a, to.a
	w, h := math.Abs(a.x-c.x), math.Abs(a.y-c.y)
	if w+h > 32 || ctx.Err() != nil {
		return nil
	}
	// 交点与两个轴段组成同一条接缝，高度按沿线行程分配，不在两端间拉斜线。
	if w+h <= conveyorMotionEpsilon {
		path := env.appendRailSegment([]vector{a}, c)
		if env.densePathClear(path, from, to) {
			return path
		}
		return nil
	}
	var best []vector
	score := math.Inf(1)
	intent := env.conveyorEndpoints(from, to, nil)
	for _, v := range [...]vector{{c.x, a.y, a.z + (c.z-a.z)*w/(w+h)}, {a.x, c.y, a.z + (c.z-a.z)*h/(w+h)}} {
		path := []vector{a}
		if w > 0 && h > 0 {
			path = env.appendRailSegment(path, v)
		}
		path = env.appendRailSegment(path, c)
		cost := env.transportPathCost(path) + intent.complete(path, -1)
		if cost < score && env.densePathClear(path, from, to) {
			best, score = path, cost
		}
		if w == 0 || h == 0 {
			break
		}
	}
	return best
}

// reservePeriodicNearPorts 保护尚未布线的真实端口通道，保持工序口可达。
func reservePeriodicNearPorts(env *transportEnvironment, nets []*periodicNetwork) {
	for _, net := range nets {
		stops := net.stops
		if stops == nil {
			stops = periodicNetworkStops(net)
		}
		for i := 1; i < len(stops); i++ {
			from, to := stops[i-1][1], stops[i][0]
			if from == to {
				continue
			}
			for end, p := range []*placed{from, to} {
				q := to
				if end == 1 {
					q = from
				}
				offset := vector{x: q.a.x - p.a.x, y: q.a.y - p.a.y}
				d := env.densePorts.outward(p, offset, end == 0)
				best := math.Inf(1)
				var selected vector
				steps := periodicBeltSteps()
				if env.disableVerticalBelts {
					steps = env.conveyorRouteSteps()
				}
				for _, step := range steps {
					n := vector{x: math.Round(p.a.x) + step.x, y: math.Round(p.a.y) + step.y, z: p.a.z + step.z}
					if n.x < env.minimum.x || n.x > env.maximum.x || n.y < env.minimum.y || n.y > env.maximum.y || n.z < 0 || n.z > env.maximum.z ||
						!env.gradeOK(p.a, n) || !env.densePorts.nodeClear(n, nil) || !env.densePorts.spanClear(p.a, n) || !env.reservedSpanClear(p.a, n, from, to) {
						continue
					}
					value := .4*periodicEstimatedDistance(n, q.a) + .4*step.z - 1.3*(step.x*d.x+step.y*d.y)
					if value < best {
						best, selected = value, n
					}
				}
				if !math.IsInf(best, 1) {
					env.reserveTransportSpan(p.a, selected, p)
				}
			}
		}
	}
}

// nearestPeriodicRailOrder 在已有分段会超单带时配对更近的独立料轨，两侧仍由原规范边逐机分配。
func nearestPeriodicRailOrder(sides [2][]periodicSeamTrackTap, rails []periodicSeamRail, boundary int, capacity materialRate) [2][]periodicSeamTrackTap {
	if boundary != 0 {
		return sides
	}
	total := exact.Zero()
	for _, tap := range sides[0] {
		total = exact.Add(total, tap.gross)
	}
	if exact.Cmp(total, capacity) <= 0 || len(sides[0]) == 0 || len(sides[1]) == 0 {
		return sides
	}
	endpoint := func(tap periodicSeamTrackTap) vector {
		rail := rails[tap.track]
		if rail.output {
			return rail.belts[len(rail.belts)-1].a
		}
		return rail.belts[0].a
	}
	var best [2][]periodicSeamTrackTap
	score := math.Inf(1)
	for _, source := range sides[0] {
		for _, target := range sides[1] {
			var ordered [2][]periodicSeamTrackTap
			for side, anchor := range []vector{endpoint(target), endpoint(source)} {
				ordered[side] = slices.Clone(sides[side])
				slices.SortStableFunc(ordered[side], func(a, c periodicSeamTrackTap) int {
					x, y := periodicEstimatedDistance(endpoint(a), anchor), periodicEstimatedDistance(endpoint(c), anchor)
					if x < y {
						return -1
					}
					if x > y {
						return 1
					}
					return 0
				})
			}
			cuts, err := periodicSeamPartition(ordered, 0, capacity)
			if err != nil {
				continue
			}
			copyOfOrder := ordered
			value := 0.
			valid := true
			for len(copyOfOrder[0])+len(copyOfOrder[1]) > 0 {
				if cuts[0] == 0 || cuts[1] == 0 {
					valid = false
					break
				}
				a, c := endpoint(copyOfOrder[0][0]), endpoint(copyOfOrder[1][0])
				value += periodicEstimatedDistance(a, c)
				copyOfOrder[0], copyOfOrder[1] = copyOfOrder[0][cuts[0]:], copyOfOrder[1][cuts[1]:]
				if len(copyOfOrder[0])+len(copyOfOrder[1]) == 0 {
					break
				}
				cuts, err = periodicSeamPartition(copyOfOrder, 0, capacity)
				if err != nil {
					valid = false
					break
				}
			}
			if valid && value < score {
				best, score = ordered, value
			}
		}
	}
	if math.IsInf(score, 1) {
		return sides
	}
	return best
}
