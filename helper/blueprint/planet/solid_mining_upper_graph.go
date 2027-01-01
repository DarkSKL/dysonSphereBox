package planet

import (
	"context"
	"math/bits"
	"slices"
)

type miningUpperPose struct {
	point [3]float64
	veins []int
	limit int
}
type miningUpperNode struct {
	miningUpperPose
	mask   uint64
	weight int
}
type miningUpperComponent struct {
	Veins, AffectedPoses, MaxPair, Upper int
	CompatiblePairs                      int64
	ColoringRoot, SearchNodes            int
	TripleExists                         bool
	Reason                               string
}

func miningComponentUpper(ctx context.Context, cloud []miningUpperPose, nveins int, radius float64) miningUpperComponent {
	out := miningUpperComponent{Veins: nveins, AffectedPoses: len(cloud), Upper: nveins}
	if nveins > 64 || len(cloud) > 10000 {
		out.Reason = "too many unique veins for local certificate"
		return out
	}
	masks := map[int]uint64{}
	type key struct {
		p [3]float64
		m uint64
		w int
	}
	identical := map[key]bool{}
	var a []miningUpperNode
	for _, p := range cloud {
		var seen uint64
		for _, v := range p.veins {
			m, ok := masks[v]
			if !ok {
				m = uint64(1) << len(masks)
				masks[v] = m
			}
			seen |= m
		}
		w := min(12, bits.OnesCount64(seen))
		if p.limit > 0 {
			w = min(w, p.limit)
		}
		k := key{p.point, seen, w}
		if identical[k] {
			continue
		}
		identical[k] = true
		a = append(a, miningUpperNode{p, seen, w})
	}
	slices.SortStableFunc(a, func(x, y miningUpperNode) int { return y.weight - x.weight })
	n := len(a)
	stride := (n + 63) / 64
	adj := make([]uint64, n*stride)
	limit := (2*radius - .00001) * (2*radius - .00001)
	for i, x := range a {
		if ctx.Err() != nil {
			return out
		}
		out.MaxPair = max(out.MaxPair, x.weight)
		for j := i + 1; j < n; j++ {
			y := a[j]
			if x.mask&y.mask != 0 {
				continue
			}
			dx, dy, dz := x.point[0]-y.point[0], x.point[1]-y.point[1], x.point[2]-y.point[2]
			if dx*dx+dy*dy+dz*dz < limit {
				continue
			}
			adj[i*stride+j/64] |= 1 << (j % 64)
			out.MaxPair = max(out.MaxPair, x.weight+y.weight)
			out.CompatiblePairs++
		}
	}
	for i := range a {
		if ctx.Err() != nil {
			return out
		}
		row := adj[i*stride : (i+1)*stride]
		for w, v := range row {
			for v != 0 {
				j := 64*w + bits.TrailingZeros64(v)
				v &= v - 1
				col := adj[j*stride : (j+1)*stride]
				for k := w; k < stride; k++ {
					if row[k]&col[k] != 0 {
						out.TripleExists = true
						value, root, work, exhaustive := weightedMiningColorProof(ctx, a, adj, stride, nveins, out.MaxPair)
						out.Upper, out.ColoringRoot, out.SearchNodes = value, root, work
						if exhaustive {
							out.Reason = "Exact weighted compatibility clique certified by independent-color covers"
						} else {
							out.Reason = "Root independent-color cover; exhaustive refinement stopped (not a claim of maximum)"
						}
						return out
					}
				}
			}
		}
	}
	out.Upper = min(nveins, out.MaxPair)
	out.Reason = "No compatible triple; pair maximum exact in this relaxation"
	return out
}

// miningUpperGraph 求不共矿、不相撞且各有独立带口的放宽组合上界；组间允许相互重叠。
func miningUpperGraph(ctx context.Context, poses []miningUpperPose, radius float64) int {
	paths := map[int]int{}
	var groups []int
	var rows []miningUpperPose
	var find func(int) int
	find = func(i int) int {
		if groups[i] == i {
			return i
		}
		groups[i] = find(groups[i])
		return groups[i]
	}
	for _, p := range poses {
		if p.limit <= 0 {
			continue
		}
		id := len(rows)
		rows = append(rows, p)
		groups = append(groups, id)
		for _, v := range p.veins {
			if first, ok := paths[v]; ok {
				groups[find(id)] = find(first)
			} else {
				paths[v] = id
			}
		}
	}
	list := map[int][]miningUpperPose{}
	counts := map[int]int{}
	for i, p := range rows {
		j := find(i)
		list[j] = append(list[j], p)
	}
	for _, i := range paths {
		counts[find(i)]++
	}
	total := 0
	for i := range rows {
		if f := list[i]; len(f) > 0 {
			r := miningComponentUpper(ctx, f, counts[i], radius)
			total += r.Upper
		}
	}
	return total
}

// weightedMiningColorProof 用互斥组的最大带额之和给出上界；搜索不完仍保留独立顶层覆盖证明。
func weightedMiningColorProof(ctx context.Context, a []miningUpperNode, forward []uint64, stride, total, best int) (upper, root, work int, complete bool) {
	n := len(a)
	full := slices.Clone(forward)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return total, total, 0, false
		}
		for w, v := range forward[i*stride : (i+1)*stride] {
			for v != 0 {
				j := w*64 + bits.TrailingZeros64(v)
				v &= v - 1
				full[j*stride+i/64] |= 1 << uint(i%64)
			}
		}
	}
	initial := make([]uint64, stride)
	for i := range a {
		initial[i/64] |= 1 << uint(i%64)
	}
	type colored struct{ index, bound int }
	// 候选按权重降序，因此颜色组首个权重最大。
	cover := func(nodes []uint64) ([]colored, int) {
		uncolored := slices.Clone(nodes)
		available := make([]uint64, stride)
		colorBound := 0
		var out []colored
		for {
			if ctx.Err() != nil {
				return nil, total
			}
			copy(available, uncolored)
			first := true
			for i := 0; i < stride; i++ {
				for available[i] != 0 {
					bit := bits.TrailingZeros64(available[i])
					index := i*64 + bit
					mark := uint64(1) << uint(bit)
					available[i] &^= mark
					uncolored[i] &^= mark
					if first {
						colorBound += a[index].weight
						first = false
					}
					out = append(out, colored{index, colorBound})
					for j, word := range full[index*stride : (index+1)*stride] {
						available[j] &^= word
					}
				}
			}
			if first {
				return out, colorBound
			}
		}
	}
	_, root = cover(initial)
	root = min(root, total)
	scratch := make([][]uint64, total+1)
	var solve func([]uint64, int, int) bool
	solve = func(nodes []uint64, sum, depth int) bool {
		best = max(best, sum)
		if best >= root {
			return true
		}
		work++
		// 搜索中止时仅保留独立的顶层覆盖界。
		if work > 200000 || ctx.Err() != nil {
			return false
		}
		order, _ := cover(nodes)
		if scratch[depth] == nil {
			scratch[depth] = make([]uint64, stride)
		}
		next := scratch[depth]
		for i := len(order) - 1; i >= 0; i-- {
			v := order[i]
			if v.bound+sum <= best {
				return true
			}
			row := full[v.index*stride : (v.index+1)*stride]
			for j := range next {
				next[j] = nodes[j] & row[j]
			}
			if !solve(next, sum+a[v.index].weight, depth+1) {
				return false
			}
			nodes[v.index/64] &^= 1 << uint(v.index%64)
			if best >= root {
				return true
			}
		}
		return true
	}
	complete = solve(initial, 0, 0)
	if best > root {
		return total, total, work, false
	}
	if complete {
		return best, root, work, true
	}
	return root, root, work, false
}
