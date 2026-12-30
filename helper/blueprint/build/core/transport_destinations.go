package build

// 文件职责：在一次有界搜索中比较消费端所有合法邻格，避免重复展开同一片三维空间。
// 使用：普通邻格及密铺完整接驳选择；边界：显式计入调用方提供的真实后缀，不改变端口权限或固定展开预算。

import (
	"context"
	"math"
)

// transportNeighborOffsets 职责：统一整数主路的六个有向邻格；使用：目标入边预检与A*展开；边界：顺序沿用原搜索，不能用于分数端口内部插值。
var transportNeighborOffsets = [...]vector{{-1, 0, 0}, {0, 1, 0}, {1, 0, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}

// transportDestination 职责：把整数接驳点与其真实后缀代价绑定；使用：完整端口及合流路线比较；边界：length只计接驳点之后的节点，reused只允许在目标处复用已有带。
type transportDestination struct {
	// point 职责：指定整数接驳点；使用：主路搜索目标；边界：不替代真实端口。
	point vector
	// cost 职责：保存接驳点到真实端口的后缀成本；使用：完整路线比较；边界：必须有限且非负。
	cost float64
	// length 职责：保存接驳点之后的真实节点数；使用：同成本择短；边界：不重复计接驳点。
	length int
	// reused 职责：许可目标处复用指定已有带；使用：合流锚点；边界：不能经此穿行其它目标。
	reused *placed
}

// findTransportDestinationPath 职责：保留普通消费端邻格选择语义；使用：既有未合流入口；边界：不含最终端口末步，目标仍必须空闲，取消不返回部分路线。
func (env *transportEnvironment) findTransportDestinationPath(ctx context.Context, start vector, candidates []vector, source, target *placed) ([]vector, vector, int) {
	intent := env.planConveyorStart(ctx, source, target, start)
	goals := make([]transportDestination, len(candidates))
	for i, candidate := range candidates {
		goals[i].point = candidate
		if intent != nil && target != nil {
			goals[i].cost = env.transportStepCost(candidate, target.a)
		}
	}
	path, selected, steps := env.findTransportDestinationPathWithSuffix(ctx, start, goals, source, target, intent)
	if selected < 0 {
		return nil, vector{}, steps
	}
	return path, candidates[selected], steps
}

// heavyConveyorGrid 职责：识别达到大厂搜索门槛、又要在机排之间传递多工序物料的工厂。
// 使用：单次候选的全厂立体布线。边界：不改变允许的格位、硬约束、单工序专用策略或搜索步数上限。
func (env *transportEnvironment) heavyConveyorGrid() bool {
	return env.densePorts != nil && env.densePorts.largeWorkload
}

// findTransportDestinationPathWithSuffix 职责：在一次有界搜索中比较到真实端口的完整代价和节点数；使用：密铺分数后缀及既有合流尾链；边界：返回原候选索引，重复接驳点按后缀择优，已有带目标不能作为穿行节点。
// 逻辑流：1. 筛选并合并目标 => 2. 将后缀计入一致下界 => 3. 更新完整路线并继续比较更优下界 => 4. 回溯获选接驳路径，取消时丢弃结果。
func (env *transportEnvironment) findTransportDestinationPathWithSuffix(ctx context.Context, start vector, candidates []transportDestination, source, target *placed, planning ...*conveyorIntent) ([]vector, int, int) {
	weight := 1.
	// 对照排版也需保留真实来向，小图用轻度引导控制成本。有向规划在非大型网格上按原下界展开。
	if env.densePorts != nil && len(planning) > 0 && planning[0] != nil && !env.densePorts.planned {
		weight = 1.25
	}
	// 工序多时，同一格还要区分来向。大厂和半层坡共用代价引导，特别宽的网格沿用较强引导。
	if env.densePorts != nil && env.wideConveyorGrid() {
		weight = 2
	} else if env.heavyConveyorGrid() || env.disableVerticalBelts {
		weight = 1.8
	}
	if env.gradeBoundaryRetry() && ctx.Value(gradeBoundaryRetryKey{}) == true || env.directCapacityObstacles() != nil && !env.usesConveyorDirections(ctx) {
		// 跨许多机排时连续带的代价比平面距离更重要，保留精确估价以减少同层交叉与重复折返。
		weight = 1
	}
	// 大型密铺工厂必须把方向和坡度都保留在搜索状态内。有预先规划的入口引导时优先靠近目标。
	// 其余机排仍靠近实际带段择路，精确重试保持权重 1。
	if env.heavyConveyorGrid() && env.disableVerticalBelts && !env.densePorts.strictBelts && weight > 1 && env.densePorts.crossings != nil && env.densePorts.crossings.endRamp > 0 {
		weight = 2.5
	}
	return env.findTransportDestinationPathWeighted(ctx, start, candidates, source, target, weight, planning...)
}

// findTransportDestinationPathWeighted 职责：在完整后缀代价下执行精确或有界搜索。
// 使用：权重为 1 时按剩余代价的下界排序，大厂按加权剩余代价优先尝试近端。
// 边界：只交付完整可行的路线。大厂使用的前沿压缩与搜索预算不保证最优，未找到路线仍可继续尝试其它接头与排版。
func (env *transportEnvironment) findTransportDestinationPathWeighted(ctx context.Context, start vector, candidates []transportDestination, source, target *placed, weight float64, planning ...*conveyorIntent) ([]vector, int, int) {
	var intent *conveyorIntent
	if len(planning) > 0 {
		intent = planning[0]
	}
	var ports *conveyorIntent
	var obstacles *conveyorOccupancy
	if env.directCapacityObstacles() != nil && !env.usesConveyorDirections(ctx) {
		obstacles = env.directCapacityObstacles()
		ports, intent = intent, nil
	}
	var states conveyorStates
	heavy := env.heavyConveyorGrid()
	// 大厂在普通升降下仅对未出队的同格前沿保留较低实付价的来向。斜坡连接依赖前一步，必须保留方向。
	// 加权搜索只负责在有界时间内找到可行路线，不能据此证明最优或不可达。
	singleFrontier := heavy && !env.disableVerticalBelts && weight > 1
	guided := env.disableVerticalBelts || heavy
	var alternatives map[vector][]int
	done := ctx.Done()
	env.searchCalls++
	if weight > 1 {
		env.guidedCalls++
	}
	gridStart := env.routeGridPoint(start)
	integerStart := !env.disableVerticalBelts && gridStart
	denseCost := env.densePorts != nil && !env.densePorts.strictBelts
	cellOf := beltCell
	if integerStart {
		cellOf = integerTransportCell
	}
	steps := 0
	defer func() {
		env.totalExpanded += steps
		env.maxExpanded = max(env.maxExpanded, steps)
		recordPerformanceSearch(ctx, steps, false)
	}()
	insideBounds := func(v vector) bool {
		return v.x >= env.minimum.x && v.x <= env.maximum.x && v.y >= env.minimum.y && v.y <= env.maximum.y && v.z+1e-6 >= env.minimum.z && v.z <= env.routeHeightLimit(v, source, target)
	}
	inside := func(v vector) bool {
		return insideBounds(v) && !env.transportCellReserved(beltCell(v), source, target)
	}
	if generationCancelled(done) || !inside(start) {
		return nil, -1, 0
	}
	scratch := &env.destinationScratch
	if len(candidates) > 2048 {
		// 大集合照常完整搜索，临时容量不在后序小路线中长期保留。
		scratch = &transportDestinationScratch{}
	}
	scratch.reset(len(candidates))
	goals, goalSet := scratch.goals[:0], scratch.index
	var approachProofs transportGoalProofs
	if len(candidates) > 1 {
		approachProofs = scratch.proofs
	}
	for i, candidate := range candidates {
		if !inside(candidate.point) || candidate.cost < 0 || math.IsNaN(candidate.cost) || math.IsInf(candidate.cost, 0) || candidate.length < 0 || (env.blocked[beltCell(candidate.point)] || env.blockedLevel(candidate.point)) && (candidate.reused == nil || candidate.reused.a != candidate.point) {
			continue
		}
		old, exists := goalSet[candidate.point]
		if !exists {
			// 一个合法入边仍可能只通向封闭死路；仅以同一有向规则证明短链无解时才排除目标。
			// 接入方向是前驱合法性的一部分。不同后缀独立判断，主路仍需通过整链检查。
			var suffix []vector
			if intent != nil && env.densePorts != nil && env.densePorts.planned && i < len(intent.suffixes) {
				suffix = intent.suffixes[i]
			}
			if env.disableVerticalBelts {
				if !env.gradeHasApproach(ctx, start, candidate.point, source, target, insideBounds, intent, i) {
					continue
				}
			} else if !env.transportGoalHasApproach(ctx, start, candidate.point, source, target, insideBounds, approachProofs, suffix) {
				continue
			}
			goals = append(goals, candidate.point)
		}
		if exists && (intent != nil || ports != nil) {
			// 去重仅用于距离下界。同一整数出口的每条合法后缀都要等真实来向确定后再比较。
			if alternatives == nil {
				alternatives = make(map[vector][]int)
			}
			list := alternatives[candidate.point]
			if len(list) == 0 {
				list = append(list, old)
			}
			alternatives[candidate.point] = append(list, i)
		}
		if !exists || candidate.cost < candidates[old].cost || candidate.cost == candidates[old].cost && candidate.length < candidates[old].length {
			goalSet[candidate.point] = i
		}
	}
	if len(goals) == 0 {
		return nil, -1, 0
	}
	if integerStart && env.reusesClosedDomain(start, goals, source, target) {
		return nil, -1, 0
	}
	goalLow, goalHigh := goals[0], goals[0]
	for _, goal := range goals[1:] {
		goalLow = vector{min(goalLow.x, goal.x), min(goalLow.y, goal.y), min(goalLow.z, goal.z)}
		goalHigh = vector{max(goalHigh.x, goal.x), max(goalHigh.y, goal.y), max(goalHigh.z, goal.z)}
	}
	// 目标通常只占端口周围数格，包络外的展开节点不必反复哈希整组三浮点坐标。
	goalAt := func(point vector) (int, bool) {
		if point.x < goalLow.x || point.x > goalHigh.x || point.y < goalLow.y || point.y > goalHigh.y || point.z < goalLow.z || point.z > goalHigh.z {
			return -1, false
		}
		index, exists := goalSet[point]
		return index, exists
	}
	// 去重后的目标及获选后缀在本次搜索内固定；按原目标顺序预取，避免每个节点重复哈希同一组浮点坐标。
	goalSuffixes := scratch.suffixes[:len(goals)]
	for i, goal := range goals {
		anchor := goalSet[goal]
		goalSuffixes[i] = candidates[anchor]
		landing := func(index int) float64 {
			d := candidates[index].cost
			if heavy && env.disableVerticalBelts && intent != nil && intent.occupancy != nil && len(intent.tail) == 0 && index < len(intent.suffixes) {
				d += intent.occupancy.cost(intent.suffixes[index])
			}
			return d
		}
		goalSuffixes[i].cost = landing(anchor)
		for _, other := range alternatives[goal] {
			goalSuffixes[i].cost = min(goalSuffixes[i].cost, landing(other))
			goalSuffixes[i].length = min(goalSuffixes[i].length, candidates[other].length)
		}
	}
	heuristicGoals := reduceTransportHeuristicGoals(goalSuffixes, env.disableVerticalBelts)
	allowed := func(v vector) bool {
		if !insideBounds(v) {
			return false
		}
		cell := cellOf(v)
		flags := env.transportCellFlags(cell)
		if flags&routeCellReserved != 0 && env.transportCellReserved(cell, source, target) {
			return false
		}
		if flags&routeCellBlocked == 0 && !env.blockedLevel(v) || v == start {
			return true
		}
		goal, exists := goalAt(v)
		return exists && candidates[goal].reused != nil
	}
	env.prepareTransportHeuristic(ctx, goals[0])
	// 相邻目标共用势场；预取目标势能，避免每个三维节点重复查询五次目标。
	field := env.corridorPotential
	var goalPotentials []float64
	var goalHasPotential []bool
	if field != nil && field.version == env.version {
		if cap(scratch.potentials) < len(goals) {
			scratch.potentials = make([]float64, len(goals))
			scratch.visible = make([]bool, len(goals))
		}
		goalPotentials = scratch.potentials[:len(goals)]
		goalHasPotential = scratch.visible[:len(goals)]
		for _, i := range heuristicGoals {
			goal := goals[i]
			goalPotentials[i], goalHasPotential[i] = field.distanceAt(goal)
		}
	} else {
		field = nil
	}
	heuristic := func(point vector) (float64, int) {
		cost, length := math.Inf(1), math.MaxInt
		potential, hasPotential := 0., false
		if field != nil {
			potential, hasPotential = field.distanceAt(point)
		}
		for _, i := range heuristicGoals {
			goal := goals[i]
			suffix := goalSuffixes[i]
			horizontal := math.Abs(point.x-goal.x) + math.Abs(point.y-goal.y)
			vertical := math.Abs(point.z - goal.z)
			length = min(length, int(math.Ceil(env.routeLengthFloor(horizontal, vertical)))+suffix.length)
			if env.disableVerticalBelts {
				horizontal = max(horizontal, 2*vertical)
			}
			elevation := vertical * 1.5
			if denseCost {
				elevation = min(elevation+denseRouteHeightPenalty*horizontal*min(point.z, goal.z), (point.z+goal.z)*1.5)
			}
			if hasPotential && goalHasPotential[i] {
				horizontal = max(horizontal, math.Abs(potential-goalPotentials[i]))
			}
			cost = min(cost, horizontal+elevation+suffix.cost)
		}
		return cost, length
	}
	entry := uint16(0)
	if intent != nil {
		entry = states.register(intent.entry)
	}
	// 坐标下界由同格所有来向共享。只对每个来向单独追加仍必要的转向和起坡成本。
	estimate := func(base float64, point vector, bearing uint16) float64 {
		if intent == nil {
			return base
		}
		return base + conveyorMotionFloor(states.position(bearing).bearing, point, goalLow, goalHigh)
	}
	ceiling := math.Inf(1)
	// 对引导队列，g+w*h 不大于 w*(g+h)。只在加权值超过 w 倍已知实物可行解时剪枝。
	if intent != nil && intent.ceiling > 0 {
		ceiling = weight * intent.ceiling
		// 已有完整路线时再收紧大厂的备选前缀。该阈值只控制加权队列探索，不对未成图候选施加估价上限。
		if heavy && weight > 1 {
			ceiling = min(ceiling, 1.25*intent.ceiling)
		}
	}
	cost, length := heuristic(start)
	initial := estimate(cost, start, entry)
	if weight*initial > ceiling {
		return nil, -1, steps
	}
	arena := &env.searchArena
	arena.used, arena.edgesUsed = 0, 0
	cacheEdges := gridStart && intent != nil && env.densePorts != nil && !singleFrontier
	gradeLabels := env.disableVerticalBelts && weight > 1
	first := arena.add(transportPathNode{point: start, bearing: entry, score: weight * initial, length: 1, lengthEstimate: 1 + length, heuristicCost: cost})
	if cacheEdges {
		first.edges = arena.newDestinationEdges()
		states.addHistory(first, gradeLabels)
	}
	queue := &env.destinationQueue
	queue.nodes = queue.nodes[:0]
	queue.pushDestination(first)

	seen := &env.searchIndex
	env.resetRouteSearch(start)
	_, startSlot := seen.lookup(start)
	seen.store(start, startSlot, first)
	serial := 0
	// 其他前缀已有整条实物解时，只展开真实已付代价与不加权下界尚有机会胜出的坡道。
	actualLimit := math.Inf(1)
	if guided && intent != nil && intent.ceiling > 0 {
		actualLimit = intent.ceiling
	}
	var best *transportPathNode
	bestGoal, bestLength, bestCost := -1, math.MaxInt, math.Inf(1)
	budget := transportSearchLimit
	if heavy && env.disableVerticalBelts && weight > 1 && intent != nil && intent.ceiling > 0 {
		// ceiling 来自同一轮另一条已贯通的路径。只压缩换接头的追加尝试，首次求解仍可使用全部预算。
		budget = min(budget, (1+length)*48+transportReverseTrigger)
	}
	connected := false
	for queue.Len() > 0 && steps < budget {
		if generationCancelled(done) {
			return nil, -1, steps
		}
		// 常见短路沿用原队列。长时间仍未触及任一出口时，合并所有目标做一次有界反向可达性证明。
		if steps == transportReverseTrigger && best == nil && gridStart && env.densePorts != nil {
			// 先按反向分量的同一套格点与边规则，核验目标列高处能否抵达已发现前沿。
			// 一条合法见证足以证明本轮反查不会封闭，不作为可交付路径或最优性依据。
			connected = env.transportReverseWitness(ctx, queue.nodes[0].node.point, goals, source, target, allowed, seen, intent)
			if !connected && env.transportGoalsDisconnected(ctx, goals, source, target, allowed, seen, intent) || generationCancelled(done) {
				return nil, -1, steps
			}
		}
		// 几何目标不是虚拟汇点。权重为一时按剩余队列下界停止，加权时使用同一顺序做有界比较。
		if steps == transportReverseRetry && best == nil && gridStart && env.densePorts != nil && !connected {
			if env.wideTransportGoalsDisconnected(ctx, goals, source, target, allowed, seen, intent) || generationCancelled(done) {
				return nil, -1, steps
			}
		}
		if queue.nodes[0].score > ceiling {
			break
		}
		if best != nil && (queue.nodes[0].score > bestCost || queue.nodes[0].score == bestCost && queue.nodes[0].node.lengthEstimate >= bestLength) {
			break
		}
		current := queue.popDestination()
		current.closed = true
		steps++
		if env.disableVerticalBelts && current.distance+current.heuristicCost > actualLimit {
			continue
		}
		if selected, exists := goalAt(current.point); exists {
			consider := func(index int) {
				if env.disableVerticalBelts && intent != nil && intent.gradeExitReturns(current, index) {
					return
				}
				suffix := candidates[index]
				cost, length := current.distance+suffix.cost, int(current.length)+suffix.length
				if intent != nil {
					cost += intent.arrival(states.position(current.bearing).bearing, current.point, index)
				} else if ports != nil {
					cost += ports.directCapacityArrival(current, index)
				}
				if cost < bestCost || cost == bestCost && length < bestLength {
					best, bestGoal, bestCost, bestLength = current, index, cost, length
				}
			}
			if options := alternatives[current.point]; len(options) > 0 {
				for _, index := range options {
					consider(index)
				}
			} else {
				consider(selected)
			}
			if (env.blocked[cellOf(current.point)] || env.blockedLevel(current.point)) && current.point != start {
				continue
			}
		}
		edges := current.edges
		for direction, delta := range env.conveyorRouteSteps() {
			mask := uint16(1) << direction
			if edges != nil && edges.blocked&mask != 0 {
				continue
			}
			point := vector{current.point.x + delta.x, current.point.y + delta.y, current.point.z + delta.z}
			// 精确分支不会重新打开已关闭节点；先读状态，避免为这些邻格重复查询占位、整段净空和软代价。
			if env.disableVerticalBelts && current.parent == nil && intent != nil && intent.gradeStartReturns(current.point, point) {
				continue
			}
			if current.parent != nil && (intent != nil && current.parent.point == point ||
				env.disableVerticalBelts && current.parent.point.x == point.x && current.parent.point.y == point.y) {
				// 沿同一条边回退会重叠。坡道也不能把刚走过的一格直接折回到上层或下层。
				continue
			}
			head, slot := seen.lookup(point)
			if head == &unavailableTransportPoint || head != nil && head.closed && (singleFrontier || intent == nil && (weight == 1 || env.disableVerticalBelts)) {
				continue
			}
			if head == nil && !allowed(point) {
				// 端口权限、边界和占位在当前搜索中固定。只在有界整数页记格点拒绝，换前缀或高度即由 reset 切换代次。
				if slot >= 0 {
					seen.store(point, slot, &unavailableTransportPoint)
				}
				continue
			}
			old, bearing := head, uint16(0)
			distance, length := 0., current.length+1
			if intent != nil {
				motionDirection := direction
				if env.disableVerticalBelts && direction >= 4 {
					motionDirection += 2
				}
				move := states.move(current.bearing, motionDirection)
				bearing = move.next
				if head != nil && head.bearing == bearing && head.closed && weight == 1 {
					continue
				}
				if edges != nil {
					// 保持原有浮点累加次序。转向及升降历史逐次推进，只共享与来向无关的成本。
					step := edges.step[direction]
					if step == 0 {
						step = env.destinationStepCost(current.point, point, integerStart, denseCost)
						edges.step[direction] = step
						if intent.occupancy != nil {
							if env.disableVerticalBelts {
								edges.conflict[direction] = uint8(intent.occupancy.gradeStep(current.point, point, direction))
							} else {
								edges.conflict[direction] = uint8(intent.occupancy.step(current.point, point, direction, true))
							}
						}
					}
					distance = current.distance + step + float64(move.eighths)/8 + float64(edges.conflict[direction])
				} else {
					distance = current.distance + env.destinationStepCost(current.point, point, integerStart, denseCost) + float64(move.eighths)/8
					if intent.occupancy != nil {
						if gridStart && env.disableVerticalBelts {
							distance += intent.occupancy.gradeStep(current.point, point, direction)
						} else {
							distance += intent.occupancy.step(current.point, point, direction, integerStart)
						}
					}
				}
				if head != nil {
					if guided && distance+head.heuristicCost > actualLimit {
						continue
					}
					var improve bool
					if singleFrontier {
						old = head
						improve = distance < head.distance || distance == head.distance && length < head.length
					} else if gradeLabels {
						old, improve = states.gradeFrontier(head, bearing, distance, length)
						if heavy && old != nil && old.closed {
							continue
						}
					} else {
						old, improve = states.alternative(head, bearing, distance, length, weight == 1)
					}
					if !improve {
						continue
					}
					// 加权搜索重开已展开的标签时保留原父链，避免改写仍被后继引用的历史。
					if old != nil && old.closed {
						old = nil
					}
				}
			} else if old != nil || obstacles != nil {
				distance = current.distance + env.destinationStepCost(current.point, point, integerStart, denseCost)
				if obstacles != nil {
					if old != nil && old.distance < distance {
						continue
					}
					if env.disableVerticalBelts && gridStart {
						distance += obstacles.gradeStep(current.point, point, direction)
					} else {
						distance += obstacles.step(current.point, point, direction, integerStart)
					}
					if ports.crossesPort(current.point, point) {
						distance += conveyorOverlapCost
					}
				}
				// 已知不能改善的邻边无需再做静态净空；发现新节点或确实松弛时仍执行全部几何规则。
				if old != nil && (old.distance < distance || old.distance == distance && old.length <= length) {
					continue
				}
			}
			// 同一有向边的端口可见性、整段净空和预留条件固定。只有实际执行过检查才登记结果。
			if edges == nil || edges.tested&mask == 0 {
				clear := !intent.crossesPort(current.point, point) && env.denseTransportStepClear(current.point, point) && env.reservedSpanClear(current.point, point, source, target)
				if edges != nil {
					edges.tested |= mask
					if !clear {
						edges.blocked |= mask
					}
				}
				if !clear {
					continue
				}
			}
			if old != nil {
				old.bearing = bearing
				if old.edges != nil && !gradeLabels {
					old.edges.relaxFloor(bearing, distance)
				}
				old.lengthEstimate += int(length - old.length)
				old.parent, old.distance, old.length = current, distance, length
				old.score = distance + weight*estimate(old.heuristicCost, point, bearing)
				if old.closed {
					old.closed = false
					queue.pushDestination(old)
				} else {
					queue.fixDestination(old.index)
				}
				continue
			}
			if intent == nil && obstacles == nil {
				distance = current.distance + env.destinationStepCost(current.point, point, integerStart, denseCost)
			}
			var remainingCost float64
			var remainingLength int
			if head != nil {
				remainingCost, remainingLength = head.heuristicCost, head.lengthEstimate-int(head.length)
			} else {
				remainingCost, remainingLength = heuristic(point)
			}
			score := distance + weight*estimate(remainingCost, point, bearing)
			if score > ceiling || (guided && distance+remainingCost > actualLimit) {
				continue
			}
			serial++
			node := arena.add(transportPathNode{point: point, parent: current, distance: distance, score: score, order: serial, length: length, lengthEstimate: int(length) + remainingLength, heuristicCost: remainingCost})
			node.bearing = bearing
			if head != nil {
				node.edges = head.edges
			} else if cacheEdges {
				node.edges = arena.newDestinationEdges()
			}
			if node.edges != nil {
				states.addHistory(node, gradeLabels)
			} else {
				node.peer = head
			}
			seen.store(point, slot, node)
			queue.pushDestination(node)
		}
	}
	if generationCancelled(done) || best == nil {
		return nil, -1, steps
	}
	if weight > 1 && queue.Len() > 0 && bestCost > queue.nodes[0].score {
		return nil, -1, steps
	}
	path := make([]vector, best.length)
	for node, i := best, len(path)-1; node != nil; node, i = node.parent, i-1 {
		path[i] = node.point
	}
	return path, bestGoal, steps
}
