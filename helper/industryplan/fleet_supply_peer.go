package industryplan

// 文件职责：同批共塔机位超限时，保留相关供货工地的常规装配进度。
// 使用：实运复核的末批，工位均已派出。边界：只影响取消时机，不能凭物料匹配推算机位或通过验收。

import (
	"context"
	"errors"
)

type factorySplitKey struct{}

type fleetMiningRetryKey struct{}

// BeforeMiningRetry 职责：整星扩采实摆后因无人机位不足准备缩减扩采时，先核对在途同伴。
// 使用：联合补电工批中止过的混合工地。边界：同伴成功时继续完整搜索，不能凭中间测值减少矿机或跳过施工。
func BeforeMiningRetry(ctx context.Context, failure error) {
	if wait, _ := ctx.Value(fleetMiningRetryKey{}).(func(context.Context)); wait != nil && overCapacityLocalFleet(failure) {
		wait(ctx)
	}
}

// BeforeFactorySplit 由工地在普通候选均已实摆、即将按实测带口额外试拆时通知本批。
// 其它工地已触发改派时，不在过期货单上继续追加试拆。没有首退的工批仍完整搜索。
func BeforeFactorySplit(ctx context.Context) {
	if signal, _ := ctx.Value(factorySplitKey{}).(func()); signal != nil {
		signal()
	}
}

// fleetSupplyPeer 从仍在途的后序制造工地中找到能提供最多实接原料的一处。
// 使用制造净余量，不含采集、进口或理论全速。仅待已有整星通过回执且没有退件的两端。
// 同分保持派工顺序，机位原退件不被覆盖，新分工必须重新实摆。
func fleetSupplyPeer(active []siteLayoutCheck, completed []bool, checks map[int64]siteCheckStats, index int) int {
	job := active[index]
	prior := checks[job.input.PlanetID]
	var fleet *LocalFleetError
	if job.reused || prior.lastSuccess == 0 || prior.failures != 0 || len(job.input.Plan.Productions) == 0 || len(job.input.Mines) == 0 ||
		!overCapacityLocalFleet(job.err) || !errors.As(job.err, &fleet) || len(fleet.TowerFlows) < 2 {
		return -1
	}
	best, weight := -1, 0.
	for i := index + 1; i < len(active); i++ {
		site := active[i].input
		stats := checks[site.PlanetID]
		if completed[i] || active[i].reused || stats.lastSuccess == 0 || stats.failures != 0 || len(site.Plan.Productions) == 0 {
			continue
		}
		supply := manufacturingBalance(site)
		var rate float64
		for _, flow := range fleet.TowerFlows {
			if flow.Rate < 0 && supply[flow.ItemID] > 0 {
				quantity := min(-flow.Rate, supply[flow.ItemID])
				rate += quantity
				supply[flow.ItemID] -= quantity
			}
		}
		if rate > weight {
			best, weight = i, rate
		}
	}
	return best
}
