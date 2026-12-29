package build

// 文件职责：在两个真实带口之间按各自的可行切向生成连续走线。
// 使用：与整数走廊共享方向和连续带段代价；边界：这里只列几何候选，所有分段仍由原有占位、自距和实体检测审查。

// conveyorSegmentClear 职责：判定一条新边能否从已选折线旁通过。使用：连续前缀、末段及整数边共用；边界：相邻共同端点合法，正长度重叠和真实同高相交禁止。
func conveyorSegmentClear(trace []vector, from, to vector) bool {
	for i := 1; i < len(trace); i++ {
		a, b := trace[i-1], trace[i]
		if a == b || max(a.x, b.x)+conveyorMotionEpsilon < min(from.x, to.x) || max(from.x, to.x)+conveyorMotionEpsilon < min(a.x, b.x) ||
			max(a.y, b.y)+conveyorMotionEpsilon < min(from.y, to.y) || max(from.y, to.y)+conveyorMotionEpsilon < min(a.y, b.y) ||
			max(a.z, b.z)+conveyorMotionEpsilon < min(from.z, to.z) || max(from.z, to.z)+conveyorMotionEpsilon < min(a.z, b.z) {
			continue
		}
		if conveyorConflict(conveyorLine(a, b), conveyorLine(from, to)) != 0 {
			return false
		}
	}
	return true
}

// crossesPort 职责：正向展开和逆向探测共用本次已落定的带段限制。
// 使用：按前进方向检查候选边，只有后缀私有重试才将末端视为屏障。边界：换接头后必须重新判断，不能带入其他路线。
func (intent *conveyorIntent) crossesPort(from, to vector) bool {
	return intent != nil && (len(intent.prefix) > 1 && !conveyorSegmentClear(intent.prefix, from, to) || len(intent.barrier) > 1 && !conveyorSegmentClear(intent.barrier, from, to))
}

// conveyorJoinClear 职责：在寻路前剔除无论如何拼接都会自身相交的首末接头。使用：逐个比较终点后缀；边界：只对已确定的物理段作判定。
func conveyorJoinClear(prefix, suffix []vector) bool {
	for i := 1; i < len(suffix); i++ {
		if !conveyorSegmentClear(prefix, suffix[i-1], suffix[i]) {
			return false
		}
	}
	return true
}

// conveyorSimplePath 职责：提交前核对端部和内部所有真实带段。使用：可见走廊、分数接驳、主路均执行同一验证；边界：不同高度的投影相交通行，节点最小距离由原有世界坐标索引另行核验。
func conveyorSimplePath(points []vector) bool {
	// 很长的路线按空间桶复核，避免对每一对远端带段执行平面比较。
	if len(points) > 64 {
		local := conveyorOccupancy{bins: make(map[[3]int]*conveyorJunction, len(points))}
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			if local.segment(a, b) > 0 {
				return false
			}
			local.register(conveyorLine(a, b))
		}
		return true
	}
	for i := 2; i < len(points); i++ {
		if !conveyorSegmentClear(points[:i], points[i-1], points[i]) {
			return false
		}
	}
	return true
}

// directConveyorPort 职责：识别两个相邻同轴带头间无需新节点的短直连。使用：按两侧实物切向分别限制偏转不超过 45 度；边界：不把猜测方向当作固定头，方向未知、跨高、合流或保留地面引出时仍走常规求路。
func (env *transportEnvironment) directConveyorPort(route *transportRoute) bool {
	return env.densePorts != nil && env.densePorts.planned && env.clearConveyorPair(route)
}

// clearConveyorPair 职责：核对相邻两端是否存在方向、净距及占位均合法的一段直连。
// 使用：短接候选和受限坡度模式的独占外供口预留共用。边界：只作几何判断，不改变原有策略的直连权限。
func (env *transportEnvironment) clearConveyorPair(route *transportRoute) bool {
	index := env.densePorts
	source, target := route.transportSource(), route.end
	if source == nil || target == nil || source.output != nil || target.input != nil || len(index.previous[target]) != 0 ||
		source.a.z != target.a.z || source.a.z < env.minimum.z || source.a.z > env.maximum.z ||
		route.to == nil && route.edge.FlowKind == "leftover" && route.boundary == target {
		return false
	}
	dx, dy := target.a.x-source.a.x, target.a.y-source.a.y
	delta := index.world(source.a).Sub(index.world(target.a))
	if (dx == 0) == (dy == 0) || !denseSpanLengthAllowed(delta.Dot(delta)) {
		return false
	}
	from, into, known := env.conveyorPortAxes(source, target)
	if !known || !conveyorForwardCone(from, vector{x: dx, y: dy}) || !conveyorForwardCone(into, vector{x: -dx, y: -dy}) {
		return false
	}
	if !env.densePathClear([]vector{source.a, target.a}, source, target) {
		return false
	}
	return index.crossings == nil || index.crossings.segment(source.a, target.a) == 0
}

// conveyorPortAxes 职责：恢复两端从已有轨道向外延伸的水平切向。使用：只在端口双方都有实际物理延伸时开放短接；边界：朝向未知、重合点和纯竖直段保留原接驳。
func (env *transportEnvironment) conveyorPortAxes(source, target *placed) (from, into vector, known bool) {
	before := env.conveyorNeighbour(source, true)
	after := env.conveyorNeighbour(target, false)
	if before == nil || after == nil {
		return
	}
	from = vector{x: source.a.x - before.a.x, y: source.a.y - before.a.y}
	into = vector{x: target.a.x - after.a.x, y: target.a.y - after.a.y}
	return from, into, conveyorHeading(from.x, from.y) != 0 && conveyorHeading(into.x, into.y) != 0
}

// conveyorForwardCone 职责：用两端真切向限制接驳偏转。使用：正向半平面内叉积绝对值不超过点积等价于夹角不超过 45 度；边界：未知朝向和竖直带不冒充固定方向。
func conveyorForwardCone(axis, delta vector) bool {
	area := axis.x*delta.y - axis.y*delta.x
	dot := axis.x*delta.x + axis.y*delta.y
	return dot > conveyorMotionEpsilon && area >= -dot-conveyorMotionEpsilon && area <= dot+conveyorMotionEpsilon
}

// freeConveyorEnd 职责：区分没有延伸带的内部取放点与已有物理切向的带端。使用：仅供机排之间的接驳试排；边界：多前驱、设备口和已接出的带均保留既有方向。
func (env *transportEnvironment) freeConveyorEnd(p *placed) bool {
	return p != nil && surfaceIsBelt(p.record.ItemID) && p.input == nil && p.output == nil && len(env.densePorts.previous[p]) == 0
}
