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

// miningLoadOption 职责：识别分流过的纯矿站为适应旧供电而改摆的情况。使用：同批制造工地需要补电时。
// 边界：原成功回执继续有效，另一种已实摆的矿路只提供新合同的试价。不得用估算、取消或外接电网扩容。
func miningLoadOption(job siteLayoutCheck, stats siteCheckStats, load *PowerLoadError) bool {
	site, actual := job.input, job.actual.Power
	return !job.reused && job.err == nil && stats.lastFleetFailure > 0 && len(site.Plan.Productions) == 0 &&
		len(site.Mines) > 0 && len(job.actual.ConnectedMining) > 0 && site.Power != nil && actual != nil &&
		site.Power.ExternalGridMW == 0 && actual.ExternalGridMW == 0 && actual.PowerMW == site.Power.PowerMW &&
		actual.RequiredMW > 0 && actual.RequiredMW <= actual.PowerMW+1e-6 && measuredEarlyLoad(load) != nil &&
		load.RequiredMW > actual.PowerMW+1e-6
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
	if p.nearbyExportSite != 0 && !p.completeMeasuredPower {
		key = fmt.Sprintf("近距外销%d/%s", p.nearbyExportSite, key)
	}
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

// runningFleetPeer 职责：补电或改矿后，避免已开工的新厂反复被同批取消。
// 使用：混合工地首次实测欠电时，先收齐被同一矿源退件中断的制造工地，或连续补电中断后新开工的厂。
// 边界：只等一座已经开工、没有任何回执的独立制造厂，不追加工地，不将估算、取消或超时作为运力证据。
func runningFleetPeer(active []siteLayoutCheck, completed []bool, checks map[int64]siteCheckStats, index int) int {
	site := active[index].input
	stats := checks[site.PlanetID]
	repeated := stats.powerStops >= 2
	if (!repeated && stats.sourceStop == nil) || stats.lastSuccess > 0 || stats.failures != 0 || len(site.Mines) == 0 || len(site.Plan.Productions) == 0 {
		return -1
	}
	// 连续补电已让混排厂多次失去回执。此时按派工顺序保留最早在途的新厂，
	// 不让它的机位退件被后来补入的工位遮住。同一矿源中止的重试保留原有次序。
	candidate := -1
	for i := index + 1; i < len(active); i++ {
		peer := active[i].input
		other := checks[peer.PlanetID]
		if (repeated || stats.sourceStop == other.sourceStop) &&
			!completed[i] && !active[i].reused && other.powerStops == 0 && other.failures == 0 && other.lastSuccess == 0 &&
			peer.Power != nil && len(peer.Mines) == 0 && len(peer.Plan.Productions) > 0 {
			candidate = i
			if repeated {
				break
			}
		}
	}
	return candidate
}

// newFactoryFleetPeer 职责：让滚动派工中刚补入的新厂有机会返回真实的机位退件。
// 使用：首次报价的纯制造厂实测欠电时，只看最后补入的实际工位。该厂须为尚未返回的采矿制造混排厂。
// 边界：首批工位、曾经开工的工地和复用回执均不参与。读取同伴的合同，不读取工位正在写入的结果。
func newFactoryFleetPeer(active []siteLayoutCheck, completed []bool, checks map[int64]siteCheckStats, index, workers int) int {
	newFactory := func(i int) bool {
		site := &active[i].input
		_, seen := checks[site.PlanetID]
		p := site.Power
		return !seen && !active[i].reused && len(site.Plan.Productions) > 0 &&
			p != nil && p.ExternalGridMW == 0 && p.RequiredMW > 0 && p.PowerMW >= p.RequiredMW && finite(p.PowerMW)
	}
	job := &active[index]
	if len(job.input.Mines) != 0 || !newFactory(index) {
		return -1
	}
	load := measuredEarlyLoad(job.err)
	if load == nil || load.RequiredMW <= job.input.Power.PowerMW+1e-6 ||
		errors.Is(job.err, context.Canceled) || errors.Is(job.err, context.DeadlineExceeded) {
		return -1
	}
	// 复用回执不占工位。只在两厂都由已完成的工位接手时调整先后，首批沿用原退件。
	started := 0
	for i := 0; i <= index; i++ {
		if !active[i].reused {
			started++
		}
	}
	if started <= workers {
		return -1
	}
	for i := len(active) - 1; i > index; i-- {
		if active[i].reused {
			continue
		}
		if !completed[i] && len(active[i].input.Mines) > 0 && newFactory(i) {
			return i
		}
		break
	}
	return -1
}

// supplyFallbacks 按分工中心保留独立补电前的机位合同。首退已派出的正常修复仍先执行。
type supplyFallbacks map[int64]*evaluated

// keep 分别供降档前的同档重试和普通候选耗尽时的完整重查取用。
// 不能覆盖尚未重查的同中心后备，也不能沿用清空了模板搜索范围的修复分工。
func (f supplyFallbacks) keep(original evaluated, tried map[string]bool) bool {
	center := original.policy.center
	if old := f[center]; old != nil && !tried[old.policy.searchFingerprint(old.result)] {
		return false
	}
	original.policy.completeFeedback = true
	if !tried[original.policy.searchFingerprint(original.result)] {
		f[center] = &original
		return true
	}
	return false
}

// take 仅在已报价候选与待报价分工均用尽时按中心编号取一份原合同，仍交给原队列登记指纹。
// 同档提前取用或完整反馈已经核过的合同不再派工。
func (f supplyFallbacks) take(tried map[string]bool) (evaluated, bool) {
	for _, center := range slices.Sorted(maps.Keys(f)) {
		held := f[center]
		delete(f, center)
		if !tried[held.policy.searchFingerprint(held.result)] {
			return *held, true
		}
	}
	return evaluated{}, false
}

// pendingSupplyKey 仅允许刚通过机位首验后的下一批等待在途供电回执。
type pendingSupplyKey struct{}

// jointSupplyKey 联合补电后的优先工批只等已经开工且上次因欠电中断的制造工地。
type jointSupplyKey struct{}

// interruptedSupplyPeer 在同批新厂机位超额时，给上轮同样被中断的后序工地一次返回实耗的机会。
// 边界：首批工位以实际开工计，不等新补位。优先已有测值的厂，同等条件取上次也被中断的末位，防止连续饿死。
// 过程测值只决定等待次序，不增加供电或运力。
func interruptedSupplyPeer(active []siteLayoutCheck, completed []bool, measured []*PowerLoadError, checks map[int64]siteCheckStats, index, workers int) int {
	if !overCapacityLocalFleet(active[index].err) {
		return -1
	}
	return retrySupplyPeer(active, completed, measured, checks, index, workers)
}

// retrySupplyPeer 机位已实测不足时只选择同批后序工地，保持等待方向单一，不能互相等待。
func retrySupplyPeer(active []siteLayoutCheck, completed []bool, measured []*PowerLoadError, checks map[int64]siteCheckStats, index, workers int) int {
	first := active[index]
	s := checks[first.input.PlanetID]
	if first.reused || s.failures != 0 || s.powerStops == 0 || len(first.input.Mines) == 0 ||
		len(first.input.Plan.Productions) == 0 {
		return -1
	}
	pick, started := -1, 0
	for i := range active {
		if active[i].reused {
			continue
		}
		started++
		if started > workers {
			break
		}
		if i <= index || completed[i] {
			continue
		}
		peer := active[i].input
		t := checks[peer.PlanetID]
		if t.powerStops == 0 || t.failures != 0 || len(peer.Plan.Productions) == 0 ||
			peer.Power == nil || peer.Power.ExternalGridMW != 0 || !(peer.Power.PowerMW >= peer.Power.RequiredMW && peer.Power.RequiredMW > 0) {
			continue
		}
		if pick < 0 || measured[i] != nil || measured[pick] == nil {
			pick = i
		}
	}
	return pick
}

// fleetWithSupply 保留机位首退。另一厂在同批的实际缺口仅作独立试价，不能当作机位已经通过。
type fleetWithSupply struct {
	cause  error
	supply siteFailure
}

func (e *fleetWithSupply) Error() string { return e.cause.Error() }
func (e *fleetWithSupply) Unwrap() error { return e.cause }

// runningPowerPeer 职责：在混排厂出现多货争用同塔时寻找供电余量更小的在途纯制造工地。
// 使用：此前的混排厂反复退件刚刚通过，后补工位比首批开工晚，容易因机位抢先报错丢失实耗。
// 边界：只等一座已经开工的工地，两边都必须没有过实摆回执。只有最终确认欠电才能增加试价。
func runningPowerPeer(active []siteLayoutCheck, completed []bool, checks map[int64]siteCheckStats, index, workers int) int {
	job := active[index]
	site := job.input
	s := checks[site.PlanetID]
	if job.reused || s.failures != 0 || s.lastSuccess > 0 || len(site.Mines) == 0 || len(site.Plan.Productions) == 0 ||
		site.Power == nil || site.Power.ExternalGridMW != 0 || !overCapacityLocalFleet(job.err) {
		return -1
	}
	var fleet *LocalFleetError
	// 仅调整回执先后，不据此推断可以缩小制造块。同向多货也可能共同超额。
	if !errors.As(job.err, &fleet) || fleet.RelayItem != 0 || len(fleet.TowerFlows) < 2 ||
		slices.ContainsFunc(fleet.TowerFlows, func(f LocalFleetFlow) bool { return !(f.Load > 0 && f.Load <= float64(fleet.Capacity-1)) }) {
		return -1
	}
	pick, started, margin := -1, 0, site.Power.PowerMW-site.Power.RequiredMW
	for i := range active {
		if active[i].reused {
			continue
		}
		started++
		if started <= workers || completed[i] || i <= index {
			continue
		}
		peer := active[i].input
		stats := checks[peer.PlanetID]
		p := peer.Power
		if len(peer.Mines) > 0 || len(peer.Plan.Productions) == 0 || stats.failures != 0 || stats.lastSuccess > 0 ||
			p == nil || p.ExternalGridMW != 0 || !(p.RequiredMW > 0 && p.PowerMW >= p.RequiredMW) {
			continue
		}
		if v := p.PowerMW - p.RequiredMW; v < margin {
			pick, margin = i, v
		}
	}
	return pick
}

type interruptedFactoryKey struct{}

// InterruptedFactoryQuote 标识物料报价时因同批补电中断、尚无实摆回执的自供电纯制造厂。
// 使用：首次重派即在原候选数内保留重复工序的直连机会，避免先完成的独立模板改变试排顺序。
// 边界：制造布局按实际工序和正流量核对直连资格，不沿用中断时的负荷或产能，不改变实运顺序。
func InterruptedFactoryQuote(ctx context.Context) bool {
	return ctx.Value(interruptedFactoryKey{}) != nil
}

type staggeredLayoutKey struct{}

// StaggeredLayout 职责：标识需要滚动派工且首退会中断其余工位的布局。
// 使用：制造工区延后发布跨占地提示。边界：能同时开工的整批不改变原有续查次序。
func StaggeredLayout(ctx context.Context) bool {
	_, ok := ctx.Value(staggeredLayoutKey{}).(struct{})
	return ok
}

// checkEarlyLayoutBatch 职责：首个真实失败立即停止派工；使用：初次并行工批。
// 边界：正式回执仍按输入顺序。只有实测欠电首退可取取消前的测值。机位首退仅可带回同伴的最终实测欠电。
func checkEarlyLayoutBatch(ctx context.Context, jobs []siteLayoutCheck, limit int, validate Validator, p Progress, progress func(Progress)) ([]siteLayoutCheck, bool, []siteFailure) {
	if limit > 1 && len(jobs) > limit {
		ctx = context.WithValue(ctx, staggeredLayoutKey{}, struct{}{})
	}
	if limit > 1 && len(jobs) > 1 {
		ctx = context.WithValue(ctx, concurrentLayoutKey{}, struct{}{})
	}
	batch, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	next := 0
	completed := make([]bool, len(jobs))
	measured := make([]*PowerLoadError, len(jobs))
	early, measuredFailure := false, false
	var checks map[int64]siteCheckStats
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	if review != nil &&
		!review.rebalancing && !review.allowFleet && len(jobs) > limit && limit > 1 && !BatchSourceSurvey(ctx) {
		checks, _ = ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	}
	waiting, powerIndex := -1, -1
	newFactoryWait, deferredAtWait := false, false
	fleetIndex, supplier := -1, -1
	standardDone := make([]bool, len(jobs))
	// 同一座工地可为几座混排工厂提供供电回执，只在实际发生等待时分配通知。
	var supplyReady map[int]chan struct{}
	if checks != nil && ctx.Value(jointSupplyKey{}) != nil {
		supplyReady = make(map[int]chan struct{})
	}
	// 仅首次滚动物料报价可能单独留下新混排厂。既有供电关联仍使用整批取消。
	var siteStops []context.CancelFunc
	if checks != nil && isMaterialQuote(ctx) && ctx.Value(pendingSupplyKey{}) == nil && supplyReady == nil {
		siteStops = make([]context.CancelFunc, len(jobs))
	}
	var sourceStop *SourcePlacementError
	work := func() {
		for {
			mu.Lock()
			if early || batch.Err() != nil || next == len(jobs) {
				mu.Unlock()
				return
			}
			index := next
			next++
			job := &jobs[index]
			id := job.input.PlanetID
			siteCtx := batch
			p.PlanetID = id
			if !job.reused {
				if siteStops != nil {
					siteCtx, siteStops[index] = context.WithCancel(batch)
				}
				publishLayoutTrace(progress, p, "site-start", false)
			} else {
				progress(p)
			}
			mu.Unlock()
			reported := 0
			if !job.reused {
				clock := search.ActiveTimer(ctx)
				workCtx := context.WithValue(siteCtx, placedMachinesKey{}, func(count int) {
					mu.Lock()
					defer mu.Unlock()
					if newFactoryWait {
						return
					}
					reported += count
					p.WorkDone += count
					p.PlanetID = id
					progress(p)
				})
				workCtx = context.WithValue(workCtx, earlyPowerObserverKey{}, func(load *PowerLoadError) {
					mu.Lock()
					defer mu.Unlock()
					power := job.input.Power
					if !newFactoryWait && batch.Err() == nil && power != nil && load.RequiredMW > power.PowerMW+power.ExternalGridMW+1e-6 &&
						(measured[index] == nil || load.RequiredMW < measured[index].RequiredMW) {
						measured[index] = load
					}
				})
				if s := checks[id]; s.powerStops > 0 && s.lastSuccess == 0 && s.failures == 0 && isMaterialQuote(ctx) &&
					len(job.input.Mines) == 0 && len(job.input.Plan.Productions) > 0 && job.input.Power != nil &&
					job.input.Power.ExternalGridMW == 0 && job.input.Power.PowerMW > 0 {
					workCtx = context.WithValue(workCtx, interruptedFactoryKey{}, struct{}{})
				}
				if checks != nil && checks[id].lastSuccess > 0 && checks[id].failures == 0 && len(job.input.Plan.Productions) > 0 {
					workCtx = context.WithValue(workCtx, factorySplitKey{}, func() {
						mu.Lock()
						defer mu.Unlock()
						standardDone[index] = true
						if supplier == index {
							cancel()
						}
					})
				}
				if supplyReady != nil && len(job.input.Mines) != 0 && checks[id].powerStops > 0 {
					workCtx = context.WithValue(workCtx, fleetMiningRetryKey{}, func(trial context.Context) {
						mu.Lock()
						var ready chan struct{}
						if !early && batch.Err() == nil {
							peer := retrySupplyPeer(jobs[:next], completed, measured, checks, index, limit)
							if peer >= 0 {
								ready = supplyReady[peer]
								if ready == nil {
									ready = make(chan struct{})
									supplyReady[peer] = ready
								}
								p.PlanetID = id
								publishLayoutTrace(progress, p, "mining-retry-await-supply", false)
							}
						}
						mu.Unlock()
						if ready != nil {
							select {
							case <-ready:
							case <-trial.Done():
							}
						}
					})
				}
				job.actual, job.err = validate(workCtx, job.input)
				if job.err == nil {
					job.err = verifyPorts(job.input, job.actual)
				}
				job.elapsed = clock()
			}
			mu.Lock()
			if siteStops != nil && siteStops[index] != nil {
				siteStops[index]()
				siteStops[index] = nil
			}
			// 新厂等待仅补取一份机位退件。首退前的成功和测值保留，此后到达的成功不能改变复用与中断历史。
			if !newFactoryWait && job.err == nil {
				completed[index] = true
				p.Completed++
				p.WorkDone += layoutWork(job.input) - reported
				p.PlanetID = id
				publishLayoutTrace(progress, p, "site-checked", job.reused)
			}
			if index == supplier && batch.Err() == nil {
				cancel()
			} else if index == waiting && batch.Err() == nil && fleetIndex >= 0 {
				if load := measuredEarlyLoad(job.err); load != nil && load.RequiredMW > job.input.Power.PowerMW+1e-6 {
					first := &jobs[fleetIndex]
					first.err = &fleetWithSupply{cause: first.err, supply: siteFailure{id, job.err}}
					p.PlanetID = id
					publishLayoutTrace(progress, p, "fleet-with-supply", false)
				}
				cancel()
			} else if index == waiting && batch.Err() == nil {
				// 已经停止发工。只有本轮真实机位超额可以先改货流，原厂实耗仅保留为补电报价提示。
				// 其它情况仍由刚才的实测欠电发起修复，任何新分工都须重新核验。
				useFleet := overCapacityLocalFleet(job.err)
				if newFactoryWait && useFleet {
					var fleet *LocalFleetError
					useFleet = errors.As(job.err, &fleet) && fleet.Capacity > 0 &&
						!errors.Is(job.err, context.Canceled) && !errors.Is(job.err, context.DeadlineExceeded)
				}
				if useFleet {
					completed[index], completed[powerIndex] = true, false
					measured[powerIndex] = measuredEarlyLoad(jobs[powerIndex].err)
					if newFactoryWait {
						// 改派未能交付时仍可按完整原合同复核供电，不能把首轮实耗当成永久下界。
						review.deferred.Store(true)
					}
					p.PlanetID = id
					publishLayoutTrace(progress, p, "fleet-before-power", false)
				}
				cancel()
			} else if job.err != nil && !early && batch.Err() == nil {
				completed[index] = true
				// 中止后的错误即使转换成内部超时，也不能作为新分工中的容量证据。
				early = true
				measuredFailure = !job.reused && measuredEarlyLoad(job.err) != nil
				if measuredFailure && checks != nil {
					waiting = runningFleetPeer(jobs[:next], completed, checks, index)
					if waiting < 0 && siteStops != nil {
						waiting = newFactoryFleetPeer(jobs[:next], completed, checks, index, limit)
						if waiting >= 0 {
							newFactoryWait, deferredAtWait = true, review.deferred.Load()
							for i, stop := range siteStops[:next] {
								if i != waiting && stop != nil {
									stop()
								}
							}
						}
					}
					powerIndex = index
				} else if checks != nil && ctx.Value(pendingSupplyKey{}) != nil {
					waiting = runningPowerPeer(jobs[:next], completed, checks, index, limit)
					fleetIndex = index
				} else if checks != nil && ctx.Value(jointSupplyKey{}) != nil {
					waiting = interruptedSupplyPeer(jobs[:next], completed, measured, checks, index, limit)
					fleetIndex = index
				} else if checks != nil && isMaterialQuote(ctx) {
					// 仅比较同一退件的身份。相同星球在不同轮次退矿，工地不能串批。
					errors.As(job.err, &sourceStop)
				}
				// 末批已有实物回执的上下游共塔厂，不因一端先退就截断另一端的普通装配。
				// 只等到正常候选完成；额外的带口试拆留给重签后的新货单。
				if waiting < 0 && checks != nil && !measuredFailure && !isMaterialQuote(ctx) && next == len(jobs) {
					supplier = fleetSupplyPeer(jobs[:next], completed, checks, index)
				}
				if supplier >= 0 && !standardDone[supplier] {
					p.PlanetID = jobs[supplier].input.PlanetID
					publishLayoutTrace(progress, p, "fleet-await-supplier", false)
				} else if waiting < 0 {
					cancel()
				} else if fleetIndex >= 0 {
					p.PlanetID = id
					publishLayoutTrace(progress, p, "fleet-await-supply", false)
				} else {
					p.PlanetID = id
					publishLayoutTrace(progress, p, "power-await-fleet", false)
				}
			}
			if ready := supplyReady[index]; ready != nil {
				close(ready)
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
	if newFactoryWait && completed[powerIndex] {
		// 等待期间的快排缺电也会登记完整重摆后备。未采纳机位退件时恢复首退当时的决定。
		review.deferred.Store(deferredAtWait)
	}
	// 两份终态回执都已取得时，先按实装缺口补电。补电会改写燃料和货单，
	// 先前共塔超额不能提前写进新分工的迁厂历史。原合同必须已纳入同档完整复查，
	// 新合同也要重新核对机位。取消、仅有测值或无法保留后备时仍归还原机位退件。
	if fleetIndex >= 0 && waiting >= 0 && ctx.Err() == nil && review.keepSupplyFallback != nil {
		if _, paired := jobs[fleetIndex].err.(*fleetWithSupply); paired && review.keepSupplyFallback() {
			completed[fleetIndex], completed[waiting] = false, true
			measured[fleetIndex] = nil
			measuredFailure, powerIndex = true, waiting
			review.pairedRecheck = &powerCheckOrder{supplySite: jobs[waiting].input.PlanetID, fleetSite: jobs[fleetIndex].input.PlanetID}
			p.PlanetID = jobs[waiting].input.PlanetID
			publishLayoutTrace(progress, p, "supply-before-fleet", false)
		}
	}
	out := make([]siteLayoutCheck, 0, next)
	var pending []siteFailure
	for i, job := range jobs[:next] {
		if checks != nil && ctx.Err() == nil && !job.reused {
			id := job.input.PlanetID
			stats := checks[id]
			stats.sourceStop = nil
			if !completed[i] {
				stats.sourceStop = sourceStop
			}
			if !completed[i] && measuredFailure && (powerIndex < 0 || completed[powerIndex]) {
				stats.powerStops++
			} else {
				stats.powerStops = 0
			}
			checks[id] = stats
		}
		if completed[i] {
			out = append(out, job)
			// 同一份矿区负荷不能仅因备用矿路在同伴退件前完成，就从下一轮联合试价中消失。
			if measuredFailure && powerIndex >= 0 && completed[powerIndex] && ctx.Err() == nil &&
				len(jobs[powerIndex].input.Plan.Productions) > 0 && miningLoadOption(job, checks[job.input.PlanetID], measured[i]) {
				pending = append(pending, siteFailure{job.input.PlanetID, measured[i]})
				p.PlanetID = job.input.PlanetID
				publishLayoutTrace(progress, p, "mining-power-option", false)
			}
		} else if measuredFailure && ctx.Err() == nil && measured[i] != nil {
			pending = append(pending, siteFailure{job.input.PlanetID, measured[i]})
		}
	}
	return out, early, pending
}
