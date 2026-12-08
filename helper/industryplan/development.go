package industryplan

// 文件职责：在原订单量下合并已经核验的采集与制造工地。使用：充分开发入口。
// 边界：只有重新结清资源、电力、物流并通过整星实摆的方案可以替换原工包。

import (
	"context"
	"maps"
	"slices"
	"time"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// developmentSeed 保留普通规划最终采用的配方、基础制造块及已勘察星球，供同一订单重算。
type developmentSeed struct {
	request Request
	base    quant.Result
	planets map[int64]Planet
	profile transport.VesselProfile
}

// planOrder 生成并核验一份订单。充分开发沿用同一份基准，在撤站候选中选择更少的已验工地。
func planOrder(ctx context.Context, req Request, world World, validate Validator, progress func(Progress)) (Result, error) {
	develop := req.DevelopFully && validate != nil
	req.DevelopFully, req.retainDevelopmentSeed = false, develop
	if develop {
		ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
		ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	}
	best, err := planOnce(ctx, req, world, validate, progress, nil)
	if err != nil || !best.Verified {
		return best, err
	}
	best.AchievedTargets = slices.Clone(req.Quant.Targets)
	best.miningSnapshotID = world.SnapshotID
	if !develop {
		return best, nil
	}
	return consolidateWorksites(ctx, req, world, best, validate, progress)
}

// worksiteIDs 以获选实际施工合同统计工地，一颗星有多张分图仍只计一次。
func worksiteIDs(book Result) []int64 {
	ids := make([]int64, len(book.Planets))
	for i, site := range book.Planets {
		ids[i] = site.PlanetID
	}
	slices.Sort(ids)
	return ids
}

// consolidateWorksites 先试合并矿源，再用保留星的空地接手制造。每次失败保留上一次完整回执。
func consolidateWorksites(ctx context.Context, submitted Request, world World, best Result, validate Validator, progress func(Progress)) (Result, error) {
	seed := best.developmentSeed
	baseline := worksiteIDs(best)
	report := &DevelopmentReport{BaselinePlanetIDs: baseline, BaselinePlanets: len(baseline), FinalPlanets: len(baseline)}
	publishConsolidationTrace(progress, "consolidate-start", 0, len(baseline), len(baseline), &best.Plan)
	// 同一档的落位回执由调用方持有；试排只访问当前保留的星球及原订单已经解析的资源。
	initial := world
	initial.Planets = nil
	for _, id := range baseline {
		initial.Planets = append(initial.Planets, seed.planets[id])
	}
	trialProgress := progress
	if trialProgress == nil {
		trialProgress = func(Progress) {}
	}
	accept := func(next Result, drop int64, moves ...DevelopmentRelocation) bool {
		if !next.Verified || ctx.Err() != nil || !retainsByproductOutput(best.Plan, next.Plan) {
			report.UnresolvedTrials++
			return false
		}
		next.AchievedTargets = slices.Clone(best.AchievedTargets)
		next.miningSnapshotID = best.miningSnapshotID
		next.ResourcesInspected = best.ResourcesInspected
		best = next
		report.Relocations = append(report.Relocations, moves...)
		report.FinalPlanets = len(best.Planets)
		publishConsolidationTrace(progress, "consolidate-accepted", drop, len(best.Planets), len(baseline), &best.Plan)
		return true
	}
	start := func(id int64) {
		report.Attempts++
		publishConsolidationTrace(progress, "consolidate-trial", id, len(best.Planets), len(baseline), nil)
	}
	try := func(ids []int64) (bool, error) {
		if err := search.Checkpoint(ctx); err != nil {
			return false, err
		}
		if len(ids) == 0 {
			return false, nil
		}
		policy, ok := factoryConsolidationPolicy(ctx, seed.request, initial, best, ids)
		if !ok {
			return false, ctx.Err()
		}
		for _, site := range best.Planets {
			for i, block := range site.BlockIDs {
				if dest := policy.moves[block]; dest != 0 && dest != site.PlanetID {
					row := site.Plan.Productions[i]
					trialProgress(Progress{Phase: "consolidate", PlanetID: site.PlanetID, Trace: &ProgressTrace{Kind: "factory-move-trial", ToPlanetID: dest, ItemID: row.MainItemID, MachineCount: row.MachineCount}})
				}
			}
		}
		if narrow, ok := connectedSourceConsolidationPolicy(seed.request, initial, best, ids, policy); ok {
			start(ids[0])
			if accept(seed.tryWorksites(ctx, initial, best, ids, narrow, validate, trialProgress), ids[0]) || ctx.Err() != nil {
				return ctx.Err() == nil, ctx.Err()
			}
		}
		start(ids[0])
		return accept(seed.tryWorksites(ctx, initial, best, ids, policy, validate, trialProgress), ids[0]), ctx.Err()
	}
	compactAccepted := false
	if len(baseline) > 1 {
		compact, err := developmentCompactRecipeCandidates(ctx, submitted, seed.request, initial, best)
		if err != nil && ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		// 热提示与原紧凑候选共用同一份原有活动预算，避免热提示另起耗时轮次。
		compactCtx, stopCompact := search.WithActiveTimeout(ctx, 235*time.Second)
		if warm := compactWarmState(ctx); warm != nil {
			if trial, ok := warm.previous.candidate(seed.request, best, compact); ok {
				variant := *seed
				variant.request, variant.base = trial.Request, trial.Base
				start(trial.Drops[0])
				traceExpansionProcess(progress, "process-trial", trial.Process)
				compactAccepted = accept(variant.tryCompactWorksites(compactCtx, initial, best, trial, !warm.previous.fullPlacement, validate, trialProgress), trial.Drops[0])
				if compactAccepted {
					traceExpansionProcess(progress, "process-verified", trial.Process)
				} else {
					traceExpansionProcess(progress, "process-fallback", trial.Process)
				}
			}
		}
		if !compactAccepted && len(compact) > 0 && compactCtx.Err() == nil {
			trial := compact[0]
			variant := *seed
			variant.request, variant.base = trial.Request, trial.Base
			start(trial.Drops[0])
			traceExpansionProcess(progress, "process-trial", trial.Process)
			compactAccepted = accept(variant.tryCompactWorksites(compactCtx, initial, best, trial, true, validate, trialProgress), trial.Drops[0])
			if compactAccepted {
				traceExpansionProcess(progress, "process-verified", trial.Process)
			} else {
				traceExpansionProcess(progress, "process-fallback", trial.Process)
			}
		}
		stopCompact()
	}
	if !compactAccepted && len(baseline) > 1 {
		// 能共同结清的矿场与工厂在同一分工试排，避免先验矿星、搬完工厂再重做同一个枢纽。
		sites := sourceConsolidationCandidates(seed.request, initial, best)
		drops := make([]int64, 0, len(sites))
		for _, site := range sites {
			drops = append(drops, site.PlanetID)
		}
		drops = append(drops, factoryConsolidationCandidates(seed.request, initial, best, nil)...)
		if err := seed.reviewLocalFolds(ctx, initial, best, drops, validate, trialProgress, start, accept); err != nil {
			return Result{}, err
		}
	}
	if len(best.Planets) == len(baseline) && len(baseline) > 1 {
		// 优先整组合并。同一批不能落位时试较小的前缀，最终还会单独验证首选工地。
		tryGroup := func(group []int64) error {
			for len(group) > 0 {
				accepted, err := try(group)
				if err != nil || accepted {
					return err
				}
				group = group[:len(group)/2]
			}
			return nil
		}
		connected := sourceConsolidationConnectedDrops(seed.request, initial, best)
		if err := tryGroup(connected); err != nil {
			return Result{}, err
		}
		geological := sourceConsolidationDrops(seed.request, initial, best)
		if !slices.Equal(geological, connected) {
			if err := tryGroup(geological); err != nil {
				return Result{}, err
			}
		}
		factories := factoryConsolidationCandidates(seed.request, initial, best, nil)
		if err := tryGroup(factories); err != nil {
			return Result{}, err
		}
		if len(best.Planets) == len(baseline) && ctx.Err() == nil {
			recipes, err := developmentRecipeCandidates(ctx, submitted, seed.request, initial, best)
			if err != nil {
				return Result{}, err
			}
			if len(recipes) > 0 {
				trial := recipes[0]
				variant := *seed
				variant.request, variant.base = trial.Request, trial.Base
				start(trial.Drops[0])
				traceExpansionProcess(progress, "process-trial", trial.Process)
				accept(variant.tryWorksites(ctx, initial, best, trial.Drops, trial.Policy, validate, trialProgress), trial.Drops[0])
			}
		}
	}
	if err := search.Checkpoint(ctx); err != nil {
		return Result{}, err
	}
	final := worksiteIDs(best)
	for _, id := range baseline {
		if _, found := slices.BinarySearch(final, id); !found {
			report.RemovedPlanetIDs = append(report.RemovedPlanetIDs, id)
		}
	}
	report.Completed = true
	best.Development = report
	best.developmentSeed, best.expansionSeed = nil, nil
	publishConsolidationTrace(progress, "consolidate-finished", 0, len(final), len(baseline), &best.Plan)
	return best, ctx.Err()
}

// tryWorksites 在保留星域内重算原始订单，重新核对有变化的实体合同。局部失败只淘汰本分工。
func (seed *developmentSeed) tryWorksites(ctx context.Context, world World, prior Result, drops []int64, policy assignment, validate Validator, progress func(Progress)) Result {
	return seed.checkDevelopmentWorksites(ctx, world, prior, drops, policy, validate, progress, nil)
}

// checkDevelopmentWorksites 在不绕过原验证器的前提下，把可用于同候选再排的实物退件交给调用方。
func (seed *developmentSeed) checkDevelopmentWorksites(ctx context.Context, world World, prior Result, drops []int64, policy assignment, validate Validator, progress func(Progress), feedback developmentWorksiteFeedback) Result {
	kept := make(map[int64]bool, len(prior.Planets))
	for _, site := range prior.Planets {
		kept[site.PlanetID] = true
	}
	for _, drop := range drops {
		delete(kept, drop)
	}
	world.Planets = nil
	for _, id := range slices.Sorted(maps.Keys(kept)) {
		world.Planets = append(world.Planets, seed.planets[id])
	}
	req := expansionReferences(seed.request, kept)
	// 缩域只隐藏当前无工地的可选引用。已选工地的充电端仍是用户约束，
	// 不使用扩产入口把缺失的固定或自动配对改成另一处。
	req.Energy.Default = seed.request.Energy.Default
	req.Energy.Overrides = nil
	for _, override := range seed.request.Energy.Overrides {
		if kept[override.PlanetID] {
			req.Energy.Overrides = append(req.Energy.Overrides, override)
		}
	}
	req.CenterPlanetID = prior.CenterPlanetID
	// 原中心可以只有选址参考作用，例如全部交付都指定在别处。原工包已核对它的合法性，
	// 缩域不把该参考误认为施工约束，也不允许撤掉的星球通过参考位置重返分工。
	center := seed.planets[req.CenterPlanetID]
	dormantCenter := center.Buildable && !kept[center.ID] && !slices.Contains(drops, center.ID)
	scoped := req
	if dormantCenter {
		scoped.CenterPlanetID = 0
	}
	planets, ids, buildable, err := validateWorld(scoped, world)
	if err != nil {
		return Result{}
	}
	if err = validateEnergy(req, planets); err != nil {
		return Result{}
	}
	if dormantCenter {
		// 保留排厂距离和原中心身份，但不开放这颗星的制造、矿源或其它施工。
		center.Buildable, center.ResourcesKnown, center.Resources = false, true, nil
		planets[center.ID] = center
		ids = append(ids, center.ID)
		slices.Sort(ids)
	}
	req, err = prepareRetainedMining(ctx, req, world, &prior, planets)
	if err != nil {
		return Result{}
	}
	ctx = context.WithValue(ctx, factoryEquipmentKey{}, newFactoryEquipmentCache())
	// 紧凑试排沿用额定前块。少量燃料重算只调整尾块，原工艺后备仍用原切分。
	fuel := fuelQuantifier{request: req.Quant, ratedBlocks: feedback != nil && req.Mining.MaximizeOutput}
	next := fuel.evaluateEnergy(ctx, req, seed.base, world, planets, ids, buildable, seed.profile, policy, progress)
	if (next.Status != "ready" && next.Status != "conditional") || len(next.Planets) == 0 || len(next.Planets) >= len(prior.Planets) {
		if len(next.Warnings) > 0 {
			progress(Progress{Phase: "consolidate", PlanetID: drops[0], RepairReason: next.Warnings[0]})
		}
		return Result{}
	}
	if slices.ContainsFunc(next.Planets, func(site PlanetPlan) bool { return !kept[site.PlanetID] }) || !respectsExplicitStorage(seed.request, next) {
		return Result{}
	}
	if feedback != nil && !compactWorksiteTerms(req, prior, next) {
		return Result{}
	}
	if id, err := verifyCandidate(ctx, &next, prior, policy, world, validate, progress); err != nil {
		progress(Progress{Phase: "consolidate", PlanetID: id, RepairReason: err.Error(), Trace: repairTrace(err)})
		if feedback != nil {
			feedback(next, id, err, planets, buildable)
		}
		return Result{}
	}
	next.Verified, next.expansionSeed = true, &policy
	finalizeVerifiedFleet(&next)
	return next
}

// finalizeVerifiedFleet 用逐塔实配船数结算工包，未提供实物船单的工地沿用已查额定量。
func finalizeVerifiedFleet(next *Result) {
	for i := range next.Planets {
		site := &next.Planets[i]
		if fleet := next.Actuals[site.PlanetID].Fleet; len(fleet) != 0 {
			site.VesselCount = 0
			for _, station := range fleet {
				site.VesselCount += station.Vessels
			}
		}
	}
}
