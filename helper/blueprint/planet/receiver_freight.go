package planet

// 文件职责：计算候选收货站真正可用的逐塔本供量。使用：在原图实装配船完成后，换站定容之前。
// 边界：只调整本次换站使用的独立槽表，不能下调原机队配送、充电或电网负荷的上界。

import (
	"math"

	"DysonSphereBox/helper/industryplan"
)

// receiverFreight 按普通航线船时份额或重签的实际直发量扣除外运。
// 实际发货与此分配是否一致仍由最终逐塔航线验收。任一可派机供塔没有可证净余量，该物品保留原塔。
func receiverFreight(req *Request, site industryplan.PlanetPlan, actual *industryplan.PlanetActual, groups map[int]*localCargoSlots) {
	exports := map[int]float64{}
	loads := map[int]float64{}
	booked := map[fleetFeed]industryplan.FleetCargo{}
	for _, p := range site.Ports {
		if p.Kind == "export" {
			exports[p.ItemID] += p.RatePerMinute
		}
	}
	for _, c := range site.OutboundFleet {
		loads[c.ItemID] += c.VesselLoad
	}
	for _, station := range actual.Fleet {
		for _, c := range station.Cargo {
			key := fleetFeed{station.BuildingIndex, c.ItemID}
			if _, ok := booked[key]; ok {
				if g := groups[c.ItemID]; g != nil {
					g.unknown = true
				}
			}
			booked[key] = c
		}
	}
	relay := map[fleetFeed]float64{}
	for _, s := range actual.InboundSinks {
		if s.Relay {
			relay[fleetFeed{s.BuildingIndex, s.ItemID}] = s.RatePerMinute
		}
	}
	for _, t := range req.intakeTransfers {
		key := fleetFeed{int32(t.Hub.tower), t.ItemID}
		relay[key] -= t.Hub.Rate
	}
	for item, g := range groups {
		if g == nil || g.unknown || len(g.sinks) == 0 {
			continue
		}
		for i := range g.sources {
			src := &g.sources[i]
			b := &req.Objects[src.tower].Building
			n := stationSlot(b, item)
			if n < 0 {
				g.unknown = true
				break
			}
			key := fleetFeed{b.Index, item}
			switch b.Parameters[6*n+2] {
			case 0:
			case 1:
				c, ok := booked[key]
				if !ok || !site.ManualRoutes || !(exports[item] > 0 && loads[item] > 0 && c.VesselLoad > 0) {
					g.unknown = true
					break
				}
				sent := exports[item] * (c.VesselLoad / loads[item])
				if c.DirectRatePerMinute != 0 {
					if len(actual.SailingShares[b.Index][item]) == 0 {
						g.unknown = true
						break
					}
					sent = c.DirectRatePerMinute
				}
				if !(sent > 0 && src.rate > sent) || sailingEqual(src.rate, sent) {
					g.unknown = true
					break
				}
				src.rate -= sent
			case 2:
				src.rate = min(src.rate, relay[key])
			default:
				g.unknown = true
			}
			if !(src.rate > 0) || math.IsInf(src.rate, 0) {
				g.unknown = true
			}
			if g.unknown {
				break
			}
		}
		// 每个本需末端的实物出带都要有对应来源，不能仅检验一座候选塔。
		var need float64
		for _, s := range g.sinks {
			need += s.required
		}
		if q := g.transferRate(); !(q >= need) && !sailingEqual(q, need) {
			g.unknown = true
		}
	}
}
