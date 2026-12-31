package industryplan

// 文件职责：只为已核验工地之间的手动换线重签实物回执。
// 使用：新货单已完整结算、尚未重新施工时。边界：库存、机组、矿路、厂区或塔位证明不足均回到原核验。

import (
	"maps"
	"math"
	"reflect"
	"slices"

	"DysonSphereBox/helper/quant"
)

// exchangeWitnesses 只修改供 verifyCandidate 比对的副本，原工包仍是失败后备。
// 新货单由 priceExchanges 从同一批工地生成，普通迁厂、换档和扩采不使用此入口。
func exchangeWitnesses(prior, next Result) (Result, int) {
	if !prior.Verified || len(prior.Planets) != len(next.Planets) {
		return prior, 0
	}
	reuse := prior
	count := 0
	for i, before := range prior.Planets {
		after := next.Planets[i]
		if before.PlanetID != after.PlanetID || slices.Equal(before.Ports, after.Ports) {
			continue
		}
		actual, ok := resignExchange(before, after, prior.Actuals[before.PlanetID])
		if !ok {
			continue
		}
		if count == 0 {
			reuse.Planets = slices.Clone(prior.Planets)
			reuse.Actuals = maps.Clone(prior.Actuals)
		}
		reuse.Planets[i], reuse.Actuals[before.PlanetID] = after, actual
		count++
	}
	return reuse, count
}

// sameExchangeSite 核对换线后重新投影的物料图和其余施工合同。
// 逐对原料与目标行允许拆并，图中每条边的货物、来源、去向和实际流量均须保持。
func sameExchangeSite(before, after PlanetPlan) bool {
	if !before.ManualRoutes || !after.ManualRoutes || before.PlanetID <= 0 || !sameInboundCargo(before.Inbound, after.Inbound) ||
		before.StationCount < after.StationCount || after.StationCount <= 0 ||
		!finite(before.OutboundVesselMW) || !finite(after.OutboundVesselMW) ||
		after.OutboundVesselMW < 0 || after.OutboundVesselMW > before.OutboundVesselMW+1e-9 {
		return false
	}
	old, now := before.Plan.FlowGraph, after.Plan.FlowGraph
	if old == nil || now == nil || !slices.Equal(old.Nodes, now.Nodes) ||
		!slices.Equal(old.ProductionOrder, now.ProductionOrder) || len(old.Edges) != len(now.Edges) {
		return false
	}
	for i, e := range old.Edges {
		n := now.Edges[i]
		// 针对重投影得到的独立精确值先核验数值，再按原换线标准核对浮点尾差和其余字段。
		_, oldErr := quant.FlowEdgeExactRate(e)
		_, newErr := quant.FlowEdgeExactRate(n)
		if oldErr != nil || newErr != nil || !sameExchangeRate(e.RatePerMinute, n.RatePerMinute) {
			return false
		}
		e.Exact, n.Exact = nil, nil
		e.RatePerMinute, n.RatePerMinute = 0, 0
		if e != n {
			return false
		}
	}
	// 这四项由 project 根据新端口重建；余下字段包括整组工艺、增产、设备、矿量与燃料。
	before.Plan.RawInputs, before.Plan.Targets = after.Plan.RawInputs, after.Plan.Targets
	before.Plan.FlowGraph, before.Plan.PlanID = after.Plan.FlowGraph, after.Plan.PlanID
	before.Ports, before.OutboundFleet = after.Ports, after.OutboundFleet
	before.Inbound = after.Inbound
	before.OutboundVesselMW, before.VesselCount, before.StationCount = after.OutboundVesselMW, after.VesselCount, after.StationCount
	return reflect.DeepEqual(before, after)
}

// sameExchangeRate 只容纳端口拆并造成的加法尾差，不能借用其它货物或塔的余量。
func sameExchangeRate(a, b float64) bool {
	return finite(a) && finite(b) && a >= 0 && b >= 0 && math.Abs(a-b) <= 1e-9
}

// exchangePorts 逐货种、逐方向核对整星供需，非运输端口保留原实物容量。
// 原版塔不编码手动对端，故相同供需可拆分给不同对端；不允许附带库存或使用额外旧回执补量。
func exchangePorts(before, after PlanetPlan, actual []Port) ([]Port, bool) {
	split := func(ports []Port) (map[portKey]float64, []Port, bool) {
		freight := map[portKey]float64{}
		var rest []Port
		for _, p := range ports {
			if p.Kind != "export" && p.Kind != "import" {
				rest = append(rest, p)
				continue
			}
			key := portKey{p.ItemID, p.Kind, p.PeerPlanetID}
			if p.ItemID <= 0 || p.PeerPlanetID <= 0 || p.PeerPlanetID == before.PlanetID || p.StorageItems != 0 ||
				!finite(p.RatePerMinute) || p.RatePerMinute <= 0 || freight[key] != 0 {
				return nil, nil, false
			}
			freight[key] = p.RatePerMinute
		}
		return freight, rest, true
	}
	old, other, ok := split(before.Ports)
	if !ok || len(old) == 0 {
		return nil, false
	}
	now, remaining, ok := split(after.Ports)
	if !ok || !sameAbsorbPorts(other, remaining) {
		return nil, false
	}
	signed, out, ok := split(actual)
	if !ok || !maps.EqualFunc(old, signed, sameExchangeRate) {
		return nil, false
	}
	totals := func(ports []Port) map[stationKey]float64 {
		rates := map[stationKey]float64{}
		for _, p := range ports {
			if p.Kind == "import" || p.Kind == "export" {
				rates[stationKey{p.ItemID, p.Kind}] += p.RatePerMinute
			}
		}
		return rates
	}
	if len(now) == 0 || !maps.EqualFunc(totals(before.Ports), totals(after.Ports), sameExchangeRate) {
		return nil, false
	}
	for _, p := range after.Ports {
		if p.Kind == "import" || p.Kind == "export" {
			out = append(out, p)
		}
	}
	return out, true
}

// resignExchange 沿用同一套建筑、接带和本地派机，仅重签逐对吞吐、配船和整星派船负荷。
// 原单逐塔充电上界继续覆盖新单，原实物与新合同均须通过端口和电力验收。
func resignExchange(before, after PlanetPlan, old PlanetActual) (PlanetActual, bool) {
	if old.Artifact == nil || old.Power == nil || before.Power == nil || before.Power.ExternalGridMW != 0 ||
		!sameExchangeSite(before, after) || CheckSiteWitness(before, old) != nil {
		return PlanetActual{}, false
	}
	ports, ok := exchangePorts(before, after, old.Ports)
	if !ok {
		return PlanetActual{}, false
	}
	fleet, ok := exchangeFleet(before, after, old.Fleet)
	if !ok {
		return PlanetActual{}, false
	}
	power := *old.Power
	power.RequiredMW = power.RequiredMW - before.OutboundVesselMW + after.OutboundVesselMW
	if !finite(power.RequiredMW) || power.RequiredMW < after.OutboundVesselMW || !finite(power.PowerMW) ||
		power.ExternalGridMW != 0 || power.RequiredMW > power.PowerMW+1e-6 {
		return PlanetActual{}, false
	}
	signed := old
	signed.Ports, signed.Fleet, signed.Power = ports, fleet, &power
	return signed, CheckSiteWitness(after, signed) == nil
}
