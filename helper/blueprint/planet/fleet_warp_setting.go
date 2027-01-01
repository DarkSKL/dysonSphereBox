package planet

// 文件职责：按同塔全部已签航向的派遣距离包络，选择原版星际塔可编码的曲速阈值。
// 使用：完成分航向配船和补给后，由调用方按最终实际站对收集正份额航向，写图与回读使用同一判据。
// 边界：只核对曲速门槛；全程航时、发船频率、补能、翘曲器总量及收货库存仍须单独复核。

import (
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
)

// FleetWarpLeg 表示一条已签航向的派遣距离范围。单位为游戏米，中心距加两端半径，只加一次。
// 必须传入覆盖整个核算时段的保守边界；UsesWarp 按实际航线补给合同判断，不按星系归属推断。
type FleetWarpLeg struct {
	MinDispatchMeters float64
	MaxDispatchMeters float64
	UsesWarp          bool
}

// StableWarpSetting 计算可保持每个航向原曲速类别的参数 324 和 325，空航向或无解时拒绝调整。
// 逻辑流：非曲速距离必须严格小于阈值，曲速距离允许等于阈值，所有边界按整数米求交。
// 边界：用户配置不变，优先保留原阈值。原版仅在阈值为正时恢复，325 的 -1 只取消必备。
func StableWarpSetting(plan industryplan.PlanetPlan, legs []FleetWarpLeg) (distance, mandatory int32, ok bool) {
	if len(legs) == 0 {
		return 0, 0, false
	}
	// 沿用规划器的 0.5 AU 下限和原版正 Int32 上限。先用浮点比较，避免越界转整数。
	low, high := 20000.0, float64(math.MaxInt32)
	for _, l := range legs {
		if !(l.MinDispatchMeters > 0 && l.MaxDispatchMeters >= l.MinDispatchMeters) || math.IsInf(l.MaxDispatchMeters, 0) {
			return 0, 0, false
		}
		if l.UsesWarp {
			if plan.WarpDisabled {
				return 0, 0, false
			}
			high = min(high, math.Floor(l.MinDispatchMeters))
		} else {
			low = max(low, math.Floor(l.MaxDispatchMeters)+1)
		}
	}
	if low > high {
		return 0, 0, false
	}
	if plan.WarpDisabled {
		return math.MaxInt32, -1, true
	}
	if !(plan.WarpDistance >= 20000 && plan.WarpDistance <= math.MaxInt32) {
		return 0, 0, false
	}
	// 阈值高于全部短程距离时，短程不触发必备检查。保留必备以免误派缺少曲速补给的远航船。
	return int32(min(high, max(low, math.Round(plan.WarpDistance)))), 1, true
}

// ApplyStableWarpSetting 核对实际发货塔后只写 324、325。调用前应已关闭自动补船、设置原曲速参数和满载发船。
// 边界：无航向的纯收货塔不调整。供需混用、射程不足、缺少远航补给均拒绝写入，保留原参数。
func ApplyStableWarpSetting(b *blueprint.Building, plan industryplan.PlanetPlan, legs []FleetWarpLeg) bool {
	return assignOrbitThreshold(b, plan, legs, false)
}

// assignOrbitThreshold 试排阶段暂时容许待拆分的收货口，最终实物必须另经收发隔离与逐槽复核。
func assignOrbitThreshold(b *blueprint.Building, plan industryplan.PlanetPlan, legs []FleetWarpLeg, pendingSeparate bool) bool {
	if b == nil || b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 {
		return false
	}
	p := b.Parameters
	if p[320] <= 0 || p[322] <= 0 || p[327] != 100 || p[331] != 0 {
		return false
	}
	distance, mandatory, ok := StableWarpSetting(plan, legs)
	if !ok {
		return false
	}
	var supply, warpers bool
	for n := range 5 {
		s := p[6*n:]
		if s[0] == 0 {
			continue
		}
		if s[2] == 2 && !pendingSeparate {
			return false
		}
		supply = supply || s[2] == 1 && s[3] > 0
		warpers = warpers || s[0] == fleetWarperItem && s[1] == 2 && s[3] >= 2
	}
	if !supply {
		return false
	}
	for _, l := range legs {
		// 原版 322 按百米还原，324 按米还原。射程为严格小于，等于时不能发船。
		if l.MaxDispatchMeters >= float64(p[322])*100 || l.UsesWarp && !warpers {
			return false
		}
	}
	p[324], p[325] = distance, mandatory
	return true
}
