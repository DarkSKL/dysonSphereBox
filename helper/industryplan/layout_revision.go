package industryplan

// 文件职责：按工地实际变动安排分散制造的复核次序。使用：并行初排与分流修正。
// 边界：历史成功仅影响派工，未持有本次合同完整回执的工地必须在交付前重验。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/quant"
)

// parallelRepairMachines 沿用大型分工提前反馈的制造规模，供派工与实测负荷后备共用。
const parallelRepairMachines = 2048

// checkEstablishedFleet 职责：补电后给已经摆成过的混排厂保留原址矿路和制造模板的回退机会。
// 使用：分散制造末档补电，不因快图的一次超载就把已有工区迁到外星。
// 边界：只改机位回退顺序。新合同仍要实摆，功率、端口与完整分工后备不变。
func checkEstablishedFleet(validate Validator, verified map[int64]verifiedLayout) Validator {
	return func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
		if prior, ok := verified[site.PlanetID]; ok && site.CanRelocate && len(site.Mines) > 0 &&
			len(site.Plan.Productions) > 0 && len(prior.site.Mines) > 0 && len(prior.site.Plan.Productions) > 0 {
			ctx = context.WithValue(ctx, completeFleetReviewKey{}, struct{}{})
		}
		return validate(ctx, site)
	}
}

// measuredShortfallSites 职责：在换档时提取曾经实装欠电的星球。使用：分散制造首批选址。
// 边界：上一轮设备、燃料和缺口都不能替代本轮的实际核验。
func measuredShortfallSites(ctx context.Context) map[int64]bool {
	checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	sites := make(map[int64]bool)
	for id, check := range checks {
		if check.hadMeasuredShortfall {
			sites[id] = true
		}
	}
	return sites
}

// fleetRepairGroup 职责：为刚分流的首星挑选需要一起复核的机位工地。
// 使用：非末档且工位足够时，jobs[0] 是刚分流的首验星，返回首批及其余待验工地。
// 首次摆成的新厂若随即机位超额，先核对已验过、也有过机位缺口的同伴。新厂的冷生成与重建工时不可比。
// 边界：只比较实摆工时，退件及最近成功工时均须不超过首星退件的一半，避免相近工时的浮动反复改变次序。
// 未知、已复用及无机位退件的旧工地维持后验，首批退件和取消沿用普通并行工批的规则。
func fleetRepairGroup(jobs []siteLayoutCheck, checks map[int64]siteCheckStats) ([]siteLayoutCheck, []siteLayoutCheck) {
	lead := checks[jobs[0].input.PlanetID]
	if lead.fleetAfterRebuild && !lead.interruptedFleet {
		var peers []siteLayoutCheck
		rest := []siteLayoutCheck{jobs[0]}
		for _, job := range jobs[1:] {
			s := checks[job.input.PlanetID]
			if !job.reused && s.lastFleetFailure > 0 && s.lastSuccess > 0 && len(job.input.Plan.Productions) > 0 {
				peers = append(peers, job)
			} else {
				rest = append(rest, job)
			}
		}
		if len(peers) > 0 {
			return peers, rest
		}
	}
	limit := lead.lastFleetFailure / 2
	if limit <= 0 {
		return jobs[:1], jobs[1:]
	}
	first := []siteLayoutCheck{jobs[0]}
	var later []siteLayoutCheck
	for _, job := range jobs[1:] {
		stats := checks[job.input.PlanetID]
		if !job.reused && stats.lastFleetFailure > 0 && max(stats.lastFleetFailure, stats.lastSuccess) <= limit {
			first = append(first, job)
		} else {
			later = append(later, job)
		}
	}
	return first, later
}

// resumeFleetGroup 职责：补电后恢复上次被快退件打断的机位核验。
// 使用：单批能容纳全部工地时，首星、未决机位和其它普通工地仍可同时开工。
// 边界：只后移其它有实测欠电史的工地，未决机位通过后仍须重新核实这些工地的供电。
func resumeFleetGroup(jobs []siteLayoutCheck, checks map[int64]siteCheckStats) ([]siteLayoutCheck, []siteLayoutCheck) {
	if !slices.ContainsFunc(jobs, func(job siteLayoutCheck) bool {
		return !job.reused && checks[job.input.PlanetID].interruptedFleet
	}) {
		return jobs, nil
	}
	var first, later []siteLayoutCheck
	for i, job := range jobs {
		stats := checks[job.input.PlanetID]
		if i != 0 && !job.reused && !stats.interruptedFleet && stats.hadMeasuredShortfall {
			later = append(later, job)
		} else {
			first = append(first, job)
		}
	}
	return first, later
}

// deferExpandedFactories 在退件工厂首次重建时先验证剩余工序，再复核接收新工序的制造区。
// 使用：原本同批可以全部开工、首星从未摆成的工序改派。接收端的新电量只适用于本次分工。
// 边界：仅推迟曾实测欠电、已有成功回执且本轮扩产的工地。其余工地同批检查机位，避免先按另一处的退件改派工序。
// 欠电历史只用于排序，延后的工地仍须按新合同完整实摆。
func deferExpandedFactories(jobs []siteLayoutCheck, first int64, checks map[int64]siteCheckStats, verified map[int64]verifiedLayout) (now, later []siteLayoutCheck) {
	if len(jobs) < 2 || jobs[0].reused || jobs[0].input.PlanetID != first || !checks[first].unplacedFactory ||
		checks[first].lastSuccess > 0 || len(jobs[0].input.Plan.Productions) == 0 {
		return jobs, nil
	}
	for i, job := range jobs {
		site := job.input
		old, ok := verified[site.PlanetID]
		if i > 0 && ok && !job.reused && site.Power != nil && checks[site.PlanetID].hadMeasuredShortfall &&
			len(old.site.Plan.Productions) > 0 && site.Plan.MachineCount > old.site.Plan.MachineCount {
			later = append(later, job)
		} else {
			now = append(now, job)
		}
	}
	return now, later
}

// supplyBeforeRebuild 职责：机位首验通过后，先让已摆成过的制造区完成新供电合同的复核。
// 使用：副产物尚可换档且本批放得下全部工地时。首次重建的厂区可能先报机位不足，
// 提前取消同批的实装欠电会让旧供电报价下的分流决定后续补料。两组都保留原序和首错后备。
func supplyBeforeRebuild(jobs []siteLayoutCheck, checks map[int64]siteCheckStats) (current, rebuild []siteLayoutCheck) {
	var supplied, pending bool
	for _, job := range jobs {
		if job.reused || job.input.Power == nil || len(job.input.Plan.Productions) == 0 {
			continue
		}
		s := checks[job.input.PlanetID]
		supplied = supplied || s.lastSuccess > 0 && !s.unplacedFactory
		pending = pending || s.unplacedFactory && s.lastSuccess == 0
	}
	if !supplied || !pending {
		return jobs, nil
	}
	for _, job := range jobs {
		s := checks[job.input.PlanetID]
		if !job.reused && job.input.Power != nil && len(job.input.Plan.Productions) != 0 && s.unplacedFactory && s.lastSuccess == 0 {
			rebuild = append(rebuild, job)
		} else {
			current = append(current, job)
		}
	}
	return current, rebuild
}

// sameFactoryBlocks 识别设备和工序保持原位的工地。流量、航线和电力变化仍在第二批实摆。
func sameFactoryBlocks(before, after PlanetPlan) bool {
	if before.PlanetID != after.PlanetID || !slices.Equal(before.BlockIDs, after.BlockIDs) ||
		before.Plan.MachineCount != after.Plan.MachineCount || len(after.Plan.Productions) == 0 {
		return false
	}
	return slices.EqualFunc(before.Plan.Productions, after.Plan.Productions, func(a, b quant.Production) bool {
		return a.RecipeID == b.RecipeID && a.MachineID == b.MachineID && a.MachineCount == b.MachineCount &&
			a.ProliferatorMode == b.ProliferatorMode && a.IncreasePoints == b.IncreasePoints
	})
}

// supplyRecheck 先复核补电厂和未摆成的混排厂。同批中断的工地优先核对同种矿发运量最大的工地。
// 共塔退件工地已有上轮反馈，仍须按新合同完整实摆。矿种不重合或没有中断时保留原先的派工顺序。
func supplyRecheck(batch []siteLayoutCheck, checks map[int64]siteCheckStats, power, fleet int64) ([]siteLayoutCheck, []siteLayoutCheck) {
	if len(batch) < 3 || batch[0].input.PlanetID != power || batch[0].reused || power == fleet {
		return nil, batch
	}
	var sources []Mine
	for _, job := range batch {
		if job.input.PlanetID == fleet {
			sources = job.input.Mines
			break
		}
	}
	pick, highest := -1, 0.
	for i, job := range batch {
		s := job.input
		prev := checks[s.PlanetID]
		if i == 0 || s.PlanetID == fleet || job.reused || prev.failures != 0 || prev.lastSuccess != 0 || len(s.Mines) == 0 || len(s.Plan.Productions) == 0 {
			continue
		}
		shared := 0.
		if prev.powerStops > 0 {
			for _, m := range s.Mines {
				if m.RatePerMinute > 0 && slices.ContainsFunc(sources, func(x Mine) bool { return x.ItemID == m.ItemID && x.RatePerMinute > 0 }) {
					shared += m.RatePerMinute
				}
			}
		}
		if pick < 0 || shared > highest {
			pick, highest = i, shared
		}
	}
	if pick < 0 {
		return nil, batch
	}
	first := []siteLayoutCheck{batch[0], batch[pick]}
	return first, slices.Delete(batch[1:], pick-1, pick)
}

// mineRepairPair 为实测补电的采矿星挑选一处同时复核的混排厂，防止别处快速退件反复中断实摆。
// 机位超限后才补电时，先查已分过货、又改变了工序的混排厂。旧矿站补电时，若新厂可在一批放下，
// 先查其中自备电余量最紧的混排厂。只改变派工，不能凭预计余量增加机组或跳过后续工地。
func mineRepairPair(batch []siteLayoutCheck, workers int, first int64, checks map[int64]siteCheckStats, verified map[int64]verifiedLayout) ([]siteLayoutCheck, []siteLayoutCheck) {
	if workers < 2 || len(batch) < 2 || batch[0].reused || batch[0].input.PlanetID != first {
		return nil, batch
	}
	site, prior := &batch[0].input, checks[first]
	if len(site.Mines) == 0 || !prior.hadMeasuredShortfall || site.Power == nil || site.Power.ExternalGridMW != 0 {
		return nil, batch
	}
	pick := -1
	mixed := len(site.Plan.Productions) > 0
	if mixed && (prior.lastFleetFailure == 0 || prior.lastSuccess > 0) || !mixed && prior.lastSuccess == 0 {
		return nil, batch
	}
	fresh, pure := 0, false
	for i := 1; i < len(batch); i++ {
		job := &batch[i]
		s := &job.input
		p := s.Power
		if job.reused || p == nil || p.ExternalGridMW != 0 || len(s.Plan.Productions) == 0 {
			continue
		}
		history := checks[s.PlanetID]
		if mixed {
			if len(s.Mines) > 0 && history.lastSuccess > 0 && history.lastFleetFailure > 0 {
				if old, ok := verified[s.PlanetID]; ok && !sameFactoryBlocks(old.site, *s) {
					pick = i
					break
				}
			}
			continue
		}
		if history.lastSuccess > 0 || history.failures != 0 {
			continue
		}
		fresh++
		if fresh >= workers {
			return nil, batch
		}
		if len(s.Mines) == 0 {
			pure = true
		} else if pick < 0 || p.PowerMW-p.RequiredMW < batch[pick].input.Power.PowerMW-batch[pick].input.Power.RequiredMW {
			pick = i
		}
	}
	if pick < 0 || !mixed && !pure {
		return nil, batch
	}
	front := []siteLayoutCheck{batch[0], batch[pick]}
	rest := slices.Delete(batch[1:], pick-1, pick)
	if !mixed {
		// 纯矿补电时在空闲工位复核已变更的旧工地，减少下一轮中断新厂实摆的机会。
		pending := rest[:0]
		for _, job := range rest {
			if len(front) < workers && !job.reused && checks[job.input.PlanetID].lastSuccess > 0 {
				front = append(front, job)
			} else {
				pending = append(pending, job)
			}
		}
		clear(rest[len(pending):])
		rest = pending
	}
	return front, rest
}

// checkRevisedLayout 先收新工地、改派工序及原退件，避免每次改派都重摆全线已经放得下的大厂。
// 使用：普通多星初排，原合同完整后备另行保留。边界：只采信实际施工反馈，首批通过才验余下工地。
func checkRevisedLayout(ctx context.Context, jobs []siteLayoutCheck, workers int, policy assignment,
	verified map[int64]verifiedLayout, validate Validator, p Progress, progress func(Progress)) ([]siteLayoutCheck, bool, []siteFailure) {
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	short := review != nil && !review.allowFleet && !BatchSourceSurvey(ctx)
	// 等待提示只属于相邻的这次复核。即使本轮改派或首验提前返回，也不把旧提示传给后备分工。
	var supplySite, fleetSite, jointSite int64
	var interrupted *interruptedPowerGroup
	if review != nil && !review.allowFleet {
		review.interrupted = nil
		review.pairedRecheck = nil
		if review.powerCheck != nil {
			interrupted = review.powerCheck.interrupted
			jointSite = review.powerCheck.jointSite
			supplySite, fleetSite = review.powerCheck.supplySite, review.powerCheck.fleetSite
			review.powerCheck = nil
		}
	}
	if review != nil && review.allowFleet && !policy.verifyFleetFirst {
		checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
		if checks[policy.verifyFirst].hadMeasuredShortfall {
			validate = checkEstablishedFleet(validate, verified)
		}
	}
	// 只在换档后取一次，不在后续迁厂、分流时反复重摆旧负荷组。
	var loads, lead, front, priority, later []siteLayoutCheck
	var prior map[int64]bool
	if short && !policy.verifyFleetFirst && len(review.priorShortfalls) > 1 {
		prior = review.priorShortfalls
		for _, job := range jobs {
			if prior[job.input.PlanetID] && (!job.reused || measuredEarlyLoad(job.err) != nil) {
				loads = append(loads, job)
			} else {
				delete(prior, job.input.PlanetID)
			}
		}
		if len(loads) < 2 || len(loads) > workers {
			loads = nil
		}
	}
	remaining := jobs
	if review != nil && review.allowFleet && review.divertedSite != 0 && !policy.verifyFleetFirst && review.powerCheck == nil {
		// 矿口退件只覆盖了上轮的首验提示，未曾核验分流后的实塔。只取待复核工地，
		// 不改矿星修正后的其余顺序、搜索档位和完整反馈后备。
		for i, job := range jobs {
			if job.input.PlanetID == review.divertedSite && !job.reused {
				lead = jobs[i : i+1]
				remaining = slices.Concat(jobs[:i], jobs[i+1:])
				publishLayoutTrace(progress, Progress{Phase: p.Phase, PlanetID: review.divertedSite, Total: p.Total}, "fleet-after-survey", false)
				break
			}
		}
	}
	if review != nil && review.allowFleet && review.powerCheck != nil {
		front, remaining = powerRepairFrontier(jobs, workers, policy, review.powerCheck)
	}
	if short && review.rebalancing && len(loads) == 0 && len(jobs) > workers {
		// 原带口仍然超载时，无需再次启动全部工地。其余优先验收一批有实际
		// 改派或供电风险的工地，独立退件由同一份报价共同修复。
		if policy.verifyFleetFirst && jobs[0].input.PlanetID == policy.verifyFirst {
			lead, remaining = jobs[:1], jobs[1:]
		}
		checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
		front, remaining = revisionFrontier(remaining, workers, policy, verified, checks)
	}
	// 首批不足以覆盖所有工地时，先查未摆成的工地。旧矿站只有上次供电
	// 有实测、本次没有紧迫退件且不扩建设备时才能后移，仍按新合同实摆。
	// 首次物料报价按整批挑选后移的矿站。逐星预先拆走一部分，会让整批看不见
	// 其余矿区的积压，提前中断同轮制造和矿站的联合补电。实运及再平衡仍按各星风险筛选。
	deferMines := short && len(remaining) > workers && (review.rebalancing || !isMaterialQuote(ctx))
	checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	for _, job := range remaining {
		id := job.input.PlanetID
		if len(loads) != 0 && prior[id] {
			continue
		}
		if old, ok := verified[id]; ok && id != policy.verifyFirst && !job.reused &&
			(sameFactoryBlocks(old.site, job.input) || deferMines && provenMineWork(job, old, policy, checks[id])) {
			later = append(later, job)
		} else {
			priority = append(priority, job)
		}
	}
	clear(prior)
	// 初排补电会改写燃料合同。先验尚未通过的工地，避免每次补电都先摆一遍矿区。
	// 只改变当轮顺序，所有推迟的合同仍须在本轮通过前重新实摆。
	fleetFirst := policy.verifyFleetFirst
	if short && !review.rebalancing && len(loads) == 0 && len(priority) > workers {
		// 同星矿源预检可能覆盖机位首验标记，但预检没有复核制造区运输。
		// 只恢复派工先后，仍以修矿后的合同重新实摆。
		if first := policy.verifyFirst; first != 0 && priority[0].input.PlanetID == first {
			_, passed := verified[first]
			fleetFirst = fleetFirst || unresolvedMineFleet(priority[0], checks[first], passed)
			// 纯矿星分流后若又退矿，首星和承接同种矿的高负荷工地共用一批真实回执。
			// 同批退件按固定次序合并，避免首星先返回时取消同伴并漏掉下一档的补电复核。
			if !fleetFirst {
				lead, priority = mineFleetPowerGroup(priority, workers, policy, verified, checks)
			}
		}
		priority, later = deferProvenSources(priority, later, workers, policy.verifyFirst, verified, checks)
	}
	var checked []siteLayoutCheck
	var pending []siteFailure
	var early bool
	check := func(batch []siteLayoutCheck, collect bool) bool {
		var completed []siteLayoutCheck
		// 还可调整副产物配额时，过期分工不必等整批大厂。保留首个实装退件和在途测得的供电，
		// 余下任务在修复后重算，完整后备仍经原核验。工位足以一次收齐的小批继续合并反馈。
		if short && (len(batch) > workers || !collect && review.rebalancing && len(batch) > 2 && len(loads) == 0) {
			completed, early, pending = checkEarlyLayoutBatch(ctx, batch, workers, validate, p, progress)
		} else {
			completed = checkLayoutBatch(ctx, batch, workers, validate, p, progress)
		}
		checked = append(checked, completed...)
		for _, job := range completed {
			if job.err != nil {
				return false
			}
			p.Completed++
			p.WorkDone += layoutWork(job.input)
		}
		return ctx.Err() == nil
	}
	// 已知欠电组能在一轮工位内验完。收齐各自的实际缺口后再改全线燃料分配，
	// 避免一笔更早完成的机位退件把其余在途的供电复核全部取消。
	if len(loads) > 0 && !check(loads, true) {
		return checked, early || len(checked) < len(jobs), pending
	}
	if len(lead) != 0 && !check(lead, false) {
		return checked, early || len(checked) < len(jobs), pending
	}
	if len(front) != 0 {
		// 收齐补电星和上轮未决的制造工地。上轮已通过的工地或本次补位都不能替代未决回执。
		canGroup := short && review.rebalancing && !policy.verifyFleetFirst && len(front) <= workers
		var joined []siteLayoutCheck
		if canGroup {
			joined, front = interrupted.splitRecheck(front, policy)
		}
		if len(joined) != 0 {
			publishLayoutTrace(progress, p, "power-recheck-joined", false)
			if !check(joined, true) {
				return checked, early || len(checked) < len(jobs), pending
			}
		}
		start := len(checked)
		if len(front) != 0 && !check(front, false) {
			if canGroup && len(joined) == 0 && early && ctx.Err() == nil {
				review.interrupted = interruptedManufacturing(front, checked[start:])
				if review.interrupted != nil {
					publishLayoutTrace(progress, p, "power-recheck-interrupted", false)
				}
			}
			return checked, early || len(checked) < len(jobs), pending
		}
	}
	beforePriority := ctx
	// 仅该星再次超额时就可继续分流，无需用整个旧报价重验其它星。
	if fleetFirst && len(priority) > 0 && priority[0].input.PlanetID == policy.verifyFirst {
		if !check(priority[:1], false) {
			return checked, early || len(checked) < len(jobs), pending
		}
		first := priority[0]
		s := checks[policy.verifyFirst]
		if short && policy.verifyFleetFirst && !isMaterialQuote(ctx) && !review.rebalancing && !first.reused &&
			len(first.input.Mines) > 0 && len(first.input.Plan.Productions) > 0 && s.lastFleetFailure > 0 && s.failures >= 2 && s.lastSuccess == 0 {
			ctx = context.WithValue(ctx, pendingSupplyKey{}, struct{}{})
		}
		priority = priority[1:]
	}
	if fleetSite != 0 && short && !review.rebalancing && !policy.verifyFleetFirst && policy.verifyFirst == supplySite && len(priority) > workers && workers > 1 {
		var first []siteLayoutCheck
		first, priority = supplyRecheck(priority, checks, supplySite, fleetSite)
		if len(first) > 0 {
			publishLayoutTrace(progress, Progress{Phase: p.Phase, PlanetID: first[1].input.PlanetID, Total: p.Total}, "supply-joined", false)
			if !check(first, true) {
				return checked, early || len(checked) < len(jobs), pending
			}
		}
	}
	if short && !review.rebalancing && !isMaterialQuote(ctx) && !fleetFirst && !policy.verifyFleetFirst &&
		len(lead) == 0 && len(loads) == 0 && len(front) == 0 && supplySite == 0 {
		var first []siteLayoutCheck
		first, priority = mineRepairPair(priority, workers, policy.verifyFirst, checks, verified)
		if len(first) > 0 {
			publishLayoutTrace(progress, Progress{Phase: p.Phase, PlanetID: first[1].input.PlanetID, Total: p.Total}, "mine-supply-recheck", false)
			if !check(first, true) {
				return checked, early || len(checked) < len(jobs), pending
			}
		} else if jointSite != 0 && jointSite == policy.verifyFirst && review.keepSupplyFallback != nil &&
			workers > 1 && len(priority) > workers && priority[0].input.PlanetID == jointSite {
			ctx = context.WithValue(ctx, jointSupplyKey{}, struct{}{})
		}
	}
	if len(priority) != 0 && !check(priority, false) {
		return checked, early || len(checked) < len(jobs), pending
	}
	ctx = beforePriority
	if len(later) > 0 {
		check(later, false)
	}
	return checked, early || len(checked) < len(jobs), pending
}
