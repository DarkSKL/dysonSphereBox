package industryplan

import (
	"cmp"
	"context"
	"math"
	"slices"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

type dryWork struct {
	units, rows int
	span, power float64
}

func (w *dryWork) add(other dryWork) {
	w.units += other.units
	w.rows += other.rows
	w.span += other.span
	w.power += other.power
}

// migrateWetFactoryGroups 保留参考分工中的旱星工序，按工序原星球和可用占地分配湿地工序。
func migrateWetFactoryGroups(ctx context.Context, seed evaluated, base Result, planets map[int64]Planet,
	world World, req Request, hosts []PlanetPlan, spread ...bool) (assignment, bool) {
	plan := base.Plan
	data, err := quant.LoadDataset(plan.Dataset)
	if err != nil {
		return seed.policy, false
	}
	rows := plan.Productions
	blocks := productionBlockIDs(rows)
	groups := factoryClusters(plan)
	if len(groups) == 0 {
		return seed.policy, false
	}
	byBlock := make(map[string]int64, len(blocks))
	peak := dryWork{}
	spans := buildcore.EstimateFactoryGroundSpans(data, rows, req.ConstructionBeltLevel, req.ConstructionInserterLevel)
	rowWork := make([]dryWork, len(rows))
	perSite := map[int64]dryWork{}
	for _, site := range base.Planets {
		for _, key := range site.BlockIDs {
			byBlock[key] = site.PlanetID
		}
	}
	for i, row := range rows {
		power := row.PowerMW
		if c := row.Capacity; c != nil {
			power = c.PowerMW
		}
		w := dryWork{row.MachineCount, 1, spans[i], power}
		rowWork[i] = w
		id := byBlock[blocks[i]]
		site := perSite[id]
		site.add(w)
		perSite[id] = site
		peak.units = max(peak.units, site.units)
		peak.rows = max(peak.rows, site.rows)
		peak.span = max(peak.span, site.span)
		peak.power = max(peak.power, site.power)
	}
	if peak.units <= 0 || len(hosts) < 2 {
		return seed.policy, false
	}
	type host struct {
		id    int64
		share float64
		used  dryWork
	}
	eligible := make([]host, 0, len(hosts))
	land := map[int64]float64{}
	balance := len(spread) > 0 && spread[0]
	var total dryWork
	for _, w := range rowWork {
		total.add(w)
	}
	targetUnits := (total.units + len(hosts) - 1) / len(hosts)
	for _, p := range hosts {
		share := 1.
		if planets[p.PlanetID].HasFactory {
			var ok bool
			share, ok = world.FactoryLandShare(ctx, p.PlanetID)
			if !ok || share <= 0 || share > 1 {
				continue
			}
		}
		used := perSite[p.PlanetID]
		if balance && used.units > targetUnits {
			used = dryWork{}
		}
		eligible = append(eligible, host{p.PlanetID, share, used})
		land[p.PlanetID] = share
	}
	if len(eligible) < 2 {
		return seed.policy, false
	}
	type move struct {
		from int64
		rows []int
		work dryWork
	}
	var moves []move
	policy := seed.policy
	policy.moves = make(map[string]int64, len(blocks))
	policy.factoryLand = land
	policy.estimateLocalPower = true
	for _, group := range groups {
		pending := map[int64]int{}
		for _, i := range group {
			from := byBlock[blocks[i]]
			if land[from] > 0 && (!balance || perSite[from].units <= targetUnits) {
				policy.moves[blocks[i]] = from
				continue
			}
			if from == 0 {
				from = base.CenterPlanetID
			}
			j, ok := pending[from]
			if !ok {
				j = len(moves)
				pending[from] = j
				moves = append(moves, move{from: from})
			}
			moves[j].rows = append(moves[j].rows, i)
			moves[j].work.add(rowWork[i])
		}
	}
	if len(moves) == 0 {
		return seed.policy, false
	}
	if balance {
		n := len(eligible)
		peak = dryWork{max(1, (total.units+n-1)/n), max(1, (total.rows+n-1)/n), total.span / float64(n), total.power / float64(n)}
	}
	pressure := func(w dryWork, land float64) float64 {
		return max(float64(w.units)/float64(peak.units), float64(w.rows)/float64(peak.rows),
			w.span/max(1, peak.span), w.power/max(1, peak.power)) / land
	}
	slices.SortStableFunc(moves, func(a, b move) int { return cmp.Compare(pressure(b.work, 1), pressure(a.work, 1)) })
	for _, group := range moves {
		if ctx.Err() != nil {
			return seed.policy, false
		}
		pos := -1
		bestTier := 3
		bestLoad, bestDist := math.Inf(1), math.Inf(1)
		origin := planets[group.from]
		for i, h := range eligible {
			cost := h.used
			cost.add(group.work)
			load := pressure(cost, h.share)
			tier := 2
			if load <= 1.25 {
				tier = 1
				if origin.StarID == planets[h.id].StarID {
					tier = 0
				}
			}
			dist := distance(origin, planets[h.id])
			if tier < bestTier || tier == bestTier && (tier < 2 && (dist < bestDist || dist == bestDist && load < bestLoad) ||
				tier == 2 && (load < bestLoad || load == bestLoad && dist < bestDist)) {
				pos, bestTier, bestLoad, bestDist = i, tier, load, dist
			}
		}
		eligible[pos].used.add(group.work)
		for _, i := range group.rows {
			policy.moves[blocks[i]] = eligible[pos].id
		}
	}
	return policy, true
}
