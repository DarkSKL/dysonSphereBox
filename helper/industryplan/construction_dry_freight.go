package industryplan

// 文件职责：在均摊分工不能闭环时，以已有真实航路的小范围迁移降低制造最高负荷。
// 边界：航路和燃料只作排序与重算初值，矿位、船队、燃料、供电及蓝图仍完整复核。

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// dryFreightOverflow 保留原工地的制造行，只把高峰工地的少量整块迁到具备连续陆面的承接星。
func dryFreightOverflow(ctx context.Context, original, balanced assignment, book Result, planets map[int64]Planet, req Request) (assignment, bool) {
	const standardBlock = 32
	// 初次充分开发选址才补此候选。普通订单与已选工地内的倍率试算沿用原分工。
	if !req.DevelopFully {
		return original, false
	}
	capacity := max(2*dryFactoryTargetUnits, peakFactoryUnits(book)-3*standardBlock)
	if len(book.Routes) == 0 || peakFactoryUnits(book) <= capacity || len(balanced.factoryLand) < 2 {
		return original, false
	}
	policy := balanced
	policy.moves = maps.Clone(original.moves)
	if policy.moves == nil {
		policy.moves = make(map[string]int64)
	}
	load := make(map[int64]int, len(book.Planets))
	balances := make(map[int64]map[int]float64, len(book.Planets))
	for _, site := range book.Planets {
		if len(site.BlockIDs) != len(site.Plan.Productions) {
			return original, false
		}
		load[site.PlanetID] = site.Plan.MachineCount
		balances[site.PlanetID] = factoryHostBalance(site)
		for _, id := range site.BlockIDs {
			policy.moves[id] = site.PlanetID
		}
	}
	type boundary struct {
		planet int64
		item   int
	}
	inbound, outbound := map[boundary][]Route{}, map[boundary][]Route{}
	for _, route := range book.Routes {
		input := boundary{route.ToPlanetID, route.ItemID}
		output := boundary{route.FromPlanetID, route.ItemID}
		inbound[input] = append(inbound[input], route)
		outbound[output] = append(outbound[output], route)
	}
	cost := func(from, to int64, line quant.Production) float64 {
		shift := func(item quant.ItemRate, routes []Route, incoming bool) float64 {
			rate, change := 0., 0.
			for _, route := range routes {
				peer := route.ToPlanetID
				if incoming {
					peer = route.FromPlanetID
				}
				rate += route.RatePerMinute
				change += route.RatePerMinute * (distance(planets[peer], planets[to]) - route.Distance)
			}
			if rate <= 0 {
				return item.RatePerMinute * distance(planets[from], planets[to])
			}
			return item.RatePerMinute * change / rate
		}
		change := 0.
		for _, item := range line.Inputs {
			change += shift(item, inbound[boundary{from, item.ItemID}], true)
		}
		for _, item := range line.Outputs {
			change += shift(item, outbound[boundary{from, item.ItemID}], false)
		}
		return change / max(1, float64(line.MachineCount))
	}
	hosts := slices.Sorted(maps.Keys(balanced.factoryLand))
	sites := slices.Clone(book.Planets)
	slices.SortStableFunc(sites, func(a, b PlanetPlan) int { return cmp.Compare(b.Plan.MachineCount, a.Plan.MachineCount) })
	moved := false
	for _, site := range sites {
		from := site.PlanetID
		for load[from] > capacity {
			if ctx.Err() != nil {
				return original, false
			}
			var to int64
			chosen, best, local := -1, math.Inf(1), -1.
			for i, line := range site.Plan.Productions {
				if line.MachineCount <= 0 || policy.moves[site.BlockIDs[i]] != from {
					continue
				}
				for _, host := range hosts {
					if host == from || original.fullFactories[host] || load[host]+line.MachineCount > int(float64(capacity)*balanced.factoryLand[host]) {
						continue
					}
					score, flow := cost(from, host, line), localFactoryFlow(balances[host], line)
					if score < best || score == best && flow > local {
						chosen, to, best, local = i, host, score, flow
					}
				}
			}
			if chosen < 0 {
				break
			}
			line := site.Plan.Productions[chosen]
			policy.moves[site.BlockIDs[chosen]] = to
			load[from] -= line.MachineCount
			load[to] += line.MachineCount
			if balances[to] == nil {
				balances[to] = map[int]float64{}
			}
			changeFactoryBalance(balances[to], line)
			moved = true
		}
	}
	if !moved {
		return original, false
	}
	if req.EnableFuel && req.EnablePower {
		policy.initialFuel = slices.Clone(book.EnergyNeeds)
		policy.preferredAutoPower = maps.Clone(policy.preferredAutoPower)
		if policy.preferredAutoPower == nil {
			policy.preferredAutoPower = map[int64]int{}
		}
		for _, site := range book.Planets {
			if site.Power != nil && req.energyChoice(site.PlanetID).Mode == "auto" && site.Power.FacilityID > 0 {
				policy.preferredAutoPower[site.PlanetID] = site.Power.FacilityID
			}
		}
	}
	return policy, true
}

// freightNotIncreased 比较重算后的真实船时和翘曲消耗；启发式航路分数不替代闭环输出。
func freightNotIncreased(before, after Result) bool {
	totals := func(routes []Route) (vessels, warpers float64) {
		for _, route := range routes {
			vessels += route.VesselLoad
			warpers += route.WarperRatePerMinute
		}
		return
	}
	oldVessels, oldWarpers := totals(before.Routes)
	vessels, warpers := totals(after.Routes)
	return vessels <= oldVessels+quant.FlowTolerance(vessels, oldVessels) &&
		warpers <= oldWarpers+quant.FlowTolerance(warpers, oldWarpers)
}
