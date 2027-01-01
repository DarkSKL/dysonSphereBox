package industryworkspace

// 文件职责：在已核实船时和各收槽吞吐量不变的条件下，让慢槽也接到有能力及时发船的塔。
// 使用：候选分组确定前。边界：只使用原合同实物流量，不能降低起运比例或假设游戏按表派船。

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// shortenFirstArrivals 从同星同货的快槽中换出一份流量。慢槽的首船须能按新目的数出发，不能靠抢占轮发顺序。
// 只产生候选，船队排队及其它货物的变化由整表复算。拒绝拆动必须独立到仓的货物。
func shortenFirstArrivals(ctx context.Context, rows []freightRow, rules map[laneKey]bool, times startupTimes, allow map[*freightSlot]bool) []freightRow {
	return planFirstArrivals(ctx, rows, rules, times, allow, nil)
}

// planFirstArrivals 常规换配只取首轮余量最大的快源。站组不足时逐项尝试换配与邻槽合并的组合，
// 由调用方在整张货单上复核后决定是否接受，不把试配写回原槽。
func planFirstArrivals(ctx context.Context, rows []freightRow, rules map[laneKey]bool, times startupTimes, allow map[*freightSlot]bool, accept func([]freightRow) bool) []freightRow {
	// 合并失败仍可沿用全部原站组。限制邻槽枚举和整单配对次数，避免在拥挤工地反复重建整张图。
	comparisons, trials := 16384, 16
	before := func(s *freightSlot) float64 { return times.receipts[startupAddress(s)].first }
	cols := map[*freightSlot][]freightRow{}
	slots := map[freightKey][]*freightSlot{}
	var cold []*freightSlot
	for _, r := range rows {
		d := r.to
		k := freightKey{d.tower.id, d.item}
		if len(cols[d]) == 0 {
			slots[k] = append(slots[k], d)
			if (allow == nil || allow[d]) && before(d) > 60 && !d.direct && d.storageSeconds == 0 {
				cold = append(cold, d)
			}
		}
		cols[d] = append(cols[d], r)
	}
	slices.SortStableFunc(cold, func(a, b *freightSlot) int { return cmp.Compare(before(b), before(a)) })
	changes := map[*freightSlot]bool{}
	valid := func(d *freightSlot, p []freightRow) bool {
		booked, trips, total := 0., 0, 0.
		for _, r := range p {
			booked += r.share * float64(r.lane.batches)
			trips += int(math.Ceil(r.tripBatches()))
			total += r.lane.rate * r.share
			if !validSailingShare(r.share) {
				return false
			}
		}
		return trips <= d.batches && booked <= float64(d.batches)+1e-9 && total <= d.limit+1e-8
	}
	sell := func(v []freightRow, i int, give float64, other freightRow, to *freightSlot) []freightRow {
		p := slices.Clone(v)
		w := p[i].share - give/p[i].lane.rate
		other.to = to
		other.share = give / other.lane.rate
		// 同一物理来源已经供货时直接并入，这一对槽只占用一船首发。
		if j := slices.IndexFunc(p, func(r freightRow) bool { return r.from == other.from }); j >= 0 {
			if p[j].lane != other.lane || i == j {
				return nil
			}
			p[j].share += other.share
			if math.Abs(w) < 1e-15 {
				return slices.Delete(p, i, i+1)
			}
			p[i].share = w
			return p
		}
		if math.Abs(w) < 1e-15 {
			p[i] = other
		} else {
			p[i].share = w
			p = append(p, other)
		}
		return p
	}
	budget := 100000
	for _, a := range cold {
		if ctx.Err() != nil {
			return nil
		}
		if budget < 0 {
			break
		}
		key := freightKey{a.tower.id, a.item}
		shipment := map[*freightSlot]float64{}
		freq := map[*freightSlot]int{}
		for _, d := range slots[key] {
			for _, r := range cols[d] {
				shipment[r.from] += r.share * r.lane.rate
				freq[r.from]++
			}
		}
		speed := func(r freightRow) float64 { return shipment[r.from] * (60 - r.lane.seconds/60) / r.lane.cargo }
		fast := func(v []freightRow) bool {
			for _, r := range v {
				if speed(r) >= float64(freq[r.from]) {
					return true
				}
			}
			return false
		}
		can := func(from, to *freightSlot) bool {
			ok, more, _ := compatiblePair(from.tower, to.tower, rules)
			return ok && !more
		}
		var pa, pb []freightRow
		var chosen *freightSlot
		best := 0.
		for _, b := range slots[key] {
			if budget < 0 {
				break
			}
			if a == b || b.direct || b.storageSeconds != 0 || !fast(cols[b]) {
				continue
			}
			for j, x := range cols[b] {
				if budget < 0 {
					break
				}
				if speed(x) < float64(freq[x.from]) || !can(x.from, a) || slices.ContainsFunc(cols[a], func(r freightRow) bool { return r.from == x.from }) {
					continue
				}
				for i, y := range cols[a] {
					budget--
					if budget < 0 {
						break
					}
					if !can(y.from, b) {
						continue
					}
					q := min(y.lane.rate*y.share, x.lane.rate*x.share)
					if q <= 0 {
						continue
					}
					if _, multi, _ := compatiblePair(x.from.tower, x.to.tower, rules); multi && x.share*x.lane.rate <= q {
						continue
					}
					if _, multi, _ := compatiblePair(y.from.tower, y.to.tower, rules); multi && y.share*y.lane.rate <= q {
						continue
					}
					u := sell(cols[a], i, q, x, a)
					v := sell(cols[b], j, q, y, b)
					if len(u) == 0 || len(v) == 0 || !valid(a, u) || !valid(b, v) {
						continue
					}
					// 合并旧边与新增目的地分别计数，不能从收槽总行数反推各发槽的轮发次数。
					dx, dy := 1, 0
					if !slices.ContainsFunc(v, func(r freightRow) bool { return r.from == x.from }) {
						dx--
					}
					if !slices.ContainsFunc(cols[b], func(r freightRow) bool { return r.from == y.from }) {
						dy++
					}
					if !slices.ContainsFunc(u, func(r freightRow) bool { return r.from == y.from }) {
						dy--
					}
					if dy > 0 && speed(y) < float64(freq[y.from]+dy) {
						continue
					}
					if speed(x) < float64(freq[x.from]+dx) {
						continue
					}
					freq[x.from] += dx
					freq[y.from] += dy
					safe := fast(u) && fast(v)
					f := speed(x) / float64(freq[x.from])
					freq[x.from] -= dx
					freq[y.from] -= dy
					if safe && accept != nil {
						// 让出快源的收槽与相邻收槽改用相同的一批来源，给新增站对腾出组位。
						for _, peer := range slots[key] {
							if peer == a || peer == b || peer.direct || peer.storageSeconds != 0 {
								continue
							}
							if comparisons <= 0 || trials <= 0 || ctx.Err() != nil {
								return nil
							}
							comparisons--
							group := []*freightSlot{b, peer}
							inputs := map[*freightSlot][]freightRow{b: v, peer: cols[peer]}
							joined := spreadStationSources(group, inputs, rules, false, false)
							if len(joined) == 0 {
								continue
							}
							proposal := make([]freightRow, 0, len(rows)+len(joined))
							for _, row := range rows {
								if row.to != a && row.to != b && row.to != peer {
									proposal = append(proposal, row)
								}
							}
							proposal = append(proposal, u...)
							proposal = append(proposal, joined...)
							trials--
							if accept(proposal) {
								return proposal
							}
						}
						continue
					}
					if safe && f > best {
						chosen = b
						pa, pb = u, v
						best = f
					}
				}
			}
		}
		if chosen != nil {
			cols[a] = pa
			cols[chosen] = pb
			changes[a] = true
			changes[chosen] = true
		}
	}
	if len(changes) == 0 {
		return nil
	}
	type pair struct{ a, b *freightSlot }
	data := map[pair]freightRow{}
	for d := range changes {
		for _, r := range cols[d] {
			data[pair{r.from, r.to}] = r
		}
	}
	var out []freightRow
	for _, r := range rows {
		if !changes[r.to] {
			out = append(out, r)
			continue
		}
		id := pair{r.from, r.to}
		if u, ok := data[id]; ok {
			out = append(out, u)
			delete(data, id)
		}
	}
	for _, r := range rows {
		if changes[r.to] {
			for _, p := range cols[r.to] {
				id := pair{p.from, p.to}
				if u, ok := data[id]; ok {
					out = append(out, u)
					delete(data, id)
				}
			}
		}
	}
	return out
}
