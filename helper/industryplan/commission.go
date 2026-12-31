package industryplan

// 文件职责：先确定生产和运输量，再在同一份物料账上配置实物接收、补给和发货塔。
// 使用：开启充分开发的副产物订单。边界：报价只用于选择分工，完整施工失败仍回到联合求解。

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"DysonSphereBox/helper/quant"
)

type materialQuoteKey struct{}

func isMaterialQuote(ctx context.Context) bool {
	quoted, _ := ctx.Value(materialQuoteKey{}).(bool)
	return quoted
}

// MaterialQuote 标识尚未绑定真实补给与接收端的试排，供施工缓存隔离及本地配送保守报价。
func (p PlanetPlan) MaterialQuote() bool { return p.materialQuote }

type freightTrialKey struct{}

// InFreightTrial 仅标记保留加工量的实运试排。施工器可在原布局退件后按实测带口补试分塔，仍按真实航路派船。
func InFreightTrial(ctx context.Context) bool { return ctx.Value(freightTrialKey{}) != nil }

// newFreightTrial 让同档试排单独保管工地回执与排布提示。沿用上次已验提示，只有采纳试排时才发布新提示。
func newFreightTrial(ctx context.Context) (context.Context, func()) {
	ctx = context.WithValue(ctx, freightTrialKey{}, struct{}{})
	ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	parent := compactWarmState(ctx)
	if parent == nil {
		return ctx, func() {}
	}
	trial, hint := WithDevelopmentWarmHint(ctx, parent.previous)
	return trial, func() { parent.next = hint() }
}

// CommissionSite 根据获选的施工位置和矿路重新生成一颗星的完整蓝图。旧图只提供搜索提示。
type CommissionSite func(context.Context, PlanetPlan, PlanetActual) (PlanetActual, error)

// PlanWithFreight 职责：保留工序与燃料已经闭合的分工，避免辅助塔位置改变整线生产及副产报价。
// 使用：有实体施工器的工作区。边界：决不交付未逐星复验的工地或将旧蓝图当成复核结果。
func PlanWithFreight(ctx context.Context, req Request, world World, validate Validator, rebuild CommissionSite, progress func(Progress)) (Result, error) {
	if validate == nil || rebuild == nil || !req.DevelopFully || !enabled(req.EnableLogistics, true) || len(req.ByproductProductIDs) == 0 {
		return Plan(ctx, req, world, validate, progress)
	}
	emit := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	quote := func(p Progress) {
		if p.Phase == "verified" {
			p.Phase = "blueprint"
			p.Trace = &ProgressTrace{Kind: "material-quoted"}
		}
		if p.Trace != nil && p.Trace.Kind == "verified" {
			note := *p.Trace
			note.Kind = "material-quoted"
			p.Trace = &note
		}
		emit(p)
	}
	quoteCtx := context.WithValue(ctx, materialQuoteKey{}, true)
	// 原合同只给出了物料报价。完整运输会改变收发站布局和本地派机，先保留加工量再试一次。
	var jointVerified bool
	fullFreight := func(order Request, want quant.Result) (Result, bool) {
		emit(Progress{Phase: "blueprint", Trace: &ProgressTrace{Kind: "byproduct-freight-trial", Reason: "按原加工量同时核对收发塔、派机与供电"}})
		// 使用未标记为报价的父环境。重新量化、勘查、布置并验收，不继承物料报价的失败计数或回执。
		jointCtx, acceptHint := newFreightTrial(ctx)
		// 只传递首次接通的矿源约束。分段重查仍以本次实接量为准，原分工留作同档后备。
		order.byproductTrial = &byproductTrial{priorSources: order.byproductTrial.passedSources}
		// 联合工区在保留加工量和充分开发检查通过前不对外宣告订单验收。
		jointProgress := func(p Progress) {
			if p.Phase == "verified" || p.Trace != nil && p.Trace.Kind == "verified" {
				p.Phase = "blueprint"
				p.Trace = &ProgressTrace{Kind: "byproduct-freight-built"}
			}
			emit(p)
		}
		built, issue := planOrder(jointCtx, order, world, validate, jointProgress)
		if ctx.Err() != nil {
			return Result{}, false
		}
		if issue != nil || !retainsFullFreight(want, built) {
			// 分开记录联合施工和原物料报价的退件，避免把后续换档全部归于第一次机位不足。
			why := "同档实装未能同时满足加工量、工地验收和充分开发要求"
			if issue != nil {
				why = issue.Error()
			} else if trial := order.byproductTrial; trial.reduce && trial.other != nil {
				why = trial.other.Error()
			}
			emit(Progress{Phase: "blueprint", Trace: &ProgressTrace{Kind: "byproduct-freight-rejected", Reason: why}})
			return Result{}, false
		}
		acceptHint()
		jointVerified = true
		return built, true
	}
	draft, err := planByproductOrders(quoteCtx, req, world, validate, quote, fullFreight)
	seed, policy := draft.developmentSeed, draft.expansionSeed
	draft.developmentSeed, draft.expansionSeed = nil, nil
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if jointVerified {
		// 与末尾普通 Plan 相同，已按真实运输合同逐星施工，后续仍要扩采、补槽与整包核验。
		emit(Progress{Phase: "verified", Completed: len(draft.Planets), Total: len(draft.Planets)})
		return draft, err
	}
	if err == nil && len(draft.Routes) == 0 && !slices.ContainsFunc(draft.Planets, PlanetPlan.MaterialQuote) {
		if draft.Verified {
			emit(Progress{Phase: "verified", Completed: len(draft.Planets), Total: len(draft.Planets)})
		}
		return draft, nil
	}
	if err == nil && draft.Verified && draft.Development != nil && draft.Development.Completed {
		var built, trial Result
		if seed != nil && policy != nil && seed.request.Preference == "construction" {
			trial = seed.localizeByproductUse(quoteCtx, world, draft, *policy, validate, quote)
		}
		built, err = commissionFactoryChoices(ctx, req, world, draft, trial, rebuild, emit)
		if err == nil {
			return built, nil
		}
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return Result{}, err
	}
	why := "分工报价未完成"
	if err != nil {
		why = err.Error()
	}
	emit(Progress{Phase: "blueprint", Trace: &ProgressTrace{Kind: "commission-rejected", Reason: why}})
	return Plan(ctx, req, world, validate, progress)
}

// retryFullFreight 只在跨星试排的派机退件触发降档时开启。缺矿、缺仓与静态估算不能作此凭据。
func (trial *byproductTrial) retryFullFreight(book Result) bool {
	if !trial.reduce || trial.sourceItem != 0 || trial.storage != nil || book.Verified || len(book.ResourceGaps) > 0 || len(book.Routes) == 0 {
		return false
	}
	var fleet *LocalFleetError
	return errors.As(trial.other, &fleet) && fleet.ItemID > 0 && fleet.Capacity > 0 && fleet.Required > fleet.Capacity &&
		fleet.PeakLoad > 0 && (fleet.PeakInput > 0 || fleet.PeakOutput > 0)
}

// retainsFullFreight 只有同档加工量全部保留、实际施工回执齐全且充分开发完成才放弃原降档后备。
func retainsFullFreight(want quant.Result, built Result) bool {
	if !built.Verified || (built.Status != "ready" && built.Status != "conditional") || built.Development == nil || !built.Development.Completed ||
		len(built.Planets) == 0 || len(built.Planets) != len(built.Actuals) || len(built.ResourceGaps) != 0 ||
		len(want.ByproductTargets) == 0 || !retainsByproductOutput(want, built.Plan) {
		return false
	}
	for _, site := range built.Planets {
		actual, ok := built.Actuals[site.PlanetID]
		if site.MaterialQuote() || !ok || CheckSiteWitness(site, actual) != nil {
			return false
		}
	}
	return true
}

// commissionFactoryChoices 先实装通过重价的迁厂候选。使用：物料报价交给物流终审。
// 边界：换厂同时改变燃料、矿量与副产物，失败时须按整份原报价重建，任务取消不重试。
func commissionFactoryChoices(ctx context.Context, req Request, world World, draft, trial Result, rebuild CommissionSite, progress func(Progress)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if trial.Verified {
		built, err := commissionQuotedFreight(ctx, req, world, trial, rebuild, progress)
		if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return built, err
		}
		progress(Progress{Phase: "blueprint", Trace: &ProgressTrace{Kind: "factory-local-rollback", Reason: err.Error()}})
	}
	return commissionQuotedFreight(ctx, req, world, draft, rebuild, progress)
}

// shipmentQuote 只保留换线影响的账目，副产交付、分工摘要和限制提示沿用获选档。
type shipmentQuote struct {
	planets  []PlanetPlan
	actuals  map[int64]PlanetActual
	routes   []Route
	external []External
	score    float64
	basis    string
}

// commissionQuotedFreight 职责：实装退件后优先恢复同档换线前的报价。使用：互换或直送获选后的首次实装。
// 边界：两份合同分别全量施工，订单或施工器主动取消时均不重试。
func commissionQuotedFreight(ctx context.Context, req Request, world World, draft Result, rebuild CommissionSite, progress func(Progress)) (Result, error) {
	backup := draft.shipmentBackup
	draft.shipmentBackup = nil
	built, err := commissionFreight(ctx, req, world, draft, rebuild, progress)
	if err == nil || backup == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return built, err
	}
	progress(Progress{Phase: "blueprint", Trace: &ProgressTrace{Kind: "route-shortcut-rollback", Reason: err.Error()}})
	draft.Planets, draft.Actuals, draft.Routes, draft.External = backup.planets, backup.actuals, backup.routes, backup.external
	draft.Score, draft.ScoreBasis = backup.score, backup.basis
	return commissionFreight(ctx, req, world, draft, rebuild, progress)
}

// commissionFreight 职责：从运输清单恢复实装合同并逐星施工。使用：报价后终审。
// 边界：不沿用报价回执的验收状态、派机、配船或供电证明。所有建筑和矿路均由施工器重新核验。
func commissionFreight(ctx context.Context, req Request, world World, draft Result, rebuild CommissionSite, progress func(Progress)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	req, profile, err := normalize(req)
	if err != nil {
		return Result{}, err
	}
	planets := make(map[int64]Planet, len(world.Planets))
	for _, body := range world.Planets {
		planets[body.ID] = body
	}
	c := candidate{ctx: ctx, req: req, profile: profile, world: map[int64]*location{}, result: Result{Routes: slices.Clone(draft.Routes)}}
	for _, site := range draft.Planets {
		id := site.PlanetID
		if _, ok := draft.Actuals[id]; !ok || c.world[id] != nil {
			return Result{}, fmt.Errorf("星球 %d 的施工报价缺失或重复", id)
		}
		site.OutboundFleet, site.Inbound = nil, nil
		site.VesselCount, site.StationCount = 0, 0
		c.world[id] = &location{plan: site, planet: planets[id]}
		c.ids = append(c.ids, id)
	}
	for i, route := range c.result.Routes {
		src := c.world[route.FromPlanetID]
		if src == nil || c.world[route.ToPlanetID] == nil {
			return Result{}, fmt.Errorf("航线缺少施工工地")
		}
		if route.VesselLoad > 0 {
			quoted, err := RepriceOrbitRoute(profile, src.planet, c.world[route.ToPlanetID].planet, route)
			if err != nil {
				return Result{}, err
			}
			src.plan.OutboundVesselMW += quoted.VesselPowerMW - route.VesselPowerMW
			route = quoted
			c.result.Routes[i] = quoted
		}
		src.fleet += route.VesselLoad
	}
	if err = c.sizeFreight(false); err != nil {
		return Result{}, err
	}
	result := draft
	result.Routes = c.result.Routes
	result.Verified = false
	result.Planets = nil
	result.Actuals = nil
	for _, id := range c.ids {
		result.Planets = append(result.Planets, c.world[id].plan)
	}
	validator := func(ctx context.Context, p PlanetPlan) (PlanetActual, error) {
		a, err := rebuild(ctx, p, draft.Actuals[p.PlanetID])
		if err == nil {
			err = CheckSiteWitness(p, a)
		}
		return a, err
	}
	// 使用父级施工环境和新的回执集合，不继承报价阶段的候选缓存。
	ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	if id, err := verifyCandidate(ctx, &result, Result{}, assignment{retainedWorksites: true, completeFeedback: true}, world, validator, progress); err != nil {
		return Result{}, fmt.Errorf("星球 %d 的实物物流未通过。%w", id, err)
	}
	if len(result.Planets) != len(result.Actuals) {
		return Result{}, fmt.Errorf("逐星施工回执不完整")
	}
	result.Verified = true
	result.ReconcileExpandedFleet()
	progress(Progress{Phase: "verified", Completed: len(result.Planets), Total: len(result.Planets)})
	return result, nil
}
