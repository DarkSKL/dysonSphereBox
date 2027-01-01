package industryplan

// 文件职责：保留原始航线分工和补给类别，按两端整轨道中心距重新计量物流负荷。
// 使用：正式合同归档前重报单条已签航线。边界：不改变星球排序、货流、目的地或共享塔设置。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/transport"
)

// RepriceOrbitRoute 职责：按全相位包络重报原航线的船时、船数、扣电和功率。
// 使用：传入已按同一配置计量的正流量航线，返回值覆盖原航线；失败时保留输入并报告原因。
// 边界：无轨道记录的旧离线世界沿用旧值。单侧缺证、矛盾父链及不能保持原补给的航线均明确退件。
func RepriceOrbitRoute(profile transport.VesselProfile, a, b Planet, r Route) (Route, error) {
	if a.Orbit == nil && b.Orbit == nil {
		return r, nil
	}
	fail := func(reason string) (Route, error) {
		return r, fmt.Errorf("星球 %d 至 %d 的物品 %d 轨道报价失败：%s", a.ID, b.ID, r.ItemID, reason)
	}
	if a.ID == b.ID || r.FromPlanetID != a.ID || r.ToPlanetID != b.ID {
		return fail("航线两端与轨道记录不一致")
	}
	lo, hi, known := OrbitCenterBounds(a, b)
	if !known {
		return fail("缺少完整的原版轨道或恒星坐标")
	}
	if !(r.Distance > 0 && r.Distance >= lo && r.Distance <= hi) {
		return fail("原航线中心距超出整轨道包络")
	}
	if !(r.RatePerMinute > 0 && profile.Cargo > 0 && r.WarperRatePerMinute >= 0) ||
		!finite(r.RatePerMinute) || !finite(profile.Cargo) || !finite(r.WarperRatePerMinute) {
		return fail("原货量、船舱或翘曲器合同无效")
	}
	warped := r.WarperRatePerMinute > 0
	if warped {
		want := 2 * r.RatePerMinute / profile.Cargo
		if !finite(want) || math.Abs(r.WarperRatePerMinute-want) > 1e-9*want {
			return fail("原曲速补给与每次满船两件翘曲器不符")
		}
	}
	from, to := a.dispatchRadius(), b.dispatchRadius()
	round, outbound, mj, err := profile.OrbitDispatchTimes(lo, hi, from, to, warped)
	if err != nil {
		return fail(err.Error())
	}
	next := r
	next.OrbitMinMeters = lo + from + to
	next.OrbitMaxMeters = hi + from + to
	next.Distance = hi
	next.RoundTripSeconds, next.OutboundSeconds = round, outbound
	next.VesselEnergyMJ = mj
	next.VesselLoad = r.RatePerMinute / (profile.Cargo * 60 / round)
	next.VesselPowerMW = mj * r.RatePerMinute / profile.Cargo / 60
	if !(next.VesselLoad > 0 && next.VesselPowerMW > 0) || !finite(next.VesselLoad) || !finite(next.VesselPowerMW) {
		return fail("满船负荷或持续功率超出计算范围")
	}
	return next, nil
}

// quotedDirectChargeMW 试算未分组的直供塔同时充电时必须保留的派船功率。
// 使用：常规快照报价已见缺口时，再按实装的整轨道口径确认。边界：混用曲速可另行分组，不能用整货最高功率要求补电。
func (c *candidate) quotedDirectChargeMW(site *location) float64 {
	p := &site.plan
	if p.Power == nil || p.Power.ExternalGridMW != 0 || p.Power.PowerMW <= 0 || len(p.Mines) == 0 {
		return 0
	}
	var estimate float64
	for _, cargo := range p.OutboundFleet {
		estimate += cargo.VesselLoad * cargo.MaxVesselMW
	}
	if estimate <= p.Power.PowerMW {
		return 0
	}
	type charge struct {
		warp       bool
		load, peak float64
	}
	items := make(map[int]charge)
	for _, r := range c.result.Routes {
		if r.FromPlanetID != p.PlanetID || r.VesselLoad <= 0 {
			continue
		}
		to := c.world[r.ToPlanetID]
		if to == nil {
			return 0
		}
		lane, err := RepriceOrbitRoute(c.profile, site.planet, to.planet, r)
		if err != nil || !(lane.RoundTripSeconds > 0 && lane.VesselEnergyMJ > 0) {
			return 0
		}
		v, ok := items[r.ItemID]
		if ok && v.warp != (lane.WarperRatePerMinute > 0) {
			return 0
		}
		v.warp = lane.WarperRatePerMinute > 0
		v.load += lane.VesselLoad
		v.peak = max(v.peak, lane.VesselEnergyMJ/lane.RoundTripSeconds)
		items[r.ItemID] = v
	}
	// 塔间按带量改派船时也不改变整货船时和原充电上界。只计此项，不把滑块档位或折减预留算成持续负荷。
	var required float64
	for _, cargo := range p.OutboundFleet {
		v := items[cargo.ItemID]
		required += v.load * v.peak
	}
	if finite(required) && required > p.Power.PowerMW+1e-6 {
		return required
	}
	return 0
}
