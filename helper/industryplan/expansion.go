package industryplan

// 文件职责：从已验合同恢复制造块、矿口、能源和运输分工；使用：局部候选复核。
// 边界：保留工地只提供试排起点，任何新分工仍需实摆。

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/quant"
)

type expansionOilKey struct{}

// observeExpansionOil 保存同一读档任务的原油实接反馈。合并同批多星，忽略零速率与取消。
// 不将一次带路布局的失败当整颗星上界，也不用于结束扩产。
func observeExpansionOil(ctx context.Context, first int64, cause error) {
	observeExpansionCoal(ctx, first, cause)
	hints, _ := ctx.Value(expansionOilKey{}).(map[int64]float64)
	if hints == nil || cause == nil || ctx.Err() != nil {
		return
	}
	keep := func(planet int64, item int, rate float64) {
		if planet <= 0 || item != 1007 || !finite(rate) || !significant(rate) {
			return
		}
		if prior := hints[planet]; prior == 0 || rate < prior {
			hints[planet] = rate
		}
	}
	add := func(planet int64, err error) {
		var source *SourcePlacementError
		if errors.As(err, &source) {
			keep(planet, source.ItemID, source.AvailableRatePerMinute)
			for _, limit := range source.OtherMines {
				keep(planet, limit.ItemID, limit.AvailableRatePerMinute)
			}
		}
	}
	add(first, cause)
	var batch *siteFeedbackBatch
	if errors.As(cause, &batch) {
		for _, row := range batch.others {
			add(row.planetID, row.err)
		}
	}
}

// expansionOilPolicy 将失败油口的实接量限制在首选试摆候选中；未加此限额的旧分工始终允许继续开矿。
func expansionOilPolicy(ctx context.Context, policy assignment, planets map[int64]Planet) (assignment, bool) {
	hints, _ := ctx.Value(expansionOilKey{}).(map[int64]float64)
	changed := false
	for id, rate := range hints {
		planet, selected := planets[id]
		key := resourceSite{planetID: id, itemID: 1007}
		if !selected || !planet.Buildable || policy.excludedSources[key] {
			continue
		}
		if prior, exists := policy.sourceLimits[key]; exists && prior <= rate {
			continue
		}
		if !changed {
			policy.sourceLimits = maps.Clone(policy.sourceLimits)
			if policy.sourceLimits == nil {
				policy.sourceLimits = map[resourceSite]float64{}
			}
			changed = true
		}
		policy.sourceLimits[key] = rate
	}
	return policy, changed
}

// expansionPowerRetry 为失败的普通分工尝试上一档实际建成的电源，并从上一档燃料账暖启。
// 不带旧矿限、厂址或机组数量；本档原料和出船仍须重新算足。
func expansionPowerRetry(req Request, policy assignment, prior Result, base quant.Result) (assignment, bool) {
	if !prior.Verified || req.Preference != "construction" || !req.EnablePower || !req.EnableFuel || len(prior.EnergyNeeds) == 0 {
		return policy, false
	}
	var preferred map[int64]int
	for id, actual := range prior.Actuals {
		power := actual.Power
		if power == nil || power.ExternalGridMW != 0 || len(power.Sources) != 1 || req.energyChoice(id).Mode != "auto" || policy.preferredAutoPower[id] != 0 {
			continue
		}
		source := power.Sources[0]
		if source.Mode != "" || source.FacilityID <= 0 || source.FuelItemID <= 0 || source.Count <= 0 ||
			power.FacilityID != source.FacilityID || source.PowerMW < power.RequiredMW ||
			len(req.Energy.AllowedFacilityIDs) > 0 && !slices.Contains(req.Energy.AllowedFacilityIDs, source.FacilityID) {
			continue
		}
		if preferred == nil {
			preferred = make(map[int64]int)
			maps.Copy(preferred, policy.preferredAutoPower)
		}
		preferred[id] = source.FacilityID
	}
	if len(preferred) == 0 || len(prior.AchievedTargets) == 0 {
		return policy, false
	}
	first := prior.AchievedTargets[0]
	for _, target := range base.Targets {
		if target.ItemID == first.ItemID && first.RatePerMinute > 0 && target.RatePerMinute > 0 && finite(target.RatePerMinute/first.RatePerMinute) {
			policy.preferredAutoPower = preferred
			policy.initialFuel = slices.Clone(prior.EnergyNeeds)
			for i := range policy.initialFuel {
				policy.initialFuel[i].RatePerMinute *= target.RatePerMinute / first.RatePerMinute
			}
			return policy, true
		}
	}
	return policy, false
}

// expansionCanSetUpper 仅接受完整试算的确定失败，资料或搜索预算不足只表示区间尚未收敛。
func expansionCanSetUpper(trial Result) bool {
	return trial.LimitStage == "" && (trial.Status == "infeasible" || trial.Status == "layout_not_found")
}

const (
	expansionTolerance   = 1.02
	expansionInitialStep = 1. / 64
	expansionInitialJump = 1 + 2*expansionInitialStep
)

// expansionOpening 只负责首跳的后备。未决档不能提供任何上界，也不立即重复相同试算。
type expansionOpening struct {
	baseline, jump, unresolved float64
}

func (o *expansionOpening) reconsider(factor float64, result Result) bool {
	if o.jump == 0 || o.jump != factor {
		return false
	}
	o.jump = 0
	if result.Verified {
		return false
	}
	if !expansionCanSetUpper(result) {
		o.unresolved = factor
	}
	return true
}

func (o expansionOpening) avoidUnresolved(low, next float64) float64 {
	if next == o.unresolved {
		return (low + next) / 2
	}
	return next
}

// expansionFirstCoalJump 只用本次规划已完成的勘查安排第一档，不把单矿余量当成联合可行性。
func expansionFirstCoalJump(ctx context.Context, book Result, baseline float64) bool {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if baseline != 1+expansionInitialStep || !book.Verified || book.miningSnapshotID == "" || evidence == nil {
		return false
	}
	demand, connected := map[int]float64{}, map[int]float64{}
	extra := 0.
	for _, site := range book.Planets {
		actual := book.Actuals[site.PlanetID].ConnectedMining
		for _, mine := range site.Mines {
			if mine.FacilityID == 2301 || mine.FacilityID == 2316 {
				demand[mine.ItemID] += mine.RatePerMinute
			}
		}
		for item, rate := range actual {
			connected[item] += rate
		}
		// 同一星的单矿、联合勘查是备选证据，不叠加其矿量。
		known := max(evidence.checked[site.PlanetID], evidence.scouted[site.PlanetID])
		extra += max(0, known-actual[coalItemID])
	}
	for item, rate := range demand {
		if item != coalItemID && connected[item] < rate*expansionInitialJump-quant.FlowTolerance(connected[item], rate) {
			return false
		}
	}
	coal := demand[coalItemID]
	measured := connected[coalItemID]
	if coal <= 0 || measured < coal-quant.FlowTolerance(measured, coal) || extra <= 0 {
		return false
	}
	// 预留15%余量给同域制造和物流变化；失败时仍须经过原来的完整核验。
	headroom := .85 * (extra + max(0, measured-coal))
	return headroom >= coal*(expansionInitialJump-1)
}

type expansionBounds struct {
	low, high float64
	nearFirst bool
}

// closed 只有真实失败的上界足够靠近已通过的下界才算收敛。
func (b expansionBounds) closed() bool {
	return b.high > 0 && b.high <= b.low*expansionTolerance
}

// next 先扩大已验证的初始增幅。窄区间内优先试可在一次结果后收敛的边界。
func (b expansionBounds) next(last float64) float64 {
	if b.high == 0 {
		if b.nearFirst {
			return 1 + 2*(last-1)
		}
		return 2 * last
	}
	if !b.nearFirst || b.high > 1.06*b.low {
		return (b.low + b.high) / 2
	}
	closeOnFailure := b.low * expansionTolerance
	closeOnSuccess := math.Nextafter(b.high/expansionTolerance, b.high)
	if closeOnSuccess <= closeOnFailure {
		return closeOnSuccess
	}
	return closeOnFailure
}

// expansionProbe 用已装矿区的剩余出带能力选择首个探测倍率。只有实际规划失败才会设定搜索上界；
// 旧图出矿已满时从原二分的最小步开始，成功后持续扩大区间，仍可在获选星上新增矿区。
func expansionProbe(book Result) float64 {
	if len(book.Planets) < 2 {
		return 2
	}
	demand, connected := map[int]float64{}, map[int]float64{}
	for _, site := range book.Planets {
		for _, mine := range site.Mines {
			if mine.FacilityID == 2301 || mine.FacilityID == 2316 {
				demand[mine.ItemID] += mine.RatePerMinute
				connected[mine.ItemID] += book.Actuals[site.PlanetID].ConnectedMining[mine.ItemID]
			}
		}
	}
	factor := 2.0
	for id, rate := range demand {
		if rate > 0 && connected[id] >= rate-quant.FlowTolerance(connected[id], rate) {
			factor = min(factor, connected[id]/rate)
		}
	}
	return max(1+expansionInitialStep, math.Floor(factor*64)/64)
}

// expansionAssignment 先用上一档实际建成的制造分工试算。新增同配方块按已有块的分布追加，
// 矿源优先沿用已接通的供货量；燃料、跨星航线、用电及各星实体仍按新订单重新结算。
func expansionAssignment(previous Result, base quant.Result) assignment {
	policy := assignment{center: previous.CenterPlanetID, strategy: 3, estimateLocalPower: true,
		moves: map[string]int64{}, surveyedMining: surveyedMineRates(previous),
		preferredMiningRoutes: surveyedMiningRoutes(previous), retainedWorksites: true}
	if len(previous.EnergyNeeds) != 0 && len(previous.AchievedTargets) > 0 {
		prior := previous.AchievedTargets[0]
		for _, target := range base.Targets {
			if prior.ItemID != target.ItemID || prior.RatePerMinute <= 0 || target.RatePerMinute <= 0 {
				continue
			}
			policy.initialFuel = slices.Clone(previous.EnergyNeeds)
			factor := target.RatePerMinute / prior.RatePerMinute
			for i := range policy.initialFuel {
				policy.initialFuel[i].RatePerMinute *= factor
			}
			break
		}
	}
	if seed := previous.expansionSeed; seed != nil {
		policy.powerMultipliers = maps.Clone(seed.powerMultipliers)
		policy.dryFactoryHosts = slices.Clone(seed.dryFactoryHosts)
		policy.estimateLocalPower, policy.estimateExportRelay = seed.estimateLocalPower, seed.estimateExportRelay
		policy.localSurplusItem, policy.factoryLand = seed.localSurplusItem, seed.factoryLand
		if previous.Verified {
			for _, site := range previous.Planets {
				if seed.coalFirstSites[site.PlanetID] && len(site.Mines) > 0 && site.Mines[0].ItemID == coalItemID && site.Mines[0].Kind == "solid" {
					if policy.coalFirstSites == nil {
						policy.coalFirstSites = map[int64]bool{}
					}
					policy.coalFirstSites[site.PlanetID] = true
				}
			}
		}
	}
	for _, site := range previous.Planets {
		if site.Power != nil && site.Power.FacilityID > 0 {
			if policy.preferredAutoPower == nil {
				policy.preferredAutoPower = make(map[int64]int)
			}
			policy.preferredAutoPower[site.PlanetID] = site.Power.FacilityID
		}
		actual := previous.Actuals[site.PlanetID]
		if site.Power != nil && actual.Power != nil && site.Power.RequiredMW > 0 && actual.Power.RequiredMW > site.Power.RequiredMW {
			// 将已装矿机、配送和制造导致的同星负荷差带到扩产的首次供电估算，仍要重算并核验本档真实负荷。
			ratio := max(1, policy.powerMultipliers[site.PlanetID]) * (actual.Power.RequiredMW / site.Power.RequiredMW)
			if finite(ratio) {
				if policy.powerMultipliers == nil {
					policy.powerMultipliers = make(map[int64]float64)
				}
				policy.powerMultipliers[site.PlanetID] = ratio
			}
		}
		if actual.Artifact != nil && len(actual.ConnectedMining) != 0 {
			if policy.miningWitnesses == nil {
				policy.miningWitnesses = make(map[int64]any)
			}
			policy.miningWitnesses[site.PlanetID] = expansionMiningHandle(actual.Artifact)
		}
		for _, mine := range site.Mines {
			if connected := previous.Actuals[site.PlanetID].ConnectedMining[mine.ItemID]; connected > 0 {
				policy.surveyedMining[mine.ItemID][site.PlanetID] = connected
				if policy.sourceLimits == nil {
					policy.sourceLimits = make(map[resourceSite]float64)
				}
				policy.sourceLimits[resourceSite{site.PlanetID, mine.ItemID}] = connected
			}
		}
		if len(site.BlockIDs) != 0 {
			if policy.previousBlocks == nil {
				policy.previousBlocks = make(map[int64][]string)
			}
			policy.previousBlocks[site.PlanetID] = slices.Clone(site.BlockIDs)
		}
		for _, id := range site.BlockIDs {
			policy.moves[id] = site.PlanetID
		}
	}
	hosts := map[string][]int64{}
	for _, id := range productionBlockIDs(previous.Plan.Productions) {
		if host := policy.moves[id]; host != 0 {
			recipe := id[:strings.LastIndexByte(id, ':')]
			hosts[recipe] = append(hosts[recipe], host)
		}
	}
	added := map[string]int{}
	for _, id := range productionBlockIDs(base.Productions) {
		if policy.moves[id] != 0 {
			continue
		}
		recipe := id[:strings.LastIndexByte(id, ':')]
		if group := hosts[recipe]; len(group) > 0 {
			policy.moves[id] = group[added[recipe]%len(group)]
			added[recipe]++
		}
	}
	return policy
}

// expansionReferences 职责：清理扩产范围之外的可选引用；使用：固定获选星球后构造局部请求；边界：不修改原请求，不增加恒星功率，不把被移除的光子接收声明改成外供。
func expansionReferences(req Request, selected map[int64]bool) Request {
	if !selected[req.StoragePlanetID] {
		req.StoragePlanetID = 0
	}
	// 首轮没有用到的仓储位置交回范围内自动选择；启用中的充电端已由首轮计划保留。
	choice := func(value EnergyChoice) EnergyChoice {
		if value.FacilityID == 2209 && !selected[value.ChargePlanetID] && (!req.EnablePower || value.Mode != "fixed") {
			value.FacilityID, value.ChargePlanetID = 0, 0
			if value.Mode == "fixed" {
				value.Mode = "auto"
			}
		}
		return value
	}
	req.Energy.Default = choice(req.Energy.Default)
	overrides := req.Energy.Overrides
	req.Energy.Overrides = nil
	for _, override := range overrides {
		if selected[override.PlanetID] {
			override.Choice = choice(override.Choice)
			req.Energy.Overrides = append(req.Energy.Overrides, override)
		}
	}
	supplies := req.Dyson.Supplies
	req.Dyson.Supplies = nil
	for _, supply := range supplies {
		planets := supply.PlanetIDs
		supply.PlanetIDs = nil
		for _, id := range planets {
			if selected[id] {
				supply.PlanetIDs = append(supply.PlanetIDs, id)
			}
		}
		if len(supply.PlanetIDs) > 0 {
			req.Dyson.Supplies = append(req.Dyson.Supplies, supply)
		}
	}
	if req.Dyson.Mode == "sphere" && len(req.Dyson.Supplies) == 0 {
		req.Dyson.Mode = "unconfigured"
	}
	return req
}
