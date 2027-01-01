package industryworkspace

// 文件职责：在不改变运输合同的前提下，把完整站对分配到可用站组。
// 使用：已经逐槽核对过的空组塔。边界：只优化需手动建立的站对数，船位、充电和补给仍按整塔核定。

import (
	"cmp"
	"context"
	"slices"
)

// stationGroupParts 职责：合并共用优先级锁的站对；使用：确定整批回退范围；边界：两塔间全部货物和反向运输共用一个不可拆分的站对。
func (m *freightManifest) stationGroupParts(ctx context.Context, index map[*freightTower]int, conflicts [][]int, blocked map[towerLink]bool) []*stationGroupPart {
	// 原版 DetermineDispatch 用 supplyIndex 和 demandIndex 分别读写两端的 priorityLocks。
	// 每个并查集节点是一对实物塔，同一发货塔或同一收货槽出现多次时合并相关站对。
	links := make([]towerLink, 0, len(blocked))
	positions := make(map[towerLink]int, len(blocked))
	parent := make([]int, 0, len(blocked))
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owner := map[*freightSlot]int{}
	for i, r := range m.rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil
		}
		link := freightLink(r.from.tower, r.to.tower)
		n, ok := positions[link]
		if !ok {
			n = len(links)
			positions[link] = n
			links = append(links, link)
			parent = append(parent, n)
		}
		for _, s := range [2]*freightSlot{r.from, r.to} {
			// 发货槽共享空船、曲速仓和充电池。首槽地址仅用作同座配船塔的共同标识。
			if s.tower.ships > 0 {
				s = &s.tower.slots[0]
			}
			if prev, ok := owner[s]; ok {
				parent[root(n)] = root(prev)
			} else {
				owner[s] = n
			}
		}
	}
	var parts []*stationGroupPart
	byRoot := make([]*stationGroupPart, len(links))
	seenShip := make([]bool, len(index))
	for i, link := range links {
		if i%512 == 0 && ctx.Err() != nil {
			return nil
		}
		k := root(i)
		part := byRoot[k]
		if part == nil {
			part = &stationGroupPart{}
			byRoot[k] = part
			parts = append(parts, part)
		}
		part.edges = append(part.edges, [2]int{index[link[0]], index[link[1]]})
		part.blocked = part.blocked || blocked[link]
		for _, t := range link {
			j := index[t]
			if t.ships > 0 && !seenShip[j] {
				seenShip[j] = true
				part.senders++
			}
		}
	}
	for _, part := range parts {
		// 优先处理冲突最多的站对，同等约束下按星球、图序和塔号决定顺序。
		slices.SortFunc(part.edges, func(a, b [2]int) int {
			return cmp.Or(cmp.Compare(len(conflicts[b[0]])+len(conflicts[b[1]]), len(conflicts[a[0]])+len(conflicts[a[1]])), slices.Compare(a[:], b[:]))
		})
	}
	return parts
}

// chooseStationGroups 职责：比较大站群、紧凑站群优先时实际省下的手动站对。
// 使用：同一配船塔整体提交，每个收货槽也只用一种优先级。边界：预算用完只保留已经完整验收的分量。
func (m *freightManifest) chooseStationGroups(ctx context.Context, free uint64, index map[*freightTower]int, conflicts [][]int, blocked map[towerLink]bool) []uint64 {
	for i, row := range conflicts {
		if i%512 == 0 && ctx.Err() != nil {
			return nil
		}
		slices.Sort(row)
		conflicts[i] = slices.Compact(row)
	}
	parts := m.stationGroupParts(ctx, index, conflicts, blocked)
	remaining := 16 * stationGroupMaxPairs
	var best []uint64
	covered := 0
	for _, order := range []int{-1, 1} {
		for _, perTower := range []bool{false, true} {
			if ctx.Err() != nil {
				return nil
			}
			slices.SortFunc(parts, func(a, b *stationGroupPart) int {
				d := cmp.Compare(len(a.edges), len(b.edges))
				if perTower {
					d = cmp.Compare(int64(len(a.edges))*int64(b.senders), int64(len(b.edges))*int64(a.senders))
				}
				return cmp.Or(order*d, slices.Compare(a.edges[0][:], b.edges[0][:]))
			})
			masks, n := allocateStationGroups(ctx, free, parts, conflicts, &remaining)
			if n > covered {
				best, covered = masks, n
			}
			if remaining <= 0 || covered == len(blocked) {
				return best
			}
		}
	}
	return best
}

// allocateStationGroups 职责：逐边选择不会额外连通的组位；使用：整批提交或撤销；边界：回退仅移除本次增加的位，不影响之前分量共用的塔。
func allocateStationGroups(ctx context.Context, free uint64, parts []*stationGroupPart, conflicts [][]int, remaining *int) ([]uint64, int) {
	masks := make([]uint64, len(conflicts))
	covered := 0
	added := map[int]uint64{}
	for _, part := range parts {
		if ctx.Err() != nil {
			return nil, 0
		}
		if part.blocked {
			continue
		}
		clear(added)
		complete := true
		for _, edge := range part.edges {
			a, b := edge[0], edge[1]
			if masks[a]&masks[b] != 0 {
				continue
			}
			if ctx.Err() != nil {
				return nil, 0
			}
			options := free
			for _, i := range edge {
				*remaining -= len(conflicts[i])
				if *remaining < 0 {
					options = 0
					break
				}
				for _, k := range conflicts[i] {
					options &^= masks[k]
				}
			}
			if options == 0 {
				complete = false
				break
			}
			if reuse := options & (masks[a] | masks[b]); reuse != 0 {
				options = reuse
			}
			bit := options & -options
			for _, i := range edge {
				added[i] |= bit &^ masks[i]
				masks[i] |= bit
			}
		}
		if complete {
			covered += len(part.edges)
		} else {
			for i, bits := range added {
				masks[i] &^= bits
			}
		}
		if *remaining <= 0 {
			break
		}
	}
	return masks, covered
}
