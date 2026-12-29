package build

// 文件职责：为原接驳算法已失败的端口保留原半格备用并在全部失败后接入共用局部搜索。
// 使用：密铺寻路原循环结束后；边界：不替换、重排或裁减原portal，不放宽任何物理阈值及单次搜索预算。

import (
	"context"
	"math"
)

// denseSidePortals 职责：从真实端点两侧各外伸半格，检查相邻整数接驳。
// 使用：原算法没有完整路线时；边界：最多三个相邻高度、每高度两个不同出口，固定地面直出头不使用此备用；所有新增段仍核对原权限、静态盒、独立带、自距及连续预留。
func (env *transportEnvironment) denseSidePortals(endpoint, source, target *placed, preferred vector, sourceSide, fixedGroundStem bool) []denseRoutePortal {
	return env.denseLateralPortals(endpoint, source, target, preferred, sourceSide, fixedGroundStem, []float64{.5}, 2)
}

// findDenseTransportPath 职责：从已知可行通道的上界开始，按真实端口为每条接线选择可建路径。
// 使用：边界供料和交付先找低层完整路线，再用全高度和侧向接驳。边界：其它路线直接使用完整高度，返回前恢复候选原有的高度范围。
func (env *transportEnvironment) findDenseTransportPath(ctx context.Context, route *transportRoute, tail []*placed, incoming map[*placed]int, preferred vector, visible ...[]vector) (points []vector, tailIndex, expanded, maximum, searches int) {
	// 小型普通图的预检比存取跨前缀证书更便宜；大型或密铺图才开启复用。
	plane := (env.maximum.x - env.minimum.x + 1) * (env.maximum.y - env.minimum.y + 1)
	if !env.densePorts.strictBelts || plane >= 16384 {
		previousMemo := env.goalProofMemo
		memo := &transportGoalProofMemo{}
		env.goalProofMemo = memo
		defer func() {
			env.goalProofMemo = previousMemo
			if memo.calls > 0 {
				recordCandidatePlans(ctx, "transport-goal-approach", memo.calls, memo.calls-memo.hits, 0)
			}
		}()
	}
	if floor := cascadeOverflowFloor(route); floor > env.minimum.z {
		previous := env.minimum.z
		env.minimum.z = floor
		defer func() { env.minimum.z = previous }()
	}
	if ctx.Err() != nil {
		return nil, -1, 0, 0, 0
	}
	if (len(visible) == 0 || len(visible[0]) == 0) && len(tail) == 0 && incoming[route.end] == 0 && env.directConveyorPort(route) {
		return []vector{route.end.a}, -1, 0, 0, 0
	}
	fullHeight := env.maximum.z
	limits := []float64{fullHeight}
	if env.densePorts.boundary != nil && (route.from == nil || route.to == nil) && fullHeight > 4 {
		limits = []float64{2, 4, fullHeight}
	}
	required := max(route.transportSource().a.z, route.end.a.z)
	var extra, peak, calls int
	for _, limit := range limits {
		if limit < required {
			continue
		}
		env.maximum.z = limit
		points, tailIndex, extra, peak, calls = env.findDenseTransportPathPrimary(ctx, route, tail, incoming, preferred, visible...)
		env.maximum.z = fullHeight
		expanded, maximum, searches = expanded+extra, max(maximum, peak), searches+calls
		if len(points) > 0 && len(tail) == 0 && ctx.Err() == nil && (limit < fullHeight || env.gradeBoundaryRetry()) && env.directCapacityCrossed(route.transportSource().a, points) {
			if env.gradeBoundaryRetry() {
				// 限坡单线的低层首解若实际穿带，沿用原上界再比较一次全高度接线。额外试装不递归，也不重复中层窗口。
				retry := context.WithValue(ctx, gradeBoundaryRetryKey{}, true)
				points, tailIndex, extra, peak, calls = env.findDenseTransportPathPrimary(retry, route, tail, incoming, preferred, points)
				expanded, maximum, searches = expanded+extra, max(maximum, peak), searches+calls
				return
			}
			// 地面窗口能连通，但接头穿过已铺带。把原可行链作为上界，在下一档原有高度中同时比较绕开方案。
			visible = [][]vector{points}
			continue
		}
		if len(points) > 0 || ctx.Err() != nil {
			return
		}
	}
	points, tailIndex, extra, peak, calls = env.findDenseTransportPathSide(ctx, route, tail, incoming, preferred)
	expanded, maximum, searches = expanded+extra, max(maximum, peak), searches+calls
	if len(points) == 0 && ctx.Err() == nil && len(tail) > 0 {
		points, tailIndex, extra, peak, calls = env.findDenseTransportSideMerge(ctx, route, tail, incoming, preferred)
		expanded, maximum, searches = expanded+extra, max(maximum, peak), searches+calls
	}
	if len(points) == 0 && ctx.Err() == nil {
		points, tailIndex, extra, peak, calls = env.findDenseLocalTransportPath(ctx, route, tail, incoming, preferred)
		expanded, maximum, searches = expanded+extra, max(maximum, peak), searches+calls
	}
	return
}

// findDenseTransportPathSide 职责：在旧候选原顺序之后尝试有限侧移，并复用原完整路线终检。
// 使用：原全高度循环未找到任何路线之后；边界：已有目标或源候选不重排，不在没有新增候选时重复搜索，相同出口的不同侧移前缀保留各自身份。
func (env *transportEnvironment) findDenseTransportPathSide(ctx context.Context, route *transportRoute, tail []*placed, incoming map[*placed]int, preferred vector) (points []vector, tailIndex, expanded, maximum, searches int) {
	tailIndex = -1
	source, target := route.transportSource(), route.end
	sourceSide := env.denseSidePortals(source, source, target, preferred, true, false)
	var targets, extraTargets []denseRoutePortal
	if len(tail) == 0 {
		fallback := vector{x: -1}
		if route.to != nil {
			fallback = denseRotateVector(fallback, route.to.quarterTurns)
		}
		fixed := route.to == nil && route.edge.FlowKind == "leftover" && route.boundary == route.end
		extraTargets = env.denseSidePortals(target, source, target, fallback, false, fixed)
		if len(extraTargets) > 0 || len(sourceSide) > 0 {
			targets = env.densePortals(target, source, target, fallback, false, fixed)
			targets = append(targets, extraTargets...)
		}
	}
	if len(sourceSide) == 0 && len(extraTargets) == 0 {
		return
	}
	tried := map[vector]bool{}
	triedSide := map[int]bool{}
	initial := min(float64(transportMaxHeight), max(0, math.Ceil(source.a.z)))
	for height := initial; height <= transportMaxHeight; height++ {
		prefixes := []denseRoutePortal{}
		if len(extraTargets) > 0 {
			prefixes = env.densePortals(source, source, target, preferred, true, false, height)
		}
		originalCount := len(prefixes)
		sideIndices := []int{}
		for i, p := range sourceSide {
			if p.height <= height && !triedSide[i] {
				prefixes = append(prefixes, p)
				sideIndices = append(sideIndices, i)
			}
		}
		var best []vector
		bestIndex, bestLength, bestCost := -1, math.MaxInt, math.Inf(1)
		for i, prefix := range prefixes {
			if ctx.Err() != nil {
				return nil, -1, expanded, maximum, searches
			}
			start := prefix.points[len(prefix.points)-1]
			if i < originalCount {
				if tried[start] {
					continue
				}
				tried[start] = true
			} else {
				triedSide[sideIndices[i-originalCount]] = true
			}
			if env.densePrefixDominated(prefix.points, tail, env.transportPathCost(prefix.points), bestCost) {
				continue
			}
			full, selected, cost, length, steps, peak, calls := env.findDenseTransportPrefixPath(ctx, route, tail, incoming, prefix, targets, bestCost)
			expanded, maximum, searches = expanded+steps, max(maximum, peak), searches+calls
			if len(full) > 0 && (cost < bestCost || cost == bestCost && length < bestLength) {
				best, bestIndex, bestCost, bestLength = full, selected, cost, length
			}
		}
		if ctx.Err() != nil {
			return nil, -1, expanded, maximum, searches
		}
		if len(best) > 0 {
			return best[1:], bestIndex, expanded, maximum, searches
		}
	}
	return
}

// directCapacityCrossed 职责：判断整排单元的已选线路是否有需要进一步比较的穿越。
// 使用：仅在限高首试尚可继续扩大时，从真实源头逐段检查。边界：不同高度的近接和共同端点不触发重试。
func (env *transportEnvironment) directCapacityCrossed(source vector, points []vector) bool {
	if env.densePorts == nil || env.densePorts.boundary == nil || (!env.densePorts.boundary.capacityGrid && !env.densePorts.boundary.gradeCrossing) {
		return false
	}
	index := env.densePorts.crossings
	if index == nil {
		return false
	}
	for _, p := range points {
		if index.segment(source, p) >= conveyorCrossCost {
			return true
		}
		source = p
	}
	return false
}

// gradeBoundaryRetryKey 职责：标记限坡普通候选的穿带重试。使用：只在本次端点前缀搜索中恢复未放大的启发值。
// 边界：沿用原取消信号与搜索预算，后续接线读取的仍是父上下文。
type gradeBoundaryRetryKey struct{}

// gradeBoundaryRetry 职责：判断能否进行仅一次的跨层复核。使用：已有低层解的接驳或其启发式选择。
// 边界：整排候选仍按分级窗口比较，不在侧接、汇流或未限坡状态扩大搜索。
func (env *transportEnvironment) gradeBoundaryRetry() bool {
	return env.disableVerticalBelts && env.densePorts != nil && env.densePorts.boundary != nil && env.densePorts.boundary.gradeCrossing
}
