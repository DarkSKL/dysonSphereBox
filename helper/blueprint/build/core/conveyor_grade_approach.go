package build

// 文件职责：限制坡度时，按真实端头来向排除无法接近的坡口。
// 使用：正向主路开始前只向后探测一个很小的局部连通分量。
// 边界：低成本探测只作否定判定。仍可能通行、非半层网格或预算已满时交给主路。

import "context"

// gradeHasApproach 职责：按坡道允许的三种高差及四个水平来向反向检查端头。
// 使用：在整数列、半层高度上，后继方向不同的同一点各自保留。
// 边界：不允许原轴折回，跨后缀不缓存封闭证明。其余可达性只作保守近似。
func (env *transportEnvironment) gradeHasApproach(ctx context.Context, start, goal vector, source, target *placed, inside func(vector) bool, intent *conveyorIntent, index int) bool {
	if !env.routeGridPoint(start) || !env.routeGridPoint(goal) {
		return true
	}
	if start == goal {
		return true
	}
	type arrival struct {
		point vector
		next  int
	}
	const limit = transportGoalProbeNodes
	var queue [limit]arrival
	var keys [2 * limit]uint32
	queue[0] = arrival{goal, -1}
	count := 1
	done := ctx.Done()
	for head := 0; head < count; head++ {
		if generationCancelled(done) {
			return false
		}
		cur := queue[head]
		for dir, d := range gradeNeighborOffsets {
			// 反向扩展的这一步与通往终端的下一步同侧时，会沿刚到的投影原路折返。
			if cur.next >= 0 && dir&3 == cur.next {
				continue
			}
			p := vector{cur.point.x + d.x, cur.point.y + d.y, cur.point.z + d.z}
			if head == 0 && intent != nil && index >= 0 && index < len(intent.suffixes) {
				suffix := intent.suffixes[index]
				if len(suffix) >= 2 && suffix[0] == goal &&
					(gradeJoinReturns(p, goal, suffix[1]) || !conveyorSegmentClear(suffix, p, goal)) {
					continue
				}
			}
			// 四个方向占高位。相对坐标只用低 25 位，定长探查范围内不会溢出。
			out := (dir & 3) ^ 2
			k := env.probeKey(goal, p) | uint32(out)<<25
			slot := transportGoalProbeSlot(k, &keys)
			if keys[slot] != 0 || !inside(p) {
				continue
			}
			cell := beltCell(p)
			flags := env.transportCellFlags(cell)
			if flags&routeCellReserved != 0 && env.transportCellReserved(cell, source, target) ||
				p != start && (flags&routeCellBlocked != 0 || env.blockedLevel(p)) {
				continue
			}
			if !env.denseTransportStepClear(p, cur.point) || !env.reservedSpanClear(p, cur.point, source, target) || intent.crossesPort(p, cur.point) {
				continue
			}
			if p == start {
				if intent != nil && intent.gradeStartReturns(start, cur.point) {
					continue
				}
				return true
			}
			if count == len(queue) {
				return true
			}
			queue[count] = arrival{p, out}
			keys[slot] = k
			count++
		}
	}
	return false
}
