package industryplan

import (
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/quant"
)

// sourceConsolidationCandidate 是候选撤站的矿量账，不是可施工证明。
type sourceConsolidationCandidate struct {
	PlanetID                       int64
	Withdraw                       map[int]float64
	ConnectedRatio, PotentialRatio float64
	total                          float64
}

type sourceConsolidationPool struct {
	withdraw             map[int64]map[int]float64
	connected, potential map[int64]map[int]float64
	remaining            map[int64]bool
	eligible             map[int64]bool
}

// sourceConsolidationCandidates 按现有矿机余量优先、可开采矿源其次，列举可尝试替代的纯采集星。
// 只考虑已有工地，不调查域外资源。余量用于选择，不跳过实际布矿、供电或物流检查。
func sourceConsolidationCandidates(req Request, world World, book Result) []sourceConsolidationCandidate {
	p := newSourceConsolidationPool(req, world, book)
	return p.rank()
}

// sourceConsolidationDrops 以本轮剩余工地共享供给，产生可一起试撤的有序星号。
// 撤站不减全线原料账。每次移除候选后，先前移除的矿量仍占用剩余工地余量。
func sourceConsolidationDrops(req Request, world World, book Result) []int64 {
	return newSourceConsolidationPool(req, world, book).drops(false)
}

// sourceConsolidationConnectedDrops 只使用已验矿机的真实接带余量，优先尝试无需从未开发矿点补量的最小改动。
func sourceConsolidationConnectedDrops(req Request, world World, book Result) []int64 {
	return newSourceConsolidationPool(req, world, book).drops(true)
}

func (p sourceConsolidationPool) drops(connectedOnly bool) []int64 {
	var dropped []int64
	for {
		ranked := p.rank()
		// rank 先放只靠已接出的候选，且按当前剩余工地重算全部原矿量。
		if len(ranked) == 0 || connectedOnly && ranked[0].ConnectedRatio+1e-9 < 1 {
			return dropped
		}
		id := ranked[0].PlanetID
		dropped = append(dropped, id)
		delete(p.remaining, id)
	}
}

// newSourceConsolidationPool 收集实际布置余量和已知矿源名义容量；同一星球同货物只取一条最佳资源记录。
func newSourceConsolidationPool(req Request, world World, book Result) sourceConsolidationPool {
	var p sourceConsolidationPool
	if !book.Verified || len(book.Planets) < 2 {
		return p
	}
	p.withdraw = map[int64]map[int]float64{}
	p.connected = map[int64]map[int]float64{}
	p.potential = map[int64]map[int]float64{}
	p.remaining = map[int64]bool{}
	p.eligible = map[int64]bool{}
	known := make(map[int64]Planet, len(world.Planets))
	for _, x := range world.Planets {
		known[x.ID] = x
	}
	protected := consolidationProtectedSites(req, book)
	demand := map[int]float64{}
	for _, site := range book.Planets {
		id := site.PlanetID
		p.remaining[id] = true
		rates, connected := map[int]float64{}, map[int]float64{}
		for _, m := range site.Mines {
			if m.ItemID <= 0 || !finite(m.RatePerMinute) || !significant(m.RatePerMinute) {
				continue
			}
			rates[m.ItemID] += m.RatePerMinute
			demand[m.ItemID] += m.RatePerMinute
			cap := m.RatePerMinute
			if finite(m.ConnectedCapacityPerMinute) {
				cap = max(cap, m.ConnectedCapacityPerMinute)
			}
			connected[m.ItemID] += cap
		}
		for item, cap := range book.Actuals[id].ConnectedMining {
			if item > 0 && finite(cap) {
				connected[item] = max(connected[item], cap)
			}
		}
		p.withdraw[id], p.connected[id] = rates, connected
		body, ok := known[id]
		if !protected[id] && ok && body.Buildable && sourceOnlyConsolidationSite(site, rates) {
			p.eligible[id] = true
		}
	}
	for _, site := range book.Planets {
		id := site.PlanetID
		caps := map[int]float64{}
		for item, v := range p.connected[id] {
			caps[item] = v
		}
		body, ok := known[id]
		if !ok || !body.Buildable {
			p.potential[id] = caps
			continue
		}
		resources := body.Resources
		if world.CachedResources != nil {
			if cached, complete, found := world.CachedResources(id); found && complete {
				resources = cached
			}
		}
		// 大矿机最大化请求的覆盖数可为零；此处只用每矿点能力估算候选总量。
		measured := req
		measured.Mining.CoveredVeins = max(1, measured.Mining.CoveredVeins)
		for _, res := range resources {
			if !significant(demand[res.ItemID]) {
				continue
			}
			cap, unit, _ := resourceCapacity(measured, res, demand[res.ItemID])
			if finite(cap) && finite(unit) && significant(unit) {
				caps[res.ItemID] = max(caps[res.ItemID], cap)
			}
		}
		p.potential[id] = caps
	}
	return p
}

// sourceOnlyConsolidationSite 保护制造、交付、储能和中转。矿站自己的发电设施随矿站重算。
func sourceOnlyConsolidationSite(site PlanetPlan, rates map[int]float64) bool {
	if len(rates) == 0 || site.Plan.MachineCount > 0 || len(site.Plan.Productions) > 0 || site.Photons != nil {
		return false
	}
	fuel := map[int]bool{}
	if site.Power != nil {
		if site.Power.ExternalGridMW > 0 {
			return false
		}
		fuel[site.Power.FuelItemID] = true
		for _, s := range site.Power.Sources {
			fuel[s.FuelItemID] = true
		}
	}
	exported := map[int]float64{}
	for _, port := range site.Ports {
		if port.StorageItems > 0 {
			return false
		}
		switch port.Kind {
		case "mining", "power-fuel":
		case "import":
			if !fuel[port.ItemID] {
				return false
			}
		case "export":
			exported[port.ItemID] += port.RatePerMinute
			if exported[port.ItemID] > rates[port.ItemID]+quant.FlowTolerance(exported[port.ItemID], rates[port.ItemID]) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (p sourceConsolidationPool) rank() []sourceConsolidationCandidate {
	if len(p.remaining) < 2 {
		return nil
	}
	connected, potential, pending := map[int]float64{}, map[int]float64{}, map[int]float64{}
	ids := make([]int64, 0, len(p.withdraw))
	for id := range p.withdraw {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		rates := p.withdraw[id]
		if !p.remaining[id] {
			for item, rate := range rates {
				pending[item] += rate
			}
			continue
		}
		for item, cap := range p.connected[id] {
			connected[item] += cap
		}
		for item, cap := range p.potential[id] {
			potential[item] += cap
		}
		for item, rate := range rates {
			connected[item] -= rate
			potential[item] -= rate
		}
	}
	var ranked []sourceConsolidationCandidate
	for id := range p.eligible {
		if !p.remaining[id] {
			continue
		}
		rates := p.withdraw[id]
		c := sourceConsolidationCandidate{PlanetID: id, Withdraw: rates, ConnectedRatio: math.Inf(1), PotentialRatio: math.Inf(1)}
		// 从当前余量中扣掉本候选星全部空闲额度，再为它与此前所有撤站补足货量。
		for item, oldDemand := range pending {
			if !significant(oldDemand) || significant(rates[item]) {
				continue
			}
			c.ConnectedRatio = min(c.ConnectedRatio, max(0, connected[item]-p.connected[id][item])/oldDemand)
			c.PotentialRatio = min(c.PotentialRatio, max(0, potential[item]-p.potential[id][item])/oldDemand)
		}
		for item, rate := range rates {
			c.total += rate
			c.ConnectedRatio = min(c.ConnectedRatio, max(0, connected[item]-max(0, p.connected[id][item]-rate))/(rate+pending[item]))
			c.PotentialRatio = min(c.PotentialRatio, max(0, potential[item]-max(0, p.potential[id][item]-rate))/(rate+pending[item]))
		}
		if c.PotentialRatio+1e-9 >= 1 {
			ranked = append(ranked, c)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if fitA, fitB := a.ConnectedRatio+1e-9 >= 1, b.ConnectedRatio+1e-9 >= 1; fitA != fitB {
			return fitA
		}
		if a.total != b.total {
			return a.total < b.total
		}
		if a.ConnectedRatio != b.ConnectedRatio {
			return a.ConnectedRatio > b.ConnectedRatio
		}
		return a.PlanetID < b.PlanetID
	})
	return ranked
}

// consolidationProtectedSites 保留明确指定的星球和本订单固定交付服务。
func consolidationProtectedSites(req Request, book Result) map[int64]bool {
	protected := map[int64]bool{req.CenterPlanetID: true, book.CenterPlanetID: true, book.StoragePlanetID: true}
	if enabled(req.EnableStorage, true) {
		protected[req.StoragePlanetID] = true
	}
	for _, id := range req.TargetPlanetIDs {
		protected[id] = true
	}
	for _, id := range req.DeliveryPlanetIDs {
		protected[id] = true
	}
	// 只有当前使用的能量枢纽依赖充电端。切回自动或已有电网后释放旧的充电星。
	if req.EnablePower {
		protectCharge := func(choice EnergyChoice) {
			if choice.Mode == "fixed" && choice.FacilityID == 2209 {
				protected[choice.ChargePlanetID] = true
			}
		}
		protectCharge(req.Energy.Default)
		for _, o := range req.Energy.Overrides {
			protected[o.PlanetID] = true
			protectCharge(o.Choice)
		}
	}
	if req.Dyson.Mode == "sphere" {
		for _, d := range req.Dyson.Supplies {
			for _, id := range d.PlanetIDs {
				protected[id] = true
			}
		}
	}
	return protected
}
