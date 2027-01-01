package industryplan

// 文件职责：合并同一矿场特定摆位顺序的补充采集反馈；使用：选择联合分工修复；边界：保留只修首项的原后备。

import (
	"context"
	"errors"
	"maps"
)

type batchSourceSurveyKey struct{}

// orderedSourceSurveyKey 标识按首个矿口缺额调节加工量的预检。额外工位只加快核验，不扩大缩量依据。
type orderedSourceSurveyKey struct{}

// withBatchSourceSurvey 职责：在高负荷订单中收齐同一候选的独立施工反馈，避免按星反复派工。
// 使用：完成基础量化后启用。边界：大小矿机均按原设备实摆，未开启最大化或未到原有规模阈值时沿用普通派工。
func withBatchSourceSurvey(ctx context.Context, req Request, machines int) context.Context {
	// 可选加工回退配方时可能跨过规模阈值，按本轮量化重新选择。普通主单保留调用方启用的批量勘查。
	batch := req.Mining.MaximizeOutput && machines >= 16384
	if req.byproductTrial == nil {
		batch = batch || BatchSourceSurvey(ctx)
	}
	ctx = context.WithValue(ctx, batchSourceSurveyKey{}, batch)
	return context.WithValue(ctx, orderedSourceSurveyKey{}, !batch && req.byproductTrial != nil)
}

// BatchSourceSurvey 报告当前实际采集预检是否可收集多个不足矿种。使用：高负荷整线分工；边界：不改变实体核验。
func BatchSourceSurvey(ctx context.Context) bool {
	on, _ := ctx.Value(batchSourceSurveyKey{}).(bool)
	return on
}

// mergeRetainedSurveyedSources 把同一轮真实预检通过的矿区并入单独的保留工地候选。
// 旧航线、每个已限矿口及源排除均不变；整星实物和运输仍在下一轮照常验证。
func mergeRetainedSurveyedSources(policy assignment, surveyed map[int]map[int64]float64, failedItem int) (assignment, bool) {
	usable := func(item int, id int64, rate float64) float64 {
		key := resourceSite{id, item}
		if !finite(rate) || policy.excludedSources[key] {
			return 0
		}
		if cap, ok := policy.sourceLimits[key]; ok {
			rate = min(rate, cap)
		}
		return rate
	}
	improves := false
	for id, capacity := range surveyed[failedItem] {
		if significant(usable(failedItem, id, capacity) - policy.surveyedMining[failedItem][id]) {
			improves = true
			break
		}
	}
	if !improves {
		return policy, false
	}
	prior := policy.surveyedMining
	merged := maps.Clone(prior)
	if merged == nil {
		merged = map[int]map[int64]float64{}
	}
	for item, rates := range surveyed {
		var itemRates map[int64]float64
		for id, rate := range rates {
			rate = usable(item, id, rate)
			if !significant(rate - prior[item][id]) {
				continue
			}
			if itemRates == nil {
				itemRates = maps.Clone(prior[item])
				if itemRates == nil {
					itemRates = map[int64]float64{}
				}
			}
			itemRates[id] = rate
		}
		if itemRates != nil {
			merged[item] = itemRates
		}
	}
	policy.surveyedMining = merged
	return policy, true
}

// surveyedGainsCoverShortfalls 只决定合并候选的先后顺序。只要本批任何采集物料仍有已报缺额，原联合修复先走。
// 回执只来自当前试摆，不证明新增航路一定可通，也不限制随后探索其他采集位置。
func surveyedGainsCoverShortfalls(old, next assignment, book Result, first int64, failure *SourcePlacementError, batch *siteFeedbackBatch) bool {
	deficits := sourceShortfalls(book, first, failure, batch)
	byItem := map[int]float64{}
	for key, shortage := range deficits {
		byItem[key.itemID] += shortage
	}
	for item, shortage := range byItem {
		var gain float64
		for id, rate := range next.surveyedMining[item] {
			gain += max(0, rate-old.surveyedMining[item][id])
		}
		if significant(shortage - gain) {
			return false
		}
	}
	return len(byItem) > 0
}

// sourceShortfalls 职责：从同轮实际开工合同和实接矿口还原缺口；使用：联合采矿修复及加工缩量；
// 边界：同星同矿只记最大实测缺口，未考察的地点不计为缺矿。
func sourceShortfalls(book Result, first int64, failure *SourcePlacementError, batch *siteFeedbackBatch) map[resourceSite]float64 {
	amounts := map[resourceSite]float64{}
	for _, site := range book.Planets {
		for _, mine := range site.Mines {
			amounts[resourceSite{site.PlanetID, mine.ItemID}] += mine.RatePerMinute
		}
	}
	deficits := map[resourceSite]float64{}
	add := func(id int64, item int, actual float64) {
		key := resourceSite{id, item}
		if finite(actual) && actual >= 0 && significant(amounts[key]-actual) {
			deficits[key] = max(deficits[key], amounts[key]-actual)
		}
	}
	record := func(id int64, issue *SourcePlacementError) {
		add(id, issue.ItemID, issue.AvailableRatePerMinute)
		for _, extra := range issue.OtherMines {
			add(id, extra.ItemID, extra.AvailableRatePerMinute)
		}
	}
	record(first, failure)
	if batch != nil {
		for _, fail := range batch.others {
			var issue *SourcePlacementError
			if errors.As(fail.err, &issue) {
				record(fail.planetID, issue)
			}
		}
	}
	return deficits
}

// combineSourcePlacementLimits 保留当前普通修正，同时把后续矿种实接量加入联合备选。
func combineSourcePlacementLimits(policy assignment, previous Result, planetID int64, cause error, planets map[int64]Planet, hosts []int64) (assignment, bool) {
	var source *SourcePlacementError
	if !errors.As(cause, &source) {
		return policy, false
	}
	changed := false
	for _, limit := range source.OtherMines {
		if limit.ItemID <= 0 || limit.ItemID == source.ItemID {
			continue
		}
		feedback := &SourcePlacementError{ItemID: limit.ItemID, AvailableRatePerMinute: limit.AvailableRatePerMinute, Err: cause}
		if next, ok := repairAssignment(policy, previous, planetID, feedback, planets, hosts); ok {
			policy, changed = next, true
		}
	}
	return policy, changed
}
