package build

// 文件职责：对周期接驳步集进行连续带段占位检查。
// 使用：同层、垂向及推进时同步升降的单步代价；边界：真实静态盒、净距、分层高度与预留仍由原检查负责。

import "math"

// periodicContactCost 职责：按周期接驳的真实三维步长判定同层交叉及重合。使用：单位整数步只读一个闭格，非整格逐段回退；边界：不使用其他方向的邻边缓存，不将近距软代价累计成相交。
func (c *conveyorOccupancy) periodicContactCost(a, b vector) float64 {
	if c == nil {
		return 0
	}
	if !denseIntegerNode(a) || !denseIntegerNode(b) || math.Abs(a.x-b.x) > 1 || math.Abs(a.y-b.y) > 1 || math.Abs(a.z-b.z) > 1 {
		if cost := c.segment(a, b); cost >= conveyorCrossCost {
			return cost
		}
		return 0
	}
	// 每个已有段已登记进所有触及的闭格，单位步全段位于以下单一格内，含边界相交。
	cell := [3]int{int(min(a.x, b.x)), int(min(a.y, b.y)), int(min(a.z, b.z))}
	bin := c.junction(cell[0], cell[1], cell[2])
	if bin == nil {
		return 0
	}
	line := conveyorLine(a, b)
	var peak uint8
	for slot := bin.first; slot != 0; slot = c.links[slot-1].next {
		i := c.links[slot-1].id
		// 分数接驳与周期步集共用相同的换层穿线规则，竖井及真正分层的段不改变代价。
		if c.geometry != nil && !c.geometry.disableVerticalBelts && nearGradeExchange(line, c.lines[i]) {
			return conveyorOverlapCost
		}
		peak = max(peak, conveyorConflict(line, c.lines[i]))
		if peak == conveyorOverlapCost {
			break
		}
	}
	return float64(peak)
}

// periodicMotionCost 职责：给周期步集的紧邻换向和升降逆转计费。使用：在原步长和高度成本之上比较候选；边界：只读已确定的上一步，不增加搜索状态或改变硬性可行性。
func periodicMotionCost(current *transportPathNode, delta vector) float64 {
	cost := .25 * math.Abs(delta.z)
	if current.parent == nil {
		return cost
	}
	x, y, z := current.point.x-current.parent.point.x, current.point.y-current.parent.point.y, current.point.z-current.parent.point.z
	if z*delta.z < 0 {
		cost++
	}
	if x*delta.x+y*delta.y < 0 {
		cost++
	} else if x*delta.y != y*delta.x {
		cost += .25
	}
	return cost
}

// periodicIntersects 职责：检查接缝重采样改变的连续带段。使用：只对拟替换的区间检查已接入的边；边界：近距的软代价不累计成真实交叉，未启用密铺索引时保留原判据。
func (c *conveyorOccupancy) periodicIntersects(points []vector) bool {
	if c != nil {
		for i := 1; i < len(points); i++ {
			if c.periodicContactCost(points[i-1], points[i]) > 0 {
				return true
			}
		}
	}
	return false
}
