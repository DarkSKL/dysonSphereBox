package industryplan

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// dryFactoryMode 区分保留旱星既有制造、分担过载工地和为戴森球接收器留地的选址要求。
type dryFactoryMode uint8

const (
	keepDryFactories       dryFactoryMode = iota // 常规分工只迁湿地上的工序。
	balanceDryFactories                          // 大型施工在同系旱星之间分摊超出平均规模的工地。
	avoidReceiverSites                           // 光子自供同时保留接收器用地，允许邻系承接。
	balanceNearbyFactories                       // 同系分摊后仍然拥挤时，由最近的空旱星承接。
)

// dryFactoryTargetUnits 以十六个标准制造块估计每处工地的初次派单规模。它只用于选址，不限制最终可建台数。
const dryFactoryTargetUnits = 16 * 32

// drySeedSupply 为分摊过载工厂选择已有的采集回执。首批仍缺矿时可以先移动制造，只优先已实接的矿区。
// 待全部矿区通过后仍有一次完整分工机会，射线接收器方案继续要求全批预检。
func drySeedSupply(book Result, surveyErr error, allowPartial bool) (map[int]map[int64]float64, bool) {
	if surveyErr == nil {
		return surveyedMineRates(book), true
	}
	var batch *siteFeedbackBatch
	var source *SourcePlacementError
	if allowPartial && errors.As(surveyErr, &batch) && errors.As(batch.first, &source) && len(batch.surveyedMining) > 0 {
		return batch.surveyedMining, true
	}
	return nil, false
}

// dryConstructionSeed 先复用实查分工中的旱星，再在已经建设的恒星系内按距离补足少数承接星。
func dryConstructionSeed(ctx context.Context, seed evaluated, base Result, planets map[int64]Planet, buildable []int64, world World, req Request) (assignment, int, bool) {
	return dryFactorySeed(ctx, seed, base, planets, buildable, world, req, keepDryFactories)
}

// dryFactorySeed 复用经过矿源勘查的制造分工；自供分支额外保留接收器星的原版施工空间。
func dryFactorySeed(ctx context.Context, seed evaluated, base Result, planets map[int64]Planet, buildable []int64, world World, req Request, mode dryFactoryMode) (assignment, int, bool) {
	sphere := mode == avoidReceiverSites
	balance := mode != keepDryFactories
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
	if balance {
		needed = max(needed, (base.Plan.MachineCount+dryFactoryTargetUnits-1)/dryFactoryTargetUnits)
		maxNew = max(maxNew, needed-len(hosts))
		if mode != balanceNearbyFactories {
			maxNew = min(16, maxNew)
		}
	}
	type hostCandidate struct {
		id       int64
		distance float64
	}
	var nearby []hostCandidate
	if len(hosts) < needed {
		for _, id := range buildable {
			p := planets[id]
			if present[id] || !p.Buildable || !p.DrySurface || p.HasFactory || seed.policy.fullFactories[id] || !sphere && mode != balanceNearbyFactories && len(anchors[p.StarID]) == 0 {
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
			if mode == balanceNearbyFactories && math.IsInf(nearest, 1) {
				continue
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
	policy, ok := migrateWetFactoryGroups(ctx, seed, base, planets, world, req, hosts, balance)
	if ok {
		policy.dryFactoryHosts = make([]int64, 0, len(hosts))
		for _, site := range hosts {
			policy.dryFactoryHosts = append(policy.dryFactoryHosts, site.PlanetID)
		}
	}
	return policy, added, ok
}

// nearbyFactoryAlternative 以已勘查工地为起点，为仍拥挤的同系分工就近补充承接星。只有报价保住交付、供给且降低单星峰值时才交回试摆。
func nearbyFactoryAlternative(ctx context.Context, original, local evaluated, planets map[int64]Planet, buildable []int64, world World, req Request, surveyed bool, price func(assignment) Result) (evaluated, bool) {
	if peakFactoryUnits(local.result) <= 2*dryFactoryTargetUnits {
		return evaluated{}, false
	}
	wide, added, ok := dryFactorySeed(ctx, original, original.result, planets, buildable, world, req, balanceNearbyFactories)
	if !ok || len(wide.dryFactoryHosts) <= len(local.policy.dryFactoryHosts) {
		return evaluated{}, false
	}
	wide.surveyedMining, wide.preferredMiningRoutes = local.policy.surveyedMining, local.policy.preferredMiningRoutes
	book := price(wide)
	if peakFactoryUnits(book) >= peakFactoryUnits(local.result) || !acceptableBalancedConstruction(original.result, book, added, wide.dryFactoryHosts, surveyed) {
		return evaluated{}, false
	}
	return evaluated{result: book, policy: wide}, true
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

// acceptableBalancedConstruction 验证分担大工地的实算结果。新增旱星承接制造，采集星供应改线后的燃料和原料。
// 原分工通过矿区预检后可为同一份集中仓储合同另设仓星；新工地仍须核对供电、运力和实际塔位。
func acceptableBalancedConstruction(before, after Result, addedHosts int, hosts []int64, sourcesSurveyed bool) bool {
	if peakFactoryUnits(after) >= peakFactoryUnits(before) {
		return false
	}
	known := make(map[int64]bool, len(before.Planets)+len(hosts))
	for _, p := range before.Planets {
		known[p.PlanetID] = true
	}
	for _, id := range hosts {
		known[id] = true
	}
	for _, p := range after.Planets {
		if known[p.PlanetID] {
			continue
		}
		if len(p.Plan.Productions) != 0 {
			return false
		}
		if len(p.Mines) == 0 {
			if !sourcesSurveyed || p.PlanetID != after.autoWarehouseID || !p.PackStorage ||
				!slices.ContainsFunc(p.Ports, func(port Port) bool {
					return port.Kind == "storage" && port.StorageItems > 0 && port.RatePerMinute > 0
				}) {
				return false
			}
		}
		addedHosts++
	}
	return acceptableDryConstruction(before, after, addedHosts)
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
