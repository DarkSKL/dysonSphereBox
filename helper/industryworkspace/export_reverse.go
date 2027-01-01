package industryworkspace

// 文件职责：根据实际塔的反向供需识别无合同的整塔连线。使用：逐塔配对前选择需要重新施工的出口星。
// 边界：同源同货按实配船时同比例出货。已知可达槽给足全部余量，仍不足才判定受阻。

import (
	"fmt"
	"slices"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// reverseReceipt 保存某一进口货物的带口及同塔出口的实配船时。塔编号只在同一颗星的施工图内使用。
type reverseReceipt struct {
	industryplan.InboundSink
	exports []industryplan.FleetCargo
}

// appendReverseExportPairs 职责：识别 A 出口塔兼收 B，而对端 A 收货塔会同时向它输出无合同 B 的情形。
// 使用：合并到同星的施工约束，正数对保留双出口语义，[A,-B] 表示仅禁止 A 远供与 B 远需共塔。
// 边界：不改任一船单、货号或双向合同。负号只在内部施工提示中表示远需方向。
func appendReverseExportPairs(plan *industryplan.Result, contracts map[laneKey]bool, blocked map[int64][][2]int) {
	// 在收货凭证中绑定同一座塔的实配船单。无接带速率记录的仓储槽只按物理容量作可达上界。
	receipts := map[freightKey][]reverseReceipt{}
	loads := map[freightKey]float64{}
	for id, actual := range plan.Actuals {
		towers := make(map[int32][]industryplan.FleetCargo, len(actual.Fleet))
		for _, station := range actual.Fleet {
			towers[station.BuildingIndex] = station.Cargo
			for _, c := range station.Cargo {
				loads[freightKey{id, c.ItemID}] += c.VesselLoad
			}
		}
		for _, sink := range actual.InboundSinks {
			if sink.Batches <= 0 || sink.RatePerMinute <= 0 {
				continue
			}
			key := freightKey{id, sink.ItemID}
			receipts[key] = append(receipts[key], reverseReceipt{sink, towers[sink.BuildingIndex]})
		}
	}
	cargo := map[freightKey]float64{}
	for _, site := range plan.Planets {
		for _, c := range site.Inbound {
			cargo[freightKey{site.PlanetID, c.ItemID}] = c.Cargo
		}
	}
	lanes := map[laneKey]industryplan.Route{}
	for _, r := range plan.Routes {
		k := laneKey{r.FromPlanetID, r.ToPlanetID, r.ItemID}
		if !contracts[k] || r.VesselLoad <= 0 || r.RatePerMinute <= 0 {
			continue
		}
		prev := lanes[k]
		r.RatePerMinute += prev.RatePerMinute
		if prev.RatePerMinute > 0 && prev.OutboundSeconds != r.OutboundSeconds {
			r.OutboundSeconds = 0
		}
		lanes[k] = r
	}
	for lane, route := range lanes {
		dst := freightKey{lane.to, lane.item}
		total := loads[freightKey{lane.from, lane.item}]
		capacity := plan.Actuals[lane.to].InboundCapacity[lane.item]
		if total <= 0 || capacity <= 0 {
			continue
		}
		// 多座发货塔都兼收 B 时，它们必须合用剩余的非 B 发货塔，不能逐塔重复借用。
		forbidden := map[int]bool{}
		for _, sink := range receipts[dst] {
			for _, c := range sink.exports {
				if c.VesselLoad > 0 && !contracts[laneKey{lane.to, lane.from, c.ItemID}] {
					forbidden[c.ItemID] = true
				}
			}
		}
		for item := range forbidden {
			var restricted float64
			for _, sink := range receipts[freightKey{lane.from, item}] {
				for _, c := range sink.exports {
					if c.ItemID == lane.item && c.VesselLoad > 0 {
						restricted += c.VesselLoad
					}
				}
			}
			if restricted <= 0 {
				continue
			}
			batches, err := transport.InboundBatches(route.RatePerMinute, route.OutboundSeconds, cargo[dst])
			unknown := capacity
			var room float64
			available := false
			for _, sink := range receipts[dst] {
				unknown -= sink.Batches
				if slices.ContainsFunc(sink.exports, func(c industryplan.FleetCargo) bool { return c.ItemID == item && c.VesselLoad > 0 }) {
					continue
				}
				available = true
				if err == nil {
					// 给本条来路独占可达槽上限，不挤掉不同来源之间本来可行的联合分配。
					room += min(float64(sink.Batches)/float64(batches), sink.RatePerMinute/route.RatePerMinute)
				}
			}
			if unknown < 0 || err != nil && (unknown > 0 || available) {
				continue
			}
			if unknown > 0 {
				room += float64(unknown) / float64(batches)
			}
			if room > 0 && restricted/total <= room+1e-9 {
				continue
			}
			pair := [2]int{lane.item, -item}
			if !slices.Contains(blocked[lane.from], pair) {
				blocked[lane.from] = append(blocked[lane.from], pair)
			}
		}
	}
}

// checkReverseExportPairs 核查补齐进口后是否又打开了禁连的反向供需，完整分图和站对核验仍在后续执行。
func checkReverseExportPairs(next industryplan.PlanetActual, pairs [][2]int) error {
	for _, pair := range pairs {
		if pair[1] >= 0 {
			continue
		}
		for _, sink := range next.InboundSinks {
			if sink.ItemID != -pair[1] {
				continue
			}
			for _, s := range next.Fleet {
				if s.BuildingIndex != sink.BuildingIndex {
					continue
				}
				for _, c := range s.Cargo {
					if c.ItemID == pair[0] && c.VesselLoad > 0 {
						return fmt.Errorf("发货塔 #%d 仍同时远供 %d、远需 %d", s.BuildingIndex, c.ItemID, sink.ItemID)
					}
				}
			}
		}
	}
	return nil
}
