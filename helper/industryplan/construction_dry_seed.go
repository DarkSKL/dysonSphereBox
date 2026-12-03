package industryplan

import (
	"cmp"
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// dryConstructionSeed 先复用实查分工中的旱星，再在已经建设的恒星系内按距离补足少数承接星。
func dryConstructionSeed(ctx context.Context, seed evaluated, base Result, planets map[int64]Planet, buildable []int64, world World, req Request) (assignment, int, bool) {
	return dryFactorySeed(ctx, seed, base, planets, buildable, world, req, false)
}

// dryFactorySeed 复用经过矿源勘查的制造分工；自供分支额外保留接收器星的原版施工空间。
func dryFactorySeed(ctx context.Context, seed evaluated, base Result, planets map[int64]Planet, buildable []int64, world World, req Request, sphere bool) (assignment, int, bool) {
	maxNew := 8
	if (!sphere && req.Preference != "construction") || !enabled(req.EnableLogistics, true) ||
		(req.CenterPlanetID != 0 && !req.autoExpansionCenter) || len(base.Planets) < 3 || world.FactoryLandShare == nil || peakFactoryUnits(base) <= 0 {
		return seed.policy, 0, false
	}
	present := make(map[int64]bool, len(seed.result.Planets))
	anchors := make(map[int64][]Planet)
	var hosts []PlanetPlan
	for _, site := range seed.result.Planets {
		p := planets[site.PlanetID]
		present[p.ID] = true
		if p.Buildable && (len(site.Mines) > 0 || p.ID == seed.result.CenterPlanetID || slices.ContainsFunc(site.Ports, func(port Port) bool { return port.Kind == "delivery" })) {
			anchors[p.StarID] = append(anchors[p.StarID], p)
		}
		if !p.Buildable || !p.DrySurface || seed.policy.fullFactories[p.ID] || sphere && site.Photons != nil {
			continue
		}
		if p.HasFactory {
			land, known := world.FactoryLandShare(ctx, p.ID)
			if !known || land < .45 {
				continue
			}
		}
		hosts = append(hosts, site)
	}
	wetWork := map[int64]int{}
	for _, site := range base.Planets {
		p := planets[site.PlanetID]
		if !p.DrySurface {
			wetWork[p.StarID] += site.Plan.MachineCount
			if site.Plan.MachineCount > 0 && !slices.ContainsFunc(anchors[p.StarID], func(old Planet) bool { return old.ID == p.ID }) {
				anchors[p.StarID] = append(anchors[p.StarID], p)
			}
		}
		if p.Buildable && p.DrySurface && !present[p.ID] && !p.HasFactory && !seed.policy.fullFactories[p.ID] && (!sphere || site.Photons == nil) {
			hosts = append(hosts, site)
			present[p.ID] = true
		}
	}
	// 用已经算好的可用分配峰值来估计最低工地数，避免无限扩张到其它星系。
	needed := (base.Plan.MachineCount + peakFactoryUnits(base) - 1) / peakFactoryUnits(base)
	if sphere {
		// 大型自供订单有独立的接收星。每个制造工地先按十六个常规模块分担负荷。
		const targetUnits = 16 * 32
		needed = max(needed, (base.Plan.MachineCount+targetUnits-1)/targetUnits)
		maxNew = min(16, max(maxNew, needed-len(hosts)))
	}
	type hostCandidate struct {
		id       int64
		distance float64
	}
	var nearby []hostCandidate
	if len(hosts) < needed {
		for _, id := range buildable {
			p := planets[id]
			if present[id] || !p.Buildable || !p.DrySurface || p.HasFactory || seed.policy.fullFactories[id] || !sphere && len(anchors[p.StarID]) == 0 {
				continue
			}
			nearest := math.Inf(1)
			for _, anchor := range anchors[p.StarID] {
				nearest = min(nearest, distance(p, anchor))
			}
			if math.IsInf(nearest, 1) {
				// 同系工地不足时，优先尝试距已有采集或交付工区最近的空旱星。
				for _, group := range anchors {
					for _, anchor := range group {
						nearest = min(nearest, distance(p, anchor))
					}
				}
			}
			nearby = append(nearby, hostCandidate{id, nearest})
		}
		slices.SortFunc(nearby, func(a, b hostCandidate) int {
			if v := cmp.Compare(wetWork[planets[b.id].StarID], wetWork[planets[a.id].StarID]); v != 0 {
				return v
			}
			if v := cmp.Compare(a.distance, b.distance); v != 0 {
				return v
			}
			return cmp.Compare(a.id, b.id)
		})
	}
	added := 0
	for _, p := range nearby {
		if len(hosts) >= needed || added >= maxNew || ctx.Err() != nil {
			break
		}
		hosts = append(hosts, PlanetPlan{PlanetID: p.id})
		added++
	}
	if len(hosts) < 2 || ctx.Err() != nil {
		return seed.policy, 0, false
	}
	policy, ok := migrateWetFactoryGroups(ctx, seed, base, planets, world, req, hosts, sphere)
	if ok {
		for _, site := range hosts {
			policy.dryFactoryHosts = append(policy.dryFactoryHosts, site.PlanetID)
		}
	}
	return policy, added, ok
}

func acceptableDryConstruction(before, after Result, additions int) bool {
	if (after.Status != "ready" && after.Status != "conditional") || rank(after.Status) > rank(before.Status) ||
		len(after.Planets) == 0 || len(after.Planets) > len(before.Planets)+additions ||
		hasExtraUnfundedMining(before, after) ||
		!slices.EqualFunc(before.AchievedTargets, after.AchievedTargets, func(a, b quant.Target) bool {
			return a.ItemID == b.ItemID && math.Abs(a.RatePerMinute-b.RatePerMinute) < 1e-6
		}) {
		return false
	}
	return true
}

func hasExtraUnfundedMining(before, after Result) bool {
	unfunded := func(r Result) map[int]float64 {
		m := map[int]float64{}
		for _, x := range r.External {
			switch x.Kind {
			case "resource-data", "resource-shortfall", "fuel-input", "collector-disabled", "collector-placement":
				m[x.ItemID] += x.RatePerMinute
			}
		}
		return m
	}
	old := unfunded(before)
	for item, rate := range unfunded(after) {
		if rate > old[item]+quant.FlowTolerance(rate, old[item]) {
			return true
		}
	}
	return false
}
