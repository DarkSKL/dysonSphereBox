package industryplan

import (
	"errors"
	"maps"

	"DysonSphereBox/helper/factory/statistics/facts"
)

type retainedPowerMargin struct {
	fuelID           int
	mw               float64
	auxiliaryMW      float64
	previousMachines int
}

// sameFactoryPowerRepair 只对保留全部制造工区的纯补电修复使用同轮实耗，仓位、矿源或迁厂反馈仍走各自的分工。
func sameFactoryPowerRepair(policy assignment, previous Result, cause error) bool {
	var measured bool
	loadOnly := func(err error) bool {
		var shortage *PowerLoadError
		if !errors.As(err, &shortage) || shortage.AvailableMW != nil {
			return false
		}
		measured = measured || shortage.MeasuredLayout
		return true
	}
	if !loadOnly(cause) {
		return false
	}
	var batch *siteFeedbackBatch
	if errors.As(cause, &batch) {
		if len(batch.factoryCuts) != 0 || batch.storage.planetID != 0 || len(batch.surveyedMining) != 0 {
			return false
		}
		for _, extra := range batch.others {
			if !loadOnly(extra.err) {
				return false
			}
		}
	}
	if !measured {
		return false
	}
	for _, site := range previous.Planets {
		if len(site.BlockIDs) != len(site.Plan.Productions) {
			return false
		}
		for _, block := range site.BlockIDs {
			if block == "" || policy.moves[block] != site.PlanetID {
				return false
			}
		}
	}
	return true
}

// retainCheckedGenerators 职责：在大型分工返工时带回已通过逐星施工的机组。使用：优先尝试保持供电的候选。
// 边界：只取本轮确有制造、由自动单一燃料机组供电的实物；普通修复仍单独排队，储能和外电不作为容量证据。
func retainCheckedGenerators(req Request, policy assignment, previous Result, cause error) (assignment, bool) {
	if req.Preference != "construction" || !req.EnablePower || !req.EnableFuel || policy.retainedWorksites {
		return policy, false
	}
	measuredRepair := req.byproductTrial == nil && sameFactoryPowerRepair(policy, previous, cause)
	var catalog *facts.Catalog
	if measuredRepair {
		catalog, _ = facts.Load()
	}
	changed, calibrated := false, false
	for _, site := range previous.Planets {
		if len(site.Plan.Productions) == 0 || req.energyChoice(site.PlanetID).Mode != "auto" {
			continue
		}
		power := previous.Actuals[site.PlanetID].Power
		if power == nil || len(power.Sources) != 1 || power.ExternalGridMW != 0 {
			continue
		}
		source := power.Sources[0]
		if source.FuelItemID <= 0 || source.Count < 2 || source.Count != power.Count || source.FacilityID != power.FacilityID ||
			source.FuelItemID != power.FuelItemID || source.Mode != "" || !finite(source.PowerMW) || source.PowerMW <= 0 ||
			!finite(power.RequiredMW) || power.RequiredMW <= 0 || power.RequiredMW > source.PowerMW {
			continue
		}
		// 其它工地补电后会重新分配制棒与发船负荷。同一轮实装已通过的工地以自己的实耗校正下轮估算；
		// 这只是普通主单的一份供电候选，原修复仍排队，新机组、燃料和运力均须实摆。
		if catalog != nil && site.Power != nil && site.Power.Count == source.Count &&
			site.Power.FacilityID == source.FacilityID && site.Power.FuelItemID == source.FuelItemID {
			// 燃料带的分拣器和专用塔按新机组另计。只校正被倍率修正的厂区负荷。
			feed := plannedFuelFeedMW(catalog, source, req.ConstructionInserterLevel)
			load := *site.Power
			load.RequiredMW -= feed
			site.Power = &load
			if updated, ok := policy.withMeasuredPower(site, power.RequiredMW-feed); ok {
				policy, calibrated = updated, true
			}
		}
		if old := policy.checkedGenerators[site.PlanetID]; old == source {
			continue
		}
		if !changed {
			policy.checkedGenerators = maps.Clone(policy.checkedGenerators)
			if policy.checkedGenerators == nil {
				policy.checkedGenerators = make(map[int64]PowerSource)
			}
			changed = true
		}
		policy.checkedGenerators[site.PlanetID] = source
	}
	return policy, changed || calibrated
}

// retainedFactoryPowerMargins 读取已验工地的发电余额及辅机实耗，供同域扩产选择机组。
func retainedFactoryPowerMargins(req Request, previous Result) map[resourceSite]retainedPowerMargin {
	if !req.EnablePower || !previous.Verified {
		return nil
	}
	var margins map[resourceSite]retainedPowerMargin
	catalog, catalogErr := facts.Load()
	for _, site := range previous.Planets {
		p := previous.Actuals[site.PlanetID].Power
		if len(site.Plan.Productions) == 0 || req.energyChoice(site.PlanetID).Mode != "auto" ||
			p == nil || p.Count <= 0 || p.FacilityID <= 0 || p.ExternalGridMW != 0 || !finite(p.RequiredMW) || p.RequiredMW <= 0 {
			continue
		}
		if spare := p.PowerMW - p.RequiredMW; finite(spare) && spare >= 0 {
			if margins == nil {
				margins = make(map[resourceSite]retainedPowerMargin)
			}
			margin := retainedPowerMargin{fuelID: p.FuelItemID, mw: spare}
			if catalogErr == nil && site.Power != nil && site.Plan.MachineCount > 0 && p.FuelItemID > 0 && len(p.Sources) == 1 {
				// 从上档实测总负荷扣除已能按合同重算的制造、矿机和发船用电。
				// 留下的分拣器、塔和无人机等辅机负荷只用于下一档选择机组。
				rest := p.RequiredMW - powerDemand(catalog, &location{plan: site})
				if finite(rest) && rest > 0 {
					margin.auxiliaryMW, margin.previousMachines = rest, site.Plan.MachineCount
				}
			}
			margins[resourceSite{planetID: site.PlanetID, itemID: p.FacilityID}] = margin
		}
	}
	return margins
}

// sourceWithRetainedMargin 按已验工地的用电和备用额度为本档试排机组；燃料、用电及建造数量仍须完整核验。
func (c *candidate) sourceWithRetainedMargin(site *location, choice EnergyChoice, required float64, catalog *facts.Catalog, source PowerSource) PowerSource {
	// 新增制造和货运重新结清后，同一工地上一轮已摆好的最后一台可抵御小幅负荷摆动。
	// 只保留相差一台且单位容量相同的原机组，燃料、配送设备和采集会按新合同一起计算。
	if old, ok := c.checkedGenerators[site.planet.ID]; ok && choice.Mode == "auto" && len(site.plan.Plan.Productions) > 0 &&
		source.Count > 0 && old.Count == source.Count+1 && source.FacilityID == old.FacilityID &&
		source.FuelItemID == old.FuelItemID && source.Factor == old.Factor {
		unit := source.PowerMW / float64(source.Count)
		if unit > 0 && old.PowerMW-source.PowerMW > 0 && old.PowerMW-source.PowerMW <= unit+1e-6 {
			extra, err := c.sourceFor(site, choice, source.PowerMW+unit/2, catalog)
			if err == nil && extra.Count == old.Count && extra.FuelItemID == old.FuelItemID {
				return extra
			}
		}
	}
	margin, ok := c.powerMargins[resourceSite{planetID: site.planet.ID, itemID: source.FacilityID}]
	if !ok || choice.Mode != "auto" || source.FuelItemID != margin.fuelID || source.Count <= 0 ||
		source.PowerMW <= 0 || len(site.plan.Plan.Productions) == 0 {
		return source
	}
	unit := source.PowerMW / float64(source.Count)
	estimated := required
	if margin.previousMachines > 0 && site.plan.Plan.MachineCount > 0 {
		// 已迁走的工序按剩余机台比例折回。燃料开采与运输继续闭合，本档真实图纸重新计量。
		share := min(1., float64(site.plan.Plan.MachineCount)/float64(margin.previousMachines))
		work := powerDemand(catalog, site) + c.req.postPowerShipping[site.planet.ID]
		estimated = max(required, work+share*margin.auxiliaryMW)
	}
	withMargin := estimated + min(margin.mw, unit)
	if withMargin <= source.PowerMW {
		return source
	}
	extra, err := c.sourceFor(site, choice, withMargin, catalog)
	if err == nil && extra.Count > source.Count && (estimated > required || extra.Count == source.Count+1) {
		return extra
	}
	return source
}
