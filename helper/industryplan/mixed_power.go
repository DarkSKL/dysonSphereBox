package industryplan

// 文件职责：在逐塔货量与船时不变的条件下核算不同航程的混合耗电上限。
// 使用：按发货星、货物汇总。边界：仅用于满载航线，缺少逐条航时、扣电或发船频率时沿用原单航向上界。

import "math"

// sailingPoint 只存一次完整航程的占船时间和扣电，不用出发星或产量决定上界。
type sailingPoint struct{ seconds, energy float64 }

// mixedPowerLimit 令每条航线的单次扣电 E 不超过 λT+β，乘各自的发船频率再求和，
// 总功率不超过 λ×总船时+β×总船次。逐槽验收固定后两者，分流去向可以改变。
// 首末航程只决定试用斜率，截距必须覆盖中间所有航程，不能直接用首末连线。
func mixedPowerLimit(c FleetCargo, routes []sailingPoint) float64 {
	if len(routes) < 2 || !(c.TripsPerShipSecond > 0 && c.MaxVesselMW > 0 && c.MaxTripEnergyMJ > 0) {
		return 0
	}
	lo, hi := routes[0], routes[0]
	for _, r := range routes {
		if !finite(r.seconds) || !finite(r.energy) || r.seconds <= 0 || r.energy <= 0 || r.energy > c.MaxTripEnergyMJ {
			return 0
		}
		if r.seconds < lo.seconds || r.seconds == lo.seconds && r.energy > lo.energy {
			lo = r
		}
		if r.seconds > hi.seconds || r.seconds == hi.seconds && r.energy > hi.energy {
			hi = r
		}
	}
	if lo.seconds == hi.seconds {
		return 0
	}
	lambda := max(0, (hi.energy-lo.energy)/(hi.seconds-lo.seconds))
	if !finite(lambda) {
		return 0
	}
	beta := 0.
	for _, r := range routes {
		beta = max(beta, math.FMA(-lambda, r.seconds, r.energy))
	}
	// λ=0 由单次最高扣电给出另一独立上界，留出逐槽配平的浮点尾差。
	q := min(c.MaxTripEnergyMJ*c.TripsPerShipSecond, math.FMA(beta, c.TripsPerShipSecond, lambda)) * (1 + 1e-8)
	if !finite(q) || q <= 0 || q >= c.MaxVesselMW {
		return 0
	}
	return q
}

// DispatchPowerMW 返回该货槽按已验收船时、发船量分摊的持续功率上界。缺少完整凭证时按最耗电方向计算。
func (c FleetCargo) DispatchPowerMW() float64 {
	if c.FlowVesselMW > 0 && c.FlowVesselMW < c.MaxVesselMW && c.TripsPerShipSecond > 0 && c.MaxTripEnergyMJ > 0 {
		return c.VesselLoad * c.FlowVesselMW
	}
	return c.VesselLoad * c.MaxVesselMW
}
