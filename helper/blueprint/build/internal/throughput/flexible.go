package throughput

// 文件职责：识别机器取整后可以机动分配的负荷，减少无必要的带爪升级。
// 使用：先独立放宽各物料在同一工序的分担，再用一致的逐机配比复验。边界：松弛流本身绝不作为可交付的改造方案。

import (
	"context"
	"math/big"
	"slices"
)

// loadGroup 职责：描述同一工序、同种物料在地面机组上的需求。使用：同工序不同组按相同机序排列。边界：任何机组都不得超过装机能力。
type loadGroup struct {
	first, end, line int
	total, margin    *big.Rat
}

// fork 职责：创建一次独立试算的流图。使用：共用已冻结的记录和连接。边界：不共享可变残量或终端配额。
func (c *circuit) fork() *circuit {
	trial := *c
	trial.flow = &network{source: c.flow.source, sink: c.flow.sink, head: slices.Clone(c.flow.head), edges: slices.Clone(c.flow.edges)}
	trial.terminals = slices.Clone(c.terminals)
	return &trial
}

// relaxed 职责：给每组增加固定总量节点，允许同一物料在机器间分配。使用：若这种放宽也必须升级，则原图不可能达到余量目标。边界：只据此剪枝和建议负荷。
func (c *circuit) relaxed(ctx context.Context, list []device) ([]int, Estimate, bool) {
	arcs := make([]int, len(c.terminals))
	subset := make([]terminal, 0, len(c.terminals))
	start := 0
	for _, m := range c.groups {
		subset = append(subset, c.terminals[start:m.first]...)
		subset = append(subset, terminal{c.flow.node(), c.terminals[m.first].supply, m.total})
		start = m.end
		for i := m.first; i < m.end; i++ {
			t := &c.terminals[i]
			t.rate = new(big.Rat).Mul(t.rate, m.margin)
			if !c.include(t.rate) {
				return nil, Estimate{}, false
			}
		}
	}
	subset = append(subset, c.terminals[start:]...)
	for _, t := range subset {
		if !c.include(t.rate) {
			return nil, Estimate{}, false
		}
	}
	start = 0
	for j, m := range c.groups {
		for i := m.first; i < m.end; i++ {
			t := c.terminals[i]
			a, b := subset[m.first-start+j].node, t.node
			if !t.supply {
				a, b = b, a
			}
			limit := c.units(t.rate)
			if limit <= 0 {
				return nil, Estimate{}, false
			}
			arcs[i] = c.flow.add(a, b, limit, 0)
		}
		start += m.end - m.first
	}
	c.terminals = subset
	e, ok := c.direct(ctx, list, false)
	return arcs, e, ok
}

// distribute 职责：把一路物料的分担比例同步到整条工序。使用：逐机复原每个配方的所有输入和输出。边界：保持原工序总量和机器上下界。
func (c *circuit) distribute(relaxed *circuit, arcs []int, pick int) bool {
	for start := 0; start < len(c.groups); {
		end := start + 1
		for end < len(c.groups) && c.groups[end].line == c.groups[start].line {
			end++
		}
		best := start
		for j := start + 1; j < end; j++ {
			if c.groups[j].total.Cmp(c.groups[best].total) > 0 {
				best = j
			}
		}
		ref := c.groups[start+(best-start+pick)%(end-start)]
		if !c.applyShares(relaxed, arcs, c.groups[start:end], ref) {
			return false
		}
		start = end
	}
	return true
}

// applyShares 职责：将选中一组的每台份额同步到整个工序。使用：固定次序试算和瓶颈重分配共用。边界：所有物料保持原总量且每台使用相同配比。
func (c *circuit) applyShares(relaxed *circuit, arcs []int, groups []loadGroup, ref loadGroup) bool {
	total := relaxed.units(ref.total)
	if total <= 0 {
		return false
	}
	for i := ref.first; i < ref.end; i++ {
		share := relaxed.flow.edges[arcs[i]^1].remaining
		if share <= 0 {
			return false
		}
		r := big.NewRat(share, total)
		for _, m := range groups {
			t := &c.terminals[m.first+i-ref.first]
			t.rate = new(big.Rat).Mul(m.total, r)
		}
	}
	return true
}

// flexible 职责：在必要升档的布局上比较等负荷与分流建议。使用：总量相同的多个一致分配。边界：若无法证明原档不足，保留既有配置。
func (c *circuit) flexible(ctx context.Context, list []device, allowChanges bool) (Estimate, bool) {
	// 复核只问已有运力是否足够。常见的等负荷一旦通过，不再建立逐物料的松弛图。
	var failed *circuit
	var best Estimate
	var found bool
	if !allowChanges {
		failed = c.fork()
		best, found = failed.direct(ctx, list, true)
		if found || ctx.Err() != nil {
			return best, found
		}
	}
	relaxed := c.fork()
	arcs, coarse, ok := relaxed.relaxed(ctx, list)
	if !ok || (allowChanges && len(coarse.Changes) == 0 && !c.coupledArmShortfall(ctx, relaxed.flow, arcs)) {
		return Estimate{}, false
	}
	if allowChanges {
		failed = c.fork()
		best, found = failed.direct(ctx, list, true)
	}
	for i := 0; i < 3 && ctx.Err() == nil; i++ {
		if found && len(best.Changes) <= len(coarse.Changes) {
			break
		}
		trial := c.fork()
		if !trial.distribute(relaxed, arcs, i) {
			continue
		}
		e, ok := trial.direct(ctx, list, true)
		if ok && !allowChanges {
			c.describeSplit(trial)
			return e, true
		}
		if ok && (!found || len(e.Changes) < len(best.Changes) || len(e.Changes) == len(best.Changes) && e.Extra < best.Extra) {
			best, found = e, true
		}
	}
	if !found && (c.reserve == nil || len(c.reserve.Changes) == 0) {
		return c.retryCuts(ctx, list, relaxed, arcs, failed)
	}
	return best, found
}
