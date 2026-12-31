package industryplan

// 文件职责：对同目标、同原工地已解出的普通和替代工艺进行联合比较。
// 使用：复用各配方自身的主单加燃料量化，重排前只排序一次。
// 边界：报价只改变先后，不能替代矿权、补给、分塔、整船仓容或实物验收。

import (
	"cmp"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

// processCost 职责：记录一份已求解的工艺负担。使用：相同撤站收益和已接矿缺口时比较。
// 边界：不混加不同单位，发电辅助目标与可额外交付的加工品分开计算。
type processCost struct {
	lostProducts  int     // 低于已验加工产量的货种数，实际燃料重新量化后仍逐项核对。
	addedExternal int     // 已声明原料中仍需上调外供速率的种类。
	surplusKinds  int     // 持续清运的余料种类，已扣制造、燃料和交付。
	surplusRate   float64 // 每分钟需清运的总件数，按货物流量比较，不是新的交付。
	rawRate       float64 // 当前工艺与配套燃料共需采集的原料件数/分钟。
}

// processBurden 职责：用同档燃料量和原始流量比较候选。使用：开发替代配方排序。
// 边界：联产的一份物料在量化中已经抵扣内部消耗，不再次以产物总量抵减矿耗。
func processBurden(before, price quant.Result) processCost {
	var c processCost
	products := processingTargets(price)
	for item, old := range processingTargets(before) {
		if v := products[item]; v+quant.FlowTolerance(v, old) < old {
			c.lostProducts++
		}
	}
	raw := continuityRates(price.RawInputs)
	priorRaw := continuityRates(before.RawInputs)
	for _, item := range slices.Sorted(maps.Keys(raw)) {
		rate := raw[item]
		if slices.Contains(price.ExternalInputItemIDs, item) {
			prior := priorRaw[item]
			if rate > prior+quant.FlowTolerance(rate, prior) {
				c.addedExternal++
			}
		} else {
			c.rawRate += rate
		}
	}
	left := continuityRates(price.Leftovers)
	for _, item := range slices.Sorted(maps.Keys(left)) {
		if significant(left[item]) {
			c.surplusKinds++
			c.surplusRate += left[item]
		}
	}
	return c
}

// compare 职责：在同等工地收益下优先能维持交付、少增外供和清运的方案。使用：候选稳定排序。
// 边界：逐字段精确比较，避免带容差的比较函数破坏排序传递性。
func (a processCost) compare(b processCost) int {
	return cmp.Or(cmp.Compare(a.lostProducts, b.lostProducts), cmp.Compare(a.addedExternal, b.addedExternal),
		cmp.Compare(a.surplusKinds, b.surplusKinds), cmp.Compare(a.surplusRate, b.surplusRate), cmp.Compare(a.rawRate, b.rawRate))
}

// processingTargets 职责：汇总实际加工品，不借同货发电配套或主单数量。使用：重报价及实装前后复核。
// 边界：同种货物重复行只比较总量，原始结果不改写。
func processingTargets(q quant.Result) map[int]float64 {
	out := map[int]float64{}
	for _, t := range q.ByproductTargets {
		out[t.ItemID] += t.RatePerMinute
	}
	return out
}

// continuityRates 职责：从原始速率累计逐项物量。使用：同工艺的原料、余料和发电供给。
// 边界：不读取设备额定能力或界面汇总值。
func continuityRates(rows []quant.ItemRate) map[int]float64 {
	result := make(map[int]float64, len(rows))
	for _, x := range rows {
		result[x.ItemID] += x.RatePerMinute
	}
	return result
}

// processKeepsSupply 职责：复核换工艺的真实外供和已交付加工量。使用：原图仍在手时淘汰退步方案。
// 边界：按物品和责任逐项累计，不能用另一种物资的节约补偿。外供不含玩家始终需要提走的余料。
func processKeepsSupply(before, after Result) bool {
	if !expansionSameExternal(before.Plan.ExternalInputItemIDs, after.Plan.ExternalInputItemIDs) {
		return false
	}
	products := processingTargets(after.Plan)
	for item, old := range processingTargets(before.Plan) {
		got := products[item]
		if !finite(got) || !finite(old) || got+quant.FlowTolerance(got, old) < old {
			return false
		}
	}
	type key struct {
		kind string
		item int
	}
	rates := func(r Result) map[key]float64 {
		totals := map[key]float64{}
		for _, x := range r.External {
			if x.ItemID <= 0 || x.Kind == "surplus-removal" {
				continue
			}
			totals[key{x.Kind, x.ItemID}] += x.RatePerMinute
		}
		return totals
	}
	previous := rates(before)
	for k, rate := range rates(after) {
		old := previous[k]
		if !finite(rate) || rate < 0 || !finite(old) || rate > old+quant.FlowTolerance(rate, old) {
			return false
		}
	}
	return true
}
