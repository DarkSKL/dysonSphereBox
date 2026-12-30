package build

// 文件职责：以固定的路线代价、节点数下界、已走代价和插入顺序维护多目的地搜索堆。
// 同一条目在队列中只占一个位置。上下调整只搬动沿途节点并同步其索引。

// transportDestinationEntry 职责：将首要排序值与节点指针连续保存。使用：比较两个子项时通常可以直接确定先后。
// 边界：score 为原始浮点值，没有取整或归桶。每次更新必须同步修复堆。
type transportDestinationEntry struct {
	node  *transportPathNode
	score float64
}

// transportDestinationQueue 职责：按代价估计和节点数下界的字典序展开。使用：精确及有界多终点搜索。边界：启发权重由调用方设置，停止条件另行核验。
type transportDestinationQueue struct{ nodes []transportDestinationEntry }

// Len 职责：返回在队条目数。使用：主循环和完整路径停止判断。边界：不计已弹出节点。
func (q *transportDestinationQueue) Len() int { return len(q.nodes) }

// destinationBefore 职责：按估计代价、长度下界、已行代价和插入次序严格排序。使用：所有堆操作共用。边界：相同代价不按内存地址或输入地图的遍历顺序裁决。
func destinationBefore(a, b transportDestinationEntry) bool {
	if a.score != b.score {
		return a.score < b.score
	}
	if a.node.lengthEstimate != b.node.lengthEstimate {
		return a.node.lengthEstimate < b.node.lengthEstimate
	}
	if a.node.distance != b.node.distance {
		return a.node.distance > b.node.distance
	}
	return a.node.order < b.node.order
}

// pushDestination 职责：插入一份真实标签。使用：新节点和重新打开的标签。边界：在队标签必须走更新逻辑，禁止重复插入。
func (q *transportDestinationQueue) pushDestination(node *transportPathNode) {
	entry := transportDestinationEntry{node, node.score}
	at := len(q.nodes)
	q.nodes = append(q.nodes, entry)
	q.riseDestination(at, entry)
}

// popDestination 职责：取出优先级最高的在队标签。使用：停止条件通过后调用。边界：清除末尾引用并令离队索引失效。
func (q *transportDestinationQueue) popDestination() *transportPathNode {
	nodes := q.nodes
	first := nodes[0].node
	last := len(nodes) - 1
	tail := nodes[last]
	nodes[last] = transportDestinationEntry{}
	q.nodes = nodes[:last]
	if last > 0 {
		q.sinkDestination(0, tail)
	}
	first.index = -1
	return first
}

// fixDestination 职责：同步新的评分并恢复严格堆序。使用：更新未出队的历史标签。边界：来向发生变化时既可能降分也可能升分。
func (q *transportDestinationQueue) fixDestination(at int) {
	node := q.nodes[at]
	node.score = node.node.score
	if at > 0 && destinationBefore(node, q.nodes[(at-1)/2]) {
		q.riseDestination(at, node)
	} else {
		q.sinkDestination(at, node)
	}
}

// riseDestination 职责：沿父链提升条目。使用：插入和降低代价。边界：只移动严格排在其后的父项，逐项更新反向位置。
func (q *transportDestinationQueue) riseDestination(at int, node transportDestinationEntry) {
	nodes := q.nodes
	for at > 0 {
		parent := (at - 1) / 2
		if !destinationBefore(node, nodes[parent]) {
			break
		}
		nodes[at] = nodes[parent]
		nodes[at].node.index = at
		at = parent
	}
	nodes[at], node.node.index = node, at
}

// sinkDestination 职责：从堆顶取走最小值后先下移空位，再按稳定次序将末项提升到正确位置。
// 使用：弹出最低分时，末项通常位于树的底部，先选较小子项可省去沿途多次末项比较。
// 边界：父子次序仍由 destinationBefore 决定，修复内部节点时不得越过原有上界。
func (q *transportDestinationQueue) sinkDestination(at int, node transportDestinationEntry) {
	nodes := q.nodes
	top := at
	for at < len(nodes)/2 {
		child := 2*at + 1
		if child+1 < len(nodes) && destinationBefore(nodes[child+1], nodes[child]) {
			child++
		}
		nodes[at] = nodes[child]
		nodes[at].node.index = at
		at = child
	}
	for at > top {
		parent := (at - 1) / 2
		if !destinationBefore(node, nodes[parent]) {
			break
		}
		nodes[at] = nodes[parent]
		nodes[at].node.index = at
		at = parent
	}
	nodes[at], node.node.index = node, at
}
