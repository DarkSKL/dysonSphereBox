package industryplan

// 文件职责：按实摆超额塔上单种货物的收发量提出下一份试排。
// 使用：普通的按比例分流或迁移后仍可能保留整块高负荷带口时优先尝试。
// 边界：距离和塔对会随布局变化，只新增候选，保留原分工修复和完整施工核验。

import (
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// peakRate 职责：识别独占一座塔仍会超限的单向货流。使用：按原塔距离试算减量。
// 边界：本需为负、本供为正，共塔叠加、双向或整星下界退件没有可迁移的单口证据。
func (e *LocalFleetError) peakRate() (rate, target float64) {
	if e.ItemID <= 0 || e.Capacity <= 1 || e.Required <= e.Capacity ||
		!finite(e.PeakLoad) || e.PeakLoad <= float64(e.Capacity-1) ||
		!finite(e.PeakInput) || !finite(e.PeakOutput) || e.PeakInput < 0 || e.PeakOutput < 0 ||
		(e.PeakInput > 0) == (e.PeakOutput > 0) {
		return 0, 0
	}
	rate = e.PeakOutput - e.PeakInput
	// 实摆按向上取整后另留一架计算，减量只拟合该货单独使用这座塔的工况。
	return rate, math.Abs(rate) * (float64(e.Capacity-1) / e.PeakLoad)
}

// spreadFactoryLoad 职责：迁出与超额带口同向、同速的重复制造块。使用：在单项或联合修复之后追加优先方案。
// 边界：只向允许的已开工星分散，保护已改派块、保留工地和其它退件的修正。没有足够承接星时保留原方案。
// 逻辑流：1. 匹配超限塔净流 => 2. 排除同方向已有高负荷的工地 => 3. 优先就地接通上下游，每星接一块。
func (e *LocalFleetError) spreadFactoryLoad(before, partial assignment, book Result, from int64, planets map[int64]Planet, buildable []int64) (assignment, bool) {
	peak, target := e.peakRate()
	if peak == 0 || before.retainedWorksites || len(book.Planets) < 2 {
		return partial, false
	}
	index := slices.IndexFunc(book.Planets, func(site PlanetPlan) bool { return site.PlanetID == from })
	if index < 0 {
		return partial, false
	}
	source := book.Planets[index]
	if len(source.BlockIDs) != len(source.Plan.Productions) {
		return partial, false
	}
	net := func(line quant.Production) float64 {
		return recipeItemRate(line.Outputs, e.ItemID) - recipeItemRate(line.Inputs, e.ItemID)
	}
	var pending []int
	occupied := make(map[int64]bool)
	for i, line := range source.Plan.Productions {
		rate := net(line)
		if !finite(rate) || math.Abs(rate-peak) > quant.FlowTolerance(rate, peak) {
			continue
		}
		block := source.BlockIDs[i]
		if partial.changed[block] || before.changed[block] {
			occupied[partial.moves[block]] = true
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return partial, false
	}
	hosts := make(map[int64]map[int]float64)
	for _, site := range book.Planets {
		id := site.PlanetID
		if id == from || occupied[id] || partial.fullFactories[id] || !planets[id].Buildable || !slices.Contains(buildable, id) {
			continue
		}
		if slices.ContainsFunc(site.Plan.Productions, func(line quant.Production) bool {
			rate := net(line)
			return rate*peak > 0 && math.Abs(rate) > target
		}) {
			continue
		}
		hosts[id] = factoryHostBalance(site)
	}
	if len(hosts) < len(pending) {
		return partial, false
	}
	next := partial
	next.moves = partial.fixedBlockMoves(book)
	next.changed = maps.Clone(partial.changed)
	if next.changed == nil {
		next.changed = make(map[string]bool)
	}
	for _, i := range pending {
		var chosen int64
		var best float64
		for id, balance := range hosts {
			score := localFactoryFlow(balance, source.Plan.Productions[i])
			if chosen == 0 || score > best || score == best && preferFactoryHost(planets[from], planets[id], planets[chosen], nil) {
				chosen, best = id, score
			}
		}
		block := source.BlockIDs[i]
		next.moves[block], next.changed[block] = chosen, true
		delete(hosts, chosen)
	}
	return next, true
}
