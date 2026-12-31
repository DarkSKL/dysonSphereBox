package industryplan

import "slices"

// 文件职责：识别因实测欠电而连续重开的制造复核批次。使用：换档后只比较相邻的首批。
// 边界：仅改变本轮等待策略，取消工地不提供容量证据，修订后的合同仍须逐星核验。

// interruptedPowerGroup 职责：保留一次实装退件和同批未决工地的制造分工。
// 使用：下一轮决定是否收齐这一批。边界：不持有蓝图或取消工地的负荷、错误及回执。
type interruptedPowerGroup struct {
	first    int64
	required float64
	sites    map[int64]PlanetPlan
}

// interruptedManufacturing 职责：识别一次实测欠电中断的制造工批，只保留欠电星和未决工地。
// 使用：原首批工位全部回收后。边界：已成功工地不参与等待，缓存、非制造和混合退件仍沿用早停。
func interruptedManufacturing(front, completed []siteLayoutCheck) *interruptedPowerGroup {
	if len(front) < 3 || len(completed) == 0 || len(completed) >= len(front) {
		return nil
	}
	group := &interruptedPowerGroup{sites: make(map[int64]PlanetPlan, len(front))}
	for _, job := range front {
		id := job.input.PlanetID
		if _, exists := group.sites[id]; exists || id <= 0 || job.reused || len(job.input.Plan.Productions) == 0 || job.input.Power == nil {
			return nil
		}
		group.sites[id] = job.input
	}
	for _, job := range completed {
		id := job.input.PlanetID
		site, ok := group.sites[id]
		if !ok || job.reused || id == group.first {
			return nil
		}
		if job.err == nil {
			delete(group.sites, id)
			continue
		}
		load := measuredEarlyLoad(job.err)
		if group.first != 0 || load == nil || !(load.RequiredMW > site.Power.PowerMW+site.Power.ExternalGridMW+1e-6) {
			return nil
		}
		group.first, group.required = id, load.RequiredMW
	}
	if group.first == 0 {
		return nil
	}
	return group
}

// splitRecheck 在紧邻的首批中按本轮顺序收齐上轮未决工地。补位和已成功工地仍按新合同复核。
// 边界：缺席、重复或换工艺时原批不拆分。只读本轮列表，不调整其它工批。
func (group *interruptedPowerGroup) splitRecheck(front []siteLayoutCheck, policy assignment) (joined, rest []siteLayoutCheck) {
	if group == nil || len(front) < len(group.sites) {
		return nil, front
	}
	seen := make(map[int64]bool, len(front))
	for _, job := range front {
		id := job.input.PlanetID
		if seen[id] {
			return nil, front
		}
		seen[id] = true
		if _, ok := group.sites[id]; ok {
			joined = append(joined, job)
		} else {
			rest = append(rest, job)
		}
	}
	if !group.repeats(joined, policy) {
		return nil, front
	}
	return joined, rest
}

// repeats 只判断是否值得等同一批制造工地，不复用任何施工结论。
// 燃料重报价可能改变同工序的机台数量。工区迁移、换工艺、未补足或机位首验仍走原序。
func (group *interruptedPowerGroup) repeats(front []siteLayoutCheck, policy assignment) bool {
	if group == nil || group.first != policy.verifyFirst || policy.verifyFleetFirst || len(front) != len(group.sites) {
		return false
	}
	increased := false
	for _, job := range front {
		site := job.input
		old, found := group.sites[site.PlanetID]
		if !found || job.reused || site.Power == nil || len(old.Plan.Productions) != len(site.Plan.Productions) ||
			!slices.Equal(old.BlockIDs, site.BlockIDs) {
			return false
		}
		for i, row := range site.Plan.Productions {
			prior := old.Plan.Productions[i]
			if row.RecipeID != prior.RecipeID || row.MachineID != prior.MachineID || row.ProliferatorMode != prior.ProliferatorMode ||
				row.IncreasePoints != prior.IncreasePoints {
				return false
			}
		}
		if site.PlanetID == group.first {
			supply := site.Power.PowerMW + site.Power.ExternalGridMW
			increased = finite(supply) && supply > old.Power.PowerMW+old.Power.ExternalGridMW+1e-6 && supply >= group.required-1e-6
		}
	}
	return increased
}
