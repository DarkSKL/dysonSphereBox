package industryplan

// 文件职责：为机位分流后的矿源修正选择需要同时复核的供电工地。
// 使用：分散制造的非末档初排。边界：只调整首批派工，不修改分工、供电、外供或跨档回执。

import (
	"cmp"
	"slices"
)

// mineFleetPowerGroup 职责：在纯矿星机位超额后又修正矿源时，收齐同矿工地的真实负荷。
// 使用：首星尚未通过整星核验，矿源预检已替代机位首验标记时调用。
// 边界：旧负荷只用于排序，最多增加两个并行工位，成功后余下合同仍须原序核验。
// 逻辑流：1. 确认首星已有机位退件与矿源限制 => 2. 按实装负荷和新航程比较供电余量 => 3. 拆出一轮能验完的小批。
func mineFleetPowerGroup(jobs []siteLayoutCheck, workers int, policy assignment, verified map[int64]verifiedLayout, checks map[int64]siteCheckStats) ([]siteLayoutCheck, []siteLayoutCheck) {
	if workers < 2 || len(jobs) <= workers || policy.verifyFleetFirst || policy.completeFeedback || policy.completeMeasuredPower || policy.retainedWorksites {
		return nil, jobs
	}
	first := jobs[0].input
	stats := checks[first.PlanetID]
	if first.PlanetID != policy.verifyFirst || jobs[0].reused || stats.lastFleetFailure <= 0 || stats.lastSuccess > 0 ||
		len(first.Mines) == 0 || len(first.Plan.Productions) != 0 {
		return nil, jobs
	}
	if _, passed := verified[first.PlanetID]; passed {
		return nil, jobs
	}
	// 机位分流与矿口上限都可能让同货改道。彻底退出的矿源也要保留其货种关联。
	items := map[int]bool{}
	for key := range policy.sourceLimits {
		if key.planetID == first.PlanetID {
			items[key.itemID] = true
		}
	}
	for key, excluded := range policy.excludedSources {
		if excluded && key.planetID == first.PlanetID {
			items[key.itemID] = true
		}
	}
	if len(items) == 0 {
		return nil, jobs
	}
	var peers []int
	margin := make([]float64, len(jobs))
	for i, job := range jobs {
		if job.reused && job.err != nil {
			return nil, jobs
		}
		site := job.input
		old, ok := verified[site.PlanetID]
		if i == 0 || job.reused || !ok || checks[site.PlanetID].hadMeasuredShortfall || len(site.Plan.Productions) != 0 ||
			site.Power == nil || old.actual.Power == nil || old.actual.Power.RequiredMW <= 0 ||
			!slices.ContainsFunc(site.Mines, func(m Mine) bool { return items[m.ItemID] && m.RatePerMinute > 0 }) {
			continue
		}
		supply := site.Power.PowerMW + site.Power.ExternalGridMW
		load := old.actual.Power.RequiredMW + (site.OutboundVesselMW - old.site.OutboundVesselMW)
		if supply > 0 && finite(supply) && load > 0 && finite(load) {
			margin[i] = supply - load
			peers = append(peers, i)
		}
	}
	if len(peers) == 0 {
		return nil, jobs
	}
	slices.SortFunc(peers, func(a, b int) int {
		return cmp.Or(cmp.Compare(margin[a], margin[b]), cmp.Compare(jobs[a].input.PlanetID, jobs[b].input.PlanetID))
	})
	peers = peers[:min(len(peers), workers-1, 2)]
	group := []siteLayoutCheck{jobs[0]}
	for _, i := range peers {
		group = append(group, jobs[i])
	}
	rest := make([]siteLayoutCheck, 0, len(jobs)-len(group))
	for i := 1; i < len(jobs); i++ {
		if !slices.Contains(peers, i) {
			rest = append(rest, jobs[i])
		}
	}
	return group, rest
}
