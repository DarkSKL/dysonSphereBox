package build

// 文件职责：按实际输出引用恢复有向带链，消除多条逻辑物料线复用同一条实物带带来的重复计数。
// 使用：终检阶段冻结转向、升降和紧邻折返的可比较成本。
// 边界：不推断分拣器、四向分流器或不同编码区域之间的平面来向。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/planning/conveyor"
	"context"
	"math"
)

// conveyorPoint 职责：读同一区域内的局部格坐标；使用：变向评估；边界：不作为米制长度。
func conveyorPoint(b *blueprint.Building) vector {
	p := b.LocalOffset
	return vector{float64(p.X), float64(p.Y), float64(p.Z)}
}

// conveyorNode 职责：压缩表示唯一前驱和可见边界。使用：按记录下标直接寻址。边界：前驱为 0 表示无入边，负数为汇合，正数减 1 得唯一前驱。
type conveyorNode struct {
	previous                    int32
	serviced, visited, measured bool
}

// conveyorGraph 职责：统一恢复带图及分拣器的真实取放宿主。使用：同区内的带链和厂界接驳都以输出引用为准。边界：不把货物清单中的多份流量建成平行物理边。
type conveyorGraph struct {
	records []blueprint.Building
	nodes   []conveyorNode
}

// next 职责：沿同区实物出边前进。使用：第一次扫描及整链计量。边界：设备、跨区连接与缺失出边均终止本区路径。
func (g conveyorGraph) next(i int) int {
	r := &g.records[i]
	j := int(r.OutputObjIdx)
	if j < 0 || j >= len(g.records) || !surfaceIsBelt(g.records[j].ItemID) || r.AreaIndex != g.records[j].AreaIndex {
		return -1
	}
	return j
}

// indexConveyors 职责：建立本轮定稿的唯一前驱索引。使用：只允许已完成连续编号的蓝图。边界：任何取放动作都能结束外接口的自由延伸区间。
func indexConveyors(ctx context.Context, records []blueprint.Building) (conveyorGraph, error) {
	g := conveyorGraph{records, make([]conveyorNode, len(records))}
	done := ctx.Done()
	for i := range records {
		if i&255 == 0 && generationCancelled(done) {
			return conveyorGraph{}, ctx.Err()
		}
		r := &records[i]
		if r.Index != int32(i) {
			return conveyorGraph{}, &blueprint.Error{Code: "GEN_E_FINAL_SNAPSHOT", Message: "带路度量需要按最终实体编号排列的几何快照"}
		}
		if regionIsInserter(r.ItemID) {
			for _, n := range [...]int32{r.InputObjIdx, r.OutputObjIdx} {
				if n >= 0 && int(n) < len(g.nodes) {
					g.nodes[n].serviced = true
				}
			}
		}
		if !surfaceIsBelt(r.ItemID) {
			g.nodes[i].visited = true
			continue
		}
		if j := g.next(i); j >= 0 {
			p := &g.nodes[j].previous
			if *p == 0 {
				*p = int32(i + 1)
			} else {
				*p = -1
			}
		}
	}
	return g, nil
}

// follow 职责：计量从带头或汇流点出发的极大有向链。使用：纯闭环先空走一圈建立方向历史，再计一圈。边界：一个物理段只计一次，汇流处计入各支路相对于共同出口的转角，出口升降仅由主线计入。
func (g conveyorGraph) follow(ctx context.Context, start int, ring bool, totals *conveyorMotion, m *LayoutMetrics) error {
	var state conveyorBearing
	var run diagonalRun
	begin := 1
	if ring {
		begin = 0
	}
	done := ctx.Done()
	advance := func(a, b vector, index int, dest *conveyorMotion) {
		prior, returns := totals.Reversals, totals.NarrowReturns
		state.advance(a, b, dest)
		if prior == 0 && totals.Reversals > 0 {
			m.BeltReversalIndex = index
		}
		if returns == 0 && totals.NarrowReturns > 0 {
			m.BeltReturnIndex = index
		}
	}
	for pass := begin; pass < 2; pass++ {
		dest := totals
		if pass == 0 {
			dest = nil
		}
		for i, steps := start, 0; ; steps++ {
			if steps&255 == 255 && generationCancelled(done) {
				return ctx.Err()
			}
			if pass == 1 {
				g.nodes[i].visited = true
			}
			j := g.next(i)
			if j < 0 {
				break
			}
			a, b := conveyorPoint(&g.records[i]), conveyorPoint(&g.records[j])
			if dest != nil {
				run.measure(a, b, i, m)
			}
			advance(a, b, i, dest)
			if g.nodes[j].previous < 0 {
				if k := g.next(j); k >= 0 {
					before, after := conveyorPoint(&g.records[j]), conveyorPoint(&g.records[k])
					after.z = before.z
					advance(before, after, j, dest)
				}
				break
			}
			if j == start || g.nodes[j].visited {
				break
			}
			i = j
		}
	}
	return nil
}

// measureConveyorChains 职责：按真实输出关系逐段统计。使用：先从端口和汇合点遍历，再处理无首点的环。边界：剪枝调用可省略端口，剩余项均非负。
// 逻辑流：1. 建立唯一前驱和取放索引 => 2. 先从端口或汇流点扫到下一个接点，再扫闭环 => 3. 单独核算首末服务点之外的厂界接驳。
func measureConveyorChains(ctx context.Context, records []blueprint.Building, ports []BoundaryPort, m *LayoutMetrics) error {
	g, err := indexConveyors(ctx, records)
	if err != nil {
		return err
	}
	m.BeltReversalIndex, m.BeltReturnIndex, m.BeltDiagonalIndex = 0, 0, 0
	m.BeltAxisMeasured = false
	m.BeltDiagonalRuns, m.BeltDiagonalLongest = 0, 0
	m.BeltDiagonalEdges, m.BeltDiagonalGrid, m.conveyorEffort = 0, 0, 0
	var totals conveyorMotion
	done := ctx.Done()
	for pass := 0; pass < 2; pass++ {
		for start := range g.nodes {
			if start&255 == 0 && generationCancelled(done) {
				return ctx.Err()
			}
			node := &g.nodes[start]
			if node.visited || pass == 0 && node.previous > 0 {
				continue
			}
			if err := g.follow(ctx, start, pass == 1, &totals, m); err != nil {
				return err
			}
		}
	}
	m.BeltGeometryMeasured, m.BeltAxisMeasured = true, true
	m.BeltNarrowReturns = totals.NarrowReturns
	m.BeltDiagonalLongest = math.Round(m.BeltDiagonalLongest*10000) / 10000
	m.BeltDiagonalGrid = math.Round(m.BeltDiagonalGrid*10000) / 10000
	m.BeltTurns, m.BeltTightTurns, m.BeltReversals = totals.Turns, totals.TightTurns, totals.Reversals
	m.BeltLifts, m.BeltLiftReversals = totals.Lifts, totals.LiftReversals
	m.conveyorEffort += (float64(m.BeltCount)+m.TotalBeltLengthMeters*5/(2*math.Pi))/2 + 2*totals.penalty()
	return g.measureAccess(ctx, ports, m)
}

// conveyorAreaCost 职责：以单调有界的交通成本修正等价面积；使用：统一定稿比较和下界；边界：原始面积、实际米数、验收与设施优先级保持独立。
func conveyorAreaCost(m LayoutMetrics) float64 {
	a, w := m.EnvelopeArea, m.conveyorEffort
	if a <= 0 || w <= 0 {
		return 0
	}
	return math.Sqrt(a*(a+w)) - a
}

// measureConveyorContacts 职责：只从最终实体的输出编号恢复同区接触；使用：实物带段逐对去重；边界：这是静态投影，不把投影交点直接当作硬碰撞。
func measureConveyorContacts(ctx context.Context, records []blueprint.Building, m *LayoutMetrics) error {
	m.BeltContactIndex, m.BeltContactPeer, m.BeltCrossings, m.BeltVerticalContacts, m.BeltOverlapGrid = 0, 0, 0, 0, 0
	if m.BeltCount < 2 {
		return nil
	}
	tracks := make([]conveyor.Track, len(records))
	done := ctx.Done()
	for i := range records {
		if i&255 == 0 && generationCancelled(done) {
			return ctx.Err()
		}
		r := &records[i]
		if !surfaceIsBelt(r.ItemID) {
			tracks[i].Next = -1
			continue
		}
		n := int(r.OutputObjIdx)
		if n < 0 || n >= len(records) || !surfaceIsBelt(records[n].ItemID) {
			n = -1
		}
		p := r.LocalOffset
		tracks[i] = conveyor.Track{X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z), Area: r.AreaIndex, Next: n}
	}
	c, err := conveyor.Inspect(ctx, tracks)
	if err != nil {
		return err
	}
	m.BeltContactIndex, m.BeltContactPeer, m.BeltVerticalContacts = c.First, c.Second, c.Vertical
	m.BeltCrossings, m.BeltOverlapGrid = c.Crossings, math.Round(c.Overlap*10000)/10000
	m.conveyorEffort += 16*float64(c.Crossings+c.Vertical) + 24*m.BeltOverlapGrid
	return nil
}
