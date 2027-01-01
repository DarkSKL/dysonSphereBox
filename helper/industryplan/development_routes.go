package industryplan

// 文件职责：在充分开发的已验工地间交换同货收货端，减少不必要的曲速运输。
// 使用：撤站结束后按现有工地与工艺生成一次候选。边界：不改产量、采矿总量和发电燃料，原方案随时可用。

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// routeExchange 只替换两条同物品航线的等量部分，四个端点的进出总量不变。
type routeExchange struct {
	left, right        int
	saved, shipSeconds float64
}

// exchangeRoutes 职责：找出能少用翘曲器且不推高两端派船功耗、总船时的四边交换。
// 使用：同货种内按潜在节省量稳定排序，各旧航线只支出自己的剩余额度。
// 边界：航线基于同一份存档坐标，不能改动存档已有定向航线，最终由 transfer 重算全量。
func (seed *developmentSeed) exchangeRoutes(ctx context.Context, world World, routes []Route, blocked map[int64]bool, _ map[int64]PlanetPlan) []Route {
	profile := seed.profile
	if profile.Cargo <= 0 || profile.WarpDistance <= 0 {
		return nil
	}
	allowed := func(a, b int64, item int) bool {
		if world.RemoteRules == nil {
			return true
		}
		fixed, banned := world.RemoteRules(a, b, int64(item))
		return !fixed && !banned
	}
	quote := func(r Route, target int64) (float64, bool, bool) {
		from, to := seed.planets[r.FromPlanetID], seed.planets[target]
		if !allowed(from.ID, to.ID, r.ItemID) {
			return 0, false, false
		}
		seconds, warp, mj, err := profile.VesselDispatch(distance(from, to), from.dispatchRadius(), to.dispatchRadius())
		return seconds, warp, err == nil && mj <= r.VesselEnergyMJ
	}
	groups := map[int][]int{}
	var choices []routeExchange
	for i, r := range routes {
		if ctx.Err() != nil {
			return nil
		}
		if r.WarperRatePerMinute <= 0 || !significant(r.RatePerMinute) || blocked[r.FromPlanetID] || blocked[r.ToPlanetID] ||
			!seed.planets[r.FromPlanetID].Buildable || !seed.planets[r.ToPlanetID].Buildable || !allowed(r.FromPlanetID, r.ToPlanetID, r.ItemID) {
			continue
		}
		for _, j := range groups[r.ItemID] {
			other := routes[j]
			if other.FromPlanetID == r.FromPlanetID || other.ToPlanetID == r.ToPlanetID || other.ToPlanetID == r.FromPlanetID || other.FromPlanetID == r.ToPlanetID {
				continue
			}
			a, wa, ok := quote(other, r.ToPlanetID)
			if !ok {
				continue
			}
			b, wb, ok := quote(r, other.ToPlanetID)
			if !ok || wa && wb || a+b > r.RoundTripSeconds+other.RoundTripSeconds {
				continue
			}
			rate := min(r.RatePerMinute, other.RatePerMinute)
			saved := 2 * rate / profile.Cargo
			if !wa && !wb {
				saved *= 2
			}
			choices = append(choices, routeExchange{j, i, saved, (r.RoundTripSeconds + other.RoundTripSeconds - a - b) * rate / profile.Cargo})
		}
		groups[r.ItemID] = append(groups[r.ItemID], i)
	}
	if len(choices) == 0 {
		return nil
	}
	rankRouteSavings(choices)
	// 保持原有货单顺序。换入的流量不参与本轮的第二次交换，也不保留旧船时。
	remaining := slices.Clone(routes)
	var extra []Route
	for _, option := range choices {
		a, b := &remaining[option.left], &remaining[option.right]
		quantity := min(a.RatePerMinute, b.RatePerMinute)
		if !significant(quantity) {
			continue
		}
		a.RatePerMinute -= quantity
		b.RatePerMinute -= quantity
		extra = append(extra, Route{FromPlanetID: a.FromPlanetID, ToPlanetID: b.ToPlanetID, ItemID: a.ItemID, RatePerMinute: quantity},
			Route{FromPlanetID: b.FromPlanetID, ToPlanetID: a.ToPlanetID, ItemID: b.ItemID, RatePerMinute: quantity})
	}
	return combineRouteChanges(remaining, extra)
}

// rankRouteSavings 只用预计节约的翘曲器和总船时排序，完全相等时沿用原货单顺序。
func rankRouteSavings(choices []routeExchange) {
	slices.SortStableFunc(choices, func(a, b routeExchange) int {
		if c := cmp.Compare(b.saved, a.saved); c != 0 {
			return c
		}
		return cmp.Compare(b.shipSeconds, a.shipSeconds)
	})
}

// combineRouteChanges 将保留量和换入量按货物及两端合单，调用方必须以 transfer 重算船时和用电。
func combineRouteChanges(remaining, extra []Route) []Route {
	type leg struct {
		from, to int64
		item     int
	}
	// 同货同端点合成一条运输记录，端口与逐对航线共用这一条速率。
	indexed := make(map[leg]int, len(remaining))
	var out []Route
	for _, r := range append(remaining, extra...) {
		if r.RatePerMinute == 0 {
			continue
		}
		key := leg{r.FromPlanetID, r.ToPlanetID, r.ItemID}
		if index, found := indexed[key]; found {
			out[index].RatePerMinute += r.RatePerMinute
		} else {
			indexed[key] = len(out)
			out = append(out, r)
		}
	}
	return out
}

// priceExchanges 按实际货流重签物流合同。全部工艺、燃料、交付和库存取自原工包的只读快照。
func (seed *developmentSeed) priceExchanges(ctx context.Context, world World, prior Result, routes []Route, rows map[int64]PlanetPlan) (Result, bool) {
	book := prior
	book.Verified = false
	book.Planets, book.Routes, book.External, book.Actuals = nil, nil, nil, nil
	for _, x := range prior.External {
		if x.Kind != "warpers" && x.Kind != "charging-peak" {
			book.External = append(book.External, x)
		}
	}
	c := candidate{ctx: ctx, req: seed.request, profile: seed.profile, remoteRules: world.RemoteRules, world: map[int64]*location{}, result: book}
	for _, site := range prior.Planets {
		id := site.PlanetID
		p := site
		p.Ports, p.OutboundFleet = nil, nil
		p.StationCount, p.VesselCount, p.OutboundVesselMW = 0, 0, 0
		for _, port := range site.Ports {
			if port.Kind != "export" && port.Kind != "import" {
				p.Ports = append(p.Ports, port)
			}
		}
		c.ids = append(c.ids, id)
		c.world[id] = &location{planet: seed.planets[id], plan: p}
	}
	for _, r := range routes {
		from, to := c.world[r.FromPlanetID], c.world[r.ToPlanetID]
		if ctx.Err() != nil || from == nil || to == nil || from == to || !significant(r.RatePerMinute) || !finite(r.RatePerMinute) {
			return Result{}, false
		}
		got := c.transfer(from, to, r.ItemID, r.RatePerMinute)
		if math.Abs(got-r.RatePerMinute) > quant.FlowTolerance(got, r.RatePerMinute) {
			return Result{}, false
		}
	}
	// 实装阶段先按快照计价再逐条加上轨道差额，全量重签则直接累加轨道功率。
	// 只有端口和逐条往返合同完全相同才可沿用原功率，避免加法次序触发无关星球重建。
	if !isMaterialQuote(ctx) {
		before, after := absorbRoutesBySite(prior.Routes), absorbRoutesBySite(c.result.Routes)
		for _, site := range prior.Planets {
			p := &c.world[site.PlanetID].plan
			if sameExchangeRate(p.OutboundVesselMW, site.OutboundVesselMW) && slices.Equal(before[site.PlanetID], after[site.PlanetID]) && sameAbsorbPorts(p.Ports, site.Ports) {
				p.OutboundVesselMW = site.OutboundVesselMW
			}
		}
	}
	return c.finishRetainedRoutes(ctx, prior, rows, nil, nil, 0)
}

// routeRevision 同时返回矿口分工与候选航线，所有新航线均须按原世界重定价。
type routeRevision func(context.Context, World, Result, map[int64]bool, map[int64]PlanetPlan) (Result, []Route)

// fixedMiningRoutes 接入只调整运输关系、保持各星原有矿量的试算。
func fixedMiningRoutes(propose func(context.Context, World, []Route, map[int64]bool, map[int64]PlanetPlan) []Route) routeRevision {
	return func(ctx context.Context, world World, book Result, blocked map[int64]bool, rows map[int64]PlanetPlan) (Result, []Route) {
		return book, propose(ctx, world, book.Routes, blocked, rows)
	}
}

// reviewWarpRoutes 职责：依次检查收货端互换和转运折叠。使用：确定工地后的同档运单优化。
// 边界：两步共用一份换线前的原始报价作为实装后备，不把第一步的试排当作原合同。
func (seed *developmentSeed) reviewWarpRoutes(ctx context.Context, world World, prior Result, validate Validator, progress func(Progress)) Result {
	if seed == nil || !prior.Verified || len(prior.Planets) < 3 || !enabled(seed.request.EnableLogistics, true) ||
		len(prior.ResourceGaps) > 0 || validate == nil {
		return prior
	}
	next := prior
	if len(prior.Planets) >= 4 {
		next = seed.reviewRouteChange(ctx, world, next, validate, progress, "route-exchange", fixedMiningRoutes(seed.exchangeRoutes))
	}
	next = seed.reviewRouteChange(ctx, world, next, validate, progress, "route-shortcut", fixedMiningRoutes(seed.shortcutRoutes))
	if isMaterialQuote(ctx) && !slices.Equal(next.Routes, prior.Routes) {
		next.shipmentBackup = &shipmentQuote{prior.Planets, prior.Actuals, prior.Routes, prior.External, prior.Score, prior.ScoreBasis}
	}
	return next
}

// reviewRouteChange 一轮最多排除一次退件工地重试，候选共用同一检查时窗，原料账与实物须分别闭合。
func (seed *developmentSeed) reviewRouteChange(ctx context.Context, world World, prior Result, validate Validator, progress func(Progress),
	trace string, propose routeRevision) Result {
	if ctx.Err() != nil || !needsStationRoutes(prior.Routes) {
		return prior
	}
	rows := make(map[int64]PlanetPlan, len(prior.Planets))
	blocked := map[int64]bool{}
	for _, site := range prior.Planets {
		rows[site.PlanetID] = site
		if !site.ManualRoutes {
			return prior
		}
		if site.Power != nil {
			for _, s := range site.Power.Sources {
				if s.PeerPlanetID != 0 {
					blocked[s.PeerPlanetID], blocked[site.PlanetID] = true, true
				}
			}
		}
		for _, p := range site.Ports {
			if (p.Kind == "import" || p.Kind == "export") && p.StorageItems != 0 {
				return prior
			}
		}
	}
	for _, x := range prior.External {
		if x.Kind == "transport" || x.Kind == "collector-placement" {
			return prior
		}
	}
	// 使用与限时撤站相同的活动时间预算，不阻塞取消或占用下一张订单的工位。
	trial, stop := search.WithActiveTimeout(ctx, 15*time.Second)
	defer stop()
	trial = context.WithValue(trial, stopAfterFirstImprovementFailure{}, true)
	// 初选分数可能只计入理论船位。原案及新案都按实际装船量再比较一次。
	accepted := prior
	current := candidate{req: seed.request, result: prior}
	accepted.Score, _ = current.score()
	for attempt := 0; attempt < 2 && trial.Err() == nil; attempt++ {
		quote, routes := propose(trial, world, prior, blocked, rows)
		if len(routes) == 0 {
			break
		}
		next, ok := seed.priceExchanges(trial, world, quote, routes, rows)
		if !ok || !freightNotIncreased(prior, next) || !improvesFactoryFreight(accepted, next) || !retainsByproductOutput(prior.Plan, next.Plan) {
			progress(Progress{Phase: "consolidate", Trace: &ProgressTrace{Kind: trace + "-screened"}})
			break
		}
		progress(Progress{Phase: "consolidate", Trace: &ProgressTrace{Kind: trace + "-trial"}})
		policy := expansionAssignment(prior, seed.base)
		signed, reused := exchangeWitnesses(prior, next)
		if reused > 0 {
			progress(Progress{Phase: "consolidate", Completed: reused, Total: len(next.Planets), Trace: &ProgressTrace{Kind: trace + "-rebound"}})
		}
		bad, err := verifyCandidate(trial, &next, signed, policy, world, retryUnchangedFactories(validate, rows), progress)
		if trial.Err() != nil {
			break
		}
		if err == nil && len(next.Actuals) == len(prior.Planets) {
			finalizeVerifiedFleet(&next)
			current.result = next
			next.Score, next.ScoreBasis = current.score()
			if !improvesFactoryFreight(accepted, next) || !keepsConnectedMines(prior, next) {
				progress(Progress{Phase: "consolidate", Trace: &ProgressTrace{Kind: trace + "-screened", Reason: "fleet"}})
				break
			}
			next.Verified = true
			progress(Progress{Phase: "consolidate", Trace: &ProgressTrace{Kind: trace + "-accepted"}})
			return next
		}
		if err == nil || bad == 0 || blocked[bad] {
			break
		}
		blocked[bad] = true
		progress(Progress{Phase: "consolidate", PlanetID: bad, RepairReason: err.Error(), Trace: &ProgressTrace{Kind: trace + "-rejected", Reason: err.Error()}})
	}
	return prior
}
