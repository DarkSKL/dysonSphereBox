package build

// 文件职责：把定稿前寻路使用的静态盒空间桶登记成只读连续编号。
// 使用：建筑和货箱顶部形状已确定后构建；边界：体积过大或稀疏时保留哈希，动态带和门户不共用这张表。

import "context"

// denseStaticBuckets 职责：保存空间桶到原始碰撞盒序号的切片边界；使用：按三轴有界索引返回原登记顺序；边界：不修改盒、形状或许可。
type denseStaticBuckets struct {
	// low 职责：保存静态单元范围下界；使用：平移负坐标；边界：坐标为世界空间桶编号。
	low [3]int
	// size 职责：保存每轴桶数；使用：核对范围及展开二维步长；边界：只为有界体积分配。
	size [3]int
	// offsets 职责：保存每个桶的起止位置；使用：最后一个元素为总长度；边界：空桶的起止相等。
	offsets []int
	// numbers 职责：保存原碰撞盒编号；使用：按登记顺序细检；边界：同一盒可占多个桶。
	numbers []int
}

// denseBucketLayout 职责：核对三维桶体积和密度；使用：为静态几何选取连续表或哈希；边界：不允许空间跨度主导内存分配。
func denseBucketLayout(cover worldSpatialRange, count int) *denseStaticBuckets {
	const bound = 4096
	volume := 1
	var size [3]int
	for i := range size {
		size[i] = cover.high[i] - cover.low[i] + 1
		if size[i] <= 0 || size[i] > bound/volume {
			return nil
		}
		volume *= size[i]
	}
	if volume > 16*count {
		return nil
	}
	return &denseStaticBuckets{low: cover.low, size: size, offsets: make([]int, volume+1)}
}

// key 职责：展开范围内的三维坐标；使用：登记或已核对范围的查询；边界：调用者保证三轴没有越界。
func (s *denseStaticBuckets) key(point [3]int) int {
	return ((point[0]-s.low[0])*s.size[1]+point[1]-s.low[1])*s.size[2] + point[2] - s.low[2]
}

// obstacles 职责：按格取静态碰撞盒；使用：接驳跨度及短带改接；边界：范围外直接为空，稀疏区域保持原哈希查找。
func (index *denseRouteStaticIndex) obstacles(cell [3]int) []int {
	table := index.compact
	if table == nil {
		return index.cells[cell]
	}
	if uint(cell[0]-table.low[0]) >= uint(table.size[0]) || uint(cell[1]-table.low[1]) >= uint(table.size[1]) || uint(cell[2]-table.low[2]) >= uint(table.size[2]) {
		return nil
	}
	j := table.key(cell)
	return table.numbers[table.offsets[j]:table.offsets[j+1]:table.offsets[j+1]]
}

// registerStaticBuckets 职责：一次登记同批静态几何；使用：先计数、求前缀和，再按逆序填回编号；边界：重叠盒和重复占桶均保留，不排序或删减候选。
func (index *denseRouteStaticIndex) registerStaticBuckets(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var cover worldSpatialRange
	for i := range index.boxes {
		if err := ctx.Err(); err != nil {
			return err
		}
		r := packingShapeCellRange(index.boxes[i])
		if i == 0 {
			cover = r
			continue
		}
		for axis := range cover.low {
			cover.low[axis] = min(cover.low[axis], r.low[axis])
			cover.high[axis] = max(cover.high[axis], r.high[axis])
		}
	}
	table := denseBucketLayout(cover, len(index.boxes))
	if table == nil {
		cells := make(map[[3]int][]int)
		for n := range index.boxes {
			if err := ctx.Err(); err != nil {
				return err
			}
			packingShapeCells(index.boxes[n], func(cell [3]int) bool { cells[cell] = append(cells[cell], n); return true })
		}
		index.cells, index.compact = cells, nil
		return nil
	}
	for i := range index.boxes {
		if err := ctx.Err(); err != nil {
			return err
		}
		packingShapeCells(index.boxes[i], func(cell [3]int) bool { table.offsets[table.key(cell)]++; return true })
	}
	total := 0
	for i, n := range table.offsets {
		total += n
		table.offsets[i] = total
	}
	table.numbers = make([]int, total)
	for i := len(index.boxes) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		packingShapeCells(index.boxes[i], func(cell [3]int) bool {
			slot := table.key(cell)
			table.offsets[slot]--
			table.numbers[table.offsets[slot]] = i
			return true
		})
	}
	index.compact, index.cells = table, nil
	return nil
}
