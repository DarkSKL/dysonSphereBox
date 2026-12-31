package planet

// 文件职责：在已选工地的制造初图通过后生成独立的行星收货站副本。
// 使用：调用方保留原工地直至整包分图回放成功。边界：不移动带路、塔位或电网，不消耗跨星槽，不改派机方向。

import (
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/shared/stationlayout"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// TakeReceiverTrial 职责：从本轮初图取走尚未交付的可选副本；使用：工地正式通过后仅调用一次；边界：副本不会写入模板或施工缓存。
func (p *ProductionResult) TakeReceiverTrial() *ProductionResult {
	next := p.receiverTrial
	p.receiverTrial = nil
	return next
}

// ReceiverCount 职责：报告已经通过单星验证的行星站数；使用：分图与材料清单；边界：不可计入可配船的星际站数。
func (p *ProductionResult) ReceiverCount() int { return len(p.receivers) }

// receiverModel 职责：核对锁定版本行星站型号、首槽上限和无派机的待机功率。
// 使用：候选与分图复核共用。边界：原型数据缺失或几何模板发生变化时停用替换。
func receiverModel(c *facts.Catalog) (int, bool) {
	if c == nil {
		return 0, false
	}
	local, ok := c.Lookup(2103)
	old, found := c.Lookup(2104)
	if !ok || !found || local.ModelIndex != 49 || old.ModelIndex != 50 || !local.PowerKnown || !old.PowerKnown ||
		local.Power == nil || old.Power == nil || local.Power.Node || old.Power.Node ||
		local.Power.Work != 200000 || local.Power.Idle != 1000 || local.Power.Idle != old.Power.Idle {
		return 0, false
	}
	config, err := stationlayout.Configuration(2103, 0)
	if err != nil || config.Mode != 3 || config.ItemSlots != 4 || config.DualRoleFields || config.LargeCapacity {
		return 0, false
	}
	for _, id := range []int{2103, 2104} {
		if ports, err := transport.StationPortCount(id); err != nil || ports != 12 {
			return 0, false
		}
	}
	limit, err := transport.StationItemCapacity(2103)
	return limit, err == nil && limit == 5000
}

// receiverChargeIndex 职责：查找唯一的原位星际塔充电凭证；使用：只转移无船机工作负荷的空载塔；边界：不得借其他塔的过剩充电额度。
func receiverChargeIndex(rows []industryplan.StationCharge, at Position, joules int32) int {
	result := -1
	lon, lat := math.Remainder(at.Longitude, 2*math.Pi)*180/math.Pi, at.Latitude*180/math.Pi
	for i, r := range rows {
		if r.Longitude != lon || r.Latitude != lat {
			continue
		}
		if result >= 0 || r.Joules != joules || r.ShipMW != 0 || r.DroneMW != 0 || r.TripMJ != 0 || r.FlowMW != 0 || r.TripsPerSecond != 0 {
			return -1
		}
		result = i
	}
	return result
}

// tryReceiverTrial 职责：按实接槽和供方已通过的整塔配送证明筛选纯收货站；使用：候选正式装配后及获选星球重建时。
// 边界：原案已对每个供塔逐货核算所有可达需塔中最远的整架占机，候选不装机、不改变配对集合或飞行距离。
// 逻辑流：1. 逐项收集已验制造带口 => 2. 逐塔验证库存和派机 => 3. 隔离副本更换模型 => 4. 重新核对电网、占地、实物与分图。
func tryReceiverTrial(ctx context.Context, req *Request, input ProductionRequest, base ProductionResult) *ProductionResult {
	o := input.Options
	if !o.PlanetaryReceivers || input.Plan.SinglePlanet || input.Plan.MaterialQuote() ||
		base.Actual.Power == nil || base.Actual.PlanetaryChargeJoules != 0 || base.ItemCounts[2103] != 0 || base.terminalPoleShift ||
		len(req.receiverDispatch) == 0 || len(req.manufacturingReceivers) == 0 ||
		len(base.Actual.Charging) != base.StationCount || base.StationCount <= max(1, input.Plan.StationCount) ||
		o.DroneCargo <= 0 || !(o.DroneSpeed > 0) || ctx.Err() != nil {
		return nil
	}
	device, err := facts.Load()
	if err != nil {
		return nil
	}
	limit, ok := receiverModel(device)
	if !ok {
		return nil
	}
	rows := receiverRows(req, input, &base.Actual)
	if len(rows) == 0 {
		return nil
	}
	links := receiverLinks(rows, func(visit func(blueprint.Building)) {
		for i := range req.Objects {
			visit(req.Objects[i].Building)
		}
	})
	groups := localFreightSlots(req, input.Plan, &base.Actual, o.DroneCargo)
	receiverFreight(req, input.Plan, &base.Actual, groups)
	replaced := map[int]bool{}
	accepted := map[int]receiverProof{}
	for _, i := range slices.Sorted(maps.Keys(rows)) {
		if ctx.Err() != nil {
			return nil
		}
		if base.StationCount-len(accepted) <= max(1, input.Plan.StationCount) {
			break
		}
		r := rows[i]
		if !confirmReceiver(ctx, req, i, r, groups[r.item], links[i], limit) {
			continue
		}
		j := receiverChargeIndex(base.Actual.Charging, r.at, req.Objects[i].Building.Parameters[320])
		if j < 0 || replaced[j] {
			continue
		}
		replaced[j] = true
		accepted[i] = *r
	}
	if len(accepted) == 0 {
		return nil
	}
	trial, next := *req, base
	trial.Objects = cloneManufacturingObjects(req.Objects)
	next.Actual.Charging = nil
	for j, c := range base.Actual.Charging {
		if !replaced[j] {
			next.Actual.Charging = append(next.Actual.Charging, c)
		}
	}
	for _, i := range slices.Sorted(maps.Keys(accepted)) {
		r := accepted[i]
		b := &trial.Objects[i].Building
		b.ItemID, b.ModelIndex = 2103, 49
		b.Parameters[3], b.Parameters[320] = int32(r.capacity), 200000
		next.Actual.PlanetaryChargeJoules += 200000
		next.receivers = append(next.receivers, r)
	}
	// 旧图预充余量不足时不接受换塔，不能让行星站首批接电挤掉原有分批任务。
	total := next.Actual.PlanetaryChargeJoules
	for _, c := range next.Actual.Charging {
		floor, err := c.MinimumJoules()
		if err != nil || c.Joules < floor {
			return nil
		}
		total += int64(c.Joules)
	}
	supply := next.Actual.Power.PowerMW + next.Actual.Power.ExternalGridMW
	if !(float64(total)*.00006+next.Actual.StartupReserveMW <= supply) {
		return nil
	}
	if !fixedGridIntact(ctx, &trial, device) {
		return nil
	}
	draw := actualElectricalDemand(trial, input.Plan, device)
	if !(draw <= supply && draw <= actualElectricalDemand(*req, input.Plan, device)) {
		return nil
	}
	review := &planetGeometryReview{rows: input.Plan.Plan.Productions}
	out, err := Build(context.WithValue(ctx, planetGeometryKey{}, review), trial)
	if err != nil || out.Anchor != base.Anchor || out.BuildingCount != base.BuildingCount || out.FoundationCells > base.FoundationCells ||
		out.StationCount+len(accepted) != base.StationCount || out.StationCount < input.Plan.StationCount ||
		out.ItemCounts[2103] != len(accepted) || !maps.Equal(out.LocalModes, base.LocalModes) || !slices.Equal(out.LocalDroneItems, base.LocalDroneItems) {
		return nil
	}
	// 通用输出只累计星际槽。补入本次实际行星槽，同时逐物品核对其余库存完全不变。
	expected := maps.Clone(base.StationStorage)
	for i, r := range accepted {
		expected[r.item] += r.capacity - int(req.Objects[i].Building.Parameters[3])
		out.StationStorage[r.item] += r.capacity
	}
	if !maps.Equal(out.StationStorage, expected) || industryplan.CheckSiteWitness(input.Plan, next.Actual) != nil {
		return nil
	}
	next.Result = out
	return &next
}
