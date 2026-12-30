package build

// 文件职责：按当前塔的物理端口数和满载毛流识别跨塔机排，给共同进出料留出运力余量。
// 使用：在现有容量上界内重分单输入、单输出的重复机排。边界：独立单塔、专用模板、喷涂、叠层和回流保持原策略，真实运输终检仍按原档位计算。

import (
	"slices"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// stationRequiresMultipleTowers 职责：用单输入、单输出冶炼工序的满载进出料判断端口压力。
// 使用：分行前按同一份全厂快照判定，使共同进料的支线和主线采用相同的比较基准。
// 边界：以原档位的额定带宽计算端口下限，避免折减本身触发拆行。专用设施、监测、叠层和插入缓存时保留原策略。
func (b *builder) stationRequiresMultipleTowers(lines []productionLine) bool {
	if b.policy == nil || b.policy.station == nil || b.logistics == nil || !exact.IsPositive(b.logistics.beltCapacity) ||
		b.setting.EnableFlowMonitor || b.setting.StationInputPilerLevel > 1 || b.setting.RequestStationWarpers || b.setting.EnableIntermediateBuffer {
		return false
	}
	ports, err := transport.StationPortCount(b.policy.station.Config.StationID)
	if err != nil || ports < 1 {
		return false
	}
	for _, p := range lines {
		if p.MachineType != 1 || p.MachineCount <= ports/2 || p.IncreasePoints != 0 || p.facts == nil ||
			len(p.facts.ConfiguredGrossInputs) != 1 || len(p.facts.ConfiguredGrossOutputs) != 1 {
			continue
		}
		for item, in := range p.facts.ConfiguredGrossInputs {
			for product, out := range p.facts.ConfiguredGrossOutputs {
				if item == product || !exact.IsPositive(in) || !exact.IsPositive(out) {
					continue
				}
				inputs := rateCeilCount(exact.MustQuo(in, b.logistics.beltCapacity))
				outputs := rateCeilCount(exact.MustQuo(out, b.logistics.beltCapacity))
				// 多工序避免为保留余量额外引入超过一整塔的成对进出接线。
				if len(lines) > 1 && rateCeilCount(exact.MustQuo(exact.Max(in, out), directReserveCapacity(b.logistics.beltCapacity)))-max(inputs, outputs) > ports/2 {
					continue
				}
				if inputs > ports-outputs {
					return true
				}
			}
		}
	}
	return false
}

// balanceStationGroups 职责：多塔厂内由同一运力余量限制冶炼排长，避免仍由满带支路喂给多组消费机。
// 使用：只在已通过原容量检查的单料工序里均分，不改变最大行长、台数、带级和毛流。
// 边界：单台已经超出比较基准或整排已满足余量时保持原分组，不影响回流、喷涂和联产。
func (b *builder) balanceStationGroups(p productionLine, r quant.Recipe, counts []int) []int {
	if len(counts) == 0 || p.MachineType != 1 || p.MachineCount < 2 || p.facts == nil || p.IncreasePoints != 0 ||
		len(r.Items) != 1 || len(r.Results) != 1 || recipeHasMachineRecycle(r) {
		return counts
	}
	in, out := p.facts.ConfiguredGrossInputs[r.Items[0]], p.facts.ConfiguredGrossOutputs[r.Results[0]]
	if !exact.IsPositive(in) || !exact.IsPositive(out) {
		return counts
	}
	allowed := exact.Mul(directReserveCapacity(b.logistics.beltCapacity), exact.Int(int64(p.MachineCount)))
	limit := rateFloorCount(exact.MustQuo(allowed, exact.Max(in, out)))
	if limit < 1 || limit >= slices.Max(counts) {
		return counts
	}
	return independentGroupCounts(p.MachineCount, limit, 0)
}
