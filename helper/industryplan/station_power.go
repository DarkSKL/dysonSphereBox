package industryplan

// 文件职责：保存原版星际物流塔实装派船、配机和储电条件。使用：单星施工设定与分图复核。
// 边界：只约束单塔的补能速率，不改变全星核算的船时、电源、燃料或产出。

import (
	"fmt"
	"math"
)

// StationCharge 职责：把逐塔配送上界和原版每帧充电参数绑定到位置。使用：拆图按经纬度复核。边界：不含轨道采集器及大型矿机。
type StationCharge struct {
	Longitude, Latitude float64 // 实体经纬度，单位为度。
	ShipMW, DroneMW     float64 // 按实际分配的满载船时及可配对本地配送取上界。
	FlowMW              float64 // 各货槽发船频率与总船时同时受约束时的航向混合耗电上界。
	TripMJ              float64 // 最大单船派遣扣电，不以各航线平均值替代。
	TripsPerSecond      float64 // 按满载源槽货量与船时核定的发船频率上界，不约束各方向占比。
	Joules              int32   // 蓝图参数 320，以焦耳/帧计。
}

// MinimumJoules 职责：按原版逐帧充电曲线求满载船机可持续补能的下限。使用：设定与归档复验。
// 边界：原版星际塔蓄能 12 GJ。以满载稳态为准，突发多船、错峰或电网不足仍需预充。
func (c StationCharge) MinimumJoules() (int32, error) {
	if !(c.ShipMW >= 0 && c.DroneMW >= 0 && c.TripMJ >= 0 && c.TripMJ <= 12000 && finite(c.TripsPerSecond) && c.TripsPerSecond >= 0 && c.FlowMW >= 0 && c.FlowMW <= c.ShipMW) {
		return 0, fmt.Errorf("船机功率无效或单船扣电 %.3f MJ 超出星际塔储能", c.TripMJ)
	}
	// SetPCState 按 f(x)=min(1,1.05-x/12000) 充电。把储能 x 截到最远单船所需 B，
	// 在 F(x)=∫0..x 1/f(u) du 中，未充至 B 时每帧至少增加额定净充电量（扣除取整）。
	// F 凸，任意时刻一次扣 e 最多损失 C(e)=F(B)-F(B-e)。C 单调凹，按总船次和
	// 总扣电上界用 Jensen 不等式即可覆盖任意方向配比。无人机仍按最慢补能端点计算。
	work := c.ShipMW + c.DroneMW
	if c.TripMJ > 600 {
		factor := 1.05 - c.TripMJ/12000
		ship := c.ShipMW / factor
		if n := c.TripsPerSecond; n > 0 {
			// 只有整船频率与船时都固定时，才用混合上界反推最大等效扣电。
			// 无论折减曲线如何，仍保留按单一最高功率航向计算的原始充电下限。
			total := c.ShipMW
			if c.FlowMW > 0 {
				total = c.FlowMW
			}
			e := min(c.TripMJ, total/n)
			taper := min(e, c.TripMJ-600)
			ship = max(c.ShipMW, n*(e-taper+12000*math.Log1p(taper/(12600-c.TripMJ))))
		}
		// SetRequiredEnergy 先插值再截断。即使在最慢补能端点也额外留足一焦耳。
		work = ship + (c.DroneMW+.00006)/factor
	}
	need := 1000 + math.Ceil(work/.00006)
	if need > 5000000 {
		return 0, fmt.Errorf("单船扣电 %.3f MJ，维持船机负荷需 %.3f MW，超过原版单塔 300 MW", c.TripMJ, need*.00006)
	}
	// 低于此值时，接近满电的最后 5% 档可能只够待机，空塔无法充满。
	return max(1021, int32(need)), nil
}
