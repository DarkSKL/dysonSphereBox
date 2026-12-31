package industryworkspace

// 文件职责：在充分开发的工地分工确定后尝试同堆扩采。使用：全单核验结束、整理施工包之前。
// 边界：不为未参与订单的矿种或矿堆创建工地，扩采退件保留原工地的已验施工包。

import (
	"context"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

// factorySearchHints 职责：保留已验厂区的搜索条件。使用：扩采时匹配原有制造布局缓存。
// 边界：只携带五个搜索提示，不持有旧分工、端口、机组、仓储或矿路。
type factorySearchHints struct {
	canRelocate, singlePlanet, centerRegionsOnly bool
	deferFactoryFallback, retryFactoryTemplates  bool
}

// factorySearchHintsFor 职责：提取实际试排档位。使用：逐星回执交付时。边界：原分工中没有临时搜索提示。
func factorySearchHintsFor(p industryplan.PlanetPlan) factorySearchHints {
	return factorySearchHints{
		canRelocate: p.CanRelocate, singlePlanet: p.SinglePlanet, centerRegionsOnly: p.CenterRegionsOnly,
		deferFactoryFallback: p.DeferFactoryFallback, retryFactoryTemplates: p.RetryFactoryTemplates,
	}
}

// restore 职责：恢复厂区搜索条件。使用：加载获选星球后的独立施工副本。边界：保留重签的进口对端与本轮实际合同。
func (h factorySearchHints) restore(p *industryplan.PlanetPlan) {
	p.CanRelocate, p.SinglePlanet, p.CenterRegionsOnly = h.canRelocate, h.singlePlanet, h.centerRegionsOnly
	p.DeferFactoryFallback, p.RetryFactoryTemplates = h.deferFactoryFallback, h.retryFactoryTemplates
}

// expandSelectedMining 职责：只为有余量的获选工地派工。使用：沿用本订单的基础工位数和施工入口。
// 边界：低算力单工位串行，取消时不交付，统计与进度按实际调用记账。
// 逻辑流：1. 复用已验矿区筛选候选 => 2. 按原合同重新施工和分图 => 3. 复核实接增益后更新工地回执。
func expandSelectedMining(ctx context.Context, plan industryplan.Result, workers int,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	metrics *industryplan.LayoutMetrics, progress func(industryplan.Progress)) error {
	// 每个工位只读自己的原图，派工和写入最终回执时才访问共享状态。
	type job struct {
		input   planet.ProductionRequest
		base    *verifiedConstruction
		canKeep bool // 重签后的端口和供电仍须与最终获选回执一致。
	}
	var jobs []job
	for _, p := range plan.Planets {
		base, _ := plan.Actuals[p.PlanetID].Artifact.(*verifiedConstruction)
		if base == nil || !hasWitnessMiner(p.Mines) {
			continue
		}
		if err := search.Checkpoint(ctx); err != nil {
			return err
		}
		input, err := load(ctx, p)
		if err != nil {
			return err
		}
		if base.layout.CanExpandMining(input) {
			base.searchHints.restore(&input.Plan)
			canKeep := len(base.parts) > 0 && industryplan.CheckSiteWitness(input.Plan, plan.Actuals[p.PlanetID]) == nil
			jobs = append(jobs, job{input, base, canKeep})
		}
	}
	if len(jobs) == 0 {
		return ctx.Err()
	}
	slices.SortStableFunc(jobs, func(a, b job) int { return b.base.layout.BuildingCount - a.base.layout.BuildingCount })
	var mu sync.Mutex
	next, finished := 0, 0
	report := func(id int64, kind, reason string) {
		if progress != nil {
			progress(industryplan.Progress{Phase: "blueprint", PlanetID: id, Completed: finished, Total: len(jobs),
				Trace: &industryplan.ProgressTrace{Kind: kind, Reason: reason}})
		}
	}
	work := func() {
		for {
			mu.Lock()
			if next == len(jobs) || ctx.Err() != nil {
				mu.Unlock()
				return
			}
			task := jobs[next]
			next++
			id := task.input.Plan.PlanetID
			report(id, "site-start", "")
			mu.Unlock()

			// 仅在已有完整原图且各条矿路都无法增益时保留原回执，筛选本身不计作重建。
			if task.canKeep && !task.base.layout.MayImproveSelectedMining(ctx, task.input, task.base.witness) {
				mu.Lock()
				metrics.Reuses++
				finished++
				report(id, "site-checked", "同堆扩采无增益，复用已验施工图")
				mu.Unlock()
				continue
			}
			if ctx.Err() != nil {
				return
			}
			clock := search.ActiveTimer(ctx)
			actual, err := build(ctx, task.input, task.base.witness)
			elapsed := clock()
			if ctx.Err() != nil {
				return
			}
			mu.Lock()
			metrics.Rebuilds++
			metrics.RebuildMillis += elapsed.Milliseconds()
			plan.Actuals[id] = verifiedMiningExpansion(task.input.Plan, plan.Actuals[id], actual, err)
			finished++
			report(id, "site-checked", "")
			mu.Unlock()
		}
	}
	var wg sync.WaitGroup
	for i := 1; i < min(len(jobs), workers); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work()
		}()
	}
	work()
	wg.Wait()
	return ctx.Err()
}

// verifiedMiningExpansion 职责：仅接受实接能力逐项不减且确有增益的完整蓝图。使用：获选工地扩采完成时。
// 边界：不变更原订单端口、供电或运输合同，未通过的额外矿机不计入交付。
func verifiedMiningExpansion(site industryplan.PlanetPlan, prior, next industryplan.PlanetActual, err error) industryplan.PlanetActual {
	base, _ := prior.Artifact.(*verifiedConstruction)
	built, _ := next.Artifact.(*verifiedConstruction)
	if err != nil || built == nil || len(built.parts) == 0 || industryplan.CheckSiteWitness(site, next) != nil {
		prior.Warnings = append(slices.Clone(prior.Warnings), "同矿堆扩采未通过施工核验，已保留原有矿机布局。")
		return prior
	}
	if base == nil || !planet.ImprovesClusterRates(base.layout.Mining, built.layout.Mining) {
		return prior
	}
	return next
}
