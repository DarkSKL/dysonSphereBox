// Package conveyor 职责：在工序排可移动时规划传送带走廊。
// 使用：依据两端出线方向和所需跨度，估计可选通道的相对代价。
// 边界：实物接线仍需另行求路、采样与验收。
package conveyor

import "math"

// Port 职责：表达一个可用带头的局部格坐标和由内朝外的单位切向；使用：两端使用同一约定；边界：方向未知时保留零向量。
type Port struct {
	X, Y, Z float64
	DX, DY  float64
}

// Link 职责：表示在当前位置尚未闭合的有向接驳；使用：装箱时允许任一端为移动端；边界：方向只由出线切向决定，调换两端不改变估算线长。
type Link struct {
	Moving, Fixed Port
	Weight        float64
}

// point 职责：描述同一排布平面上的折点；使用：生成有限组投影折线；边界：不用于球面编码。
type point struct{ x, y float64 }

// corridor 职责：保存待接通的一至三段正交路；使用：单位内部不分配路径对象；边界：仅记录预估的平面转折。
type corridor struct {
	points [4]point
	n      int
	cost   float64
}

// sign 职责：返回非零有向跨度的符号；使用：正交线路；边界：仅对有长度的线段调用。
func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// leadCost 职责：估算从原带头接到首段的换向余量；使用：侧出预留换向位置，反出还需要引出再折返；边界：没有已知方向时不臆测折返。
func leadCost(p Port, tx, ty float64) float64 {
	if p.DX == 0 && p.DY == 0 {
		return 0
	}
	dot := tx*p.DX + ty*p.DY
	if dot < 0 {
		return 1 - 3*dot
	}
	return max(0, 1-dot)
}

// estimate 职责：比较两种正交肘接和可行的平行错位接驳；使用：每个试放位置从实际切向推测最廉价的走廊；边界：重合端口不假定能合并。
func (l Link) estimate(dx, dy float64) corridor {
	p, q := l.Moving, l.Fixed
	a, b := point{p.X + dx, p.Y + dy}, point{q.X, q.Y}
	x, y := b.x-a.x, b.y-a.y
	w, h := math.Abs(x), math.Abs(y)
	length := w + h + math.Abs(p.Z-q.Z)
	if w < 1e-6 && h < 1e-6 {
		return corridor{[4]point{a, b}, 2, length + 1}
	}
	sx, sy := sign(x), sign(y)
	if w < 1e-6 || h < 1e-6 {
		if w < 1e-6 {
			sx = 0
		} else {
			sy = 0
		}
		return corridor{[4]point{a, b}, 2, length + leadCost(p, sx, sy) + leadCost(q, -sx, -sy)}
	}
	// 两端对不齐却又放不下一个有净距的直角时，必须继续外伸或换层。
	if min(w, h) < .5 {
		length += 1.5
	}
	// 两条相向的平行轨若错开不足两格，无论单肘还是折线，换道都要形成一对邻近直角。
	// 该项随间距连续减至零，单端无方向时不为未知接头预收费。
	if p.DX*q.DX < -.99 && sx*p.DX > 0 {
		length += max(0, 2-h) * .75
	}
	if p.DY*q.DY < -.99 && sy*p.DY > 0 {
		length += max(0, 2-w) * .75
	}
	hx, vy := leadCost(p, sx, 0), leadCost(p, 0, sy)
	rx, ry := leadCost(q, -sx, 0), leadCost(q, 0, -sy)
	// 沿切线相遇可直通。一个短肘的方向改变比顺次延伸两条对齐的干线更贵。
	hFirst := hx + ry
	t := point{b.x, a.y}
	if vFirst := vy + rx; vFirst < hFirst {
		hFirst, t = vFirst, point{a.x, b.y}
	}
	corner := 1. + hFirst
	best := corridor{[4]point{a, t, b}, 3, length + corner}
	if w >= 2 {
		e := 2. + hx + rx
		if h < 2 {
			e += 1.5
		}
		if e < corner {
			center := (a.x + b.x) / 2
			best = corridor{[4]point{a, {center, a.y}, {center, b.y}, b}, 4, length + e}
			corner = e
		}
	}
	if h >= 2 {
		e := 2. + vy + ry
		if w < 2 {
			e += 1.5
		}
		if e < corner {
			center := (a.y + b.y) / 2
			best = corridor{[4]point{a, {a.x, center}, {b.x, center}, b}, 4, length + e}
		}
	}
	return best
}

// span 职责：表示一段已有走廊的开区间；使用：同轨重线与垂直穿越估算；边界：端点接触不计贯穿。
type span struct {
	lo, hi, at float64
	horizontal bool
}

// segment 职责：把正交路的第 i 段转换成轴向区间；使用：仅在候选位置和已固定的区间之间做比较；边界：长度为零的区间无内部。
func (c *corridor) segment(i int) span {
	a, b := c.points[i-1], c.points[i]
	if math.Abs(a.x-b.x) < 1e-6 {
		return span{min(a.y, b.y), max(a.y, b.y), a.x, false}
	}
	return span{min(a.x, b.x), max(a.x, b.x), a.y, true}
}

// Board 职责：累计已落位接口之间优先使用的通廊；使用：后放工序优先避开前面的拥挤投影；边界：路线并未提交，不能据此拒绝可升降跨线的布局。
type Board struct {
	reserved []span
}

// Reserve 职责：保存已闭合的一条网边；使用：在两端位置确定后调用一次；边界：不登记空段。
func (b *Board) Reserve(l Link) {
	c := l.estimate(0, 0)
	for i := 1; i < c.n; i++ {
		s := c.segment(i)
		if s.hi > s.lo {
			b.reserved = append(b.reserved, s)
		}
	}
}

// Score 职责：合并出线、路长与共享空间的软代价；使用：评估一个单元相对原点的平移；边界：稠密大厂的交叉比较只看最近一批通廊，所有实际带段仍参与实物验收。
func (b *Board) Score(l Link, dx, dy float64) float64 {
	c := l.estimate(dx, dy)
	cost := c.cost
	if n := len(b.reserved); n > 0 {
		// 单次放置的交叉探测开销与全厂规模解耦。优先检查同一连通分量中新闭合的通道。
		const horizon = 16
		for i := 1; i < c.n; i++ {
			s := c.segment(i)
			for _, other := range b.reserved[max(0, n-horizon):] {
				if s.horizontal == other.horizontal {
					if math.Abs(s.at-other.at) < .5 {
						cost += max(0, min(s.hi, other.hi)-max(s.lo, other.lo))
					}
				} else if s.lo < other.at && other.at < s.hi && other.lo < s.at && s.at < other.hi {
					cost++
				}
			}
		}
	}
	if l.Weight > 0 {
		return l.Weight * cost
	}
	return cost
}

// Reset 职责：释放旧姿态的通道索引；使用：整组平移前重新登记固定边；边界：复用候选私有内存，不存储实体引用。
func (b *Board) Reset() { b.reserved = b.reserved[:0] }
