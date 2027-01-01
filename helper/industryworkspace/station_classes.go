package industryworkspace

// 文件职责：把相同的收发关系合成可共用一个原版组位的站群，再给互斥站群分配不同组位。
// 使用：逐槽原始冲突图已建好，普通分配仍有手工站对。边界：此处只接受完整覆盖，任何未覆盖、额外连通或取消都留给原方案。

import (
	"context"
	"encoding/binary"
	"math/bits"
	"slices"
)

// stationBlock 内的每个供需组合均有实际货单。不同物品即使同塔也各自建立站群。
type stationBlock struct {
	nodes, adjacent []int
	weight          int
	taken           uint64
}

// stationClasses 按供需邻居的完整有序列表归类。键等长编码每个塔号，不用摘要猜测相等。
func stationClasses(pairs [][2]int, side int) (map[int]int, int) {
	neighbors := map[int][]int{}
	for _, p := range pairs {
		neighbors[p[side]] = append(neighbors[p[side]], p[1-side])
	}
	labels := map[int]int{}
	classes := map[string]int{}
	var data []byte
	for _, p := range pairs {
		i := p[side]
		if _, done := labels[i]; done {
			continue
		}
		ids := neighbors[i]
		slices.Sort(ids)
		data = data[:0]
		for _, id := range slices.Compact(ids) {
			data = binary.LittleEndian.AppendUint32(data, uint32(id))
		}
		key := string(data)
		label, ok := classes[key]
		if !ok {
			label = len(classes)
			classes[key] = label
		}
		labels[i] = label
	}
	return labels, len(classes)
}

// coverStationClasses 用二分图最大匹配求最小顶点覆盖。选中一个顶点，表示这一类相同发塔或收塔可共用一位。
// 只在等邻居压缩后的两侧选中心，不保证全图所需的组位最少。
func coverStationClasses(adj [][]int, count int) []bool {
	matched := make([]int, count)
	for i := range matched {
		matched[i] = -1
	}
	seen := make([]int, count)
	var augment func(int, int) bool
	augment = func(i, pass int) bool {
		for _, j := range adj[i] {
			if seen[j] == pass {
				continue
			}
			seen[j] = pass
			if matched[j] < 0 || augment(matched[j], pass) {
				matched[j] = i
				return true
			}
		}
		return false
	}
	for i := range adj {
		augment(i, i+1)
	}
	// 未匹配左点沿交错路可达的部分改选右类，其余保留左类。
	left := make([]bool, len(adj))
	for _, i := range matched {
		if i >= 0 {
			left[i] = true
		}
	}
	clear(seen)
	var visit func(int)
	visit = func(i int) {
		left[i] = false
		for _, j := range adj[i] {
			if seen[j] == 0 {
				seen[j] = 1
				if matched[j] >= 0 {
					visit(matched[j])
				}
			}
		}
	}
	for i, on := range left {
		if !on {
			visit(i)
		}
	}
	return left
}

// stationBlocks 首先按货物构造有向二分图。也可统一选择较小的一侧，给跨货物占用同一实体塔的情形提供另一种分法。
func stationBlocks(rows []freightRow, index map[*freightTower]int, balanced bool) []stationBlock {
	orders := map[int][][2]int{}
	var items []int
	for _, r := range rows {
		id := r.from.item
		if len(orders[id]) == 0 {
			items = append(items, id)
		}
		orders[id] = append(orders[id], [2]int{index[r.from.tower], index[r.to.tower]})
	}
	var blocks []stationBlock
	for _, it := range items {
		pairs := orders[it]
		a, n := stationClasses(pairs, 0)
		b, m := stationClasses(pairs, 1)
		var left []bool
		if balanced {
			adj := make([][]int, n)
			for _, p := range pairs {
				i, j := a[p[0]], b[p[1]]
				adj[i] = append(adj[i], j)
			}
			left = coverStationClasses(adj, m)
		}
		where := map[int]int{}
		for _, p := range pairs {
			k := a[p[0]]
			if balanced && !left[k] || !balanced && m < n {
				k = -1 - b[p[1]]
			}
			pos, ok := where[k]
			if !ok {
				pos = len(blocks)
				where[k] = pos
				blocks = append(blocks, stationBlock{})
			}
			block := &blocks[pos]
			block.weight++
			block.nodes = append(block.nodes, p[0], p[1])
		}
	}
	return blocks
}

// colorStationBlocks 按已被邻居占用的不同组位数选取最受限的站群。冲突必须包括反向、其它货物和未使用的远程槽。
func colorStationBlocks(ctx context.Context, blocks []stationBlock, conflicts [][]int, free uint64, weighted bool) []uint64 {
	owners := make([][]int, len(conflicts))
	for i := range blocks {
		b := &blocks[i]
		slices.Sort(b.nodes)
		b.nodes = slices.Compact(b.nodes)
		for _, v := range b.nodes {
			owners[v] = append(owners[v], i)
		}
	}
	budget := 16 * stationGroupMaxPairs
	seen := make([]int, len(blocks))
	for i := range blocks {
		if ctx.Err() != nil {
			return nil
		}
		b := &blocks[i]
		for _, v := range b.nodes {
			for _, u := range conflicts[v] {
				budget -= len(owners[u])
				if budget < 0 {
					return nil
				}
				for _, j := range owners[u] {
					if j == i {
						// 相同货物的邻居一致，整塔另外的货槽仍可能互斥。放弃这个整组，交给逐对补位分开处理。
						b.taken = free
						continue
					}
					if j < i && seen[j] != i+1 {
						seen[j] = i + 1
						b.adjacent = append(b.adjacent, j)
						blocks[j].adjacent = append(blocks[j].adjacent, i)
					}
				}
			}
		}
	}
	remaining := make([]int, len(blocks))
	degree := make([]int, len(blocks))
	for i := range blocks {
		remaining[i] = i
		degree[i] = len(blocks[i].adjacent)
	}
	masks := make([]uint64, len(conflicts))
	for len(remaining) > 0 {
		if ctx.Err() != nil {
			return nil
		}
		best := -1
		var rank [4]int
		for j, i := range remaining {
			b := &blocks[i]
			r := [4]int{bits.OnesCount64(b.taken), degree[i], b.weight, -i}
			if weighted {
				r[1], r[2] = r[2], r[1]
			}
			if best < 0 || slices.Compare(r[:], rank[:]) > 0 {
				best, rank = j, r
			}
		}
		i := remaining[best]
		tail := len(remaining) - 1
		remaining[best] = remaining[tail]
		remaining = remaining[:tail]
		b := &blocks[i]
		options := free &^ b.taken
		bit := options & -options
		for _, v := range b.nodes {
			masks[v] |= bit
		}
		for _, j := range b.adjacent {
			blocks[j].taken |= bit
			degree[j]--
		}
	}
	return masks
}

// stationGroupGap 职责：记录整单试配最接近完整覆盖时还缺哪种货物的站对。
// 使用：回退到手工时，一个缺口可能使另一种货的整批站对改为手工。只用未回退的试配定位缺口。
type stationGroupGap struct {
	missing int
	item    int
}

// observe 只读未通过的试配，统计仍然缺少共同组位的货单行。并列时按货单顺序取先达到最高行数的货物。
func (g *stationGroupGap) observe(rows []freightRow, index map[*freightTower]int, masks []uint64) {
	if g == nil || len(masks) == 0 {
		return
	}
	counts := map[int]int{}
	var trial stationGroupGap
	largest := 0
	for _, r := range rows {
		if masks[index[r.from.tower]]&masks[index[r.to.tower]] != 0 {
			continue
		}
		trial.missing++
		if g.missing > 0 && trial.missing >= g.missing {
			return
		}
		item := r.from.item
		counts[item]++
		if counts[item] > largest {
			trial.item, largest = item, counts[item]
		}
	}
	if trial.missing > 0 {
		*g = trial
	}
}

// coverStationRoutes 只对可控规模的剩余大站群比较两种覆盖。无解时原有按优先级完整提交的站群不受影响。
func (m *freightManifest) coverStationRoutes(ctx context.Context, free uint64, index map[*freightTower]int, conflicts [][]int, gap *stationGroupGap) []uint64 {
	if len(m.rows) > stationGroupMaxPairs/128 || len(index) > stationGroupMaxPairs/128 {
		return nil
	}
	for _, balanced := range []bool{true, false} {
		if ctx.Err() != nil {
			return nil
		}
		blocks := stationBlocks(m.rows, index, balanced)
		if len(blocks)*len(blocks) > 8*stationGroupMaxPairs {
			continue
		}
		masks := colorStationBlocks(ctx, blocks, conflicts, free, balanced)
		if masks != nil && completeStationMasks(ctx, m.rows, free, index, conflicts, masks) {
			return masks
		}
		gap.observe(m.rows, index, masks)
	}
	return nil
}
