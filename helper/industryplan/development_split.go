package industryplan

import (
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// developmentSplitTrial 给出一个纯采集整站撤出的严格采量候选，航线只作为重新核验的优先级。
type developmentSplitTrial struct {
	Drop, Host int64
	Routes     []Route
}

// developmentSplitCandidates 使用本次最新实体回执，给不能由一颗工地接手的轻矿站做同域分流。
// 边界：接带、可航与船位报价只准许进入试排，不能代替逐星、多星物料和供电检查。
func developmentSplitCandidates(ctx context.Context, req Request, world World, book Result) []developmentSplitTrial {
	req, profile, err := normalize(req)
	if err != nil || ctx.Err() != nil || !enabled(req.EnableLogistics, true) {
		return nil
	}
	pool := newSourceConsolidationPool(req, world, book)
	current := pool.rank()
	bodies := map[int64]Planet{}
	for _, p := range world.Planets {
		if p.Buildable && pool.remaining[p.ID] {
			bodies[p.ID] = p
		}
	}
	var candidates []developmentSplitTrial
	for _, c := range current {
		if ctx.Err() != nil || c.ConnectedRatio+1e-9 < 1 {
			break
		}
		routes, ok := splitMineLanes(req, profile, world, book, pool, bodies, c.PlanetID)
		if !ok {
			continue
		}
		donors := map[int64]bool{}
		for _, r := range routes {
			donors[r.FromPlanetID] = true
		}
		if len(donors) < 2 {
			continue
		}
		host := splitPowerHost(book, bodies, c.PlanetID, routes)
		if host == 0 {
			continue
		}
		candidates = append(candidates, developmentSplitTrial{Drop: c.PlanetID, Host: host, Routes: routes})
	}
	return candidates
}

// splitMineLanes 对旧矿运的每个真实目的地分配接带余量。允许残量反向换配，避免先消耗后一目的地的唯一来源。
func splitMineLanes(req Request, profile transport.VesselProfile, world World, book Result, pool sourceConsolidationPool, bodies map[int64]Planet, drop int64) ([]Route, bool) {
	type lane struct {
		from, to int64
		item     int
	}
	old := map[lane]bool{}
	manual := map[int64]bool{}
	for _, site := range book.Planets {
		manual[site.PlanetID] = site.ManualRoutes
	}
	remainingFleet := map[int64]float64{}
	bounded := req.Logistics.MaxStationsPerPlanet > 0
	for _, r := range book.Routes {
		if r.FromPlanetID == drop || r.ToPlanetID == drop {
			continue
		}
		old[lane{r.FromPlanetID, r.ToPlanetID, r.ItemID}] = true
		if bounded {
			remainingFleet[r.FromPlanetID] -= r.VesselLoad
		}
	}
	if bounded {
		for id := range bodies {
			remainingFleet[id] += float64(req.Logistics.MaxStationsPerPlanet) * float64(req.Logistics.VesselsPerStation)
		}
	}
	demands := map[int]map[int64]float64{}
	for item, routes := range miningRoutesAfterSourceSurvey(book) {
		for _, r := range routes {
			if r.FromPlanetID != drop || r.ToPlanetID == drop {
				continue
			}
			if _, ok := bodies[r.ToPlanetID]; !ok {
				return nil, false
			}
			if demands[item] == nil {
				demands[item] = map[int64]float64{}
			}
			demands[item][r.ToPlanetID] += r.RatePerMinute
		}
	}
	var out []Route
	for _, item := range slices.Sorted(maps.Keys(pool.withdraw[drop])) {
		buyers := slices.Sorted(maps.Keys(demands[item]))
		slices.SortStableFunc(buyers, func(a, b int64) int {
			if demands[item][a] > demands[item][b] {
				return -1
			}
			if demands[item][a] < demands[item][b] {
				return 1
			}
			return 0
		})
		var need float64
		for _, to := range buyers {
			need += demands[item][to]
		}
		required := pool.withdraw[drop][item]
		if need+quant.FlowTolerance(need, required) < required {
			return nil, false
		}
		donors := []int64{}
		for id := range bodies {
			if id != drop && significant(pool.connected[id][item]-pool.withdraw[id][item]) {
				donors = append(donors, id)
			}
		}
		slices.Sort(donors)
		if len(donors) == 0 {
			return nil, false
		}
		slices.SortStableFunc(donors, func(a, b int64) int {
			// 手动航线的接货星若只换对端、不拆分或叠加进口，可原量重签实物合同。
			// 只调整先手，禁航、运力与残量图仍逐笔检查。
			if len(buyers) == 0 {
				return 0
			}
			to := buyers[0]
			oa, ob := old[lane{a, to, item}], old[lane{b, to, item}]
			if manual[to] {
				whole := func(id int64, existing bool) bool {
					return id != to && !existing && pool.connected[id][item]-pool.withdraw[id][item] >= demands[item][to]
				}
				if left, right := whole(a, oa), whole(b, ob); left != right {
					if left {
						return -1
					}
					return 1
				}
			}
			if oa != ob {
				if oa {
					return -1
				}
				return 1
			}
			da, db := distance(bodies[a], bodies[to]), distance(bodies[b], bodies[to])
			if da < db {
				return -1
			}
			if da > db {
				return 1
			}
			return 0
		})
		fromBuyer := 1 + len(donors)
		sink := fromBuyer + len(buyers)
		graph := make(splitMineFlow, sink+1)
		type connection struct {
			donor, edge, toIndex int
			loadPerRate          float64
		}
		var connections []connection
		for j, to := range buyers {
			graph.add(fromBuyer+j, sink, demands[item][to])
		}
		for i, id := range donors {
			fromIndex := 1 + i
			spare := pool.connected[id][item] - pool.withdraw[id][item]
			graph.add(0, fromIndex, spare)
			for j, to := range buyers {
				rate := min(spare, demands[item][to])
				load := 0.
				if id != to {
					if world.RemoteRules != nil {
						if _, banned := world.RemoteRules(id, to, int64(item)); banned {
							continue
						}
					}
					sec, _, _, err := profile.VesselDispatch(distance(bodies[id], bodies[to]), bodies[id].dispatchRadius(), bodies[to].dispatchRadius())
					if err != nil || !finite(sec) || sec <= 0 {
						continue
					}
					load = sec / (profile.Cargo * 60)
					if bounded {
						rate = min(rate, max(0, remainingFleet[id])/load)
					}
				}
				if !significant(rate) {
					continue
				}
				e := graph.add(fromIndex, fromBuyer+j, rate)
				connections = append(connections, connection{i, e, j, load})
			}
		}
		supplied := graph.fill(sink)
		if supplied+quant.FlowTolerance(supplied, need) < need {
			return nil, false
		}
		for _, x := range connections {
			a := graph[1+x.donor][x.edge]
			rate := graph[a.to][a.reverse].free
			if !significant(rate) {
				continue
			}
			id, to := donors[x.donor], buyers[x.toIndex]
			if bounded {
				remainingFleet[id] -= rate * x.loadPerRate
				if remainingFleet[id] < -1e-8 {
					return nil, false
				}
			}
			out = append(out, Route{FromPlanetID: id, ToPlanetID: to, ItemID: item, RatePerMinute: rate})
		}
	}
	return out, len(out) > 0
}

type splitMineArc struct {
	to, reverse int
	free        float64
}
type splitMineFlow [][]splitMineArc

func (g splitMineFlow) add(from, to int, free float64) int {
	i, j := len(g[from]), len(g[to])
	g[from] = append(g[from], splitMineArc{to, j, free})
	g[to] = append(g[to], splitMineArc{from, i, 0})
	return i
}

// fill 通过正向余量和反向已分配量增广。每一步均保持供货者与接货者的共享额度。
func (g splitMineFlow) fill(sink int) float64 {
	var total float64
	parent, arc := make([]int, len(g)), make([]int, len(g))
	queue := make([]int, 0, len(g))
	for {
		for i := range parent {
			parent[i] = -1
		}
		parent[0] = 0
		queue = append(queue[:0], 0)
		for i := 0; i < len(queue) && parent[sink] < 0; i++ {
			from := queue[i]
			for j, e := range g[from] {
				if parent[e.to] < 0 && significant(e.free) {
					parent[e.to], arc[e.to] = from, j
					queue = append(queue, e.to)
				}
			}
		}
		if parent[sink] < 0 {
			return total
		}
		rate := g[parent[sink]][arc[sink]].free
		for x := sink; x != 0; x = parent[x] {
			rate = min(rate, g[parent[x]][arc[x]].free)
		}
		for x := sink; x != 0; x = parent[x] {
			a := &g[parent[x]][arc[x]]
			a.free -= rate
			g[x][a.reverse].free += rate
		}
		total += rate
	}
}

// splitPowerHost 优先让已有矿运增量的工地接手整组原电源，避免额外改变另一颗工地。
func splitPowerHost(book Result, bodies map[int64]Planet, drop int64, routes []Route) int64 {
	byID := map[int64]PlanetPlan{}
	volume := map[int64]float64{}
	for _, s := range book.Planets {
		byID[s.PlanetID] = s
	}
	for _, r := range routes {
		volume[r.FromPlanetID] += r.RatePerMinute
	}
	ids := slices.Sorted(maps.Keys(bodies))
	slices.SortStableFunc(ids, func(a, b int64) int {
		if volume[a] > volume[b] {
			return -1
		}
		if volume[a] < volume[b] {
			return 1
		}
		x, y := layoutWork(byID[a]), layoutWork(byID[b])
		return x - y
	})
	for _, id := range ids {
		site := byID[id]
		if id == drop || site.Photons != nil {
			continue
		}
		donor := byID[drop]
		if donor.Power != nil && donor.Power.FacilityID == 2203 && (bodies[drop].WindFactor <= 0 || bodies[drop].WindFactor != bodies[id].WindFactor) {
			continue
		}
		if _, ok := absorbPower(donor.Power, site.Power); ok {
			return id
		}
	}
	return 0
}

type absorptionSplitLane struct {
	item int
	to   int64
}

// addAbsorbSplitMining 只在同一已验供量能逐目的地无损替换时合入局部候选。
// 若同批另一笔折叠已花掉接手方实接余量，必须退回未合并的备选，不能给同一条带重复计量。
func (seed *developmentSeed) addAbsorbSplitMining(world World, prior Result, moves map[int64]int64, split developmentSplitTrial, grow map[int64]map[int]float64) bool {
	pool := newSourceConsolidationPool(seed.request, world, prior)
	if !pool.eligible[split.Drop] || !pool.remaining[split.Host] {
		return false
	}
	for _, site := range prior.Planets {
		if site.PlanetID == split.Drop {
			for _, m := range site.Mines {
				if m.Kind != "solid" {
					return false
				}
			}
		}
	}
	wanted, assigned := map[absorptionSplitLane]float64{}, map[absorptionSplitLane]float64{}
	supply, used := map[int]float64{}, map[resourceSite]float64{}
	for _, r := range prior.Routes {
		if r.FromPlanetID != split.Drop {
			continue
		}
		if !pool.remaining[r.ToPlanetID] || r.ToPlanetID == split.Drop || !finite(r.RatePerMinute) || !significant(r.RatePerMinute) {
			return false
		}
		wanted[absorptionSplitLane{r.ItemID, r.ToPlanetID}] += r.RatePerMinute
		supply[r.ItemID] += r.RatePerMinute
	}
	for item, rate := range pool.withdraw[split.Drop] {
		if !nearSplitRate(supply[item], rate) {
			return false
		}
		delete(supply, item)
	}
	if len(supply) != 0 || len(wanted) == 0 {
		return false
	}
	donors := map[int64]bool{}
	for _, r := range split.Routes {
		if !finite(r.RatePerMinute) || !significant(r.RatePerMinute) || moves[r.FromPlanetID] != 0 ||
			!pool.remaining[r.FromPlanetID] || !seed.planets[r.FromPlanetID].Buildable {
			return false
		}
		key := absorptionSplitLane{r.ItemID, r.ToPlanetID}
		if wanted[key] <= 0 {
			return false
		}
		assigned[key] += r.RatePerMinute
		used[resourceSite{planetID: r.FromPlanetID, itemID: r.ItemID}] += r.RatePerMinute
		donors[r.FromPlanetID] = true
	}
	if len(donors) < 2 || len(assigned) != len(wanted) {
		return false
	}
	for k, v := range wanted {
		if !nearSplitRate(v, assigned[k]) {
			return false
		}
	}
	for k, rate := range used {
		free := pool.connected[k.planetID][k.itemID] - pool.withdraw[k.planetID][k.itemID]
		want := grow[k.planetID][k.itemID] + rate
		if want > free+quant.FlowTolerance(want, free) {
			return false
		}
		if grow[k.planetID] == nil {
			grow[k.planetID] = map[int]float64{}
		}
		grow[k.planetID][k.itemID] = want
	}
	return true
}

func nearSplitRate(a, b float64) bool {
	return finite(a) && finite(b) && math.Abs(a-b) <= quant.FlowTolerance(a, b)
}
