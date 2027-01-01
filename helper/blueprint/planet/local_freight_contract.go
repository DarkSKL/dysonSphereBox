package planet

// 文件职责：把同星的开采、制造、电源及进出口合同折成无人机货量上界，只核对新建且与原有库存隔离的产线。

import (
	"math"

	"DysonSphereBox/helper/industryplan"
)

// outboundRelayRates 职责：把实配船时对应到各塔需要中转的货量。使用：配船后核算无人机及用电。
// 边界：只收紧本需远供的出货部分，不从本地供给扣掉任何直发货物。缺少证据时按原合同保守核算。
func outboundRelayRates(objects []Object, plan industryplan.PlanetPlan, actual *industryplan.PlanetActual, limits map[int]*localCargoLimit) map[fleetFeed]float64 {
	if plan.MaterialQuote() || !plan.ManualRoutes || len(actual.Fleet) == 0 || len(plan.OutboundFleet) == 0 {
		return nil
	}
	// 普通发货槽按同货船时占比分配总量，各航向份额可不同。矿源和分航程中继仍按整星上界处理。
	type contract struct {
		load, used, exported float64
		unproven             bool
	}
	items := make(map[int]*contract, len(plan.OutboundFleet))
	for _, c := range plan.OutboundFleet {
		if c.ItemID <= 0 || !(c.VesselLoad > 0) || math.IsInf(c.VesselLoad, 0) || items[c.ItemID] != nil {
			return nil
		}
		items[c.ItemID] = &contract{load: c.VesselLoad}
	}
	for _, p := range plan.Ports {
		if p.Kind == "export" {
			v := items[p.ItemID]
			if v == nil || !(p.RatePerMinute > 0) || math.IsInf(p.RatePerMinute, 0) {
				return nil
			}
			v.exported += p.RatePerMinute
		}
	}
	seen := make(map[int32]bool, len(actual.Fleet))
	for _, station := range actual.Fleet {
		i := int(station.BuildingIndex)
		if i < 0 || i >= len(objects) || seen[station.BuildingIndex] || len(station.Cargo) == 0 {
			return nil
		}
		seen[station.BuildingIndex] = true
		b := &objects[i].Building
		if b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 || b.Parameters[327] != 100 {
			return nil
		}
		var used float64
		var slots [5]bool
		for _, c := range station.Cargo {
			v := items[c.ItemID]
			n := stationSlot(b, c.ItemID)
			if v == nil || !(c.VesselLoad > 0) || math.IsInf(c.VesselLoad, 0) || n < 0 || slots[n] || b.Parameters[n*6+2] != 1 || b.Parameters[n*6+3] <= 0 {
				return nil
			}
			slots[n] = true
			v.used += c.VesselLoad
			used += c.VesselLoad
		}
		// 旧单星输入只有船时。实配后按共享船位复核，整星整数船数在所有塔分别取整后才定稿。
		if used > 10+fleetEpsilon || station.Vessels < 0 || station.Vessels > 10 ||
			plan.VesselsPerStation > 0 && station.Vessels > plan.VesselsPerStation ||
			(plan.VesselsPerStation > 0 || plan.VesselCount > 0 || station.Vessels > 0) && used > float64(station.Vessels)+fleetEpsilon {
			return nil
		}
	}
	for id, v := range items {
		if !(v.exported > 0) || math.IsInf(v.exported, 0) || v.used <= 0 || math.Abs(v.used-v.load) > fleetEpsilon {
			return nil
		}
		// 矿机按矿脉和接带能力连续开采。即使全部通过中继发货，近端中继也可能先把
		// 满速矿路的余量抽入自己的库存。远程船时不能限制这段本地补库。
		v.unproven = limits[id] == nil || limits[id].mined > 0 || limits[id].outgoing != v.exported
		for _, orders := range actual.SailingShares {
			if len(orders[id]) != 0 {
				v.unproven = true
				break
			}
		}
	}
	rates := make(map[fleetFeed]float64)
	for _, station := range actual.Fleet {
		b := &objects[station.BuildingIndex].Building
		for _, c := range station.Cargo {
			v := items[c.ItemID]
			if v.unproven {
				continue
			}
			rate := v.exported * (c.VesselLoad / v.used)
			if isLocalRelay(b, c.ItemID) {
				rates[fleetFeed{station.BuildingIndex, c.ItemID}] = rate
				continue
			}
			// 与配船时的 room 共用已覆盖的出口带路，不能拿同货其他矿机的额定产能替代本塔直发。
			limit := limits[c.ItemID]
			feed := limit.exportFeeds[fleetFeed{b.Index, c.ItemID}]
			if !(feed > 0) || math.IsInf(feed, 0) || feed+fleetEpsilon*max(1, rate) < rate {
				v.unproven = true
			}
		}
	}
	// 直发证据可能在中继之后出现。该货任意直发塔供料不足时，所有同货中继都恢复完整预算。
	for key := range rates {
		if items[key.item].unproven {
			delete(rates, key)
		}
	}
	return rates
}

type localCargoLimit struct {
	made, used, mined, fuel, incoming, outgoing, stored float64
	manual                                              bool
	exportFeeds                                         map[fleetFeed]float64 // 实际直连出口带路，只读取配船时登记的速率。
}

// localContractLimits 每件物品从本地供给到本地需求只记一次。回流到制造端后重新产出的部分已经计在制造毛流中。
func localContractLimits(req *Request, plan industryplan.PlanetPlan, actual *industryplan.PlanetActual) map[int]*localCargoLimit {
	limits := map[int]*localCargoLimit{}
	item := func(id int) *localCargoLimit {
		if limits[id] == nil {
			limits[id] = &localCargoLimit{exportFeeds: req.exportFeeds}
		}
		return limits[id]
	}
	for _, p := range plan.Plan.Productions {
		for _, q := range p.Inputs {
			item(q.ItemID).used += q.RatePerMinute
		}
		for _, q := range p.Outputs {
			item(q.ItemID).made += q.RatePerMinute
		}
	}
	for _, p := range plan.Ports {
		v := item(p.ItemID)
		if p.Kind == "external" {
			v.manual = true
		}
		switch p.Kind {
		case "import", "external":
			v.incoming += p.RatePerMinute
		case "export", "external-export":
			v.outgoing += p.RatePerMinute
		case "storage", "delivery":
			v.stored += p.RatePerMinute
		}
	}
	for _, m := range req.mineCoverage {
		item(m.ItemID).mined += m.RatePerMinute
	}
	for _, p := range actual.Ports {
		v := item(p.ItemID)
		switch p.Kind {
		case "mining":
			v.mined = max(v.mined, p.RatePerMinute)
		case "power-fuel":
			v.fuel = max(v.fuel, p.RatePerMinute)
		}
	}
	return limits
}
