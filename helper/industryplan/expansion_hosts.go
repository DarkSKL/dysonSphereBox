package industryplan

import (
	"maps"
	"slices"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

// distributeExpansionBlocks 在获选旱星之间只分担新增块，优先让旧工区留在原落点。已有工地的用地和当前块跨度均按本档设备计算。
func distributeExpansionBlocks(policy assignment, previous Result, target quant.Result, req Request, planets map[int64]Planet) (assignment, bool) {
	var hosts []int64
	locations := make(map[string]int64)
	for _, site := range previous.Planets {
		for _, id := range site.BlockIDs {
			locations[id] = site.PlanetID
		}
		if len(site.BlockIDs) > 0 && planets[site.PlanetID].DrySurface && !policy.fullFactories[site.PlanetID] &&
			(len(policy.dryFactoryHosts) == 0 || slices.Contains(policy.dryFactoryHosts, site.PlanetID)) {
			hosts = append(hosts, site.PlanetID)
		}
	}
	if len(hosts) < 2 {
		return policy, false
	}
	slices.Sort(hosts)
	data, err := quant.LoadDataset(target.Dataset)
	if err != nil {
		return policy, false
	}
	spans := buildcore.EstimateFactoryGroundSpans(data, target.Productions, req.ConstructionBeltLevel, req.ConstructionInserterLevel)
	ids := productionBlockIDs(target.Productions)
	load := make(map[int64]float64)
	for i, id := range ids {
		if host := locations[id]; host != 0 {
			load[host] += spans[i]
		}
	}
	moves := maps.Clone(policy.moves)
	changed := false
	for i, id := range ids {
		if locations[id] != 0 {
			continue
		}
		var chosen int64
		var least float64
		for _, host := range hosts {
			land := policy.factoryLand[host]
			if land <= 0 {
				land = 1
			}
			usage := (load[host] + spans[i]) / land
			if chosen == 0 || usage < least || usage == least && host == moves[id] {
				chosen, least = host, usage
			}
		}
		changed = changed || moves[id] != chosen
		moves[id] = chosen
		load[chosen] += spans[i]
	}
	policy.moves = moves
	return policy, changed
}
