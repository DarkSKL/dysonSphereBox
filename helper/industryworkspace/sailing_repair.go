package industryworkspace

// 文件职责：在原分工与收货槽已核定后，给同时预充有缺口的工地再试一份按航程分塔的船单。
// 使用：逐星恢复完整施工和分图，再按真实槽对复核。边界：不调整配方、矿产、电源、补给或对外货量。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// checkSailingFractions 职责：对比按实槽匹配的派船行与已核价的各航向份额。使用：逐槽验收。
// 边界：直供塔须按原带路证据核实速率。重签后原出带量单独记录，不能拿新船时占比替代。
func checkSailingFractions(s *freightSlot, got map[int64]float64, rate, original float64) error {
	if direct := s.power.DirectRatePerMinute; direct != 0 {
		if !(direct > 0) || s.local == 2 || len(s.sailings) == 0 {
			return fmt.Errorf("星球 %d 塔 #%d 直供签收与货槽身份不符", s.tower.id, s.tower.index)
		}
		original = direct
	}
	if len(s.sailings) != len(got) || s.local != 2 && !freightEqual(rate, original) {
		return fmt.Errorf("星球 %d 塔 #%d 货物 %d 远近分流后的航向或直供带速率不符", s.tower.id, s.tower.index, s.item)
	}
	for to, share := range s.sailings {
		if !(share > shareNoise) || !(got[to] > shareNoise) || !freightEqual(got[to], share) {
			return fmt.Errorf("星球 %d 塔 #%d 货物 %d 至 %d 的实际份额与分航程充电依据不符", s.tower.id, s.tower.index, s.item, to)
		}
	}
	return nil
}

// checkSailingSupplies 由原始星际航线重新计算每个参与分塔的货槽。分给同星的多张运单按相同份额同时核销。
func checkSailingSupplies(p industryplan.PlanetPlan, next industryplan.PlanetActual, routes []industryplan.Route) error {
	if len(next.SailingShares) == 0 {
		return nil
	}
	// 物料重排可能只指定了部分货种，实物验收必须按整星原始航线复核所有签收份额。
	if len(p.OrbitRoutes) > 0 {
		routes = p.OrbitRoutes
	}
	if !p.ManualRoutes || p.MaterialQuote() || len(routes) == 0 {
		return fmt.Errorf("分航程配船缺少完整的指定站对合同")
	}
	// 同货在不同曲速区间亦可按真实发货口拆船，须执行下方相同的逐航向复算。
	orbitSplit := map[int]bool{}
	if len(p.OrbitRoutes) > 0 {
		class := map[int]bool{}
		for _, r := range p.OrbitRoutes {
			if warp, ok := class[r.ItemID]; ok && warp != (r.WarperRatePerMinute > 0) {
				orbitSplit[r.ItemID] = true
			}
			class[r.ItemID] = r.WarperRatePerMinute > 0
		}
	}
	mined := make(map[int]bool)
	for _, mine := range p.Mines {
		if mine.RatePerMinute > 0 {
			mined[mine.ItemID] = true
		}
	}
	type totals struct{ load, trips, power, warp, energy, rate, peak float64 }
	legs := make(map[int]map[int64]totals)
	for _, r := range routes {
		if r.FromPlanetID != p.PlanetID || r.ToPlanetID == p.PlanetID || !(r.VesselLoad > 0 && r.RoundTripSeconds > 0 && r.VesselEnergyMJ > 0 && r.WarperRatePerMinute >= 0) {
			return fmt.Errorf("分航程配船的航时、出发星或补给参数不完整")
		}
		if legs[r.ItemID] == nil {
			legs[r.ItemID] = make(map[int64]totals)
		}
		z := legs[r.ItemID][r.ToPlanetID]
		z.load += r.VesselLoad
		z.rate += r.RatePerMinute
		z.trips += r.VesselLoad / r.RoundTripSeconds
		z.power += r.VesselLoad / r.RoundTripSeconds * r.VesselEnergyMJ
		z.warp += r.WarperRatePerMinute
		z.energy = max(z.energy, r.VesselEnergyMJ)
		z.peak = max(z.peak, r.VesselEnergyMJ/r.RoundTripSeconds)
		legs[r.ItemID][r.ToPlanetID] = z
	}
	used := make(map[int]map[int64]float64)
	seen := make(map[int32]bool)
	count := make(map[int]int)
	for _, station := range next.Fleet {
		shares, ok := next.SailingShares[station.BuildingIndex]
		if !ok {
			continue
		}
		if seen[station.BuildingIndex] || len(shares) == 0 {
			return fmt.Errorf("分航程配船重复或缺少货物")
		}
		seen[station.BuildingIndex] = true
		matched := 0
		for _, c := range station.Cargo {
			row, ok := shares[c.ItemID]
			if !ok {
				continue
			}
			if len(row) == 0 || !mined[c.ItemID] && !orbitSplit[c.ItemID] || !(c.FlowVesselMW >= 0 && c.FlowVesselMW <= c.MaxVesselMW) {
				return fmt.Errorf("物品 %d 缺少矿源或发船功率依据", c.ItemID)
			}
			if used[c.ItemID] == nil {
				used[c.ItemID] = map[int64]float64{}
			}
			var want totals
			for dest, f := range row {
				l, exists := legs[c.ItemID][dest]
				if !exists || !(f > shareNoise && f <= 1+1e-9) {
					return fmt.Errorf("物品 %d 至 %d 的航线未签约或份额无效", c.ItemID, dest)
				}
				want.load += f * l.load
				want.rate += f * l.rate
				want.trips += f * l.trips
				want.power += f * l.power
				want.warp += f * l.warp
				want.energy = max(want.energy, l.energy)
				want.peak = max(want.peak, l.peak)
				used[c.ItemID][dest] += f
			}
			if c.DirectRatePerMinute != 0 && (!(c.DirectRatePerMinute > 0) || !freightEqual(want.rate, c.DirectRatePerMinute)) {
				return fmt.Errorf("塔 #%d 物品 %d 直供带路与实际发运量不符", station.BuildingIndex, c.ItemID)
			}
			if !freightEqual(want.load, c.VesselLoad) || !freightEqual(want.trips, c.TripsPerShipSecond*c.VesselLoad) ||
				!freightEqual(want.warp, c.WarperRatePerMinute) || !(want.peak <= c.MaxVesselMW && want.energy <= c.MaxTripEnergyMJ && want.power <= c.DispatchPowerMW()+1e-8) {
				return fmt.Errorf("塔 #%d 物品 %d 的逐航向船时、频率、曲速或扣电与分配回执不符", station.BuildingIndex, c.ItemID)
			}
			count[c.ItemID]++
			matched++
		}
		if matched != len(shares) {
			return fmt.Errorf("分航程配船缺少对应发货槽")
		}
	}
	if len(seen) != len(next.SailingShares) {
		return fmt.Errorf("存在未安装的分航程派船塔")
	}
	for _, s := range next.Fleet {
		for _, c := range s.Cargo {
			if used[c.ItemID] != nil {
				count[c.ItemID]--
			}
		}
	}
	for item, m := range used {
		if count[item] != 0 || len(m) != len(legs[item]) {
			return fmt.Errorf("物品 %d 分航程后没有覆盖全部发货槽或去向", item)
		}
		for dest, f := range m {
			if !freightEqual(f, 1) {
				return fmt.Errorf("物品 %d 至 %d 的分航程总份额为 %g", item, dest, f)
			}
		}
	}
	return nil
}

// chargingPeaks 汇总分图读回的全部物流塔上限，包括没有星际派船凭证的行星内物流站。
func (b *Bundle) chargingPeaks() map[int64]float64 {
	peak := map[int64]float64{}
	for _, e := range b.Report.External {
		if e.Kind == "charging-peak" {
			peak[e.PlanetID] += e.PowerMW
		}
	}
	return peak
}

// repairSailingArrivals 只追踪此次分航程后多出的独立收货口。使用与主流程相同的实测进度和有限上界。
// 边界：分航程候选已隔离，成功重建后还要重新分图、逐塔配船及整星复核。其它错误保留原退件。
func (a arrivalRepairs) repairSailingArrivals(ctx context.Context, b *Bundle, issue error, rebuild func(arrivalShortfall) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var missing arrivalShortfall
	if a == nil || !errors.As(issue, &missing) || len(missing) == 0 {
		return issue
	}
	if err := a.advance(b, missing); err != nil {
		return fmt.Errorf("分航程后补仓未收敛，%w", err)
	}
	return rebuild(missing)
}

// checkSailingPower 同时核实改派船队与为它扩容的收货星。任一星仍需分批即拒绝这轮改派。
func (b *Bundle) checkSailingPower(extra arrivalRepairs) error {
	receivers := map[int64]bool{}
	for k := range extra {
		receivers[k.id] = true
	}
	return b.checkRebuiltPower(receivers)
}

// checkRebuiltPower 按终局实物检查重新配船与重新接货的所有工地，不能把少用一座中转塔视作供电已通过。
func (b *Bundle) checkRebuiltPower(receivers map[int64]bool) error {
	return b.checkStartupPower(receivers, true)
}

// checkStartupPower 按分图实物共同核实机组余量与充电峰值。航线重排还须检查所有已分航程的发货星。
func (b *Bundle) checkStartupPower(receivers map[int64]bool, includeSailings bool) error {
	peak := b.chargingPeaks()
	for _, p := range b.Plan.Planets {
		id := p.PlanetID
		actual := b.Plan.Actuals[id]
		if !receivers[id] && (!includeSailings || len(actual.SailingShares) == 0) {
			continue
		}
		s, ok := b.startup[id]
		if !ok || actual.Power == nil || s.peak <= 0 || !(s.reserve >= 0 && peak[id] >= float64(s.peak)*.00006-1e-8) {
			return fmt.Errorf("星球 %d 重建后缺少完整的分图预充凭证", id)
		}
		available := actual.Power.PowerMW + actual.Power.ExternalGridMW
		if !(peak[id]+s.reserve <= available) {
			return fmt.Errorf("星球 %d 重建后同时预充与待机供料共需 %.6f MW，实装可供 %.6f MW", id, peak[id]+s.reserve, available)
		}
	}
	return nil
}

// trySailingRepair 只在已知充电峰值超过预留后的容量时重排。任何退件均可保留前一份完整实物，按分批预充交付。
func (b *Bundle) trySailingRepair(ctx context.Context, base industryplan.Result, load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) (*industryplan.Result, error) {
	if b.Report.RemoteGroup != 0 || len(b.startup) == 0 {
		return nil, ctx.Err()
	}
	peak := b.chargingPeaks()
	var next *industryplan.Result
	for _, p := range base.Planets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := p.PlanetID
		original := b.Plan.Actuals[id]
		s, ok := b.startup[id]
		if !ok || !p.ManualRoutes || len(p.Mines) == 0 || len(original.Fleet) < 2 || original.Power == nil || len(original.SailingShares) != 0 {
			continue
		}
		capacity := original.Power.PowerMW + original.Power.ExternalGridMW
		if peak[id]+s.reserve <= capacity {
			continue
		}
		prior, ok := original.Artifact.(*verifiedConstruction)
		if !ok || prior == nil {
			continue
		}
		in, err := load(ctx, p)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if progress != nil {
				progress(industryplan.Progress{Phase: "packaging", PlanetID: id, Trace: &industryplan.ProgressTrace{Kind: "sailing-fallback", Reason: err.Error()}})
			}
			continue
		}
		prior.searchHints.restore(&in.Plan)
		in.Options.SeparateExportPairs = prior.separate
		in.Options.SingleVesselCargo = prior.singleCargo
		in.Options.IsolateInbound = prior.isolated
		in.Options.RequiredMiningOnly = prior.requiredOnly
		in.Options.ArrivalRates = prior.arrivals
		in.Options.ArrivalWarehouses = prior.warehouses
		for _, r := range b.Plan.Routes {
			if r.FromPlanetID == id && r.VesselLoad > 0 {
				in.Options.SailingRoutes = append(in.Options.SailingRoutes, r)
			}
		}
		if len(in.Options.SailingRoutes) < 2 {
			continue
		}
		emit := func(kind, reason string) {
			if progress != nil {
				progress(industryplan.Progress{Phase: "blueprint", PlanetID: id, Trace: &industryplan.ProgressTrace{Kind: kind, Reason: reason}})
			}
		}
		emit("site-start", "实装预充超出余量，按航程分配中继船时")
		rebuilt, err := build(ctx, in, prior.witness)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			err = checkExportSite(p, original, rebuilt, in.Options.SeparateExportPairs)
		}
		if err != nil {
			emit("site-checked", err.Error())
			continue
		}
		if len(rebuilt.SailingShares) == 0 || !withinStartupPower(rebuilt) {
			emit("site-checked", "按航程分塔仍需分批预充，保留原图")
			continue
		}
		if next == nil {
			copy := base
			copy.Actuals = maps.Clone(base.Actuals)
			copy.Planets = slices.Clone(base.Planets)
			next = &copy
		}
		next.Actuals[id] = rebuilt
		emit("site-checked", "分航程船单通过单星供电与补给复核，待核收货槽")
	}
	if next != nil {
		next.ReconcileExpandedFleet()
	}
	return next, ctx.Err()
}
