package planet

// 文件职责：在已核验的持续供电合同内分配物流塔空电启动功率。使用：派船和配机完成后、原版编码前。
// 边界：仅修改星际塔充电参数，行星站沿用实物设置。不能增加外供或借启动限额抵扣稳态用电。

import (
	"math"
	"sort"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
)

// stationSetting 职责：保留实体下标和每帧最低供电。使用：按功率余量分摊。边界：写回原塔，不改变货槽和配船。
type stationSetting struct {
	object  int
	load    industryplan.StationCharge
	minimum int32
}

// balanceStationCharging 职责：先保留供料和待机，再把剩余功率优先用于充电最慢的塔。使用：实装供电已确定的星球。
// 边界：仅在原版滑块无法覆盖全星同时启动时用蓝图整数焦耳值。不能满足逐塔下限时保留运输能力，交施工说明分批。
// 逻辑流：1. 扣除行星站和非物流待机 => 2. 逐塔核算可手调下限 => 3. 求最大公共充电值 => 4. 对原位写入并留凭证。
func balanceStationCharging(req *Request, actual *industryplan.PlanetActual, rows []stationSetting) error {
	if actual.Power == nil {
		return nil
	}
	catalog, err := facts.Load()
	if err != nil {
		return err
	}
	var reserved, planetary int64
	for i := range req.Objects {
		b := &req.Objects[i].Building
		switch b.ItemID {
		case 2104:
		case 2103:
			j, err := stationChargingEnergy(*b)
			if err != nil {
				return err
			}
			planetary += j
		default:
			if item, ok := catalog.Lookup(int(b.ItemID)); ok && item.Power != nil {
				reserved += item.Power.Idle
			}
		}
	}
	// 燃料模块同时含塔与分拣器。整项预留稍有重叠，避免点火时挤占供料功率。
	actual.StartupReserveMW = float64(reserved)*.00006 + actual.FuelFeedMW
	actual.PlanetaryChargeJoules = planetary
	if len(rows) == 0 {
		// 只有行星站时，分图说明仍需要完整的预充和待机凭证。
		return nil
	}
	budget := int64(math.Floor((actual.Power.PowerMW+actual.Power.ExternalGridMW-actual.StartupReserveMW)/.00006)) - planetary
	for i := range rows {
		r := &rows[i]
		// 旧合同只有总耗能，无法计算储电折减，保留已经核过的原值。
		if r.load.ShipMW > 0 && r.load.TripMJ == 0 {
			r.minimum = max(r.minimum, req.Objects[r.object].Building.Parameters[320])
		}
	}
	chooseStationLimits(rows, budget)
	actual.Charging = make([]industryplan.StationCharge, len(rows))
	for i, r := range rows {
		req.Objects[r.object].Building.Parameters[320] = r.load.Joules
		actual.Charging[i] = r.load
	}
	return nil
}

// chooseStationLimits 职责：用原版每帧整数焦耳分配充电额度。使用：同星新建星际塔。边界：高负荷塔始终向上取整，低负荷塔不超过原型默认值。
func chooseStationLimits(rows []stationSetting, budget int64) {
	const step = 50000 // 原版滑块一步 3 MW，10 至 100 格。
	var legal, minimum int64
	for _, r := range rows {
		legal += int64(max(10, (r.minimum+step-1)/step) * step)
		minimum += int64(r.minimum)
	}
	// 全星空塔同时接电无解时，优先接入最低要求最高的塔。同一批能容纳多塔时由分图清单合并。
	// 即使逐塔接入，先前已充满的每座塔仍需 1000 J/帧。只把超出剩余额度的滑块档改成精确值；
	// 连持续下限也容不下时保留下限，由清单明确提示供电缺口。
	if minimum > budget {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].minimum > rows[j].minimum })
		for i := range rows {
			r := &rows[i]
			manual := int64(max(10, (r.minimum+step-1)/step) * step)
			room := budget - int64(i)*1000
			r.load.Joules = int32(max(int64(r.minimum), min(manual, room)))
		}
		return
	}
	// 蓝图参数 320 直接写入 workEnergyPerTick。打开窗口时 event_lock 锁住回调，
	// 复制、载入不做滑块取整。只有玩家拖动滑块才受 30 MW 下限限制。
	unit, low, high := 1, 0, 10*step
	if legal <= budget {
		unit, low, high = step, 10, 20
	}
	n := sort.Search(high-low, func(offset int) bool {
		floor := int32((low + offset + 1) * unit)
		var total int64
		for _, r := range rows {
			total += int64(max(floor, (r.minimum+int32(unit)-1)/int32(unit)*int32(unit)))
			if total > budget {
				return true
			}
		}
		return false
	})
	for i := range rows {
		r := &rows[i]
		r.load.Joules = int32(max(low+n, (int(r.minimum)+unit-1)/unit) * unit)
	}
}
