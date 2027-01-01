package industryplan

// 文件职责：为共塔超额后的有限固矿分流增加一份按矿点能力估算的报价。
// 使用：仅在可按预留机位分流外销时尝试。边界：不改需求、已接矿量、运输合同或原分流后备。

import (
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// relaySolidResource 职责：确认同一存档中单一、有限的固矿来源。使用：分流星和备选矿源共用。
// 边界：物料报价还没有实装覆盖量，只能读取已勘明的可用矿点，不承认无限矿、混源或手填产能。
func relaySolidResource(p Planet, item int) (Resource, bool) {
	if !p.Buildable || !p.ResourcesKnown {
		return Resource{}, false
	}
	var found Resource
	for _, r := range p.Resources {
		if r.ItemID != item {
			continue
		}
		if found.ItemID != 0 || !retainedSolidResource(r) || !finite(r.Count) || r.Count != math.Trunc(r.Count) ||
			r.RemainingItems == nil || !finite(*r.RemainingItems) {
			return Resource{}, false
		}
		found = r
	}
	return found, found.ItemID != 0
}

// alignRelayMining 职责：避免补电重算制造块时把临时自用量的变化固化到共塔矿区的分流上限。
// 使用：预留机位的分流报价成立后，另试略低的整矿点采量上限，原报价独立保留。
// 边界：不减少本地自用或取消外销。其它工地的矿点余量只作筛选，仍需重新配料、补电和整星施工。
// 逻辑流：1. 核对本地矿口和制造消耗 => 2. 向下选择整矿点档位 => 3. 扣除其它矿区已用量后再提出分流。
func (e *LocalFleetError) alignRelayMining(req Request, reserved assignment, book Result, from int64, planets map[int64]Planet) (assignment, bool) {
	key := resourceSite{from, e.ItemID}
	limit := reserved.sourceLimits[key]
	if !req.Mining.MaximizeOutput || reserved.retainedWorksites || reserved.completeFeedback || reserved.completeMeasuredPower ||
		reserved.excludedSources[key] || !finite(limit) || !significant(limit) {
		return reserved, false
	}
	index := slices.IndexFunc(book.Planets, func(p PlanetPlan) bool { return p.PlanetID == from })
	if index < 0 {
		return reserved, false
	}
	site := book.Planets[index]
	i, ok := localMineEndpoint(site, e.ItemID, true)
	if !ok {
		return reserved, false
	}
	mine := site.Mines[i]
	source, ok := relaySolidResource(planets[from], e.ItemID)
	if !ok || source.Source != mine.Source || mine.FacilityID != req.Mining.FacilityID ||
		mine.SpeedMultiplier != req.Mining.SpeedMultiplier || mine.FacilityMultiplier != req.Mining.FacilityMultiplier {
		return reserved, false
	}
	step := SolidMiningRate(mine.FacilityID, mine.SpeedMultiplier, mine.FacilityMultiplier)
	extracted, transfer, _ := e.mineExports(site)
	local := localMineUse(site, e.ItemID)
	if !finite(step) || !significant(step) || !significant(local) || limit >= extracted ||
		math.Abs(extracted-transfer-local) > quant.FlowTolerance(extracted, transfer+local) {
		return reserved, false
	}
	aligned := math.Floor(limit/step) * step
	// 两侧紧邻整数矿点的舍入误差不应触发额外减采，也不能把原上限向上修正。
	epsilon := quant.FlowTolerance(limit, aligned)
	if !finite(aligned) || limit-aligned <= epsilon || aligned+step-limit <= epsilon || aligned-local <= epsilon {
		return reserved, false
	}
	c := candidate{req: req, sourceLimits: reserved.sourceLimits, excludedSources: reserved.excludedSources}
	remaining := extracted - aligned
	for _, peer := range book.Planets {
		if peer.PlanetID == from {
			continue
		}
		p := planets[peer.PlanetID]
		if _, ok := relaySolidResource(p, e.ItemID); !ok {
			continue
		}
		used, _, _ := e.mineExports(peer)
		if !finite(used) || used < 0 {
			continue
		}
		remaining -= c.miningContribution(&location{planet: p}, e.ItemID, used, remaining)
		if remaining <= 0 {
			reserved.sourceLimits = maps.Clone(reserved.sourceLimits)
			reserved.sourceLimits[key] = aligned
			return reserved, true
		}
	}
	return reserved, false
}
