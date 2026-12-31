package industryworkspace

// 文件职责：为同一轮物流实装按星派工。使用：分货试排、收发隔离或补槽。
// 边界：工位只读已验工地，不能跨批施工或在同一颗星上并发试排。

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

type freightSiteJob struct {
	work   int64 // 收发重建的预计实物检查量，零表示保持原派工顺序。
	id     int64
	reason string
	run    func() freightSiteOutcome
}

type freightSiteOutcome struct {
	actual *industryplan.PlanetActual // 可选重建未通过时为空，保留原工地。
	reason string
	err    error
}

// freightRebuildWork 按旧图实体数和塔数估算换塔、带路和派机的复核量，不参与实物验收。
func freightRebuildWork(a industryplan.PlanetActual) int64 {
	base, _ := a.Artifact.(*verifiedConstruction)
	if base == nil {
		return 0
	}
	return int64(base.layout.BuildingCount) * int64(base.layout.StationCount)
}

// freightDispatchOrder 只调整并发起工顺序，同等工作量保持清单顺序。串行或整批能一次开工时不调整。
func freightDispatchOrder(jobs []freightSiteJob, workers int) []int {
	order := make([]int, len(jobs))
	for i := range order {
		order[i] = i
	}
	if workers > 1 && workers < len(jobs) {
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(jobs[b].work, jobs[a].work) })
	}
	return order
}

// rebuildFreightBatch 职责：工位空出时派下一星，主协程独占进度与最终写回。
// 使用：同批任务已按工地聚合。边界：必需项退件后停止派新单，收齐在途结果并按原序报告首错。
func rebuildFreightBatch(ctx context.Context, plan *industryplan.Result, jobs []freightSiteJob, workers int, progress func(industryplan.Progress)) error {
	if len(jobs) == 0 || ctx.Err() != nil {
		return ctx.Err()
	}
	seen := make(map[int64]bool, len(jobs))
	for _, job := range jobs {
		if seen[job.id] {
			return fmt.Errorf("星球 %d 在同一批物流施工中重复", job.id)
		}
		seen[job.id] = true
	}
	workers = max(1, min(workers, len(jobs)))
	order := freightDispatchOrder(jobs, workers)
	results := make([]freightSiteOutcome, len(jobs))
	finished := make(chan int, workers)
	var wg sync.WaitGroup
	next, done := 0, 0
	emit := func(i int, kind, why string) {
		if progress != nil && ctx.Err() == nil {
			progress(industryplan.Progress{Phase: "blueprint", PlanetID: jobs[i].id, Completed: done, Total: len(jobs),
				Trace: &industryplan.ProgressTrace{Kind: kind, Reason: why}})
		}
	}
	run := func(i int) {
		if ctx.Err() == nil {
			results[i] = jobs[i].run()
		}
		finished <- i
	}
	stopped := false
	for {
		for !stopped && next < len(jobs) && next-done < workers {
			if err := search.Checkpoint(ctx); err != nil {
				results[order[next]].err = err
				stopped = true
				break
			}
			i := order[next]
			emit(i, "site-start", jobs[i].reason)
			next++
			if workers == 1 {
				run(i)
			} else {
				wg.Add(1)
				go func() {
					defer wg.Done()
					run(i)
				}()
			}
		}
		if done == next {
			break
		}
		i := <-finished
		done++
		stopped = stopped || results[i].err != nil || ctx.Err() != nil
		emit(i, "site-checked", results[i].reason)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, result := range results {
		if result.err != nil {
			return result.err
		}
	}
	// settle 会读取 plan.Actuals 中的原图，必须等所有工位退出再一次性提交本批。
	changed := false
	for i, result := range results {
		if result.actual != nil {
			plan.Actuals[jobs[i].id] = *result.actual
			changed = true
		}
	}
	if changed {
		plan.ReconcileExpandedFleet()
	}
	return ctx.Err()
}
