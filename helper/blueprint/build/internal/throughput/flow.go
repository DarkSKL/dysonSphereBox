package throughput

// 文件职责：在固定产线负荷、固定外口的有向网络上检查同时可行的带爪流量。
// 使用：先走现有容量，再走逐件升档的增量容量。边界：只做有限整数流搜索，不推断实际调度或最优改造费用。

import (
	"context"
	"math"
)

// arc 职责：保存一段残量及链表位置。使用：正反边相邻，反边余量即正向流量。边界：加档成本仅用于挑选增广路。
type arc struct {
	to, next  int
	remaining int64
	cost      int
}

// network 职责：在单次评估内复用分层图、队列和当前弧。使用：每个物品网独立连接同一源汇。边界：不跨候选共享残量。
type network struct {
	head, level, current, queue, dist []int
	edges                             []arc
	source, sink                      int
	// scans 职责：约束总访问量。使用：每轮增广检查。边界：超出预算放弃，不交付部分流。
	scans int
}

// newNetwork 职责：预留双向残量图。使用：两端编号零、一。边界：容量未写入前不可求流。
func newNetwork(n int) *network {
	g := &network{head: make([]int, 0, 2*n+2), edges: make([]arc, 0, 4*n)}
	g.source = g.node()
	g.sink = g.node()
	return g
}

// node 职责：分配单物料结点。使用：带的入口、出口分开。边界：不同物料不能共用。
func (g *network) node() int {
	i := len(g.head)
	g.head = append(g.head, -1)
	return i
}

// add 职责：成对保存给定流向与反向撤销弧。使用：修改余量时按编号异或一取反向。边界：逆向不代表实际机器能倒送。
func (g *network) add(a, b int, capacity int64, cost int) int {
	i := len(g.edges)
	g.edges = append(g.edges, arc{b, g.head[a], capacity, cost}, arc{a, g.head[b], 0, 0})
	g.head[a], g.head[b] = i, i+1
	return i
}

// price 职责：按尚需经过的加档弧条数确定优先级。使用：0/1 双端队列允许撤回旧流。边界：优先少动设备，不承诺整数规划的全局最少件数。
func (g *network) price() bool {
	n := len(g.head)
	for i := range g.dist {
		g.dist[i] = n
	}
	g.dist[g.source] = 0
	// 零一边权下每个节点最多入队两次，左右两侧各预留两倍节点数。
	l, r := 2*n, 2*n+1
	g.queue[l] = g.source
	for l < r {
		u := g.queue[l]
		l++
		if g.dist[u] > g.dist[g.sink] {
			continue
		}
		for i := g.head[u]; i >= 0; i = g.edges[i].next {
			g.scans++
			e := g.edges[i]
			d := g.dist[u] + e.cost
			if e.remaining == 0 || d >= g.dist[e.to] {
				continue
			}
			g.dist[e.to] = d
			if e.cost == 0 {
				l--
				g.queue[l] = e.to
			} else {
				g.queue[r] = e.to
				r++
			}
		}
	}
	return g.dist[g.sink] < n
}

// layers 职责：只在当前允许的增广路上分层。使用：首次只走原容量，后续按最低新增代价。边界：未发现汇点时不改流量。
func (g *network) layers(paid bool) bool {
	clear(g.level)
	g.level[g.source] = 1
	g.queue[0] = g.source
	r := 1
	for l := 0; l < r; l++ {
		u := g.queue[l]
		for i := g.head[u]; i >= 0; i = g.edges[i].next {
			g.scans++
			e := g.edges[i]
			if e.remaining == 0 || g.level[e.to] != 0 || (!paid && e.cost != 0) || (paid && g.dist[e.to] != g.dist[u]+e.cost) {
				continue
			}
			g.level[e.to] = g.level[u] + 1
			if e.to == g.sink {
				return true
			}
			g.queue[r] = e.to
			r++
		}
	}
	return false
}

// push 职责：沿层次递增的残量弧批量送流。使用：同一轮共享当前弧。边界：节点总数由录入规模限制。
func (g *network) push(u int, amount int64, paid bool) int64 {
	if u == g.sink {
		return amount
	}
	left := amount
	for i := g.current[u]; i >= 0; i = g.current[u] {
		g.scans++
		e := &g.edges[i]
		if e.remaining > 0 && g.level[e.to] == g.level[u]+1 && ((!paid && e.cost == 0) || (paid && g.dist[e.to] == g.dist[u]+e.cost)) {
			sent := g.push(e.to, min(left, e.remaining), paid)
			e.remaining -= sent
			g.edges[i^1].remaining += sent
			left -= sent
			if left == 0 {
				break
			}
		}
		g.current[u] = e.next
	}
	return amount - left
}

// solve 职责：求饱和全部供需的流。使用：优先复用全部可行的旧档。边界：取消、无路或搜索预算耗尽均保留原图。
func (g *network) solve(ctx context.Context) (paid, ok bool) {
	n := len(g.head)
	g.level = make([]int, n)
	g.current = make([]int, n)
	g.queue = make([]int, 4*n+2)
	for ctx.Err() == nil && g.scans < 24_000_000 {
		if paid && !g.price() {
			return false, false
		}
		if !g.layers(paid) {
			if paid {
				return false, false
			}
			paid = true
			g.dist = make([]int, n)
			continue
		}
		copy(g.current, g.head)
		if g.push(g.source, math.MaxInt64, paid) == 0 {
			return false, false
		}
		if g.balanced() {
			return paid, true
		}
	}
	return false, false
}

// balanced 职责：逐端点检查正向流全满。使用：避免用大数总和代替供需约束。边界：源点只有出边，汇点只有入边。
func (g *network) balanced() bool {
	for i := g.head[g.source]; i >= 0; i = g.edges[i].next {
		if g.edges[i].remaining != 0 {
			return false
		}
	}
	for i := g.head[g.sink]; i >= 0; i = g.edges[i].next {
		if g.edges[i^1].remaining != 0 {
			return false
		}
	}
	return true
}
