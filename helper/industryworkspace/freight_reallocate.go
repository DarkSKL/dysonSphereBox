package industryworkspace

// 文件职责：在单一收货比例不可行时联合分配同货的各条来路。使用：手动站对二次配平。
// 边界：不改任一发货塔对各目的星的发货量、配船或翘曲器，不突破各收货槽的实物容量。

import (
	"context"
	"errors"
	"fmt"
	"math"

	"DysonSphereBox/helper/industryplan"
)

// reallocateFreight 职责：按目的星和物品共享接收额度。使用：普通配对出现局部禁边后。
// 边界：整塔航线同时开放双向物品，撤掉没有真实运量的共塔连接后需重算两端。
func reallocateFreight(ctx context.Context, lanes []*freightLane, sources, sinks map[freightKey][]*freightSlot, loads map[freightKey]float64, inbound map[freightKey]industryplan.InboundCargo, contracts map[laneKey]bool) ([]freightRow, error) {
	groups := map[freightKey][]*freightLane{}
	var order []freightKey
	for _, l := range lanes {
		dst := freightKey{l.key.to, l.key.item}
		if len(groups[dst]) == 0 {
			order = append(order, dst)
		}
		groups[dst] = append(groups[dst], l)
	}
	excluded := map[towerLink]bool{}
	for {
		var rows []freightRow
		for _, dst := range order {
			var part []freightRow
			var split error
			for _, l := range groups[dst] {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				src := freightKey{l.key.from, l.key.item}
				r, err := pairLane(l, sources[src], sinks[dst], loads[src], inbound[dst], contracts, false, excluded)
				if err != nil {
					if !errors.Is(err, errFreightSplit) || len(groups[dst]) < 2 {
						return nil, fmt.Errorf("星球 %d 至 %d 的物品 %d：%w", src.id, dst.id, dst.item, err)
					}
					split = err
				}
				part = append(part, r...)
			}
			if split != nil {
				solved, err := allocateReceivers(ctx, groups[dst], sources, sinks[dst], contracts, excluded)
				if err != nil {
					return nil, fmt.Errorf("星球 %d 物品 %d：%v，联合分配失败：%w", dst.id, dst.item, split, err)
				}
				part = solved
			}
			rows = append(rows, part...)
		}
		missing := missingSharedLinks(rows)
		if len(missing) == 0 {
			return rows, nil
		}
		for pair := range missing {
			excluded[pair] = true
		}
	}
}

// freightOffer 职责：合并同一来路中可连接收货槽完全相同的发货塔。使用：缩小约束表。
// 边界：只合并求解，写回时逐塔恢复原派遣比例。
type freightOffer struct {
	lane           *freightLane
	slots          []*freightSlot
	load, ordinary float64 // 未按航程分塔的船时及其占比，保留原先逐组归一的运算顺序。
	share          float64 // 本组对当前目的星的合计份额，含逐槽锁定的分航程份额。
}

// freightEdge 职责：标记一组发货塔可选的实物收货槽。使用：分配变量与施工行互转。
// 边界：同塔其它货物至少有一种同时匹配时，须保留可行的共用连接。
type freightEdge struct {
	offer, sink int
	shared      bool
}

// allocateReceivers 职责：每个变量表示一组发货塔向某收货槽分配的比例。使用：仅求解受阻的单个收货货种。
// 边界：发货约束为满额，收货速率与各来路的预订整船数分别计入，不能用短途空仓抵掉超量来货。
func allocateReceivers(ctx context.Context, lanes []*freightLane, sources map[freightKey][]*freightSlot, sinks []*freightSlot, contracts map[laneKey]bool, excluded map[towerLink]bool) ([]freightRow, error) {
	var offers []freightOffer
	var edges []freightEdge
	for _, l := range lanes {
		src := sources[freightKey{l.key.from, l.key.item}]
		supply, total, err := laneSupply(l, src)
		if err != nil {
			return nil, err
		}
		first := len(offers)
		patterns := map[string]int{}
		mask := make([]byte, len(sinks))
		for index, s := range src {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if supply[index] == 0 {
				continue
			}
			clear(mask)
			for j, d := range sinks {
				ok, shared, _ := compatiblePair(s.tower, d.tower, contracts)
				if ok && !excluded[freightLink(s.tower, d.tower)] {
					mask[j] = 1
					if shared {
						mask[j] = 2
					}
				}
			}
			i, found := patterns[string(mask)]
			if !found {
				i = len(offers)
				patterns[string(mask)] = i
				offers = append(offers, freightOffer{lane: l})
				before := len(edges)
				for j, v := range mask {
					if v != 0 {
						edges = append(edges, freightEdge{i, j, v == 2})
					}
				}
				if len(edges) == before {
					return nil, fmt.Errorf("星球 %d 的发货塔 #%d 已无可同时配平的对端", l.key.from, s.tower.index)
				}
			}
			o := &offers[i]
			o.slots = append(o.slots, s)
			if len(s.sailings) != 0 {
				o.share += supply[index]
			} else {
				o.load += s.load
			}
		}
		for i := first; i < len(offers); i++ {
			o := &offers[i]
			o.ordinary = o.load / total
			o.share += o.ordinary
		}
	}
	flow, err := solveReceiverShares(ctx, offers, sinks, edges)
	if err != nil {
		return nil, err
	}
	var rows []freightRow
	for k, f := range flow {
		e := edges[k]
		o := offers[e.offer]
		for _, s := range o.slots {
			// 求解器只决定本组送到各收货槽的比例，每塔锁定的出发份额仍按原航向展开。
			share := f * s.sailings[o.lane.key.to]
			if len(s.sailings) == 0 {
				share = f * o.ordinary * (s.load / o.load)
			}
			if share > shareNoise {
				rows = append(rows, freightRow{o.lane, s, sinks[e.sink], share})
			}
		}
	}
	return rows, nil
}

// solveReceiverShares 职责：在非负的速率和批次余额内最大化可分配比例。使用：只有每组都能达到 1 才交付。
// 边界：所有约束均为上界，初始空解可行。限制局部工作表大小，不能为求解耗尽系统余量。
func solveReceiverShares(ctx context.Context, offers []freightOffer, sinks []*freightSlot, edges []freightEdge) ([]float64, error) {
	g, n := len(offers), len(edges)
	m := g + 2*len(sinks)
	if m+2 > (2<<20)/(n+1) {
		return nil, fmt.Errorf("局部收货约束表过大，需要分拆冲突塔")
	}
	table := make([][]float64, m+2)
	basic, free := make([]int, m), make([]int, n)
	for i := range table {
		table[i] = make([]float64, n+1)
		if i < m {
			basic[i] = n + i
		}
	}
	for i := range offers {
		table[i][n] = 1
	}
	for j, d := range sinks {
		table[g+2*j][n] = d.limit
		table[g+2*j+1][n] = float64(d.batches)
	}
	for k, e := range edges {
		free[k] = k
		o := offers[e.offer]
		table[e.offer][k] = 1
		table[g+2*e.sink][k] = o.share * o.lane.rate
		table[g+2*e.sink+1][k] = o.share * float64(o.lane.batches)
		table[m][k] = -1
	}
	for _, row := range table[g:m] {
		if math.IsInf(row[n], 1) {
			clear(row)
			continue
		}
		scale := row[n]
		for _, v := range row[:n] {
			scale = max(scale, v)
		}
		if scale > 0 {
			for k := range row {
				row[k] /= scale
			}
		}
	}
	// 松弛量作为初始基，按变量编号破同分，避免饱和槽之间反复交换。
	flow := make([]float64, n)
	obj, plans := m, 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		col := -1
		for k, id := range free {
			// 主目标已满额时仅允许沿不损失货量的方向寻找更多共塔连接。
			if obj != m && math.Abs(table[m][k]) > shareNoise {
				continue
			}
			if table[obj][k] < -shareNoise && (col < 0 || id < free[col]) {
				col = k
			}
		}
		if col < 0 {
			// 若不同满额方案分别能使用若干共塔连接，取其平均可同时提供真实的正向、反向份额。
			total := make([]float64, g)
			progress := plans == 0
			for i, k := range basic {
				if k < n {
					v := table[i][n]
					if !progress && edges[k].shared && flow[k] <= shareNoise && v > shareNoise {
						progress = true
					}
					total[edges[k].offer] += v
				}
			}
			for i, f := range total {
				if !freightEqual(f, 1) {
					return nil, fmt.Errorf("来自星球 %d 的部分船时无法同时满足收货速率和整船上限", offers[i].lane.key.from)
				}
			}
			if !progress {
				break
			}
			for i, k := range basic {
				if k < n {
					flow[k] += table[i][n]
				}
			}
			plans++
			obj = m + 1
			clear(table[obj])
			needs := func(k int) bool { return k < n && edges[k].shared && flow[k] <= shareNoise }
			for j, k := range free {
				if needs(k) {
					table[obj][j] = -1
				}
			}
			for i, k := range basic {
				if needs(k) {
					for j, v := range table[i] {
						table[obj][j] += v
					}
				}
			}
			continue
		}
		r := -1
		step := math.Inf(1)
		for i, row := range table[:m] {
			if row[col] <= shareNoise {
				continue
			}
			ratio := max(0, row[n]) / row[col]
			if r < 0 || ratio < step || ratio == step && basic[i] < basic[r] {
				step, r = ratio, i
			}
		}
		if r < 0 {
			return nil, fmt.Errorf("无法确定收货槽的可分配余量")
		}
		pivot := table[r]
		div := pivot[col]
		pivot[col] = 1
		for j := range pivot {
			pivot[j] /= div
		}
		for i, row := range table {
			if i == r || row[col] == 0 {
				continue
			}
			f := row[col]
			row[col] = 0
			for j, v := range pivot {
				row[j] -= f * v
			}
		}
		basic[r], free[col] = free[col], basic[r]
	}
	for k := range flow {
		flow[k] /= float64(plans)
	}
	return flow, nil
}
