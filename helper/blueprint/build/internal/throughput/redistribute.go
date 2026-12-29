package throughput

// 文件职责：当等负荷和固定物料参考分配都无法通过时，仅按未完成流量的实际分界调整相关工序。
// 使用：求出机器分担候选后重新建图，从零核对所有物料。边界：不调整工序总量，不增加机器或设备容量，不采信残量图本身作为证明。

import (
	"context"
	"math/big"
)

// reachable 职责：标记失败流图中从源点仍能到达的节点。使用：忽略费用，复用当前图的队列。边界：找不到明确分界时放弃。
func (g *network) reachable() bool {
	if len(g.level) != len(g.head) || len(g.queue) < len(g.head) {
		return false
	}
	clear(g.level)
	g.level[g.source] = 1
	g.queue[0] = g.source
	tail := 1
	for k := 0; k < tail; k++ {
		for i := g.head[g.queue[k]]; i >= 0; i = g.edges[i].next {
			e := g.edges[i]
			if e.remaining <= 0 || g.level[e.to] != 0 {
				continue
			}
			if e.to == g.sink {
				return false
			}
			g.level[e.to] = 1
			g.queue[tail] = e.to
			tail++
		}
	}
	return tail > 1
}

// followCut 职责：识别跨越未满足需求分界的同配方机器组。使用：只同步受限一侧负荷会下降的物料比例，其他产线维持原分工。
// 边界：备选负荷来自各物料独立求流，仍须整图逐物料检查。所有值使用精确有理数，避免分流后舍入。
func (c *circuit) followCut(failed, relaxed *circuit, arcs []int) bool {
	if !failed.flow.reachable() {
		return false
	}
	adjusted := false
	for start := 0; start < len(c.groups); {
		end := start + 1
		for end < len(c.groups) && c.groups[end].line == c.groups[start].line {
			end++
		}
		choice := -1
		var reduction big.Rat
		for j := start; j < end; j++ {
			m := c.groups[j]
			var amount big.Rat
			var sum int64
			partial, valid := false, true
			for i := m.first; i < m.end; i++ {
				t := failed.terminals[i]
				chosen := relaxed.flow.edges[arcs[i]^1].remaining
				if chosen <= 0 {
					valid = false
					break
				}
				// 从源点能到达的供给、到不了的需求会放大割缺口。仅参考能减小该侧负荷的分配。
				if (failed.flow.level[t.node] != 0) == t.supply {
					amount.Add(&amount, t.rate)
					sum += chosen
				} else {
					partial = true
				}
			}
			if !valid || !partial || sum <= 0 {
				continue
			}
			amount.Sub(&amount, big.NewRat(sum, relaxed.scale))
			if amount.Cmp(&reduction) > 0 {
				reduction.Set(&amount)
				choice = j
			}
		}
		if choice >= 0 {
			ref := c.groups[choice]
			if !c.applyShares(relaxed, arcs, c.groups[start:end], ref) {
				return false
			}
			adjusted = true
		}
		start = end
	}
	return adjusted
}

// retryCuts 职责：在明确的未满足分界上尝试有限次工序内重分配。使用：全部常规分配失败时。边界：超时、不可行或争料风险时不交付改动。
func (c *circuit) retryCuts(ctx context.Context, list []device, relaxed *circuit, arcs []int, failed *circuit) (Estimate, bool) {
	for k := 0; k < 4 && ctx.Err() == nil; k++ {
		attempt := c.fork()
		copy(attempt.terminals, failed.terminals)
		if !attempt.followCut(failed, relaxed, arcs) {
			break
		}
		result, ok := attempt.direct(ctx, list, true)
		if ok {
			c.describeSplit(attempt)
			return result, true
		}
		failed = attempt
	}
	return Estimate{}, false
}
