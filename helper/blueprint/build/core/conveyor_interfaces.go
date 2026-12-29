package build

// 文件职责：把真实供料带、前缀、整数主路、后缀及合流下游连成同一条有向评价链。
// 使用：标准与密铺布线共用；边界：仅读取现有实体和本轮候选，不创建节点、不移动接口、不改变既有带的流向。

import (
	"context"
	"math"
	"slices"
)

// conveyorIntent 职责：绑定一次主路搜索两端的有向条件。使用：入口在第一步前已知，出口在目标处依实际来向核价；边界：复用尾链只有获选的真实索引有效。
type conveyorIntent struct {
	// ceiling 是同一高度、同一目标已通过整链检查后扣除当前前缀的严格上界。零值不限制，合流不用它，加权搜索按权重同步换算。
	ceiling float64
	// prefix 和 barrier 是本轮新链固定的首段及私有绕行末段。整数边只能与相邻接头相接。
	prefix, barrier []vector
	occupancy       *conveyorOccupancy
	before, entry   conveyorBearing
	after           []vector
	suffixes        [][]vector
	tail            []*placed
	indices         []int
	marginal        bool
}

// conveyorNeighbour 职责：读取端口实际的唯一相邻设备。使用：统一直连、可见接驳和主路的方向来源；边界：多上游没有唯一切向，非带口设备不算延长段。
func (env *transportEnvironment) conveyorNeighbour(p *placed, upstream bool) *placed {
	next := p.output
	if upstream {
		next = p.input
		if env.densePorts != nil {
			prev := env.densePorts.previous[p]
			if len(prev) > 1 {
				return nil
			}
			if len(prev) == 1 {
				next = prev[0]
			}
		}
	}
	if next == nil || !(surfaceIsBelt(next.record.ItemID) || denseNativeBeltPort(next.record.ItemID)) {
		return nil
	}
	return next
}

// conveyorPortChain 职责：沿真实连接读取会影响接驳的相邻带段。使用：入口回看、出口前看；边界：多上游不猜测来向，超出动作记忆距离后旧历史不再影响接头，遇环立即停止。
func (env *transportEnvironment) conveyorPortChain(root *placed, upstream bool, points []vector) []vector {
	if root == nil {
		return points
	}
	points = append(points, root.a)
	span := 0.
	for p := root; span < conveyorFallMemory-conveyorMotionEpsilon; {
		next := env.conveyorNeighbour(p, upstream)
		if next == nil || slices.Contains(points, next.a) {
			break
		}
		points = append(points, next.a)
		span += math.Hypot(next.a.x-p.a.x, next.a.y-p.a.y)
		p = next
	}
	return points
}

// follow 职责：按带链实际顺序推进当前来向；使用：前后缀及完整路线共用；边界：首点是当前所在位置，不重复计费。
func (s *conveyorBearing) follow(points []vector) int {
	total := 0
	for i := 1; i < len(points); i++ {
		total += s.advance(points[i-1], points[i], nil)
	}
	return total
}

// wideConveyorGrid 职责：判断当前求路平面是否已经达到大图尺度。使用：同一有界引导和状态策略。边界：按占位网格规模，不从配方或成品编号猜测。
func (env *transportEnvironment) wideConveyorGrid() bool {
	return (env.maximum.x-env.minimum.x+1)*(env.maximum.y-env.minimum.y+1) >= 16384
}

// usesConveyorDirections 职责：判断是否保留同格多来向。使用：候选规划与实物前后缀计价。边界：大图的普通备选保留单标签搜索，显式定向规划始终按多状态展开。
func (env *transportEnvironment) usesConveyorDirections(ctx context.Context) bool {
	return env.densePorts != nil && (!env.wideConveyorGrid() || env.disableVerticalBelts && env.heavyConveyorGrid()) || conveyorPlanning(ctx)
}

// planConveyor 职责：用源端相邻带和真实前缀生成主路入口状态。使用：每个前缀独立调用；边界：未启用有向规划时完全保留原搜索语义。
func (env *transportEnvironment) planConveyor(ctx context.Context, source, target *placed, prefix []vector) *conveyorIntent {
	if !env.usesConveyorDirections(ctx) {
		return nil
	}
	return env.conveyorEndpoints(source, target, prefix)
}

// conveyorEndpoints 职责：从实物连接构造起终条件。使用：网格和直达走廊使用相同入口；边界：调用方已确定采用有向规划。
func (env *transportEnvironment) conveyorEndpoints(source, target *placed, prefix []vector) *conveyorIntent {
	var prior [8]vector
	before := env.conveyorPortChain(source, true, prior[:0])
	intent := &conveyorIntent{prefix: prefix, after: env.conveyorPortChain(target, false, nil), marginal: env.marginalBelts}
	if env.densePorts != nil {
		intent.occupancy = env.densePorts.crossings
	}
	for i := len(before) - 1; i > 0; i-- {
		intent.before.advance(before[i], before[i-1], nil)
	}
	intent.entry = intent.before
	intent.entry.follow(prefix)
	return intent
}

// planConveyorStart 职责：衔接普通整数主路的起点。使用：源端与首个新节点可能同点；边界：没有上游实体时不推测方向。
func (env *transportEnvironment) planConveyorStart(ctx context.Context, source, target *placed, start vector) *conveyorIntent {
	if source == nil {
		return env.planConveyor(ctx, source, target, nil)
	}
	return env.planConveyor(ctx, source, target, []vector{source.a, start})
}

// downstream 职责：计算到达合流点或真实接口后的有向增量。使用：复用段不重复收取其内部动作，仅比较接头改变的部分；边界：全程计价策略仍计完整尾链，顺坡衔接不产生负边。
func (intent *conveyorIntent) downstream(state conveyorBearing, anchor int) int {
	total := 0
	var existing conveyorBearing
	if anchor >= 0 {
		for i := anchor + 1; i < len(intent.tail); i++ {
			a, b := intent.tail[i-1].a, intent.tail[i].a
			total += state.advance(a, b, nil)
			if intent.marginal {
				total -= existing.advance(a, b, nil)
				if existing == state {
					return max(0, total)
				}
			}
		}
	}
	// 接口外侧的既有段只计算受接头来向影响的差额。
	delta := state.follow(intent.after) - existing.follow(intent.after)
	if intent.marginal {
		return max(0, total+delta)
	}
	return total + max(0, delta)
}

// arrival 职责：用主路实际来向评价一个候选后缀。使用：同坐标的不同接驳在此独立比较；边界：普通相邻终点补真实最后一步，合流终点沿旧尾链核价。
func (intent *conveyorIntent) arrival(state conveyorBearing, point vector, index int) float64 {
	extra, anchor := 0, -1
	conflicts := 0.
	switch {
	case len(intent.tail) > 0:
		anchor = intent.indices[index]
	case len(intent.suffixes) > 0:
		extra = state.follow(intent.suffixes[index])
		conflicts = intent.occupancy.cost(intent.suffixes[index])
	case len(intent.after) > 0:
		extra = state.advance(point, intent.after[0], nil)
		if intent.occupancy != nil && point != intent.after[0] {
			conflicts = intent.occupancy.segment(point, intent.after[0])
		}
	}
	return float64(extra+intent.downstream(state, anchor))/8 + conflicts
}

// complete 职责：按实际落地的入口、整条新链和有效锚点评价动作。使用：前缀择优及合法重合合流重算；边界：不复用被裁去的搜索后缀分数。
func (intent *conveyorIntent) complete(points []vector, anchor int) float64 {
	if intent == nil {
		return 0
	}
	state := intent.before
	total := state.follow(points)
	return float64(total+intent.downstream(state, anchor))/8 + intent.occupancy.cost(points)
}

// compareConveyorPaths 职责：识别仍值得与网格路线比较的可见走廊。使用：同层单调直连优先；边界：平面折返、紧弯、额外升降和连续带穿叉均保留本次可行解继续比较。
func (env *transportEnvironment) compareConveyorPaths(source, target *placed, points []vector) bool {
	occupancy := env.densePorts.crossings
	if occupancy != nil && (occupancy.segment(source.a, points[0]) > 0 || occupancy.cost(points) > 0) {
		return true
	}
	if !env.densePorts.planned {
		// 只把有可能在接入时出现回头或共线倒走的快速结果，交给后续搜索比较。未形成平面位移的升降不会抹除方向。
		intent := env.conveyorEndpoints(source, target, nil)
		state := intent.before
		var m conveyorMotion
		last := source.a
		for _, p := range points {
			state.advance(last, p, &m)
			last = p
		}
		for _, p := range intent.after[1:] {
			state.advance(last, p, &m)
			last = p
		}
		return m.Reversals > 0 || m.NarrowReturns > 0
	}
	if len(points) == 1 {
		return false
	}
	last := source.a
	dx, dy := target.a.x-last.x, target.a.y-last.y
	var motion conveyorMotion
	var state conveyorBearing
	for _, p := range points {
		if p.z != last.z || (p.x-last.x)*dx < -conveyorMotionEpsilon || (p.y-last.y)*dy < -conveyorMotionEpsilon {
			return true
		}
		state.advance(last, p, &motion)
		last = p
	}
	return motion.TightTurns > 0 || motion.Reversals > 0
}
