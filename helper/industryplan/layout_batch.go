package industryplan

// 文件职责：核验同轮独立星球并汇总供电缺口。使用：真实施工入口可指定并发度。
// 边界：回执按原核验顺序归并，只有全部星球均通过才可导出。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"DysonSphereBox/helper/industryplan/search"
)

// siteLayoutCheck 保存一颗星的独立输入、实际回执和耗时，供主线程逐项提交。
type siteLayoutCheck struct {
	input   PlanetPlan
	actual  PlanetActual
	reused  bool
	elapsed time.Duration
	err     error
}

// checkLayoutBatch 职责：按优先顺序派发独立施工合同，工位空出即接下一颗星。
// 使用：核验一个固定分工。边界：并行工位可收齐能分别修正的缺电或矿源缺口；空间失败停止派新工，低算力入口保留逐星反馈。
type stopAfterFirstImprovementFailure struct{}

// stopOnFinalGeometry 职责：标记可在原版几何终检失败后提前结束的初次工批。
// 使用：大型并行分工试排；边界：完整反馈后备不启用，独立欠矿、欠电仍尽量收齐。
type stopOnFinalGeometry struct{}

// collectSerialPower 在单工位补电复核里一起收回已装完设备的欠电量，供原分工合并报价。
// 机组放不下、矿源不足及尚未实装的估算仍立即退回。
type collectSerialPower struct{}

// knownSerialPowerFeedback 收齐与当前施工合同精确匹配的实装欠电及成功回执。
// 使用：单工位在新报价前暂缓未施工的星；边界：估算退件仍按原顺序处理，完整反馈后备不走此捷径。
func knownSerialPowerFeedback(jobs []siteLayoutCheck) ([]siteLayoutCheck, bool) {
	found := false
	for _, job := range jobs {
		if !job.reused || job.err == nil {
			continue
		}
		if measuredEarlyLoad(job.err) == nil {
			return jobs, false
		}
		found = true
	}
	if !found {
		return jobs, false
	}
	known := slices.DeleteFunc(jobs, func(job siteLayoutCheck) bool { return !job.reused })
	return known, len(known) < len(jobs)
}

func checkLayoutBatch(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) []siteLayoutCheck {
	firstOnly, _ := ctx.Value(stopAfterFirstImprovementFailure{}).(bool)
	stopGeometry, _ := ctx.Value(stopOnFinalGeometry{}).(bool)
	serialPower, _ := ctx.Value(collectSerialPower{}).(bool)
	firstBad := len(jobs)
	geometryFailure := len(jobs)
	workContext := ctx
	var stopWork context.CancelFunc
	if stopGeometry && !firstOnly && limit > 1 {
		workContext, stopWork = context.WithCancel(ctx)
		defer stopWork()
	}
	var pending map[int]context.CancelFunc
	var discarded []bool
	if firstOnly {
		pending = make(map[int]context.CancelFunc, limit)
		discarded = make([]bool, len(jobs))
	}
	var mu sync.Mutex
	next, stopped := 0, false
	work := func() {
		for {
			mu.Lock()
			if next >= firstBad || stopped || ctx.Err() != nil {
				mu.Unlock()
				return
			}
			index := next
			job := &jobs[index]
			next++
			jobCtx := workContext
			var cancel context.CancelFunc
			if firstOnly && !job.reused {
				jobCtx, cancel = context.WithCancel(ctx)
				pending[index] = cancel
			}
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
				timer := search.ActiveTimer(ctx)
				workCtx := context.WithValue(jobCtx, placedMachinesKey{}, func(count int) {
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
				job.elapsed = timer()
			}

			mu.Lock()
			if cancel != nil {
				delete(pending, index)
				discarded[index] = jobCtx.Err() != nil && ctx.Err() == nil && job.err != nil
				cancel()
			}
			if job.err != nil {
				if geometryFailure < len(jobs) {
					// 取消后的失败即使被生成器包装成其它错误，也不参与下一轮分工。
					discarded[index] = true
				} else if firstOnly && !discarded[index] && index < firstBad {
					firstBad = index
					for running, stop := range pending {
						if running > firstBad {
							stop()
						}
					}
				} else if !firstOnly && (!independentSiteShortfall(job.err) || limit <= 1 && (!serialPower || measuredEarlyLoad(job.err) == nil)) {
					var geometry *SiteGeometryError
					if stopWork != nil && !stopped && ctx.Err() == nil && errors.As(job.err, &geometry) {
						// 确定已无法交付的工批先修几何。保留已收回的独立缺口和全部通过的实物。
						geometryFailure = index
						discarded = make([]bool, len(jobs))
						stopWork()
					}
					stopped = true
				}
			} else {
				p.Completed++
				p.WorkDone += layoutWork(job.input) - reported
				p.PlanetID = id
				publishLayoutTrace(progress, p, "site-checked", job.reused)
			}
			mu.Unlock()
		}
	}
	var workers sync.WaitGroup
	// 当前调用也承担一个工位，低算力和单星核验仍然串行。
	for i := 1; i < min(limit, len(jobs)); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			work()
		}()
	}
	work()
	workers.Wait()
	if !firstOnly && geometryFailure == len(jobs) {
		return jobs[:next]
	}
	if geometryFailure < len(jobs) {
		// 把终检原因提到补电等独立缺口前面，免得先补电后又完整重做这份坏图。
		jobs[0], jobs[geometryFailure] = jobs[geometryFailure], jobs[0]
		discarded[0], discarded[geometryFailure] = discarded[geometryFailure], discarded[0]
	}
	kept := jobs[:0]
	for i := 0; i < next; i++ {
		if !discarded[i] {
			kept = append(kept, jobs[i])
		}
	}
	return kept
}

// overCapacityLocalFleet 只识别可按货物分流的真实机位不足，不把布局或缺少物流资料作为机位证据。
func overCapacityLocalFleet(err error) bool {
	var fleet *LocalFleetError
	return errors.As(err, &fleet) && fleet.ItemID > 0 && fleet.Required > fleet.Capacity
}

// checkFleetRepairBatch 先完整核验上一轮唯一的机位超额工地。仍超额时用原候选修复与完整反馈后备，
// 通过或出现其它独立反馈时继续检查其余合同，不重复启动已核验工地，仍汇总余下施工失败。
func checkFleetRepairBatch(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) ([]siteLayoutCheck, bool) {
	first := checkLayoutBatch(ctx, jobs[:1], 1, validate, p, progress)
	if len(first) == 0 || ctx.Err() != nil {
		return first, false
	}
	if err := first[0].err; err != nil {
		if overCapacityLocalFleet(err) {
			return first, true
		}
		if !independentSiteShortfall(err) {
			return first, false
		}
	} else {
		p.Completed++
		p.WorkDone += layoutWork(first[0].input)
	}
	return append(first, checkLayoutBatch(ctx, jobs[1:], limit, validate, p, progress)...), false
}

// siteFailure 保存一颗星的实际施工反馈。
type siteFailure struct {
	planetID int64
	err      error
}

// siteFeedbackBatch 保留排序最前的失败星，以及可在同一候选中分别调整的供电或矿源缺口。
type siteFeedbackBatch struct {
	first  error
	others []siteFailure
	// surveyedMining 只保留本轮通过真实矿区预检的合同，供同一布局的联合修复优先重用。
	surveyedMining map[int]map[int64]float64
	factoryCuts    map[int64]int     // 同批次已完成制造试排的第一块未落位工序，只用于下一轮联合换址。
	factoryPower   map[int64]float64 // 同批其他星已测得的供电负荷，随迁厂候选重新核算机组及其燃料。
	storage        resourceSite      // 同批实摆缺少仓储塔位的第一种余料与其工地。
}

// Error 沿用首颗失败星的实际施工诊断。
func (b *siteFeedbackBatch) Error() string { return b.first.Error() }

// Unwrap 保持现有供电错误分类可用。
func (b *siteFeedbackBatch) Unwrap() error { return b.first }

// independentSiteShortfall 识别能逐星反馈的供电、采集与本地货运约束。能源设施放不下仍需要重新选址。
func independentSiteShortfall(err error) bool {
	var power *PowerLoadError
	var source *SourcePlacementError
	return errors.As(err, &power) && power.AvailableMW == nil || errors.As(err, &source) && source.ItemID > 0 ||
		overCapacityLocalFleet(err)
}

// layoutBatchFailure 选择原顺序首个失败星，一并归还同批工地上可独立修正的缺口。
func layoutBatchFailure(jobs []siteLayoutCheck) (int64, error) {
	var first int64
	var failures siteFeedbackBatch
	for _, job := range jobs {
		if job.err == nil {
			continue
		}
		local := independentSiteShortfall(job.err)
		if first == 0 {
			first = job.input.PlanetID
			failures.first = fmt.Errorf("星球 %d：%w", first, job.err)
			var geometry *SiteGeometryError
			if !local && !errors.As(job.err, &geometry) {
				return first, failures.first
			}
		} else if local {
			failures.others = append(failures.others, siteFailure{job.input.PlanetID, job.err})
		}
	}
	if len(failures.others) > 0 {
		return first, &failures
	}
	return first, failures.first
}

// serialPowerBatchFailure 保留令串行核验停下的施工退件，同时交回此前各星实装的独立欠电。
func serialPowerBatchFailure(jobs []siteLayoutCheck, first int64, failure error) (int64, error) {
	if failure == nil || len(jobs) < 2 {
		return first, failure
	}
	last := jobs[len(jobs)-1]
	if last.err == nil || last.input.PlanetID == first || measuredEarlyLoad(last.err) != nil {
		return first, failure
	}
	batch := &siteFeedbackBatch{first: fmt.Errorf("星球 %d：%w", last.input.PlanetID, last.err)}
	for _, job := range jobs[:len(jobs)-1] {
		if measuredEarlyLoad(job.err) != nil {
			batch.others = append(batch.others, siteFailure{job.input.PlanetID, job.err})
		}
	}
	return last.input.PlanetID, batch
}

// surveySourceSites 核验整线当前需用的矿区和接收器，保留同一分工内各星各自测得的容量。
// 若整星合同已完整实摆且与本轮相同，可沿用其采集子合同，仍纳入本批通过的矿源。
func surveySourceSites(ctx context.Context, sites []PlanetPlan, world World, proven ...map[int64]bool) (int64, error) {
	var verified map[int64]bool
	if len(proven) > 0 {
		verified = proven[0]
	}
	var jobs []siteLayoutCheck
	for _, site := range sites {
		if len(site.Mines) != 0 || site.Photons != nil || site.CanRelocate && site.Power != nil && len(site.Plan.Productions) > 0 {
			jobs = append(jobs, siteLayoutCheck{input: site, reused: verified[site.PlanetID]})
		}
	}
	workersLimit := world.LayoutWorkers
	if BatchSourceSurvey(ctx) {
		// 大单矿区预检也有足够独立行星，复用已按本机并行度核定的施工工位数。
		workersLimit = max(workersLimit, world.LayoutVerificationWorkers)
	}
	if workersLimit <= 1 || len(jobs) <= 1 {
		for i := range jobs {
			checkSourceJob(ctx, world, &jobs[i])
			if jobs[i].err != nil && !BatchSourceSurvey(ctx) {
				return layoutBatchFailure(jobs[i : i+1])
			}
		}
		return collectSourceSurvey(ctx, jobs)
	}
	ordered, _ := ctx.Value(orderedSourceSurveyKey{}).(bool)
	checkSourceGroup(ctx, world, jobs, workersLimit, ordered)
	if ordered && ctx.Err() == nil {
		// 低于批量勘查阈值的加工试算只使用原顺序首个退件。并发完成的后项不能提前改变加工档位。
		for i := range jobs {
			if jobs[i].err != nil {
				return layoutBatchFailure(jobs[i : i+1])
			}
		}
	}
	return collectSourceSurvey(ctx, jobs)
}

// checkSourceJob 使用完全相同的实物入口执行整星矿源预检或单矿勘查。
func checkSourceJob(ctx context.Context, world World, job *siteLayoutCheck) {
	if job.err = search.Checkpoint(ctx); job.err == nil && !job.reused {
		job.err = world.CheckSourceSites(ctx, job.input)
	}
}

// checkSourceGroup 保持任务编号与结果位置，允许空闲工位处理下一颗星。
func checkSourceGroup(ctx context.Context, world World, jobs []siteLayoutCheck, workersLimit int, firstOnly bool) {
	// 按序领工，遇到首错只停止后续派发，已领到的前序矿口仍须收齐。批量勘查始终收齐所有矿口。
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(workersLimit, len(jobs)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				index := int(next.Add(1)) - 1
				if index >= len(jobs) {
					return
				}
				job := &jobs[index]
				checkSourceJob(ctx, world, job)
				if firstOnly && job.err != nil {
					next.Store(int64(len(jobs)))
					return
				}
			}
		}()
	}
	workers.Wait()
}

// collectSourceSurvey 在真实预检批次上补充成功矿区。普通施工失败或取消不携带矿量证据。
func collectSourceSurvey(ctx context.Context, jobs []siteLayoutCheck) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	id, err := layoutBatchFailure(jobs)
	if !BatchSourceSurvey(ctx) || !independentSiteShortfall(err) {
		return id, err
	}
	var batch *siteFeedbackBatch
	if !errors.As(err, &batch) {
		batch = &siteFeedbackBatch{first: err}
	}
	surveyed := Result{}
	for _, job := range jobs {
		if job.err == nil && len(job.input.Mines) > 0 {
			surveyed.Planets = append(surveyed.Planets, job.input)
		}
	}
	batch.surveyedMining = surveyedMineRates(surveyed)
	return id, batch
}
