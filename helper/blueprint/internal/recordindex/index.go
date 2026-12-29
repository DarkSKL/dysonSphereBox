// Package recordindex 职责：把建筑编号映射到原记录位置；使用：带拓扑和货物样本核验；边界：不持有建筑或修改连接。
package recordindex

// Index 职责：按记录顺序收集编号；使用：零值可用，连续编号直接定位；边界：稀疏和乱序输入按原始编号查找。
type Index struct {
	// count 为已经登记的记录数，包含重复项。
	count int
	// sparse 仅在首次遇到非连续编号时分配，保留最后一次出现的位置。
	sparse map[int32]int
}

// Add 职责：登记下一条记录并报告编号是否重复；使用：严格采样器据此拒绝重复；边界：不自行解释负编号。
func (idx *Index) Add(id int32) bool {
	position := idx.count
	idx.count++
	if idx.sparse == nil {
		if int(id) == position {
			return false
		}
		idx.sparse = make(map[int32]int, idx.count)
		for i := 0; i < position; i++ {
			idx.sparse[int32(i)] = i
		}
	}
	_, exists := idx.sparse[id]
	idx.sparse[id] = position
	return exists
}

// Lookup 职责：返回编号的实际切片位置；使用：检查连接是否存在；边界：未知编号必须以返回的布尔值区分。
func (idx *Index) Lookup(id int32) (int, bool) {
	if idx.sparse == nil {
		if id < 0 || int(id) >= idx.count {
			return 0, false
		}
		return int(id), true
	}
	i, ok := idx.sparse[id]
	return i, ok
}
