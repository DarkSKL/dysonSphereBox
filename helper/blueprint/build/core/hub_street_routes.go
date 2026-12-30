package build

// 文件职责：真实端口间的正交通道规划。先求平面的主轴和转点，再给同一条中心线分配地面、坡道或跨越。
// 使用：直连、配送、塔的内部接线及厂界。边界：只提交完整通过带距、静态实体、预留和已有路线复核的路径。

import "math"

// tryConveyorAisle 职责：从已有带伸出的真实方向构造直行、单折和共线通道。使用：平面转角保留实体，坡度只改变高度。
// 边界：不分配新建筑或修改占位。长距离及被挡的连接仍由有界网格求解器处理。
func (env *transportEnvironment) tryConveyorAisle(route *transportRoute) []vector {
	source, target := route.transportSource(), route.end
	if env.densePorts == nil || source == nil || target == nil || source.output != nil || source.a.z != 0 || target.a.z != 0 {
		return nil
	}
	if env.directConveyorPort(route) {
		return []vector{target.a}
	}
	a, c := source.a, target.a
	reach := math.Abs(a.x-c.x) + math.Abs(a.y-c.y)
	if reach > 60 || reach < conveyorMotionEpsilon {
		return nil
	}
	preferred := denseExternalStep(route)
	if route.from != nil {
		preferred = denseRotateVector(vector{x: -1}, route.from.quarterTurns)
	}
	from := env.densePorts.outward(source, preferred, true)
	next := 0
	if route.to != nil {
		next = route.to.quarterTurns
	}
	into := env.densePorts.outward(target, denseRotateVector(vector{x: -1}, next), false)
	intent := env.conveyorEndpoints(source, target, nil)
	free := route.from != nil && route.to != nil && intent.occupancy != nil
	allowStart, allowEnd := free && env.freeConveyorEnd(source), free && env.freeConveyorEnd(target)
	boundary := route.to == nil && route.edge.FlowKind == "leftover" && route.boundary == target
	var best []vector
	bestCost := math.Inf(1)
	var store [66]vector
	trial := store[:0]
	// 只向空旷的方向试伸。外口的固定引线仍遵守原有的方向约束。
	attempt := func(p, q vector) {
		var breaks [4]vector
		breaks[0] = a
		n := 1
		distance := 0.
		for _, v := range [...]vector{p, q, c} {
			u := breaks[n-1]
			if u == v {
				continue
			}
			if v.x < env.minimum.x || v.x > env.maximum.x || v.y < env.minimum.y || v.y > env.maximum.y || v.x != u.x && v.y != u.y {
				return
			}
			if n > 1 && !transportShortcutForward(breaks[n-2], u, v) {
				return
			}
			distance += math.Abs(v.x-u.x) + math.Abs(v.y-u.y)
			breaks[n] = v
			n++
		}
		if n < 2 || distance > bestCost {
			return
		}
		first, last := breaks[1], breaks[n-2]
		dotStart := (first.x-a.x)*from.x + (first.y-a.y)*from.y
		dotEnd := (last.x-c.x)*into.x + (last.y-c.y)*into.y
		if !allowStart && dotStart < -conveyorMotionEpsilon || !allowEnd && dotEnd < -conveyorMotionEpsilon || boundary && dotEnd < 1-conveyorMotionEpsilon {
			return
		}
		levels, count := conveyorAisleLevels(breaks[:n], env.disableVerticalBelts, env.densePorts.polarFrame)
		for _, height := range levels[:count] {
			if height > env.maximum.z || distance+3*height > bestCost {
				break
			}
			if height > 0 && height > distance*.75 && height > 1 {
				break
			}
			if height > 0 && height < env.minimum.z {
				continue
			}
			trial = trial[:0]
			trial = append(trial, a)
			// 接头到第一或末一折不足以完成升降时，利用其余同一通道在转角前后分担坡长。
			if env.disableVerticalBelts && height > 0 && n > 2 &&
				(conveyorGradeRun(env.densePorts.polarFrame, a, first) < 1.5*height ||
					conveyorGradeRun(env.densePorts.polarFrame, last, c) < 1.5*height) {
				var storage [6]vector
				way := conveyorGradeCrest(storage[:0], breaks[:n], height, env.densePorts.polarFrame)
				if len(way) < 2 {
					continue
				}
				for _, v := range way[1:] {
					trial = env.appendRailSegment(trial, v)
				}
			} else {
				for s := 1; s < n; s++ {
					v := breaks[s]
					if s < n-1 {
						v.z = height
					}
					extra := s == n-1 && n == 2 && height > 0
					if extra {
						m := vector{(a.x + c.x) / 2, (a.y + c.y) / 2, height}
						trial = env.appendRailSegment(trial, m)
					}
					trial = env.appendRailSegment(trial, v)
				}
			}
			length := env.transportPathCost(trial)
			if length > bestCost {
				continue
			}
			length += intent.complete(trial, -1)
			if length > bestCost || length == bestCost && len(trial)-1 >= len(best) || !env.denseLongBeltCandidateClear(trial, source, target) {
				continue
			}
			best, bestCost = append(best[:0], trial[1:]...), length
		}
	}
	dx, dy := c.x-a.x, c.y-a.y
	if dx == 0 || dy == 0 {
		attempt(a, c)
	} else {
		attempt(vector{x: c.x, y: a.y}, c)
		attempt(vector{x: a.x, y: c.y}, c)
	}
	if bestCost <= reach+conveyorMotionEpsilon {
		return best
	}
	// 两侧轨道共用一个横向或纵向通道。相邻排过窄时，只从排外侧选取另一条直通道。
	for _, axis := range []bool{true, false} {
		s, t := a.x, c.x
		if !axis {
			s, t = a.y, c.y
		}
		if axis && dy == 0 || !axis && dx == 0 {
			continue
		}
		low, high := min(s, t), max(s, t)
		var tried [16]float64
		used := 0
		for _, pivot := range [...]float64{(s + t) / 2, low + 1, high - 1, low + 2, high - 2, low - .5, high + .5, low - 1, high + 1, low - 2, high + 2} {
			if pivot == s || pivot == t {
				continue
			}
			seen := false
			for _, x := range tried[:used] {
				if x == pivot {
					seen = true
					break
				}
			}
			if seen {
				continue
			}
			tried[used] = pivot
			used++
			if axis {
				attempt(vector{x: pivot, y: a.y}, vector{x: pivot, y: c.y})
			} else {
				attempt(vector{x: a.x, y: pivot}, vector{x: c.x, y: pivot})
			}
		}
	}
	// 同向机排沿真实带口的坐标试连。入口和中点被挡时，分数带口换到整数网格容易越过目标后再折返。
	if route.from != nil && route.to != nil && (!denseIntegerNode(a) || !denseIntegerNode(c)) {
		if alongX, ok := env.parallelAisleAxis(source, target); ok && (len(best) == 0 || env.compareConveyorPaths(source, target, best)) {
			lo, hi := min(a.x, c.x), max(a.x, c.x)
			if alongX {
				lo, hi = min(a.y, c.y), max(a.y, c.y)
			}
			// 中线、距入口和出口各一格及两格已试过。只补两端之间未覆盖的整格断面，在首组改进处结束。
			ceiling := bestCost
			for inset := 3.; inset < (hi-lo)/2; inset++ {
				for _, pivot := range [...]float64{lo + inset, hi - inset} {
					if alongX {
						attempt(vector{x: a.x, y: pivot}, vector{x: c.x, y: pivot})
					} else {
						attempt(vector{x: pivot, y: a.y}, vector{x: pivot, y: c.y})
					}
				}
				if bestCost < ceiling {
					break
				}
			}
		}
	}
	if env.densePorts.boundary != nil && env.densePorts.boundary.rampCrossing && !env.disableVerticalBelts {
		if path := env.aisleRampAlternative(source, target, best, trial[:0], intent, bestCost); len(path) > 0 {
			return path
		}
	}
	return best
}

// parallelAisleAxis 职责：判断两条机排能否沿实际带口所在的坐标轴同向接通。
// 使用：可见走廊的补充断面。边界：须有唯一的进出方向，两折之间至少两格，沿来向回退或换向不适用。
func (env *transportEnvironment) parallelAisleAxis(source, target *placed) (alongX, ok bool) {
	from, into, known := env.conveyorPortAxes(source, target)
	if !known {
		return false, false
	}
	dx, dy := target.a.x-source.a.x, target.a.y-source.a.y
	if from.y == 0 && into.y == 0 && from.x*into.x < 0 {
		return true, dx*from.x > 0 && math.Abs(dx) >= 2 && math.Abs(dy) > 6
	}
	return false, from.x == 0 && into.x == 0 && from.y*into.y < 0 && dy*from.y > 0 && math.Abs(dy) >= 2 && math.Abs(dx) > 6
}

// conveyorAisleLevels 职责：按实际可用经向坡长，为两端同高的直桥补一个对称缓坡高度。
// 使用：两端各用一半的横向距离，每格至多爬升半层，已知球面时先扣除经向收缩。
// 边界：原六档不变，不提高上限；多折线路仍由转角分配坡长。所有候选继续走同一净空、带距和球面复核。
func conveyorAisleLevels(way []vector, limited bool, frame *densePolarFrame) ([7]float64, int) {
	levels := [7]float64{0, .5, 1, 2, 3, 4}
	count := len(levels) - 1
	if !limited || len(way) != 2 || way[0].x == way[1].x || way[0].y != way[1].y || way[0].z != 0 || way[1].z != 0 {
		return levels, count
	}
	crest := conveyorGradeRun(frame, way[0], way[1]) / 4
	for i, level := range levels[:count] {
		if math.Abs(crest-level) <= conveyorMotionEpsilon {
			break
		}
		if crest < level {
			copy(levels[i+1:], levels[i:count])
			levels[i] = crest
			count++
			break
		}
	}
	return levels, count
}

// appendRailSegment 职责：按物理跨度等距铺设一个轴段；使用：每个转点恰好一次；边界：精确保留端点与平面的固定轴。
func (env *transportEnvironment) appendRailSegment(points []vector, v vector) []vector {
	u := points[len(points)-1]
	d := transportShortcutLength(transportShortcutCenter(env.densePorts, u), transportShortcutCenter(env.densePorts, v))
	count := max(1, int(math.Ceil(d/(denseRouteMaximumSpan-.045))))
	for i := 1; i < count; i++ {
		f := float64(i) / float64(count)
		points = append(points, vector{u.x + (v.x-u.x)*f, u.y + (v.y-u.y)*f, u.z + (v.z-u.z)*f})
	}
	return append(points, v)
}

// hubStreetRailTurns 职责：检查试排链内部各转角的行进方向。使用：计算完整路线。边界：不替代碰撞判断。
func hubStreetRailTurns(path []vector) bool {
	for i := 1; i < len(path)-1; i++ {
		if !transportShortcutForward(path[i-1], path[i], path[i+1]) {
			return false
		}
	}
	return true
}
