package planet

// 文件职责：按实接带量将多目的地的直供矿产集中到较少的发货槽。
// 使用：指定站对分流前，复用已核准的完整航线。边界：不增配船、不改变矿源和外供；含中继的货物交给原中继分流。

import (
	"cmp"
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// directSailingSlot 保存一座塔可用的船时与不可转移的出带速率。仅引用本次试分流的私有船单。
type directSailingSlot struct {
	sailingSlot
	rate float64 // 原船时占比对应的直供速率，不能挪到另一座塔。
	room float64 // 扣除同塔其他货物后可用的等效船数。
}

// assignDirectSailings 按货种独立试排，在私有副本中累计共塔负荷，取消时整批丢弃。
// 逻辑流：核对实装和矿路 => 逐货复原航向 => 固定带量分配长短程 => 逐槽验收后替换本轮船单。
func assignDirectSailings(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, fleet []industryplan.FleetStation) map[int32]map[int]map[int64]float64 {
	plan := input.Plan
	if ctx.Err() != nil || req == nil || actual == nil || !plan.ManualRoutes || plan.MaterialQuote() ||
		req.PlanetID <= 0 || plan.PlanetID != req.PlanetID || len(input.Options.SailingRoutes) == 0 || len(fleet) < 2 {
		return nil
	}
	// 限制单次扫描规模；超出时保留已核价的原分配。
	const budget = 1 << 20
	if len(input.Options.SailingRoutes) > budget || len(fleet) > budget || len(plan.Ports) > budget ||
		len(plan.OutboundFleet) > budget/(len(input.Options.SailingRoutes)+len(fleet)+len(plan.Ports)) {
		return nil
	}
	working := slices.Clone(fleet)
	seen := make(map[int32]bool, len(fleet))
	for i := range working {
		t := &working[i]
		if ctx.Err() != nil || seen[t.BuildingIndex] || t.BuildingIndex < 0 || int(t.BuildingIndex) >= len(req.Objects) ||
			t.Vessels <= 0 || t.Vessels > 10 || plan.VesselsPerStation > 0 && t.Vessels > plan.VesselsPerStation ||
			len(t.Cargo) == 0 || len(t.Cargo) > 5 {
			return nil
		}
		seen[t.BuildingIndex] = true
		t.Cargo = slices.Clone(t.Cargo)
		var used float64
		for _, c := range t.Cargo {
			if !(c.VesselLoad > 0) {
				return nil
			}
			used += c.VesselLoad
		}
		if used > float64(t.Vessels)+fleetEpsilon {
			return nil
		}
	}
	mined := map[int]bool{}
	for _, m := range plan.Mines {
		if m.RatePerMinute > 0 {
			mined[m.ItemID] = true
		}
	}
	// 生产装配以矿机后一座塔登记出带。仅有矿种声明或本供标记不足以证明直供能力。
	coverage := make(map[fleetFeed]float64)
	for _, m := range req.mineCoverage {
		if ctx.Err() != nil {
			return nil
		}
		if m.BuildingIndex >= 0 && m.BuildingIndex < len(req.Objects)-1 && m.RatePerMinute > 0 {
			b := req.Objects[m.BuildingIndex+1].Building
			key := fleetFeed{b.Index, m.ItemID}
			if coverage[key] != 0 {
				return nil
			}
			coverage[key] = m.RatePerMinute
		}
	}
	var result map[int32]map[int]map[int64]float64
	items := map[int]bool{}
	left := budget
	for _, item := range plan.OutboundFleet {
		id := item.ItemID
		if ctx.Err() != nil || items[id] {
			return nil
		}
		items[id] = true
		if !mined[id] || item.DirectRatePerMinute != 0 {
			continue
		}
		lanes := sailingLanes(input, item)
		if len(lanes) < 2 || len(lanes) > left/len(working) {
			continue
		}
		left -= len(lanes) * len(working)
		slots := directSailingSlots(req, working, coverage, lanes, item)
		if len(slots) < 2 {
			continue
		}
		next, shares := planDirectSailings(ctx, slots, lanes)
		if shares == nil {
			continue
		}
		if result == nil {
			result = make(map[int32]map[int]map[int64]float64)
		}
		for _, s := range slots {
			index := s.station.BuildingIndex
			*s.cargo = next[index]
			if result[index] == nil {
				result[index] = make(map[int]map[int64]float64)
			}
			result[index][id] = shares[index]
		}
	}
	if result == nil || ctx.Err() != nil {
		return nil
	}
	for i := range working {
		if result[working[i].BuildingIndex] != nil {
			fleet[i].Cargo = working[i].Cargo
		}
	}
	return result
}

// directSailingSlots 还原原船单下每个实槽的供货量和共用船位。整种货必须直供且有完整的实接和补给证据。
func directSailingSlots(req *Request, fleet []industryplan.FleetStation, coverage map[fleetFeed]float64, lanes []industryplan.Route, item industryplan.FleetCargo) []directSailingSlot {
	var rate, total float64
	for _, r := range lanes {
		if !(r.OutboundSeconds > 0 && r.OutboundSeconds <= r.RoundTripSeconds) {
			return nil
		}
		rate += r.RatePerMinute
	}
	var slots []directSailingSlot
	seen := make(map[int32]bool)
	for i := range fleet {
		t := &fleet[i]
		var target *industryplan.FleetCargo
		room := float64(t.Vessels)
		for j, c := range t.Cargo {
			if c.ItemID != item.ItemID {
				room -= c.VesselLoad
				continue
			}
			if target != nil || c.DirectRatePerMinute != 0 || c.MaxVesselMW != item.MaxVesselMW ||
				c.MaxTripEnergyMJ != item.MaxTripEnergyMJ || c.TripsPerShipSecond != item.TripsPerShipSecond ||
				c.FlowVesselMW != item.FlowVesselMW || !sailingEqual(c.WarperRatePerMinute, item.WarperRatePerMinute*c.VesselLoad/item.VesselLoad) {
				return nil
			}
			target = &t.Cargo[j]
		}
		if target == nil {
			continue
		}
		b := &req.Objects[t.BuildingIndex].Building
		if b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 || b.Parameters[327] != 100 || seen[b.Index] {
			return nil
		}
		seen[b.Index] = true
		n := stationSlot(b, item.ItemID)
		if n < 0 || b.Parameters[6*n+2] != 1 || b.Parameters[6*n+3] <= 0 ||
			(b.Parameters[6*n+1] != 0 && b.Parameters[6*n+1] != 1) {
			return nil
		}
		batch := lanes[0].RatePerMinute * lanes[0].RoundTripSeconds / (60 * lanes[0].VesselLoad)
		if !(batch > 0 && batch <= float64(b.Parameters[6*n+3])+fleetEpsilon) {
			return nil
		}
		q := rate * (target.VesselLoad / item.VesselLoad)
		key := fleetFeed{b.Index, item.ItemID}
		for _, cap := range []float64{req.exportFeeds[key], coverage[key]} {
			if !(q > 0 && cap > 0 && q <= cap+fleetEpsilon*max(1, q)) || math.IsInf(cap, 0) {
				return nil
			}
		}
		total += target.VesselLoad
		slots = append(slots, directSailingSlot{sailingSlot{station: t, cargo: target}, q, room})
	}
	if !sailingEqual(total, item.VesselLoad) {
		return nil
	}
	return slots
}

// directSailingPortion 先取剩余最长程，再用最短程等量置换至不超船位。单塔总带量固定。
// 按原单可行时，取满长程或占满本塔余量均不会抬高后续每件货物的平均船时。数值不符则丢弃本轮。
func directSailingPortion(lanes []industryplan.Route, left, take []float64, slot directSailingSlot) bool {
	clear(take)
	need, load := slot.rate, 0.0
	for i, r := range lanes {
		q := min(need, left[i])
		take[i], left[i], need = q, left[i]-q, need-q
		load += q * (r.VesselLoad / r.RatePerMinute)
		if need <= 0 {
			break
		}
	}
	if !sailingEqual(slot.rate-need, slot.rate) {
		return false
	}
	for i, j := 0, len(lanes)-1; load > slot.room+fleetEpsilon; {
		for i < j && take[i] <= 0 {
			i++
		}
		for i < j && left[j] <= 0 {
			j--
		}
		if i >= j {
			return false
		}
		a, b := lanes[i], lanes[j]
		delta := a.VesselLoad/a.RatePerMinute - b.VesselLoad/b.RatePerMinute
		if !(delta > 0) {
			return false
		}
		q := min(take[i], left[j], (load-slot.room)/delta)
		if !(q > 0) {
			return false
		}
		take[i], left[i] = take[i]-q, left[i]+q
		take[j], left[j] = take[j]+q, left[j]-q
		load -= q * delta
	}
	return true
}

// planDirectSailings 按每件可用船时降序分配。使用新航向重新计费，逐塔按共享船位和原版充电曲线审核。
// 边界：全部航向守恒且分流边数严格减少才交付。最终本地配机、同时预充和收货槽仍由原施工流程复核。
func planDirectSailings(ctx context.Context, slots []directSailingSlot, lanes []industryplan.Route) (map[int32]industryplan.FleetCargo, map[int32]map[int64]float64) {
	slices.SortFunc(slots, func(a, b directSailingSlot) int {
		return cmp.Or(cmp.Compare(b.room/b.rate, a.room/a.rate), cmp.Compare(b.rate, a.rate), cmp.Compare(a.station.BuildingIndex, b.station.BuildingIndex))
	})
	slices.SortFunc(lanes, func(a, b industryplan.Route) int {
		return cmp.Or(cmp.Compare(b.VesselLoad/b.RatePerMinute, a.VesselLoad/a.RatePerMinute), cmp.Compare(a.ToPlanetID, b.ToPlanetID))
	})
	left, take := make([]float64, len(lanes)), make([]float64, len(lanes))
	for i, r := range lanes {
		left[i] = r.RatePerMinute
	}
	next := make(map[int32]industryplan.FleetCargo, len(slots))
	shares := make(map[int32]map[int64]float64, len(slots))
	count := 0
	for _, s := range slots {
		if ctx.Err() != nil || !directSailingPortion(lanes, left, take, s) {
			return nil, nil
		}
		c := *s.cargo
		c.DirectRatePerMinute = s.rate
		c.VesselLoad, c.TripsPerShipSecond, c.MaxTripEnergyMJ = 0, 0, 0
		// 原混合扣电上界依赖旧船时，新方案按原货物最耗电航向保守核算。
		c.FlowVesselMW, c.WarperRatePerMinute = 0, 0
		row := map[int64]float64{}
		var rate float64
		for i, r := range lanes {
			f := take[i] / r.RatePerMinute
			if f <= 1e-13 {
				continue
			}
			row[r.ToPlanetID] = f
			rate += r.RatePerMinute * f
			c.VesselLoad += r.VesselLoad * f
			c.TripsPerShipSecond += f * r.VesselLoad / r.RoundTripSeconds
			c.MaxTripEnergyMJ = max(c.MaxTripEnergyMJ, r.VesselEnergyMJ)
			c.WarperRatePerMinute += r.WarperRatePerMinute * f
		}
		if !(c.VesselLoad > 0 && c.VesselLoad <= s.room+fleetEpsilon) || !sailingEqual(rate, s.rate) ||
			!sailingEqual(c.WarperRatePerMinute, s.cargo.WarperRatePerMinute) {
			return nil, nil
		}
		c.TripsPerShipSecond /= c.VesselLoad
		if sailingMinimum(s.sailingSlot, c) < 0 {
			return nil, nil
		}
		index := s.station.BuildingIndex
		count += len(row)
		next[index], shares[index] = c, row
	}
	if count >= len(slots)*len(lanes) || ctx.Err() != nil || !sailingBalanced(lanes, shares, next) {
		return nil, nil
	}
	return next, shares
}
