package industryplan

// 文件职责：在充分开发的冻结星域比较天然有机晶体直采。
// 使用：煤紧张或延续已经核验的直采订单时；边界：物料、光子、接矿、航运与建造最终由同档完整核验。

import (
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

const (
	organicCrystalID       = 1117
	organicCrystalRecipeID = 25
	organicVerifiedMessage = "充分开发在已选星域直接采集天然有机晶体，原料、外供、物流及施工均已核验。"
)

// usesExpansionOrganic 只认可已验账本中的天然矿源，不把人工外供或其他配方视作已采。
func usesExpansionOrganic(book Result) bool {
	return book.Verified && significant(recipeItemRate(book.Plan.RawInputs, organicCrystalID)) &&
		!slices.Contains(book.Plan.ExternalInputItemIDs, organicCrystalID) &&
		!slices.ContainsFunc(book.Plan.Productions, func(row quant.Production) bool { return row.MainItemID == organicCrystalID })
}

// expansionOrganicBridge 首次验成天然晶体后按新工艺整单的实接固矿余量试下一档。远档仍在队列中。
func expansionOrganicBridge(book Result, low, wide float64) float64 {
	if !book.Verified || len(book.Planets) < 2 || !(low >= 1 && wide > low) {
		return 0
	}
	// 只有新开晶体矿场的实际出带已覆盖合同，才使用这次整星采集回执选择步幅。
	var required, connected float64
	for _, site := range book.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == organicCrystalID && mine.Kind == "solid" {
				required += mine.RatePerMinute
			}
		}
		connected += book.Actuals[site.PlanetID].ConnectedMining[organicCrystalID]
	}
	if !significant(required) || connected+quant.FlowTolerance(connected, required) < required {
		return 0
	}
	near := low * max(expansionTolerance, expansionProbe(book))
	if wide <= near*expansionTolerance {
		return 0
	}
	return near
}

// preferOrganicForJointCoal 仅以已验原工艺的联合实接和同域煤源退件调整先后，不否决原工艺。
func preferOrganicForJointCoal(ctx context.Context, best Result, growth float64) bool {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if !best.Verified || !usesExpansionKimberlite(best) || evidence == nil || len(evidence.failed) == 0 ||
		!finite(growth) || growth <= 1 {
		return false
	}
	var demand, connected float64
	var siteRejected bool
	for _, site := range best.Planets {
		var siteDemand float64
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID {
				siteDemand += mine.RatePerMinute
			}
		}
		rate, known := best.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		if significant(siteDemand) && !known {
			return false
		}
		demand += siteDemand
		connected += rate
		siteRejected = siteRejected || significant(evidence.failed[site.PlanetID])
	}
	// 只比较上档同一份已验合同；跨次勘查的逐星最大值不代表可一起建设。
	return siteRejected && significant(demand) && connected+quant.FlowTolerance(connected, demand) >= demand &&
		significant(demand*growth-connected)
}

// expansionOrganicRequest 保守准入一条合规备选；矿目预算只决定是否试摆，不视为可施工容量。
func expansionOrganicRequest(ctx context.Context, req Request, fixed World, best Result, progress func(Progress)) (Request, bool, error) {
	if !best.Verified || req.Preference != "construction" || !enabled(req.EnableMining, true) ||
		fixed.RecipeUnlocked == nil || !fixed.RecipeUnlocked(organicCrystalRecipeID) ||
		slices.Contains(req.Quant.Settings.DirectResourceItemIDs, organicCrystalID) {
		return req, false, nil
	}
	dataset, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return req, false, err
	}
	crystal := dataset.ByID[organicCrystalID].Name
	if req.Quant.Scheme.ItemRecipeChoices[crystal] != 0 || req.Quant.Settings.MineralizeList[crystal] {
		return req, false, nil
	}
	// 已验金伯利和直采是正交选择；只继承未锁定的旧实物配方。
	trial := req
	diamond := dataset.ByID[1112].Name
	if usesExpansionKimberlite(best) && fixed.RecipeUnlocked(kimberliteRecipeID) &&
		req.Quant.Scheme.ItemRecipeChoices[diamond] == 0 && !req.Quant.Settings.MineralizeList[diamond] &&
		!req.Quant.Settings.MineralizeList[dataset.ByID[kimberliteItemID].Name] {
		choice := slices.IndexFunc(dataset.Choices[diamond], func(i int) bool { return dataset.Recipes[i].ID == kimberliteRecipeID })
		if choice >= 0 {
			trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(req.Quant.Scheme.ItemRecipeChoices)
			if trial.Quant.Scheme.ItemRecipeChoices == nil {
				trial.Quant.Scheme.ItemRecipeChoices = map[string]int{}
			}
			trial.Quant.Scheme.ItemRecipeChoices[diamond] = choice + 1
		}
	}
	normalized, _, err := normalize(trial)
	if err != nil {
		return req, false, err
	}
	planets, ids, _, err := validateWorld(normalized, fixed)
	if err != nil {
		return req, false, err
	}
	ordinary := planningDefaults(normalized, planets, fixed.ResolveResources != nil)
	ordinary.Quant = ordinary.Quant.WithUnlockedRecipes(fixed.RecipeUnlocked)
	base, err := quant.SolveForIndustry(ctx, ordinary.Quant)
	if err != nil || !slices.ContainsFunc(base.Productions, func(row quant.Production) bool { return row.RecipeID == organicCrystalRecipeID }) {
		return req, false, ctx.Err()
	}
	trial.Quant.Settings.DirectResourceItemIDs = append(slices.Clone(req.Quant.Settings.DirectResourceItemIDs), organicCrystalID)
	ordinary.Quant.Settings.DirectResourceItemIDs = append(slices.Clone(ordinary.Quant.Settings.DirectResourceItemIDs), organicCrystalID)
	next, err := quant.SolveForIndustry(ctx, ordinary.Quant)
	if err != nil || !slices.Equal(next.ExternalInputItemIDs, base.ExternalInputItemIDs) ||
		!significant(recipeItemRate(base.RawInputs, coalItemID)-recipeItemRate(next.RawInputs, coalItemID)) ||
		next.MachineCount > base.MachineCount || next.PowerMW > base.PowerMW {
		return req, false, ctx.Err()
	}
	if status, _ := photonPrecondition(ordinary, next); status != "" {
		return req, false, nil
	}
	if ordinary.Dyson.Mode == "external" && externalPhotonSupply(ordinary.Dyson, next, nil).ShortfallPerMinute > 0 {
		// 初筛保守保留原工艺，不把本分支的光子差额当成该倍率不可行。
		return req, false, nil
	}
	need := recipeItemRate(next.RawInputs, organicCrystalID)
	if !significant(need) {
		return req, false, nil
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	probe := quant.Result{Dataset: next.Dataset, RawInputs: []quant.ItemRate{{ItemID: organicCrystalID, RatePerMinute: need}}}
	if _, _, err := resolveCandidateResources(ctx, ordinary, fixed, probe, planets, ids, len(ids), progress); err != nil {
		return req, false, err
	}
	available := 0.0
	for _, id := range ids {
		p := planets[id]
		if !p.Buildable {
			continue
		}
		for _, r := range p.Resources {
			if r.ItemID == organicCrystalID && r.Kind == "solid" && (r.Source == "saved" || r.Source == "generated") {
				rate, _, _ := resourceCapacity(ordinary, r, need)
				available += rate
			}
		}
	}
	return trial, available+quant.FlowTolerance(available, need) >= need, nil
}
