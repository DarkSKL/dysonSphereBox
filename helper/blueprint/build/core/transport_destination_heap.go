package build

// 文件职责：以固定的路线代价、节点数下界、已走代价和插入顺序维护多目的地搜索堆。
// 同一条目在队列中只占一个位置。上下调整只搬动沿途节点并同步其索引。

func (q *transportDestinationQueue) pushDestination(node *transportPathNode) {
	at := len(q.transportPathQueue)
	q.transportPathQueue = append(q.transportPathQueue, node)
	q.riseDestination(at, node)
}

func (q *transportDestinationQueue) popDestination() *transportPathNode {
	nodes := q.transportPathQueue
	first := nodes[0]
	last := len(nodes) - 1
	tail := nodes[last]
	nodes[last] = nil
	q.transportPathQueue = nodes[:last]
	if last > 0 {
		q.sinkDestination(0, tail)
	}
	first.index = -1
	return first
}

func (q *transportDestinationQueue) fix(at int) {
	node := q.transportPathQueue[at]
	if at > 0 && destinationBefore(node, q.transportPathQueue[(at-1)/2]) {
		q.riseDestination(at, node)
	} else {
		q.sinkDestination(at, node)
	}
}

func (q *transportDestinationQueue) riseDestination(at int, node *transportPathNode) {
	nodes := q.transportPathQueue
	for at > 0 {
		parent := (at - 1) / 2
		if !destinationBefore(node, nodes[parent]) {
			break
		}
		nodes[at] = nodes[parent]
		nodes[at].index = at
		at = parent
	}
	nodes[at], node.index = node, at
}

func (q *transportDestinationQueue) sinkDestination(at int, node *transportPathNode) {
	nodes := q.transportPathQueue
	for at < len(nodes)/2 {
		child := 2*at + 1
		if child+1 < len(nodes) && destinationBefore(nodes[child+1], nodes[child]) {
			child++
		}
		if !destinationBefore(nodes[child], node) {
			break
		}
		nodes[at] = nodes[child]
		nodes[at].index = at
		at = child
	}
	nodes[at], node.index = node, at
}

// relaxDestination 更新可改进的路径。关闭节点可能已被其它分支引用，
// 重新入队时保留其原有父链与长度，只有新一代节点进入查询索引。
func (q *transportDestinationQueue) relaxDestination(arena *transportNodeArena, seen *transportSearchIndex, old, parent *transportPathNode, distance float64, length int, weight float64) {
	reopened := old.closed
	if reopened {
		old = arena.add(*old)
		old.closed = false
		_, slot := seen.lookup(old.point)
		seen.store(old.point, slot, old)
	}
	old.parent, old.distance, old.length = parent, distance, length
	old.score, old.lengthEstimate = distance+weight*old.heuristicCost, length+old.heuristicLength
	if reopened {
		q.pushDestination(old)
	} else {
		q.fix(old.index)
	}
}
