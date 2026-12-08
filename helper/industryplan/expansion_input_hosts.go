package industryplan

import (
	"maps"
	"slices"
	"strings"

	"DysonSphereBox/helper/quant"
)

type expansionInputHost struct {
	id       int64
	used     map[int]float64
	exported map[int]float64
	spare    map[int]float64
	added    map[int]float64
	roomMW   float64
	addedMW  float64
}

// spreadExpansionInputBlocks 职责：给直接消耗紧张原料的增量块换到其它已选同配方工地；边界：原组不搬，分数只排候选，全线仍重算采集、物流和供电。
func spreadExpansionInputBlocks(policy assignment, previous Result, target quant.Result, planets map[int64]Planet) (assignment, bool) {
	if !previous.Verified {
		return policy, false
	}
	recipe := func(id string) string { return id[:strings.LastIndexByte(id, ':')] }
	priorBlocks := make(map[string]bool)
	recipeHosts := make(map[string][]*expansionInputHost)
	for _, site := range previous.Planets {
		for _, id := range site.BlockIDs {
			priorBlocks[id] = true
		}
		if !planets[site.PlanetID].Buildable || policy.fullFactories[site.PlanetID] {
			continue
		}
		actual, ok := previous.Actuals[site.PlanetID]
		if !ok || len(site.Plan.Productions) == 0 {
			continue
		}
		host := &expansionInputHost{id: site.PlanetID, used: map[int]float64{}, exported: map[int]float64{}, spare: maps.Clone(actual.ConnectedMining), added: map[int]float64{}}
		if actual.Power != nil {
			host.roomMW = max(0, actual.Power.PowerMW+actual.Power.ExternalGridMW-actual.Power.RequiredMW)
		}
		for _, mine := range site.Mines {
			if host.spare[mine.ItemID] > 0 {
				host.spare[mine.ItemID] = max(0, host.spare[mine.ItemID]-mine.RatePerMinute)
			}
		}
		for _, port := range actual.Ports {
			if port.Kind == "export" {
				host.exported[port.ItemID] += port.RatePerMinute
			}
		}
		localRecipes := map[string]bool{}
		blocks := productionBlockIDs(site.Plan.Productions)
		for i, row := range site.Plan.Productions {
			key := recipe(blocks[i])
			if !localRecipes[key] {
				recipeHosts[key] = append(recipeHosts[key], host)
				localRecipes[key] = true
			}
			for _, use := range row.Inputs {
				host.used[use.ItemID] += use.RatePerMinute
			}
		}
	}
	ids := productionBlockIDs(target.Productions)
	moves := maps.Clone(policy.moves)
	if moves == nil {
		moves = map[string]int64{}
	}
	changed := false
	for index, id := range ids {
		if priorBlocks[id] {
			continue
		}
		row := target.Productions[index]
		raw := make([]quant.ItemRate, 0, 3)
		for _, use := range row.Inputs {
			if use.RatePerMinute > 0 && slices.Contains([]int{1000, coalItemID, 1007}, use.ItemID) {
				raw = append(raw, use)
			}
		}
		hosts := recipeHosts[recipe(id)]
		if len(raw) == 0 || len(hosts) < 2 {
			continue
		}
		var best *expansionInputHost
		var leastExportRisk, leastGrowth, leastPower float64
		for _, host := range hosts {
			exportRisk, growth := 0., 0.
			for _, use := range raw {
				short := max(0, host.added[use.ItemID]+use.RatePerMinute-host.spare[use.ItemID])
				share := short / max(1, host.used[use.ItemID])
				growth += share
				if significant(host.exported[use.ItemID]) {
					// 已验出口和本地增量争同一矿带，优先保护原输出端。不是本星硬上限。
					exportRisk += share
				}
			}
			power := max(0, host.addedMW+row.PowerMW-host.roomMW)
			if best == nil || exportRisk < leastExportRisk || exportRisk == leastExportRisk &&
				(growth < leastGrowth || growth == leastGrowth && (power < leastPower || power == leastPower && host.id < best.id)) {
				best, leastExportRisk, leastGrowth, leastPower = host, exportRisk, growth, power
			}
		}
		for _, use := range raw {
			best.added[use.ItemID] += use.RatePerMinute
		}
		best.addedMW += row.PowerMW
		changed = changed || moves[id] != best.id
		moves[id] = best.id
	}
	policy.moves = moves
	return policy, changed
}
