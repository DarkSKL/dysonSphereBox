package industryplan

import (
	"maps"

	"DysonSphereBox/helper/quant"
)

// connectedSourceConsolidationPolicy 为只搬矿运的撤站构造最小扰动试排。
// 全域旧采量（含零位）作为本候选配额，只有接手旧航线的实带余量可增。
// 边界：不是资源上限证明，也不手改船电。完整合同仍由候选分配器重算和施工核验；失败时调用方须保留普通试排。
func connectedSourceConsolidationPolicy(req Request, world World, book Result, drops []int64, base assignment) (assignment, bool) {
	if len(drops) == 0 || !book.Verified {
		return base, false
	}
	pool := newSourceConsolidationPool(req, world, book)
	dropped := make(map[int64]bool, len(drops))
	required, produce := map[int]float64{}, map[int]bool{}
	for _, id := range drops {
		if dropped[id] || !pool.eligible[id] {
			return base, false
		}
		dropped[id] = true
		for item, rate := range pool.withdraw[id] {
			required[item] += rate
		}
	}
	for _, site := range book.Planets {
		for item := range pool.withdraw[site.PlanetID] {
			produce[item] = true
		}
	}
	hints := assignment{}
	preferConsolidationMiningRoutes(&hints, world, book, pool, dropped)
	reserved := map[resourceSite]float64{}
	assigned := map[int]float64{}
	for item, routes := range hints.preferredMiningRoutes {
		for _, r := range routes {
			reserved[resourceSite{planetID: r.FromPlanetID, itemID: item}] += r.RatePerMinute
			assigned[item] += r.RatePerMinute
		}
	}
	for item, rate := range required {
		if assigned[item]+quant.FlowTolerance(assigned[item], rate) < rate {
			return base, false
		}
	}
	next := base
	next.sourceLimits = maps.Clone(base.sourceLimits)
	if next.sourceLimits == nil {
		next.sourceLimits = map[resourceSite]float64{}
	}
	next.surveyedMining = make(map[int]map[int64]float64, len(produce))
	for item := range produce {
		next.surveyedMining[item] = map[int64]float64{}
		for id := range pool.remaining {
			if dropped[id] {
				continue
			}
			key := resourceSite{planetID: id, itemID: item}
			v := pool.withdraw[id][item] + reserved[key]
			next.surveyedMining[item][id] = v
			next.sourceLimits[key] = v
		}
	}
	return next, true
}
