package build

// 文件职责：在一次整格或半层有向寻路内分离稳定邻边属性与随来向变化的动作代价。
// 使用：同一格点的多个历史标签按方向共享软代价与硬净空。边界：每次寻路重新建立，不跨入口、占位或端口权限共享。

import "math"

// transportDestinationEdges 职责：为当前起点的六个直升邻边或十二个缓坡邻边记录静态结果。
// 使用：step 只含正的格距、层高、走廊及外围代价，冲突与净空按方向独立保存。
// 边界：零步价表示未计算，每场搜索只用一种步型。十二个有向缓坡与平移代价独立，分数接驳不入表。
type transportDestinationEdges struct {
	// groups 保存每组来向的最近一条记录，crossFloor 保存跨组支配界的最小值。节点松弛时只会降低该值。
	groups     [4]*transportPathNode
	crossFloor float64
	step       [len(gradeNeighborOffsets)]float64
	conflict   [len(gradeNeighborOffsets)]uint8
	// tested 和 blocked 分别记录已逐段检查和被拒的方向；上一个节点、来向支配和端点选择不属于静态结论。
	tested, blocked uint16
}

// newDestinationEdges 职责：按格点分配一次有向邻边存储。使用：与节点同属候选私有工作区，搜索内地址稳定。
// 边界：复用前清空全部状态，初次查询仍要经过原占位与几何检查。
func (arena *transportNodeArena) newDestinationEdges() *transportDestinationEdges {
	block, offset := arena.edgesUsed>>8, arena.edgesUsed&255
	if block == len(arena.edgeBlocks) {
		arena.growEdges()
	}
	edges := &arena.edgeBlocks[block][offset]
	*edges = transportDestinationEdges{crossFloor: math.Inf(1)}
	arena.edgesUsed++
	return edges
}

// addHistory 职责：按搜索策略把新节点登记到合适的来向链。
// 使用：加权缓坡只比较同一真实朝向，精确缓坡与直升按全体动作代价比较。
// 边界：前缀可能带分数接线，链内仍需核对完整朝向，不把相邻两种朝向互相支配。
func (states *conveyorStates) addHistory(node *transportPathNode, graded bool) {
	if !graded {
		node.edges.insert(node)
		return
	}
	group := gradeHeadingGroup(states.position(node.bearing).bearing.heading)
	node.peer, node.edges.groups[group] = node.edges.groups[group], node
}

// gradeHeadingGroup 职责：将每一对相邻朝向分到同一链中。使用：同一平面朝向的加权标签松弛。
// 边界：保留无前驱朝向和分数接入状态，按原次序在组内查找。
func gradeHeadingGroup(h uint8) uint8 { return (h >> 1) & 3 }

// insert 职责：把新来向加入对应链首。使用：同一格点的所有历史共享该表。边界：只有前进路径的标号可写入，预留和被阻格点不入链。
func (edges *transportDestinationEdges) insert(node *transportPathNode) {
	group := conveyorHeadingGroup(node.bearing)
	node.peer, edges.groups[group] = edges.groups[group], node
	edges.relaxFloor(node.bearing, node.distance)
}

// relaxFloor 职责：按已知真实代价更新跨组支配检查的下界。使用：插入新来向或降低旧标签代价后。
// 边界：只对可用历史的比较值取小，不将其作为实际路径代价、移动成本或启发式。
func (edges *transportDestinationEdges) relaxFloor(id uint16, distance float64) {
	extra := conveyorFallbackExcess
	if int(id) < len(conveyorGrid.otherFloor) {
		extra = conveyorGrid.otherFloor[id]
	}
	edges.crossFloor = min(edges.crossFloor, distance+extra)
}
