package industryplan

// 文件职责：在已验证的获选星球内扩产；使用：充分开发选项；边界：保留最近可施工结果，不改变用户原始目标和供能声明。

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// Plan 职责：先验证净交付，再按需充分开发获选星球；使用：完整规划入口；边界：扩产始终保留最近一次可施工结果。
func Plan(ctx context.Context, req Request, world World, validate Validator, progress func(Progress)) (Result, error) {
	if req.DevelopFully && validate != nil {
		// 同档同选项的连续倍率共享逐星实物。完整星球合同相同才可取用，修复记录只用来安排检验次序。
		ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
		ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	}
	best, err := planOnce(ctx, req, world, validate, progress, nil)
	if err != nil {
		return best, err
	}
	if best.Verified {
		best.AchievedTargets = slices.Clone(req.Quant.Targets)
		best.miningSnapshotID = world.SnapshotID
	}
	if !req.DevelopFully || !best.Verified {
		return best, nil
	}
	selected := map[int64]bool{}
	for _, p := range best.Planets {
		selected[p.PlanetID] = true
	}
	fixed := world
	fixed.Planets = nil
	for _, p := range world.Planets {
		if selected[p.ID] {
			fixed.Planets = append(fixed.Planets, p)
		}
	}
	req = expansionReferences(req, selected)
	base := slices.Clone(req.Quant.Targets)
	req.autoExpansionCenter = req.CenterPlanetID == 0
	req.CenterPlanetID = best.CenterPlanetID
	req.DevelopFully = false
	factor := expansionProbe(best)
	bounds := expansionBounds{low: 1, nearFirst: factor < 2}
	for {
		if err := search.Checkpoint(ctx); err != nil {
			return Result{}, err
		}
		q := req
		q.Quant.Targets = slices.Clone(base)
		for i := range q.Quant.Targets {
			q.Quant.Targets[i].RatePerMinute *= factor
		}
		if progress != nil {
			progress(Progress{Phase: "expand"})
		}
		next, err := planOnce(ctx, q, fixed, validate, progress, &best)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err != nil {
			return best, err
		}
		if next.Verified {
			best = next
			best.AchievedTargets = slices.Clone(q.Quant.Targets)
			best.miningSnapshotID = world.SnapshotID
			bounds.low = factor
		} else if expansionCanSetUpper(next) {
			bounds.high = factor
			best.ExpansionNote = "已保留选中星球上通过全部核验的增产方案；继续扩产受到资源、运输或可用布局限制"
		} else {
			best.ExpansionNote = fmt.Sprintf("扩产尚未收敛：倍率 %.9g 的试算未能确定可行性（状态 %q，阶段 %q）；已保留通过全部核验的方案", factor, next.Status, next.LimitStage)
			break
		}
		if bounds.closed() {
			break
		}
		factor = bounds.next(factor)
	}
	best.ExtraTargets = nil
	for i, target := range best.AchievedTargets {
		if extra := target.RatePerMinute - base[i].RatePerMinute; extra > quant.FlowTolerance(0, 0) {
			best.ExtraTargets = append(best.ExtraTargets, quant.Target{ItemID: target.ItemID, RatePerMinute: extra})
		}
	}
	return best, nil
}

// expansionCanSetUpper 仅接受完整试算的确定失败，资料或搜索预算不足只表示区间尚未收敛。
func expansionCanSetUpper(trial Result) bool {
	return trial.LimitStage == "" && (trial.Status == "infeasible" || trial.Status == "layout_not_found")
}

const expansionTolerance = 1.02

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
	return max(1+1./64, math.Floor(factor*64)/64)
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
			policy.miningWitnesses[site.PlanetID] = actual.Artifact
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
