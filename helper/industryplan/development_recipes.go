package industryplan

import (
	"context"
	"maps"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/quant"
)

// developmentRecipeTrial 是同一订单的备用工艺、试撤站和交给原验收器的独立合同起点。
type developmentRecipeTrial struct {
	Request            Request
	Base               quant.Result
	Policy             assignment
	Drops              []int64
	Process            string
	QuotedRaw          []quant.ItemRate
	CoalSaved          float64
	connectedShortfall float64
	burden             processCost // 同一工艺对主单、发电自用和加工净交付的联合报价。
}

type developmentRecipeOption struct {
	name                 string
	product, recipe, ore int
	direct               bool
}

// developmentRecipeCandidates 比较固定目标、原工地域的独立与组合替代。
// submitted 的配方与外供属于用户约束；active 提供当前实际采用的其他工艺。报价只排序，不作实际产量或不可施工证明。
func developmentRecipeCandidates(ctx context.Context, submitted, active Request, world World, book Result) ([]developmentRecipeTrial, error) {
	return developmentRecipeTrials(ctx, submitted, active, world, book, developmentRecipeDrops)
}

// developmentRecipeTrials 共享相同用户锁、科技与外供边界，允许不同保留域策略消费同一组真实量化。
func developmentRecipeTrials(ctx context.Context, submitted, active Request, world World, book Result, scope func(Request, World, Result, quant.Result) ([]int64, float64)) ([]developmentRecipeTrial, error) {
	if !book.Verified || len(book.Planets) < 2 || world.RecipeUnlocked == nil || !enabled(active.EnableMining, true) ||
		!slices.Equal(submitted.Quant.Targets, active.Quant.Targets) {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dataset, err := quant.LoadVanillaDataset(active.Quant.Dataset)
	if err != nil {
		return nil, err
	}
	options := []developmentRecipeOption{
		{"kimberlite", expansionDiamondID, kimberliteRecipeID, kimberliteItemID, false},
		{"organic", organicCrystalID, organicCrystalRecipeID, organicCrystalID, true},
		{"fire-ice", expansionGrapheneID, expansionFireIceRecipeID, expansionFireIceItemID, false},
	}
	var available []developmentRecipeOption
	for _, option := range options {
		item, ore := dataset.ByID[option.product].Name, dataset.ByID[option.ore].Name
		if item == "" || ore == "" || !world.RecipeUnlocked(option.recipe) ||
			submitted.Quant.Scheme.ItemRecipeChoices[item] != 0 ||
			submitted.Quant.Settings.MineralizeList[item] || submitted.Quant.Settings.MineralizeList[ore] ||
			active.Quant.Settings.MineralizeList[item] || active.Quant.Settings.MineralizeList[ore] ||
			slices.Contains(book.Plan.ExternalInputItemIDs, option.ore) {
			continue
		}
		if option.recipe == expansionFireIceRecipeID && submitted.Quant.Scheme.ItemRecipeChoices[dataset.ByID[expansionHydrogenID].Name] != 0 {
			continue
		}
		if !slices.ContainsFunc(book.Plan.Productions, func(p quant.Production) bool {
			return p.MainItemID == option.product && (option.direct || p.RecipeID != option.recipe)
		}) {
			continue
		}
		if option.direct && !slices.Contains(active.Quant.Settings.DirectResourceItemIDs, option.product) ||
			!option.direct && developmentRecipeIndex(dataset, item, option.recipe) > 0 {
			available = append(available, option)
		}
	}
	var trials []developmentRecipeTrial
	for mask := 1; mask < 1<<len(available); mask++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req := active
		req.Quant.Scheme.ItemRecipeChoices = maps.Clone(active.Quant.Scheme.ItemRecipeChoices)
		if req.Quant.Scheme.ItemRecipeChoices == nil {
			req.Quant.Scheme.ItemRecipeChoices = map[string]int{}
		}
		req.Quant.Settings.DirectResourceItemIDs = slices.Clone(active.Quant.Settings.DirectResourceItemIDs)
		var chosen []developmentRecipeOption
		process := ""
		for i, option := range available {
			if mask&(1<<i) == 0 {
				continue
			}
			chosen = append(chosen, option)
			if process != "" {
				process += "+"
			}
			process += option.name
			if option.direct {
				req.Quant.Settings.DirectResourceItemIDs = append(req.Quant.Settings.DirectResourceItemIDs, option.product)
				delete(req.Quant.Scheme.ItemRecipeChoices, dataset.ByID[option.product].Name)
			} else {
				name := dataset.ByID[option.product].Name
				req.Quant.Scheme.ItemRecipeChoices[name] = developmentRecipeIndex(dataset, name, option.recipe)
				if cost := active.Quant.Scheme.CostWeight; option.recipe == expansionFireIceRecipeID && cost.Space == nil && cost.Power == 0 && len(cost.BuildingCost) == 0 && len(cost.ItemExtraCost) == 0 {
					req.Quant.Scheme.CostWeight.ItemExtraCost = map[string]quant.ItemCost{name: {OverflowCost: 10}}
				}
			}
		}
		req.Quant = req.Quant.WithUnlockedRecipes(world.RecipeUnlocked)
		base, err := quant.SolveForIndustry(ctx, req.Quant)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		price := base
		if len(book.EnergyNeeds) > 0 {
			q := req.Quant
			q.Targets = slices.Clone(q.Targets)
			for _, need := range book.EnergyNeeds {
				if finite(need.RatePerMinute) && significant(need.RatePerMinute) {
					q.Targets = append(q.Targets, quant.Target{ItemID: need.ItemID, RatePerMinute: need.RatePerMinute})
				}
			}
			price, err = quant.SolveForIndustry(ctx, q)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				continue
			}
		}
		if !expansionSameExternal(book.Plan.ExternalInputItemIDs, price.ExternalInputItemIDs) || !expansionSameExternal(book.Plan.ExternalInputItemIDs, base.ExternalInputItemIDs) ||
			!developmentSelectedRecipes(price, chosen) {
			continue
		}
		saved := recipeItemRate(book.Plan.RawInputs, coalItemID) - recipeItemRate(price.RawInputs, coalItemID)
		// 旧图包含配套燃料。只看主单会把删去燃料行误当成工艺节省。
		// 同台数下允许比较能同时减少原料或清运、且不增加另一项负担的既有报价。
		if !significant(saved) && price.MachineCount >= book.Plan.MachineCount {
			if price.MachineCount > book.Plan.MachineCount || price.PowerMW > book.Plan.PowerMW {
				continue
			}
			before, after := processBurden(book.Plan, book.Plan), processBurden(book.Plan, price)
			if after.lostProducts > 0 || after.addedExternal > 0 || after.surplusKinds > before.surplusKinds ||
				after.rawRate > before.rawRate || after.surplusRate > before.surplusRate {
				continue
			}
			if after.surplusKinds == before.surplusKinds && !significant(before.rawRate-after.rawRate) && !significant(before.surplusRate-after.surplusRate) {
				continue
			}
		}
		if status, _ := photonPrecondition(req, price); status != "" {
			continue
		}
		if req.Dyson.Mode == "external" && externalPhotonSupply(req.Dyson, price, nil).ShortfallPerMinute > 0 {
			continue
		}
		drops, shortage := scope(req, world, book, price)
		if len(drops) == 0 {
			continue
		}
		// 与普通首次施工同样切片。重新配方后的辅助燃料仍由原有 fuelQuantifier 结清。
		base, err = splitFactoryProductions(ctx, base, false)
		if err != nil {
			return nil, err
		}
		policy := expansionAssignment(book, base)
		policy.dryFactoryHosts = nil
		policy.sourceLimits = nil
		removed := map[int64]bool{}
		for _, id := range drops {
			removed[id] = true
			delete(policy.miningWitnesses, id)
		}
		for _, sources := range policy.surveyedMining {
			for id := range removed {
				delete(sources, id)
			}
		}
		for item, routes := range policy.preferredMiningRoutes {
			policy.preferredMiningRoutes[item] = slices.DeleteFunc(routes, func(r Route) bool { return removed[r.FromPlanetID] || removed[r.ToPlanetID] })
		}
		trials = append(trials, developmentRecipeTrial{req, base, policy, drops, process, slices.Clone(price.RawInputs), saved, shortage, processBurden(book.Plan, price)})
	}
	sort.SliceStable(trials, func(i, j int) bool {
		a, b := trials[i], trials[j]
		if len(a.Drops) != len(b.Drops) {
			return len(a.Drops) > len(b.Drops)
		}
		if a.connectedShortfall != b.connectedShortfall {
			return a.connectedShortfall < b.connectedShortfall
		}
		if byFlow := a.burden.compare(b.burden); byFlow != 0 {
			return byFlow < 0
		}
		if a.CoalSaved != b.CoalSaved {
			return a.CoalSaved > b.CoalSaved
		}
		return a.Process < b.Process
	})
	return trials, nil
}

func developmentRecipeIndex(data *quant.Dataset, name string, id int) int {
	return slices.IndexFunc(data.Choices[name], func(i int) bool { return data.Recipes[i].ID == id }) + 1
}

func developmentSelectedRecipes(q quant.Result, choices []developmentRecipeOption) bool {
	for _, choice := range choices {
		if !significant(recipeItemRate(q.RawInputs, choice.ore)) || slices.Contains(q.ExternalInputItemIDs, choice.ore) {
			return false
		}
		n := slices.ContainsFunc(q.Productions, func(p quant.Production) bool {
			return p.MainItemID == choice.product && (choice.direct || p.RecipeID == choice.recipe)
		})
		if n == choice.direct {
			return false
		}
	}
	return true
}

// developmentRecipeDrops 只计算原获选工地的资源箱；船队、岸线与共矿不会因这个估计而通过。
func developmentRecipeDrops(req Request, world World, book Result, price quant.Result) ([]int64, float64) {
	need := map[int]float64{}
	for _, x := range price.RawInputs {
		if !slices.Contains(price.ExternalInputItemIDs, x.ItemID) && finite(x.RatePerMinute) && significant(x.RatePerMinute) {
			need[x.ItemID] += x.RatePerMinute
		}
	}
	pool := newSourceConsolidationPool(req, world, book)
	geo, installed := map[int]float64{}, map[int]float64{}
	capacities := map[int64]map[int]float64{}
	known := map[int64]Planet{}
	for _, p := range world.Planets {
		if p.Buildable {
			known[p.ID] = p
		}
	}
	req.Mining.CoveredVeins = max(1, req.Mining.CoveredVeins)
	for _, site := range book.Planets {
		id := site.PlanetID
		p, ok := known[id]
		if !ok {
			continue
		}
		resources := p.Resources
		if world.CachedResources != nil {
			if cached, complete, found := world.CachedResources(id); complete && found {
				resources = cached
			}
		}
		caps := map[int]float64{}
		for item := range need {
			caps[item] = pool.connected[id][item]
		}
		for _, r := range resources {
			want := need[r.ItemID]
			if !significant(want) {
				continue
			}
			v, unit, _ := resourceCapacity(req, r, want)
			if finite(v) && finite(unit) && significant(unit) {
				caps[r.ItemID] = max(caps[r.ItemID], v)
			}
		}
		for item, rate := range caps {
			geo[item] += rate
			installed[item] += pool.connected[id][item]
		}
		capacities[id] = caps
	}
	fits := func(caps map[int]float64) bool {
		for item, rate := range need {
			have := geo[item] - caps[item]
			if have+quant.FlowTolerance(have, rate) < rate {
				return false
			}
		}
		return true
	}
	if !fits(nil) {
		return nil, 0
	}
	var drops []int64
	for len(drops)+1 < len(book.Planets) {
		chosen := int64(0)
		bestCost := math.Inf(1)
		for id, ok := range pool.eligible {
			if !ok || !fits(capacities[id]) {
				continue
			}
			cost := 0.
			for _, item := range slices.Sorted(maps.Keys(need)) {
				rate := need[item]
				cost += capacities[id][item] / max(1, geo[item]-rate)
			}
			if cost < bestCost-1e-12 || math.Abs(cost-bestCost) <= 1e-12 && (chosen == 0 || id < chosen) {
				bestCost, chosen = cost, id
			}
		}
		if chosen == 0 {
			break
		}
		drops = append(drops, chosen)
		delete(pool.eligible, chosen)
		for item, rate := range capacities[chosen] {
			geo[item] -= rate
			installed[item] -= pool.connected[chosen][item]
		}
	}
	shortage := 0.
	for item, rate := range need {
		shortage += max(0, rate-installed[item]) / rate
	}
	return drops, shortage
}
