package industryplan

// 文件职责：手动航线改派时，按原实装塔上的货种占比复核船位与充电。
// 使用：仅在整星各货物收发量不变时。边界：不改变货槽、接带、中继、本地无人机及充电设置。

import (
	"math"
	"slices"
)

// exchangeFleet 保持同一货物在各塔承担的发货比例，船时按新旧航程同比变化。
// 任一货种增载、原船单与合同不符、单塔充电上界上升，都交还完整的派船与施工流程。
func exchangeFleet(before, after PlanetPlan, fleet []FleetStation) ([]FleetStation, bool) {
	if len(before.OutboundFleet) != len(after.OutboundFleet) {
		return nil, false
	}
	if len(before.OutboundFleet) == 0 {
		return nil, len(fleet) == 0 && before.OutboundVesselMW == 0 && after.OutboundVesselMW == 0
	}
	if len(fleet) == 0 || before.VesselsPerStation <= 0 || before.VesselsPerStation > 10 || before.VesselsPerStation != after.VesselsPerStation ||
		after.FleetStationLimit > 0 && len(fleet) > after.FleetStationLimit {
		return nil, false
	}
	type adjustment struct {
		old, next        FleetCargo
		signed, assigned float64
	}
	items := make(map[int]*adjustment, len(before.OutboundFleet))
	var priorLoad, nextLoad float64
	for i, p := range before.OutboundFleet {
		n := after.OutboundFleet[i]
		if p.ItemID <= 0 || p.ItemID != n.ItemID || items[p.ItemID] != nil ||
			!finite(p.WarperRatePerMinute) || !finite(n.WarperRatePerMinute) || n.WarperRatePerMinute < 0 || n.WarperRatePerMinute > p.WarperRatePerMinute ||
			!finite(p.VesselLoad) || !finite(n.VesselLoad) || n.VesselLoad <= 0 || p.VesselLoad < n.VesselLoad ||
			!finite(p.MaxVesselMW) || p.MaxVesselMW <= 0 || !finite(n.MaxVesselMW) || n.MaxVesselMW <= 0 ||
			!finite(p.FlowVesselMW) || p.FlowVesselMW < 0 || p.FlowVesselMW > p.MaxVesselMW ||
			!finite(n.FlowVesselMW) || n.FlowVesselMW < 0 || n.FlowVesselMW > n.MaxVesselMW ||
			!finite(n.MaxTripEnergyMJ) || !finite(p.MaxTripEnergyMJ) || n.MaxTripEnergyMJ < 0 || n.MaxTripEnergyMJ > p.MaxTripEnergyMJ ||
			!finite(n.TripsPerShipSecond) || !finite(p.TripsPerShipSecond) || n.TripsPerShipSecond < 0 || p.TripsPerShipSecond < 0 ||
			(n.TripsPerShipSecond == 0) != (p.TripsPerShipSecond == 0) {
			return nil, false
		}
		items[p.ItemID] = &adjustment{old: p, next: n}
		priorLoad += p.VesselLoad
		nextLoad += n.VesselLoad
	}
	result := slices.Clone(fleet)
	seen := make(map[int32]bool, len(fleet))
	released := 0
	for i, station := range fleet {
		if station.BuildingIndex < 0 || seen[station.BuildingIndex] || station.Vessels <= 0 || station.Vessels > before.VesselsPerStation || len(station.Cargo) == 0 {
			return nil, false
		}
		seen[station.BuildingIndex] = true
		var used, scaled, oldMW, newMW, oldDispatchMW, newDispatchMW float64
		cargo := slices.Clone(station.Cargo)
		for j, row := range station.Cargo {
			item := items[row.ItemID]
			if item == nil || !finite(row.VesselLoad) || row.VesselLoad <= 0 || row.MaxVesselMW != item.old.MaxVesselMW ||
				row.FlowVesselMW != item.old.FlowVesselMW || row.MaxTripEnergyMJ != item.old.MaxTripEnergyMJ || row.TripsPerShipSecond != item.old.TripsPerShipSecond ||
				slices.ContainsFunc(cargo[:j], func(other FleetCargo) bool { return other.ItemID == row.ItemID }) {
				return nil, false
			}
			v := row.VesselLoad * (item.next.VesselLoad / item.old.VesselLoad)
			// 同一货种保持逐塔份额，逐塔翘曲器补给及其本地派机负荷也只能不增。
			share := row.VesselLoad / item.old.VesselLoad
			if v <= 0 || !finite(v) || !sameExchangeRate(row.WarperRatePerMinute, item.old.WarperRatePerMinute*share) {
				return nil, false
			}
			cargo[j].VesselLoad, cargo[j].MaxVesselMW = v, item.next.MaxVesselMW
			cargo[j].FlowVesselMW = item.next.FlowVesselMW
			cargo[j].MaxTripEnergyMJ = item.next.MaxTripEnergyMJ
			cargo[j].TripsPerShipSecond = item.next.TripsPerShipSecond
			if v*item.next.TripsPerShipSecond > row.VesselLoad*row.TripsPerShipSecond {
				return nil, false
			}
			cargo[j].WarperRatePerMinute = item.next.WarperRatePerMinute * share
			used += row.VesselLoad
			scaled += v
			oldMW += row.VesselLoad * row.MaxVesselMW
			newMW += v * item.next.MaxVesselMW
			oldDispatchMW += row.DispatchPowerMW()
			newDispatchMW += cargo[j].DispatchPowerMW()
			item.signed += row.VesselLoad
			item.assigned += v
		}
		// 同时核对最大单位船时功率和按货量、船时联立的上界。换线时两者可能反向变化。
		if !finite(oldMW) || !finite(newMW) || newMW > oldMW ||
			!finite(oldDispatchMW) || !finite(newDispatchMW) || newDispatchMW > oldDispatchMW ||
			used > float64(station.Vessels)+1e-9 || scaled > used {
			return nil, false
		}
		result[i].Cargo = cargo
		result[i].Vessels = min(station.Vessels, int(math.Ceil(scaled)))
		released += station.Vessels - result[i].Vessels
	}
	// 同比缩载可能使多座塔各留一艘不足整船的余量。若整星可以省下的船没有实际撤下，
	// 交回原派船器重新集中货物，不能为了复用图纸把整船节省变成分散的空舱。
	if float64(released) < math.Ceil(priorLoad)-math.Ceil(nextLoad) {
		return nil, false
	}
	for _, item := range items {
		if !sameExchangeRate(item.signed, item.old.VesselLoad) || !sameExchangeRate(item.assigned, item.next.VesselLoad) {
			return nil, false
		}
	}
	return result, true
}
