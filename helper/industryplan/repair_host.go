package industryplan

// 文件职责：换档后避免向仍有机位风险的工地反复加派工序。
// 使用：真实运力退件的迁厂报价。边界：仅增加候选，原迁移顺序、合同和终检不变。

import (
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

// rebalanceMineSupply 职责：单座矿塔自身的满载货流已超机位时，按实测速率缩小矿区报价。
// 使用：分散制造的换档分流，在整星按比例减量仍可能留下同一满载带口时优先试验。
// 边界：只适用能由本地矿源解释的净供货。不改变资源储量或矿机设置；其余需求必须
// 由重新报价的货源补足，原分工和常规修复仍保留，不构成此星真实可采量的结论。
func (e *LocalFleetError) rebalanceMineSupply(before, partial assignment, book Result, from int64) (assignment, bool) {
	peak, target := e.peakRate()
	if peak <= 0 || target <= 0 || !finite(target) || e.RelayItem != 0 || before.retainedWorksites {
		return before, false
	}
	key := resourceSite{from, e.ItemID}
	if before.excludedSources[key] {
		return before, false
	}
	for _, site := range book.Planets {
		if site.PlanetID != from {
			continue
		}
		mined, _, _ := e.mineExports(site)
		if !finite(mined) || mined+quant.FlowTolerance(mined, peak) < peak {
			return before, false
		}
		for _, line := range site.Plan.Productions {
			if significant(recipeItemRate(line.Outputs, e.ItemID)) {
				return before, false
			}
		}
		limit := min(peak, mined)
		for _, p := range []assignment{before, partial} {
			if rate, ok := p.sourceLimits[key]; ok {
				limit = min(limit, rate)
			}
		}
		if limit <= target+quant.FlowTolerance(limit, target) {
			return before, false
		}
		moved := before
		moved.sourceLimits = maps.Clone(before.sourceLimits)
		if moved.sourceLimits == nil {
			moved.sourceLimits = make(map[resourceSite]float64)
		}
		moved.sourceLimits[key] = target
		return moved, true
	}
	return before, false
}

// relieveFleetHosts 职责：先从已开工的旱星中找有容量且尚未超载的承接星。
// 使用：只修改本次从退件星新迁出的工序。边界：不增加工地，保留同批其它修复，
// 不把旧退件当永久禁令，若有多处可选则优先本地供需互补、机台少的星球。
func relieveFleetHosts(ctx context.Context, before, next assignment, book Result, from int64, planets map[int64]Planet) (assignment, bool) {
	checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	if len(checks) == 0 || len(next.dryFactoryHosts) < 2 || len(next.changed) <= len(before.changed) {
		return next, false
	}
	index := slices.IndexFunc(book.Planets, func(p PlanetPlan) bool { return p.PlanetID == from })
	if index < 0 {
		return next, false
	}
	origin := book.Planets[index]
	if len(origin.BlockIDs) != len(origin.Plan.Productions) {
		return next, false
	}
	peak := peakFactoryUnits(book)
	used := make(map[int64]bool)
	for key, id := range next.moves {
		if next.changed[key] && !before.changed[key] {
			used[id] = true
		}
	}
	modified := false
	for i, key := range origin.BlockIDs {
		target := next.moves[key]
		if before.changed[key] || !next.changed[key] || target == 0 || target == from || checks[target].lastFleetFailure == 0 {
			continue
		}
		row := origin.Plan.Productions[i]
		var best int64
		var load int
		var score float64
		for _, site := range book.Planets {
			id := site.PlanetID
			if id == from || used[id] || next.fullFactories[id] || !planets[id].Buildable || checks[id].lastFleetFailure > 0 ||
				!slices.Contains(next.dryFactoryHosts, id) || site.Plan.MachineCount+row.MachineCount > peak {
				continue
			}
			flow := localFactoryFlow(factoryHostBalance(site), row)
			if best == 0 || flow > score || flow == score && (site.Plan.MachineCount < load ||
				site.Plan.MachineCount == load && preferFactoryHost(planets[from], planets[id], planets[best], nil)) {
				best, load, score = id, site.Plan.MachineCount, flow
			}
		}
		if best != 0 {
			if !modified {
				next.moves = maps.Clone(next.moves)
				modified = true
			}
			next.moves[key], used[best] = best, true
		}
	}
	return next, modified
}
