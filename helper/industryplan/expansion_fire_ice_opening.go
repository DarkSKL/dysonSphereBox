package industryplan

// 职责：从同订单已经施工通过的原价目标尝试一档三工艺扩产。边界：报价只排序，不能充当已验产量或失败上端。

import (
	"context"
	"math"
	"slices"
)

// fireIceOpeningFactor 按同域已接煤与新配方的煤负担之间的倍率差选一个内部试点。
// 在倍率对数上取中点，避免把独立煤账能支持的远点直接当作实际可建量。
func fireIceOpeningFactor(installed, quoted, regular float64) float64 {
	if !finite(installed) || !finite(quoted) || !finite(regular) || !significant(quoted) || installed <= quoted {
		return 0
	}
	inside := math.Sqrt(installed / quoted)
	factor := math.Floor(inside/expansionInitialStep) * expansionInitialStep
	if !finite(factor) || factor <= max(1, regular)*expansionTolerance {
		return 0
	}
	return factor
}

// tryFireIceOpening 尝试首份已验方案的同域冰工艺；未决时保持后面的原工艺开局和原域。
func tryFireIceOpening(ctx context.Context, req Request, fixed World, prior Result, regular float64, validate Validator, progress func(Progress)) (Result, float64, error) {
	if !prior.Verified || prior.miningSnapshotID == "" || prior.miningSnapshotID != fixed.SnapshotID ||
		len(prior.EnergyNeeds) == 0 || fixed.CheckSourceSites == nil || usesExpansionFireIce(prior) {
		return Result{}, 0, nil
	}
	var installed float64
	for _, site := range prior.Planets {
		rate, known := prior.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		if !known && slices.ContainsFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID && significant(m.RatePerMinute) }) {
			return Result{}, 0, nil
		}
		installed += rate
	}
	if !significant(installed) {
		return Result{}, 0, nil
	}
	_, quote, compared, err := prepareExpansionFireIce(ctx, req, fixed, prior, 1, false, progress)
	if err != nil || !compared {
		return Result{}, 0, ctx.Err()
	}
	factor := fireIceOpeningFactor(installed, recipeItemRate(quote.RawInputs, coalItemID), regular)
	if factor == 0 {
		return Result{}, 0, nil
	}
	req.Quant.Targets = slices.Clone(req.Quant.Targets)
	for i := range req.Quant.Targets {
		req.Quant.Targets[i].RatePerMinute *= factor
	}
	trial, _, available, err := prepareExpansionFireIce(ctx, req, fixed, prior, factor, true, progress)
	if err != nil || !available {
		return Result{}, 0, ctx.Err()
	}
	next, err := runFireIceOpening(ctx, trial, factor, progress, func(work context.Context, request Request) (Result, error) {
		return planOnce(work, request, fixed, validate, progress, &prior)
	})
	if err == nil && next.Verified {
		next.AchievedTargets = slices.Clone(trial.Quant.Targets)
		next.miningSnapshotID = fixed.SnapshotID
	}
	return next, factor, err
}

// runFireIceOpening 只有整星、物料和物流都已通过时才发布获选工艺；此档失败不提供上界。
func runFireIceOpening(ctx context.Context, trial Request, factor float64, progress func(Progress), run func(context.Context, Request) (Result, error)) (Result, error) {
	if progress != nil {
		progress(Progress{Phase: "expand", Trace: &ProgressTrace{Kind: "expand", ExpansionFactor: factor}})
	}
	survey := &organicOpeningSurvey{}
	trial.organicOpeningSurvey = survey
	work := context.WithValue(ctx, expansionFactoryOrderKey{}, &expansionFactoryOrder{})
	traceExpansionProcess(progress, "process-trial", "fire-ice")
	next, err := run(work, trial)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil || !next.Verified || !combinedFireIceQuote(next.Plan) {
		traceExpansionGrade(progress, 0)
		traceExpansionProcess(progress, "process-fallback", "fire-ice-opening")
		return Result{}, nil
	}
	markVerifiedFireIce(progress, &next)
	return next, nil
}

func markVerifiedFireIce(progress func(Progress), book *Result) {
	traceExpansionProcess(progress, "process-verified", "fire-ice")
	book.Warnings = append(book.Warnings, "充分开发已核验在获选星域用可燃冰生产石墨烯，并保留金伯利和天然有机晶体工艺。")
}
