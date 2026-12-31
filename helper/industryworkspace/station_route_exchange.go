package industryworkspace

// 文件职责：按实物整船余量将目的星的部分收塔调整为可共用站组的相同进货关系。
// 使用：先试等量换配，再试联合分流。边界：不借用独立交付仓、库存缓冲或额外吞吐量，预算不足可保留原方案。

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// exchangeStationSources 借第三座有余量的收塔交换两笔小额货。三座塔的总进货和各发货口的船时均不变。
func exchangeStationSources(a, b, spare *freightSlot, old map[*freightSlot][]freightRow, rules map[laneKey]bool, budget *int, quick bool) ([]freightRow, []freightRow) {
	if *budget <= 0 || spare.direct || spare.storageSeconds != 0 {
		return nil, nil
	}
	prev := old[spare]
	for i, x := range old[a] {
		if x.tripBatches() > 1 {
			continue
		}
		for j, y := range old[b] {
			if x.from == y.from || y.tripBatches() > 1 {
				continue
			}
			for k, z := range prev {
				(*budget)--
				if *budget <= 0 {
					return nil, nil
				}
				xx, yy := x.share*x.lane.rate/z.lane.rate, y.share*y.lane.rate/z.lane.rate
				if z.share <= xx+yy+shareNoise {
					continue
				}
				if slices.ContainsFunc(old[a], func(r freightRow) bool { return r.from == z.from || r.from == y.from }) || slices.ContainsFunc(old[b], func(r freightRow) bool { return r.from == z.from || r.from == x.from }) || slices.ContainsFunc(prev, func(r freightRow) bool { return r.from == x.from || r.from == y.from }) {
					continue
				}
				if ok, more, _ := compatiblePair(x.from.tower, spare.tower, rules); !ok || more {
					continue
				}
				if ok, more, _ := compatiblePair(y.from.tower, spare.tower, rules); !ok || more {
					continue
				}
				next := slices.Clone(prev)
				next[k].share -= xx + yy
				x.to = spare
				y.to = spare
				next = append(next, x, y)
				n := 0
				bk := 0.
				for _, r := range next {
					n += int(math.Ceil(r.tripBatches()))
					bk += r.share * float64(r.lane.batches)
				}
				if bk > float64(spare.batches)+1e-9 || n > spare.batches {
					continue
				}
				va, vb := slices.Clone(old[a]), slices.Clone(old[b])
				va[i] = freightRow{z.lane, z.from, a, xx}
				vb[j] = freightRow{z.lane, z.from, b, yy}
				trial := map[*freightSlot][]freightRow{a: va, b: vb}
				if t := shareStationSources(a, b, trial, rules, budget, quick); t != nil {
					return t, next
				}
			}
		}
	}
	return nil, nil
}

// spreadStationSources 按各塔原有需求分摊所有发槽。先保留原本就送到每座塔的配额。
func spreadStationSources(slots []*freightSlot, old map[*freightSlot][]freightRow, rules map[laneKey]bool, retain, fast bool) []freightRow {
	type stream struct {
		r     freightRow
		quota float64
		count int
	}
	sums := map[*freightSlot]*stream{}
	var files []*stream
	req := make([]float64, len(slots))
	edges, cap := 0, 1<<30
	for _, d := range slots {
		if d.item != slots[0].item || d.tower.id != slots[0].tower.id || d.direct || d.storageSeconds != 0 {
			return nil
		}
		cap = min(cap, d.batches)
		for _, r := range old[d] {
			u := sums[r.from]
			if u == nil {
				u = &stream{r: r}
				sums[r.from] = u
				files = append(files, u)
			}
			if r.lane != u.r.lane {
				return nil
			}
			u.quota += r.share
			u.count++
			edges++
		}
	}
	n := len(slots)
	if len(files) > cap || len(files)*n <= edges {
		return nil
	}
	var trial []freightRow
	sum := 0.
	for i, d := range slots {
		for _, r := range old[d] {
			if retain && sums[r.from].count == n {
				continue
			}
			req[i] += r.share * r.lane.rate
		}
		sum += req[i]
	}
	if !(sum > 0) {
		return nil
	}
	for i, d := range slots {
		total, reserved, peaks := 0., 0., 0
		push := func(r freightRow) {
			trial = append(trial, r)
			total += r.share * r.lane.rate
			reserved += r.share * float64(r.lane.batches)
			peaks += int(math.Ceil(r.tripBatches()))
		}
		for _, r := range old[d] {
			if retain && sums[r.from].count == n {
				push(r)
			}
		}
		for _, u := range files {
			if retain && u.count == n {
				continue
			}
			if fast && u.count < n && u.quota*u.r.lane.rate*(60-u.r.lane.seconds/60) < float64(n)*u.r.lane.cargo {
				return nil
			}
			if ok, multi, _ := compatiblePair(u.r.from.tower, d.tower, rules); !ok || multi {
				return nil
			}
			r := u.r
			r.to = d
			r.share = u.quota * (req[i] / sum)
			if !validSailingShare(r.share) {
				return nil
			}
			push(r)
		}
		if total > d.limit+1e-8 || reserved > float64(d.batches)+1e-9 || peaks > d.batches {
			return nil
		}
	}
	return trial
}

// combineStationRoutes 只处理仍有手工站对的货物。优先凑成较大的相同收货集合，其次选择替代方案最少的塔。
// 同一收塔只参加一次分组，允许多次充当交换余量的第三塔。每次交换都按当前实物账重算。
func combineStationRoutes(ctx context.Context, rows []freightRow, masks map[*freightTower]uint64, rules map[laneKey]bool, quick bool, limit int) []freightRow {
	return mergeStationReceivers(ctx, rows, masks, rules, quick, limit, 0)
}

// mergeStationReceivers 按同星同货合并等价收料关系。指定货物时连同它已自动匹配的收槽一起重排，其他货物的行序和份额保持原样。
func mergeStationReceivers(ctx context.Context, rows []freightRow, masks map[*freightTower]uint64, rules map[laneKey]bool, quick bool, limit, item int) []freightRow {
	cols := map[freightKey][]*freightSlot{}
	var keys []freightKey
	old := map[*freightSlot][]freightRow{}
	critical := map[int]bool{}
	for _, r := range rows {
		if item > 0 && r.to.item != item {
			continue
		}
		k := freightKey{r.to.tower.id, r.to.item}
		if len(cols[k]) == 0 {
			keys = append(keys, k)
		}
		if len(old[r.to]) == 0 {
			cols[k] = append(cols[k], r.to)
		}
		old[r.to] = append(old[r.to], r)
		if masks[r.from.tower]&masks[r.to.tower] == 0 {
			critical[k.item] = true
		}
	}
	// 有限的排列预算先给收发两侧都多于组位的货物。重新关联其中已自动匹配的收塔，
	// 才能让原本跨越多个站组的其它收塔合并。第二轮仍可按原手动范围搜索。
	if limit > 0 {
		receivers, sources := map[int]int{}, map[int]int{}
		seen := map[*freightSlot]bool{}
		for _, k := range keys {
			receivers[k.item] += len(cols[k])
		}
		for _, r := range rows {
			if !seen[r.from] {
				seen[r.from] = true
				sources[r.from.item]++
			}
		}
		for item := range critical {
			if min(sources[item], receivers[item]) <= limit {
				delete(critical, item)
			}
		}
	}
	used := map[*freightSlot]bool{}
	available := func(d *freightSlot) bool {
		return !used[d] && (limit > 0 || masks[old[d][0].from.tower]&masks[d.tower] == 0)
	}
	starts := map[*freightSlot][]freightRow{}
	degree := map[*freightSlot]int{}
	type trial struct {
		d    []*freightSlot
		t    []freightRow
		cost int
	}
	budget := 3200000
	combinations := 24000
	for n := 5; n >= 2; n-- {
		var plans []trial
		clear(degree)
		for _, k := range keys {
			if ctx.Err() != nil {
				return nil
			}
			if !critical[k.item] {
				continue
			}
			var cand []*freightSlot
			for _, d := range cols[k] {
				if !available(d) {
					continue
				}
				cand = append(cand, d)
			}
			if len(cand) < n || n > 2 && len(cand) > 18 {
				continue
			}
			var pick []*freightSlot
			count := 0
			var choose func(int)
			choose = func(i int) {
				if count >= 3000 || combinations <= 0 || ctx.Err() != nil {
					return
				}
				if len(pick) < n {
					for j := i; j <= len(cand)-(n-len(pick)); j++ {
						pick = append(pick, cand[j])
						choose(j + 1)
						pick = pick[:len(pick)-1]
					}
					return
				}
				count++
				combinations--
				var t []freightRow
				t = spreadStationSources(pick, old, rules, true, quick)
				if t == nil {
					t = spreadStationSources(pick, old, rules, false, quick)
				}
				if t == nil && n == 2 {
					t = shareStationSources(pick[0], pick[1], old, rules, &budget, quick)
				}
				if t == nil {
					return
				}
				cost := len(t)
				for _, d := range pick {
					cost -= len(old[d])
					degree[d]++
				}
				plans = append(plans, trial{slices.Clone(pick), t, cost})
			}
			choose(0)
		}
		minDeg := func(t trial) int {
			m := 1 << 30
			for _, d := range t.d {
				m = min(m, degree[d])
			}
			return m
		}
		slices.SortStableFunc(plans, func(a, b trial) int { return cmp.Or(cmp.Compare(minDeg(a), minDeg(b)), cmp.Compare(a.cost, b.cost)) })
		for _, p := range plans {
			if slices.ContainsFunc(p.d, func(s *freightSlot) bool { return used[s] }) {
				continue
			}
			for _, d := range p.d {
				used[d] = true
			}
			starts[p.d[0]] = p.t
		}
		if n == 2 {
			for _, k := range keys {
				if ctx.Err() != nil {
					return nil
				}
				if !critical[k.item] || len(cols[k]) > 18 {
					continue
				}
				for i, a := range cols[k] {
					if !available(a) {
						continue
					}
				found:
					for _, b := range cols[k][i+1:] {
						if !available(b) {
							continue
						}
						for j := len(cols[k]) - 1; j >= 0; j-- {
							c := cols[k][j]
							if !available(c) || c == a || c == b {
								continue
							}
							t, next := exchangeStationSources(a, b, c, old, rules, &budget, quick)
							if t != nil {
								used[a] = true
								used[b] = true
								starts[a] = t
								delete(starts, b)
								old[c] = next
								starts[c] = next
								break found
							}
						}
					}
				}
			}
		}
	}
	if len(starts) == 0 {
		return nil
	}
	for k := range starts {
		used[k] = true
	}
	var out []freightRow
	for _, r := range rows {
		if t := starts[r.to]; t != nil {
			out = append(out, t...)
			delete(starts, r.to)
		}
		if !used[r.to] {
			out = append(out, r)
		}
	}
	return out
}
