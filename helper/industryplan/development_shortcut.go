package industryplan

// 文件职责：把同货物的两段远运改为一次直送，原中转工地改用已签约的本地矿。
// 使用：四端换线结束后试算。边界：原单独立保留，候选仍须完整复核两端及中间工地。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// localMineUse 只允许把已签采量用于本星制造，不能用矿机额定余量、库存、发电或净交付抵货。
func localMineUse(site PlanetPlan, item int) float64 {
	if power := site.Power; power != nil {
		if power.FuelItemID == item || slices.ContainsFunc(power.Sources, func(s PowerSource) bool { return s.FuelItemID == item }) {
			return 0
		}
	}
	var extracted, source, use float64
	for _, m := range site.Mines {
		if m.ItemID != item {
			continue
		}
		if m.Count <= 0 || !significant(m.RatePerMinute) || !finite(m.RatePerMinute) {
			return 0
		}
		extracted += m.RatePerMinute
	}
	for _, p := range site.Ports {
		if p.ItemID != item {
			continue
		}
		if p.StorageItems != 0 {
			return 0
		}
		switch p.Kind {
		case "mining":
			source += p.RatePerMinute
		case "import", "export":
		default:
			return 0
		}
	}
	if !significant(source) || !finite(source) || !finite(extracted) || math.Abs(source-extracted) > quant.FlowTolerance(source, extracted) {
		return 0
	}
	for _, job := range site.Plan.Productions {
		for _, p := range job.Outputs {
			if p.ItemID == item {
				return 0
			}
		}
		for _, p := range job.Inputs {
			if p.ItemID == item {
				use += p.RatePerMinute
			}
		}
	}
	if !finite(use) || !significant(use) {
		return 0
	}
	return min(use, source, extracted)
}

// shortcutSavings 同时检查当前报价和全轨道上界，原发货星不额外承担船时或用电。
// 旧单和直送单保留各自的曲速类别。单侧缺失轨道、无法整船计价时均不采用。
func (seed *developmentSeed) shortcutSavings(ctx context.Context, first, second Route, amount float64) (routeExchange, bool) {
	a, b, c := seed.planets[first.FromPlanetID], seed.planets[first.ToPlanetID], seed.planets[second.ToPlanetID]
	trial := candidate{ctx: ctx, req: seed.request, profile: seed.profile}
	if trial.transfer(&location{planet: a}, &location{planet: c}, first.ItemID, amount) != amount || len(trial.result.Routes) != 1 {
		return routeExchange{}, false
	}
	direct := trial.result.Routes[0]
	fits := func(old, new Route) bool {
		return new.VesselEnergyMJ <= old.VesselEnergyMJ && new.RoundTripSeconds <= old.RoundTripSeconds
	}
	if !fits(first, direct) {
		return routeExchange{}, false
	}
	if isMaterialQuote(ctx) {
		var err error
		first, err = RepriceOrbitRoute(seed.profile, a, b, first)
		if err != nil {
			return routeExchange{}, false
		}
		second, err = RepriceOrbitRoute(seed.profile, b, c, second)
		if err != nil {
			return routeExchange{}, false
		}
		direct, err = RepriceOrbitRoute(seed.profile, a, c, direct)
		if err != nil || !fits(first, direct) {
			return routeExchange{}, false
		}
	}
	saved := (first.WarperRatePerMinute/first.RatePerMinute+second.WarperRatePerMinute/second.RatePerMinute)*amount - direct.WarperRatePerMinute
	seconds := (first.RoundTripSeconds + second.RoundTripSeconds - direct.RoundTripSeconds) * amount / seed.profile.Cargo
	return routeExchange{saved: saved, shipSeconds: seconds}, significant(saved) && finite(saved) && finite(seconds) && seconds > 0
}

// shortcutRoutes 职责：选取同货两段运输的等量部分，减少星际往返。
// 使用：为有本地实采的制造星保留逐货公用额度，再按节约量由大到小采用。
// 边界：只消费旧单的剩余额度，新直达线不再次参与，避免首尾跨多站循环抵扣。
func (seed *developmentSeed) shortcutRoutes(ctx context.Context, world World, routes []Route, blocked map[int64]bool, rows map[int64]PlanetPlan) []Route {
	if seed.profile.Cargo <= 0 || seed.profile.WarpDistance <= 0 {
		return nil
	}
	type key struct {
		id   int64
		item int
	}
	out := make(map[key][]int)
	budget := map[key]float64{}
	allowed := func(a, b int64, item int) bool {
		if world.RemoteRules == nil {
			return true
		}
		fixed, banned := world.RemoteRules(a, b, int64(item))
		return !fixed && !banned
	}
	usable := make([]bool, len(routes))
	for i, r := range routes {
		if ctx.Err() != nil {
			return nil
		}
		a, b := r.FromPlanetID, r.ToPlanetID
		if a == b || blocked[a] || blocked[b] || !seed.planets[a].Buildable || !seed.planets[b].Buildable ||
			!significant(r.RatePerMinute) || !finite(r.RatePerMinute) || !(r.VesselLoad > 0) || !allowed(a, b, r.ItemID) {
			continue
		}
		usable[i] = true
		k := key{a, r.ItemID}
		out[k] = append(out[k], i)
	}
	var choices []routeExchange
	for i, r := range routes {
		if ctx.Err() != nil {
			return nil
		}
		if !usable[i] {
			continue
		}
		k := key{r.ToPlanetID, r.ItemID}
		if len(out[k]) == 0 {
			continue
		}
		if _, ok := budget[k]; !ok {
			budget[k] = localMineUse(rows[k.id], k.item)
		}
		if !significant(budget[k]) {
			continue
		}
		for _, j := range out[k] {
			s := routes[j]
			if s.ToPlanetID == r.FromPlanetID || (s.WarperRatePerMinute <= 0 && r.WarperRatePerMinute <= 0) || !allowed(r.FromPlanetID, s.ToPlanetID, r.ItemID) {
				continue
			}
			q := min(budget[k], r.RatePerMinute, s.RatePerMinute)
			option, ok := seed.shortcutSavings(ctx, r, s, q)
			if !ok {
				continue
			}
			option.left, option.right = i, j
			choices = append(choices, option)
		}
	}
	if len(choices) == 0 {
		return nil
	}
	rankRouteSavings(choices)
	remaining := slices.Clone(routes)
	var extra []Route
	for _, c := range choices {
		x, y := &remaining[c.left], &remaining[c.right]
		k := key{x.ToPlanetID, x.ItemID}
		q := min(budget[k], x.RatePerMinute, y.RatePerMinute)
		if !significant(q) {
			continue
		}
		x.RatePerMinute -= q
		y.RatePerMinute -= q
		budget[k] -= q
		extra = append(extra, Route{FromPlanetID: x.FromPlanetID, ToPlanetID: y.ToPlanetID, ItemID: x.ItemID, RatePerMinute: q})
	}
	return combineRouteChanges(remaining, extra)
}
