package industryplan

// 文件职责：有确切失败回执时提前归还大型候选；使用：首次多星施工；边界：归还前收回全部工位，确认成功仍须核对所有星。

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"DysonSphereBox/helper/industryplan/search"
)

// earlySiteFeedback 沿用实装错误类型，同时标明该批只收到了已完成的工位。
type earlySiteFeedback struct{ cause error }

func (e *earlySiteFeedback) Error() string { return e.cause.Error() }
func (e *earlySiteFeedback) Unwrap() error { return e.cause }

// searchFingerprint 保证保底搜索的首份合同和后续修复可独立走完整原路径。
func (p assignment) searchFingerprint(r Result) string {
	key := fingerprint(r, p.fullSearch)
	if len(p.coalFirstSites) > 0 {
		key = fmt.Sprintf("煤先施工%v/%s", slices.Sorted(maps.Keys(p.coalFirstSites)), key)
	}
	if len(p.miningWitnesses) > 0 {
		key = "矿区回放/" + key
	}
	if p.retainedWorksites {
		key = "沿用制造工地/" + key
	}
	if p.completeMeasuredPower {
		key = "完整实测供电/" + key
	}
	if p.completeFeedback {
		return "完整反馈/" + key
	}
	return key
}

// checkEarlyLayoutBatch 在第一个可供修复的真实失败发生时停止派工。已完成的精确回执仍按输入次序归并。
func checkEarlyLayoutBatch(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) ([]siteLayoutCheck, bool) {
	batch, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	next := 0
	completed := make([]bool, len(jobs))
	early := false
	work := func() {
		for {
			mu.Lock()
			if batch.Err() != nil || next == len(jobs) {
				mu.Unlock()
				return
			}
			index := next
			next++
			job := &jobs[index]
			id := job.input.PlanetID
			p.PlanetID = id
			if !job.reused {
				publishLayoutTrace(progress, p, "site-start", false)
			} else {
				progress(p)
			}
			mu.Unlock()
			reported := 0
			if !job.reused {
				clock := search.ActiveTimer(ctx)
				workCtx := context.WithValue(batch, placedMachinesKey{}, func(count int) {
					mu.Lock()
					defer mu.Unlock()
					reported += count
					p.WorkDone += count
					p.PlanetID = id
					progress(p)
				})
				job.actual, job.err = validate(workCtx, job.input)
				if job.err == nil {
					job.err = verifyPorts(job.input, job.actual)
				}
				job.elapsed = clock()
			}
			mu.Lock()
			if job.err == nil {
				completed[index] = true
				p.Completed++
				p.WorkDone += layoutWork(job.input) - reported
				p.PlanetID = id
				publishLayoutTrace(progress, p, "site-checked", job.reused)
			} else if batch.Err() == nil {
				completed[index] = true
				// 中止后的错误即使转换成内部超时，也不能作为新分工中的容量证据。
				early = true
				cancel()
			}
			mu.Unlock()
		}
	}
	var wg sync.WaitGroup
	for i := 1; i < min(limit, len(jobs)); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); work() }()
	}
	work()
	wg.Wait()
	out := make([]siteLayoutCheck, 0, next)
	for i, job := range jobs[:next] {
		if completed[i] {
			out = append(out, job)
		}
	}
	return out, early
}
