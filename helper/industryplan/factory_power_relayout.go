package industryplan

// 文件职责：给已实摆工地报价一台应对本地配送变化的备选机组。
// 使用：仅在固定原工区的纯实测补电修复中先试；边界：保留原报价，预算不充当实耗或实物回执。

import (
	"slices"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// factoryRelayoutPower 职责：保存原工区的辅机负荷与当地配送货量；使用：重算原址供电；边界：新工区或不同制造机台不采用。
type factoryRelayoutPower struct {
	blocks   []string
	machines []int
	// local 保存旧布局已计费的飞行量。同种货物只预算可能新增的部分。
	local []quant.ItemRate
	// auxiliaryMW 包括旧布局的配送和其它辅机，但不含可按新合同分别重算的额定负荷与燃料辅机。
	auxiliaryMW float64
	warehouse   bool
}

// withFactoryRelayoutPower 职责：只带回同次规划中验过的自动燃料工地；使用：普通保留机组报价之前；边界：不沿用旧机组自耗、额定制造、采矿或派船负荷。
func withFactoryRelayoutPower(req Request, policy assignment, previous Result, cause error) (assignment, bool) {
	if req.Preference != "construction" || !req.EnablePower || !req.EnableFuel || policy.retainedWorksites ||
		len(policy.checkedGenerators) == 0 || req.byproductTrial != nil || req.ConstructionDroneCargo <= 0 ||
		!sameFactoryPowerRepair(policy, previous, cause) {
		return policy, false
	}
	catalog, err := facts.Load()
	if err != nil {
		return policy, false
	}
	var quotes map[int64]factoryRelayoutPower
	for _, site := range previous.Planets {
		actual := previous.Actuals[site.PlanetID]
		source, ok := policy.checkedGenerators[site.PlanetID]
		if !ok || len(site.Plan.Productions) == 0 || actual.LocalFreight == nil || !finite(actual.FuelFeedMW) || actual.FuelFeedMW <= 0 ||
			req.energyChoice(site.PlanetID).Mode != "auto" || site.Power == nil || actual.Power == nil ||
			len(site.Power.Sources) != 1 || len(actual.Power.Sources) != 1 || actual.Power.Sources[0] != source ||
			site.Power.Sources[0] != source || site.Power.ExternalGridMW != 0 || actual.Power.ExternalGridMW != 0 {
			continue
		}
		aux := actual.Power.RequiredMW - actual.FuelFeedMW - powerDemand(catalog, &location{plan: site})
		if !finite(aux) || aux < 0 {
			continue
		}
		if quotes == nil {
			quotes = make(map[int64]factoryRelayoutPower)
		}
		machines := make([]int, len(site.Plan.Productions))
		for i, row := range site.Plan.Productions {
			machines[i] = row.MachineCount
		}
		quotes[site.PlanetID] = factoryRelayoutPower{blocks: site.BlockIDs, machines: machines, local: actual.LocalFreight,
			auxiliaryMW: aux, warehouse: site.PlanetID == previous.StoragePlanetID}
	}
	policy.relayoutPower = quotes
	return policy, len(quotes) != 0
}

// sourceWithFactoryRelayoutPower 职责：核算一条本地支路由带路改成无人机配送时的机组报价；使用：本轮燃料闭环。
// 边界：旧塔配对不是新工地的实测。仅同工区同电源且未加机时多试一台，正常施工仍需复核全负荷、燃料和货运。
func (c *candidate) sourceWithFactoryRelayoutPower(site *location, choice EnergyChoice, required float64, catalog *facts.Catalog, source PowerSource) PowerSource {
	id := site.planet.ID
	prior, ok := c.relayoutPower[id]
	old := c.checkedGenerators[id]
	if !ok || c.req.ConstructionDroneCargo <= 0 || prior.warehouse != (id == c.storage) ||
		source.Count != old.Count || source.FacilityID != old.FacilityID || source.FuelItemID != old.FuelItemID || source.Factor != old.Factor ||
		!slices.Equal(prior.blocks, site.plan.BlockIDs) || len(prior.machines) != len(site.plan.Plan.Productions) {
		return source
	}
	for i, row := range site.plan.Plan.Productions {
		if row.MachineCount != prior.machines[i] {
			return source
		}
	}
	// 逻辑流：1. 扣掉每种货已实测的本地飞行量 => 2. 对可能改走塔的最大一条支路预算 => 3. 按新负荷和燃料配套试增一台。
	supplied, used := factoryLocalFreight(site, true)
	for _, item := range prior.local {
		used[item.ItemID] -= item.RatePerMinute
		supplied[item.ItemID] -= item.RatePerMinute
	}
	var extraRate float64
	for item, rate := range used {
		extraRate = max(extraRate, min(rate, supplied[item]))
	}
	if !finite(extraRate) || extraRate <= 0 {
		return source
	}
	reserve := forecastDroneMW(site.planet, extraRate, c.req.ConstructionDroneCargo)
	work := powerDemand(catalog, site) + c.req.postPowerShipping[id]
	quoted := max(required, work+prior.auxiliaryMW+reserve)
	if quoted+plannedFuelFeedMW(catalog, source, c.req.ConstructionInserterLevel) <= source.PowerMW+1e-6 {
		return source
	}
	next, err := c.sourceFor(site, choice, quoted, catalog)
	if err == nil && next.Count == source.Count+1 {
		return next
	}
	return source
}
