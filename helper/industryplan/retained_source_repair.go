package industryplan

// 文件职责：缩短同一倍率保留工地的原料折返。使用：已实测的联合矿源反馈。边界：历史量只做独立试排，原候选和终检不变。

import (
	"encoding/json"
	"errors"
	"maps"
)

type retainedSourceRepairs struct {
	seen     map[string]bool
	rates    map[resourceSite]float64
	combined bool
}

// offer 只在已实际回报的同一矿序重复出现时，才把前面一组实测额度一起送去重新结算。
// 其他星的先行矿种仍可能不同，因此组合不视为已通过，不改无提示后备。
func (h *retainedSourceRepairs) offer(policy assignment, book, incumbent Result, first int64, failure *SourcePlacementError, batch *siteFeedbackBatch) (assignment, bool) {
	if h.combined || !policy.retainedWorksites || failure == nil {
		return policy, false
	}
	var source *PlanetPlan
	for i := range book.Planets {
		if book.Planets[i].PlanetID == first {
			source = &book.Planets[i]
			break
		}
	}
	if source == nil {
		return policy, false
	}
	key, ok := retainedSourceKey(*source, failure.ItemID)
	if !ok {
		return policy, false
	}
	if h.seen == nil {
		h.seen = map[string]bool{}
		h.rates = map[resourceSite]float64{}
	}
	repeated := h.seen[key]
	if len(h.seen) < 512 {
		h.seen[key] = true
	}
	add := func(id int64, item int, available float64) {
		if item <= 0 || !finite(available) || !significant(available) {
			return
		}
		key := resourceSite{id, item}
		// 不压低同一倍率已实接的矿量，也不误把早前的更少量当成上界。
		h.rates[key] = max(h.rates[key], available, incumbent.Actuals[id].ConnectedMining[item])
	}
	record := func(id int64, issue *SourcePlacementError) {
		add(id, issue.ItemID, issue.AvailableRatePerMinute)
		for _, other := range issue.OtherMines {
			add(id, other.ItemID, other.AvailableRatePerMinute)
		}
	}
	record(first, failure)
	if batch != nil {
		for _, row := range batch.others {
			var issue *SourcePlacementError
			if errors.As(row.err, &issue) {
				record(row.planetID, issue)
			}
		}
	}
	if !repeated || len(h.rates) < 4 {
		return policy, false
	}
	limits := maps.Clone(policy.sourceLimits)
	if limits == nil {
		limits = map[resourceSite]float64{}
	}
	changed := 0
	for key, limit := range h.rates {
		if policy.excludedSources[key] {
			continue
		}
		if old, set := limits[key]; set && !significant(old-limit) {
			continue
		}
		limits[key] = limit
		changed++
	}
	if changed < 2 {
		return policy, false
	}
	policy.sourceLimits = limits
	h.combined = true
	return policy, true
}

// retainedSourceKey 保留源端矿序、每项设备和外运方式。请求和快照只在当前 planOnce 内使用。
func retainedSourceKey(site PlanetPlan, failedItem int) (string, bool) {
	type entry struct {
		Item, Facility       int
		Kind                 string
		Rate, Speed, Setting float64
		Export               bool
	}
	exports := map[int]bool{}
	for _, port := range site.Ports {
		if port.Kind == "export" {
			exports[port.ItemID] = true
		}
	}
	var prefix []entry
	for _, mine := range site.Mines {
		prefix = append(prefix, entry{mine.ItemID, mine.FacilityID, mine.Kind, mine.RatePerMinute, mine.SpeedMultiplier, mine.FacilityMultiplier, exports[mine.ItemID]})
		if mine.ItemID == failedItem {
			key, err := json.Marshal(struct {
				ID     int64
				Prefix []entry
			}{site.PlanetID, prefix})
			return string(key), err == nil
		}
	}
	return "", false
}
