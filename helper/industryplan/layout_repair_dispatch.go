package industryplan

// 文件职责：分开普通并行修复的发工次序与退件优先级。
// 使用：同轮实摆时让已知慢工地提前开始；边界：按原优先级补查缺失回执，不重验同一份已确认结果。

import (
	"cmp"
	"context"
	"errors"
	"slices"
)

// fleetBlockerPrefix 在整批后备反复分流时查找顺序靠前、上次实摆仍装不下的制造区。
// 只划分同一批的派工边界，保留原顺序。已复用的成功图、欠电或初次退件不作为阻断依据。
func fleetBlockerPrefix(jobs []siteLayoutCheck, workers int, policy assignment, checks map[int64]siteCheckStats) int {
	if !policy.completeFeedback || !policy.verifyFleetFirst || policy.retainedWorksites ||
		workers < 2 || len(jobs) <= workers || jobs[0].input.PlanetID != policy.verifyFirst ||
		jobs[0].reused || checks[policy.verifyFirst].failures < 2 {
		return 0
	}
	for i := 1; i < workers; i++ {
		job := jobs[i]
		if !job.reused && len(job.input.Plan.Productions) > 0 && checks[job.input.PlanetID].unplacedFactory {
			return i + 1
		}
	}
	return 0
}

// checkFleetBlockerBatch 先核对首星至上轮制造阻断点，收齐实际回执。
// 仍按整批规则处理机位、实装欠电及矿源缺口。只有本轮再次发生不可独立修复的退件才停止派新工。
func checkFleetBlockerBatch(ctx context.Context, jobs []siteLayoutCheck, prefix, workers int, validate Validator, p Progress, progress func(Progress)) []siteLayoutCheck {
	publishLayoutTrace(progress, p, "fleet-blocker-front", false)
	first := checkLayoutBatch(ctx, jobs[:prefix], workers, validate, p, progress)
	if len(first) < prefix || ctx.Err() != nil {
		return first
	}
	for _, job := range first {
		if job.err != nil {
			if !independentSiteShortfall(job.err) {
				return first
			}
			continue
		}
		p.Completed++
		p.WorkDone += layoutWork(job.input)
	}
	return append(first, checkLayoutBatch(ctx, jobs[prefix:], workers, validate, p, progress)...)
}

// checkTimedRepairBatch 使用上一轮工时调度同风险工地。早停时补查原序中已知阻断项之前的空缺；归并仍以原序区分补电、仓位和几何。
func checkTimedRepairBatch(ctx context.Context, jobs []siteLayoutCheck, workers int, first int64, stats map[int64]siteCheckStats, validate Validator, p Progress, progress func(Progress), shortGeometry bool) []siteLayoutCheck {
	ranked := slices.Clone(jobs)
	slices.SortStableFunc(ranked, func(a, b siteLayoutCheck) int {
		x, y := a.input.PlanetID, b.input.PlanetID
		if x == first && y != first {
			return -1
		}
		if y == first && x != first {
			return 1
		}
		if priority := cmp.Compare(stats[y].failureRate(), stats[x].failureRate()); priority != 0 {
			return priority
		}
		return cmp.Compare(stats[y].lastSuccess, stats[x].lastSuccess)
	})
	batchCtx := ctx
	if shortGeometry {
		batchCtx = context.WithValue(ctx, stopOnFinalGeometry{}, true)
	}
	if slices.EqualFunc(ranked, jobs, func(a, b siteLayoutCheck) bool { return a.input.PlanetID == b.input.PlanetID }) {
		return checkLayoutBatch(batchCtx, jobs, workers, validate, p, progress)
	}
	checked := checkLayoutBatch(batchCtx, ranked, workers, validate, p, progress)
	// 两轮都来自同一份 jobs，合并的是同星同合同的实际回执。已取消的未知项不会出现在 checked 中。
	records := make(map[int64]siteLayoutCheck, len(checked))
	for _, job := range checked {
		records[job.input.PlanetID] = job
		if job.err == nil {
			p.Completed++
			p.WorkDone += layoutWork(job.input)
		}
	}
	var missing []siteLayoutCheck
	for _, job := range jobs {
		if actual, found := records[job.input.PlanetID]; found {
			if actual.err != nil && !independentSiteShortfall(actual.err) {
				break
			}
		} else {
			missing = append(missing, job)
		}
	}
	if len(missing) != 0 && ctx.Err() == nil {
		// 补查按原序启动，不因一次晚到的几何退件取消已在核验的原优先级前项。
		for _, job := range checkLayoutBatch(ctx, missing, workers, validate, p, progress) {
			records[job.input.PlanetID] = job
		}
	}
	checked = checked[:0]
	firstBlock := -1
	for _, job := range jobs {
		if actual, found := records[job.input.PlanetID]; found {
			if firstBlock < 0 && actual.err != nil && !independentSiteShortfall(actual.err) {
				firstBlock = len(checked)
			}
			checked = append(checked, actual)
		}
	}
	var geometry *SiteGeometryError
	if shortGeometry && firstBlock > 0 && errors.As(checked[firstBlock].err, &geometry) {
		// 原序首个阻断为原版几何时，保留几何先于独立欠电等缺口的旧规则。
		failure := checked[firstBlock]
		copy(checked[1:firstBlock+1], checked[:firstBlock])
		checked[0] = failure
	}
	return checked
}
