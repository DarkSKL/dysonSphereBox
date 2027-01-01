package industryworkspace

// 文件职责：把同源同货的目的地分配给实际发货槽，减少独立发船的整船尾数。
// 使用：指定站对的收货分配之前。边界：每槽的货量、船时和曲速补给不变，接收与双向兼容另验。

import (
	"cmp"
	"math"
	"slices"

	"DysonSphereBox/helper/transport"
)

// sparseLaneOffers 职责：按来源和物品选择较少占用整船的分发方案。使用：返回尚未指定收货槽的航线份额。
// 边界：只比较有限种稳定顺序，不承诺全局最优。候选无法复核时沿用原比例，原合同错误仍由逐塔终检拒绝。
func sparseLaneOffers(lanes []*freightLane, sources map[freightKey][]*freightSlot) map[*freightLane][]freightRow {
	groups := make(map[freightKey][]*freightLane)
	for _, l := range lanes {
		k := freightKey{l.key.from, l.key.item}
		groups[k] = append(groups[k], l)
	}
	out := make(map[*freightLane][]freightRow, len(lanes))
	for k, group := range groups {
		src := sources[k]
		if slices.ContainsFunc(src, func(s *freightSlot) bool { return len(s.sailings) > 0 }) {
			// 预充退件后已经按航程重签。只把各目的星的份额继续拆到实物接收槽。
			for _, l := range group {
				for _, s := range src {
					if f := s.sailings[l.key.to]; f > shareNoise {
						out[l] = append(out[l], freightRow{lane: l, from: s, share: f})
					}
				}
			}
			continue
		}
		var offered float64
		for _, s := range src {
			offered += s.load
		}
		if !(offered > 0) {
			continue
		}
		best := make(map[*freightLane][]freightRow, len(group))
		for _, l := range group {
			for _, s := range src {
				if f := s.load / offered; f > shareNoise {
					best[l] = append(best[l], freightRow{lane: l, from: s, share: f})
				}
			}
		}
		// 逻辑流：1. 以原配船为基准 => 2. 先把长短航线配成等平均船时的组合 => 3. 按实配货量切分 => 4. 逐槽复核。
		if len(group) > 1 && len(src) > 1 {
			score, ok := scoreSparseOffers(group, src, best)
			if ok {
				ordered := slices.Clone(src)
				slices.SortStableFunc(ordered, func(a, b *freightSlot) int { return cmp.Compare(b.load, a.load) })
				for _, reverse := range []bool{false, true} {
					packs := sparseLanePacks(group, reverse)
					for _, slots := range [][]*freightSlot{ordered, src} {
						candidate := make(map[*freightLane][]freightRow, len(group))
						for _, class := range packs {
							splitSparsePacks(class, slots, offered, candidate)
						}
						next, valid := scoreSparseOffers(group, src, candidate)
						if valid && slices.Compare(next[:], score[:]) < 0 {
							best, score = candidate, next
						}
					}
				}
			}
		}
		for _, l := range group {
			out[l] = best[l]
		}
	}
	return out
}

// sparsePack 职责：保存一条等均值航线或两条互补航线的实际件数。使用：整组同比切给发货槽。
// 边界：两条线须具有相同的每件翘曲器消耗，后续按原始航程复核。
type sparsePack struct {
	a, b *freightLane // 单线时 b 为空。
	x, y float64      // 分别属于 a 和 b 的件数/分钟。
}

// sparseLanePacks 职责：分别保持曲速与非曲速货量及其各自的加权平均船时。使用：重负荷航线优先配大槽。
// 边界：正常合同的曲速线每件消耗 2/单船件数。异常混载或舍入导致三项不守恒时由评分拒绝。
func sparseLanePacks(group []*freightLane, reverse bool) [2][]sparsePack {
	var classes [2][]*freightLane
	for _, l := range group {
		i := 0
		if l.warpers > 0 {
			i = 1
		}
		classes[i] = append(classes[i], l)
	}
	var packs [2][]sparsePack
	for i, lanes := range classes {
		if len(lanes) == 0 {
			continue
		}
		var rate, load float64
		for _, l := range lanes {
			rate += l.rate
			load += l.load
		}
		mean := load / rate
		slices.SortStableFunc(lanes, func(a, b *freightLane) int {
			return cmp.Compare(b.rate*b.seconds, a.rate*a.seconds)
		})
		var short, long []*freightLane
		for _, l := range lanes {
			switch {
			case math.Abs(l.load-mean*l.rate) <= shareNoise*l.load:
				packs[i] = append(packs[i], sparsePack{a: l, x: l.rate})
			case l.load < mean*l.rate:
				short = append(short, l)
			default:
				long = append(long, l)
			}
		}
		if reverse {
			slices.Reverse(long)
		}
		// 每轮耗尽至少一条线。低于均值的船时缺口正好抵消另一条的超额，整组可按任意比例切分。
		var x, y float64
		for len(short) > 0 && len(long) > 0 {
			a, b := short[0], long[0]
			if x == 0 {
				x = a.rate
			}
			if y == 0 {
				y = b.rate
			}
			low, high := mean-a.load/a.rate, b.load/b.rate-mean
			p := sparsePack{a: a, b: b, x: x, y: y}
			if x*low <= y*high {
				p.y = min(y, x*low/high)
			} else {
				p.x = min(x, y*high/low)
			}
			packs[i] = append(packs[i], p)
			x, y = x-p.x, y-p.y
			if x == 0 {
				short = short[1:]
			}
			if y == 0 {
				long = long[1:]
			}
		}
		// 保留尾差的真实货量。不能据此额外提供一艘船或丢弃剩余合同。
		for _, l := range short {
			if x == 0 {
				x = l.rate
			}
			packs[i] = append(packs[i], sparsePack{a: l, x: x})
			x = 0
		}
		for _, l := range long {
			if y == 0 {
				y = l.rate
			}
			packs[i] = append(packs[i], sparsePack{a: l, x: y})
			y = 0
		}
		slices.SortStableFunc(packs[i], func(a, b sparsePack) int {
			return cmp.Compare(b.x+b.y, a.x+a.y)
		})
	}
	return packs
}

// splitSparsePacks 职责：用两份有序区间的交集分配每槽件数。使用：各曲速类别独立调用。
// 边界：同一发货槽向同一目的的多次分配合并为一份，不能重复上取整或覆盖已写的份额。
func splitSparsePacks(packs []sparsePack, slots []*freightSlot, load float64, rows map[*freightLane][]freightRow) {
	var rate float64
	for _, p := range packs {
		rate += p.x + p.y
	}
	j := 0
	var left float64
	for _, s := range slots {
		room := rate * (s.load / load)
		add := func(l *freightLane, f float64) {
			if f <= shareNoise {
				return
			}
			r := rows[l]
			if n := len(r); n > 0 && r[n-1].from == s {
				r[n-1].share += f
				return
			}
			rows[l] = append(r, freightRow{lane: l, from: s, share: f})
		}
		for room > 0 && j < len(packs) {
			p := packs[j]
			if left == 0 {
				left = p.x + p.y
			}
			take := min(room, left)
			f := take / (p.x + p.y)
			add(p.a, f*(p.x/p.a.rate))
			if p.b != nil {
				add(p.b, f*(p.y/p.b.rate))
			}
			room -= take
			left -= take
			if left == 0 {
				j++
			}
		}
	}
}

// scoreSparseOffers 职责：逐线核对总量并按源槽重算货量、船时和补给。使用：依次最小化最重目的的整船数、边数、总整船数。
// 边界：按每个真实来源分别上取整，只计算收货分流前的下界，仍需逐对复验。
func scoreSparseOffers(group []*freightLane, src []*freightSlot, rows map[*freightLane][]freightRow) ([3]int, bool) {
	var score [3]int
	var rate, load float64
	used := make(map[*freightSlot][3]float64, len(src))
	for _, l := range group {
		rate += l.rate
		load += l.load
		var total float64
		peak := 0
		for _, r := range rows[l] {
			f := r.share
			n, err := transport.InboundBatches(l.rate*f, l.seconds, l.cargo)
			if err != nil || !(f > shareNoise) {
				return score, false
			}
			peak += n
			total += f
			u := used[r.from]
			u[0] += l.rate * f
			u[1] += l.load * f
			u[2] += l.warpers * f
			used[r.from] = u
		}
		if !freightEqual(total, 1) {
			return score, false
		}
		score[0] = max(score[0], peak)
		score[1] += len(rows[l])
		score[2] += peak
	}
	for _, s := range src {
		u := used[s]
		if !freightEqual(u[0], rate*s.load/load) || !freightEqual(u[1], s.load) || !freightEqual(u[2], s.warpers) {
			return score, false
		}
	}
	return score, true
}
