package industryplan

// 文件职责：为高负荷大矿机订单提供按稀紧矿种优先分工的可回退候选。
// 边界：额定矿速只参与试排，任何采集、远运及全星施工仍按实际可建结果核对。

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"

	"DysonSphereBox/helper/quant"
)

// tightestSolidInput 选出相对理论矿速需求最大的固矿。低占比的订单不增加备选分工。
func tightestSolidInput(req Request, base quant.Result, planets map[int64]Planet, ids []int64) int {
	if req.Mining.FacilityID != 2316 || !req.Mining.MaximizeOutput || !enabled(req.EnableMining, true) || base.MachineCount < 16384 {
		return 0
	}
	rates := map[int]float64{}
	for _, id := range ids {
		site := planets[id]
		if !site.Buildable || !site.ResourcesKnown {
			continue
		}
		for _, res := range site.Resources {
			if res.Kind == "solid" {
				capacity, _, _ := resourceCapacity(req, res, 0)
				rates[res.ItemID] += capacity
			}
		}
	}
	item, pressure := 0, .25
	for _, raw := range base.RawInputs {
		if rate := rates[raw.ItemID]; rate > 0 && !slices.Contains(base.ExternalInputItemIDs, raw.ItemID) {
			if fraction := raw.RatePerMinute / rate; fraction > pressure || fraction == pressure && item != 0 && raw.ItemID < item {
				item, pressure = raw.ItemID, fraction
			}
		}
	}
	return item
}

// scoutPrioritySource 实摆单一原料，直到本轮可接带能力覆盖需求或可查星用完。联合占位、用电和船队仍按最终图核对。
func scoutPrioritySource(ctx context.Context, req Request, world World, base quant.Result, planets map[int64]Planet, ids []int64, policy assignment, item int, kind string, progress func(Progress)) (assignment, int) {
	if item == 0 || world.CheckSourceSites == nil {
		return policy, 0
	}
	workers := max(1, world.LayoutWorkers, world.LayoutVerificationWorkers)
	need := recipeItemRate(base.RawInputs, item)
	probeDemand := need
	if kind == "liquid" {
		// 岸线没有可靠的全星泵数上限，只试原版十六台抽水站的需求。
		probeDemand = min(need, 16*50*req.Mining.SpeedMultiplier)
	}
	known, unknown := map[resourceSite]float64{}, map[resourceSite]bool{}
	scopedLimits := map[resourceSite]float64{}
	observed := map[int64]float64{}
	var supplied float64
	var inspected int
	for significant(need-supplied) && ctx.Err() == nil {
		var jobs []siteLayoutCheck
		for _, id := range ids {
			key := resourceSite{id, item}
			p := planets[id]
			if _, tried := known[key]; tried || unknown[key] || !p.ResourcesKnown || !p.Buildable {
				continue
			}
			for _, res := range p.Resources {
				if res.Kind == kind && res.ItemID == item {
					rate, _, facility := resourceCapacity(req, res, probeDemand)
					if significant(rate) {
						multiplier := 1.0
						if kind == "solid" {
							multiplier = req.Mining.FacilityMultiplier
						}
						jobs = append(jobs, siteLayoutCheck{input: PlanetPlan{PlanetID: id,
							Mines: []Mine{{ItemID: item, Kind: kind, FacilityID: facility, RatePerMinute: rate, SpeedMultiplier: req.Mining.SpeedMultiplier, FacilityMultiplier: multiplier}},
							Ports: []Port{{ItemID: item, Kind: "export", RatePerMinute: rate, PeerPlanetID: policy.center}},
						}})
					}
					break
				}
			}
		}
		if len(jobs) == 0 {
			tally := assignment{sourceLimits: known, excludedSources: unknown}
			raw := quant.Result{RawInputs: []quant.ItemRate{{ItemID: item, RatePerMinute: need}}}
			count, selected, _, err := resolveCandidateResourcesWithSelection(ctx, req, world, raw, planets, ids, len(ids), progress, tally)
			inspected += count
			if err != nil || selected == 0 {
				break
			}
			continue
		}
		sort.SliceStable(jobs, func(i, j int) bool {
			return jobs[i].input.Mines[0].RatePerMinute > jobs[j].input.Mines[0].RatePerMinute
		})
		// 保留原单工位每次比较两个矿区的口径。空闲工位可预查后续矿区，但不把多查到的
		// 矿口当成本轮限额，否则同样的需求会随本机并行度改变分工。
		const group = 2
		jobs = jobs[:min(len(jobs), workers*group)]
		var nominal float64
		for i, job := range jobs {
			nominal += job.input.Mines[0].RatePerMinute
			if (i+1)%group == 0 && !significant(need-supplied-nominal) {
				jobs = jobs[:i+1]
				break
			}
		}
		checkSourceGroup(ctx, world, jobs, workers, false)
		for i, job := range jobs {
			if i%group == 0 && !significant(need-supplied) {
				break
			}
			rate := job.input.Mines[0].RatePerMinute
			key := resourceSite{job.input.PlanetID, item}
			var place *SourcePlacementError
			if job.err != nil {
				if !errors.As(job.err, &place) || place.ItemID != item || !finite(place.AvailableRatePerMinute) {
					unknown[key] = true
					continue
				}
				rate = max(0, place.AvailableRatePerMinute)
			}
			if kind != "liquid" || job.err != nil {
				// 成功放下预检数量的液泵还有机会增放，不把样本需求当作本星容量上限。
				scopedLimits[key] = rate
			}
			known[key], observed[key.planetID] = rate, rate
			supplied += rate
		}
	}
	if supplied > 0 {
		observeExpansionCoalScout(ctx, item, observed)
		limits := make(map[resourceSite]float64, len(policy.sourceLimits)+len(scopedLimits))
		maps.Copy(limits, policy.sourceLimits)
		maps.Copy(limits, scopedLimits)
		policy.sourceLimits = limits
		if policy.surveyedMining == nil {
			policy.surveyedMining = make(map[int]map[int64]float64)
		} else {
			policy.surveyedMining = maps.Clone(policy.surveyedMining)
		}
		policy.surveyedMining[item] = observed
	}
	return policy, inspected
}
