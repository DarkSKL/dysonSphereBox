package industryplan

// 文件职责：尝试把一个已核验工地折叠至一颗仍在使用的星球，不重新选择其余制造和矿源。
// 使用：固定目标撤站候选。边界：手动资源、特殊供电或不能完整复算的合同交回常规分工；本函数不签发施工回执。

import (
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// absorptionHosts 从本次已施工星球选少数承接点。已接矿余量优先，其次旧航线和制造机量仅作搜索顺序。
func (seed *developmentSeed) absorptionHosts(world World, prior Result, drop int64) []int64 {
	return seed.rankedHosts(prior, drop, newSourceConsolidationPool(seed.request, world, prior), consolidationProtectedSites(seed.request, prior))
}

// rankedHosts 同时保留近路和有空地的选择。矿口、电力和地形仍由候选合同及逐星施工检查。
func (seed *developmentSeed) rankedHosts(prior Result, drop int64, pool sourceConsolidationPool, protected map[int64]bool) []int64 {
	if protected[drop] {
		return nil
	}
	type score struct {
		id                  int64
		newMining, shipping float64
		machines            int
		density             float64
	}
	var choices []score
	donorItems := slices.Sorted(maps.Keys(pool.withdraw[drop]))
	for _, site := range prior.Planets {
		id := site.PlanetID
		if id == drop || !seed.planets[id].Buildable {
			continue
		}
		land := 0.5
		if seed.planets[id].DrySurface {
			land = .85
		}
		if prior.expansionSeed != nil {
			if share, ok := prior.expansionSeed.factoryLand[id]; ok && finite(share) {
				land = max(.05, share)
			}
		}
		s := score{id: id, machines: site.Plan.MachineCount, density: float64(layoutWork(site)) / land}
		valid := true
		for _, item := range donorItems {
			need := pool.withdraw[drop][item]
			want := pool.withdraw[id][item] + need
			if pool.potential[id][item]+quant.FlowTolerance(pool.potential[id][item], want) < want {
				valid = false
				break
			}
			s.newMining += max(0, want-pool.connected[id][item])
		}
		if !valid {
			continue
		}
		for _, r := range prior.Routes {
			if r.FromPlanetID == drop {
				s.shipping += r.RatePerMinute * distance(seed.planets[id], seed.planets[r.ToPlanetID])
			}
			if r.ToPlanetID == drop {
				s.shipping += r.RatePerMinute * distance(seed.planets[r.FromPlanetID], seed.planets[id])
			}
		}
		choices = append(choices, s)
	}
	slices.SortStableFunc(choices, func(a, b score) int {
		if a.newMining != b.newMining {
			if a.newMining < b.newMining {
				return -1
			}
			return 1
		}
		if a.shipping != b.shipping {
			if a.shipping < b.shipping {
				return -1
			}
			return 1
		}
		if a.machines != b.machines {
			return a.machines - b.machines
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	result := make([]int64, 0, min(3, len(choices)))
	for _, s := range choices[:min(3, len(choices))] {
		result = append(result, s.id)
	}
	if len(choices) > len(result) {
		// 最近几条航路可能都指向同一批满载大厂。额外报价几颗较空的工地，
		// 优先已有接带余量的矿场，负荷相同时保持原航程和星号顺序。
		slices.SortStableFunc(choices, func(a, b score) int {
			if (a.newMining == 0) != (b.newMining == 0) {
				if a.newMining == 0 {
					return -1
				}
				return 1
			}
			if a.density < b.density {
				return -1
			}
			if a.density > b.density {
				return 1
			}
			return 0
		})
		width := int(math.Ceil(math.Sqrt(float64(len(choices)))))
		for _, s := range choices[:width] {
			if !slices.Contains(result, s.id) {
				result = append(result, s.id)
			}
		}
	}
	return result
}

// absorbWorksite 复算同一已验订单的工序、端口、矿量、物流及供电，不调用完整全球分工。
func (seed *developmentSeed) absorbWorksite(ctx context.Context, world World, prior Result, drop, host int64) (Result, bool) {
	return seed.absorbWorksites(ctx, world, prior, map[int64]int64{drop: host})
}

// absorbWorksites 允许多个工地迁入同一承接星，一次结算矿量、设备、电力与共享航线。
func (seed *developmentSeed) absorbWorksites(ctx context.Context, world World, prior Result, moves map[int64]int64) (Result, bool) {
	return seed.absorbWorksitesCore(ctx, world, prior, moves, nil)
}

// absorbWorksitesWithSplit 在普通整站合并的同一次物料与物流重算中，加入一笔已接矿运分流。
// 边界：失败不改变旧合并候选，本函数只给合同报价，调用方仍须逐星核验。
func (seed *developmentSeed) absorbWorksitesWithSplit(ctx context.Context, world World, prior Result, moves map[int64]int64, split developmentSplitTrial) (Result, bool) {
	return seed.absorbWorksitesCore(ctx, world, prior, moves, &split)
}

func (seed *developmentSeed) absorbWorksitesCore(ctx context.Context, world World, prior Result, moves map[int64]int64, split *developmentSplitTrial) (Result, bool) {
	if split != nil {
		if split.Drop == 0 || split.Host == 0 || moves[split.Drop] != 0 || moves[split.Host] != 0 {
			return Result{}, false
		}
		moves = maps.Clone(moves)
		if moves == nil {
			moves = map[int64]int64{}
		}
		moves[split.Drop] = split.Host
	}
	var fail Result
	if seed == nil || ctx.Err() != nil || !prior.Verified || len(prior.ResourceGaps) != 0 ||
		len(moves) == 0 || !enabled(seed.request.EnableLogistics, true) {
		return fail, false
	}
	byID := make(map[int64]PlanetPlan, len(prior.Planets))
	for _, site := range prior.Planets {
		byID[site.PlanetID] = site
	}
	protected := consolidationProtectedSites(seed.request, prior)
	donors := map[int64][]int64{}
	mergedPower := map[int64]*PowerPlan{}
	growByHost := map[int64]map[int]float64{}
	for _, drop := range slices.Sorted(maps.Keys(moves)) {
		host := moves[drop]
		donor, ok := byID[drop]
		dest, hostOK := byID[host]
		if !ok || !hostOK || protected[drop] || moves[host] != 0 ||
			!seed.planets[host].Buildable || donor.Photons != nil || dest.Photons != nil ||
			len(donor.Plan.Productions) != len(donor.BlockIDs) || len(dest.Plan.Productions) != len(dest.BlockIDs) {
			return fail, false
		}
		if donor.Power != nil && donor.Power.FacilityID == 2203 &&
			(seed.planets[drop].WindFactor <= 0 || seed.planets[drop].WindFactor != seed.planets[host].WindFactor) {
			return fail, false
		}
		// 涉及日照、蓄电、接收器/储能枢纽或外接电网的迁移走原完整分工。
		basePower := mergedPower[host]
		if len(donors[host]) == 0 {
			basePower = dest.Power
			growByHost[host] = map[int]float64{}
		}
		merged, ok := absorbPower(donor.Power, basePower)
		if !ok {
			return fail, false
		}
		donors[host] = append(donors[host], drop)
		mergedPower[host] = merged
		if split != nil && drop == split.Drop {
			continue
		}
		for _, m := range donor.Mines {
			if !significant(m.RatePerMinute) || m.Kind != "solid" {
				return fail, false
			}
			growByHost[host][m.ItemID] += m.RatePerMinute
		}
	}
	if split != nil && !seed.addAbsorbSplitMining(world, prior, moves, *split, growByHost) {
		return fail, false
	}
	req := seed.request
	kept := maps.Clone(seed.planets)
	for drop := range moves {
		delete(kept, drop)
	}
	req, err := prepareRetainedMining(ctx, req, world, &prior, kept)
	if err != nil {
		return fail, false
	}
	out := prior
	out.Verified = false
	out.Planets, out.Routes, out.External, out.Actuals = nil, nil, nil, nil
	out.Development = nil
	out.ResourceGaps = nil
	c := candidate{ctx: ctx, req: req, center: prior.CenterPlanetID, storage: prior.StoragePlanetID,
		profile: seed.profile, remoteRules: world.RemoteRules, miningBeltLevel: req.ConstructionBeltLevel, world: map[int64]*location{}, result: out}
	replace := func(id int64) int64 {
		if host := moves[id]; host != 0 {
			return host
		}
		return id
	}
	for _, x := range prior.External {
		switch x.Kind {
		case "warpers", "charging-peak":
			continue // 由实际新航线和塔数生成。
		case "resource-data", "resource-shortfall", "collector-placement", "transport":
			return fail, false
		}
		if moves[x.PlanetID] != 0 || moves[x.PeerPlanetID] != 0 {
			return fail, false
		}
		c.result.External = append(c.result.External, x)
	}
	for _, site := range prior.Planets {
		id := site.PlanetID
		if moves[id] != 0 {
			continue
		}
		p := site
		p.Ports, p.Mines, p.OutboundFleet = nil, nil, nil
		p.StationCount, p.VesselCount, p.OutboundVesselMW = 0, 0, 0
		p.VesselsPerStation, p.FleetStationLimit = 0, 0
		grow := growByHost[id]
		if len(donors[id]) > 0 {
			p.Power = mergedPower[id]
			p.Plan.Productions = slices.Clone(p.Plan.Productions)
			p.BlockIDs = slices.Clone(p.BlockIDs)
			for _, donorID := range donors[id] {
				donor := byID[donorID]
				p.Plan.Productions = append(p.Plan.Productions, donor.Plan.Productions...)
				p.BlockIDs = append(p.BlockIDs, donor.BlockIDs...)
				p.Plan.MachineCount += donor.Plan.MachineCount
				p.Plan.PowerMW += donor.Plan.PowerMW
			}
		}
		l := &location{planet: kept[id], balance: map[int]float64{}, plan: p}
		c.ids = append(c.ids, id)
		c.world[id] = l
		for _, m := range site.Mines {
			if grow[m.ItemID] > 0 {
				if m.Kind != "solid" {
					return fail, false
				}
				grow[m.ItemID] += m.RatePerMinute
			} else {
				l.plan.Mines = append(l.plan.Mines, m)
			}
		}
		for _, port := range site.Ports {
			switch port.Kind {
			case "import", "export": // 从准确逐对航线生成，不能把旧塔角色复制到新星球。
			case "mining":
				if grow[port.ItemID] <= 0 {
					l.add(port)
				}
			default:
				l.add(port)
			}
		}
	}
	for _, host := range slices.Sorted(maps.Keys(donors)) {
		for _, id := range donors[host] {
			for _, p := range byID[id].Ports {
				switch p.Kind {
				case "mining", "import", "export":
				case "power-fuel":
					if p.PeerPlanetID != 0 || p.StorageItems != 0 {
						return fail, false
					}
					c.world[host].add(p)
				default:
					return fail, false
				}
			}
		}
	}
	for _, host := range slices.Sorted(maps.Keys(growByHost)) {
		grow := growByHost[host]
		for _, item := range slices.Sorted(maps.Keys(grow)) {
			// 只在宿主重计受影响固矿；其余采区合同及额度照旧。
			got := c.useResource(c.world[host], item, grow[item], map[int64]float64{}, []int64{host}, nil)
			if math.Abs(got-grow[item]) > quant.FlowTolerance(got, grow[item]) {
				return fail, false
			}
		}
	}
	// 按原账本顺序走每条航线。尾数、阵列顺序与同货种重复发货均是原回执的一部分。
	// 只有换了端点的航线重算物理条件，自运归还给本星物料账。
	for _, r := range prior.Routes {
		if ctx.Err() != nil || !finite(r.RatePerMinute) || r.RatePerMinute <= 0 {
			return fail, false
		}
		if split != nil && r.FromPlanetID == split.Drop {
			continue
		}
		from, to := replace(r.FromPlanetID), replace(r.ToPlanetID)
		if from == to {
			continue
		}
		src, dst := c.world[from], c.world[to]
		if src == nil || dst == nil {
			return fail, false
		}
		if from == r.FromPlanetID && to == r.ToPlanetID {
			if !retainAbsorbRoute(&c, src, dst, r) {
				return fail, false
			}
			continue
		}
		got := c.transfer(src, dst, r.ItemID, r.RatePerMinute)
		if math.Abs(got-r.RatePerMinute) > quant.FlowTolerance(got, r.RatePerMinute) {
			return fail, false
		}
	}
	if split != nil {
		for _, r := range split.Routes {
			from, to := r.FromPlanetID, replace(r.ToPlanetID)
			src, dst := c.world[from], c.world[to]
			if src == nil || dst == nil {
				return fail, false
			}
			got := c.transfer(src, dst, r.ItemID, r.RatePerMinute)
			if math.Abs(got-r.RatePerMinute) > quant.FlowTolerance(got, r.RatePerMinute) {
				return fail, false
			}
		}
	}
	return c.finishRetainedRoutes(ctx, prior, byID, donors, growByHost, len(moves))
}

// finishRetainedRoutes 职责：在原产量下复核撤站或改线后的局部合同。
// 使用：逐对派船及各项非运输端口齐备后调用。边界：仅产出报价，不能代替整星施工验收。
func (c *candidate) finishRetainedRoutes(ctx context.Context, prior Result, byID map[int64]PlanetPlan,
	donors map[int64][]int64, growByHost map[int64]map[int]float64, dropped int) (Result, bool) {
	var fail Result
	catalog, err := facts.Load()
	if err != nil {
		return fail, false
	}
	oldRoutes, newRoutes := absorbRoutesBySite(prior.Routes), absorbRoutesBySite(c.result.Routes)
	manual := needsStationRoutes(c.result.Routes)
	reuse := map[int64]PlanetPlan{}
	var changed []int64
	for _, id := range c.ids {
		loc := c.world[id]
		prev := byID[id]
		// 保留经施工验证的辅机用电底座；推算新增派船/主设备，并让完整施工核验兜底实际辅机。
		unchanged := len(donors[id]) == 0 && len(growByHost[id]) == 0 && sameAbsorbPorts(loc.plan.Ports, prev.Ports) &&
			prev.OutboundVesselMW == loc.plan.OutboundVesselMW && slices.Equal(oldRoutes[id], newRoutes[id]) &&
			prev.ManualRoutes == manual
		if unchanged {
			// 端点、路由、工序、矿区、旧电力和全局手动航线策略不变：保留原合同及其已验顺序。
			loc.plan = prev
			reuse[id] = prev
			continue
		}
		if !absorbMaterialClosed(loc.plan) {
			return fail, false
		}
		changed = append(changed, id)
		previousCore := powerDemand(catalog, &location{plan: prev})
		previousRequired := 0.
		if prev.Power != nil {
			previousRequired = prev.Power.RequiredMW
		}
		for _, donorID := range donors[id] {
			donor := byID[donorID]
			previousCore += powerDemand(catalog, &location{plan: donor})
			if donor.Power != nil {
				previousRequired += donor.Power.RequiredMW
			}
		}
		demand := powerDemand(catalog, loc)
		baseline := max(demand, previousRequired+max(0, demand-previousCore))
		if loc.plan.Power != nil {
			if baseline > loc.plan.Power.PowerMW+loc.plan.Power.ExternalGridMW+1e-6 {
				return fail, false
			}
			power := *loc.plan.Power
			power.RequiredMW = baseline
			loc.plan.Power = &power
		} else if c.req.EnablePower && (len(donors[id]) > 0 || demand > previousCore+1e-6) && demand > 1e-6 {
			return fail, false
		}
		if sameAbsorbPorts(loc.plan.Ports, prev.Ports) {
			loc.plan.Ports = prev.Ports
		} else if manual && prev.ManualRoutes && len(donors[id]) == 0 && len(growByHost[id]) == 0 {
			// 手动进口换对端时保留原物料行序，结算会据此重建逐项进出账。
			if ordered, ok := orderManualImportPorts(prev.Ports, loc.plan.Ports); ok {
				loc.plan.Ports = ordered
			}
		}
	}
	ids := c.ids
	c.ids = changed
	if c.finalize(ctx, prior.Plan) != nil {
		return fail, false
	}
	for _, x := range prior.External {
		if _, unchanged := reuse[x.PlanetID]; unchanged && x.Kind == "warpers" {
			c.result.External = append(c.result.External, x)
		}
	}
	for _, site := range c.result.Planets {
		reuse[site.PlanetID] = site
	}
	c.ids, c.result.Planets = ids, nil
	for _, id := range ids {
		if site, ok := reuse[id]; ok {
			c.result.Planets = append(c.result.Planets, site)
		}
	}
	if len(c.result.Planets) != len(prior.Planets)-dropped || c.checkGrid() != nil || ctx.Err() != nil {
		return fail, false
	}
	for _, x := range c.result.External {
		if x.Kind == "grid-power" && !slices.Contains(prior.External, x) {
			return fail, false
		}
	}
	c.result.Score, c.result.ScoreBasis = c.score()
	return c.result, true
}

// retainAbsorbRoute 沿用同档同端点同设定的已验往返、耗电和船时，仍核对本候选的发送总船位。
func retainAbsorbRoute(c *candidate, from, to *location, r Route) bool {
	if !finite(r.VesselLoad) || r.VesselLoad <= 0 || !finite(r.VesselPowerMW) || r.VesselPowerMW < 0 {
		return false
	}
	if c.remoteRules != nil {
		if _, banned := c.remoteRules(from.planet.ID, to.planet.ID, int64(r.ItemID)); banned {
			return false
		}
	}
	nextFleet := from.fleet + r.VesselLoad
	if limit := c.req.Logistics.MaxStationsPerPlanet; limit > 0 {
		maxFleet := float64(limit) * float64(c.req.Logistics.VesselsPerStation)
		if nextFleet > maxFleet+quant.FlowTolerance(nextFleet, maxFleet) {
			return false
		}
	}
	from.fleet = nextFleet
	from.plan.OutboundVesselMW += r.VesselPowerMW
	from.add(Port{ItemID: r.ItemID, Kind: "export", RatePerMinute: r.RatePerMinute, PeerPlanetID: to.planet.ID})
	to.add(Port{ItemID: r.ItemID, Kind: "import", RatePerMinute: r.RatePerMinute, PeerPlanetID: from.planet.ID})
	c.result.Routes = append(c.result.Routes, r)
	return true
}

// absorbRoutesBySite 固定路由记录和顺序，只有每条航线完全相同才可保留旧工地回执。
func absorbRoutesBySite(routes []Route) map[int64][]Route {
	bySite := map[int64][]Route{}
	for _, r := range routes {
		bySite[r.FromPlanetID] = append(bySite[r.FromPlanetID], r)
		bySite[r.ToPlanetID] = append(bySite[r.ToPlanetID], r)
	}
	return bySite
}

// absorbMaterialClosed 用本工地重新平衡每一个实物流，制造配方用量与常规 evaluate 完全相同。
func absorbMaterialClosed(p PlanetPlan) bool {
	available, used := map[int]float64{}, map[int]float64{}
	for _, r := range p.Plan.Productions {
		for _, in := range r.Inputs {
			used[in.ItemID] += in.RatePerMinute
		}
		for _, out := range r.Outputs {
			available[out.ItemID] += out.RatePerMinute
		}
	}
	for _, port := range p.Ports {
		switch port.Kind {
		case "mining", "import", "external":
			available[port.ItemID] += port.RatePerMinute
		case "export", "external-export", "storage", "delivery", "power-fuel":
			used[port.ItemID] += port.RatePerMinute
		default:
			return false
		}
	}
	for item, v := range available {
		if !finite(v) || math.Abs(v-used[item]) > quant.FlowTolerance(v, used[item]) {
			return false
		}
	}
	for item, v := range used {
		if !finite(v) || math.Abs(v-available[item]) > quant.FlowTolerance(v, available[item]) {
			return false
		}
	}
	return true
}

// sameAbsorbPorts 在逐项结构相同但计算顺序不同的情况下复用原顺序，稳定未受影响工地的合同。
func sameAbsorbPorts(new, old []Port) bool {
	if len(new) != len(old) {
		return false
	}
	counts := make(map[Port]int, len(old))
	for _, p := range old {
		counts[p]++
	}
	for _, p := range new {
		if counts[p] == 0 {
			return false
		}
		counts[p]--
	}
	return true
}

// absorbPower 仅合并同型常额燃料电源或等风力设备。保留所有机组的燃料，不借用外部电力。
func absorbPower(a, b *PowerPlan) (*PowerPlan, bool) {
	if a == nil {
		return b, true
	}
	if b == nil || a.ExternalGridMW != 0 || b.ExternalGridMW != 0 ||
		a.FacilityID != b.FacilityID || a.FuelItemID != b.FuelItemID ||
		(a.FacilityID != 2203 && (a.FuelItemID == 0 || a.FacilityID != 2204 && a.FacilityID != 2210 && a.FacilityID != 2211)) ||
		len(a.Sources) > 1 || len(b.Sources) != len(a.Sources) {
		return nil, false
	}
	p := *b
	p.Count += a.Count
	p.PowerMW += a.PowerMW
	p.RequiredMW += a.RequiredMW
	p.FuelRatePerMinute += a.FuelRatePerMinute
	if len(a.Sources) == 1 {
		x, y := a.Sources[0], b.Sources[0]
		if x.FacilityID != y.FacilityID || x.FuelItemID != y.FuelItemID || x.Factor != y.Factor ||
			x.Mode != "" || y.Mode != "" || x.PeerPlanetID != 0 || y.PeerPlanetID != 0 || x.StoredMJ != 0 || y.StoredMJ != 0 || x.SpherePowerMW != 0 || y.SpherePowerMW != 0 {
			return nil, false
		}
		y.Count += x.Count
		y.PowerMW += x.PowerMW
		y.FuelRatePerMinute += x.FuelRatePerMinute
		p.Sources = []PowerSource{y}
	}
	return &p, true
}
