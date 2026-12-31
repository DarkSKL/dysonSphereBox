package industryworkspace

// 文件职责：在已验的逐塔货单上减少手工站对，再缩短最慢接收槽的首船等待。
// 使用：分图、带口、机队和补仓全部完成后。边界：不动实物、进出货总量和各发槽分航程船时。候选不通过时保留原单。

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
)

// routeOrigin 区分同一发货槽对不同目的星的供货，不能用相同平均船时抵消。
type routeOrigin struct {
	slot *freightSlot
	lane *freightLane
}

type stationContract struct {
	rules    map[laneKey]bool
	lanes    []*freightLane
	sources  map[freightKey][]*freightSlot
	shares   map[routeOrigin]float64
	arrivals map[*freightSlot]float64
}

// stationRouteContract 原始全量货单已通过 checkRows。只在每对槽有唯一份额的实物订单上调整。
func stationRouteContract(rows []freightRow) *stationContract {
	c := stationContract{rules: map[laneKey]bool{}, sources: map[freightKey][]*freightSlot{}, shares: map[routeOrigin]float64{}, arrivals: map[*freightSlot]float64{}}
	seen := map[[2]*freightSlot]bool{}
	sources := map[*freightSlot]bool{}
	for _, r := range rows {
		pair := [2]*freightSlot{r.from, r.to}
		if seen[pair] || r.lane == nil || !canStartLot(r, true) {
			return nil
		}
		seen[pair] = true
		l := r.lane
		if !c.rules[l.key] {
			c.rules[l.key] = true
			c.lanes = append(c.lanes, l)
		}
		if !sources[r.from] {
			sources[r.from] = true
			k := freightKey{l.key.from, l.key.item}
			c.sources[k] = append(c.sources[k], r.from)
		}
		c.shares[routeOrigin{r.from, l}] += r.share
		c.arrivals[r.to] += r.share * l.rate
	}
	return &c
}

// accepts 用原单独立复算。每个发槽的每条原航向、每个收槽实收及逐对整船的上界都必须成立。
func (c *stationContract) accepts(m *freightManifest) bool {
	n := stationRouteContract(m.rows)
	if n == nil || len(c.shares) != len(n.shares) || len(c.arrivals) != len(n.arrivals) {
		return false
	}
	for src, share := range c.shares {
		q, ok := n.shares[src]
		if !ok || !freightEqual(share, q) || !freightEqual(share*src.lane.rate, q*src.lane.rate) {
			return false
		}
	}
	for d, rate := range c.arrivals {
		if q, ok := n.arrivals[d]; !ok || !freightEqual(rate, q) {
			return false
		}
	}
	return len(missingSharedLinks(m.rows)) == 0 && m.checkRows(c.lanes, c.sources) == nil
}

// stationChoice 优先消除手工建线。组位相同时，比较超时收槽数、最慢首船和首轮到齐情况。
type stationChoice struct {
	rows               []freightRow
	masks              map[*freightTower]uint64
	times              startupTimes
	manual, slow, late int
	longest            float64
}

func (b *Bundle) stationChoice(masks map[*freightTower]uint64) stationChoice {
	rows := b.freight.rows
	v := stationChoice{rows: rows, masks: masks, times: b.startupShipments(0)}
	manual := map[towerLink]bool{}
	for _, r := range rows {
		if masks[r.from.tower]&masks[r.to.tower] == 0 {
			manual[freightLink(r.from.tower, r.to.tower)] = true
		}
	}
	v.manual = len(manual)
	for _, t := range v.times.receipts {
		v.longest = max(v.longest, t.first)
		if t.first > 60 {
			v.slow++
		}
		if t.all > 60 {
			v.late++
		}
	}
	return v
}

func (v stationChoice) better(old stationChoice) bool {
	if v.slow > old.slow || v.manual > old.manual {
		return false
	}
	return cmp.Or(cmp.Compare(v.manual, old.manual), cmp.Compare(v.slow, old.slow), cmp.Compare(v.longest, old.longest), cmp.Compare(v.late, old.late), cmp.Compare(len(v.rows), len(old.rows))) < 0
}

// keepsCirculation 两个方向逐对追加首船可能增加实物周转量。若原料需额外外带，不采用这次换配。
func (b *Bundle) keepsCirculation(original *Bundle) bool {
	for _, site := range b.Report.Planets {
		if site.Power == nil {
			continue
		}
		for _, p := range site.Power.Sources {
			if p.Mode != "discharge" || p.Count <= 0 {
				continue
			}
			stock := b.accumulatorStock(p.PeerPlanetID, site.ID, p.Count, 0)
			if stock < 0 || stock > original.accumulatorStock(p.PeerPlanetID, site.ID, p.Count, 0) {
				return false
			}
		}
	}
	return true
}

// optimizeStationRoutes 先保留已有分组，只有整单条件改善才提交。站组冲突从所有原始槽重新建立，不能只看本次换入的货物。
func (b *Bundle) optimizeStationRoutes(ctx context.Context, free uint64, initial map[*freightTower]uint64) map[*freightTower]uint64 {
	original := b.freight
	if b.snapshot == nil || free&stationGroupBits == 0 || len(original.rows) < 2 || len(original.rows) > stationGroupMaxPairs/128 {
		return initial
	}
	c := stationRouteContract(original.rows)
	if c == nil {
		return initial
	}
	best := b.stationChoice(initial)
	if best.manual == 0 && best.slow == 0 {
		return initial
	}
	trial, m := *b, *original
	trial.freight = &m
	m.conflicts = nil
	keep := func(masks map[*freightTower]uint64, joined bool) bool {
		if len(masks) == 0 || ctx.Err() != nil {
			return false
		}
		v := trial.stationChoice(masks)
		if joined && (v.slow >= best.slow || v.late > best.late || v.longest > best.longest) {
			return false
		}
		if !v.better(best) || !c.accepts(&m) || !trial.keepsCirculation(b) {
			return false
		}
		if m.checkStationGroups(ctx, free, masks) != nil {
			return false
		}
		m.conflicts = nil
		if trial.checkFreightRules(c.rules) != nil {
			return false
		}
		best = v
		return true
	}
	var partial [][]freightRow
	try := func(rows []freightRow, prior map[*freightTower]uint64) bool {
		if ctx.Err() != nil || len(rows) == 0 {
			return false
		}
		m.rows, m.groups, m.conflicts = rows, prior, nil
		masks, err := m.matchStationGroups(ctx, free, true)
		if err != nil {
			return false
		}
		if len(masks) == 0 && best.manual > 0 && !slices.Equal(rows, original.rows) {
			partial = append(partial, rows)
		}
		return keep(masks, false)
	}
	// 在组位紧张时，优先替换慢槽的来源，再用剩余余量合并站组。若顺序不合适，
	// 则重取原货单，先求完整站组。每次均从最初的逐槽合同出发独立验收。
	cover := func(input []freightRow) bool {
		if len(input) == 0 || ctx.Err() != nil {
			return false
		}
		if try(input, nil) {
			return true
		}
		aligned := alignStationRoutes(ctx, input, c.rules)
		if len(aligned) == 0 {
			return false
		}
		if try(aligned, nil) {
			return true
		}
		m.rows = aligned
		masks, err := m.proposeStationGroups(ctx, free)
		if err != nil {
			return false
		}
		limit := bits.OnesCount64(free & stationGroupBits)
		for _, quick := range []bool{true, false} {
			for _, focus := range []int{limit, 0} {
				if try(combineStationRoutes(ctx, aligned, masks, c.rules, quick, focus), nil) {
					return true
				}
			}
		}
		return false
	}
	if best.manual > 0 {
		var warm []freightRow
		if best.slow > 0 {
			warm = shortenFirstArrivals(ctx, original.rows, c.rules, best.times, nil)
		}
		if !cover(warm) {
			cover(original.rows)
		}
		// 两种换配顺序均无法完整覆盖时，按整座发塔和各收槽的优先级拆分可自动分量。
		// 仍使用同一份货单契约和独立复核，不能拿更多超时接收槽换取更少手工站对。
		for _, rows := range partial {
			if best.manual == 0 || ctx.Err() != nil {
				break
			}
			m.rows, m.groups, m.conflicts = rows, nil, nil
			if masks, err := m.proposeStationGroups(ctx, free); err == nil {
				keep(masks, false)
			}
		}
	}
	// 整个优先级分量回退时，手工清单不一定包含真正挤占组位的货物。先在最佳货单的
	// 私有组位副本上补齐。仍有缺口时，按最近一次完整试配的冲突最多做两轮等价收槽合并。
	// 第一轮合并后有新的共同来源，下一轮才可能继续合并。只验收整单，失败不提交中间货单。
	if best.manual > 0 && ctx.Err() == nil {
		rows := best.rows
		for pass := 0; pass <= 2 && len(rows) > 0; pass++ {
			m.rows, m.groups, m.conflicts = rows, best.masks, nil
			var gap stationGroupGap
			masks, err := m.assignStationGroups(ctx, free, true, &gap)
			if err != nil || ctx.Err() != nil {
				break
			}
			if len(masks) > 0 {
				v := trial.stationChoice(masks)
				if v.late <= best.late && v.longest <= best.longest {
					keep(masks, false)
				}
				break
			}
			if pass == 2 || gap.item == 0 {
				break
			}
			rows = mergeStationReceivers(ctx, rows, nil, c.rules, true, 0, gap.item)
		}
	}
	if best.manual == 0 && best.slow > 0 && ctx.Err() == nil {
		start := best
		warm := shortenFirstArrivals(ctx, start.rows, c.rules, start.times, nil)
		if len(warm) > 0 && !try(warm, start.masks) {
			// 一次换配可能占满最后的组位。按等待从长到短逐项加入，舍弃破坏完整覆盖的那一项。
			first := func(s *freightSlot) float64 { return start.times.receipts[startupAddress(s)].first }
			m.rows = warm
			after := trial.startupShipments(0)
			var pending []*freightSlot
			selected := map[*freightSlot]bool{}
			for _, r := range start.rows {
				d := r.to
				if !selected[d] && first(d) > 60 && after.receipts[startupAddress(d)].first <= 60 {
					selected[d] = true
					pending = append(pending, d)
				}
			}
			slices.SortStableFunc(pending, func(a, b *freightSlot) int { return cmp.Compare(first(b), first(a)) })
			clear(selected)
			for _, s := range pending[:min(len(pending), 32)] {
				if ctx.Err() != nil {
					return initial
				}
				selected[s] = true
				if !try(shortenFirstArrivals(ctx, start.rows, c.rules, start.times, selected), best.masks) {
					delete(selected, s)
				}
			}
			// 单次交换会拆散原站组。只对尚未改善的槽再尝试一次联合分流。
			clear(selected)
			for _, d := range pending {
				if best.times.receipts[startupAddress(d)].first > 60 {
					selected[d] = true
				}
			}
			if len(selected) > 0 {
				planFirstArrivals(ctx, best.rows, c.rules, best.times, selected, func(rows []freightRow) bool {
					m.rows, m.groups, m.conflicts = rows, best.masks, nil
					masks, err := m.matchStationGroups(ctx, free, true)
					return err == nil && keep(masks, true)
				})
			}
		}
	}
	if ctx.Err() != nil {
		return initial
	}
	original.rows = best.rows
	return best.masks
}
