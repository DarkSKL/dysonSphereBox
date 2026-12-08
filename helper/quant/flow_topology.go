package quant

// 文件职责：对规范物料图执行确定性 Tarjan 和 DAG 排序；使用：生产布局与画板共享层级；边界：绝不删除循环边，循环组内部仅规定稳定顺序。

import (
	"container/heap"
	"context"
	"sort"
	"strconv"
)

// flowReadyGroups 按规范组号从小到大取出入度为零的分组，维持原画板的同层次序。
type flowReadyGroups struct{ sort.IntSlice }

func (q *flowReadyGroups) Push(value any) { q.IntSlice = append(q.IntSlice, value.(int)) }
func (q *flowReadyGroups) Pop() any {
	last := len(q.IntSlice) - 1
	value := q.IntSlice[last]
	q.IntSlice = q.IntSlice[:last]
	return value
}

// orderFlowComponents 职责：写入 SCC、层级及原产线索引序；使用：BuildFlowGraphContext；边界：只改变图派生字段，不修改边的流量或方向。
func orderFlowComponents(ctx context.Context, graph *FlowGraph) error {
	// BuildFlowGraphContext 已按节点 ID 排序。其下标既是紧凑索引，也保持规范字符串序。
	n := len(graph.Nodes)
	byID := make(map[string]int, n)
	for i, node := range graph.Nodes {
		byID[node.ID] = i
	}
	adj := make([][]int, n)
	for _, edge := range graph.Edges {
		from, to := byID[edge.SourceNodeID], byID[edge.TargetNodeID]
		adj[from] = append(adj[from], to)
	}
	index, low, onStack := make([]int, n), make([]int, n), make([]bool, n)
	root := make([]int, n)
	stack := make([]int, 0, n)
	next := 0
	var visit func(int) error
	visit = func(id int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		next++
		index[id], low[id], onStack[id] = next, next, true
		stack = append(stack, id)
		for _, target := range adj[id] {
			if index[target] == 0 {
				if err := visit(target); err != nil {
					return err
				}
				low[id] = min(low[id], low[target])
			} else if onStack[target] {
				low[id] = min(low[id], index[target])
			}
		}
		if low[id] == index[id] {
			for {
				last := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[last] = false
				root[last] = id
				if last == id {
					break
				}
			}
		}
		return nil
	}
	for i := range graph.Nodes {
		if index[i] == 0 {
			if err := visit(i); err != nil {
				return err
			}
		}
	}
	// 每组首次出现的节点就是该组最小 ID。组号与组内成员序与 Tarjan 遍历路径无关。
	groupNumber := make([]int, n)
	member := make([]int, n)
	var groups [][]int
	for node, componentRoot := range root {
		if groupNumber[componentRoot] == 0 {
			groups = append(groups, nil)
			groupNumber[componentRoot] = len(groups)
		}
		group := groupNumber[componentRoot] - 1
		member[node] = group
		groups[group] = append(groups[group], node)
	}
	indegree, level := make([]int, len(groups)), make([]int, len(groups))
	cyclic := make([]bool, len(groups))
	for from, targets := range adj {
		for _, to := range targets {
			a, b := member[from], member[to]
			if a == b {
				cyclic[a] = true
			} else {
				// 同组之间的多种物料可有多条边，逐条计入并逐条扣除。
				indegree[b]++
			}
		}
	}
	ready := flowReadyGroups{}
	for i, degree := range indegree {
		if degree == 0 {
			ready.IntSlice = append(ready.IntSlice, i)
		}
	}
	ordered := make([]int, 0, len(groups))
	for ready.Len() > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		group := heap.Pop(&ready).(int)
		ordered = append(ordered, group)
		for _, from := range groups[group] {
			for _, to := range adj[from] {
				child := member[to]
				if child == group {
					continue
				}
				level[child] = max(level[child], level[group]+1)
				indegree[child]--
				if indegree[child] == 0 {
					heap.Push(&ready, child)
				}
			}
		}
	}
	for _, group := range ordered {
		componentID := "scc:" + strconv.Itoa(group)
		nodes := make([]string, len(groups[group]))
		for i, index := range groups[group] {
			node := &graph.Nodes[index]
			nodes[i] = node.ID
			node.Level, node.ComponentID = level[group], componentID
			if node.Kind == "production" {
				graph.ProductionOrder = append(graph.ProductionOrder, node.ProductionIndex)
			}
		}
		graph.Components = append(graph.Components, FlowComponent{ID: componentID, NodeIDs: nodes, Level: level[group], Cyclic: cyclic[group]})
	}
	return nil
}
