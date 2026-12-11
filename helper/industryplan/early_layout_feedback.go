package industryplan

// 文件职责：有确切失败回执时提前归还大型候选；使用：首次多星施工；边界：归还前收回全部工位，确认成功仍须核对所有星。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"DysonSphereBox/helper/industryplan/search"
)

// earlySiteFeedback 保留首个正式退件。已取消工地的实测负荷只用来报价，不当作完整核验回执。
type earlySiteFeedback struct {
	cause        error
	pendingPower []siteFailure
}

func (e *earlySiteFeedback) Error() string { return e.cause.Error() }
func (e *earlySiteFeedback) Unwrap() error { return e.cause }

// earlyPowerObserverKey 职责：按工位绑定实测补电提示；使用：提前取消的工批；边界：没有观察者时不保留测值。
type earlyPowerObserverKey struct{}

// measuredEarlyLoad 职责：区分实际装配欠电与容量下界；使用：记录早停供电提示；边界：未放下机组或没有实物证据时返回空。
func measuredEarlyLoad(err error) *PowerLoadError {
	var load *PowerLoadError
	if errors.As(err, &load) && load != nil && load.MeasuredLayout && load.AvailableMW == nil && finite(load.RequiredMW) && load.RequiredMW > 0 {
		return load
	}
	return nil
}

// ObserveEarlyLayoutPower 职责：向本轮工位登记已装完设备的真实持续负荷；使用：发电设施耗电核验。
// 边界：仅作同合同补电试价，成功的原合同覆盖测值。这不提前返回施工错误，也不等待其他工位。
func ObserveEarlyLayoutPower(ctx context.Context, load *PowerLoadError) {
	if remember, ok := ctx.Value(earlyPowerObserverKey{}).(func(*PowerLoadError)); ok && ctx.Err() == nil && measuredEarlyLoad(load) != nil {
		remember(load)
	}
}

// earlyPowerQuote 职责：在原单星报价上尝试带入取消前已实测的其他工地；使用：纯补电修复的独立候选。
// 边界：不调整仓位或制造分工，不改写原单星报价。新合同仍须完整核验。
func earlyPowerQuote(policy assignment, previous Result, cause error) (assignment, []siteFailure) {
	var early *earlySiteFeedback
	if !errors.As(cause, &early) || len(early.pendingPower) == 0 || !sameFactoryPowerRepair(policy, previous, cause) {
		return policy, nil
	}
	var applied []siteFailure
	for _, site := range previous.Planets {
		for _, pending := range early.pendingPower {
			if site.PlanetID == pending.planetID {
				if load := measuredEarlyLoad(pending.err); load != nil {
					if next, ok := policy.withMeasuredPower(site, load.RequiredMW); ok {
						policy = next
						applied = append(applied, pending)
					}
				}
				break
			}
		}
	}
	return policy, applied
}

// sameEarlyPowerWorksites 职责：燃料闭合后核对制造仍在原工地；使用：批准联合补电报价之前。
// 边界：引用实耗的工地还须保持逐块台数，其他工地原址增减机台及新航线仍按本轮合同实核。
func sameEarlyPowerWorksites(previous, next Result, measured []siteFailure) bool {
	locked := make(map[int64]bool, len(measured))
	for _, site := range measured {
		locked[site.planetID] = true
	}
	remaining := make(map[int64]PlanetPlan)
	for _, site := range previous.Planets {
		if len(site.Plan.Productions) != 0 {
			remaining[site.PlanetID] = site
		}
	}
	for _, site := range next.Planets {
		if len(site.Plan.Productions) == 0 {
			continue
		}
		old := remaining[site.PlanetID]
		if !slices.Equal(old.BlockIDs, site.BlockIDs) || len(old.Plan.Productions) != len(site.Plan.Productions) {
			return false
		}
		if locked[site.PlanetID] {
			for i, row := range site.Plan.Productions {
				if row.MachineCount != old.Plan.Productions[i].MachineCount {
					return false
				}
			}
		}
		delete(remaining, site.PlanetID)
	}
	return len(remaining) == 0
}

// supportsEarlyPowerQuote 职责：拒绝没有补到实测容量或换了制造工区的联合报价；使用：燃料闭合后、派工前。
// 边界：旧报价仍可试，额定负荷和物料守恒由真实施工复核。
func supportsEarlyPowerQuote(previous, next Result, pending []siteFailure) bool {
	if !sameEarlyPowerWorksites(previous, next, pending) {
		return false
	}
	for _, job := range pending {
		if load := measuredEarlyLoad(job.err); load == nil || !increasedMeasuredSupply(previous, next, job.planetID, load.RequiredMW) {
			return false
		}
	}
	return true
}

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

// checkEarlyLayoutBatch 职责：首个真实失败立即停止派工；使用：初次并行工批。
// 边界：正式回执仍按输入顺序，仅首退为实测欠电时返回取消前测值作额外试价。
func checkEarlyLayoutBatch(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) ([]siteLayoutCheck, bool, []siteFailure) {
	batch, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	next := 0
	completed := make([]bool, len(jobs))
	measured := make([]*PowerLoadError, len(jobs))
	early, measuredFailure := false, false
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
				workCtx = context.WithValue(workCtx, earlyPowerObserverKey{}, func(load *PowerLoadError) {
					mu.Lock()
					defer mu.Unlock()
					power := job.input.Power
					if batch.Err() == nil && power != nil && load.RequiredMW > power.PowerMW+power.ExternalGridMW+1e-6 &&
						(measured[index] == nil || load.RequiredMW < measured[index].RequiredMW) {
						measured[index] = load
					}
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
				measuredFailure = !job.reused && measuredEarlyLoad(job.err) != nil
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
	var pending []siteFailure
	for i, job := range jobs[:next] {
		if completed[i] {
			out = append(out, job)
		} else if measuredFailure && ctx.Err() == nil && measured[i] != nil {
			pending = append(pending, siteFailure{job.input.PlanetID, measured[i]})
		}
	}
	return out, early, pending
}
