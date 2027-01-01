package industryworkspace

// 文件职责：把必须挤入同一组相容收货槽的各来源合同一起核算。使用：发货塔重排前和每次重排后。
// 边界：仅以总需求超过可用上界证明禁连。收货塔间实际分配、双向放货及配船仍须逐塔核验。

import (
	"DysonSphereBox/helper/industryplan"
	"context"
	"fmt"
	"maps"
	"slices"
)

// poolOffer 职责：表示一个发货槽承担的一条来路。使用：聚合对端占用；多个连带货物不重复计入本货。
// 边界：mask 的每字节对应一个收货槽，非零表示合同外的正向或反向货物阻塞了该槽。
type poolOffer struct {
	from          int64
	rate, batches float64
	mask          string
	causes        []int
}

// exportFix 职责：描述可重排的发货星和货物组合。使用：同一受限槽集只挑一个有贡献的来源先试。
// 边界：负号表示发货塔同时存在远需槽，沿用反向隔离约定。
type exportFix struct {
	from int64
	pair [2]int
}

// poolMasks 职责：还原连带货物在哪些收货塔开放。使用：正数为同塔远需，负数为同塔远供。
// 边界：同货本身不是额外货物，不参与禁连。
func poolMasks(dst freightKey, slots []industryplan.InboundSink, receive map[int32]map[int]bool, send map[int32][]industryplan.FleetCargo) map[int][]byte {
	masks := map[int][]byte{}
	mark := func(item, j int) {
		if masks[item] == nil {
			masks[item] = make([]byte, len(slots))
		}
		masks[item][j] = 1
	}
	for j, s := range slots {
		for item := range receive[s.BuildingIndex] {
			if item != dst.item {
				mark(item, j)
			}
		}
		for _, c := range send[s.BuildingIndex] {
			if c.VesselLoad > 0 {
				mark(-c.ItemID, j)
			}
		}
	}
	return masks
}

// poolOffers 职责：从每个实配货槽还原所有来路的必发量及其可达限制。使用：同一收货星、同一货种一次处理。
// 边界：已存在运输合同的同塔货物不作禁连证据。不采用单路固定比例是否通过来筛选来源。
func poolOffers(lanes []*freightLane, plan *industryplan.Result, contracts map[laneKey]bool, totals map[freightKey]float64, co map[int64]map[int32]map[int]bool, masks map[int][]byte) ([]poolOffer, []string) {
	var offers []poolOffer
	sets := map[string]bool{}
	for _, l := range lanes {
		k := l.key
		full := totals[freightKey{k.from, k.item}]
		if !(full > 0 && l.rate > 0 && l.batches > 0) {
			continue
		}
		for _, t := range plan.Actuals[k.from].Fleet {
			var load float64
			for _, c := range t.Cargo {
				if c.ItemID == k.item {
					load = c.VesselLoad
					break
				}
			}
			if !(load > 0) {
				continue
			}
			var causes []int
			for _, c := range t.Cargo {
				if c.VesselLoad > 0 && masks[c.ItemID] != nil && !contracts[laneKey{k.from, k.to, c.ItemID}] {
					causes = append(causes, c.ItemID)
				}
			}
			for item := range co[k.from][t.BuildingIndex] {
				if masks[-item] != nil && !contracts[laneKey{k.to, k.from, item}] {
					causes = append(causes, -item)
				}
			}
			if len(causes) == 0 {
				continue
			}
			slices.Sort(causes)
			mask := make([]byte, len(masks[causes[0]]))
			for _, item := range causes {
				part := masks[item]
				sets[string(part)] = true
				for j, v := range part {
					mask[j] |= v
				}
			}
			f := load / full
			o := poolOffer{k.from, l.rate * f, float64(l.batches) * f, string(mask), causes}
			offers = append(offers, o)
			sets[o.mask] = true
		}
	}
	return offers, slices.Sorted(maps.Keys(sets))
}

// poolShortage 职责：按速率和在途预订的联合上限证明一组受限货源存在缺口。使用：对每个来路的每船速率取折点。
// 边界：若可分流，对任意正数 w，逐槽积累的 min(件数/分,w×预订数) 之和必不超过同式计算的槽上限。
// 未标速率的仓按满额整船容量计入。没有发现差额时不能据此推定全局可行。
func poolShortage(mask string, offers []poolOffer, slots []industryplan.InboundSink, capacity int) (weight, need, room float64) {
	unknown := capacity
	for _, s := range slots {
		if s.Batches <= 0 || s.Batches > unknown || !(s.RatePerMinute >= 0) {
			return 0, 0, 0
		}
		unknown -= s.Batches
	}
	for _, edge := range offers {
		w := edge.rate / edge.batches
		want, limit := 0.0, w*float64(unknown)
		for _, o := range offers {
			want += min(o.rate, w*o.batches)
		}
		for j, s := range slots {
			if mask[j] == 0 {
				limit += min(s.RatePerMinute, w*float64(s.Batches))
			}
		}
		if want > limit && !freightEqual(want, limit) && want-limit > need-room {
			weight, need, room = w, want, limit
		}
	}
	return
}

// poolFix 职责：选出受限份额最大的未尝试来源。使用：单轮只拆一个来源，下一轮根据实物重新计量。
// 边界：已有计划要拆同一组合时，先等该轮实装结果。订单量与外供均不改变。
func poolFix(dst freightKey, mask string, offers []poolOffer, masks map[int][]byte, weight float64, attempted, blocked map[int64][][2]int) (exportFix, bool) {
	relief := map[exportFix]float64{}
	var best exportFix
	var value float64
	for _, o := range offers {
		for _, item := range o.causes {
			overlap := false
			for j, b := range masks[item] {
				if b != 0 && mask[j] != 0 {
					overlap = true
					break
				}
			}
			if !overlap {
				continue
			}
			pair := [2]int{dst.item, item}
			if item > 0 && item < dst.item {
				pair = [2]int{item, dst.item}
			}
			if slices.Contains(blocked[o.from], pair) {
				return exportFix{}, false
			}
			if slices.Contains(attempted[o.from], pair) {
				continue
			}
			key := exportFix{o.from, pair}
			relief[key] += min(o.rate, weight*o.batches)
			if relief[key] > value {
				best, value = key, relief[key]
			}
		}
	}
	return best, value > 0
}

// checkExportPools 职责：对同货共享同一批收货槽的合同作全量复查。使用：单路和反向禁连识别之后。
// 边界：同一发货槽即使有多个禁连原因，在一组内也只能计量一次；限制较严的来源不能借用组外收货槽。
func checkExportPools(ctx context.Context, plan *industryplan.Result, lanes []*freightLane, contracts map[laneKey]bool, totals map[freightKey]float64, receivers map[freightKey][]industryplan.InboundSink, co map[int64]map[int32]map[int]bool, attempted, blocked map[int64][][2]int, capacity func(freightKey) int, progress func(industryplan.Progress)) {
	groups := map[freightKey][]*freightLane{}
	var order []freightKey
	for _, l := range lanes {
		dst := freightKey{l.key.to, l.key.item}
		if len(groups[dst]) == 0 {
			order = append(order, dst)
		}
		groups[dst] = append(groups[dst], l)
	}
	for _, dst := range order {
		if ctx.Err() != nil {
			return
		}
		actual := plan.Actuals[dst.id]
		slots := receivers[dst]
		initial := actual.InboundCapacity[dst.item]
		if len(slots) == 0 || initial <= 0 {
			continue
		}
		send := map[int32][]industryplan.FleetCargo{}
		for _, t := range actual.Fleet {
			send[t.BuildingIndex] = t.Cargo
		}
		masks := poolMasks(dst, slots, co[dst.id], send)
		if len(masks) == 0 {
			continue
		}
		offers, sets := poolOffers(groups[dst], plan, contracts, totals, co, masks)
		for _, mask := range sets {
			var restricted []poolOffer
			for _, o := range offers {
				contained := true
				for j := 0; j < len(mask); j++ {
					if mask[j] != 0 && o.mask[j] == 0 {
						contained = false
						break
					}
				}
				if contained {
					restricted = append(restricted, o)
				}
			}
			w, need, room := poolShortage(mask, restricted, slots, initial)
			if w == 0 {
				continue
			}
			final := capacity(dst)
			if final < initial {
				continue
			}
			if final > initial {
				w, need, room = poolShortage(mask, restricted, slots, final)
				if w == 0 {
					continue
				}
			}
			fix, ok := poolFix(dst, mask, restricted, masks, w, attempted, blocked)
			if !ok {
				continue
			}
			blocked[fix.from] = append(blocked[fix.from], fix.pair)
			if progress != nil {
				var rate, batches float64
				from := map[int64]bool{}
				for _, o := range restricted {
					rate += o.rate
					batches += o.batches
					from[o.from] = true
				}
				reason := fmt.Sprintf("来源 %v 的 %d 个发货槽合计 %g 件/分、%g 船，按每船 %g 件/分折算需 %g，收货上限 %g。重排共塔组合 %v", slices.Sorted(maps.Keys(from)), len(restricted), rate, batches, w, need, room, fix.pair)
				progress(industryplan.Progress{Phase: "blueprint", PlanetID: fix.from, Trace: &industryplan.ProgressTrace{Kind: "export-pool-blocked", ItemID: dst.item, ToPlanetID: dst.id, Reason: reason}})
			}
			break
		}
	}
}
