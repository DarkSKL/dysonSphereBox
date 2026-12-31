package industryplan

// 文件职责：在已验星域煤源吃紧时比较备用金刚石工艺；使用：充分开发倍率试算；边界：不替换基础订单或玩家锁定配方。

import (
	"context"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// expansionKimberliteOpening 以原域已接其它固矿的最小余量排一个优先档；它只决定顺序，不担保油水、煤、船队或工地。
func expansionKimberliteOpening(ctx context.Context, req Request, fixed World, best Result, ordinary float64, progress func(Progress)) (float64, error) {
	if ordinary >= 2 || len(best.Planets) < 2 || req.Mining.FacilityID != 2316 || !req.Mining.MaximizeOutput ||
		fixed.RecipeUnlocked == nil || !fixed.RecipeUnlocked(kimberliteRecipeID) || req.Quant.Scheme.ItemRecipeChoices["金刚石"] != 0 {
		return 0, nil
	}
	demand, connected := map[int]float64{}, map[int]float64{}
	for _, site := range best.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID != coalItemID && mine.Kind == "solid" {
				demand[mine.ItemID] += mine.RatePerMinute
				connected[mine.ItemID] += best.Actuals[site.PlanetID].ConnectedMining[mine.ItemID]
			}
		}
	}
	if len(demand) == 0 {
		return 0, nil
	}
	// 只踩扩产原有的放大梯级。首次基础探测较窄时，也允许跳过中间两级；实际其它固矿余量仍取最小值。
	factor := max(1+4*expansionInitialStep, 2*ordinary-1)
	for item, rate := range demand {
		if significant(rate) {
			factor = min(factor, connected[item]/rate)
		}
	}
	factor = math.Floor(factor/expansionInitialStep) * expansionInitialStep
	if factor <= ordinary || !expansionCoalPressure(ctx, best, Result{}, factor) {
		return 0, nil
	}
	trial := req
	trial.Quant.Targets = slices.Clone(req.Quant.Targets)
	for i := range trial.Quant.Targets {
		trial.Quant.Targets[i].RatePerMinute *= factor
	}
	if _, ok, err := expansionKimberliteRequest(ctx, trial, fixed, progress); ok || err != nil {
		return factor, err
	}
	return 0, nil
}

const (
	kimberliteItemID          = 1012
	kimberliteRecipeID        = 61
	kimberliteVerifiedMessage = "充分开发在已选星域改用金伯利矿生产金刚石，原料、物流与施工均已核验。"
)

// expansionCoalPressure 只用上档已接煤、实查矿线及本档缺额安排备选，不把未接煤视作不可开采。
func expansionCoalPressure(ctx context.Context, best Result, next Result, growth float64) bool {
	for _, gap := range next.ResourceGaps {
		if gap.ItemID == coalItemID && significant(gap.ShortfallPerMinute) {
			return true
		}
	}
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if next.Status != "" && evidence != nil && len(evidence.failed) > 0 {
		return true // 独立勘查额度不能掩盖真实联合采矿已经出现的退件。
	}
	var required, connected float64
	for _, site := range best.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID {
				required += mine.RatePerMinute
			}
		}
		rate := best.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		if evidence != nil {
			rate = max(rate, evidence.checked[site.PlanetID], evidence.scouted[site.PlanetID])
		}
		connected += rate
	}
	return significant(required) && connected+quant.FlowTolerance(connected, required) >= required &&
		significant(required*growth-connected)
}

// expansionKimberliteCoalBridge 在同工艺远档超过已查煤余量时插入一个可复核的中档，远档仍保留。
func expansionKimberliteCoalBridge(ctx context.Context, best Result, low, wide float64) float64 {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || low <= 0 || wide <= low*expansionTolerance || !usesExpansionKimberlite(best) {
		return 0
	}
	var demanded, installed, observed float64
	for _, site := range best.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID && mine.Kind == "solid" {
				demanded += mine.RatePerMinute
			}
		}
		rate := best.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		installed += rate
		observed += max(rate, evidence.checked[site.PlanetID], evidence.scouted[site.PlanetID])
	}
	middle := low + (wide-low)/2
	if significant(demanded) && installed+quant.FlowTolerance(installed, demanded) >= demanded &&
		observed >= demanded*middle/low && observed < demanded*wide/low {
		return middle
	}
	return 0
}

// expansionKimberliteRequest 只返回能减煤且在原域找到金伯利矿的备选；几何、物流和配电仍由正式试算验证。
func expansionKimberliteRequest(ctx context.Context, req Request, fixed World, progress func(Progress)) (Request, bool, error) {
	if fixed.RecipeUnlocked == nil || !fixed.RecipeUnlocked(kimberliteRecipeID) || req.Preference != "construction" || !enabled(req.EnableMining, true) {
		return req, false, nil
	}
	dataset, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return req, false, err
	}
	diamond, ore := dataset.ByID[1112].Name, dataset.ByID[kimberliteItemID].Name
	if req.Quant.Scheme.ItemRecipeChoices[diamond] != 0 || req.Quant.Settings.MineralizeList[diamond] || req.Quant.Settings.MineralizeList[ore] {
		return req, false, nil
	}
	choice := slices.IndexFunc(dataset.Choices[diamond], func(index int) bool { return dataset.Recipes[index].ID == kimberliteRecipeID })
	if choice < 0 {
		return req, false, nil
	}
	normalized, _, err := normalize(req)
	if err != nil {
		return req, false, err
	}
	planets, ids, _, err := validateWorld(normalized, fixed)
	if err != nil {
		return req, false, err
	}
	ordinary := planningDefaults(normalized, planets, fixed.ResolveResources != nil)
	base, err := quant.SolveForIndustry(ctx, ordinary.Quant)
	if err != nil {
		return req, false, err
	}
	if !slices.ContainsFunc(base.Productions, func(row quant.Production) bool { return row.MainItemID == 1112 && row.RecipeID != kimberliteRecipeID }) {
		return req, false, nil
	}
	trial := req
	trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(req.Quant.Scheme.ItemRecipeChoices)
	if trial.Quant.Scheme.ItemRecipeChoices == nil {
		trial.Quant.Scheme.ItemRecipeChoices = map[string]int{}
	}
	trial.Quant.Scheme.ItemRecipeChoices[diamond] = choice + 1
	ordinary.Quant.Scheme.ItemRecipeChoices = trial.Quant.Scheme.ItemRecipeChoices
	next, err := quant.SolveForIndustry(ctx, ordinary.Quant)
	if err != nil || recipeItemRate(next.RawInputs, coalItemID) >= recipeItemRate(base.RawInputs, coalItemID) ||
		!slices.Equal(next.ExternalInputItemIDs, base.ExternalInputItemIDs) {
		return req, false, ctx.Err()
	}
	need := recipeItemRate(next.RawInputs, kimberliteItemID)
	if !significant(need) {
		return req, false, nil
	}
	// 只在底档已选域查这种矿，停在已查矿速足以安排正式试算时，不另扫全图。
	probe := quant.Result{Dataset: next.Dataset, RawInputs: []quant.ItemRate{{ItemID: kimberliteItemID, RatePerMinute: need}}}
	if progress == nil {
		progress = func(Progress) {}
	}
	if _, _, err := resolveCandidateResources(ctx, ordinary, fixed, probe, planets, ids, len(ids), progress); err != nil {
		return req, false, err
	}
	var known float64
	for _, id := range ids {
		planet := planets[id]
		if !planet.Buildable {
			continue
		}
		for _, resource := range planet.Resources {
			if resource.ItemID == kimberliteItemID && resource.Kind == "solid" && (resource.Source == "saved" || resource.Source == "generated") {
				rate, _, _ := resourceCapacity(ordinary, resource, need)
				known += rate
			}
		}
	}
	return trial, known+quant.FlowTolerance(known, need) >= need, nil
}

// usesExpansionKimberlite 识别上档实物所用的工艺，不改写玩家传入的配方设置。
func usesExpansionKimberlite(book Result) bool {
	return slices.ContainsFunc(book.Plan.Productions, func(row quant.Production) bool { return row.RecipeID == kimberliteRecipeID })
}

// expansionExistingLayoutTrial 保留天然晶体、金伯利及原工艺的完整候选序列。
func expansionExistingLayoutTrial(ctx context.Context, req Request, fixed World, best Result, growth float64, progress func(Progress), run func(Request) (Result, error)) (Result, bool, error) {
	var organic Result
	var uncertain, offered bool
	var postponed *Request
	runOrganic := func(trial Request) (Result, bool, error) {
		traceExpansionProcess(progress, "process-trial", "organic")
		attempt, err := run(trial)
		organic = attempt
		if err == nil && organic.Verified {
			traceExpansionProcess(progress, "process-verified", "organic")
			organic.Warnings = append(organic.Warnings, organicVerifiedMessage)
			return organic, usesExpansionKimberlite(organic), nil
		}
		if err != nil {
			organic.Verified = false
		}
		uncertain = err != nil || !expansionCanSetUpper(organic)
		return organic, false, ctx.Err()
	}
	tryOrganic := func(allowYield bool) (Result, bool, error) {
		offered = true
		trial, available, err := expansionOrganicRequest(ctx, req, fixed, best, progress)
		if err != nil {
			uncertain = true
			return Result{}, false, ctx.Err()
		}
		if !available {
			return Result{}, false, nil
		}
		if allowYield && !usesExpansionOrganic(best) && fixed.CheckSourceSites != nil {
			// 仅首次改工艺的推测试排可让步，上一档已验直采与后置完整试算均走原流程。
			pending := trial
			trial.organicOpeningSurvey = &organicOpeningSurvey{}
			result, kimberlite, err := runOrganic(trial)
			if trial.organicOpeningSurvey.yielded && ctx.Err() == nil {
				traceExpansionProcess(progress, "process-fallback", "organic-joint-stalled")
				postponed = &pending
				return Result{}, false, nil
			}
			return result, kimberlite, err
		}
		return runOrganic(trial)
	}
	if usesExpansionOrganic(best) || preferOrganicForJointCoal(ctx, best, growth) || expansionCoalPressure(ctx, best, Result{}, growth) {
		if result, kimberlite, err := tryOrganic(true); result.Verified || err != nil {
			return result, kimberlite, err
		}
	}
	ordinary, kimberlite, err := expansionDiamondLayoutTrial(ctx, req, fixed, best, growth, progress, run)
	if err != nil || ordinary.Verified {
		return ordinary, kimberlite, err
	}
	if !offered && expansionCoalPressure(ctx, best, ordinary, growth) {
		if result, kimberlite, err := tryOrganic(false); result.Verified || err != nil {
			return result, kimberlite, err
		}
	}
	if postponed != nil {
		// 原工艺均未验成才恢复无让步限制的新工艺，不能把先行探测的取消当硬失败。
		if result, kimberlite, err := runOrganic(*postponed); result.Verified || err != nil {
			return result, kimberlite, err
		}
	}
	if uncertain && expansionCanSetUpper(ordinary) {
		if organic.Status == "" {
			organic.Status, organic.LimitStage = "search_limited", "expansion-organic"
		}
		return organic, false, nil
	}
	return ordinary, kimberlite, nil
}

// expansionDiamondLayoutTrial 保留原工艺与金伯利后备。
func expansionDiamondLayoutTrial(ctx context.Context, req Request, fixed World, best Result, growth float64, progress func(Progress), run func(Request) (Result, error)) (Result, bool, error) {
	priorKimberlite := usesExpansionKimberlite(best)
	runOriginal := func() (Result, error) {
		traceExpansionProcess(progress, "process-trial", "original")
		result, err := run(req)
		if err == nil && result.Verified {
			traceExpansionProcess(progress, "process-verified", "original")
		}
		return result, err
	}
	var original Result
	var originalRan bool
	if !priorKimberlite && !expansionCoalPressure(ctx, best, Result{}, growth) {
		var err error
		original, err = runOriginal()
		originalRan = true
		if err != nil || original.Verified || !expansionCoalPressure(ctx, best, original, growth) {
			return original, false, err
		}
	}
	trial, available, err := expansionKimberliteRequest(ctx, req, fixed, progress)
	if ctx.Err() != nil {
		return original, false, err
	}
	var alternative Result
	offered := trial.Quant.Scheme.ItemRecipeChoices["金刚石"] != req.Quant.Scheme.ItemRecipeChoices["金刚石"]
	uncertain := err != nil || priorKimberlite && offered && !available
	if available {
		traceExpansionProcess(progress, "process-trial", "kimberlite")
		alternative, err = run(trial)
		if ctx.Err() != nil {
			return alternative, true, err
		}
		if err == nil && alternative.Verified {
			traceExpansionProcess(progress, "process-verified", "kimberlite")
			alternative.Warnings = append(alternative.Warnings, kimberliteVerifiedMessage)
			return alternative, true, nil
		}
		uncertain = err != nil || !expansionCanSetUpper(alternative)
	}
	err = nil
	if !originalRan {
		original, err = runOriginal()
	}
	if err == nil && !original.Verified && uncertain && expansionCanSetUpper(original) {
		if alternative.Status == "" {
			alternative.Status, alternative.LimitStage = "search_limited", "expansion-kimberlite"
		}
		return alternative, false, nil
	}
	return original, false, err
}
