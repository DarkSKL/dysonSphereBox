package industryplan

// 职责：按同一固定星域比较可燃冰联产。边界：预报价和矿源普查不代表已施工，保留原工艺完整后备。

import (
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

const (
	expansionFireIceItemID   = 1011
	expansionFireIceRecipeID = 32
	expansionGrapheneID      = 1123
	expansionHydrogenID      = 1120
	expansionDiamondID       = 1112
)

func usesExpansionFireIce(book Result) bool {
	return book.Verified && fireIceProductionQuote(book.Plan)
}

// fireIceProductionQuote 检查量化账的配方和原料来源，不表达施工状态。
func fireIceProductionQuote(plan quant.Result) bool {
	return significant(recipeItemRate(plan.RawInputs, expansionFireIceItemID)) &&
		!slices.Contains(plan.ExternalInputItemIDs, expansionFireIceItemID) &&
		slices.ContainsFunc(plan.Productions, func(row quant.Production) bool {
			return row.RecipeID == expansionFireIceRecipeID && row.MainItemID == expansionGrapheneID
		})
}

func combinedFireIceQuote(plan quant.Result) bool {
	return fireIceProductionQuote(plan) &&
		significant(recipeItemRate(plan.RawInputs, organicCrystalID)) &&
		!slices.Contains(plan.ExternalInputItemIDs, organicCrystalID) &&
		slices.ContainsFunc(plan.Productions, func(row quant.Production) bool { return row.RecipeID == kimberliteRecipeID }) &&
		!slices.ContainsFunc(plan.Productions, func(row quant.Production) bool { return row.MainItemID == organicCrystalID })
}

// expansionProcessChanged 只依据实际已验工艺识别切换；一次失败或同工艺成功不会使旧区间失效。
func expansionProcessChanged(before, after Result) bool {
	return before.Verified && after.Verified &&
		(usesExpansionKimberlite(before) != usesExpansionKimberlite(after) ||
			usesExpansionOrganic(before) != usesExpansionOrganic(after) ||
			usesExpansionFireIce(before) != usesExpansionFireIce(after))
}

// preferExpansionFireIce 只用同档已经接通的煤决定试排次序，不用独立矿区最大值代替联合回执。
func preferExpansionFireIce(best Result, growth float64) bool {
	if usesExpansionFireIce(best) {
		return true
	}
	if !usesExpansionOrganic(best) || !usesExpansionKimberlite(best) || !finite(growth) || growth <= 1 {
		return false
	}
	coal := recipeItemRate(best.Plan.RawInputs, coalItemID)
	var connected float64
	for _, site := range best.Planets {
		rate, known := best.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		if !known && slices.ContainsFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID && significant(m.RatePerMinute) }) {
			return false
		}
		connected += rate
	}
	return significant(coal) && significant(connected) && coal*growth-connected > quant.FlowTolerance(coal*growth, connected)
}

// expansionFireIceRequest 保留已验金伯利与晶体，试用可燃冰生产石墨烯。只让上档燃料参与预报价，整星再结算真实燃料。
func expansionFireIceRequest(ctx context.Context, req Request, fixed World, best Result, growth float64, progress func(Progress)) (Request, bool, error) {
	if !preferExpansionFireIce(best, growth) {
		return req, false, nil
	}
	trial, _, ok, err := prepareExpansionFireIce(ctx, req, fixed, best, growth, true, progress)
	return trial, ok, err
}

// prepareExpansionFireIce 会先准确报价，选中候选时再核对本域三种稀矿。尚未执行任何实体施工。
func prepareExpansionFireIce(ctx context.Context, req Request, fixed World, best Result, growth float64, checkSources bool, progress func(Progress)) (Request, quant.Result, bool, error) {
	if !best.Verified || !finite(growth) || growth <= 0 || req.Preference != "construction" || !enabled(req.EnableMining, true) ||
		fixed.RecipeUnlocked == nil || !fixed.RecipeUnlocked(expansionFireIceRecipeID) ||
		!fixed.RecipeUnlocked(kimberliteRecipeID) || !fixed.RecipeUnlocked(organicCrystalRecipeID) {
		return req, quant.Result{}, false, nil
	}
	data, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return req, quant.Result{}, false, err
	}
	graphene, ice, diamond, crystal, hydrogen := data.ByID[expansionGrapheneID].Name, data.ByID[expansionFireIceItemID].Name,
		data.ByID[expansionDiamondID].Name, data.ByID[organicCrystalID].Name, data.ByID[expansionHydrogenID].Name
	choice := func(name string, recipe int) int {
		return slices.IndexFunc(data.Choices[name], func(i int) bool { return data.Recipes[i].ID == recipe }) + 1
	}
	iceChoice, diamondChoice := choice(graphene, expansionFireIceRecipeID), choice(diamond, kimberliteRecipeID)
	original := req.Quant.Scheme.ItemRecipeChoices
	if iceChoice == 0 || diamondChoice == 0 || original[graphene] != 0 || original[hydrogen] != 0 || original[crystal] != 0 ||
		original[diamond] != 0 && original[diamond] != diamondChoice {
		return req, quant.Result{}, false, nil
	}
	for _, item := range []string{graphene, ice, diamond, crystal, data.ByID[kimberliteItemID].Name} {
		if req.Quant.Settings.MineralizeList[item] {
			return req, quant.Result{}, false, nil
		}
	}
	baseReq := req
	baseReq.Quant.Scheme.ItemRecipeChoices = make(map[string]int, len(original)+2)
	maps.Copy(baseReq.Quant.Scheme.ItemRecipeChoices, original)
	baseReq.Quant.Scheme.ItemRecipeChoices[diamond] = diamondChoice
	if !slices.Contains(baseReq.Quant.Settings.DirectResourceItemIDs, organicCrystalID) {
		baseReq.Quant.Settings.DirectResourceItemIDs = append(slices.Clone(req.Quant.Settings.DirectResourceItemIDs), organicCrystalID)
	}
	baseReq, _, err = normalize(baseReq)
	if err != nil {
		return req, quant.Result{}, false, err
	}
	planets, ids, _, err := validateWorld(baseReq, fixed)
	if err != nil {
		return req, quant.Result{}, false, err
	}
	baseReq = planningDefaults(baseReq, planets, fixed.ResolveResources != nil)
	trial := baseReq
	trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(baseReq.Quant.Scheme.ItemRecipeChoices)
	trial.Quant.Scheme.ItemRecipeChoices[graphene] = iceChoice
	if cost := req.Quant.Scheme.CostWeight; cost.Space == nil && cost.Power == 0 && len(cost.BuildingCost) == 0 && len(cost.ItemExtraCost) == 0 {
		trial.Quant.Scheme.CostWeight.ItemExtraCost = map[string]quant.ItemCost{graphene: {OverflowCost: 10}}
	}
	// 只返回玩家目标。燃料在两个报价中相同，不能作为玩家附带交付。
	quote := func(variant Request) (quant.Result, error) {
		q := variant.Quant.WithUnlockedRecipes(fixed.RecipeUnlocked)
		q.Targets = slices.Clone(q.Targets)
		for _, fuel := range best.EnergyNeeds {
			if rate := fuel.RatePerMinute * growth; finite(rate) && significant(rate) {
				q.Targets = append(q.Targets, quant.Target{ItemID: fuel.ItemID, RatePerMinute: rate})
			}
		}
		return quant.SolveForIndustry(ctx, q)
	}
	base, err := quote(baseReq)
	if err != nil {
		return req, quant.Result{}, false, err
	}
	next, err := quote(trial)
	if err != nil {
		return req, quant.Result{}, false, err
	}
	if !combinedFireIceQuote(next) ||
		!expansionSameExternal(base.ExternalInputItemIDs, next.ExternalInputItemIDs) ||
		!significant(recipeItemRate(base.RawInputs, coalItemID)-recipeItemRate(next.RawInputs, coalItemID)) {
		return req, quant.Result{}, false, nil
	}
	if status, _ := photonPrecondition(trial, next); status != "" {
		return req, quant.Result{}, false, nil
	}
	if trial.Dyson.Mode == "external" && externalPhotonSupply(trial.Dyson, next, nil).ShortfallPerMinute > 0 {
		return req, quant.Result{}, false, nil
	}
	if !checkSources {
		return trial, next, true, nil
	}
	wanted := []int{expansionFireIceItemID}
	if !usesExpansionOrganic(best) || !usesExpansionKimberlite(best) {
		wanted = append(wanted, organicCrystalID, kimberliteItemID)
	}
	probe := quant.Result{Dataset: next.Dataset}
	for _, id := range wanted {
		if need := recipeItemRate(next.RawInputs, id); significant(need) {
			probe.RawInputs = append(probe.RawInputs, quant.ItemRate{ItemID: id, RatePerMinute: need})
		}
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	if _, _, err := resolveCandidateResources(ctx, trial, fixed, probe, planets, ids, len(ids), progress); err != nil {
		return req, quant.Result{}, false, err
	}
	for _, need := range probe.RawInputs {
		var available float64
		for _, id := range ids {
			p := planets[id]
			if !p.Buildable {
				continue
			}
			for _, res := range p.Resources {
				if res.ItemID == need.ItemID && res.Kind == "solid" && (res.Source == "saved" || res.Source == "generated") {
					rate, _, _ := resourceCapacity(trial, res, need.RatePerMinute)
					available += rate
				}
			}
		}
		if available+quant.FlowTolerance(available, need.RatePerMinute) < need.RatePerMinute {
			return req, next, false, nil
		}
	}
	return trial, next, true, nil
}

func expansionSameExternal(a, b []int) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// expansionLayoutTrial 在当前已验双替代煤吃紧时先比较可燃冰，失败仍完整重试旧工艺。
func expansionLayoutTrial(ctx context.Context, req Request, fixed World, best Result, growth float64, progress func(Progress), run func(Request) (Result, error)) (Result, bool, error) {
	trial, offered, quoteErr := expansionFireIceRequest(ctx, req, fixed, best, growth, progress)
	var ice Result
	if ctx.Err() != nil {
		return ice, false, ctx.Err()
	}
	uncertain := quoteErr != nil
	if offered {
		traceExpansionProcess(progress, "process-trial", "fire-ice")
		attempt, err := run(trial)
		if ctx.Err() != nil {
			return attempt, false, ctx.Err()
		}
		if err == nil && attempt.Verified && combinedFireIceQuote(attempt.Plan) {
			markVerifiedFireIce(progress, &attempt)
			return attempt, usesExpansionKimberlite(attempt), nil
		}
		uncertain = err != nil || attempt.Verified || !expansionCanSetUpper(attempt)
		ice = attempt
	}
	original, kimberlite, err := expansionExistingLayoutTrial(ctx, req, fixed, best, growth, progress, run)
	if err != nil || original.Verified || !uncertain || !expansionCanSetUpper(original) {
		return original, kimberlite, err
	}
	// 原工艺的确定失败不能代替仍未决的可燃冰。
	ice.Verified, ice.Status, ice.LimitStage = false, "search_limited", "expansion-fire-ice"
	return ice, false, nil
}
