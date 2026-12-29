package build

// 文件职责：在缓坡寻路开始前保护可直连的外供短接头，接近同料尾链时按真实锚点比较正交接入。
// 使用：仅限启用坡度约束且允许密铺的布线。边界：不改已铺实体，入线仍须通过原净距、坡度和容量检查。

// reserveGradeJoins 职责：为两侧方向确定的独占外供短直连预留接头。
// 使用：端点均落位且尚未提交任何路线时。边界：跳过会改变端头的联产、分流和共用入口，不为其他路线预留整列。
func (env *transportEnvironment) reserveGradeJoins(routes []*transportRoute) map[*transportRoute]int {
	var pending map[*transportRoute]int
	uses := make(map[*placed]int, len(routes))
	for _, route := range routes {
		uses[route.transportSource()]++
		uses[route.end]++
	}
	for _, route := range routes {
		if route.from != nil || route.to == nil || route.priorityInput != nil || route.foundryOverflow || route.trunkContinuation || route.foundryTap {
			continue
		}
		source, target := route.transportSource(), route.end
		if source == nil || target == nil || uses[source] != 1 || uses[target] != 1 {
			continue
		}
		if source.a.z == 0 && env.clearConveyorPair(route) {
			env.reserveTransportSpan(source.a, target.a, source)
			continue
		}
		// 整排端口通常带分数位置。按现有切线先提示待接入的第一格，可选解不足时仍允许穿过。
		if c := env.directCapacityObstacles(); c != nil && target.output != nil && surfaceIsBelt(target.output.record.ItemID) && c.bins != nil {
			d := env.densePorts.outward(target, vector{}, false)
			q := target.a
			q.x += d.x
			q.y += d.y
			if pending == nil {
				pending = make(map[*transportRoute]int)
			}
			pending[route] = len(c.lines)
			c.register(conveyorLine(target.a, q))
		}
	}
	return pending
}

// joinGradeAisle 职责：尝试将源带头正交短接到近邻尾链。
// 使用：原接桩需同高穿线时，额外比较附近半层合流点。边界：只复用唯一的既有实物，按完整带路和尾段计价，不改动任何占位。
func (env *transportEnvironment) joinGradeAisle(route *transportRoute, tail []*placed, incoming map[*placed]int, preferred vector, at int, bestCost float64) ([]vector, int) {
	source := route.transportSource()
	a := source.a
	outward := env.densePorts.outward(source, preferred, true)
	intent := env.conveyorEndpoints(source, route.end, nil)
	intent.tail = tail
	costs := env.retainedTailCosts(tail)
	var best []vector
	selected := -1
	// 既有带节不属于自由端口，常规候选会因占位而略过。沿已铺尾链回看与重合改接相同的范围。
	for j := at - 1; j >= max(0, at-1-mergeApproachSkip); j-- {
		node := tail[j]
		end := node.a
		if end.z > env.routeHeightLimit(end, source, route.end) {
			break
		}
		if node == source || incoming[node] >= 3 || end.z != a.z || !env.routeGridPoint(end) || a.x == end.x || a.y == end.y {
			continue
		}
		// 直接侧接或先顺着真实切向外伸半格。两个方向只枚举正交角点，不在合流处增加斜接头。
		for _, prefix := range [...]vector{a, {a.x + .5*outward.x, a.y + .5*outward.y, a.z}} {
			if prefix.x < env.minimum.x || prefix.x > env.maximum.x || prefix.y < env.minimum.y || prefix.y > env.maximum.y {
				continue
			}
			for _, corner := range [...]vector{{prefix.x, end.y, a.z}, {end.x, prefix.y, a.z}} {
				if prefix == corner || end == corner || (corner.x-prefix.x)*outward.x+(corner.y-prefix.y)*outward.y < -conveyorMotionEpsilon {
					continue
				}
				if j > 0 && env.sameMergeSide(tail[j-1].a, corner, end) || node.output != nil && env.sameMergeSide(node.output.a, corner, end) {
					continue
				}
				full := []vector{a, corner, end}
				if prefix != a {
					full = []vector{a, prefix, corner, end}
				}
				if env.densePorts.crossings.cost(full) >= conveyorCrossCost || !conveyorSimplePath(full) {
					continue
				}
				cost := env.transportPathCost(full) + intent.complete(full, j) + costs[j]
				if cost < bestCost && env.denseLongBeltCandidateClear(full, source, node) {
					best, bestCost, selected = full, cost, j
				}
			}
		}
	}
	return best, selected
}
