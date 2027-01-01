package industryworkspace

// 文件职责：估算停产、停运期间从空塔充到满电所需的时间和一次性备料。
// 使用：施工说明按实际接电次序逐批核算。边界：不修改供电合同、首船等待库存或持续外供。

import (
	"fmt"
	"math"
	"strings"

	"DysonSphereBox/helper/industryplan"
)

// prechargeBudget 职责：分开记录预充用时和供电量。使用：按电源换算燃料或透镜。边界：零值表示不能据此备料。
type prechargeBudget struct {
	seconds  float64 // 供电充足时各批充满的时间之和，不计人工切换。
	energyMJ float64 // 按已接设备计算的电网供能上界，未扣除其它发电来源。
}

// emptyStationSeconds 职责：按原版补能折减及整帧取整估算满电时间。使用：仅限未派船机的普通物流塔。
// 边界：每帧净补能至少为 (joules-1000)×f-1，f≥0.05。用额外 20 J 覆盖取整，
// 极低档还可利用 x≥1 时 floor(x)≥x/2。对 1/f 积分，末帧向上取整。
func emptyStationSeconds(capacityMJ float64, joules int64) float64 {
	if joules < 1021 {
		return math.Inf(1)
	}
	net := float64(joules - 1000)
	effective := max(net-20, net/2)
	return math.Ceil(capacityMJ*1e6*(.05+math.Log(20))/effective) / 60
}

// precharge 职责：按已通过功率核验的接电批次合计能量。使用：ends 是每批结束后的累计星际塔数。
// 边界：两类容量来自 transport/data/infrastructure-25955035.json 的 maxEnergyAcc。
// 逻辑流：首批接入行星站，每批等最慢塔，叠加所有已接塔的待机和其他设备预留。每塔另留末帧余量。
func (s stationStartup) precharge(out *strings.Builder, peak float64, ends []int) prechargeBudget {
	const planetaryMJ, stellarMJ = 180., 12000.
	var budget prechargeBudget
	var batch float64
	var installed int64
	add := func(capacityMJ float64, joules int64) {
		installed += joules
		batch = max(batch, emptyStationSeconds(capacityMJ, joules))
		budget.energyMJ += capacityMJ + float64(joules)*1e-6
	}
	for _, j := range s.planetary {
		add(planetaryMJ, j)
	}
	first := 0
	for _, last := range ends {
		for _, t := range s.towers[first:last] {
			add(stellarMJ, int64(t.charge))
		}
		budget.seconds += batch
		budget.energyMJ += (s.reserve + .060*float64(last+len(s.planetary))) * batch
		first, batch = last, 0
	}
	if !(budget.seconds > 0 && budget.energyMJ > 0 && math.Abs(float64(installed)*.00006-peak) < 1e-6) || math.IsInf(budget.energyMJ, 0) {
		out.WriteString("  无法按现有参数核实全塔充满时间。请逐批检查充电进度并持续备料。\n")
		return prechargeBudget{}
	}
	fmt.Fprintf(out, "  按上述顺序从空塔充满，预计最多 %.2f 分钟。其他负荷不超过预留时，含待机和供料共需至多 %.3f GJ。\n",
		math.Ceil(budget.seconds*100/60)/100, math.Ceil(budget.energyMJ)/1000)
	return budget
}

// writeFuel 职责：将停产预充耗料和开工后等首船的库存分列。使用：按各源的额定供料率独立取整。
// 边界：按需建议假设本组独立承担可供部分且各台均摊。透镜按时间消耗，不按输出电量折算。
func (b prechargeBudget) writeFuel(out *strings.Builder, source industryplan.PowerSource, material string) {
	if b.seconds <= 0 || source.Count < 1 || !(source.FuelRatePerMinute > 0) {
		return
	}
	count := float64(source.Count)
	perSecond := source.FuelRatePerMinute / count / 60
	full := math.Ceil(b.seconds * perSecond)
	if source.FacilityID == 2208 || !(source.PowerMW > 0) {
		fmt.Fprintf(out, "  预充期间另备%s，按额定耗量每台 %.0f 件，共 %.0f 件。\n", material, full, full*count)
		return
	}
	per := min(full, math.Ceil(b.energyMJ/source.PowerMW*perSecond))
	fmt.Fprintf(out, "  预充期间另备%s，按需发电且各台均摊时建议每台 %.0f 件，共 %.0f 件。", material, per, per*count)
	fmt.Fprintf(out, "全程满功率耗料上界为 %.0f 件，可分次补料，无需按上界一次备齐。\n", full*count)
}
