package industryworkspace

// 文件职责：在独立的整船上界与原航线预留同时可行时，给一对收塔配齐同一批发塔。
// 使用：等比例分流失败后。边界：只改同一航向上的份额，所有结果仍需逐槽、逐塔和整线复核。

import (
	"cmp"
	"math"
	"slices"
)

// stationFlow 描述一个发槽在两座收塔上的总量。step 为一船在途可承担的每分钟流量，cost 为单位流量的合同预留。
type stationFlow struct {
	r                              freightRow
	rate, step, cost, lo, hi, init float64
}

// shareStationSources 让两座同星收塔可从完全相同的一批发塔进货，两个收塔才能合成一个站组。
// 先枚举每个发槽分给两塔的整船数，再在对应的连续流量区间内校验两塔的合同预留。
// 限定枚举成本，超出预算或无可行解都保留原货单。
func shareStationSources(a, b *freightSlot, orig map[*freightSlot][]freightRow, cc map[laneKey]bool, attempts *int, quick bool) []freightRow {
	if a == b || a.batches > 32 || b.batches > 32 || a.batches < 1 || b.batches < 1 || a.item != b.item || a.tower.id != b.tower.id || a.storageSeconds != 0 || b.storageSeconds != 0 || a.direct || b.direct {
		return nil
	}
	var p []stationFlow
	total, demand := 0., 0.
	pos := map[*freightSlot]int{}
	for _, slot := range [2]*freightSlot{a, b} {
		for _, r := range orig[slot] {
			if !(r.lane.seconds > 0 && r.lane.cargo > 0) {
				return nil
			}
			if _, ok := pos[r.from]; !ok {
				for _, d := range [2]*freightSlot{a, b} {
					if ok, more, _ := compatiblePair(r.from.tower, d.tower, cc); !ok || more {
						return nil
					}
				}
				pos[r.from] = len(p)
				p = append(p, stationFlow{r: r, step: 60 * r.lane.cargo / r.lane.seconds * (1 - 1e-10), cost: float64(r.lane.batches) / r.lane.rate})
			}
			rate := r.share * r.lane.rate
			if r.lane != p[pos[r.from]].r.lane {
				return nil
			}
			p[pos[r.from]].rate += rate
			total += rate
			if slot == a {
				demand += rate
			}
		}
	}
	n := len(p)
	if n > min(a.batches, b.batches) || 2*n <= len(orig[a])+len(orig[b]) || !(total > demand && demand > 0) {
		return nil
	}
	ratio := demand / total
	var meanBook float64
	floor := make([]float64, n)
	order := make([]int, n)
	back := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		v := p[i]
		if quick && v.rate*(60-v.r.lane.seconds/60) < 2*v.r.lane.cargo {
			return nil
		}
		// 尽量保证每路在 50 分钟内可出一船，低流量保留近四分之一给另一座塔。
		floor[i] = max(min(v.r.lane.cargo/50, v.rate*.24), v.r.lane.rate*shareNoise*2)
		if !(floor[i] < v.rate/2) {
			return nil
		}
		meanBook += v.rate * v.cost
		order[i] = i
		back[i] = back[i+1] + max(2, int(math.Ceil(v.rate/v.step)))
	}
	if back[0] > a.batches+b.batches {
		return nil
	}
	slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(p[i].cost, p[j].cost) })
	low, high := make([]float64, n), make([]float64, n)
	var out []freightRow
	solve := func() bool {
		// 给定总量时按单位预留正反排序，求出第一座塔能选的最小、最大预留。插值仍在每槽允许的区间内。
		book := func(reverse bool, dst []float64) float64 {
			want := demand
			for i, v := range p {
				dst[i] = v.lo
				want -= v.lo
			}
			score := 0.
			for l := range order {
				if reverse {
					l = n - l - 1
				}
				i := order[l]
				v := p[i]
				grant := max(0., min(want, v.hi-dst[i]))
				dst[i] += grant
				want -= grant
				score += dst[i] * v.cost
			}
			if math.Abs(want) > 1e-9 {
				return math.NaN()
			}
			return score
		}
		lo, hi := book(false, low), book(true, high)
		if !(lo <= float64(a.batches)+1e-10 && hi >= meanBook-float64(b.batches)-1e-10) {
			return false
		}
		target := max(meanBook-float64(b.batches), min(float64(a.batches), meanBook*ratio))
		f := .5
		if hi-lo > 1e-12 {
			f = max(0., min(1., (target-lo)/(hi-lo)))
		}
		rows := make([]freightRow, 0, n*2)
		ka, kb := 0, 0
		for i, v := range p {
			q := low[i] + (high[i]-low[i])*f
			u, w := v.r, v.r
			u.to = a
			u.share = q / u.lane.rate
			w.to = b
			w.share = (v.rate - q) / w.lane.rate
			if !validSailingShare(u.share) || !validSailingShare(w.share) {
				return false
			}
			ka += int(math.Ceil(u.tripBatches()))
			kb += int(math.Ceil(w.tripBatches()))
			rows = append(rows, u, w)
		}
		if ka > a.batches || kb > b.batches {
			return false
		}
		out = rows
		return true
	}
	left := min(*attempts, 12000)
	var try func(int, int, int, float64) bool
	try = func(i, x, y int, top float64) bool {
		if left <= 0 || x < n-i || y < n-i || x+y < back[i] {
			return false
		}
		left--
		(*attempts)--
		if i == n {

			if top < demand-1e-10 {
				return false
			}
			sum := 0.
			for _, v := range p {
				sum += v.lo
			}
			// 余下的第二塔仓位可以接纳更多流量，从而降低第一塔的必需进货量。
			if sum > demand+1e-10 && y > 0 {
				for ; y > 0; y-- {
					best, j := 0., -1
					for l, v := range p {
						gain := min(v.step, v.lo-floor[l])
						if gain > best {
							j = l
							best = gain
						}
					}
					if j < 0 {
						break
					}
					p[j].lo -= best
					sum -= best
				}
			}
			return sum <= demand+1e-10 && solve()
		}
		v := &p[i]
		maxK := min(int(math.Ceil((v.rate-floor[i])/v.step)), x-(n-1-i))
		start := min(maxK, max(1, int(math.Ceil(v.rate*ratio/v.step))))
		for j := 0; j < 2*maxK; j++ {
			k := start + (j+1)/2
			if j%2 == 0 {
				k = start - j/2
			}
			if k < 1 || k > maxK {
				continue
			}
			v.hi = min(v.rate-floor[i], float64(k)*v.step)
			kk := max(1, int(math.Ceil((v.rate-v.hi)/v.step-1e-12)))
			v.lo = max(floor[i], v.rate-float64(kk)*v.step)
			v.init = v.lo
			if v.hi < v.lo-1e-10 {
				continue
			}
			if try(i+1, x-k, y-kk, top+v.hi) {
				return true
			}
			if left <= 0 {
				break
			}
			for u := 0; u < i; u++ {
				p[u].lo = p[u].init
			}
		}
		return false
	}
	if try(0, a.batches, b.batches, 0) {
		return out
	}
	return nil
}
