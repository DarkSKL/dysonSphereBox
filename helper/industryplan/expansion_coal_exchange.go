package industryplan

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/transport"
)

// nextRetainedCoalExchange 优先处理同一次联合退件中有最大几何余量的实测煤区，不让首个退件星遮住其它矿源。
func nextRetainedCoalExchange(req Request, prior Result, tried map[int64]bool, first int64, firstErr error, batch *siteFeedbackBatch) (int64, *SourcePlacementError) {
	belt, err := transport.BeltCapacityPerMinute(req.ConstructionBeltLevel)
	if err != nil || len(req.coalMiningUpper) == 0 {
		return 0, nil
	}
	var id int64
	var candidate *SourcePlacementError
	var slack float64
	consider := func(siteID int64, err error) {
		var source *SourcePlacementError
		if tried[siteID] || !errors.As(err, &source) || source.ItemID != coalItemID {
			return
		}
		for _, site := range prior.Planets {
			if site.PlanetID != siteID {
				continue
			}
			i := slices.IndexFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID })
			if i <= 0 {
				return
			}
			headroom := req.coalMiningUpper[siteID] - max(site.Mines[i].RatePerMinute, source.AvailableRatePerMinute)
			if headroom >= belt && headroom > slack {
				id, slack, candidate = siteID, headroom, source
			}
			return
		}
	}
	consider(first, firstErr)
	if batch != nil {
		for _, failure := range batch.others {
			consider(failure.planetID, failure.err)
		}
	}
	return id, candidate
}

// probeRetainedCoalExchange 比较一次实测的煤先采联合工地和一个已有同矿余量的承接点。
// 只更换当前已验星域的一段既有送料航线；完整候选仍须重算负荷、燃料、物流和实体。
func probeRetainedCoalExchange(ctx context.Context, req Request, profile transport.VesselProfile, world World, policy assignment, incumbent Result, planets map[int64]Planet, failedID int64, miss *SourcePlacementError) (assignment, bool) {
	if !incumbent.Verified || !policy.retainedWorksites || world.CheckSourceSites == nil || miss == nil || miss.ItemID != coalItemID || req.Mining.FacilityID != 2316 {
		return policy, false
	}
	belt, err := transport.BeltCapacityPerMinute(req.ConstructionBeltLevel)
	ceiling, known := req.coalMiningUpper[failedID]
	if err != nil || !known {
		return policy, false
	}
	at := slices.IndexFunc(incumbent.Planets, func(p PlanetPlan) bool { return p.PlanetID == failedID })
	if at < 0 {
		return policy, false
	}
	source := incumbent.Planets[at]
	coal := slices.IndexFunc(source.Mines, func(m Mine) bool { return m.ItemID == coalItemID })
	if coal <= 0 || ceiling-source.Mines[coal].RatePerMinute < belt {
		return policy, false
	}
	gain := min(3*belt, ceiling-source.Mines[coal].RatePerMinute)
	source.Mines, source.Ports = slices.Clone(source.Mines), slices.Clone(source.Ports)
	changed := source.Mines[coal]
	changed.RatePerMinute += gain
	copy(source.Mines[1:coal+1], source.Mines[:coal])
	source.Mines[0] = changed
	if !shiftExchangePort(&source, coalItemID, "mining", 0, gain) {
		return policy, false
	}
	var displaced *SourcePlacementError
	if err := world.CheckSourceSites(ctx, source); ctx.Err() != nil || !errors.As(err, &displaced) || displaced.ItemID == coalItemID {
		return policy, false
	}
	lost := slices.IndexFunc(source.Mines, func(m Mine) bool { return m.ItemID == displaced.ItemID && m.Kind == "solid" })
	if lost < 0 || displaced.AvailableRatePerMinute <= 0 {
		return policy, false
	}
	item := source.Mines[lost].ItemID
	replaced := source.Mines[lost].RatePerMinute - displaced.AvailableRatePerMinute
	if !significant(replaced) || replaced > belt {
		return policy, false
	}
	var route Route
	for _, r := range incumbent.Routes {
		if r.ItemID == item && r.FromPlanetID == failedID && r.RatePerMinute >= replaced && r.RatePerMinute > route.RatePerMinute {
			route = r
		}
	}
	if route.ToPlanetID == 0 || !shiftExchangePort(&source, item, "mining", 0, -replaced) ||
		!shiftExchangePort(&source, item, "export", route.ToPlanetID, -replaced) {
		return policy, false
	}
	source.Mines[lost].RatePerMinute -= replaced
	if world.CheckSourceSites(ctx, source) != nil {
		return policy, false
	}
	// 优先用前一档已证明超出原合同的同矿出带余量。排序使用真实星间航时，不重复见证或借用其他星的上界。
	bestSeconds := math.Inf(1)
	var donor PlanetPlan
	var donorIndex int
	for _, site := range incumbent.Planets {
		if site.PlanetID == failedID || site.PlanetID == route.ToPlanetID || !planets[site.PlanetID].Buildable {
			continue
		}
		j := slices.IndexFunc(site.Mines, func(m Mine) bool { return m.ItemID == item && m.Kind == "solid" })
		if j < 0 || incumbent.Actuals[site.PlanetID].ConnectedMining[item]+1e-6 < site.Mines[j].RatePerMinute+replaced {
			continue
		}
		if world.RemoteRules != nil {
			if _, banned := world.RemoteRules(site.PlanetID, route.ToPlanetID, int64(item)); banned {
				continue
			}
		}
		from, to := planets[site.PlanetID], planets[route.ToPlanetID]
		seconds, _, _, err := profile.VesselDispatch(distance(from, to), from.dispatchRadius(), to.dispatchRadius())
		if err == nil && seconds < bestSeconds {
			bestSeconds, donor, donorIndex = seconds, site, j
		}
	}
	if donor.PlanetID == 0 || ctx.Err() != nil {
		return policy, false
	}
	donor.Mines, donor.Ports = slices.Clone(donor.Mines), slices.Clone(donor.Ports)
	donor.Mines[donorIndex].RatePerMinute += replaced
	if !shiftExchangePort(&donor, item, "mining", 0, replaced) {
		return policy, false
	}
	if !shiftExchangePort(&donor, item, "export", route.ToPlanetID, replaced) {
		donor.Ports = append(donor.Ports, Port{ItemID: item, Kind: "export", PeerPlanetID: route.ToPlanetID, RatePerMinute: replaced})
	}
	if err := world.CheckSourceSites(ctx, donor); err != nil || ctx.Err() != nil {
		return policy, false
	}
	result := policy
	result.sourceLimits = maps.Clone(policy.sourceLimits)
	if result.sourceLimits == nil {
		result.sourceLimits = map[resourceSite]float64{}
	}
	result.surveyedMining = maps.Clone(policy.surveyedMining)
	if result.surveyedMining == nil {
		result.surveyedMining = map[int]map[int64]float64{}
	}
	result.excludedSources = maps.Clone(policy.excludedSources)
	for _, mineral := range []int{coalItemID, item} {
		rates := maps.Clone(result.surveyedMining[mineral])
		if rates == nil {
			rates = map[int64]float64{}
		}
		for _, site := range []PlanetPlan{source, donor} {
			for _, m := range site.Mines {
				if m.ItemID == mineral && (site.PlanetID == source.PlanetID || mineral == item) {
					result.sourceLimits[resourceSite{site.PlanetID, mineral}] = m.RatePerMinute
					delete(result.excludedSources, resourceSite{site.PlanetID, mineral})
					rates[site.PlanetID] = m.RatePerMinute
				}
			}
		}
		result.surveyedMining[mineral] = rates
	}
	result.coalFirstSites = maps.Clone(policy.coalFirstSites)
	if result.coalFirstSites == nil {
		result.coalFirstSites = map[int64]bool{}
	}
	result.coalFirstSites[failedID] = true
	result.preferredMiningRoutes = maps.Clone(policy.preferredMiningRoutes)
	if result.preferredMiningRoutes == nil {
		result.preferredMiningRoutes = map[int][]Route{}
	}
	// 先保留原接收工地，仅提示同量换供方。普通分工从真实航时重建船队与电力。
	routes := slices.Clone(result.preferredMiningRoutes[item])
	for i, r := range routes {
		if r.FromPlanetID == failedID && r.ToPlanetID == route.ToPlanetID {
			routes[i].RatePerMinute = min(r.RatePerMinute, route.RatePerMinute-replaced)
		}
	}
	result.preferredMiningRoutes[item] = append(routes, Route{FromPlanetID: donor.PlanetID, ToPlanetID: route.ToPlanetID, ItemID: item, RatePerMinute: replaced})
	return result, true
}

// shiftExchangePort 在试摆私有切片中调整实际矿口或已存在的航线，不能借不存在的料口搬运。
func shiftExchangePort(site *PlanetPlan, item int, kind string, peer int64, delta float64) bool {
	for i, p := range site.Ports {
		if p.ItemID == item && p.Kind == kind && p.PeerPlanetID == peer && p.RatePerMinute+delta >= 0 {
			site.Ports[i].RatePerMinute += delta
			return true
		}
	}
	return false
}
