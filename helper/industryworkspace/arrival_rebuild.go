package industryworkspace

// 文件职责：按最终分图与实收合同撤销多余的进口中转预约。
// 使用：普通分配和联合配平完成后，改动只进入下一轮工地重建。
// 边界：不修改已验蓝图，不删接带口、独立交付或有效中转，不以空仓抵扣货物。

import "fmt"

// unusedArrivalRelays 用实际收货槽指针核对全部航向。补槽后重新配船可能让先前的中转不再需要。
func (m *freightManifest) unusedArrivalRelays() arrivalShortfall {
	used := make(map[*freightSlot]bool)
	for _, r := range m.rows {
		used[r.to] = true
	}
	var rebuild arrivalShortfall
	for id, towers := range m.towers {
		for _, tower := range towers {
			for i := range tower.slots {
				s := &tower.slots[i]
				if !s.relay || s.reserve <= 0 || s.direct || s.local != 1 || s.remote != 2 || s.storageSeconds != 0 || used[s] {
					continue
				}
				if rebuild == nil {
					rebuild = arrivalShortfall{}
				}
				if rebuild[id] == nil {
					rebuild[id] = map[int]arrivalAddition{}
				}
				v := rebuild[id][s.item]
				if v.retire == nil {
					v.retire = map[int]float64{}
				}
				v.retire[s.reserve] = s.limit
				rebuild[id][s.item] = v
			}
		}
	}
	return rebuild
}

// retireArrivalRates 只在原带量和序号同时吻合时撤销预约。其余预约的顺序和数量逐项保留。
func retireArrivalRates(rates map[int][]float64, item int, unused map[int]float64) error {
	prior := rates[item]
	for rank, rate := range unused {
		if rank <= 0 || rank > len(prior) || !(rate > 0) || !freightEqual(rate, prior[rank-1]) {
			return fmt.Errorf("物品 %d 第 %d 个额外中转槽与原预约不符", item, rank)
		}
	}
	kept := make([]float64, 0, len(prior)-len(unused))
	for i, rate := range prior {
		if _, drop := unused[i+1]; !drop {
			kept = append(kept, rate)
		}
	}
	if len(kept) == 0 {
		delete(rates, item)
	} else {
		rates[item] = kept
	}
	return nil
}

// retiredRelays 记录当前改派方案已经撤销过的中转预约，与原有补槽预算分开。
type retiredRelays map[freightKey]bool

// markRetired 按星和物品限制撤销次数，防止增补和撤销在同一份工单上循环。
func (a retiredRelays) markRetired(rebuild arrivalShortfall) error {
	for id, items := range rebuild {
		for item := range items {
			k := freightKey{id, item}
			if _, done := a[k]; done {
				return fmt.Errorf("星球 %d 物品 %d 重建后仍有未分配的中转预约", id, item)
			}
			a[k] = true
		}
	}
	return nil
}
