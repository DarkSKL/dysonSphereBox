package industryworkspace

// 文件职责：在分工、矿权、供电和船运合同获选后压缩制造行。使用逐星实物重建，
// 边界：减少占地不能以重新选星、改变外供、减产或丢失原工地的实接采集量为代价。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// constructionLabLimit 不超过实际科技，用户指定更低层数时向下取整。
// 存档没有科技段时仍让生成器采用默认三层，只允许继续降低。
func constructionLabLimit(unlocked int, preference float64) int {
	if preference >= 1 && (unlocked == 0 && preference < 3 || preference < float64(unlocked)) {
		return int(preference)
	}
	return unlocked
}

// preferCompactFactories 只让实物更少、通过原合同核对的工地进入后续收发隔离和整包验收。
// 同一批内各工位只读已验原图，全部返回后再按原序替换。可选布局退件直接保留原图。
func preferCompactFactories(ctx context.Context, plan *industryplan.Result, workers, labLimit int,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) error {
	var jobs []freightSiteJob
	choices := make([]compactStationChoice, len(plan.Planets))
	for index, site := range plan.Planets {
		old := plan.Actuals[site.PlanetID]
		base, _ := old.Artifact.(*verifiedConstruction)
		rows := site.Plan.Productions
		if base == nil || len(base.parts) == 0 || len(rows) == 0 || len(rows) == 1 && rows[0].MachineCount < 2 {
			continue
		}
		job := freightSiteJob{id: site.PlanetID, reason: "按原分工复核制造行、研究站和供电"}
		job.run = func() freightSiteOutcome {
			in, err := load(ctx, site)
			if err != nil {
				return freightSiteOutcome{err: ctx.Err(), reason: "保留原制造工区。" + err.Error()}
			}
			base.searchHints.restore(&in.Plan)
			// 保留原图时先尝试已验证的直连与独立工区。不能把原布局退回全量搜索的标记沿用到新形状。
			in.Plan.RetryFactoryTemplates = false
			in.Options.ProbeCompactLayout = true
			in.Options.CompactMachineRows = true
			in.Options.Setting.MaxLays = labLimit
			if !in.CanCompactManufacturing(ctx) {
				return freightSiteOutcome{reason: "保留原工区，分块后预计可合并的制造行较少"}
			}
			in.Options.SeparateExportPairs = slices.Clone(base.separate)
			in.Options.IsolateInbound = base.isolated
			in.Options.RequiredMiningOnly = base.requiredOnly
			in.Options.SingleVesselCargo = base.singleCargo
			in.Options.PreferDirectInbound = base.preferDirectInbound
			in.Options.NearbyFreight = base.nearbyFreight
			next, err := build(ctx, in, base.witness)
			if ctx.Err() != nil {
				return freightSiteOutcome{err: ctx.Err()}
			}
			if err == nil {
				err = checkExportSite(site, old, next, base.separate)
			}
			if err != nil {
				return freightSiteOutcome{reason: "保留原制造工区。" + err.Error()}
			}
			after := next.Artifact.(*verifiedConstruction)
			if after.layout.BuildingCount >= base.layout.BuildingCount || in.Options.MiningStationLimit > 0 && after.layout.StationCount > in.Options.MiningStationLimit ||
				after.layout.FoundationCells > base.layout.FoundationCells || len(after.parts) > len(base.parts) ||
				withinStartupPower(old) && !withinStartupPower(next) {
				return freightSiteOutcome{reason: "保留原工区的建筑数、物流塔、地基、分图数和启动供电"}
			}
			// 每项只写自身下标。省出塔数的工地照常提交，需要分塔者等全批正式结果齐备后决定。
			choice := compactStationChoice{planet: site.PlanetID, extra: after.layout.StationCount - base.layout.StationCount,
				saved: base.layout.BuildingCount - after.layout.BuildingCount, actual: &next}
			choices[index] = choice
			if choice.extra > 0 {
				return freightSiteOutcome{reason: "分塔工区已通过整星验收，按整单剩余塔数选取"}
			}
			return freightSiteOutcome{actual: &next, reason: "按原合同压缩制造工区"}
		}
		jobs = append(jobs, job)
	}
	if err := rebuildFreightBatch(ctx, plan, jobs, workers, progress); err != nil {
		return err
	}
	applyStationChoices(plan, choices, progress)
	return ctx.Err()
}

// checkCompactStartup 补仓、改派都可能改变最终各塔预充峰值。原图可同时预充的工地，必须以最后的分图再次核对。
// 没有原始同充凭证或原本需要分批的工地沿用原验收流程，不借用别的星球的电力。
func (b *Bundle) checkCompactStartup(prior *freightCheckpoint, sites map[int64]bool) error {
	if prior == nil {
		return nil
	}
	recheck := map[int64]bool{}
	for id := range sites {
		if withinStartupPower(prior.plan.Actuals[id]) {
			recheck[id] = true
		}
	}
	if len(recheck) == 0 {
		return nil
	}
	return b.checkStartupPower(recheck, false)
}
