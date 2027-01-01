package industryplan

// 文件职责：补齐依赖存档矿源与规划偏好的量化默认值；使用：世界校验后、首次量化前；边界：显式配方、外供和已有权重始终优先。

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

const energyRecipeWeight = 10

// unsupportedInputs 阻止未受支持的工序静默退化为外供，保留量化器给出的设施名称及玩家可采取的操作。
func unsupportedInputs(base quant.Result) Result {
	warnings := slices.Clone(base.Warnings)
	for _, input := range base.UnsupportedInputs {
		warnings = append(warnings, fmt.Sprintf("%s 的所选生产设施暂不支持生成蓝图，缺口为 %g 件/分钟。请更换配方或明确将该物品加入持续外供。", input.Name, input.RatePerMinute))
	}
	return Result{Status: "infeasible", Plan: base, Warnings: warnings}
}

// primaryOpening 职责：保留主单选定的配方与量化；使用：预览和正式加工复用；边界：不计算额外加工。
type primaryOpening struct {
	scheme quant.Scheme
	plan   quant.Result
	// 开局替代记录供正式分工使用：裂解须警示启动条件，供给不足时允许施工回退。
	replaced, cracking, photonFallback bool
}

// quantifyPrimaryOpening 职责：独立选定主单自动配方与可用光子档；使用：预览和正式加工前；
// 边界：先确定主单，不能用加工后的机数、耗电和余料回头选择自动配方。
func quantifyPrimaryOpening(ctx context.Context, req Request, world World) (primaryOpening, error) {
	req.Quant = req.Quant.WithByproductProducts(nil, false)
	base, err := quant.SolveForIndustry(ctx, req.Quant)
	if err != nil {
		return primaryOpening{}, err
	}
	trial, next, cracking := compareOilCracking(ctx, req, world, base)
	replaced := cracking
	if !replaced {
		trial, next, replaced = compareFireIce(ctx, req, world, base)
	}
	opening := primaryOpening{scheme: trial.Quant.Scheme, plan: next, replaced: replaced, cracking: cracking}
	if status, _ := photonPrecondition(trial, next); status == "infeasible" && trial.Quant.Scheme.CostWeight.Power == 0 {
		if alternative, plan, ok := comparePhotonRecipe(ctx, trial, next); ok {
			opening.scheme, opening.plan, opening.photonFallback = alternative.Quant.Scheme, plan, true
		}
	}
	return opening, ctx.Err()
}

// comparePhotonRecipe 职责：用省电权重试配光子供应；使用：首次量化超过光子上限且未设能耗权重时；
// 边界：保留玩家指定配方与外供，未找到可行替代时仍返回原量化。
func comparePhotonRecipe(ctx context.Context, req Request, base quant.Result) (Request, quant.Result, bool) {
	trial := req
	trial.Quant.Scheme.CostWeight.Power = energyRecipeWeight
	next, err := quant.SolveForIndustry(ctx, trial.Quant)
	if err != nil {
		return req, base, false
	}
	if status, _ := photonPrecondition(trial, next); status != "" {
		return req, base, false
	}
	return trial, next, true
}

// compareOilCracking 职责：比较净余油回用于制氢；使用：能耗偏好或建设偏好正在补料时；边界：保留显式配方及净交付，补料不能借换配方改写主单余料。
func compareOilCracking(ctx context.Context, req Request, world World, base quant.Result) (Request, quant.Result, bool) {
	supplement := req.AllowByproductSupplement && len(base.ByproductTargets) > 0
	if req.Preference != "energy" && !(req.Preference == "construction" && supplement) {
		return req, base, false
	}
	return tryOilCracking(ctx, req, world, base, supplement)
}

// tryOilCracking 对相同目标比较已解锁工艺。主单、可选补料和发电自用各自判断是否需要试算。
func tryOilCracking(ctx context.Context, req Request, world World, base quant.Result, supplement bool) (Request, quant.Result, bool) {
	if req.keepOilRecipe || world.RecipeUnlocked == nil || !world.RecipeUnlocked(58) ||
		req.Quant.Scheme.ItemRecipeChoices["氢"] > 0 || !slices.ContainsFunc(base.Leftovers, func(r quant.ItemRate) bool { return r.ItemID == 1114 && r.RatePerMinute > 0 }) {
		return req, base, false
	}
	dataset, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return req, base, false
	}
	choice := slices.IndexFunc(dataset.Choices["氢"], func(i int) bool { return dataset.Recipes[i].ID == 58 })
	if choice < 0 {
		return req, base, false
	}
	trial := req
	trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(req.Quant.Scheme.ItemRecipeChoices)
	if trial.Quant.Scheme.ItemRecipeChoices == nil {
		trial.Quant.Scheme.ItemRecipeChoices = map[string]int{}
	}
	trial.Quant.Scheme.ItemRecipeChoices["氢"] = choice + 1
	next, err := quant.SolveForIndustry(ctx, trial.Quant)
	if err != nil || !retainsByproductOutput(base, next) || next.PowerMW >= base.PowerMW || next.MachineCount > base.MachineCount ||
		!energyCovered(base.RawInputs, next.RawInputs) || !energyCovered(base.Leftovers, next.Leftovers) ||
		!slices.ContainsFunc(next.Productions, func(p quant.Production) bool { return p.RecipeID == 58 }) {
		return req, base, false
	}
	if supplement {
		if !significant(recipeItemRate(base.Leftovers, 1114) - recipeItemRate(next.Leftovers, 1114)) {
			return req, base, false
		}
		// 先独立核对没有附带加工的制造和净物料账，确保裂解只替换辅料来源。
		primary, err := quant.SolveForIndustry(ctx, req.Quant.WithByproductProducts(nil, false))
		if err != nil {
			return req, base, false
		}
		unchanged, err := quant.SolveForIndustry(ctx, trial.Quant.WithByproductProducts(nil, false))
		if err != nil || unchanged.FlowGraph.Digest != primary.FlowGraph.Digest {
			return req, base, false
		}
	}
	return trial, next, true
}

// compareFireIce 职责：比较用固态可燃冰联产氢和石墨烯的自动配方；使用：减少精炼油余料的施工分工。
// 边界：仅用已解锁配方和存档已有固态矿源，保留显式选择及原配方后备，真实供给仍经接驳和施工核验。
func compareFireIce(ctx context.Context, req Request, world World, base quant.Result) (Request, quant.Result, bool) {
	if req.keepOilRecipe || req.Preference != "construction" || world.RecipeUnlocked == nil || !world.RecipeUnlocked(32) ||
		!enabled(req.EnableMining, true) || req.Quant.Scheme.ItemRecipeChoices["氢"] != 0 ||
		req.Quant.Scheme.ItemRecipeChoices["石墨烯"] != 0 || req.Quant.Settings.MineralizeList["可燃冰"] {
		return req, base, false
	}
	oldOil := recipeItemRate(base.RawInputs, 1007)
	if oldOil <= 0 || recipeItemRate(base.Leftovers, 1114) <= 0 {
		return req, base, false
	}
	data, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return req, base, false
	}
	choice := slices.IndexFunc(data.Choices["氢"], func(i int) bool { return data.Recipes[i].ID == 32 })
	if choice < 0 {
		return req, base, false
	}
	trial := req
	trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(req.Quant.Scheme.ItemRecipeChoices)
	if trial.Quant.Scheme.ItemRecipeChoices == nil {
		trial.Quant.Scheme.ItemRecipeChoices = map[string]int{}
	}
	trial.Quant.Scheme.ItemRecipeChoices["氢"] = choice + 1
	next, err := quant.SolveForIndustry(ctx, trial.Quant)
	// 补料也会产生余油；不能把替代后少做或不做选定加工品所省下的机器算作改善。
	if err != nil || !retainsByproductOutput(base, next) || next.MachineCount >= base.MachineCount || next.PowerMW >= base.PowerMW ||
		recipeItemRate(next.RawInputs, 1007) >= oldOil || !slices.Equal(next.ExternalInputItemIDs, base.ExternalInputItemIDs) {
		return req, base, false
	}
	ice := recipeItemRate(next.RawInputs, 1011)
	if ice <= 0 || !knownRecipeOre(req, world, 1011, ice) {
		return req, base, false
	}
	if combined, result, ok := compareLattice(ctx, trial, world, data, next); ok {
		return combined, result, true
	}
	return trial, next, true
}

// compareLattice 职责：比较可燃冰联产和光栅石支路的组合；使用：同档已有矿源时去除剩余原油链。
// 边界：显式选配方保持优先，整个组合仍走完整矿源、分工和施工校验。
func compareLattice(ctx context.Context, req Request, world World, data *quant.Dataset, base quant.Result) (Request, quant.Result, bool) {
	if req.keepLatticeRecipe || !world.RecipeUnlocked(29) || req.Quant.Scheme.ItemRecipeChoices["卡西米尔晶体"] != 0 ||
		req.Quant.Settings.MineralizeList["光栅石"] {
		return req, base, false
	}
	choice := slices.IndexFunc(data.Choices["卡西米尔晶体"], func(i int) bool { return data.Recipes[i].ID == 29 })
	if choice < 0 {
		return req, base, false
	}
	trial := req
	trial.Quant.Scheme.ItemRecipeChoices = maps.Clone(req.Quant.Scheme.ItemRecipeChoices)
	trial.Quant.Scheme.ItemRecipeChoices["卡西米尔晶体"] = choice + 1
	next, err := quant.SolveForIndustry(ctx, trial.Quant)
	if err != nil || !retainsByproductOutput(base, next) || next.MachineCount >= base.MachineCount || next.PowerMW >= base.PowerMW ||
		recipeItemRate(next.RawInputs, 1007) >= recipeItemRate(base.RawInputs, 1007) ||
		!slices.Equal(next.ExternalInputItemIDs, base.ExternalInputItemIDs) {
		return req, base, false
	}
	lattice := recipeItemRate(next.RawInputs, 1014)
	ice := recipeItemRate(next.RawInputs, 1011)
	if lattice <= 0 || !knownRecipeOre(req, world, 1014, lattice) || !knownRecipeOre(req, world, 1011, ice) {
		return req, base, false
	}
	return trial, next, true
}

// recipeItemRate 汇总同种物品的量化行，比较配方前后的实际净量。
func recipeItemRate(rows []quant.ItemRate, item int) float64 {
	var total float64
	for _, row := range rows {
		if row.ItemID == item {
			total += row.RatePerMinute
		}
	}
	return total
}

// knownRecipeOre 只累计同档已经识别的固态矿。几何接驳和采集容量仍由正式施工复核。
func knownRecipeOre(req Request, world World, item int, needed float64) bool {
	var known float64
	for _, p := range world.Planets {
		if !p.Buildable {
			continue
		}
		for _, r := range p.Resources {
			if r.ItemID == item && r.Kind == "solid" && (r.Source == "saved" || r.Source == "generated") {
				capacity, _, _ := resourceCapacity(req, r, needed)
				known += capacity
			}
		}
	}
	return known >= needed
}

// planningDefaults 职责：优先使用可核验硅矿并接通能耗偏好的配方成本；使用：规划入口；边界：只追加硅石，实际产能与自动回退仍由资源调查负责，不修改请求引用。
func planningDefaults(req Request, planets map[int64]Planet, canResolve bool) Request {
	if req.Preference == "energy" && req.Quant.Scheme.CostWeight.Power == 0 {
		req.Quant.Scheme.CostWeight.Power = energyRecipeWeight
	}
	if !enabled(req.EnableMining, true) || req.Quant.Scheme.ItemRecipeChoices["硅石"] != 0 || req.Quant.Settings.MineralizeList["硅石"] || slices.Contains(req.Quant.Settings.DirectResourceItemIDs, 1003) {
		return req
	}
	for _, planet := range planets {
		if !planet.Buildable {
			continue
		}
		for _, resource := range planet.Resources {
			if resource.ItemID != 1003 || resource.Kind != "solid" || resource.RemainingItems != nil && *resource.RemainingItems <= 0 {
				continue
			}
			known := resource.Source != "candidate" && resource.Count > 0
			candidate := resource.Source == "candidate" && !planet.ResourcesKnown && !planet.resourcesChecked && canResolve
			if known || candidate {
				req.Quant.Settings.DirectResourceItemIDs = append(slices.Clone(req.Quant.Settings.DirectResourceItemIDs), 1003)
				return req
			}
		}
	}
	return req
}
