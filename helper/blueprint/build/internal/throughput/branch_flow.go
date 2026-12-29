package throughput

// 文件职责：对大图中没有可选分流路径的物料树，在整数容量单位下直接核对全网守恒。
// 使用：成品余量复核中先从固定流量的外口、机器和独立支路消元。
// 边界：不猜测有环图的分配。不能安全决定时保留原残量，仍可执行通用求流。

import (
	"context"
	"math"
)

// branchNode 职责：记录尚未消去的物料邻边与本点净供给。使用：正反边对共用一个偶数编号。
// 边界：只在剩一条边时把异或值当成真实索引，同端点多条边不能提前消去。
type branchNode struct {
	// degree 职责：记录未消去的内边数。使用：等于一时入队。边界：不计固定源汇。
	degree int
	// remaining 职责：保存相邻边号的异或值。使用：消去边时再次异或。边界：仅在只剩一边时解读。
	remaining int
	// supply 职责：保存应流出的净值。使用：消去叶子后更新相邻节点。边界：只用有符号容量单位。
	supply int64
}

// addSupply 职责：无损累加固定端及已证实支路的收支。使用：每次消去前检查。
// 边界：刻意保留可取相反数的区间，越界交还原有通用算法。
func (u *branchNode) addSupply(n int64) bool {
	if n > 0 && u.supply > math.MaxInt64-n || n < 0 && u.supply < -math.MaxInt64-n {
		return false
	}
	u.supply += n
	return true
}

// branchFlow 职责：在各外口与生产端均必须满额的前提下，直接求得树形物料网唯一可行流。
// 使用：先移除指定源汇流量，按叶子净供给确定相邻有向边，直到每个分量独立守恒。第二返回值为假表示交还通用求流。
// 边界：只有全部消去并成功时才发布残量。遇到候选换档、已用弧、环或取消，调用方沿用完整求解。
// 逻辑流：登记各点已知收支，逐叶核对方向和容量，最后一次性写入每条边。
func (g *network) branchFlow(ctx context.Context) (feasible, decided bool) {
	if ctx.Err() != nil || g.head[g.source] < 0 || g.head[g.sink] < 0 {
		return false, false
	}
	levels := make([]branchNode, len(g.head))
	values := make([]int64, len(g.edges)/2)
	open := 0
	for i := 0; i < len(g.edges); i += 2 {
		if i&4095 == 0 && ctx.Err() != nil {
			return false, false
		}
		e, r := g.edges[i], g.edges[i+1]
		a, b := r.to, e.to
		if e.cost != 0 || r.cost != 0 || r.remaining != 0 || e.remaining < 0 || a == b || a == g.sink || b == g.source {
			return false, false
		}
		switch {
		case a == g.source:
			if b == g.sink || !levels[b].addSupply(e.remaining) {
				return false, false
			}
			values[i/2] = e.remaining
		case b == g.sink:
			if !levels[a].addSupply(-e.remaining) {
				return false, false
			}
			values[i/2] = e.remaining
		default:
			levels[a].degree++
			levels[a].remaining ^= i
			levels[b].degree++
			levels[b].remaining ^= i
			open++
		}
	}
	queue := make([]int, 0, len(levels))
	for i, u := range levels {
		if i&4095 == 0 && ctx.Err() != nil {
			return false, false
		}
		if u.degree == 0 && u.supply != 0 {
			return false, true
		}
		if u.degree == 1 {
			queue = append(queue, i)
		}
	}
	for h := 0; h < len(queue); h++ {
		if h&2047 == 0 && ctx.Err() != nil {
			return false, false
		}
		u := queue[h]
		leaf := &levels[u]
		if leaf.degree == 0 {
			continue
		}
		i, load := leaf.remaining, leaf.supply
		v := g.edges[i].to
		if v == u {
			v = g.edges[i+1].to
			load = -load
		}
		if load < 0 || load > g.edges[i].remaining {
			return false, true
		}
		values[i/2] = load
		open--
		leaf.degree = 0
		other := &levels[v]
		if !other.addSupply(leaf.supply) {
			return false, false
		}
		other.degree--
		other.remaining ^= i
		if other.degree == 0 && other.supply != 0 {
			return false, true
		}
		if other.degree == 1 {
			queue = append(queue, v)
		}
	}
	if open != 0 || ctx.Err() != nil {
		return false, false
	}
	for i, f := range values {
		g.edges[2*i].remaining -= f
		g.edges[2*i+1].remaining = f
	}
	return true, true
}
