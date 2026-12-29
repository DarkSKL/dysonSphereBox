package build

// 文件职责：为密铺走线建立连续带段占位索引。
// 使用：候选按真实有向带追加，主路和分数接驳共用。边界：限坡时禁止在带段内部换位，接头和一般交叉按代价择优。世界坐标、净空、预留和合流仍独立核验。

import (
	"DysonSphereBox/helper/blueprint/build/placement"
	"math"
)

// conveyorOccupancy 职责：保存当前候选已提交的连续带段。使用：只在内部允许密铺的候选创建。边界：实物只登记一次。端口建议与实体分开计价，在起用端口时撤销。
type conveyorOccupancy struct {
	// geometry 只对已提交带路提供世界坐标和分层净距；临时自交索引仅判真实相交。
	geometry *denseRoutePortIndex
	// gradeClearance 仅用于限坡的超大整排。按实物中心弦距离识别本地投影错开的交叉。
	gradeClearance bool
	// avoidRampEnd 只在已获一条完整路线后，寻找无坡道端碰的替代路径。禁止把这个临时条件写进格边公用缓存。
	avoidRampEnd bool
	// [firstRamp, endRamp) 是主路落位前连续登记的入口建议。它们只为尚未连通的接头留余地，不能禁止通行。
	firstRamp, endRamp int
	edges              map[[2]*placed]bool
	lines              []surfaceBeltSpan
	bins               map[[3]int]*conveyorJunction
	// lowLayer、highLayer 包含已有连续段触及的所有层桶，含垂向净距的宽相位留量。
	lowLayer, highLayer int
}

// conveyorJunction 职责：索引一个闭单位立方体内可能相交的已有段。使用：按边的位置和坡向缓存邻接代价；边界：新增带段只使触及的桶失效。
type conveyorJunction struct {
	lines []int
	// 同一格桶内有三种常规边、两种半层平路和八种斜坡，反向遍历共享同一槽位。
	cost [13]uint8
}

// conveyorLine 职责：保留本地网格的完整三维坐标。使用：借用通用线段距离计算；边界：仅判中心线是否相交，不以本地格距代替物理米制阈值。
func conveyorLine(a, b vector) surfaceBeltSpan {
	return surfaceBeltSpan{ends: [2]placement.Vector{{a.x, a.y, a.z}, {b.x, b.y, b.z}}}
}

// conveyorCrossCost 职责：按独立线路间的实际共点比较是否值得改道。使用：容许带两端换层和两个额外直角的中短距离绕行；边界：保留穿线候选，长距离绕行不强行建桥。
const conveyorCrossCost = 16

// conveyorOverlapCost 职责：区分正长度共线重合。使用：按进入与脱离各一次穿越计；边界：每条新边多次相交只取最大代价。
const conveyorOverlapCost = 2 * conveyorCrossCost

// conveyorConflict 职责：区分同高重叠、交叉和正常接头。使用：按实际接触类型计费；边界：单独共同端点与真正分层跨越均不收费。
func conveyorConflict(a, b surfaceBeltSpan) uint8 {
	const epsilon = conveyorMotionEpsilon
	for j := range a.ends[0] {
		if max(a.ends[0][j], a.ends[1][j])+epsilon < min(b.ends[0][j], b.ends[1][j]) || max(b.ends[0][j], b.ends[1][j])+epsilon < min(a.ends[0][j], a.ends[1][j]) {
			return 0
		}
	}
	if surfaceSpanDistanceSquared(a, b) > epsilon*epsilon {
		return 0
	}
	u, v := a.ends[1].Sub(a.ends[0]), b.ends[1].Sub(b.ends[0])
	uu, vv, uv := u.Dot(u), v.Dot(v), u.Dot(v)
	if uu*vv-uv*uv <= epsilon*epsilon && uu > epsilon*epsilon {
		p := b.ends[0].Sub(a.ends[0]).Dot(u)
		q := p + uv
		if min(uu, max(p, q))-max(0, min(p, q)) > epsilon*math.Sqrt(uu) {
			return conveyorOverlapCost
		}
	}
	for _, p := range a.ends {
		for _, q := range b.ends {
			d := p.Sub(q)
			if d.Dot(d) <= epsilon*epsilon {
				return 0
			}
		}
	}
	return conveyorCrossCost
}

// add 职责：把一条实际连接登记到所有触及的闭格。使用：装配端口与新增路线；边界：共享尾链重复提交无副作用，恰在网格边上的带段同时登记两侧。
func (c *conveyorOccupancy) add(node *placed) {
	if node.output == nil || !surfaceIsBelt(node.output.record.ItemID) {
		return
	}
	pair := [2]*placed{node, node.output}
	if c.edges[pair] {
		return
	}
	if c.edges == nil {
		c.edges = make(map[[2]*placed]bool)
		c.bins = make(map[[3]int]*conveyorJunction)
	}
	c.edges[pair] = true
	c.register(conveyorLine(node.a, node.output.a))
}

// register 职责：向私有索引追加已检查的连续带段。使用：同一候选已落地实体及长路线局部自检共用；边界：调用者负责分配格桶，局部路线索引不外泄。
func (c *conveyorOccupancy) register(line surfaceBeltSpan) {
	id := len(c.lines)
	c.lines = append(c.lines, line)
	low, high := c.coverage(line)
	if id == 0 {
		c.lowLayer, c.highLayer = low[2], high[2]
	} else {
		c.lowLayer = min(c.lowLayer, low[2])
		c.highLayer = max(c.highLayer, high[2])
	}
	for x := low[0]; x <= high[0]; x++ {
		for y := low[1]; y <= high[1]; y++ {
			for z := low[2]; z <= high[2]; z++ {
				key := [3]int{x, y, z}
				bin := c.bins[key]
				if bin == nil {
					bin = &conveyorJunction{}
					c.bins[key] = bin
				}
				bin.lines = append(bin.lines, id)
				clear(bin.cost[:])
			}
		}
	}
}

// conveyorCloseCost 职责：在可选的不同高度交叉中优先保证真实带径净距。使用：引导坡道在相交之前达到足够高度；边界：软代价小于同层穿越，不把密铺区改为普通区。
const conveyorCloseCost = 2

// conveyorClearanceLayers 职责：把普通带径换成垂向包络的层数。使用：候选近距快筛；边界：精判使用实际世界坐标，不把平面格距与层距混用。
const conveyorClearanceLayers = 2*ordinaryBeltRadius/1.3333333 + conveyorMotionEpsilon

// closeApproach 职责：检查有平面投影重合的不同高程段是否相距不足普通带径。使用：局部宽相位后按物理模型的 .46 米阈值精算；边界：共享端点不计，同高贯穿有独立的更高代价。
func (c *conveyorOccupancy) closeApproach(a, b surfaceBeltSpan) bool {
	p, q, r, s := a.ends[0], a.ends[1], b.ends[0], b.ends[1]
	if p[2] == q[2] && p[2] == r[2] && p[2] == s[2] || p == r || p == s || q == r || q == s {
		return false
	}
	for axis := range 2 {
		if max(p[axis], q[axis]) < min(r[axis], s[axis]) || max(r[axis], s[axis]) < min(p[axis], q[axis]) {
			return false
		}
	}
	if max(p[2], q[2])+conveyorClearanceLayers < min(r[2], s[2]) || max(r[2], s[2])+conveyorClearanceLayers < min(p[2], q[2]) {
		return false
	}
	for i := range a.ends {
		p, q := a.ends[i], b.ends[i]
		a.ends[i] = c.geometry.world(vector{p[0], p[1], p[2]})
		b.ends[i] = c.geometry.world(vector{q[0], q[1], q[2]})
	}
	return surfaceSpanDistanceSquared(a, b) < 4*ordinaryBeltRadius*ordinaryBeltRadius-1e-6
}

// local 职责：取新边与当前桶已有段的最大冲突。使用：每条边独立收取一次；边界：跨桶、跨多个重合片段不会重复收费。
func (c *conveyorOccupancy) local(bin *conveyorJunction, line surfaceBeltSpan, avoidEnd bool) uint8 {
	var penalty uint8
	for _, index := range bin.lines {
		other := c.lines[index]
		contact := conveyorConflict(line, other)
		if index < c.endRamp && index >= c.firstRamp {
			if contact > 0 {
				penalty = max(penalty, 6)
			}
			continue
		}
		if contact >= conveyorCrossCost && c.geometry != nil && c.geometry.disableVerticalBelts {
			if gradeHeightsCross(line, other) || avoidEnd && (line.ends[0][2] != line.ends[1][2] || other.ends[0][2] != other.ends[1][2]) {
				return gradeExchange
			}
		}
		penalty = max(penalty, contact)
		if penalty < conveyorCrossCost && c.gradeClearance && c.nearGradeThrough(line, other) {
			penalty = conveyorCrossCost
		}
		if penalty < conveyorCloseCost && c.geometry != nil && c.closeApproach(line, other) {
			penalty = conveyorCloseCost
		}
		if penalty == conveyorOverlapCost && (c.geometry == nil || !c.geometry.disableVerticalBelts) {
			break
		}
	}
	return penalty
}

// step 职责：计算主路邻边与实际带网的冲突。使用：整数格取闭格原点及轴，分数入口退回带段计算；边界：方向对称，层高没有取整。
func (c *conveyorOccupancy) step(a, b vector, direction int, integer bool) float64 {
	if !integer {
		return c.segment(a, b)
	}
	axis := direction & 1
	if direction >= 4 {
		axis = 2
	}
	return c.gridCost(a, b, axis)
}

// gradeStep 职责：计算整格横移、半层高程的相邻边代价。使用：只在网格可精确表示时调用。
// 边界：用轴、低端所在半层和坡的倾向区分同格内相交的边，逆向行走代价相同。
func (c *conveyorOccupancy) gradeStep(a, b vector, direction int) float64 {
	axis := direction & 1
	bottom := min(a.z, b.z)
	half := bottom != float64(int(bottom))
	if a.z != b.z {
		axis += 5
		if half {
			axis += 4
		}
		if (b.x-a.x+b.y-a.y)*(b.z-a.z) < 0 {
			axis += 2
		}
	} else if half {
		axis += 3
	}
	return c.gridCost(a, b, axis)
}

// gridCost 职责：按闭格定位单位边，首次使用时精算代价。使用：含升降的整格与半层单位步进。
// 边界：登记时已覆盖边界两侧及真实净距扩张，任意分数接头仍查所有相邻格。
func (c *conveyorOccupancy) gridCost(a, b vector, axis int) float64 {
	z := int(min(a.z, b.z))
	if z < c.lowLayer || z > c.highLayer {
		return 0
	}
	bin := c.bins[[3]int{int(min(a.x, b.x)), int(min(a.y, b.y)), z}]
	if bin == nil {
		return 0
	}
	if bin.cost[axis] == 0 {
		bin.cost[axis] = c.local(bin, conveyorLine(a, b), false) + 1
	}
	return float64(bin.cost[axis] - 1)
}

// segment 职责：对真实分数带段检查其覆盖的格桶。使用：新前缀、目标后缀和可见直段；边界：以三维线段的真实相交决定结果。
func (c *conveyorOccupancy) segment(a, b vector) float64 {
	return c.spanCost(a, b, false)
}

// spanCost 职责：在实物带段上量取交叉价。使用：比较普通接线与无端碰的可行路径。
// 边界：额外检查的结果不进入普通格点缓存，同一个实物即使跨桶也只收费一次。
func (c *conveyorOccupancy) spanCost(a, b vector, avoidEnd bool) float64 {
	// 高层探索经常经过空层。与登记时的闭格范围完全相同，避免对空层逐桶查表。
	low := max(c.lowLayer, int(math.Floor(min(a.z, b.z))))
	high := min(c.highLayer, int(math.Floor(max(a.z, b.z))))
	if low > high {
		return 0
	}
	line := conveyorLine(a, b)
	var penalty uint8
	for x := int(math.Floor(min(a.x, b.x))); x <= int(math.Floor(max(a.x, b.x))); x++ {
		for y := int(math.Floor(min(a.y, b.y))); y <= int(math.Floor(max(a.y, b.y))); y++ {
			for z := low; z <= high; z++ {
				if bin := c.bins[[3]int{x, y, z}]; bin != nil {
					penalty = max(penalty, c.local(bin, line, avoidEnd))
				}
			}
		}
	}
	return float64(penalty)
}

// cost 职责：累计新建部分的冲突代价。使用：完整带路比较；边界：未启用密铺软占位时不收费。
func (c *conveyorOccupancy) cost(points []vector) float64 {
	if c == nil {
		return 0
	}
	total := 0.
	for i := 1; i < len(points); i++ {
		total += c.segment(points[i-1], points[i])
	}
	return total
}

// coverage 职责：给出带段登记和撤销共用的闭格桶边界。使用：实物段和预留接头。
// 边界：垂向净空仍按世界坐标进一步核验。
func (c *conveyorOccupancy) coverage(line surfaceBeltSpan) (low, high [3]int) {
	a, b := line.ends[0], line.ends[1]

	for i := range low {
		pad := conveyorMotionEpsilon
		if c.gradeClearance {
			pad = conveyorTightJoin
		}
		if i == 2 && c.geometry != nil {
			// 垂向带径稍大于三分之一层，跨相邻桶的近距落坡也需复核。
			pad = conveyorClearanceLayers
		}
		low[i] = int(math.Floor(min(a[i], b[i]) - pad))
		high[i] = int(math.Floor(max(a[i], b[i]) + pad))
	}

	return
}

// releaseJoin 职责：移走待接入单元的软占位，并逐桶失效对应的整格缓存。
// 使用：本段即将自主求路前。边界：只删本次预留的索引项，后续已登记的实物带段保持不变。
func (c *conveyorOccupancy) releaseJoin(id int) {
	low, high := c.coverage(c.lines[id])
	for x := low[0]; x <= high[0]; x++ {
		for y := low[1]; y <= high[1]; y++ {
			for z := low[2]; z <= high[2]; z++ {
				bin := c.bins[[3]int{x, y, z}]
				for i, n := range bin.lines {
					if n == id {
						bin.lines = append(bin.lines[:i], bin.lines[i+1:]...)
						clear(bin.cost[:])
						break
					}
				}
			}
		}
	}
}

// gradeExchange 职责：区分斜坡换位和单点靠近。使用：局部占位缓存。边界：保留零值作为未查询的标记。
const gradeExchange = 4 * conveyorCrossCost

// gradeHeightsCross 职责：判明已共点的两段是否在中途换层。
// 使用：闭区间已通过线段距离检查，比较两段的高程。边界：水平与坡道在共同端头的正常接续不计入。
func gradeHeightsCross(a, b surfaceBeltSpan) bool {
	u, v, r, s := a.ends[0][2], a.ends[1][2], b.ends[0][2], b.ends[1][2]
	return max(u, v) > min(r, s)+conveyorMotionEpsilon && max(r, s) > min(u, v)+conveyorMotionEpsilon
}

// crossesGrade 职责：在候选静态净空缓存外核查动态带段。使用：分数接头和正反向主路共用。
// 边界：仅整格轴向一步且高程恰落在半层网格时读邻边槽。其它带段按首尾精算。
func (c *conveyorOccupancy) crossesGrade(a, b vector) bool {
	if c == nil {
		return false
	}
	if c.avoidRampEnd {
		return c.spanCost(a, b, true) >= gradeExchange
	}
	if a.x == float64(int(a.x)) && a.y == float64(int(a.y)) && a.z*2 == float64(int(a.z*2)) &&
		(a.z == b.z || math.Abs(a.z-b.z) == .5) {
		if math.Abs(a.x-b.x) == 1 && a.y == b.y {
			return c.gradeStep(a, b, 0) >= gradeExchange
		}
		if math.Abs(a.y-b.y) == 1 && a.x == b.x {
			return c.gradeStep(a, b, 1) >= gradeExchange
		}
	}
	return c.segment(a, b) >= gradeExchange
}
