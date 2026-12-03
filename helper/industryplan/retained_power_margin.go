package industryplan

import "DysonSphereBox/helper/factory/statistics/facts"

type retainedPowerMargin struct {
	fuelID int
	mw     float64
}

// retainedFactoryPowerMargins 读取实际验收的同星发电余额，仅用于自动供电的已有制造工地。
func retainedFactoryPowerMargins(req Request, previous Result) map[resourceSite]retainedPowerMargin {
	if !req.EnablePower || !previous.Verified {
		return nil
	}
	var margins map[resourceSite]retainedPowerMargin
	for _, site := range previous.Planets {
		p := previous.Actuals[site.PlanetID].Power
		if len(site.Plan.Productions) == 0 || req.energyChoice(site.PlanetID).Mode != "auto" ||
			p == nil || p.Count <= 0 || p.FacilityID <= 0 || p.ExternalGridMW != 0 || !finite(p.RequiredMW) || p.RequiredMW <= 0 {
			continue
		}
		if spare := p.PowerMW - p.RequiredMW; finite(spare) && spare > 0 {
			if margins == nil {
				margins = make(map[resourceSite]retainedPowerMargin)
			}
			margins[resourceSite{planetID: site.PlanetID, itemID: p.FacilityID}] = retainedPowerMargin{fuelID: p.FuelItemID, mw: spare}
		}
	}
	return margins
}

// sourceWithRetainedMargin 只在已核验电源仍承担当轮制造时用其备用额度试排机组。
// 实际功率、燃料和设备数量仍由原方案重新计算，备用功率不计入负荷或用电报告。
func (c *candidate) sourceWithRetainedMargin(site *location, choice EnergyChoice, required float64, catalog *facts.Catalog, source PowerSource) PowerSource {
	margin, ok := c.powerMargins[resourceSite{planetID: site.planet.ID, itemID: source.FacilityID}]
	if !ok || choice.Mode != "auto" || source.FuelItemID != margin.fuelID || source.Count <= 0 ||
		source.PowerMW <= 0 || len(site.plan.Plan.Productions) == 0 {
		return source
	}
	unit := source.PowerMW / float64(source.Count)
	withMargin := required + min(margin.mw, unit)
	if withMargin <= source.PowerMW {
		return source
	}
	extra, err := c.sourceFor(site, choice, withMargin, catalog)
	if err == nil && extra.Count == source.Count+1 {
		return extra
	}
	return source
}
