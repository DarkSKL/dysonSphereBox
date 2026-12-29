package build

// 文件职责：核验受限带接驳与主路之间的实际平面来向。
// 使用：只比较源端最后一段与主路第一步，以及主路最后一步与目标首段。
// 边界：不影响未开启坡度限制的请求；目标独立裁决，不屏蔽同位置的其它通道。

// gradeJoinReturns 职责：检查正交带在接头上是否沿原轴立刻反走。
// 使用：传入已确定顺序的三个相邻点；边界：高度改变不能掩盖反走，普通拐角和连续缓坡保留。
func gradeJoinReturns(a, b, c vector) bool {
	// 分数端口及球面经线存在很小的横移，两个方向在同一轴的容差内也属于折返。
	ax, ay := a.x-b.x, a.y-b.y
	cx, cy := c.x-b.x, c.y-b.y
	dot := ax*cx + ay*cy
	cross := ax*cy - ay*cx
	return dot > 0 && cross*cross <= conveyorAxisTolerance*conveyorAxisTolerance*dot*dot
}

// gradeStartReturns 职责：读取已知首段接头的真实来向；使用：主路首步展开时。
// 边界：未给出实体前驱、端口与搜索起点不一致时不推断来向。
func (intent *conveyorIntent) gradeStartReturns(start, next vector) bool {
	n := len(intent.prefix)
	return n > 1 && intent.prefix[n-1] == start && gradeJoinReturns(intent.prefix[n-2], start, next)
}

// gradeExitReturns 职责：检查一个目标接头是否沿原路立即折返。
// 使用：区分同格多路与起终点本已连通的情况。边界：合流仍按尾链身份独立审批。
func (intent *conveyorIntent) gradeExitReturns(current *transportPathNode, index int) bool {
	if index < 0 || index >= len(intent.suffixes) || len(intent.tail) > 0 {
		return false
	}
	suffix := intent.suffixes[index]
	if len(suffix) < 2 || suffix[0] != current.point {
		return false
	}
	if current.parent == nil {
		return intent.gradeStartReturns(current.point, suffix[1])
	}
	return gradeJoinReturns(current.parent.point, current.point, suffix[1])
}

// gradeDockNeighbours 职责：从实际链上取得周期接线两端已有的相邻实体。
// 使用：只有搜索起终点就是实体端头时才提供约束。边界：多入口没有唯一切向，不能由预设朝向推断。
func (env *transportEnvironment) gradeDockNeighbours(start, end vector, source, target *placed) (before, after *placed) {
	if env.disableVerticalBelts {
		if source != nil && source.a == start {
			before = env.conveyorNeighbour(source, true)
		}
		if target != nil && target.a == end {
			after = env.conveyorNeighbour(target, false)
		}
	}
	return
}

// gradeDockReturns 职责：检查坡道与前后真实带节、路径内部是否在水平面上立即反走。
// 使用：短接或压缩后复验。边界：不把合规正交转向或同向连续坡段算作反走。
func (env *transportEnvironment) gradeDockReturns(path []vector, source, target *placed) bool {
	if !env.disableVerticalBelts || len(path) < 2 {
		return false
	}
	n := len(path)
	before, after := env.gradeDockNeighbours(path[0], path[n-1], source, target)
	if before != nil && gradeJoinReturns(before.a, path[0], path[1]) || after != nil && gradeJoinReturns(path[n-2], path[n-1], after.a) {
		return true
	}
	for i := 2; i < n; i++ {
		if gradeJoinReturns(path[i-2], path[i-1], path[i]) {
			return true
		}
	}
	return false
}
