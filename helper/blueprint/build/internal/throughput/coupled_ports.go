package throughput

// 文件职责：核对同一台机器各物料按相同比例运行时，原档分拣器是否必然缺少运输余量。
// 使用：只有按物料独立分配后没有升档建议的候选需要补证。边界：不参与报表或验收，不能根据搜索超时宣布原图不足。

import (
	"context"
	"math/bits"
	"slices"
)

// armUpperBound 职责：用已求解的松弛图还原一个机口的原档最大可用流量。
// 使用：同一机口的并联臂累加，排除升档弧和分组弧。边界：假设所有原档臂均能满载，仅给出上界。
func (g *network) armUpperBound(node, groupArc int) (base, full int64) {
	full = g.edges[groupArc].remaining + g.edges[groupArc^1].remaining
	for j := g.head[node]; j >= 0; j = g.edges[j].next {
		if j&^1 == groupArc || g.edges[j].cost != 0 {
			continue
		}
		capacity := g.edges[j].remaining + g.edges[j^1].remaining
		if capacity >= full-base {
			return full, full
		}
		base += capacity
	}
	return base, full
}

// coupledLimit 职责：将一个机口的负荷上界折算到同台机器的另一物料。
// 使用：0 < base < full，按相同满载比例缩放。边界：用双字长算乘积，向上取整只会放宽这一必要条件。
func coupledLimit(base, full, other int64) int64 {
	hi, lo := bits.Mul64(uint64(base), uint64(other))
	q, r := bits.Div64(hi, lo, uint64(full))
	if r != 0 {
		q++
	}
	return int64(q)
}

// coupledArmShortfall 职责：识别进料、出料各自可行但无法在同一台机器上同步实现的负荷。
// 使用：只收紧已越过上界的松弛弧，再从零流复核原档。边界：残量图没有增广路且存在未满足的需求，才允许进入正常升档建议，实际建议仍需逐机同配比复算。
// 逻辑流：1. 按同机索引比较物料上界 => 2. 首个越界时复制残量，不修改原分配 => 3. 核实原档是否存在分离供需的割。
func (c *circuit) coupledArmShortfall(ctx context.Context, g *network, arcs []int) bool {
	var probe *network
	for start := 0; start < len(c.groups); {
		end := start + 1
		for end < len(c.groups) && c.groups[end].line == c.groups[start].line {
			end++
		}
		groups := c.groups[start:end]
		start = end
		if len(groups) < 2 {
			continue
		}
		if ctx.Err() != nil {
			return false
		}
		for _, group := range groups {
			for i := group.first; i < group.end; i++ {
				base, full := g.armUpperBound(c.terminals[i].node, arcs[i])
				if base == full || base <= 0 {
					continue
				}
				for _, peer := range groups {
					if group.first == peer.first || group.end-group.first != peer.end-peer.first {
						continue
					}
					arc := arcs[peer.first+i-group.first]
					used := g.edges[arc^1].remaining
					limit := coupledLimit(base, full, g.edges[arc].remaining+used)
					if used <= limit {
						continue
					}
					if probe == nil {
						probe = &network{head: g.head, source: g.source, sink: g.sink, edges: slices.Clone(g.edges)}
						for j := 0; j < len(probe.edges); j += 2 {
							e := &probe.edges[j]
							e.remaining += probe.edges[j+1].remaining
							if e.cost != 0 {
								e.remaining = 0
							}
							probe.edges[j+1].remaining = 0
						}
					}
					probe.edges[arc].remaining = min(probe.edges[arc].remaining, limit)
				}
			}
		}
	}
	if probe == nil || ctx.Err() != nil {
		return false
	}
	_, ok := probe.solve(ctx)
	return !ok && ctx.Err() == nil && !probe.balanced() && !probe.layers(false)
}
