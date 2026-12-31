package industryplan

// 文件职责：给分散制造的换档修复选择首批复核工地。使用：已有完整后备的并行试排。
// 边界：只分组，不生成回执。未取得当前合同实物证据的工地均须在交付前完成原核验。

import "slices"

// unresolvedMineFleet 职责：识别仅有一次整星实摆退件且实测机位超额的采矿制造工地。
// 使用：非末档初排时决定是否单独复核首星。边界：成功过、退件顺序不明或已有本次回执时维持原派工。
func unresolvedMineFleet(job siteLayoutCheck, stats siteCheckStats, passed bool) bool {
	return !job.reused && !passed && stats.lastSuccess == 0 && stats.failures == 1 && stats.lastFleetFailure > 0 &&
		len(job.input.Mines) > 0 && len(job.input.Plan.Productions) > 0
}

// provenMineWork 职责：识别矿种和设备未扩大的实测工地，供大批量试排后移。
// 边界：仅用于同一任务的派工，运量、矿路、航程、启停及燃料都由本次施工重验。
func provenMineWork(job siteLayoutCheck, old verifiedLayout, policy assignment, stats siteCheckStats) bool {
	before, after := old.site, job.input
	if job.reused || before.PlanetID != after.PlanetID || len(before.Mines) == 0 ||
		len(before.Plan.Productions) > 0 || len(after.Plan.Productions) > 0 ||
		before.Photons != nil || after.Photons != nil || old.actual.Power == nil || after.Power == nil ||
		!(old.actual.Power.RequiredMW > 0) || !(after.Power.PowerMW+after.Power.ExternalGridMW >= max(after.Power.RequiredMW, after.DirectChargeMW)) ||
		revisionSiteRisk(job, policy, old, true, stats) != revisionLater {
		return false
	}
	return slices.EqualFunc(before.Mines, after.Mines, func(a, b Mine) bool {
		return a.ItemID == b.ItemID && a.Kind == b.Kind && a.Source == b.Source && a.FacilityID == b.FacilityID &&
			a.SpeedMultiplier == b.SpeedMultiplier && a.FacilityMultiplier == b.FacilityMultiplier && a.Count >= b.Count
	})
}

// deferProvenSources 职责：初排有多批纯采集工地已通过旧合同验收时，优先发现新工地的缺口。
// 使用：尚能恢复原分工的并行初排。边界：沿用各组内顺序，首验、历史退件及现成回执不推迟。
// 新工地不足以占满工位时不拆批，避免把并行的制造和采集复核改为串行。
func deferProvenSources(jobs, later []siteLayoutCheck, workers int, first int64, verified map[int64]verifiedLayout, checks map[int64]siteCheckStats) ([]siteLayoutCheck, []siteLayoutCheck) {
	if workers < 2 || len(verified) < workers*2 || len(jobs) < workers*3 {
		return jobs, later
	}
	var waiting []int
	unchecked := 0
	for index := range jobs {
		job := &jobs[index]
		if job.reused {
			continue
		}
		id := job.input.PlanetID
		old, ok := verified[id]
		if !ok {
			unchecked++
			continue
		}
		if id != first && checks[id].failures == 0 && len(old.site.Plan.Productions) == 0 &&
			len(job.input.Plan.Productions) == 0 && len(job.input.Mines) > 0 {
			waiting = append(waiting, index)
		}
	}
	// 单批矿站可以与制造穿插完成。只有形成至少两批积压才值得另拆队列，避免扰动供电反馈顺序。
	if unchecked < workers || len(waiting) < workers*2 {
		return jobs, later
	}
	front := make([]siteLayoutCheck, 0, len(jobs)-len(waiting))
	back := make([]siteLayoutCheck, 0, len(waiting)+len(later))
	start := 0
	for _, index := range waiting {
		front = append(front, jobs[start:index]...)
		back = append(back, jobs[index])
		start = index + 1
	}
	return append(front, jobs[start:]...), append(back, later...)
}

// revisionRisk 职责：区分当前合同的首验依据。使用：仅在工位不足时决定入组次序。边界：同级沿用既有退件排序。
type revisionRisk uint8

// 首验依据从弱到强排列，历史记录不能冒充当前合同的退件。
const (
	revisionLater    revisionRisk = iota // 没有新的风险信号，留给后续核验。
	revisionFactory                      // 已验工地新增制造或既有工序发生变化。
	revisionRejected                     // 同星同类退件尚未通过，或改派工序后风险再次出现。
	revisionIncoming                     // 本轮收到明确改派的制造块。
	revisionLoad                         // 原实耗和新航程已经超出本次供电报价。
	revisionPending                      // 上轮机位核验被打断或刚收到同厂区的机位退件。
	revisionFirst                        // 分工层指定上轮首错。
	revisionKnown                        // 调用方已严格匹配本次合同的失败回执。
)

// revisionFrontier 职责：挑出一轮工位能收齐的风险工地。使用：首批未退件时继续检查 rest。
// 边界：保持两组内的原顺序和全部合同，不写入 jobs、统计或历史图纸；没有可缩小的范围时不分批。
// 逻辑流：1. 识别逐星信号 => 2. 依据信号强度分配工位 => 3. 按原输入顺序分别收集两组。
func revisionFrontier(jobs []siteLayoutCheck, workers int, policy assignment, verified map[int64]verifiedLayout, checks map[int64]siteCheckStats) (front, rest []siteLayoutCheck) {
	if workers <= 1 || len(jobs) <= workers || policy.completeFeedback || policy.completeMeasuredPower || policy.retainedWorksites {
		return nil, jobs
	}
	risks := make([]revisionRisk, len(jobs))
	var counts [revisionKnown + 1]int
	var active int
	for i, job := range jobs {
		id := job.input.PlanetID
		old, passed := verified[id]
		risk := revisionSiteRisk(job, policy, old, passed, checks[id])
		risks[i] = risk
		counts[risk]++
		if !job.reused {
			active++
		}
	}
	if counts[revisionKnown] == 0 && (active <= workers || counts[revisionLater] == len(jobs)) {
		return nil, jobs
	}
	// 已有本档退件时先收齐现成证据，不为过期分工再开新工地。
	minimum := revisionFactory
	if counts[revisionKnown] > 0 {
		minimum = revisionKnown
	}
	remaining := workers
	for risk := revisionKnown; risk >= minimum; risk-- {
		counts[risk] = min(counts[risk], remaining)
		remaining -= counts[risk]
	}
	size := workers - remaining
	front = make([]siteLayoutCheck, 0, size)
	rest = make([]siteLayoutCheck, 0, len(jobs)-size)
	for i, risk := range risks {
		if risk >= minimum && counts[risk] > 0 {
			front = append(front, jobs[i])
			counts[risk]--
		} else {
			rest = append(rest, jobs[i])
		}
	}
	return front, rest
}

// revisionSiteRisk 职责：将改派合同与最近成功工地、实测退件比对。使用：仅选择首批。
// 边界：旧图只提供比较基准，新增工序、同工序重报价和已核验成功的合同分别处理。
func revisionSiteRisk(job siteLayoutCheck, policy assignment, old verifiedLayout, passed bool, stats siteCheckStats) revisionRisk {
	site := job.input
	if job.reused {
		if job.err != nil {
			return revisionKnown
		}
		return revisionLater
	}
	if site.PlanetID != 0 && site.PlanetID == policy.verifyFirst {
		return revisionFirst
	}
	if stats.interruptedFleet {
		return revisionPending
	}
	for _, previous := range stats.deferredFleet {
		if previous != nil && previous.err != nil && sameFactoryBlocks(previous.input, site) {
			return revisionPending
		}
	}
	if hint := stats.fleetBlock; hint != nil {
		for _, block := range hint.blocks {
			if block != "" && slices.Contains(site.BlockIDs, block) {
				return revisionPending
			}
		}
	}
	// 航程和额定制造功率的差额只用于安排实测顺序，新塔位与实际充电量仍由施工计算。
	if before, after := old.actual.Power, site.Power; passed && before != nil && after != nil && before.RequiredMW > 0 {
		load := before.RequiredMW + (site.OutboundVesselMW - old.site.OutboundVesselMW) + (site.Plan.PowerMW - old.site.Plan.PowerMW)
		supply := after.PowerMW + after.ExternalGridMW
		if finite(load) && supply > 0 && load > supply+1e-6 {
			return revisionLoad
		}
	}
	manufacturing := len(site.Plan.Productions) > 0
	changed := passed && manufacturing && !sameFactoryBlocks(old.site, site)
	if manufacturing && (!passed || changed) {
		for _, block := range site.BlockIDs {
			if block != "" && policy.changed[block] && policy.moves[block] == site.PlanetID && !slices.Contains(old.site.BlockIDs, block) {
				return revisionIncoming
			}
		}
	}
	if !passed && (stats.failures > 0 || stats.hadMeasuredShortfall || stats.lastFleetFailure > 0) ||
		changed && (stats.lastFleetFailure > 0 || stats.hadMeasuredShortfall) {
		return revisionRejected
	}
	if changed {
		return revisionFactory
	}
	return revisionLater
}
