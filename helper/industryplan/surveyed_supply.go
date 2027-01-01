package industryplan

// 文件职责：在制造工序重分配时沿用本订单刚通过的矿区合同作供货优先级；边界：新合同仍逐星实查。

import "DysonSphereBox/helper/quant"

// surveyedMineRates 保存同批各星各矿已接通的交付量，所有后继分工只读。
func surveyedMineRates(book Result) map[int]map[int64]float64 {
	rates := map[int]map[int64]float64{}
	for _, s := range book.Planets {
		for _, mine := range s.Mines {
			if mine.Kind == "orbital" || !significant(mine.RatePerMinute) {
				continue
			}
			if rates[mine.ItemID] == nil {
				rates[mine.ItemID] = map[int64]float64{}
			}
			rates[mine.ItemID][s.PlanetID] += mine.RatePerMinute
		}
	}
	return rates
}

// unmeasuredMineRate 汇总新分工中超过原分工同星同矿工作量的部分，仅用于比较先试哪个候选。
func unmeasuredMineRate(book Result, rates map[int]map[int64]float64) float64 {
	var extra float64
	for _, s := range book.Planets {
		for _, v := range s.Mines {
			if v.Kind != "orbital" {
				extra += max(0, v.RatePerMinute-rates[v.ItemID][s.PlanetID])
			}
		}
	}
	return extra
}

// preferSurveyedSources 确认新候选未降低供给状态、未新增无来源物料，而且已尽量恢复可复验的矿区交付量。
func preferSurveyedSources(plain, next Result, rates map[int]map[int64]float64) bool {
	if len(next.Planets) == 0 || (next.Status != "ready" && next.Status != "conditional") || rank(next.Status) > rank(plain.Status) {
		return false
	}
	deficits := func(r Result) map[int]float64 {
		out := map[int]float64{}
		for _, x := range r.External {
			switch x.Kind {
			case "resource-data", "resource-shortfall", "fuel-input", "collector-disabled", "collector-placement":
				out[x.ItemID] += x.RatePerMinute
			}
		}
		return out
	}
	old := deficits(plain)
	for id, v := range deficits(next) {
		if v > old[id]+quant.FlowTolerance(v, old[id]) {
			return false
		}
	}
	a, b := unmeasuredMineRate(plain, rates), unmeasuredMineRate(next, rates)
	return a > b+quant.FlowTolerance(a, b)
}
