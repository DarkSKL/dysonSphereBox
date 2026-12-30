package build

// 文件职责：为一次运输搜索提供无碰撞整数键及通用坐标后备索引。
// 使用：多终点 A* 的已访问节点表；边界：不缓存占位或端口权限，不跨搜索复用动态状态。

import (
	"math"
	"sync"
)

// unavailableTransportPoint 标记本次搜索中对任一入边均不可用的格点，不进入堆，边段净空失败不会写入此标记。
var unavailableTransportPoint transportPathNode

// transportSearchIndex 职责：保存当前搜索唯一的节点记录；使用：整数网格避免三浮点键的哈希和比较；边界：分数坐标或越界搜索整体回退，不能截断坐标合并节点。
type transportSearchIndex struct {
	// halfLevels 表示每层对应两个独立页槽，禁止高低相邻节点在取整时合并。
	halfLevels bool
	integer    map[uint64]*transportPathNode
	general    map[vector]*transportPathNode
	// pages 职责：按需分配有界整数网格页；使用：避免热点坐标哈希；边界：超大或分数网格仍用原索引。
	pages []*[256]*transportPathNode
	// pageGeneration,generation 职责：隔离连续搜索的已访问槽；使用：按需清页而非反复分配；边界：旧页在本轮首次写入前不可见。
	pageGeneration []uint32
	generation     uint32
	// minX,minY,width,height 职责：无损定位页槽；使用：精确整数坐标；边界：查询相邻越界节点返回空，不发生坐标环绕。
	minX, minY, width, height int
}

// newTransportSearchIndex 职责：在起点和整个搜索域均可精确编码时选择整数键；使用：搜索开始前；边界：后续节点只由起点加减整数单位生成，非有限或过大边界使用原浮点键。
func newTransportSearchIndex(start, low, high vector) transportSearchIndex {
	return newTransportSearchGrid(start, low, high, false)
}

// newTransportSearchGrid 职责：按当前技术条件建立整层或半层页表。使用：为有界格网预留页目录。
// 边界：超出页表容量时半层路径保留完整浮点键，六位高度仅用于常规格网。
func newTransportSearchGrid(start, low, high vector, half bool) transportSearchIndex {
	heightSteps := transportMaxHeight
	if half {
		start.z *= 2
		heightSteps *= 2
	}
	within := func(v float64) bool { return !math.IsNaN(v) && v > -(1<<20) && v < (1<<20)-1 }
	if denseIntegerNode(start) && within(start.x) && within(start.y) && start.z >= 0 && start.z <= float64(heightSteps) && within(low.x) && within(high.x) && within(low.y) && within(high.y) {
		minX, minY := int(math.Floor(low.x)), int(math.Floor(low.y))
		width, height := int(math.Ceil(high.x))-minX+1, int(math.Ceil(high.y))-minY+1
		if width > 0 && height > 0 && width <= (1<<22)/height/(heightSteps+1) {
			size := width * height * (heightSteps + 1)
			count := (size + 255) / 256
			return transportSearchIndex{halfLevels: half, pages: make([]*[256]*transportPathNode, count), pageGeneration: make([]uint32, count), generation: 1, minX: minX, minY: minY, width: width, height: height}
		}
		if !half {
			return transportSearchIndex{integer: make(map[uint64]*transportPathNode)}
		}
	}
	return transportSearchIndex{general: make(map[vector]*transportPathNode)}
}

// transportSearchKey 职责：无重叠编码两条 21 位平面坐标及 6 位高度；使用：已验证范围的整数搜索；边界：邻格预查询允许高度 -1 和 33，但仅合法高度能写入。
func transportSearchKey(point vector) uint64 {
	return uint64(int64(point.x)+(1<<20))<<27 | uint64(int64(point.y)+(1<<20))<<6 | uint64(int64(point.z)+1)
}

// lookup 查询节点及其全局页槽号，同一次探测的写入复用此槽号。通用映射和页外位置返回 -1。
func (index *transportSearchIndex) lookup(point vector) (*transportPathNode, int) {
	if index.pages != nil {
		x, y := int(point.x)-index.minX, int(point.y)-index.minY
		z, maxZ := int(point.z), transportMaxHeight
		if index.halfLevels {
			z = int(point.z * 2)
			maxZ *= 2
			if float64(z) != point.z*2 {
				return nil, -1
			}
		}
		if x < 0 || x >= index.width || y < 0 || y >= index.height || z < 0 || z > maxZ {
			return nil, -1
		}
		slot := (z*index.height+y)*index.width + x
		if index.pageGeneration[slot>>8] != index.generation {
			return nil, slot
		}
		if page := index.pages[slot>>8]; page != nil {
			return page[slot&255], slot
		}
		return nil, slot
	}
	if index.integer != nil {
		return index.integer[transportSearchKey(point)], -1
	}
	return index.general[point], -1
}

// store 登记本轮节点或格点拒绝标记。页模式的调用方传入同一坐标的有效 lookup 槽号。
func (index *transportSearchIndex) store(point vector, slot int, node *transportPathNode) {
	if index.pages != nil {
		page := index.pages[slot>>8]
		if page == nil {
			page = new([256]*transportPathNode)
			index.pages[slot>>8] = page
		}
		if index.pageGeneration[slot>>8] != index.generation {
			clear(page[:])
			index.pageGeneration[slot>>8] = index.generation
		}
		page[slot&255] = node
	} else if index.integer != nil {
		index.integer[transportSearchKey(point)] = node
	} else {
		index.general[point] = node
	}
}

// transportNodeArena 职责：成块保存当前搜索节点；使用：串行调用间复用内存；边界：每轮重置状态，搜索结束前节点地址稳定。
type transportNodeArena struct {
	// reusable 职责：标识持有独占页的主路由。使用：有完整生命周期的调用才借还。边界：其它暂存环境沿用私有按需分配。
	reusable bool
	blocks   []*[256]transportPathNode
	used     int
	// edgeBlocks/edgesUsed 职责：复用候选私有的有向边数据。使用：每个整格的所有动作历史共享一份。边界：各轮按需清空，不能复用上一轮端口和占位判定。
	edgeBlocks []*[256]transportDestinationEdges
	edgesUsed  int
}

// add 职责：分配稳定节点地址并写入全部初始状态；使用：开放队列创建节点；边界：单轮内不覆盖已有节点，下一轮须同步切换访问索引代次。
func (arena *transportNodeArena) add(value transportPathNode) *transportPathNode {
	block, offset := arena.used>>8, arena.used&255
	if block == len(arena.blocks) {
		arena.growNodes()
	}
	node := &arena.blocks[block][offset]
	*node = value
	arena.used++
	return node
}

// reset 职责：为下一次同域整数搜索开启独立代次；使用：候选私有寻路工作区；边界：分数坐标或边界变化重新选择索引，不能复用旧关闭状态。
func (index *transportSearchIndex) reset(start, low, high vector) {
	index.resetGrid(start, low, high, false)
}

// resetGrid 职责：在相同的网格精度和尺寸下开启新一代搜索。使用：串行复用独立页表。
// 边界：整层和半层绝不共用存活状态，浮点端点不会混入定长整数键。
func (index *transportSearchIndex) resetGrid(start, low, high vector, half bool) {
	grid := start
	if half {
		grid.z *= 2
	}

	if index.pages != nil && index.halfLevels == half && denseIntegerNode(grid) && start.z >= 0 && start.z <= transportMaxHeight && int(math.Floor(low.x)) == index.minX && int(math.Floor(low.y)) == index.minY && int(math.Ceil(high.x))-index.minX+1 == index.width && int(math.Ceil(high.y))-index.minY+1 == index.height {
		index.generation++
		if index.generation == 0 {
			clear(index.pageGeneration)
			index.generation = 1
		}
		return
	}
	*index = newTransportSearchGrid(start, low, high, half)
}

// idleTransportNodes 和 idleTransportEdges 职责：复用密铺主路由的定长工作页。使用：按需独占一页。边界：不持有搜索结果、端口指针或候选图，缓存未命中时重新分配。
var idleTransportNodes, idleTransportEdges sync.Pool

// transportRetainedNodePages 和 transportRetainedEdgePages 职责：限制一次主路由可复用的定长页数。
// 使用：按热点网格每格约四份来向预留。边界：只限制退还缓存的工作区，不影响候选数、主路长度和展开预算。
const (
	transportRetainedNodePages = 128
	transportRetainedEdgePages = 32
)

// growNodes 职责：补充一页节点。使用：只在地址稳定的节点块用尽时调用。边界：每个候选只借用上限以内的页，额外容量随候选释放。
func (arena *transportNodeArena) growNodes() {
	var page *[256]transportPathNode
	if arena.reusable && len(arena.blocks) < transportRetainedNodePages {
		page, _ = idleTransportNodes.Get().(*[256]transportPathNode)
	}
	if page == nil {
		page = new([256]transportPathNode)
	}
	arena.blocks = append(arena.blocks, page)
}

// growEdges 职责：补充一页整格的有向邻边。使用：同格多来向共享。边界：按需初始化其中每条记录，超过保留页数后独立分配。
func (arena *transportNodeArena) growEdges() {
	var page *[256]transportDestinationEdges
	if arena.reusable && len(arena.edgeBlocks) < transportRetainedEdgePages {
		page, _ = idleTransportEdges.Get().(*[256]transportDestinationEdges)
	}
	if page == nil {
		page = new([256]transportDestinationEdges)
	}
	arena.edgeBlocks = append(arena.edgeBlocks, page)
}

// releasePages 职责：归还主路由的定长工作页。使用：全部同步搜索结束后释放一次。
// 边界：先切断所有节点对父链、同格历史和邻边的引用，再交还页。过大的尾部交由运行时回收。
func (env *transportEnvironment) releasePages() {
	// 关闭引用这些页的三个索引，不把上一次搜索的队列项留给其他候选。
	env.destinationQueue = transportDestinationQueue{}
	env.searchIndex = transportSearchIndex{}
	env.searchQueue = nil
	arena := &env.searchArena
	nodes, edges := arena.blocks, arena.edgeBlocks
	*arena = transportNodeArena{}
	for _, block := range nodes[:min(len(nodes), transportRetainedNodePages)] {
		clear(block[:])
		idleTransportNodes.Put(block)
	}
	for _, block := range edges[:min(len(edges), transportRetainedEdgePages)] {
		clear(block[:])
		idleTransportEdges.Put(block)
	}
}
