package industryworkspace

// 文件职责：让承担同样航向和份额的发货塔尽量对应相同的一批收货塔。
// 使用：原逐塔货单已核准且仍需手动建立航线时。边界：仅交换等量同向货物，不改实物塔、原定船时或槽位实收量。

import (
	"cmp"
	"context"
	"slices"
)

// compareFreightSlot 用施工图地址稳定排序，不能用指针或存档运行时的站号决定分组。
func compareFreightSlot(a, b *freightSlot) int {
	x, y := a.tower, b.tower
	return cmp.Or(cmp.Compare(x.id, y.id), cmp.Compare(x.sheet, y.sheet), cmp.Compare(x.index, y.index), cmp.Compare(a.number, b.number))
}

// alignStationRoutes 先排能填满一批整船仓位的同型塔，零头最后分配，减少同一发货塔在不同航向上跨组。
// 一个塔对会同时开启两端的其它货物。同塔重复航向、多货互通或换配后发生冲突的货单都保留原样。
func alignStationRoutes(ctx context.Context, rows []freightRow, contracts map[laneKey]bool) []freightRow {
	type leg struct {
		lane  *freightLane
		share float64
	}
	type batch struct {
		from []int
		to   map[*freightSlot]int
	}
	key := func(i int) leg { return leg{rows[i].lane, rows[i].share} }
	compare := func(i, j int) int {
		a, b := key(i), key(j)
		x, y := a.lane.key, b.lane.key
		return cmp.Or(cmp.Compare(x.item, y.item), cmp.Compare(x.from, y.from), cmp.Compare(x.to, y.to), cmp.Compare(a.share, b.share))
	}
	total := map[*freightSlot]int{}
	byTower := map[*freightTower][]int{}
	var towers []*freightTower
	for i, row := range rows {
		t := row.from.tower
		if len(byTower[t]) == 0 {
			towers = append(towers, t)
		}
		byTower[t] = append(byTower[t], i)
		total[row.to]++
	}
	var orders [][]int
	for _, t := range towers {
		if ctx.Err() != nil {
			return nil
		}
		lines := byTower[t]
		slices.SortFunc(lines, compare)
		safe := true
		for j, i := range lines {
			r := rows[i]
			ok, multi, _ := compatiblePair(t, r.to.tower, contracts)
			if !ok || multi || r.to.batches <= 0 || j > 0 && r.lane == rows[lines[j-1]].lane {
				safe = false
				break
			}
		}
		if safe {
			orders = append(orders, lines)
		}
	}
	order := func(a, b []int) int { return slices.CompareFunc(a, b, compare) }
	slices.SortStableFunc(orders, order)
	var groups [][][]int
	for len(orders) > 0 {
		n := 1
		for n < len(orders) && order(orders[0], orders[n]) == 0 {
			n++
		}
		groups = append(groups, orders[:n])
		orders = orders[n:]
	}
	slices.SortStableFunc(groups, func(a, b [][]int) int {
		return cmp.Or(len(b[0])-len(a[0]), len(b)-len(a), cmp.Compare(slices.Min(a[0]), slices.Min(b[0])))
	})
	for _, g := range groups {
		slices.SortFunc(g, func(a, b []int) int { return compareFreightSlot(rows[a[0]].from, rows[b[0]].from) })
	}
	batches := map[leg]*batch{}
	for _, tail := range []bool{false, true} {
		for _, g := range groups {
			size := rows[g[0][0]].to.batches
			end := len(g) - len(g)%size
			take := g[:end]
			if tail {
				take = g[end:]
			}
			for _, list := range take {
				for _, i := range list {
					k := key(i)
					b := batches[k]
					if b == nil {
						b = &batch{to: map[*freightSlot]int{}}
						batches[k] = b
					}
					b.from = append(b.from, i)
					b.to[rows[i].to]++
				}
			}
		}
	}
	trial := slices.Clone(rows)
	for _, b := range batches {
		if ctx.Err() != nil {
			return nil
		}
		if len(b.to) < 2 {
			continue
		}
		var dst []*freightSlot
		for s := range b.to {
			dst = append(dst, s)
		}
		slices.SortFunc(dst, func(a, c *freightSlot) int {
			return cmp.Or(b.to[c]-b.to[a], total[a]-total[c], compareFreightSlot(a, c))
		})
		j := 0
		safe := true
		for _, d := range dst {
			for range b.to[d] {
				i := b.from[j]
				j++
				ok, more, _ := compatiblePair(rows[i].from.tower, d.tower, contracts)
				if !ok || more {
					safe = false
					break
				}
				trial[i].to = d
			}
			if !safe {
				break
			}
		}
		if !safe {
			for _, i := range b.from {
				trial[i] = rows[i]
			}
		}
	}
	return trial
}
