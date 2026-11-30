package build

// matchWholeTransportRows 直接配对同一物料上速率完全相同的供需行。部分份额留给原有分配器，
// 整厂的真实份额数量严格减少时才选用这份方案；同速率多行保持原始顺序。
func matchWholeTransportRows(parts []transportRowAllocation, edge int, supply, demand []rowFlow, left, capacity float64) ([]transportRowAllocation, float64) {
	if len(supply) < 2 || len(demand) < 2 {
		return parts, left
	}
	available := make(map[float64][]int)
	for i, to := range demand {
		if to.remaining > 1e-8 && to.remaining <= capacity && to.remaining <= left {
			available[to.remaining] = append(available[to.remaining], i)
		}
	}
	for i := range supply {
		from := &supply[i]
		queue := available[from.remaining]
		if len(queue) == 0 || from.remaining > left {
			continue
		}
		to := &demand[queue[0]]
		available[from.remaining] = queue[1:]
		parts = append(parts, transportRowAllocation{edge: edge, from: from.row, to: to.row, role: to.role, rate: from.remaining})
		left -= from.remaining
		to.remaining, from.remaining = 0, 0
	}
	return parts, left
}
