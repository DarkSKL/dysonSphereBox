package build

// 文件职责：复用密铺端口试探中的临时切片及去重表；使用：单叶路由逐个尝试入口与出口；边界：仅复用分配空间，每次查询重算所有几何结论。

import "math"

// densePortalChoice 职责：保留临时前缀和末格；使用：同一端口的出口排序；边界：进入返回列表前深复制点列。
type densePortalChoice struct {
	// prefix 职责：保存共享升降段；使用：筛出同层最短的若干路线；边界：临时只读。
	prefix []vector
	// end 职责：保存整数网格落点；使用：候选身份及裁决；边界：不重复保存到前缀。
	end vector
	// cost, height 职责：保留路径代价和最高层；使用：统一排序；边界：不代替真实通行检查。
	cost, height float64
}

// densePortalCeiling 职责：记录同一整数层两个已经核验的不同出口。使用：只在两者均比新候选便宜时省去碰撞查询；边界：同价仍交给原有比较器，分数高度不参与。
type densePortalCeiling struct {
	first, second vector
	low, high     float64
}

// accept 职责：更新两个出口对应的实际成本。使用：路径通过原有全部接驳检查后调用；边界：重复改进同一点不能构成两个独立出口。
func (limit *densePortalCeiling) accept(end vector, cost float64) {
	switch {
	case limit.low > 0 && end == limit.first:
		limit.low = cost
	case limit.high > 0 && end == limit.second:
		limit.high = cost
	case limit.high > 0 && cost >= limit.high:
		return
	default:
		limit.second, limit.high = end, cost
	}
	if limit.low == 0 || limit.high > 0 && limit.high < limit.low {
		limit.first, limit.second = limit.second, limit.first
		limit.low, limit.high = limit.high, limit.low
	}
}

// densePortalWorkspace 职责：分隔升降前缀与目标后缀的临时缓冲；使用：同一端口索引内部顺序复用；边界：不持有最终返回的路线，也不跨路由环境缓存通行性。
type densePortalWorkspace struct {
	// origins、targets 分别承载主路反复查询的起终端点，互不覆盖。完整带链交付前另复制。
	origins, targets densePortalBatch
	// destinations 仅在一个前缀的主路及备用试算中读取。重建目标集时清除上轮的实体引用。
	destinations densePortalDestinations
	// pointClear 职责：去重同一试探的节点判定；使用：多条升降路径共用；边界：下一端口清空。
	pointClear map[vector]bool
	// byExit 职责：保存同一落点的当前最优方案；使用：候选筛选；边界：不延用上次的前缀。
	byExit map[vector]densePortalChoice
	// levels 职责：统计本轮各高度的入选数；使用：稳定截取出口；边界：高度可不连续。
	levels map[int]int
	// blocks 按页存储本轮的只读前缀。扩容时不搬迁也不复制既有点，返回值另作拷贝。
	blocks     [][]vector
	page, used int
	// reachable 职责：按高度维护当前可达的升降段；使用：选择最短的合法前驱；边界：只保存当前起点。
	reachable [][]vector
	// choices 职责：保存排序缓冲；使用：同批出口转为点列之前；边界：由当前落点表重建。
	choices []densePortalChoice
	// reversed 职责：保存本次路径比较使用的反向后缀；使用：终点插入；边界：仅在完整目标计算中短暂引用。
	reversed []vector
}

// begin 职责：开启一次独立端口查询；使用：保留已分配空间；边界：清除旧占用、身份与前缀引用，不能把已经变化的环境误判为已查。
func (w *densePortalWorkspace) begin() {
	if w.pointClear == nil {
		w.pointClear = make(map[vector]bool)
		w.byExit = make(map[vector]densePortalChoice)
		w.levels = make(map[int]int)
	} else {
		clear(w.pointClear)
		clear(w.byExit)
		clear(w.levels)
	}
	clear(w.choices)
	clear(w.reachable)
	w.page, w.used = 0, 0
}

// extend 职责：连续追加一条临时升降路径；使用：选出最终前驱后写一次；边界：容量截至本段，后续追加不能覆盖相邻段。
func (w *densePortalWorkspace) extend(prefix []vector, end vector) []vector {
	const pageSize = 256
	n := len(prefix) + 1
	if n > pageSize {
		q := make([]vector, n)
		copy(q, prefix)
		q[n-1] = end
		return q
	}
	if w.used+n > pageSize {
		w.page++
		w.used = 0
	}
	if w.page == len(w.blocks) {
		w.blocks = append(w.blocks, make([]vector, pageSize))
	}
	p := w.blocks[w.page][w.used : w.used+n : w.used+n]
	w.used += n
	copy(p, prefix)
	p[n-1] = end
	return p
}

// densePortalBatch 职责：成批存放同一端点初筛后的接驳点。使用：源、宿各有独立实例；边界：不会引用下一次枚举可覆盖的升降前缀。
type densePortalBatch struct {
	portals []denseRoutePortal
	points  []vector
}

// selectPortals 职责：按现有顺序保留每层前两个出口，并一次复制全部真实点列。使用：排序后调用；边界：每条点列的容量截至末点，追加不会改写另一出口。
func (batch *densePortalBatch) selectPortals(choices []densePortalChoice, levels map[int]int) []denseRoutePortal {
	selected := choices[:0]
	total := 0
	for _, p := range choices {
		level := int(math.Ceil(p.height))
		if levels[level] >= 2 {
			continue
		}
		levels[level]++
		selected = append(selected, p)
		total += len(p.prefix) + 1
	}
	if cap(batch.points) < total {
		batch.points = make([]vector, total)
	}
	if cap(batch.portals) < len(selected) {
		batch.portals = make([]denseRoutePortal, len(selected))
	} else if len(batch.portals) > len(selected) {
		clear(batch.portals[len(selected):])
	}
	batch.portals = batch.portals[:len(selected)]
	remaining := batch.points[:total]
	out := batch.portals[:len(selected)]
	for i, p := range selected {
		n := len(p.prefix) + 1
		points := remaining[:n:n]
		remaining = remaining[n:]
		copy(points, p.prefix)
		points[n-1] = p.end
		out[i] = denseRoutePortal{points: points, cost: p.cost, height: p.height}
	}
	return out
}

// densePortalDestinations 职责：保存与同一前缀对应的候选目的地、后缀和真实尾链位置。使用：一轮至多四次尝试共用相同顺序；边界：超大集合单独分配，不在小路线中长期保留。
type densePortalDestinations struct {
	goals    []transportDestination
	suffixes [][]vector
	indices  []int
}

// reset 职责：开启新的目标批次。使用：按候选上限预留，入围顺序由调用者写入；边界：本轮所有临时目标在下一轮前都必须已经消费。
func (d *densePortalDestinations) reset(n int) ([]transportDestination, [][]vector, []int) {
	if n > 2048 {
		d = &densePortalDestinations{}
	}
	if cap(d.goals) < n {
		d.goals = make([]transportDestination, n)
		d.suffixes = make([][]vector, n)
		d.indices = make([]int, n)
	} else {
		clear(d.goals)
		clear(d.suffixes)
	}
	return d.goals[:0], d.suffixes[:0], d.indices[:0]
}
