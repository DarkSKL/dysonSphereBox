package industryworkspace

// 文件职责：在已有站组上尝试消除最后几处互斥，不拆开手动与站组的优先级分量。
// 使用：上一步的候选若未覆盖全部站对，在私有掩码上局部腾挪。边界：无法完整覆盖直接放弃，不能留下已失效的站对。

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
)

type stationMaskSearch struct {
	ctx              context.Context
	free             uint64
	masks            []uint64
	conflicts, peers [][]int
	backup           [3][]uint64
	steps            int
}

// available 只排除与端点本身冲突的塔。第三座塔能否跨货共组，取决于它自己的其它货槽。
func (s *stationMaskSearch) available(pair [2]int) uint64 {
	free := s.free
	for _, i := range pair {
		for _, j := range s.conflicts[i] {
			free &^= s.masks[j]
		}
	}
	return free
}

// put 优先复用一端已有的位，同价时选序号最小的空闲组。
func (s *stationMaskSearch) put(pair [2]int, free uint64) {
	a, b := pair[0], pair[1]
	if reuse := free & (s.masks[a] | s.masks[b]); reuse != 0 {
		free = reuse
	}
	bit := free & -free
	s.masks[a] |= bit
	s.masks[b] |= bit
}

// connect 最多挪动两层站对，优先尝试失去独占连接最少的颜色。每层都保留进入时的全图状态。
func (s *stationMaskSearch) connect(pair [2]int, depth int, locked uint64) bool {
	if s.masks[pair[0]]&s.masks[pair[1]] != 0 {
		return true
	}
	if free := s.available(pair) &^ locked; free != 0 {
		s.put(pair, free)
		return true
	}
	if depth == 0 || s.steps <= 0 || s.ctx.Err() != nil {
		return false
	}
	s.steps--
	var loss [64]int
	for _, i := range pair {
		for _, j := range s.conflicts[i] {
			if s.masks[j] == 0 {
				continue
			}
			for _, peer := range s.peers[j] {
				shared := s.masks[j] & s.masks[peer]
				if shared != 0 && shared&(shared-1) == 0 {
					loss[bits.TrailingZeros64(shared)]++
				}
			}
		}
	}
	var options []int
	for v := s.free &^ locked; v != 0; v &= v - 1 {
		i := bits.TrailingZeros64(v)
		if loss[i] <= 10 && (depth > 1 || loss[i] <= 6) {
			options = append(options, i)
		}
	}
	slices.SortStableFunc(options, func(a, b int) int { return cmp.Compare(loss[a], loss[b]) })
	before := s.backup[depth]
	copy(before, s.masks)
	for _, i := range options {
		if s.steps <= 0 || s.ctx.Err() != nil {
			return false
		}
		bit := uint64(1) << i
		s.put(pair, bit)
		var displaced [][2]int
		// 同一张物理站对可能携带多种货。只需把真正失去最后一位的两塔重新连通一次。
		for _, end := range pair {
			for _, j := range s.conflicts[end] {
				if s.masks[j]&bit == 0 {
					continue
				}
				s.masks[j] &^= bit
				for _, peer := range s.peers[j] {
					if before[j]&before[peer] == bit {
						displaced = append(displaced, [2]int{j, peer})
					}
				}
			}
		}
		ok := true
		for _, p := range displaced {
			if !s.connect(p, depth-1, locked|bit) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
		copy(s.masks, before)
	}
	return false
}

// completeStationMasks 先补无需腾挪的空位，再按冲突数尝试局部改组。
// 全部站对须同时连通，清除无用位后仍要独立从每座塔的原始供需槽反查误配。
func completeStationMasks(ctx context.Context, rows []freightRow, free uint64, index map[*freightTower]int, conflicts [][]int, masks []uint64) bool {
	s := stationMaskSearch{ctx: ctx, free: free, masks: masks, conflicts: conflicts, peers: make([][]int, len(masks)), steps: 3000}
	var missing [][2]int
	seen := map[[2]int]bool{}
	for _, r := range rows {
		a, b := index[r.from.tower], index[r.to.tower]
		p := [2]int{a, b}
		if seen[p] {
			continue
		}
		seen[p] = true
		s.peers[a] = append(s.peers[a], b)
		s.peers[b] = append(s.peers[b], a)
		if masks[a]&masks[b] == 0 {
			missing = append(missing, p)
		}
	}
	degree := func(p [2]int) int { return len(conflicts[p[0]]) + len(conflicts[p[1]]) }
	slices.SortStableFunc(missing, func(a, b [2]int) int { return cmp.Compare(degree(b), degree(a)) })
	for depth := range len(s.backup) {
		if depth > 0 {
			s.backup[depth] = make([]uint64, len(masks))
		}
		for _, p := range missing {
			if ctx.Err() != nil {
				return false
			}
			s.connect(p, depth, 0)
		}
	}
	used := make([]uint64, len(masks))
	for p := range seen {
		a, b := p[0], p[1]
		shared := masks[a] & masks[b]
		if shared == 0 {
			return false
		}
		used[a] |= shared
		used[b] |= shared
	}
	copy(masks, used)
	return true
}

// repairStationMasks 尝试保留已覆盖的站对。旧货撤走后，失去授权的两座塔不能再共组。
// 对于每一处新冲突，从丢失独占连接较少的一端删除共享位，再复查新增和受损站对。
func repairStationMasks(ctx context.Context, rows []freightRow, free uint64, index map[*freightTower]int, conflicts [][]int, old map[*freightTower]uint64) []uint64 {
	masks := make([]uint64, len(conflicts))
	peers := make([][]int, len(conflicts))
	for t, i := range index {
		masks[i] = old[t] & free
	}
	for _, r := range rows {
		i, j := index[r.from.tower], index[r.to.tower]
		peers[i] = append(peers[i], j)
		peers[j] = append(peers[j], i)
	}
	loss := func(v int, bit uint64) int {
		n := 0
		for _, u := range peers[v] {
			if masks[v]&masks[u] == bit {
				n++
			}
		}
		return n
	}
	for i, neighbors := range conflicts {
		if ctx.Err() != nil {
			return nil
		}
		for _, j := range neighbors {
			if i >= j {
				continue
			}
			for shared := masks[i] & masks[j]; shared != 0; shared &= shared - 1 {
				bit := shared & -shared
				if loss(i, bit) < loss(j, bit) {
					masks[i] &^= bit
				} else {
					masks[j] &^= bit
				}
			}
		}
	}
	if completeStationMasks(ctx, rows, free, index, conflicts, masks) {
		return masks
	}
	return nil
}
