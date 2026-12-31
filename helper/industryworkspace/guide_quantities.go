package industryworkspace

// 文件职责：给施工说明合并原始物量，同时保留可机器复核的分摊值。
// 使用：分享 ZIP 的规划记录按同一张表的行序写入精确列，蓝图书只需要玩家文字。
// 边界：不覆盖报告、航线或验收所用的浮点数，不能把装船系数当成设备数量。

import (
	"fmt"
	"strings"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// guideRates 列与玩家表一一对应，不含表头。nil 表示只渲染文字。
type guideRates map[string][]float64

// demand 同一处生成展示数和精确列，避免重排后按另一种顺序串行。
func (g guideRates) demand(key string, rate float64) string {
	if g != nil {
		g[key] = append(g[key], rate)
	}
	return industryplan.DemandText(rate)
}

// addGuideRate 将一条原始流量加到展示合计，补偿上次相加丢失的低位。不能用此结果重排首船或修改原始航线。
func addGuideRate(total, lost, rate float64) (float64, float64) {
	delta := rate - lost
	next := total + delta
	return next, (next - total) - delta
}

// guideSlotRates 按分图真实槽号累计整槽吞吐。同一槽对的多条原始分摊都要保留，首轮备船数仍由原时钟计算。
func guideSlotRates(rows []freightRow) (sent, received map[startupSlot]float64) {
	sent, received = make(map[startupSlot]float64), make(map[startupSlot]float64)
	outLoss, inLoss := make(map[startupSlot]float64), make(map[startupSlot]float64)
	for _, r := range rows {
		if r.from == nil || r.to == nil || r.lane == nil {
			continue
		}
		src, dst := startupAddress(r.from), startupAddress(r.to)
		q := r.lane.rate * r.share
		sent[src], outLoss[src] = addGuideRate(sent[src], outLoss[src], q)
		received[dst], inLoss[dst] = addGuideRate(received[dst], inLoss[dst], q)
	}
	return sent, received
}

// guideTotals 以首次出现次序保存物料，用补偿求和减少多航线累计误差。
type guideTotals struct {
	order   []int
	amounts map[int]float64
	lost    map[int]float64
}

// add 仅在输出阶段汇总，同一批次的物料先合计，最后才转成整件。
func (t *guideTotals) add(id int, rate float64) {
	if t.amounts == nil {
		t.amounts, t.lost = make(map[int]float64), make(map[int]float64)
	}
	before, seen := t.amounts[id]
	if !seen {
		t.order = append(t.order, id)
	}
	t.amounts[id], t.lost[id] = addGuideRate(before, t.lost[id], rate)
}

// totalsForTargets 合并重复指定的同种物料，保留玩家的原始顺序。
func totalsForTargets(rows []quant.Target) guideTotals {
	var totals guideTotals
	for _, row := range rows {
		totals.add(row.ItemID, row.RatePerMinute)
	}
	return totals
}

// write 输出已汇总的一组物料。名称由调用方从当前数据集解析。
func (t guideTotals) write(out *strings.Builder, label string, item func(int) string, format func(float64) string) {
	for _, id := range t.order {
		fmt.Fprintf(out, "%s　%s　%s 件/分钟\n", label, item(id), format(t.amounts[id]))
	}
}

// writeQuantitySummary 每条实际交付口只计一次，按原外供账本统计翘曲器，不重复累加分塔和航线。
func (b *Bundle) writeQuantitySummary(out *strings.Builder, item func(int) string, deliveryLabel string) {
	out.WriteString("物料需求向上取整，净交付向下取整。合计按原始流量计算，不能把分项显示值相加。各站按实际份额供货，持续取走全部产物，避免满仓。\n")
	totalsForTargets(b.Report.Targets).write(out, "交付目标", item, exactFreightRate)
	totalsForTargets(b.Report.ByproductProducts).write(out, "副产物加工", item, industryplan.DeliveryText)
	var delivery, warpers, removal, fuel guideTotals
	for _, site := range b.Report.Planets {
		for _, port := range site.Ports {
			switch {
			case port.Kind == "delivery":
				delivery.add(port.ItemID, port.RatePerMinute)
			case port.Kind == "storage" || port.Kind == "external-export" && port.PeerPlanetID == 0:
				removal.add(port.ItemID, port.RatePerMinute)
			case port.Kind == "power-fuel":
				fuel.add(port.ItemID, port.RatePerMinute)
			}
		}
	}
	for _, e := range b.Report.External {
		if e.Kind == "warpers" {
			warpers.add(e.ItemID, e.RatePerMinute)
		}
	}
	delivery.write(out, deliveryLabel+"合计", item, industryplan.DeliveryText)
	warpers.write(out, "全线翘曲器补给合计", item, industryplan.DemandText)
	fuel.write(out, "能源配套需求合计", item, industryplan.DemandText)
	removal.write(out, "持续清运合计", item, industryplan.DemandText)
	if len(removal.order) > 0 {
		out.WriteString("仓库只提供临时缓冲。从第一批到货起按下列地点持续清运。任一联产出口满仓，同配方的其他产物也可能停产。\n")
	}
	if len(fuel.order) > 0 {
		out.WriteString("能源配套用量已单独预留。用电偏低时若实际燃料消耗下降，请及时清走积压的燃料及联产余料，勿把库存增量当作稳定净产量。\n")
	}
}

// portQuantity 交付是实际可取量，其余端口按需要承接的吞吐量备料、收货或清运。
func portQuantity(port industryplan.Port) string {
	if port.Kind == "delivery" {
		return industryplan.DeliveryText(port.RatePerMinute)
	}
	return industryplan.DemandText(port.RatePerMinute)
}
