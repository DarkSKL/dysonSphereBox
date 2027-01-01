package industryplan

import (
	"maps"
	"slices"
	"sort"
)

// preferConsolidationMiningRoutes 用剩余工地已接出的余量替换撤站的旧矿运，优先追加到相同目的地的原供货航线。
// 使用：固定产量的撤站试排；边界：只补排序提示，不能承诺旧带或船数能在新合同继续使用。
func preferConsolidationMiningRoutes(policy *assignment, world World, book Result, pool sourceConsolidationPool, removed map[int64]bool) {
	if len(removed) == 0 {
		return
	}
	bodies := make(map[int64]Planet, len(world.Planets))
	for _, body := range world.Planets {
		if body.Buildable && !removed[body.ID] {
			bodies[body.ID] = body
		}
	}
	routes := miningRoutesAfterSourceSurvey(book)
	if len(routes) == 0 {
		return
	}
	type lane struct{ from, to int64 }
	for _, item := range slices.Sorted(maps.Keys(routes)) {
		old := routes[item]
		var lost []Route
		running := map[lane]bool{}
		for _, r := range old {
			if removed[r.ToPlanetID] {
				continue
			}
			if removed[r.FromPlanetID] {
				if _, ok := bodies[r.ToPlanetID]; ok {
					lost = append(lost, r)
				}
			} else {
				running[lane{r.FromPlanetID, r.ToPlanetID}] = true
			}
		}
		if len(lost) == 0 {
			continue
		}
		slack := map[int64]float64{}
		for id, caps := range pool.connected {
			if _, ok := bodies[id]; ok && pool.remaining[id] && significant(caps[item]-pool.withdraw[id][item]) {
				slack[id] = caps[item] - pool.withdraw[id][item]
			}
		}
		sort.SliceStable(lost, func(i, j int) bool {
			a, b := lost[i], lost[j]
			if a.RatePerMinute != b.RatePerMinute {
				return a.RatePerMinute > b.RatePerMinute
			}
			if a.ToPlanetID != b.ToPlanetID {
				return a.ToPlanetID < b.ToPlanetID
			}
			return a.FromPlanetID < b.FromPlanetID
		})
		for _, route := range lost {
			var donors []int64
			for id, available := range slack {
				if !significant(available) {
					continue
				}
				if world.RemoteRules != nil && id != route.ToPlanetID {
					if _, banned := world.RemoteRules(id, route.ToPlanetID, int64(item)); banned {
						continue
					}
				}
				donors = append(donors, id)
			}
			sort.Slice(donors, func(i, j int) bool {
				x, y := donors[i], donors[j]
				if (x == route.ToPlanetID) != (y == route.ToPlanetID) {
					return x == route.ToPlanetID
				}
				oldX, oldY := running[lane{x, route.ToPlanetID}], running[lane{y, route.ToPlanetID}]
				if oldX != oldY {
					return oldX
				}
				dx, dy := distance(bodies[x], bodies[route.ToPlanetID]), distance(bodies[y], bodies[route.ToPlanetID])
				if dx != dy {
					return dx < dy
				}
				return x < y
			})
			left := route.RatePerMinute
			for _, id := range donors {
				if !significant(left) {
					break
				}
				rate := min(slack[id], left)
				left, slack[id] = left-rate, slack[id]-rate
				if policy.surveyedMining == nil {
					policy.surveyedMining = map[int]map[int64]float64{}
				}
				if policy.surveyedMining[item] == nil {
					policy.surveyedMining[item] = map[int64]float64{}
				}
				policy.surveyedMining[item][id] = max(policy.surveyedMining[item][id], pool.connected[id][item])
				if policy.preferredMiningRoutes == nil {
					policy.preferredMiningRoutes = map[int][]Route{}
				}
				// 保留旧有效航线在前。新建议仍经 useResource 核对船队、容量、供需并扣减余量。
				policy.preferredMiningRoutes[item] = append(policy.preferredMiningRoutes[item], Route{FromPlanetID: id, ToPlanetID: route.ToPlanetID, ItemID: item, RatePerMinute: rate})
			}
		}
	}
}
