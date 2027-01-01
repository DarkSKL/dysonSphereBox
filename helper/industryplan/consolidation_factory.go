package industryplan

import (
	"context"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/quant"
)

// factoryConsolidationCandidates 按撤站所需的工序量和资源量排序，包含可以先检验供给的混合工地。
// 候选只来自本次已建工地，不把轻量估算当作物理上限。
func factoryConsolidationCandidates(req Request, world World, book Result, drops []int64) []int64 {
	p := newSourceConsolidationPool(req, world, book)
	protected := consolidationProtectedSites(req, book)
	chosen := make(map[int64]bool, len(drops))
	for _, id := range drops {
		chosen[id] = true
	}
	type candidate struct {
		id           int64
		machines     int
		mining       float64
		mineMachines int
	}
	var options []candidate
	for _, site := range book.Planets {
		id := site.PlanetID
		if chosen[id] || protected[id] || !factoryConsolidationSite(site) ||
			!slices.ContainsFunc(world.Planets, func(body Planet) bool { return body.ID == id && body.Buildable }) ||
			!consolidationMiningFits(p, append(slices.Clone(drops), id)) {
			continue
		}
		var mining float64
		var mineMachines int
		for _, mine := range site.Mines {
			mining += mine.RatePerMinute
			mineMachines += mine.Count
		}
		options = append(options, candidate{id, site.Plan.MachineCount, mining, mineMachines})
	}
	sort.Slice(options, func(i, j int) bool {
		a, b := options[i], options[j]
		if x, y := a.machines+8*a.mineMachines, b.machines+8*b.mineMachines; x != y {
			return x < y
		}
		if a.mining != b.mining {
			return a.mining < b.mining
		}
		return a.id < b.id
	})
	out := make([]int64, 0, len(options))
	for _, c := range options {
		out = append(out, c.id)
	}
	return out
}

// consolidationMiningFits 粗算撤站集合全部移除后，剩余工地理论可采量是否还有机会覆盖同一需求。
func consolidationMiningFits(p sourceConsolidationPool, drops []int64) bool {
	left := len(p.remaining)
	if left < 2 {
		return false
	}
	removed := map[int64]bool{}
	for _, id := range drops {
		if !p.remaining[id] || removed[id] {
			return false
		}
		removed[id] = true
		left--
	}
	if left < 1 {
		return false
	}
	demand, capacity := map[int]float64{}, map[int]float64{}
	for id, rates := range p.withdraw {
		for item, rate := range rates {
			demand[item] += rate
		}
		if !removed[id] {
			for item, rate := range p.potential[id] {
				capacity[item] += rate
			}
		}
	}
	for item, rate := range demand {
		if capacity[item]+quant.FlowTolerance(capacity[item], rate) < rate {
			return false
		}
	}
	return true
}

func factoryConsolidationSite(site PlanetPlan) bool {
	if site.Photons != nil || len(site.BlockIDs) != len(site.Plan.Productions) || len(site.BlockIDs) == 0 {
		return false
	}
	if site.Power != nil && site.Power.ExternalGridMW > 0 {
		return false
	}
	for _, port := range site.Ports {
		if port.StorageItems > 0 {
			return false
		}
		switch port.Kind {
		case "import", "export", "mining", "power-fuel", "external", "external-export", "surplus-removal":
		default:
			return false
		}
	}
	return true
}

type consolidationFactoryHost struct {
	body       Planet
	balance    map[int]float64
	load, land float64
	knownLand  bool
}

type consolidationFactoryMove struct {
	from int64
	id   string
	row  quant.Production
}

// factoryConsolidationPolicy 克隆同订单基准并仅迁出撤站的真实制造块。
// 调用方须缩小施工域使撤站不能重入，且用同一请求重验矿口、物流、船电和完整生产。
func factoryConsolidationPolicy(ctx context.Context, req Request, world World, book Result, drops []int64) (assignment, bool) {
	pool := newSourceConsolidationPool(req, world, book)
	if len(drops) == 0 || ctx.Err() != nil || !consolidationMiningFits(pool, drops) {
		return assignment{}, false
	}
	protected := consolidationProtectedSites(req, book)
	removed := make(map[int64]bool, len(drops))
	for _, id := range drops {
		if protected[id] {
			return assignment{}, false
		}
		removed[id] = true
	}
	bodies := make(map[int64]Planet, len(world.Planets))
	for _, body := range world.Planets {
		if body.Buildable {
			bodies[body.ID] = body
		}
	}
	var hosts []consolidationFactoryHost
	var moves []consolidationFactoryMove
	owners := map[string]int64{}
	replaced := map[int]bool{}
	for _, site := range book.Planets {
		id := site.PlanetID
		if len(site.BlockIDs) != len(site.Plan.Productions) {
			return assignment{}, false
		}
		for i, block := range site.BlockIDs {
			if block == "" || owners[block] != 0 {
				return assignment{}, false
			}
			owners[block] = id
			if removed[id] {
				moves = append(moves, consolidationFactoryMove{id, block, site.Plan.Productions[i]})
			}
		}
		if removed[id] {
			if !pool.eligible[id] && !factoryConsolidationSite(site) {
				return assignment{}, false
			}
			for _, mine := range site.Mines {
				if significant(mine.RatePerMinute) {
					replaced[mine.ItemID] = true
				}
			}
		} else if body, ok := bodies[id]; ok {
			// 已有制造、矿区和塔位均占地。资源丰富或干燥不等同于当前能找到完整空位。
			load := float64(max(site.Plan.MachineCount, len(site.BlockIDs)) + len(site.Mines)*4 + site.StationCount*2)
			land := 0.5
			if body.DrySurface {
				land = 0.85
			}
			known := false
			if seed := book.expansionSeed; seed != nil {
				if f := seed.factoryLand[id]; finite(f) && f > 0 && f <= 1 {
					land, known = f, true
				}
			}
			hosts = append(hosts, consolidationFactoryHost{body: body, balance: factoryHostBalance(site), load: load, land: land, knownLand: known})
		} else {
			return assignment{}, false
		}
	}
	if len(hosts) == 0 {
		return assignment{}, false
	}
	policy := expansionAssignment(book, book.Plan)
	policy.moves = owners
	// 选域本身就是硬边界，不让旧旱星限表忽略对同域在用接手星的显式改派。
	policy.dryFactoryHosts = nil
	policy.initialFuel = slices.Clone(book.EnergyNeeds)
	for k := range policy.sourceLimits {
		if removed[k.planetID] || replaced[k.itemID] {
			delete(policy.sourceLimits, k)
		}
	}
	for _, sources := range policy.surveyedMining {
		for id := range sources {
			if removed[id] {
				delete(sources, id)
			}
		}
	}
	for item := range policy.preferredMiningRoutes {
		policy.preferredMiningRoutes[item] = slices.DeleteFunc(policy.preferredMiningRoutes[item], func(r Route) bool { return removed[r.FromPlanetID] || removed[r.ToPlanetID] })
	}
	for _, id := range drops {
		delete(policy.previousBlocks, id)
		delete(policy.miningWitnesses, id)
		delete(policy.preferredAutoPower, id)
		delete(policy.powerMultipliers, id)
		delete(policy.coalFirstSites, id)
	}
	sort.SliceStable(moves, func(i, j int) bool {
		a, b := moves[i], moves[j]
		if a.row.MachineCount != b.row.MachineCount {
			return a.row.MachineCount > b.row.MachineCount
		}
		if a.from != b.from {
			return a.from < b.from
		}
		return a.id < b.id
	})
	preferConsolidationMiningRoutes(&policy, world, book, pool, removed)
	landSamples := 0
	for _, move := range moves {
		if ctx.Err() != nil {
			return assignment{}, false
		}
		load := float64(max(1, move.row.MachineCount))
		from := bodies[move.from]
		sort.SliceStable(hosts, func(i, j int) bool { return preferConsolidationFactoryHost(hosts[i], hosts[j], from, move.row, load) })
		// 先在最有希望的已建承接星实查地表；未查与查不到都不能宣称无解。
		if world.FactoryLandShare != nil && landSamples < 12 {
			for i := range hosts[:min(4, len(hosts))] {
				host := &hosts[i]
				if host.knownLand || landSamples >= 12 {
					continue
				}
				landSamples++
				if v, ok := world.FactoryLandShare(ctx, host.body.ID); ok && finite(v) && v >= 0 && v <= 1 {
					host.land = v
				}
				host.knownLand = true
			}
			if ctx.Err() != nil {
				return assignment{}, false
			}
			sort.SliceStable(hosts, func(i, j int) bool { return preferConsolidationFactoryHost(hosts[i], hosts[j], from, move.row, load) })
		}
		host := &hosts[0]
		policy.moves[move.id] = host.body.ID
		policy.previousBlocks[host.body.ID] = append(policy.previousBlocks[host.body.ID], move.id)
		host.load += load
		changeFactoryBalance(host.balance, move.row)
	}
	return policy, true
}

func preferConsolidationFactoryHost(a, b consolidationFactoryHost, from Planet, row quant.Production, load float64) bool {
	space := func(h consolidationFactoryHost) float64 { return (h.load + load) / max(.05, h.land) }
	x, y := space(a), space(b)
	// 明显更拥挤的星不因少一条航线先选，接近的两个工区则由可就地消纳的进出料决定。
	if math.Floor(x/32) != math.Floor(y/32) {
		return x < y
	}
	fa, fb := localFactoryFlow(a.balance, row), localFactoryFlow(b.balance, row)
	if fa != fb {
		return fa > fb
	}
	if x != y {
		return x < y
	}
	return preferFactoryHost(from, a.body, b.body, nil)
}
