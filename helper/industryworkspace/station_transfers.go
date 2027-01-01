package industryworkspace

// 文件职责：在生产、矿路和外供已经确定后，集中小批接货与低负荷直发。
// 使用：收发隔离之后，沿用本次核验的整星实物。边界：试排只改运输，不能挪用其它星的机位、船时、充电或供料。

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// hasSmallIntakes 判断同种货是否有可合并的小额进料。以满载一船和一小时为界，独立交付仓和应急补槽不参与。
func hasSmallIntakes(p industryplan.PlanetPlan, a industryplan.PlanetActual) bool {
	counts := map[int]int{}
	cargo := map[int]float64{}
	for _, c := range p.Inbound {
		cargo[c.ItemID] = c.Cargo
	}
	for _, s := range a.InboundSinks {
		if !s.Direct && s.Reserve == 0 {
			counts[s.ItemID]++
		}
	}
	for _, s := range a.InboundSinks {
		if counts[s.ItemID] > 1 && !s.Relay && !s.Direct && s.Reserve == 0 && s.RatePerMinute > 0 && s.RatePerMinute*60 < cargo[s.ItemID] {
			return true
		}
	}
	return false
}

// preferStationTransfers 职责：按星聚合一次试排。使用：有多座小额直收塔，或同货发塔数超过存档空闲组位时。
// 边界：不重做早期分工。沿用原矿机见证、带量与补给合同，之后仍须重新分图、逐槽验收并复核整线启动。
func preferStationTransfers(ctx context.Context, plan *industryplan.Result, workers int, free uint64,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) error {
	limit := bits.OnesCount64(free & stationGroupBits)
	counts := map[int]int{}
	outbound := map[int64][]industryplan.Route{}
	for _, a := range plan.Actuals {
		for _, t := range a.Fleet {
			for _, c := range t.Cargo {
				counts[c.ItemID]++
			}
		}
	}
	for _, r := range plan.Routes {
		if r.VesselLoad > 0 {
			outbound[r.FromPlanetID] = append(outbound[r.FromPlanetID], r)
		}
	}
	var jobs []freightSiteJob
	for _, p := range plan.Planets {
		id := p.PlanetID
		old := plan.Actuals[id]
		prior, _ := old.Artifact.(*verifiedConstruction)
		if prior == nil || !p.ManualRoutes || old.Power == nil {
			continue
		}
		sources, lanes := map[int]int{}, map[int]int{}
		for _, t := range old.Fleet {
			for _, c := range t.Cargo {
				sources[c.ItemID]++
			}
		}
		for _, r := range outbound[id] {
			lanes[r.ItemID]++
		}
		var pool []int
		sign := false
		for _, c := range p.OutboundFleet {
			i, n := c.ItemID, sources[c.ItemID]
			if limit <= 0 || counts[i] <= limit || n < 2 {
				continue
			}
			// 多塔合计负荷不超过每塔一船，且集中后至少能释放一座发塔，才试本地归集。
			if c.VesselLoad <= float64(n) && math.Ceil(c.VesselLoad/float64(max(1, p.VesselsPerStation))) < float64(n) {
				pool = append(pool, i)
			}
			if lanes[i] > 1 && len(p.Mines) > 0 && len(old.SailingShares) == 0 {
				sign = true
			}
		}
		small := !prior.triedIntakes && hasSmallIntakes(p, old)
		if !small && !sign && len(pool) == 0 {
			continue
		}
		job := freightSiteJob{id: id, work: freightRebuildWork(plan.Actuals[id]), reason: "按实装吞吐量核对进料中转与分航程派船"}
		job.run = func() freightSiteOutcome {
			in, err := load(ctx, p)
			if err != nil {
				return freightSiteOutcome{err: err}
			}
			prior.searchHints.restore(&in.Plan)
			in.Options.SingleVesselCargo = prior.singleCargo
			in.Options.IsolateInbound = prior.isolated
			in.Options.PreferDirectInbound = prior.preferDirectInbound
			in.Options.SeparateExportPairs = slices.Clone(prior.separate)
			in.Options.NearbyFreight = prior.nearbyFreight
			in.Options.RequiredMiningOnly = prior.requiredOnly
			in.Options.ArrivalRates = prior.arrivals
			in.Options.ArrivalWarehouses = prior.warehouses
			in.Options.SailingRoutes = outbound[id]
			in.Options.ConsolidateIntakes = true
			run := func(items []int) (industryplan.PlanetActual, error) {
				in.Options.RelayExports = items
				after, err := build(ctx, in, prior.witness)
				if err == nil {
					err = checkExportSite(p, old, after, in.Options.SeparateExportPairs)
				}
				if err == nil && !withinStartupPower(after) {
					err = fmt.Errorf("集中后同时预充超过原电网余量")
				}
				return after, err
			}
			after, err := run(pool)
			if err != nil && len(pool) > 0 && (sign || small) && ctx.Err() == nil {
				// 集中直发可能增加无人机耗电。保留原来出带，只按每个发货口已有的货量重签航程。
				after, err = run(nil)
			}
			if err != nil {
				return freightSiteOutcome{reason: "保留原塔。" + err.Error()}
			}
			if len(after.Fleet) >= len(old.Fleet) && len(after.InboundSinks) >= len(old.InboundSinks) && len(after.SailingShares) <= len(old.SailingShares) {
				return freightSiteOutcome{reason: "收发塔和派船分工未改善，保留原图"}
			}
			return freightSiteOutcome{actual: &after, reason: fmt.Sprintf("派船塔 %d 至 %d 座，接收槽 %d 至 %d 个，按航程分配 %d 座塔", len(old.Fleet), len(after.Fleet), len(old.InboundSinks), len(after.InboundSinks), len(after.SailingShares))}
		}
		jobs = append(jobs, job)
	}
	return rebuildFreightBatch(ctx, plan, jobs, workers, progress)
}
