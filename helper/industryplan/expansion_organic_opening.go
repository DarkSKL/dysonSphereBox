package industryplan

// 文件职责：为金伯利首档之后的天然晶体工艺安排一档窄幅优先试排。
// 边界：量化及上档实接只决定试算次序，不代替本档的联合矿源和全星终检。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/quant"
)

// expansionOrganicOpening 按原中间档再放大一个收敛步；原中间档仍是优先试排不通过时的后备。
func expansionOrganicOpening(ctx context.Context, req Request, fixed World, prior Result, low, near, wide float64, progress func(Progress)) (Request, float64) {
	factor := min(wide, near*expansionTolerance)
	if near <= low*expansionTolerance || factor <= near || fixed.CheckSourceSites == nil ||
		prior.miningSnapshotID == "" || prior.miningSnapshotID != fixed.SnapshotID || len(prior.EnergyNeeds) == 0 ||
		usesExpansionOrganic(prior) || !preferOrganicForJointCoal(ctx, prior, factor/low) {
		return Request{}, 0
	}
	req.Quant.Targets = slices.Clone(req.Quant.Targets)
	for i := range req.Quant.Targets {
		req.Quant.Targets[i].RatePerMinute *= factor
	}
	trial, available, err := expansionOrganicRequest(ctx, req, fixed, prior, progress)
	if err != nil || !available {
		return Request{}, 0
	}
	normalized, _, err := normalize(trial)
	if err != nil {
		return Request{}, 0
	}
	planets, _, _, err := validateWorld(normalized, fixed)
	if err != nil {
		return Request{}, 0
	}
	quote := planningDefaults(normalized, planets, fixed.ResolveResources != nil).Quant.WithUnlockedRecipes(fixed.RecipeUnlocked)
	quote.Targets = slices.Clone(quote.Targets)
	for _, fuel := range prior.EnergyNeeds {
		quote.Targets = append(quote.Targets, quant.Target{ItemID: fuel.ItemID, RatePerMinute: fuel.RatePerMinute * (factor / low)})
	}
	cost, err := quant.SolveForIndustry(ctx, quote)
	if err != nil {
		return Request{}, 0
	}
	coal := recipeItemRate(cost.RawInputs, coalItemID)
	var installed float64
	for _, site := range prior.Planets {
		installed += prior.Actuals[site.PlanetID].ConnectedMining[coalItemID]
	}
	if !significant(coal) || coal > installed+quant.FlowTolerance(coal, installed) {
		return Request{}, 0
	}
	return trial, factor
}

// runExpansionOrganicOpening 只试天然工艺，失败或停滞均交还原倍率流程。
func runExpansionOrganicOpening(ctx context.Context, trial Request, progress func(Progress), run func(Request) (Result, error)) (Result, error) {
	trial.organicOpeningSurvey = &organicOpeningSurvey{}
	traceExpansionProcess(progress, "process-trial", "organic")
	next, err := run(trial)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil || !next.Verified {
		if trial.organicOpeningSurvey.yielded {
			traceExpansionProcess(progress, "process-fallback", "organic-joint-stalled")
		}
		return Result{}, nil
	}
	next.Warnings = append(next.Warnings, organicVerifiedMessage)
	traceExpansionProcess(progress, "process-verified", "organic")
	return next, nil
}
