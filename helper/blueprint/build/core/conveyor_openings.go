package build

// 文件职责：在多个机排竞争同一批原料入口时，先分配端口外第一段斜坡或直道。
// 使用：限坡模式下机排位置已定、主路尚未落位时。边界：只考察端口近处，不添加实体。密铺的占位建议在端口启用时撤销。

import (
	"math"
	"sort"
)

// repeatedDeliveryEntries 职责：判断外供是否同时挤占多个多路进料的机排。
// 使用：送料口达到四个平面方向且重复出现时才枚举接头。边界：共用同一排的多条物流边只记一次。
func repeatedDeliveryEntries(routes []*transportRoute) bool {
	var first *transportRow
	for _, r := range routes {
		if r == nil || r.from != nil || r.to == nil || len(r.to.inputs) < 4 {
			continue
		}
		if first != nil && first != r.to {
			return true
		}
		first = r.to
	}
	return false
}

// rampOpenings 职责：按实物带头跟踪尚未启用的入口。使用：每个端口最多登记一段连续的占位编号。
// 边界：编号属于这一张候选的局部索引。相同端口第一次使用后即不再有额外避让。
type rampOpenings map[*placed][2]int

// release 职责：清除已经轮到的入口建议。使用：连线前释放起点和终点。边界：重复调用、空表及不在表内的端口不改变任何实物占位。
func (h rampOpenings) release(c *conveyorOccupancy, p *placed) {
	if ids, ok := h[p]; ok {
		for j := ids[0]; j < ids[1]; j++ {
			c.releaseJoin(j)
		}
		delete(h, p)
	}
}

// reserveDeliveryOpenings 职责：在入料和出料的实物接头之间分配第一段通道。
// 使用：可达出口少的先选，优先沿原端口切线直伸。边界：只使用原净空、等级、坡度均已通过的短段，保留共享端点的通行权。
func (env *transportEnvironment) reserveDeliveryOpenings(routes []*transportRoute) (access rampOpenings) {
	type need struct {
		src, dst, self *placed
		entries        []denseRoutePortal
	}
	pending := []need{}
	used := map[*placed]bool{}
	for _, r := range routes {
		a, b := r.transportSource(), r.end
		if a == nil || b == nil || r.priorityInput != nil || r.foundryTap || r.foundryOverflow || r.trunkContinuation {
			continue
		}
		for i, point := range []*placed{a, b} {
			if used[point] {
				continue
			}
			used[point] = true
			step := vector{x: -1}
			if i == 0 && r.from == nil {
				step = denseExternalStep(r)
			} else if i == 0 && r.from != nil {
				step = denseRotateVector(step, r.from.quarterTurns)
			} else if i == 1 && r.to != nil {
				step = denseRotateVector(step, r.to.quarterTurns)
			}
			step = env.densePorts.outward(point, step, i == 0)
			entries := env.densePortals(point, a, b, step, i == 0, false, point.a.z+1)
			if env.densePorts.largeWorkload {
				for k := range entries {
					entry := &entries[k]
					entry.points = env.traceRamp(entry.points, a, b)
					entry.cost = entry.cost - 2*(entry.points[len(entry.points)-1].z-point.a.z)
				}
			}
			if len(entries) == 0 {
				continue
			}
			sort.SliceStable(entries, func(i, j int) bool {
				score := func(p denseRoutePortal) float64 {
					u, v := p.points[0], p.points[1]
					adv := (v.x-u.x)*step.x + (v.y-u.y)*step.y
					return p.cost + math.Max(0, 1-adv)*2
				}
				return score(entries[i]) < score(entries[j])
			})
			pending = append(pending, need{a, b, point, entries})
		}
	}
	sort.SliceStable(pending, func(i, j int) bool { return len(pending[i].entries) < len(pending[j].entries) })
	for _, v := range pending {
		for _, entry := range v.entries {
			valid := true
			for j := 1; j < len(entry.points); j++ {
				if !env.reservedSpanClear(entry.points[j-1], entry.points[j], v.src, v.dst) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			for j := 1; j < len(entry.points); j++ {
				if c := env.densePorts.crossings; c != nil && c.bins != nil && !env.densePorts.strictBelts {
					if access == nil {
						access = make(rampOpenings)
						c.firstRamp = len(c.lines)
					}
					a, b := entry.points[j-1], entry.points[j]
					if a.z >= v.self.a.z+2 {
						break
					}
					ids, seen := access[v.self]
					if !seen {
						ids[0] = len(c.lines)
					}
					c.register(conveyorLine(a, b))
					c.endRamp = len(c.lines)
					ids[1] = c.endRamp
					access[v.self] = ids
				} else {
					env.reserveTransportSpan(entry.points[j-1], entry.points[j], v.self)
				}
				if !env.densePorts.largeWorkload {
					break
				}
			}
			break
		}
	}
	return
}

// traceRamp 职责：给大型多排工厂的端点找一条短缓坡。
// 使用：从已验过的接头出发，同高度收益时优先直行。边界：只探首四步、最多抬高两层，遇到阻挡保留原接头。正式寻路仍逐段验证。
func (env *transportEnvironment) traceRamp(path []vector, source, target *placed) []vector {
	if len(path) < 2 {
		return path
	}
	out := path[:len(path):len(path)]
	best := out
	score := 0.
	var visit func([]vector, float64)
	visit = func(route []vector, cost float64) {
		p := route[len(route)-1]
		launch := p.z - out[0].z - cost
		if launch > score {
			best = append([]vector(nil), route...)
			score = launch
		}
		if p.z >= out[0].z+2 || len(route) > 4 || cost >= 1 {
			return
		}
		before := route[len(route)-2]
		for _, d := range gradeNeighborOffsets[4:8] {
			n := vector{p.x + d.x, p.y + d.y, p.z + d.z}
			if gradeJoinReturns(before, p, n) || n.x < env.minimum.x || n.x > env.maximum.x || n.y < env.minimum.y || n.y > env.maximum.y || n.z > env.routeHeightLimit(n, source, target) {
				continue
			}
			if !env.densePorts.nodeClear(n, nil) || !env.denseTransportStepClear(p, n) || !env.reservedSpanClear(p, n, source, target) {
				continue
			}
			extra := 0.
			if d.x != 0 && before.x == p.x || d.y != 0 && before.y == p.y {
				extra = 0.2
			}
			visit(append(route, n), cost+extra)
			if score >= 2-cost {
				return
			}
		}
	}
	visit(out, 0)
	return best
}
