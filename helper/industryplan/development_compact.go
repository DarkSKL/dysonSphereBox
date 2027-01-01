package industryplan

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/quant"
)

// developmentCompactRecipeCandidates 在原工包的在用星域中给出紧凑备用工艺。
// 使用：普通工艺的保留工地试排之后；边界：允许迁移被排除的制造块，但仅完整重建与同目标验收才可换工包。
func developmentCompactRecipeCandidates(ctx context.Context, submitted, active Request, world World, book Result) ([]developmentRecipeTrial, error) {
	trials, err := developmentRecipeTrials(ctx, submitted, active, world, book, developmentCompactScope)
	if err != nil {
		return nil, err
	}
	var vacantLand map[int64]bool
	if len(trials) == 0 && world.FactoryLandShare != nil {
		// 只在原有紧凑候选为空时比较空地，不改变已能重排的大单顺序。
		peak := 0
		var vacant []int64
		for _, site := range book.Planets {
			peak = max(peak, site.Plan.MachineCount)
			if site.Plan.MachineCount == 0 {
				vacant = append(vacant, site.PlanetID)
			}
		}
		if len(vacant) > 0 && peak > 0 {
			vacantLand = map[int64]bool{}
			trials, err = developmentRecipeTrials(ctx, submitted, active, world, book, func(req Request, world World, book Result, price quant.Result) ([]int64, float64) {
				// 每个报价最多尝试一颗承接星，只比较不超过原单星已验设备规模的工艺。
				if price.MachineCount <= 0 || price.MachineCount > peak {
					return nil, 0
				}
				for _, id := range vacant {
					if ctx.Err() != nil {
						break
					}
					available, sampled := vacantLand[id]
					if sampled && !available || !sampled && len(vacantLand) >= 4 {
						continue
					}
					drops, shortage := developmentCompactScopeForHost(req, world, book, price, id)
					if len(drops) == 0 || slices.Contains(drops, id) {
						continue
					}
					if !sampled {
						share, known := world.FactoryLandShare(ctx, id)
						available = known && share > 0 && share <= 1
						vacantLand[id] = available
					}
					if available {
						return drops, shortage
					}
				}
				return nil, 0
			})
			if err != nil {
				return nil, err
			}
		}
	}
	for i := range trials {
		trial := &trials[i]
		drop := map[int64]bool{}
		for _, id := range trial.Drops {
			drop[id] = true
		}
		// 已验工地上稳定块可沿用。原址被移除的块须由同一分配器在保留制造星或空闲承接星重新找位置。
		for id, host := range trial.Policy.moves {
			if drop[host] {
				delete(trial.Policy.moves, id)
			}
		}
		for _, site := range book.Planets {
			if !drop[site.PlanetID] && (site.Plan.MachineCount > 0 || vacantLand[site.PlanetID]) {
				trial.Policy.dryFactoryHosts = append(trial.Policy.dryFactoryHosts, site.PlanetID)
			}
		}
		slices.Sort(trial.Policy.dryFactoryHosts)
	}
	priorities := make(map[string]int, len(trials))
	for _, trial := range trials {
		priorities[trial.Process] = compactChangedBlocks(book, trial)
	}
	sort.SliceStable(trials, func(i, j int) bool {
		a, b := trials[i], trials[j]
		left, right := len(a.Drops)*priorities[b.Process], len(b.Drops)*priorities[a.Process]
		if left != right {
			return left > right
		}
		if len(a.Drops) != len(b.Drops) {
			return len(a.Drops) > len(b.Drops)
		}
		return a.connectedShortfall < b.connectedShortfall
	})
	return trials, nil
}

// compactChangedBlocks 估计保留星重新造厂的工作量。不把报价或旧工序当作新蓝图。
func compactChangedBlocks(book Result, trial developmentRecipeTrial) int {
	type recipe struct{ item, id int }
	next := map[recipe]bool{}
	for _, row := range trial.Base.Productions {
		next[recipe{row.MainItemID, row.RecipeID}] = true
	}
	dropped := map[int64]bool{}
	for _, id := range trial.Drops {
		dropped[id] = true
	}
	count := 0
	for _, site := range book.Planets {
		for _, row := range site.Plan.Productions {
			if dropped[site.PlanetID] || !next[recipe{row.MainItemID, row.RecipeID}] {
				count++
			}
		}
	}
	return max(1, count)
}

type compactDevelopmentCheckKey struct{}

// compactDevelopmentCheck 只在紧凑新工艺的快搜轮开启。原合同优先复用，最终实体验收不变。
func compactDevelopmentCheck(ctx context.Context) bool {
	active, _ := ctx.Value(compactDevelopmentCheckKey{}).(bool)
	return active
}

type developmentWorksiteFeedback func(Result, int64, error, map[int64]Planet, []int64)

// compactWorksiteTerms 核对换工艺后的最终合同仍交付原目标，且不会增加外供种类或越过光子限额。
func compactWorksiteTerms(req Request, prior, next Result) bool {
	if !expansionSameExternal(prior.Plan.ExternalInputItemIDs, next.Plan.ExternalInputItemIDs) ||
		req.Dyson.Mode == "external" && externalPhotonSupply(req.Dyson, next.Plan, next.External).ShortfallPerMinute > 0 {
		return false
	}
	rates := map[int]float64{}
	wants := map[int]float64{}
	for _, site := range next.Planets {
		for _, port := range site.Ports {
			if port.Kind == "delivery" {
				rates[port.ItemID] += port.RatePerMinute
			}
		}
	}
	for _, target := range req.Quant.Targets {
		wants[target.ItemID] += target.RatePerMinute
	}
	for _, product := range next.Plan.ByproductTargets {
		wants[product.ItemID] += product.RatePerMinute
	}
	for item, want := range wants {
		if got := rates[item]; !finite(got) || math.Abs(want-got) > quant.FlowTolerance(want, got) {
			return false
		}
	}
	return true
}

// tryCompactWorksites 用同一份已验工包修复当前紧凑候选。实装矿量仅约束本候选，不是行星上界。
func (seed *developmentSeed) tryCompactWorksites(ctx context.Context, world World, prior Result, trial developmentRecipeTrial, firstFast bool, validate Validator, progress func(Progress)) Result {
	policy := trial.Policy
	fast := firstFast
	for attempt := 0; attempt < 24 && ctx.Err() == nil; attempt++ {
		checked, updated := false, false
		check := context.WithValue(ctx, compactDevelopmentCheckKey{}, fast)
		next := seed.checkDevelopmentWorksites(check, world, prior, trial.Drops, policy, validate, progress,
			func(book Result, site int64, issue error, planets map[int64]Planet, buildable []int64) {
				checked = true
				if ctx.Err() == nil {
					policy, updated = compactWorksiteRepair(policy, book, site, issue, planets, buildable, fast)
				}
			})
		if next.Verified && ctx.Err() == nil {
			rememberCompactDevelopment(ctx, trial, next, !fast)
			return next
		}
		if !updated {
			// 只有进入实摆后，切换完整模板才会改变搜索。合同未闭合或报价退回时不再重算同一份。
			if !fast || !checked {
				break
			}
			// 不把快搜没找到当作实际容量不足；允许保留域仍走原完整模板。
			fast = false
		}
	}
	return Result{}
}

// compactWorksiteRepair 先闭合同一批实际接带退件，避免每颗工地都重新量化整个订单。
func compactWorksiteRepair(policy assignment, book Result, site int64, issue error, planets map[int64]Planet, buildable []int64, fast bool) (assignment, bool) {
	var batch *siteFeedbackBatch
	errors.As(issue, &batch)
	limits := maps.Clone(policy.sourceLimits)
	record := func(id int64, err error) {
		var source *SourcePlacementError
		if !errors.As(err, &source) || source.ItemID <= 0 || !finite(source.AvailableRatePerMinute) || source.AvailableRatePerMinute < 0 {
			return
		}
		key := resourceSite{id, source.ItemID}
		rate := source.AvailableRatePerMinute
		if old, set := limits[key]; set && !significant(old-rate) {
			return
		}
		if limits == nil {
			limits = map[resourceSite]float64{}
		}
		limits[key] = rate
	}
	record(site, issue)
	if batch != nil {
		for _, failed := range batch.others {
			record(failed.planetID, failed.err)
		}
	}
	if !maps.Equal(limits, policy.sourceLimits) {
		policy.sourceLimits = limits
		return policy, true
	}
	var placement *FactoryPlacementError
	var power *PowerLoadError
	if !fast || !errors.As(issue, &placement) && !errors.As(issue, &power) {
		return policy, false
	}
	if placement != nil && policy.fullSearch[site] == quickFactorySearch {
		policy.fullSearch = maps.Clone(policy.fullSearch)
		if policy.fullSearch == nil {
			policy.fullSearch = map[int64]factorySearchDepth{}
		}
		policy.fullSearch[site] = retryQuickFactorySearch
		return policy, true
	}
	if batch != nil {
		if next, ok := repairFactoryWorksites(policy, book, batch, planets, buildable); ok {
			return next, true
		}
	}
	return repairAssignment(policy, book, site, issue, planets, buildable)
}

type compactDevelopmentSite struct {
	id                    int64
	machines              float64
	connected, capacities map[int]float64
}

// developmentCompactScope 联合报价每种原料和制造负荷，不沿用旧普通工艺的矿场或厂区划分。
// 真实矿带和本星已摆台数优先。已知未开采矿量按小份额估算，不能视为开工上限或可施工承诺。
func developmentCompactScope(req Request, world World, book Result, price quant.Result) ([]int64, float64) {
	return developmentCompactScopeForHost(req, world, book, price, 0)
}

// developmentCompactScopeForHost 为一颗原工地计入待验证的制造位置。只返回缩域报价，不能用这个假设代替铺设和供能验证。
func developmentCompactScopeForHost(req Request, world World, book Result, price quant.Result, host int64) ([]int64, float64) {
	const siteResourceForecast = 0.25
	need := map[int]float64{}
	for _, r := range price.RawInputs {
		if !slices.Contains(price.ExternalInputItemIDs, r.ItemID) && finite(r.RatePerMinute) && significant(r.RatePerMinute) {
			need[r.ItemID] += r.RatePerMinute
		}
	}
	pool := newSourceConsolidationPool(req, world, book)
	bodies := map[int64]Planet{}
	for _, p := range world.Planets {
		if p.Buildable {
			bodies[p.ID] = p
		}
	}
	required := consolidationProtectedSites(req, book)
	req.Mining.CoveredVeins = max(1, req.Mining.CoveredVeins)
	items := slices.Sorted(maps.Keys(need))
	total := map[int]float64{}
	var sites []compactDevelopmentSite
	for _, p := range book.Planets {
		id := p.PlanetID
		body, ok := bodies[id]
		if !ok {
			return nil, 0
		}
		// 实际正在承担交付/仓储、光子或电力枢纽的工地不参与撤站。
		if p.Photons != nil || slices.ContainsFunc(p.Ports, func(x Port) bool {
			return x.Kind == "delivery" || x.Kind == "storage" || x.StorageItems > 0
		}) {
			required[id] = true
		}
		if p.Power != nil && (p.Power.ExternalGridMW > 0 || slices.ContainsFunc(p.Power.Sources, func(x PowerSource) bool {
			return x.PeerPlanetID != 0 || x.Mode == "charge" || x.Mode == "discharge" || x.SpherePowerMW > 0
		})) {
			required[id] = true
		}
		s := compactDevelopmentSite{id: id, machines: float64(p.Plan.MachineCount), connected: pool.connected[id], capacities: map[int]float64{}}
		if host == id {
			s.machines = max(s.machines, float64(price.MachineCount))
		}
		resources := body.Resources
		if world.CachedResources != nil {
			if data, known, found := world.CachedResources(id); known && found {
				resources = data
			}
		}
		for _, item := range items {
			s.capacities[item] = s.connected[item]
		}
		for _, r := range resources {
			w := need[r.ItemID]
			if !significant(w) {
				continue
			}
			v, unit, _ := resourceCapacity(req, r, w)
			if finite(v) && finite(unit) && significant(unit) {
				s.capacities[r.ItemID] = max(s.capacities[r.ItemID], v*siteResourceForecast)
			}
		}
		for _, item := range items {
			total[item] += s.capacities[item]
		}
		sites = append(sites, s)
	}
	sort.SliceStable(sites, func(i, j int) bool { return sites[i].id < sites[j].id })
	kept := map[int64]bool{}
	left := maps.Clone(need)
	machines := float64(price.MachineCount)
	apply := func(s compactDevelopmentSite, sign float64) {
		for _, item := range items {
			left[item] += sign * s.capacities[item]
		}
		machines += sign * s.machines
		kept[s.id] = sign < 0
	}
	for _, s := range sites {
		if required[s.id] {
			apply(s, -1)
		}
	}
	fits := func(s compactDevelopmentSite) bool {
		if machines+s.machines > 1e-6 {
			return false
		}
		for _, item := range items {
			if left[item]+s.capacities[item] > quant.FlowTolerance(need[item], need[item]) {
				return false
			}
		}
		return true
	}
	for !fits(compactDevelopmentSite{}) {
		best, bestScore := -1, 0.
		for i, s := range sites {
			if kept[s.id] {
				continue
			}
			score := min(max(0, machines), s.machines) / max(1, float64(price.MachineCount))
			for _, item := range items {
				score += min(max(0, left[item]), s.capacities[item]) / max(1, need[item]) * max(.6, need[item]/max(1, total[item]))
			}
			if score > bestScore+1e-12 {
				best, bestScore = i, score
			}
		}
		if best < 0 {
			return nil, 0
		}
		apply(sites[best], -1)
	}
	// 去掉合计充足后才发现的冗余候选，不移动玩家锁定星。先尝试少量制造块的工地。
	sort.SliceStable(sites, func(i, j int) bool { return sites[i].machines < sites[j].machines })
	for _, s := range sites {
		if kept[s.id] && !required[s.id] && fits(s) {
			apply(s, 1)
		}
	}
	var drops []int64
	shortage := 0.
	for _, s := range sites {
		if !kept[s.id] {
			drops = append(drops, s.id)
		}
	}
	for _, item := range items {
		connected := 0.
		for _, s := range sites {
			if kept[s.id] {
				connected += s.connected[item]
			}
		}
		shortage += max(0, need[item]-connected) / max(1, need[item])
	}
	slices.Sort(drops)
	return drops, shortage
}
