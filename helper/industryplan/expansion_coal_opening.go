package industryplan

// 文件职责：用底档实接煤与实耗燃料估计换工艺后的首档。使用：已核验的固定星域。
// 边界：估计只安排试算，矿源重排停滞时退回原探测顺序。

import (
	"context"
	"errors"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

type openingSurveyKey struct{}

// openingSurvey 比较这个额外首档的整批矿源退件数，全部矿源通过后允许施工和供电正常修复。
type openingSurvey struct {
	previous int
	passed   bool
	yielded  bool
	cancel   context.CancelFunc
}

func (s *openingSurvey) observe(err error) {
	if s.passed {
		return
	}
	if err == nil {
		s.passed = true
		return
	}
	var source *SourcePlacementError
	if !errors.As(err, &source) {
		return
	}
	count := 1
	var batch *siteFeedbackBatch
	if errors.As(err, &batch) {
		for _, other := range batch.others {
			if errors.As(other.err, &source) {
				count++
			}
		}
	}
	if s.previous != 0 && count >= s.previous {
		s.yielded = true
		s.cancel()
	}
	s.previous = count
}

// tryInstalledCoalOpening 按同一底档实接煤与燃料比较两种工艺；双替代未验成时仍试原金伯利首档。
func tryInstalledCoalOpening(ctx context.Context, req Request, fixed World, prior Result, regular float64, validate Validator, progress func(Progress)) (Result, float64, error) {
	if !prior.Verified || prior.miningSnapshotID == "" || prior.miningSnapshotID != fixed.SnapshotID || len(prior.EnergyNeeds) == 0 || fixed.CheckSourceSites == nil {
		return Result{}, 0, nil
	}
	trial, ok, err := expansionKimberliteRequest(ctx, req, fixed, progress)
	if !ok || err != nil {
		return Result{}, 0, ctx.Err()
	}
	var installed float64
	for _, site := range prior.Planets {
		installed += prior.Actuals[site.PlanetID].ConnectedMining[coalItemID]
	}
	factor, err := installedCoalOpeningFactor(ctx, trial, fixed, prior.EnergyNeeds, installed)
	if err != nil {
		return Result{}, 0, err
	}
	combined, available, err := expansionOrganicRequest(ctx, trial, fixed, prior, progress)
	if ctx.Err() != nil {
		return Result{}, 0, ctx.Err()
	}
	if available && err == nil {
		ahead, err := installedCoalOpeningFactor(ctx, combined, fixed, prior.EnergyNeeds, installed)
		if err == nil && ahead > max(factor, regular)*expansionTolerance {
			result, err := buildInstalledCoalOpening(ctx, combined, fixed, prior, ahead, true, validate, progress)
			if result.Verified || err != nil {
				return result, ahead, err
			}
		}
	}
	if factor <= regular*expansionTolerance {
		return Result{}, 0, ctx.Err()
	}
	result, err := buildInstalledCoalOpening(ctx, trial, fixed, prior, factor, false, validate, progress)
	return result, factor, err
}

// installedCoalOpeningFactor 用已验燃料单及本工艺物料账决定试档顺序，报价不参与可行性判定。
func installedCoalOpeningFactor(ctx context.Context, trial Request, fixed World, fuel []quant.ItemRate, installed float64) (float64, error) {
	normalized, _, err := normalize(trial)
	if err != nil {
		return 0, err
	}
	planets, _, _, err := validateWorld(normalized, fixed)
	if err != nil {
		return 0, err
	}
	quote := planningDefaults(normalized, planets, fixed.ResolveResources != nil).Quant.WithUnlockedRecipes(fixed.RecipeUnlocked)
	quote.Targets = slices.Clone(trial.Quant.Targets)
	for _, item := range fuel {
		quote.Targets = append(quote.Targets, quant.Target{ItemID: item.ItemID, RatePerMinute: item.RatePerMinute})
	}
	cost, err := quant.SolveForIndustry(ctx, quote)
	if err != nil {
		return 0, ctx.Err()
	}
	coal := recipeItemRate(cost.RawInputs, coalItemID)
	if !significant(coal) {
		return 0, nil
	}
	return math.Floor(min(2, installed/coal)/expansionInitialStep) * expansionInitialStep, nil
}

// buildInstalledCoalOpening 只有通过整案施工、物流与供电才接纳首档。推测试排的让步只影响本分支。
func buildInstalledCoalOpening(ctx context.Context, trial Request, fixed World, prior Result, factor float64, combined bool, validate Validator, progress func(Progress)) (Result, error) {
	trial.Quant.Targets = slices.Clone(trial.Quant.Targets)
	for i := range trial.Quant.Targets {
		trial.Quant.Targets[i].RatePerMinute *= factor
	}
	if progress != nil {
		progress(Progress{Phase: "expand", Trace: &ProgressTrace{Kind: "expand", ExpansionFactor: factor}})
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	survey := &openingSurvey{cancel: cancel}
	process := "kimberlite"
	if combined {
		process = "kimberlite-organic"
		trial.organicOpeningSurvey = &organicOpeningSurvey{}
	} else {
		work = context.WithValue(work, openingSurveyKey{}, survey)
	}
	work = context.WithValue(work, expansionFactoryOrderKey{}, &expansionFactoryOrder{})
	traceExpansionProcess(progress, "process-trial", process)
	result, err := planOnce(work, trial, fixed, validate, progress, &prior)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil || !result.Verified {
		traceExpansionGrade(progress, 0)
		if survey.yielded {
			traceExpansionProcess(progress, "process-fallback", "kimberlite-joint-stalled")
		} else if combined && trial.organicOpeningSurvey.yielded {
			traceExpansionProcess(progress, "process-fallback", "organic-joint-stalled")
		}
		return Result{}, nil
	}
	result.AchievedTargets = slices.Clone(trial.Quant.Targets)
	result.miningSnapshotID = fixed.SnapshotID
	result.Warnings = append(result.Warnings, kimberliteVerifiedMessage)
	if combined {
		result.Warnings = append(result.Warnings, organicVerifiedMessage)
	}
	traceExpansionProcess(progress, "process-verified", process)
	return result, nil
}

// surveyedCoalStep 在已查煤量低于原宽档时，优先复核离实接需求较近的一档。返回值不写入失败上界。
func surveyedCoalStep(ctx context.Context, result Result, low, wide float64) float64 {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || !usesExpansionKimberlite(result) || wide <= low*expansionTolerance {
		return wide
	}
	var required, surveyed float64
	for _, site := range result.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID && mine.Kind == "solid" {
				required += mine.RatePerMinute
			}
		}
		id := site.PlanetID
		surveyed += max(result.Actuals[id].ConnectedMining[coalItemID], evidence.checked[id], evidence.scouted[id])
	}
	if !significant(required) || surveyed < required || surveyed*low >= wide*required {
		return wide
	}
	forecast := math.Floor(low*surveyed/required/expansionInitialStep) * expansionInitialStep
	return min(wide, max(low*expansionTolerance, forecast))
}
