package industryworkspace

// 文件职责：按独立整船缺口决定是否值得在发货星集中直供船单。
// 使用：真实货槽已实配且接收星仍需补仓时。边界：已有直供带、共塔船队、用电和在途验收均保留。

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// freightCheckpoint 保留直供改派前的货单与接收槽进度。后续只替换获选回执和工地顶层结算，原矿路和图纸只读。
type freightCheckpoint struct {
	plan            industryplan.Result
	repairs         arrivalRepairs
	separated       map[int64]bool
	groupOverloaded bool
}

// checkpointFreight 隔离试排产生的补仓、收发隔离和实装船数，任一星未通过均可整批回退。
func checkpointFreight(plan industryplan.Result, repairs arrivalRepairs, separated map[int64]bool, groupOverloaded bool) *freightCheckpoint {
	plan.Actuals = maps.Clone(plan.Actuals)
	plan.Planets = slices.Clone(plan.Planets)
	return &freightCheckpoint{plan: plan, repairs: maps.Clone(repairs), separated: maps.Clone(separated), groupOverloaded: groupOverloaded}
}

// directPressureItems 只选有多个物理直供口且实际接收端出现独立整船缺口的多航向合同。
// 储量和生产上限由单星重建验证，本处只缩小需要重算的工地范围。
func (b *Bundle) directPressureItems(missing arrivalShortfall) map[int64][]industryplan.Route {
	affected := map[freightKey]bool{}
	destinations := map[freightKey]map[int64]bool{}
	for _, r := range b.Plan.Routes {
		if !(r.VesselLoad > 0) {
			continue
		}
		key := freightKey{r.FromPlanetID, r.ItemID}
		if missing[r.ToPlanetID][r.ItemID].count() > 0 {
			affected[key] = true
		}
		if destinations[key] == nil {
			destinations[key] = map[int64]bool{}
		}
		destinations[key][r.ToPlanetID] = true
	}
	for key := range affected {
		n := 0
		for _, tower := range b.freight.towers[key.id] {
			s := tower.slot(key.item)
			if s == nil || s.remote != 1 || !(s.load > 0) {
				continue
			}
			if s.local == 2 || len(s.sailings) > 0 {
				n = 0
				break
			}
			n++
		}
		if n < 2 || len(destinations[key]) < 2 {
			delete(affected, key)
		}
	}
	orders := map[int64][]industryplan.Route{}
	for _, r := range b.Plan.Routes {
		if r.VesselLoad > 0 && affected[freightKey{r.FromPlanetID, r.ItemID}] {
			orders[r.FromPlanetID] = append(orders[r.FromPlanetID], r)
		}
	}
	return orders
}

// tryDirectSailings 将零散直供按目的星集中。每个来源只试一次，成功后先重新分图和对账，再按新缺口补收货槽。
// 逻辑流：恢复原施工偏好和矿路 => 每塔保持出带件数与配船数 => 重验机位和预充 => 按实物回读新站对。
func (b *Bundle) tryDirectSailings(ctx context.Context, plan *industryplan.Result, missing arrivalShortfall,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) (bool, error) {
	orders := b.directPressureItems(missing)
	changed := false
	for _, p := range plan.Planets {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		id := p.PlanetID
		before := plan.Actuals[id]
		prior, _ := before.Artifact.(*verifiedConstruction)
		if !p.ManualRoutes || len(orders[id]) == 0 || len(p.Mines) == 0 || prior == nil || len(before.SailingShares) > 0 {
			continue
		}
		in, err := load(ctx, p)
		if err != nil {
			return false, err
		}
		prior.searchHints.restore(&in.Plan)
		in.Options.SeparateExportPairs = prior.separate
		in.Options.SingleVesselCargo = prior.singleCargo
		in.Options.IsolateInbound = prior.isolated
		in.Options.RequiredMiningOnly = prior.requiredOnly
		in.Options.ArrivalRates = prior.arrivals
		in.Options.ArrivalWarehouses = prior.warehouses
		in.Options.SailingRoutes = orders[id]
		emit := func(kind, why string) {
			if progress != nil {
				progress(industryplan.Progress{Phase: "blueprint", PlanetID: id, Trace: &industryplan.ProgressTrace{Kind: kind, Reason: why}})
			}
		}
		emit("site-start", "收货端缺整船仓位，按目的星集中直供塔发船")
		after, err := build(ctx, in, prior.witness)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err == nil {
			err = checkExportSite(p, before, after, in.Options.SeparateExportPairs)
		}
		if err != nil {
			emit("site-checked", err.Error())
			continue
		}
		committed := 0
		for _, t := range after.Fleet {
			for _, s := range t.Cargo {
				if s.DirectRatePerMinute > 0 {
					committed++
				}
			}
		}
		if committed == 0 || !withinStartupPower(after) {
			emit("site-checked", "直供航线无法集中或超出预充预算，保留原船单")
			continue
		}
		plan.Actuals[id] = after
		changed = true
		emit("site-checked", fmt.Sprintf("已按原带量集中 %d 个直供口，重新核对各目的星整船余量", committed))
	}
	if changed {
		plan.ReconcileExpandedFleet()
	}
	return changed, ctx.Err()
}
