package build

// 文件职责：为大范围多终点搜索追加有界的反向连通检查，并在同一实际路线的相邻起点间核对封闭性。
// 使用：未知、预算耗尽、临时占位释放或端点条件变化一律交还原正向搜索；边界：不共享路线，不把不同权限或局部走廊当作相同搜索域。

import (
	"context"
	"sync"
)

// transportReverseRetry 职责：仅在持续未命中的长搜索中扩大检查；使用：保留原正向展开上限；边界：短线不分配大队列。
const transportReverseRetry = 4 * transportReverseLimit

// transportReverseWideLimit 职责：约束第二次的整数队列大小；使用：开放寻址表和队列共用；边界：下标加一可以完整写入 uint16。
const transportReverseWideLimit = 8 * transportReverseLimit

// transportReverseBuffer 职责：给单次大范围联查提供纯数值暂存；使用：按有效前缀覆盖队列；边界：不携带任何建筑、路线或状态引用。
type transportReverseBuffer struct {
	// queue 职责：按发现顺序保存世界格坐标；使用：逆向遍历；边界：仅读取本次入队范围。
	queue [transportReverseWideLimit]vector
	// slots 职责：按键存储序号加一；使用：查重；边界：借用前清空。
	slots [2 * transportReverseWideLimit]uint16
}

// wideReverseBuffers 职责：复用固定上限的纯数值缓冲；使用：长路线二次探测；边界：不作为跨候选证明。
var wideReverseBuffers sync.Pool

// wideTransportGoalsDisconnected 职责：检查第一次无法穷尽的较大区域；使用：正向仍未到目标后；边界：只在精确穷尽前驱时允许终止。
func (env *transportEnvironment) wideTransportGoalsDisconnected(ctx context.Context, goals []vector, source, target *placed, allowed func(vector) bool, forward *transportSearchIndex, intent *conveyorIntent) bool {
	buf, ok := wideReverseBuffers.Get().(*transportReverseBuffer)
	if !ok {
		buf = new(transportReverseBuffer)
	} else {
		clear(buf.slots[:])
	}
	closed := env.checkReverseDomain(ctx, goals, source, target, allowed, forward, intent, buf.queue[:], buf.slots[:])
	wideReverseBuffers.Put(buf)
	return closed
}

// transportClosedDomain 职责：固定一次穷尽的逆向可达集合和被占用的相邻格；使用：同一条路线内核验新起点；边界：对可达性只作否定判定，不能证明任何路线可行。
type transportClosedDomain struct {
	// key 职责：标识端点权限、范围和占位；使用：在同一条真实路线内核对；边界：目标坐标改由集合逐个查验。
	key transportGoalProofKey
	// vertices 职责：记录所有已穷尽的目标前驱；使用：新目标必须全部属于此集合；边界：不依赖原枚举次序。
	vertices map[vector]struct{}
	// boundary 职责：记录可能因为前缀撤销而重新可用的阻塞邻格；使用：查询时逐一复验；边界：新起点的占位豁免也会使证明失效。
	boundary []vector
}

// rememberClosedDomain 职责：从已经穷尽的整数域推导可复用条件；使用：同一条路线中仅前缀临时占位和目标集合可变；边界：无需缓存内部边，新占位只能删边。
func (env *transportEnvironment) rememberClosedDomain(source, target *placed, points []vector) {
	p := &transportClosedDomain{key: env.goalProofKey(vector{}, source, target), vertices: make(map[vector]struct{}, len(points))}
	for _, v := range points {
		p.vertices[v] = struct{}{}
	}
	for _, v := range points {
		for _, d := range transportNeighborOffsets {
			next := vector{v.x + d.x, v.y + d.y, v.z + d.z}
			if env.transportCellFlags(next)&routeCellBlocked == 0 {
				continue
			}
			if _, inside := p.vertices[next]; !inside {
				p.boundary = append(p.boundary, next)
			}
		}
	}
	env.goalProofMemo.closed = p
}

// reusesClosedDomain 职责：证明新起点仍在封闭集合外且无新入边；使用：已筛除违规目标后；边界：超出集合的任何新目标、越界起点豁免或释放邻格都回到实际搜索。
func (env *transportEnvironment) reusesClosedDomain(start vector, goals []vector, source, target *placed) bool {
	memo := env.goalProofMemo
	if memo == nil || memo.closed == nil || len(goals) == 0 {
		return false
	}
	p := memo.closed
	if p.key != env.goalProofKey(vector{}, source, target) {
		return false
	}
	if _, inside := p.vertices[start]; inside {
		return false
	}
	for _, g := range goals {
		if _, ok := p.vertices[g]; !ok {
			return false
		}
	}
	for _, v := range p.boundary {
		if v == start || env.transportCellFlags(v)&routeCellBlocked == 0 {
			return false
		}
	}
	return true
}
