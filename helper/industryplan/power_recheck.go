package industryplan

// 文件职责：给副产原址补电后的工地安排复核顺序。使用：仅传给紧接上次实测的修复候选。
// 边界：不改电厂、燃料、交付和验收规则，旧实耗只用于分配工位。

import (
	"cmp"
	"errors"
	"slices"
)

// powerCheckOrder 保存上轮实装退件和同厂区余量收紧的工地。首批必须放得下所有退件，否则沿用原序。
type powerCheckOrder struct {
	jointSite             int64                  // 多个工地联合补电后的首次短批，限本轮原首验星。
	supplySite, fleetSite int64                  // 共塔机位先退后采纳在途实耗，仅下一批优先验补电星，原机位星仍要重查。
	interrupted           *interruptedPowerGroup // 非末档只核对中止分工，末档仍用下方完整实测排序。
	rejected              []int64                // 按原核验顺序排列，第一项是本轮首验星。
	atRisk                []int64                // 按重报价后的估计剩余功率从少到多排列。
}

// repairedPowerOrder 职责：只在上轮每颗星均有成功或实装欠电回执时比较合同。
// 使用：末档原地补电已闭合燃料后。边界：取消、迁厂、混合退件、未补足原缺口的候选沿用原派工。
func repairedPowerOrder(previous, next Result, policy assignment, first int64, cause error) *powerCheckOrder {
	if measuredEarlyLoad(cause) == nil || !sameFactoryPowerRepair(policy, previous, cause) ||
		len(previous.Planets) != len(next.Planets) || !sameEarlyPowerWorksites(previous, next, nil) {
		return nil
	}
	failures := []siteFailure{{first, cause}}
	var batch *siteFeedbackBatch
	if errors.As(cause, &batch) {
		failures = append(failures, batch.others...)
	}
	if len(previous.Actuals)+len(failures) != len(previous.Planets) {
		return nil
	}
	order := &powerCheckOrder{}
	for _, failure := range failures {
		load := measuredEarlyLoad(failure.err)
		_, passed := previous.Actuals[failure.planetID]
		if load == nil || passed || slices.Contains(order.rejected, failure.planetID) ||
			!increasedMeasuredSupply(previous, next, failure.planetID, load.RequiredMW) {
			return nil
		}
		order.rejected = append(order.rejected, failure.planetID)
	}
	margins := make(map[int64]float64)
	for _, site := range previous.Planets {
		id := site.PlanetID
		power := previous.Actuals[id].Power
		if power == nil || site.Power == nil || len(site.Plan.Productions) == 0 {
			continue
		}
		index := slices.IndexFunc(next.Planets, func(p PlanetPlan) bool { return p.PlanetID == id })
		if index < 0 {
			return nil
		}
		if margin, risk := revisedPowerMargin(site, next.Planets[index], power); risk {
			margins[id] = margin
			order.atRisk = append(order.atRisk, id)
		}
	}
	if len(order.atRisk) == 0 {
		return nil
	}
	slices.SortStableFunc(order.atRisk, func(a, b int64) int { return cmp.Compare(margins[a], margins[b]) })
	return order
}

// revisedPowerMargin 职责：用已验厂区实耗比较新供电的余量。使用：仅用于同机台、同工序的派工。
// 边界：报价变化与派船、制造变化取较大项，避免重复计算；外电计入可用功率，不把预测记成欠电。
func revisedPowerMargin(before, after PlanetPlan, actual *PowerPlan) (float64, bool) {
	if actual == nil || before.Power == nil || after.Power == nil || !sameFactoryBlocks(before, after) {
		return 0, false
	}
	spare := actual.PowerMW + actual.ExternalGridMW - actual.RequiredMW
	supply := after.Power.PowerMW + after.Power.ExternalGridMW
	quote := after.Power.RequiredMW - before.Power.RequiredMW
	load := (after.OutboundVesselMW - before.OutboundVesselMW) + (after.Plan.PowerMW - before.Plan.PowerMW)
	margin := supply - (actual.RequiredMW + max(quote, load))
	if !finite(spare) || spare < -1e-6 || actual.RequiredMW <= 0 || supply <= 0 || !finite(margin) ||
		before.Power.RequiredMW <= 0 || after.Power.RequiredMW <= 0 {
		return 0, false
	}
	// 原先低估的负荷足以吃完新余量时，即使派船略有减少，改变塔位后也值得先核验。
	return margin, margin < spare-1e-6 || margin <= actual.RequiredMW-before.Power.RequiredMW
}

// powerRepairFrontier 职责：原首错和其余欠电星一起复核，空位留给余量最紧的厂区。
// 使用：末档并行试排。边界：已有精确退件、首验改变或工位不足时保持原序；每份合同只进入一组。
func powerRepairFrontier(jobs []siteLayoutCheck, workers int, policy assignment, order *powerCheckOrder) (front, remaining []siteLayoutCheck) {
	if order == nil || len(order.rejected) == 0 || len(order.rejected) >= workers || policy.verifyFirst != order.rejected[0] ||
		policy.verifyFleetFirst || policy.completeMeasuredPower || policy.completeFeedback || policy.retainedWorksites {
		return nil, jobs
	}
	active := make(map[int64]bool, len(jobs))
	for _, job := range jobs {
		if job.err != nil {
			return nil, jobs
		}
		if !job.reused {
			active[job.input.PlanetID] = true
		}
	}
	if len(active) <= workers {
		return nil, jobs
	}
	selected := make(map[int64]bool, workers)
	for _, id := range order.rejected {
		if !active[id] {
			return nil, jobs
		}
		selected[id] = true
	}
	for _, id := range order.atRisk {
		if active[id] {
			selected[id] = true
			if len(selected) == workers {
				break
			}
		}
	}
	if len(selected) <= len(order.rejected) {
		return nil, jobs
	}
	for _, job := range jobs {
		if selected[job.input.PlanetID] {
			front = append(front, job)
		} else {
			remaining = append(remaining, job)
		}
	}
	return front, remaining
}
