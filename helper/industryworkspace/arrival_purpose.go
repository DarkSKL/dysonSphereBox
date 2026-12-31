package industryworkspace

// 文件职责：把同货兼有生产进料和独立交付时的整船缺口按去向分开。
// 使用：分图已核过仓位和制造带速后。边界：不能拿多余的中继容量冲抵没有入仓的交付。

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// arrivalAddition 额外中继逐口计入机位与用电。独立交付只扩专仓，不附带本地转运。
type arrivalAddition struct {
	rates      []float64
	warehouses int
	retire     map[int]float64 // 只有终局实收为零的额外中继可按原序号和速率撤销。
}

func (v arrivalAddition) count() int { return len(v.rates) + v.warehouses }

// prepareDirectArrivals 记录原始独立配额，允许同一批专仓因不同航程和零头而不均匀分担。
// 额定仓储速率和实物整船上限逐槽保留。混合进口中，原制造带和本地中继均不参与这笔配额。
func prepareDirectArrivals(sinks map[freightKey][]*freightSlot) error {
	for k, slots := range sinks {
		var total float64
		for _, s := range slots {
			if !s.direct {
				continue
			}
			if s.local != 0 || s.remote != 2 || !(s.limit > 0) || math.IsInf(s.limit, 0) || s.reserve != 0 {
				return fmt.Errorf("星球 %d 物品 %d 的独立进口缺少专仓或有效速率", k.id, k.item)
			}
			s.quota = s.limit
			total += s.limit
		}
		if total > 0 {
			for _, s := range slots {
				if s.direct {
					s.limit = total
				}
			}
		}
	}
	return nil
}

// checkDirectArrivals 按星球和物品逐项核销。无配对的独立仓也计入所需速率，不能靠遗漏槽位少交货。
func (m *freightManifest) checkDirectArrivals(in map[*freightSlot]float64) error {
	type balance struct{ want, got float64 }
	items := map[freightKey]balance{}
	for _, towers := range m.towers {
		for _, t := range towers {
			for i := range t.slots {
				s := &t.slots[i]
				if !s.direct {
					continue
				}
				k := freightKey{t.id, s.item}
				v := items[k]
				if !(s.quota > 0) || s.local != 0 || s.remote != 2 {
					return fmt.Errorf("星球 %d 物品 %d 的独立进口仓未核价", k.id, k.item)
				}
				v.want += s.quota
				v.got += in[s]
				items[k] = v
			}
		}
	}
	for k, v := range items {
		if !freightEqual(v.got, v.want) {
			return fmt.Errorf("星球 %d 物品 %d 的独立交付仓需 %g 件/分，实收 %g", k.id, k.item, v.want, v.got)
		}
	}
	return nil
}

// partitionArrivalOffers 仅在一笔货跨越两种用途时切分该笔，其余均由原发槽整笔接单。
func partitionArrivalOffers(offers []freightRow, quota float64) ([]freightRow, []freightRow, bool) {
	var dedicated, work []freightRow
	for _, r := range offers {
		if !(r.lane.rate > 0 && r.share > 0) {
			return nil, nil, false
		}
		if quota > 0 {
			p := r
			p.share = min(r.share, quota/r.lane.rate)
			if p.share > shareNoise {
				dedicated = append(dedicated, p)
				quota -= p.share * r.lane.rate
				r.share -= p.share
			}
		}
		if r.share > shareNoise {
			work = append(work, r)
		}
	}
	return dedicated, work, len(dedicated) > 0 && len(work) > 0 && math.Abs(quota) <= 1e-8
}

// distributeByPurpose 保持独立仓与制造各自的合同量；优先尝试少拆船的顺序，再比较不同航程。
func distributeByPurpose(ctx context.Context, offers []freightRow, dst []*freightSlot, contracts map[laneKey]bool, perSlot int) ([]freightRow, arrivalAddition) {
	var warehouse, plant []*freightSlot
	var quota float64
	for _, s := range dst {
		if s.direct {
			warehouse = append(warehouse, s)
			quota += s.quota
		} else {
			plant = append(plant, s)
		}
	}
	if len(warehouse) == 0 {
		rows, extra := distributeArrivals(ctx, offers, dst, contracts, perSlot)
		return rows, arrivalAddition{rates: extra}
	}
	order := slices.Clone(offers)
	var best []freightRow
	var more arrivalAddition
	for pass := 0; pass < 4; pass++ {
		if ctx.Err() != nil {
			return nil, arrivalAddition{}
		}
		switch pass {
		case 1:
			slices.SortStableFunc(order, func(a, b freightRow) int { return cmp.Compare(b.lane.rate*b.share, a.lane.rate*a.share) })
		case 2:
			slices.SortStableFunc(order, func(a, b freightRow) int { return cmp.Compare(a.lane.seconds, b.lane.seconds) })
		case 3:
			slices.Reverse(order)
		}
		store, work, ok := partitionArrivalOffers(order, quota)
		if !ok {
			continue
		}
		left, a := distributeArrivals(ctx, store, warehouse, contracts, perSlot)
		right, b := distributeArrivals(ctx, work, plant, contracts, perSlot)
		if len(left)+len(a) == 0 || len(right)+len(b) == 0 {
			continue
		}
		if len(a)+len(b) == 0 {
			if best == nil || len(left)+len(right) < len(best) {
				best = append(left, right...)
			}
		} else if more.count() == 0 || len(a)+len(b) < more.count() {
			more = arrivalAddition{warehouses: len(a), rates: b}
		}
	}
	if best != nil {
		return best, arrivalAddition{}
	}
	return nil, more
}

// checkDedicatedReceipt 即使物料总量相同，重建也不能把独立仓的份额改给同货工序。
func checkDedicatedReceipt(before, after industryplan.PlanetActual) error {
	receipt := func(a industryplan.PlanetActual) map[int]float64 {
		sum := map[int]float64{}
		for _, s := range a.InboundSinks {
			if s.Direct {
				sum[s.ItemID] += s.RatePerMinute
			}
		}
		return sum
	}
	a, b := receipt(before), receipt(after)
	if len(a) != len(b) {
		return fmt.Errorf("独立交付的货物种类发生变化")
	}
	for item, old := range a {
		if !(old > 0) || !freightEqual(b[item], old) {
			return fmt.Errorf("物品 %d 的独立交付量由 %g 改为 %g 件/分", item, old, b[item])
		}
	}
	return nil
}
