package industryplan

import (
	"context"
	"maps"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// resolveCandidateResources 先扣除有实数的供给，再精算可能填补缺口的行星。
// 每次规划只计算预算内的新地形，并在已知能力充足后停止。显式中心享有本地取材优先权。
func resolveCandidateResources(ctx context.Context, req Request, world World, base quant.Result, planets map[int64]Planet, ids []int64, limit int, progress func(Progress), policies ...assignment) (int, bool, error) {
	inspected, _, exhausted, err := resolveCandidateResourcesWithSelection(ctx, req, world, base, planets, ids, limit, progress, policies...)
	return inspected, exhausted, err
}

// resolveCandidateResourcesWithSelection 区分实际精算次数与本轮新增星数，后者包含同一快照的缓存命中。
func resolveCandidateResourcesWithSelection(ctx context.Context, req Request, world World, base quant.Result, planets map[int64]Planet, ids []int64, limit int, progress func(Progress), policies ...assignment) (inspected, selected int, budgetReached bool, err error) {
	if world.ResolveResources == nil || !enabled(req.EnableMining, true) {
		return 0, 0, false, nil
	}
	gaps := map[int]float64{}
	explicit := map[int]bool{}
	for _, item := range base.ExternalInputItemIDs {
		explicit[item] = true
	}
	for _, raw := range base.RawInputs {
		if !explicit[raw.ItemID] {
			gaps[raw.ItemID] += raw.RatePerMinute
		}
	}
	if req.Energy.Default.Mode == "" && req.EnablePower && req.EnableFuel && base.PowerMW > 0 {
		gaps[coalItemID] += 60 * math.Ceil(base.PowerMW/2.16)
	}
	if len(gaps) == 0 {
		return 0, 0, false, nil
	}
	demand := make(map[int]bool, len(gaps))
	for item := range gaps {
		demand[item] = true
	}
	var policy assignment
	if len(policies) > 0 {
		policy = policies[0]
	}
	credit := func(id int64, resources []Resource) {
		for _, res := range resources {
			if gap := gaps[res.ItemID]; gap > 0 {
				key := resourceSite{id, res.ItemID}
				if policy.excludedSources[key] {
					continue
				}
				rate, _, _ := siteResourceCapacity(req, id, res, gap)
				if upper, ok := policy.sourceLimits[key]; ok {
					rate = min(rate, upper)
				}
				gaps[res.ItemID] = math.Max(0, gap-rate)
			}
		}
	}
	type candidate struct {
		id             int64
		matches        int
		distance       float64
		unknownGeology bool
	}
	var candidates []candidate
	for _, id := range ids {
		p := planets[id]
		if p.ResourcesKnown || p.resourcesChecked {
			credit(p.ID, p.Resources)
			continue
		}
		if !p.Buildable {
			continue
		}
		score := 0
		for _, res := range p.Resources {
			if demand[res.ItemID] {
				score++
			}
		}
		unknownGeology := !hasGeologyHints(p.Resources)
		if score == 0 && !unknownGeology {
			continue
		}
		c := candidate{id: id, matches: score, unknownGeology: unknownGeology}
		if center, ok := planets[req.CenterPlanetID]; ok {
			c.distance = distance(center, p)
		}
		candidates = append(candidates, c)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if (a.id == req.CenterPlanetID) != (b.id == req.CenterPlanetID) {
			return a.id == req.CenterPlanetID
		}
		if a.matches != b.matches {
			return a.matches > b.matches
		}
		if a.distance != b.distance {
			return a.distance < b.distance
		}
		return a.id < b.id
	})
	for _, candidate := range candidates {
		if err := search.Checkpoint(ctx); err != nil {
			return inspected, selected, false, err
		}
		p := planets[candidate.id]
		needed := false
		for _, r := range p.Resources {
			if significant(gaps[r.ItemID]) {
				needed = true
				break
			}
		}
		if !needed && candidate.unknownGeology {
			for _, gap := range gaps {
				if significant(gap) {
					needed = true
					break
				}
			}
		}
		if !needed && candidate.id != req.CenterPlanetID {
			continue
		}
		if selected >= limit {
			return inspected, selected, true, nil
		}
		var resources []Resource
		var known, cached bool
		if world.CachedResources != nil {
			resources, known, cached = world.CachedResources(p.ID)
		}
		if !cached {
			var err error
			resources, known, err = world.ResolveResources(ctx, p.ID)
			if err != nil {
				return inspected, selected, false, err
			}
			inspected++
			progress(Progress{Phase: "resources", Completed: inspected, Total: min(limit, len(candidates)), PlanetID: p.ID})
		}
		p.Resources, p.ResourcesKnown, p.resourcesChecked = resources, known, true
		planets[p.ID] = p
		selected++ // 预算按当轮选择计数，命中缓存不能多选候选。
		credit(p.ID, resources)
	}
	return inspected, selected, false, nil
}

// hasGeologyHints 职责：区分矿种提示与地表液体；使用：勘察筛选和缺口诊断；边界：提示只说明候选矿种，不保证已知可采量。
func hasGeologyHints(resources []Resource) bool {
	return slices.ContainsFunc(resources, func(res Resource) bool { return res.Kind == "solid" || res.Kind == "oil" })
}

// allowSharedMining 在所有相关星球都已勘测且独占矿点仍不足时，允许本次规划尝试真实共享落位。
func allowSharedMining(req Request, base quant.Result, planets map[int64]Planet, ids []int64, validate Validator) Request {
	if validate == nil || req.Mining.FacilityID != 2301 || !enabled(req.EnableMining, true) {
		return req
	}
	ordinary := req
	ordinary.retainedMiningCapacity = nil
	gaps := miningSupplyGaps(ordinary, base, planets, ids)
	if len(gaps) == 0 {
		return req
	}
	shared := make(map[int]bool, len(req.sharedMiningItems)+len(gaps))
	maps.Copy(shared, req.sharedMiningItems)
	for _, gap := range gaps {
		if gap.PendingPlanets == 0 && gap.UnknownPlanets == 0 {
			shared[gap.ItemID] = true
		}
	}
	req.sharedMiningItems = shared
	return req
}

// miningSupplyGaps 在星球分工前核对可采原料的全星区速率。只拦截即使汇总已知矿源仍有缺口的物品，
// 玩家外供与巨星供给沿用各自的规则；未精算星球与精算后资料不全的星球分别列出。
func miningSupplyGaps(req Request, base quant.Result, planets map[int64]Planet, ids []int64) []ResourceGap {
	var gaps []ResourceGap
	dataset, _ := quant.LoadVanillaDataset(base.Dataset)
	for _, raw := range base.RawInputs {
		if slices.Contains(base.ExternalInputItemIDs, raw.ItemID) {
			continue
		}
		gap := ResourceGap{ItemID: raw.ItemID, RequiredPerMinute: raw.RatePerMinute}
		ground, otherSource := false, false
		var remaining float64
		stockKnown, hasBuildable := true, false
		for _, id := range ids {
			p := planets[id]
			hasBuildable = hasBuildable || p.Buildable
			// 仅有地表液体不代表矿种范围完整。准确的主题候选、存档或精算矿种才可用于排除其它可能来源。
			unknown := p.Buildable && !p.ResourcesKnown && !hasGeologyHints(p.Resources)
			for _, res := range p.Resources {
				if res.ItemID != raw.ItemID {
					continue
				}
				if !p.Buildable || (res.Kind != "solid" && res.Kind != "oil" && res.Kind != "liquid") {
					otherSource = true
					continue
				}
				ground = true
				if res.Kind == "solid" && res.RemainingItems != nil {
					remaining += *res.RemainingItems
				} else {
					stockKnown = false
				}
				rate, unit, _ := siteResourceCapacity(req, id, res, raw.RatePerMinute)
				gap.AvailablePerMinute += rate
				exhaustedOil := res.Kind == "oil" && res.Count > 0 && res.Count == float64(len(res.OilWellRatesPerMinute)) &&
					!slices.ContainsFunc(res.OilWellRatesPerMinute, func(rate float64) bool { return rate != 0 })
				unknown = unknown || !p.ResourcesKnown || unit <= 0 && res.Count > 0 && !exhaustedOil && (res.RemainingItems == nil || *res.RemainingItems > 0)
			}
			if unknown {
				if p.resourcesChecked || p.ResourcesKnown {
					gap.UnknownPlanets++
				} else {
					gap.PendingPlanets++
				}
			}
		}
		if ground && stockKnown {
			gap.KnownRemainingItems = &remaining
		}
		// 即使一处这种矿都没找到，也应如实给出零上限；未勘明的星球仍由上面的两项计数标记。
		canGather := ground || hasBuildable && dataset != nil && dataset.HasGroundSource(raw.ItemID)
		gap.ShortfallPerMinute = gap.RequiredPerMinute - gap.AvailablePerMinute
		if canGather && !otherSource && gap.ShortfallPerMinute > quant.FlowTolerance(gap.RequiredPerMinute, gap.AvailablePerMinute) {
			gaps = append(gaps, gap)
		}
	}
	return gaps
}
