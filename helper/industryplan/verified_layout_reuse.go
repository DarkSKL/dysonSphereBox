package industryplan

import "reflect"

// actualFor 只返回与本次施工合同相符的实物回执。手动进口换对端时独立重签端口清单。
func (old verifiedLayout) actualFor(next PlanetPlan, allowRebind bool) (PlanetActual, bool) {
	if old.matches(next) {
		return old.actual, true
	}
	if allowRebind {
		return old.rebindImportPeers(next)
	}
	return PlanetActual{}, false
}

// matches 职责：复用已通过整星验收且物理合同不变的实物；边界：名义用电估计可变，设备、船、货、矿和实际供电不得改动。
func (old verifiedLayout) matches(next PlanetPlan) bool {
	if reflect.DeepEqual(old.site, next) {
		return true
	}
	prior, planned, actual := old.site.Power, next.Power, old.actual.Power
	if prior == nil || planned == nil || actual == nil || prior.RequiredMW == planned.RequiredMW ||
		!finite(planned.RequiredMW) || planned.RequiredMW < 0 || !finite(actual.RequiredMW) || actual.RequiredMW < 0 ||
		!finite(actual.PowerMW) || !finite(actual.ExternalGridMW) ||
		actual.PowerMW+actual.ExternalGridMW+1e-6 < max(planned.RequiredMW, actual.RequiredMW) {
		return false
	}
	check := *prior
	check.RequiredMW = planned.RequiredMW
	priorSite := old.site
	priorSite.Power = &check
	return reflect.DeepEqual(priorSite, next) && verifyPorts(next, old.actual) == nil
}
