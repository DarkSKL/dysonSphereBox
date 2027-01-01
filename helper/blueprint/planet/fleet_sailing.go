package planet

// 文件职责：在既有矿产中继之间集中长航程，减少短途塔为最远单次扣电预留的充电功率。
// 使用：整星首次同时预充超限后的正式装配。边界：只改各塔航向份额，不改货种、船位、船时或星球间合同。

import (
	"cmp"
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// sailingSlot 保存已配船实槽。其他货物的最大扣电用于决定长途优先集中到哪些共塔槽。
type sailingSlot struct {
	station *industryplan.FleetStation
	cargo   *industryplan.FleetCargo
	otherMJ float64
}

// sailingEqual 只吸收分拆和重新汇总产生的浮点尾差，不能把非有限值当成有效凭证。
func sailingEqual(a, b float64) bool {
	return !math.IsInf(a, 0) && !math.IsInf(b, 0) && math.Abs(a-b) <= 1e-10*max(1, math.Abs(a), math.Abs(b))
}

// sailingLanes 按目的星还原一种货的满载合同，合并相同航程。混用曲速和非曲速会改变补给槽需求，保留原派船。
func sailingLanes(input ProductionRequest, cargo industryplan.FleetCargo) []industryplan.Route {
	return sailingLaneSet(input, cargo, false)
}

// sailingLaneSet 只有回收纯补给槽的中继流程允许按曲速类别重签，同一目的星的记录仍须同档。
func sailingLaneSet(input ProductionRequest, cargo industryplan.FleetCargo, allowMixed bool) []industryplan.Route {
	rates := map[int64]float64{}
	for _, p := range input.Plan.Ports {
		if p.Kind == "export" && p.ItemID == cargo.ItemID {
			if !(p.RatePerMinute > 0) {
				return nil
			}
			rates[p.PeerPlanetID] += p.RatePerMinute
		}
	}
	if len(rates) < 2 || !(cargo.VesselLoad > 0 && cargo.FlowVesselMW >= 0 && cargo.FlowVesselMW <= cargo.MaxVesselMW) ||
		cargo.WarperRatePerMinute > 0 && input.Plan.WarpDisabled {
		return nil
	}
	byPlanet := map[int64]industryplan.Route{}
	var load, warp, trips, capacity, maxMW, maxMJ float64
	for _, r := range input.Options.SailingRoutes {
		if r.FromPlanetID != input.Plan.PlanetID || r.ItemID != cargo.ItemID {
			continue
		}
		if r.ToPlanetID <= 0 || r.ToPlanetID == r.FromPlanetID || !(r.RatePerMinute > 0 && r.VesselLoad > 0 &&
			r.RoundTripSeconds > 0 && r.VesselEnergyMJ > 0 && r.VesselEnergyMJ <= 12000 && r.WarperRatePerMinute >= 0) {
			return nil
		}
		n := r.VesselLoad / r.RoundTripSeconds
		if capacity == 0 {
			capacity = r.RatePerMinute / (60 * n)
		}
		if !sailingEqual(r.RatePerMinute, capacity*60*n) || !sailingEqual(r.VesselPowerMW, r.VesselEnergyMJ*n) ||
			!allowMixed && (r.WarperRatePerMinute > 0) != (cargo.WarperRatePerMinute > 0) ||
			r.WarperRatePerMinute > 0 && !sailingEqual(r.WarperRatePerMinute, 120*n) {
			return nil
		}
		load += r.VesselLoad
		trips += n
		warp += r.WarperRatePerMinute
		maxMW = max(maxMW, r.VesselEnergyMJ/r.RoundTripSeconds)
		maxMJ = max(maxMJ, r.VesselEnergyMJ)
		if old, ok := byPlanet[r.ToPlanetID]; ok {
			if (old.WarperRatePerMinute > 0) != (r.WarperRatePerMinute > 0) || old.RoundTripSeconds != r.RoundTripSeconds || old.VesselEnergyMJ != r.VesselEnergyMJ || old.OutboundSeconds != r.OutboundSeconds {
				return nil
			}
			r.RatePerMinute += old.RatePerMinute
			r.VesselLoad += old.VesselLoad
			r.VesselPowerMW += old.VesselPowerMW
			r.WarperRatePerMinute += old.WarperRatePerMinute
		}
		byPlanet[r.ToPlanetID] = r
	}
	if len(rates) != len(byPlanet) || !sailingEqual(load, cargo.VesselLoad) || !sailingEqual(warp, cargo.WarperRatePerMinute) ||
		!sailingEqual(trips, cargo.VesselLoad*cargo.TripsPerShipSecond) || maxMJ != cargo.MaxTripEnergyMJ || maxMW != cargo.MaxVesselMW {
		return nil
	}
	lanes := make([]industryplan.Route, 0, len(byPlanet))
	for id, r := range byPlanet {
		if !sailingEqual(r.RatePerMinute, rates[id]) {
			return nil
		}
		lanes = append(lanes, r)
	}
	slices.SortFunc(lanes, func(a, b industryplan.Route) int {
		return cmp.Or(cmp.Compare(b.VesselEnergyMJ, a.VesselEnergyMJ), cmp.Compare(b.RoundTripSeconds, a.RoundTripSeconds), cmp.Compare(a.ToPlanetID, b.ToPlanetID))
	})
	return lanes
}

// sailingMinimum 以实配整塔船队试算补能下限。无人机和供料在后续实装中另按新流量完整复核。
func sailingMinimum(s sailingSlot, replacement industryplan.FleetCargo) int64 {
	var charge industryplan.StationCharge
	for i, c := range s.station.Cargo {
		if &s.station.Cargo[i] == s.cargo {
			c = replacement
		}
		if !(c.TripsPerShipSecond > 0 && c.MaxTripEnergyMJ > 0 && c.MaxVesselMW > 0) {
			return -1
		}
		charge.ShipMW += c.VesselLoad * c.MaxVesselMW
		charge.FlowMW += c.DispatchPowerMW()
		charge.TripMJ = max(charge.TripMJ, c.MaxTripEnergyMJ)
		charge.TripsPerSecond += c.VesselLoad * c.TripsPerShipSecond
	}
	j, err := charge.MinimumJoules()
	if err != nil {
		return -1
	}
	return int64(j)
}

// concentrateSailings 把已排序的剩余各航向排成连续的船时区间，逐塔切分。只有区间边界塔需要混装。
// 重新核对每条航线的总份额及每塔船时，各方向的货量、功率和曲速补给均随同一份额分配。
func concentrateSailings(slots []sailingSlot, lanes []industryplan.Route, total, relay float64) ([]industryplan.FleetCargo, []map[int64]float64, int64) {
	next := make([]industryplan.FleetCargo, len(slots))
	shares := make([]map[int64]float64, len(slots))
	quota := relay / total
	assigned := make([]float64, len(lanes))
	var saved int64
	k := 0
	for i, s := range slots {
		c := *s.cargo
		c.MaxVesselMW, c.MaxTripEnergyMJ, c.TripsPerShipSecond, c.FlowVesselMW, c.WarperRatePerMinute = 0, 0, 0, 0, 0
		shares[i] = map[int64]float64{}
		var load, power float64
		for k < len(lanes) && load < c.VesselLoad {
			r := lanes[k]
			left := quota - assigned[k]
			part := min(left, (c.VesselLoad-load)/r.VesselLoad)
			if !(part > 0) {
				return nil, nil, 0
			}
			shares[i][r.ToPlanetID] = part
			assigned[k] += part
			load += part * r.VesselLoad
			power += part * r.VesselPowerMW
			c.TripsPerShipSecond += part * r.VesselLoad / r.RoundTripSeconds
			c.MaxTripEnergyMJ = max(c.MaxTripEnergyMJ, r.VesselEnergyMJ)
			c.MaxVesselMW = max(c.MaxVesselMW, r.VesselEnergyMJ/r.RoundTripSeconds)
			c.WarperRatePerMinute += part * r.WarperRatePerMinute
			if part == left || sailingEqual((quota-assigned[k])*r.VesselLoad, 0) {
				k++
			}
			if part < left || sailingEqual(load, c.VesselLoad) {
				break
			}
		}
		c.TripsPerShipSecond /= c.VesselLoad
		if !sailingEqual(load, c.VesselLoad) || !(c.TripsPerShipSecond > 0) || power > c.DispatchPowerMW()+fleetEpsilon ||
			c.MaxVesselMW > s.cargo.MaxVesselMW || c.WarperRatePerMinute > 0 && s.cargo.WarperRatePerMinute <= 0 {
			return nil, nil, 0
		}
		old, proposed := sailingMinimum(s, *s.cargo), sailingMinimum(s, c)
		if old < 0 || proposed < 0 {
			return nil, nil, 0
		}
		saved += old - proposed
		next[i] = c
	}
	for _, share := range assigned {
		if !sailingEqual(share, quota) {
			return nil, nil, 0
		}
	}
	return next, shares, saved
}

// sailingBalanced 从准备交付的份额独立还原每槽船单。按目的星逐条守恒，不能跨航程抵扣功率或货量。
func sailingBalanced(lanes []industryplan.Route, perTower map[int32]map[int64]float64, cargo map[int32]industryplan.FleetCargo) bool {
	assigned := map[int64]float64{}
	for tower, parts := range perTower {
		c := cargo[tower]
		var load, trips, power, warp, maxMJ float64
		for _, r := range lanes {
			f, ok := parts[r.ToPlanetID]
			if !ok {
				continue
			}
			if !(f > 1e-13 && f <= 1 && r.VesselEnergyMJ/r.RoundTripSeconds <= c.MaxVesselMW) {
				return false
			}
			assigned[r.ToPlanetID] += f
			load += f * r.VesselLoad
			trips += f * r.VesselLoad / r.RoundTripSeconds
			power += f * r.VesselPowerMW
			warp += f * r.WarperRatePerMinute
			maxMJ = max(maxMJ, r.VesselEnergyMJ)
		}
		if !sailingEqual(load, c.VesselLoad) || !sailingEqual(trips, c.VesselLoad*c.TripsPerShipSecond) ||
			!sailingEqual(warp, c.WarperRatePerMinute) || maxMJ != c.MaxTripEnergyMJ || !(power <= c.DispatchPowerMW()+fleetEpsilon) {
			return false
		}
	}
	for _, r := range lanes {
		f := assigned[r.ToPlanetID]
		if !sailingEqual(f*r.RatePerMinute, r.RatePerMinute) || !sailingEqual(f*r.VesselLoad, r.VesselLoad) ||
			!sailingEqual(f*r.VesselPowerMW, r.VesselPowerMW) || !sailingEqual(f*r.WarperRatePerMinute, r.WarperRatePerMinute) {
			return false
		}
	}
	return true
}

// assignFleetSailings 仅在本星实际采矿且中继按全星量核算时启用。直供槽仍按原船时比例承担全部去向。
// 逻辑流：1. 查验同货全体发槽 => 2. 比较先装大塔和先装小塔 => 3. 全部守恒且确有节省后提交该货。
func assignFleetSailings(req *Request, input ProductionRequest, actual *industryplan.PlanetActual, fleet []industryplan.FleetStation) map[int32]map[int]map[int64]float64 {
	return assignReservedSailings(context.Background(), req, input, actual, fleet, nil)
}

// assignReservedSailings 只在完整航向、原船时、供料和新增补给槽均有凭证时提交某一货物。
func assignReservedSailings(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, fleet []industryplan.FleetStation, reserved sailingWarperSlots) map[int32]map[int]map[int64]float64 {
	plan := input.Plan
	if !plan.ManualRoutes || plan.MaterialQuote() || req.PlanetID <= 0 || req.PlanetID != plan.PlanetID || len(input.Options.SailingRoutes) == 0 {
		return nil
	}
	mines := map[int]bool{}
	for _, m := range plan.Mines {
		if m.RatePerMinute > 0 {
			mines[m.ItemID] = true
		}
	}
	limits := localContractLimits(req, plan, actual)
	var result map[int32]map[int]map[int64]float64
items:
	for _, item := range plan.OutboundFleet {
		id := item.ItemID
		if !mines[id] || limits[id] == nil || !(limits[id].mined > 0) {
			continue
		}
		if ctx.Err() != nil {
			return result
		}
		lanes := sailingLaneSet(input, item, reserved != nil)
		if len(lanes) < 2 {
			continue
		}
		var slots []sailingSlot
		perTower := map[int32]map[int64]float64{}
		proposed := map[int32]industryplan.FleetCargo{}
		var relay, total float64
		for i := range fleet {
			t := &fleet[i]
			for j, c := range t.Cargo {
				if c.ItemID != id {
					continue
				}
				index := t.BuildingIndex
				if index < 0 || int(index) >= len(req.Objects) || perTower[index] != nil || !(c.VesselLoad > 0) ||
					c.MaxVesselMW != item.MaxVesselMW || c.TripsPerShipSecond != item.TripsPerShipSecond ||
					c.MaxTripEnergyMJ != item.MaxTripEnergyMJ || c.FlowVesselMW != item.FlowVesselMW ||
					!sailingEqual(c.WarperRatePerMinute, item.WarperRatePerMinute*c.VesselLoad/item.VesselLoad) {
					continue items
				}
				b := &req.Objects[index].Building
				if b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 || b.Parameters[327] != 100 {
					continue items
				}
				n := stationSlot(b, id)
				if n < 0 || b.Parameters[n*6+2] != 1 || b.Parameters[n*6+3] <= 0 {
					continue items
				}
				total += c.VesselLoad
				perTower[index] = map[int64]float64{}
				if !isLocalRelay(b, id) {
					proposed[index] = c
					for _, r := range lanes {
						perTower[index][r.ToPlanetID] = c.VesselLoad / item.VesselLoad
					}
					continue
				}
				s := sailingSlot{station: t, cargo: &t.Cargo[j]}
				for _, other := range t.Cargo {
					if other.ItemID != id {
						s.otherMJ = max(s.otherMJ, other.MaxTripEnergyMJ)
					}
				}
				slots = append(slots, s)
				relay += c.VesselLoad
			}
		}
		if len(slots) < 2 || !sailingEqual(total, item.VesselLoad) {
			continue
		}
		var best int64
		var release []int32
		var chosen []sailingSlot
		var next []industryplan.FleetCargo
		var shares []map[int64]float64
		orders := sailingOrders(lanes)
		for _, order := range []int{1, -1} {
			slices.SortFunc(slots, func(a, b sailingSlot) int {
				return cmp.Or(cmp.Compare(b.otherMJ, a.otherMJ), order*cmp.Compare(b.cargo.VesselLoad, a.cargo.VesselLoad), cmp.Compare(a.station.BuildingIndex, b.station.BuildingIndex))
			})
			for _, direction := range orders {
				if ctx.Err() != nil {
					return result
				}
				candidate, distribution, saved := concentrateSailings(slots, direction, item.VesselLoad, relay)
				if saved <= best {
					continue
				}
				free, ok := reserved.canRelease(req, slots, candidate)
				if !ok {
					continue
				}
				best, chosen, next, shares, release = saved, slices.Clone(slots), candidate, distribution, free
			}
		}
		if best <= 0 {
			continue
		}
		for i, s := range chosen {
			proposed[s.station.BuildingIndex] = next[i]
			perTower[s.station.BuildingIndex] = shares[i]
		}
		if !sailingBalanced(lanes, perTower, proposed) || ctx.Err() != nil {
			continue
		}
		// 同货最后一次核验通过才清本次新开的补给槽；下游重新生成补给、派机和逐塔充电表。
		for _, index := range release {
			slot := reserved[index].slot
			clear(req.Objects[index].Building.Parameters[slot*6:][:6])
			delete(reserved, index)
		}
		for i, s := range chosen {
			*s.cargo = next[i]
		}
		if result == nil {
			result = map[int32]map[int]map[int64]float64{}
		}
		for index, distribution := range perTower {
			if result[index] == nil {
				result[index] = map[int]map[int64]float64{}
			}
			result[index][id] = distribution
		}
	}
	return result
}
