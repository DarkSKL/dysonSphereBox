package build

// 文件职责：初排闭合全部供需边后，以整组刚体为变量重新评估接线方向和间距。
// 使用：在装配外部线路之前搜索可对齐端口的平移或四分之一转。
// 边界：既有物理跨组依赖冻结。外包、塔距与精确轮廓同步通过才提交；取消或失败恢复实体、臂端、朝向和接线说明。

import (
	"context"
	"math"
)

// conveyorSite 职责：保存可容纳一组独立机器的新姿态。使用：按同一局部目标比较。边界：转角相对当前姿态，平移在转动后施加。
type conveyorSite struct {
	delta vector
	turns int
	score float64
}

// conveyorAxes 职责：构造接线断点与轮廓对齐的有限候选。使用：每个轴同时保留原位、贴齐外包、真实端口共线与近距离避让。边界：量化到四分之一格并固定遍历顺序，避免全矩形扫描。
type conveyorAxes struct {
	a [28]float64
	n int
}

// add 职责：登记单个轴向对齐位置。使用：按四分之一格去重。边界：工作区满后保持先到候选。
func (s *conveyorAxes) add(x float64) {
	if s.n == len(s.a) {
		return
	}
	x = math.Round(x*4) * .25
	for _, y := range s.a[:s.n] {
		if x == y {
			return
		}
	}
	s.a[s.n] = x
	s.n++
}

// conveyorAxis 职责：加载当前单元相对原中心及固定轮廓的关键落点。使用：水平和垂直轴对称处理。边界：最后的端口对齐点由调用者加入。
func conveyorAxis(lo, hi, old, otherLow, otherHigh float64) conveyorAxes {
	var axis conveyorAxes
	for _, step := range [...]float64{0, -.25, .25, -.5, .5, -1, 1, -2, 2} {
		axis.add(old - (hi+lo)/2 + step)
	}
	for _, edge := range [...]float64{otherLow - lo, otherHigh - hi, otherLow - hi - 1, otherHigh - lo + 1} {
		axis.add(edge)
	}
	return axis
}

// currentRowTurns 职责：取独立单元的接线元数据。使用：四向轮廓构造。边界：没有单机口的附属组按自身实体方向构图。
func currentRowTurns(unit denseSpatialUnit) int {
	if unit.row != nil {
		return unit.row.quarterTurns
	}
	return 0
}

// refineConveyorPoses 职责：从连边已经闭合的全图逐一松开可旋转组件，优先减少端头折返。使用：初排定型后、厂界分配前。边界：受限工作量只影响候选探索，不改变终检规则。
// 逻辑流：1. 记录可移动成员和原始姿态 => 2. 双向扫描并试算四向轮廓 => 3. 只提交不减净空且不扩大包络的改进，失败时整组还原。
func (b *builder) refineConveyorPoses(ctx context.Context, units []denseSpatialUnit, p *productionPlacement, limit float64) (err error) {
	if p == nil || p.network == nil || len(units) < 2 || len(units) > 24 || b.polarFrame != nil {
		return nil
	}
	owner, pinned := b.exchangeUnitMembership(units)
	original := b.rememberNeighborPlacement(units)
	defer func() {
		if err != nil {
			original.restore(b)
		}
	}()
	index := &denseCompactIndex{dense: b.policy.density == densityDense, entries: make([]denseCompactIndexEntry, len(units)+1)}
	var outside []*placed
	for _, e := range b.all {
		if owner[e] < 0 {
			outside = append(outside, e)
		}
	}
	if len(outside) > 0 {
		c, e := b.denseSpatialContour(ctx, denseSpatialUnit{entities: outside}, 0)
		if e != nil {
			return e
		}
		index.replace(len(units), c)
	}
	for i, unit := range units {
		c, e := b.denseSpatialContour(ctx, unit, currentRowTurns(unit))
		if e != nil {
			return e
		}
		index.replace(i, c)
	}
	for sweep := 0; sweep < 2; sweep++ {
		changed := false
		for step := range units {
			i := step
			if sweep == 0 {
				i = len(units) - 1 - step
			}
			unit := units[i]
			if pinned[i] || len(unit.entities) == 0 || unit.bent || len(unit.rows) > 1 || len(p.wires[i])+len(p.boundary[i]) == 0 {
				continue
			}
			var fixed []*placed
			var towers, stations []*placed
			for _, e := range b.all {
				if owner[e] != i {
					fixed = append(fixed, e)
				}
				if surfaceIsStation(e.record.ItemID) {
					if owner[e] == i {
						towers = append(towers, e)
					} else {
						stations = append(stations, e)
					}
				}
			}
			if len(fixed) == 0 {
				continue
			}
			oldLow, oldHigh := bounds(unit.entities)
			restLow, restHigh := bounds(fixed)
			low, high := bounds(b.all)
			p.prepareTranslation(i, low.x, owner, p.wires[i])
			shape, area := b.denseCompactObjective(low, high)
			scale := math.Sqrt(area)
			best := conveyorSite{score: shape + scale*p.network.score(0, 0, low.x)}
			for turns := 0; turns < 4; turns++ {
				if e := ctx.Err(); e != nil {
					return e
				}
				if turns != 0 {
					rotatePlacedQuarter(unit.entities, 1)
				}
				p.prepareWireCosts(i, p.wires[i])
				c, e := b.denseSpatialContour(ctx, unit, (currentRowTurns(unit)+turns)%4)
				if e != nil {
					return e
				}
				own := compactContourBounds(c)
				a, z := bounds(unit.entities)
				xs := conveyorAxis(a.x, z.x, (oldLow.x+oldHigh.x)/2, restLow.x, restHigh.x)
				ys := conveyorAxis(a.y, z.y, (oldLow.y+oldHigh.y)/2, restLow.y, restHigh.y)
				for _, link := range p.network.links {
					for _, gap := range [...]float64{0, 1, 2} {
						xs.add(link.Fixed.X - link.Moving.X + gap*link.Fixed.DX)
						ys.add(link.Fixed.Y - link.Moving.Y + gap*link.Fixed.DY)
					}
				}
				for _, v := range p.boundary[i] {
					xs.add(restLow.x - v.head.a.x)
					for _, q := range p.network.boundary {
						ys.add(q.y - v.head.a.y - 1)
						ys.add(q.y - v.head.a.y + 1)
					}
				}
				for _, x := range xs.a[:xs.n] {
					for _, y := range ys.a[:ys.n] {
						x0, y0 := min(restLow.x, a.x+x), min(restLow.y, a.y+y)
						x1, y1 := max(restHigh.x, z.x+x), max(restHigh.y, z.y+y)
						if y1-y0+1 > max(limit, high.y-low.y+1)+1e-6 {
							continue
						}
						s, r := b.denseCompactObjective(vector{x: x0, y: y0}, vector{x: x1, y: y1})
						if r > area || s > shape+1e-6 {
							continue
						}
						score := s + scale*p.network.score(x, y, x0)
						if score >= best.score-1e-6 {
							continue
						}
						d := vector{x: x, y: y}
						if stationPlacementClear(towers, stations, d) && index.fitsPose(ctx, i, own, c, x, y) {
							best = conveyorSite{d, turns, score}
						}
					}
				}
			}
			rotatePlacedQuarter(unit.entities, 1+best.turns)
			if best.turns == 0 && best.delta == (vector{}) {
				continue
			}
			shift(unit.entities, best.delta.x, best.delta.y, 0)
			for _, row := range unit.transportRows() {
				row.quarterTurns = (row.quarterTurns + best.turns) % 4
			}
			c, e := b.denseSpatialContour(ctx, unit, currentRowTurns(unit))
			if e != nil {
				return e
			}
			index.replace(i, c)
			changed = true
		}
		if !changed {
			break
		}
	}
	return ctx.Err()
}
