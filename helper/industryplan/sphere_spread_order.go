package industryplan

// prioritizeSphereSpread 只改变首轮施工尝试顺序；全部方案仍按既有物料、功率和实物验收。
func prioritizeSphereSpread(req Request, proposed []evaluated) {
	if req.Dyson.Mode != "sphere" ||
		(req.Preference != "energy" && req.Preference != "logistics") || len(proposed) < 2 {
		return
	}
	peak := peakFactoryUnits(proposed[0].result)
	for i := 1; i < len(proposed); i++ {
		item := proposed[i]
		if item.policy.estimateLocalPower && peakFactoryUnits(item.result)*3 <= peak*2 &&
			rank(item.result.Status) <= rank(proposed[0].result.Status) {
			copy(proposed[1:i+1], proposed[:i])
			proposed[0] = item
			return
		}
	}
}
