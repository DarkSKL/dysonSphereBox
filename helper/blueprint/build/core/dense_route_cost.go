package build

// 文件职责：把密铺源端前缀、整数主路和真实目标后缀放在同一成本下比较。
// 使用：最低可行高度层中的端口选择；边界：不移动既有尾链，不提交占位，所有临时屏蔽在返回或取消时恢复。

import (
	"context"
	"math"
)

// findDenseTransportPrefixPath 职责：按当前搜索权重与预算比较完整合法目标；使用：密铺前缀比较；边界：合流只返回至锚点的新链，代价包含完整旧尾链，每次搜索仍受固定展开上限约束，不宣称整厂全局最优。
func (env *transportEnvironment) findDenseTransportPrefixPath(ctx context.Context, route *transportRoute, tail []*placed, incoming map[*placed]int, prefix denseRoutePortal, portals []denseRoutePortal, bestCost float64) (full []vector, tailIndex int, cost float64, length, expanded, maximum, searches int) {
	tailIndex, cost = -1, math.Inf(1)
	source, target := route.transportSource(), route.end
	start := prefix.points[len(prefix.points)-1]
	intent := env.planConveyor(ctx, source, target, prefix.points)
	if intent != nil && !conveyorSimplePath(prefix.points) {
		return
	}
	if intent != nil && len(tail) == 0 && !math.IsInf(bestCost, 1) {
		// 同层已有实物接驳可用时，只要新链仍有能力达到同价就保留。合流可能提前裁至重合锚点，不使用此上界。
		entry := intent.before
		paid := env.transportPathCost(prefix.points) + float64(entry.follow(prefix.points))/8 + intent.occupancy.cost(prefix.points)
		intent.ceiling = bestCost - paid + 1e-8*(1+bestCost+paid)
		if intent.ceiling < 0 {
			return
		}
	}
	added := map[vector]bool{}
	for _, point := range prefix.points[1 : len(prefix.points)-1] {
		cells := map[vector]bool{}
		env.densePorts.blockNode(cells, point)
		for cell := range cells {
			if cell != start && !env.blocked[cell] {
				env.setTransportCellBlocked(cell, true)
				added[cell] = true
			}
		}
	}
	defer func() {
		for point := range added {
			env.removeTransportCellBlock(point)
		}
	}()
	limit := len(portals)
	if len(tail) > 0 {
		limit = len(tail)
	}
	work := &env.densePorts.portals
	goals, suffixes, indices := work.destinations.reset(limit)
	if len(tail) > 0 {
		// 从后向前一次累加真实有向旧尾链，避免把分数节点截断或按最近锚点零成本比较。
		costs := env.retainedTailCosts(tail)
		first := 0
		for i, node := range tail {
			if node.a.z > env.routeHeightLimit(node.a, source, target) {
				first = i + 1
			}
		}
		for i := first; i < len(tail); i++ {
			node := tail[i]
			if !env.routeGridPoint(node.a) || incoming[node] >= 3 {
				continue
			}
			goals = append(goals, transportDestination{point: node.a, cost: costs[i], length: len(tail) - i - 1, reused: node})
			suffixes, indices = append(suffixes, nil), append(indices, i)
		}
	} else {
		// 后缀只供本次代价比较与绕行，实际获选路径以独立点列返回。
		total := 0
		for _, p := range portals {
			total += len(p.points)
		}
		if cap(work.reversed) < total {
			work.reversed = make([]vector, total)
		}
		remaining := work.reversed[:total]
		for _, portal := range portals {
			n := len(portal.points)
			suffix := remaining[:n:n]
			remaining = remaining[n:]
			for i, point := range portal.points {
				suffix[len(suffix)-1-i] = point
			}
			if intent != nil && (!conveyorSimplePath(suffix) || !conveyorJoinClear(prefix.points, suffix)) {
				continue
			}
			goals = append(goals, transportDestination{point: suffix[0], cost: env.transportPathCost(suffix), length: len(suffix) - 1})
			suffixes, indices = append(suffixes, suffix), append(indices, -1)
		}
	}
	// 先完整保留原四次搜索及成功结果；只有全部失败，才对实际被拒的后缀执行有限私有绕行。
	rejected := []denseRouteRejectedSuffix{}
	// 大型整排单元在单标签搜索中也保留端头几何，首末端可见性与多标签搜索共用真实接头。
	ports := intent
	if intent == nil && env.directCapacityObstacles() != nil && len(tail) == 0 {
		ports = env.conveyorEndpoints(source, target, prefix.points)
	}
	for attempts := 0; attempts < 4 && len(goals) > 0; attempts++ {
		if ports != nil {
			ports.tail, ports.indices, ports.suffixes = tail, indices, suffixes
		}
		path, selected, steps, peak, calls := env.findDenseNativeDestinationPath(ctx, start, goals, source, target, ports)
		expanded, maximum, searches = expanded+steps, max(maximum, peak), searches+calls
		if ctx.Err() != nil {
			return
		}
		if len(path) == 0 {
			break
		}
		size := len(prefix.points) - 1 + len(path) + max(0, len(suffixes[selected])-1)
		candidate := make([]vector, 0, size)
		candidate = append(candidate, prefix.points[:len(prefix.points)-1]...)
		candidate = append(candidate, path...)
		endpoint := target
		if indices[selected] >= 0 {
			endpoint = tail[indices[selected]]
		} else {
			candidate = append(candidate, suffixes[selected][1:]...)
		}
		mergeIndex := indices[selected]
		if mergeIndex > 0 {
			trimmed, j, ok := env.shortenOverlappingMerge(ctx, source, candidate[1:], tail, mergeIndex, incoming)
			if !ok {
				goals = append(goals[:selected], goals[selected+1:]...)
				suffixes = append(suffixes[:selected], suffixes[selected+1:]...)
				indices = append(indices[:selected], indices[selected+1:]...)
				continue
			}
			if j != mergeIndex {
				candidate = append([]vector{source.a}, trimmed...)
				mergeIndex = j
				endpoint = tail[j]
			}
		}
		if env.densePathClear(candidate, source, endpoint) {
			if mergeIndex < 0 && len(path) > 2 && len(suffixes[selected]) > 2 {
				candidate = env.denseJoinInsideLastStep(candidate, len(candidate)-len(suffixes[selected]), source, endpoint)
			}
			full, tailIndex = candidate, mergeIndex
			cost, length = env.transportPathCost(candidate)+intent.complete(candidate, mergeIndex), len(candidate)
			if tailIndex >= 0 {
				cost, length = cost+goals[selected].cost, length+goals[selected].length
				for j := tailIndex; !env.marginalBelts && j < indices[selected]; j++ {
					cost += env.transportPathCost([]vector{tail[j].a, tail[j+1].a})
					length++
				}
			}
			return
		}
		if indices[selected] < 0 && len(suffixes[selected]) > 2 {
			rejected = append(rejected, denseRouteRejectedSuffix{goal: goals[selected], points: suffixes[selected]})
		}
		goals = append(goals[:selected], goals[selected+1:]...)
		suffixes = append(suffixes[:selected], suffixes[selected+1:]...)
		indices = append(indices[:selected], indices[selected+1:]...)
	}
	for _, suffix := range rejected {
		if ctx.Err() != nil {
			return
		}
		candidate, steps, peak, calls := env.findDenseRouteSuffixDetour(ctx, route, prefix, suffix, intent)
		expanded, maximum, searches = expanded+steps, max(maximum, peak), searches+calls
		if ctx.Err() != nil {
			return
		}
		if len(candidate) > 0 {
			full, cost, length = candidate, env.transportPathCost(candidate)+intent.complete(candidate, -1), len(candidate)
			return
		}
	}
	return
}
