package industryworkspace

// 文件职责：让多种发货物资尽可能各用自己的船队，减少站组与手动航线的共同约束。
// 使用：仅在整线选定后，针对真实共用船池的塔复核。边界：不更改分工、矿源、机组及每条航线的货量。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// sharedExportCargo 只统计实际分配到同一船池的不同货物。同一货种发往不同星球仍允许共享。
func sharedExportCargo(a industryplan.PlanetActual) bool {
	for _, s := range a.Fleet {
		if len(s.Cargo) > 1 && slices.ContainsFunc(s.Cargo[1:], func(c industryplan.FleetCargo) bool { return c.ItemID != s.Cargo[0].ItemID }) {
			return true
		}
	}
	return false
}

// withinStartupPower 比较实装塔限额、启动预留和已有机组。最终仍从分图独立回读。
func withinStartupPower(a industryplan.PlanetActual) bool {
	if a.Power == nil || len(a.Charging) == 0 || a.PlanetaryChargeJoules < 0 || !(a.StartupReserveMW >= 0) {
		return false
	}
	joules := a.PlanetaryChargeJoules
	for _, t := range a.Charging {
		if t.Joules <= 0 {
			return false
		}
		joules += int64(t.Joules)
	}
	return float64(joules)*.00006+a.StartupReserveMW <= a.Power.PowerMW+a.Power.ExternalGridMW
}

// preferSeparateShipments 职责：尝试按货种分塔，避免一个发货槽的航线优先级抢走同塔另一货物的空船。
// 使用：固定工地有真实混发并须逐塔选线时。边界：实测不通过，保留原方案并让整座塔统一使用一种航线优先级。
func preferSeparateShipments(ctx context.Context, plan *industryplan.Result, workers int,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) error {
	var jobs []freightSiteJob
	for _, p := range plan.Planets {
		old := plan.Actuals[p.PlanetID]
		if !p.ManualRoutes || len(p.OutboundFleet) <= 1 || !sharedExportCargo(old) {
			continue
		}
		prior, _ := old.Artifact.(*verifiedConstruction)
		if prior == nil || len(prior.parts) == 0 || prior.singleCargo {
			continue
		}
		job := freightSiteJob{id: p.PlanetID, work: freightRebuildWork(plan.Actuals[p.PlanetID]), reason: "核对不同货物独立派船的站位、补给和供电"}
		job.run = func() freightSiteOutcome {
			in, err := load(ctx, p)
			if err != nil {
				return freightSiteOutcome{reason: err.Error(), err: err}
			}
			if err := ctx.Err(); err != nil {
				return freightSiteOutcome{err: err}
			}
			prior.searchHints.restore(&in.Plan)
			in.Options.SeparateExportPairs = slices.Clone(prior.separate)
			in.Options.IsolateInbound = prior.isolated
			in.Options.RequiredMiningOnly = prior.requiredOnly
			in.Options.SingleVesselCargo = true
			// 可选的分货尝试只影响本次调用。后面的补仓、航线或强制收发隔离重建仍使用完整搜索。
			in.Options.ProbeSeparateShipments = true
			after, err := build(ctx, in, prior.witness)
			if ctx.Err() != nil {
				return freightSiteOutcome{err: ctx.Err()}
			}
			if err == nil {
				err = checkExportSite(p, old, after, in.Options.SeparateExportPairs)
			}
			if err == nil && sharedExportCargo(after) {
				err = fmt.Errorf("仍有发货塔共用船队")
			}
			if err == nil && withinStartupPower(old) && !withinStartupPower(after) {
				err = fmt.Errorf("分塔后无法同时预充")
			}
			if err != nil {
				return freightSiteOutcome{reason: "保留原塔并统一航线优先级。" + err.Error()}
			}
			return freightSiteOutcome{actual: &after, reason: "已按原合同分开发货船队"}
		}
		jobs = append(jobs, job)
	}
	return rebuildFreightBatch(ctx, plan, jobs, workers, progress)
}
