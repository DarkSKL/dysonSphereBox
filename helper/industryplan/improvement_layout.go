package industryplan

// 文件职责：复核换厂后的配套供电。使用：已经施工通过的大型订单二次改善。
// 边界：新分工的矿区、接收器、制造、电网与运输均须按实际合同通过。

import "context"

type expansionFactoryOrderKey struct{}

// expansionFactoryOrder 仅保留上一未通过倍率的工厂失败优先级，不缓存失败结论或改动分工。
type expansionFactoryOrder struct {
	previous int64
	failed   int64
}

// checkImprovedLayout 先核对无需制造工区的实装负荷，避免整座工厂为同轮已经发现的缺口重复施工。
func checkImprovedLayout(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) []siteLayoutCheck {
	order, _ := ctx.Value(expansionFactoryOrderKey{}).(*expansionFactoryOrder)
	if order != nil {
		order.failed = 0
	}
	var support, factories []siteLayoutCheck
	for _, job := range jobs {
		if len(job.input.Plan.Productions) == 0 {
			support = append(support, job)
		} else {
			factories = append(factories, job)
		}
	}
	if len(support) < limit || len(factories) < limit {
		return checkLayoutBatch(ctx, jobs, limit, validate, p, progress)
	}
	checked := checkLayoutBatch(ctx, support, limit, validate, p, progress)
	if _, err := layoutBatchFailure(checked); err != nil || ctx.Err() != nil {
		return checked
	}
	for _, job := range checked {
		p.Completed++
		p.WorkDone += layoutWork(job.input)
	}
	factoryCtx := context.WithValue(ctx, stopAfterFirstImprovementFailure{}, true)
	if order != nil {
		if factories[0].input.PlanetID == order.previous && !factories[0].reused {
			lead := checkLayoutBatch(factoryCtx, factories[:1], 1, validate, p, progress)
			if len(lead) == 0 {
				return checked
			}
			first := lead[0]
			checked = append(checked, first)
			if first.err != nil && !independentSiteShortfall(first.err) {
				order.failed = first.input.PlanetID
				return checked
			}
			factories = factories[1:]
			if first.err == nil {
				p.Completed++
				p.WorkDone += layoutWork(first.input)
			}
		}
	}
	tail := checkLayoutBatch(factoryCtx, factories, limit, validate, p, progress)
	if order != nil {
		for _, job := range tail {
			if job.err != nil {
				if !independentSiteShortfall(job.err) {
					order.failed = job.input.PlanetID
				}
				break
			}
		}
	}
	return append(checked, tail...)
}
