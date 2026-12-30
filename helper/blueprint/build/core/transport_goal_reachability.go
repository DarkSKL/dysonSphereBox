package build

// 文件职责：识别目标处已封死的小连通分量；使用：多终点寻路的单点预检与较长搜索的联合检查。
// 边界：单点预检限 64 个节点，联合检查先查 1024 个节点，长搜索最多再查 8192 个节点，无法穷尽前驱时继续原 A*；动态占位以本次搜索为准。

import (
	"context"
	"math"
)

// transportGoalProbeNodes 职责：限制必要条件预检的状态数；使用：固定栈队列；边界：超过即未知，不增加或替代主路预算。
const transportGoalProbeNodes = 64

// transportGoalProofs 只在一次多终点搜索中共享，起点、端口、临时屏蔽和高度窗口固定。
// true 表示可达或至少有 65 个前驱可达节点，false 表示已穷尽未连到起点的小分量。
type transportGoalProofs map[vector]bool

func (proofs transportGoalProofs) remember(point vector, open bool) {
	if proofs != nil && len(proofs) < 8*transportGoalProbeNodes {
		proofs[point] = open
	}
}

// transportGoalExactGrid 职责：只在加减相邻整数可逆的坐标中作封闭证明；使用：反向遍历前。
// 边界：分数坐标或精度边缘只保留原搜索机会，不能用逆向浮点舍入误删前向可达路径。
func transportGoalExactGrid(point vector) bool {
	return denseIntegerNode(point) && math.Abs(point.x) <= 1<<52 && math.Abs(point.y) <= 1<<52 && math.Abs(point.z) <= 1<<52
}

// transportGoalHasApproach 职责：沿合法有向入边检查目标的小分量是否封闭；使用：过滤密集设施附近的无效整数接驳点。
// 边界：反向查询仍核验previous→current原方向；源节点允许原有占位例外，其他已有带不能充当穿行点，未证明无解就保留目标。
func (env *transportEnvironment) transportGoalHasApproach(ctx context.Context, start, goal vector, source, target *placed, insideBounds func(vector) bool, proofs transportGoalProofs, suffix []vector) bool {
	done := ctx.Done()
	if generationCancelled(done) {
		return false
	}
	if goal == start {
		return true
	}
	if !transportGoalExactGrid(start) || !transportGoalExactGrid(goal) {
		return true
	}
	if open, known := proofs[goal]; known {
		return open
	}
	memo := env.goalProofMemo
	var memoKey transportGoalProofKey
	if memo != nil {
		memoKey = env.goalProofKey(goal, source, target)
		memo.calls++
		if proof, ok := memo.entries[memoKey]; ok && proof.applies(start, env.blocked) {
			memo.hits++
			proofs.remember(goal, proof.open)
			return proof.open
		}
	}
	// 闭分量如由末端折返造成，其不可达结论只适用于此后缀。
	private := false
	var visited [transportGoalProbeNodes]vector
	var discovered [2 * transportGoalProbeNodes]uint32
	var blocked [transportGoalProbeNodes]vector
	blockedCount := 0
	visited[0] = goal
	key := transportGoalProbeKey(goal, goal)
	discovered[transportGoalProbeSlot(key, &discovered)] = key
	count := 1
	for head := 0; head < count; head++ {
		if generationCancelled(done) {
			return false
		}
		current := visited[head]
		// current 已经通过有向边接回 goal，其已知前驱也都能接回 goal。
		if head > 0 && proofs[current] {
			proofs.remember(goal, true)
			return true
		}
		for _, delta := range transportNeighborOffsets {
			previous := vector{current.x + delta.x, current.y + delta.y, current.z + delta.z}
			key := transportGoalProbeKey(goal, previous)
			slot := transportGoalProbeSlot(key, &discovered)
			if discovered[slot] != 0 {
				continue
			}
			if !insideBounds(previous) {
				continue
			}
			// 起点例外仅作用于阻塞，端口归属仍须先于阻塞见证逐点核对。
			flags := env.transportCellFlags(previous)
			if flags&routeCellReserved != 0 && env.transportCellReserved(previous, source, target) {
				continue
			}
			if flags&routeCellBlocked != 0 && previous != start {
				if memo != nil && blockedCount <= len(blocked) {
					if blockedCount < len(blocked) {
						blocked[blockedCount] = previous
					}
					blockedCount++
				}
				continue
			}
			if !env.denseTransportStepClear(previous, current) || !env.reservedSpanClear(previous, current, source, target) {
				continue
			}
			if head == 0 && len(suffix) > 1 && !conveyorSegmentClear(suffix, previous, current) {
				private = true
				continue
			}
			if previous == start {
				proofs.remember(goal, true)
				return true
			}
			if count == len(visited) {
				// 还有未核对节点时只能判为未知，保留原主路搜索。
				if memo != nil && !generationCancelled(done) {
					memo.store(memoKey, true, visited[1:count], previous, nil)
				}
				proofs.remember(goal, true)
				return true
			}
			visited[count] = previous
			discovered[slot] = key
			count++
		}
	}
	if private {
		return false
	}
	// 完整搜尽后，各成员的反向可达集合都是该闭分量的子集。搜索中途不能把已知闭分量跳过，否则会改变 64 点阈值。
	for _, point := range visited[:count] {
		proofs.remember(point, false)
	}
	if memo != nil && blockedCount <= len(blocked) && !generationCancelled(done) {
		memo.store(memoKey, false, visited[:count], vector{}, blocked[:blockedCount])
	}
	return false
}

// transportGoalProbeKey 职责：编码反向探测的相对格点；使用：不超过64节点的有界队列；边界：各轴最多偏移64格，零保留为空槽。
func transportGoalProbeKey(origin, point vector) uint32 {
	const offset = transportGoalProbeNodes
	x, y, z := uint32(point.x-origin.x+offset), uint32(point.y-origin.y+offset), uint32(point.z-origin.z+offset)
	return 1<<24 | x<<16 | y<<8 | z
}

// transportGoalProbeSlot 职责：查询无碰撞的已发现格点键；使用：候选入边检查前后；边界：最多一半槽位占用，哈希冲突逐槽比较。
func transportGoalProbeSlot(key uint32, table *[2 * transportGoalProbeNodes]uint32) int {
	slot := int(key * 0x9e3779b1 >> 25)
	for table[slot] != 0 && table[slot] != key {
		slot = (slot + 1) & (len(table) - 1)
	}
	return slot
}

// transportReverseTrigger 职责：界定追加反向分量检查的正向工作量；使用：多终点主路；边界：不扣减正向预算。
const transportReverseTrigger = 6 * transportGoalProbeNodes

// transportReverseLimit 职责：限制联合逆向搜索的工作集；使用：定长队列和两倍容量的索引；边界：预算耗尽不构成封闭证明。
const transportReverseLimit = 1024

// transportReverseSlot 职责：以坐标查找逆向队列的存储位置；使用：同一次判定的已发现节点；边界：哈希只定位起始槽，冲突时按完整三维坐标逐项比对，0 表示未占用。
func transportReverseSlot(v vector, seen []uint16, queue []vector) int {
	key := uint64(int64(v.x))*0x9e3779b185ebca87 ^ uint64(int64(v.y))*0xc2b2ae3d27d4eb4f ^ uint64(int64(v.z))*0x165667b19e3779f9
	slot := int(key>>32) & (len(seen) - 1)
	for seen[slot] != 0 && queue[seen[slot]-1] != v {
		slot = (slot + 1) & (len(seen) - 1)
	}
	return slot
}

// transportGoalsDisconnected 职责：从所有终点逆向检查有限可达域；使用：长时间无解的整数格主路；边界：只有枚举完全部合法前驱且未触及正向已发现节点时才证明不通，达到上限或遇到分数格仍交回原搜索。
func (env *transportEnvironment) transportGoalsDisconnected(ctx context.Context, goals []vector, source, target *placed, allowed func(vector) bool, forward *transportSearchIndex, intent *conveyorIntent) bool {
	var queue [transportReverseLimit]vector
	var seen [2 * transportReverseLimit]uint16
	return env.checkReverseDomain(ctx, goals, source, target, allowed, forward, intent, queue[:], seen[:])
}

// checkReverseDomain 职责：在私有队列内按真实边方向尝试封闭证明；使用：可用不同的固定容量；边界：seen 必须全零且为队列容量的两倍，容量为二的幂。
func (env *transportEnvironment) checkReverseDomain(ctx context.Context, goals []vector, source, target *placed, allowed func(vector) bool, forward *transportSearchIndex, intent *conveyorIntent, queue []vector, seen []uint16) bool {
	done := ctx.Done()
	limit := len(queue)
	if len(goals) == 0 || len(goals) > limit {
		return false
	}
	expanded := 0
	defer func() {
		env.searchCalls++
		env.totalExpanded += expanded
		env.maxExpanded = max(env.maxExpanded, expanded)
		recordPerformanceSearch(ctx, expanded, false)
	}()
	count := 0
	for _, goal := range goals {
		if !env.routeGridPoint(goal) {
			return false
		}
		if node, _ := forward.lookup(goal); node != nil && node != &unavailableTransportPoint {
			return false
		}
		slot := transportReverseSlot(goal, seen, queue)
		if seen[slot] == 0 {
			queue[count] = goal
			count++
			seen[slot] = uint16(count)
		}
	}
	// 若封闭依赖本条路线的首末带段，则不能把证明记为跨前缀可复用。
	private := false
	for head := 0; head < count; head++ {
		if generationCancelled(done) {
			return false
		}
		expanded++
		current := queue[head]
		for _, delta := range env.conveyorRouteSteps() {
			prev := vector{current.x + delta.x, current.y + delta.y, current.z + delta.z}
			slot := transportReverseSlot(prev, seen, queue)
			if seen[slot] != 0 || !allowed(prev) {
				continue
			}
			// 按正向线路的真实方向验证，反向只改变遍历顺序。
			if !env.denseTransportStepClear(prev, current) || !env.reservedSpanClear(prev, current, source, target) {
				continue
			}
			if intent.crossesPort(prev, current) {
				private = true
				continue
			}
			if node, _ := forward.lookup(prev); (node != nil && node != &unavailableTransportPoint) || count >= limit {
				return false
			}
			queue[count] = prev
			count++
			seen[slot] = uint16(count)
		}
	}
	if !private && !generationCancelled(done) && !env.disableVerticalBelts && env.goalProofMemo != nil && count >= transportGoalProbeNodes {
		env.rememberClosedDomain(source, target, queue[:count])
	}
	return true
}

// transportReverseWitness 职责：用一条真实逐边可达的逆向折线排除目标域封闭。
// 使用：普通整层主路的高位接驳点常可直达已发现前沿。只在首次反向探测时尝试，未证实仍进行两轮原有穷举。
// 边界：与 checkReverseDomain 逐点共用权限、定向净空、端口和临时占位。仅证明反查可遇到正向节点，不把见证加入搜索结果。
// 逻辑流：选取最高目标，按横、纵、高顺序向前沿折行。每次沿正向真实边检查，遇到已发现节点即完成证明。
func (env *transportEnvironment) transportReverseWitness(ctx context.Context, anchor vector, goals []vector, source, target *placed, allowed func(vector) bool, forward *transportSearchIndex, intent *conveyorIntent) bool {
	if env.disableVerticalBelts || len(goals) == 0 {
		return false
	}
	current := goals[0]
	for _, p := range goals[1:] {
		if p.z > current.z {
			current = p
		}
	}
	if current.z < 4 || !env.routeGridPoint(current) || !env.routeGridPoint(anchor) {
		return false
	}
	span := math.Abs(current.x-anchor.x) + math.Abs(current.y-anchor.y) + math.Abs(current.z-anchor.z)
	if span > transportReverseLimit/2 {
		return false
	}
	done := ctx.Done()
	expanded := 0
	defer func() {
		env.searchCalls++
		env.totalExpanded += expanded
		env.maxExpanded = max(env.maxExpanded, expanded)
		recordPerformanceSearch(ctx, expanded, false)
	}()
	for {
		if generationCancelled(done) {
			return false
		}
		if head, _ := forward.lookup(current); head != nil && head != &unavailableTransportPoint {
			return true
		}
		if current == anchor || expanded >= transportReverseLimit/2 {
			return false
		}
		previous := current
		switch {
		case current.x != anchor.x:
			previous.x += math.Copysign(1, anchor.x-current.x)
		case current.y != anchor.y:
			previous.y += math.Copysign(1, anchor.y-current.y)
		default:
			previous.z += math.Copysign(1, anchor.z-current.z)
		}
		expanded++
		if !allowed(previous) || !env.denseTransportStepClear(previous, current) || !env.reservedSpanClear(previous, current, source, target) || intent.crossesPort(previous, current) {
			return false
		}
		current = previous
	}
}
