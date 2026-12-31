package industryplan

// 文件职责：用本单已验工地的规模和合同变化筛选撤站报价。
// 使用：整站合并、矿量分流和缩域重算共用。边界：只影响搜索选项，任何报价均不能替代实际施工。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// developmentScreen 职责：记录同一基准下已有的施工规模和实物回执。使用：合并前估价。边界：换基准后重新创建。
type developmentScreen struct {
	rows map[int64]PlanetPlan
	// peakWork 和 peakMachines 分别给出重建账的整星规模和迁入站的制造规模。
	peakWork, peakMachines int
	// distributed 只给工作量已超过两座峰值工区的订单做局部承接筛选。
	distributed bool
}

// newDevelopmentScreen 职责：从原工包读取已验峰值。使用：以常规初排厂区作为估价下限。边界：不对小单或可建台数设硬上限。
func newDevelopmentScreen(book Result) developmentScreen {
	s := developmentScreen{
		rows:     make(map[int64]PlanetPlan, len(book.Planets)),
		peakWork: dryFactoryTargetUnits, peakMachines: max(dryFactoryTargetUnits, peakFactoryUnits(book)),
	}
	total := 0
	for _, site := range book.Planets {
		s.rows[site.PlanetID] = site
		work := layoutWork(site)
		s.peakWork = max(s.peakWork, work)
		total += work
	}
	s.distributed = total > 2*s.peakWork
	return s
}

// localWork 职责：按撤站收益分配可重建的工区规模。使用：先排除能复用实物的工地，再比较待重建量。
// 边界：每撤一站允许重排一座峰值工区，另留一座共享枢纽。批次广度与局部合并的平方根搜索宽度一致。
func (s developmentScreen) localWork(work, removed int) bool {
	width := int(math.Ceil(math.Sqrt(float64(len(s.rows)))))
	return work <= (1+min(removed, width))*s.peakWork
}

// hostFits 职责：识别新增合同同时挤占已吃紧矿场、工厂的候选。使用：单笔和多笔合并均看合并后的总量。
// 边界：只筛分散大单的局部报价，未新增制造的纯矿星仍可扩采。缺少实测时不推断缺矿。
func (s developmentScreen) hostFits(ctx context.Context, host PlanetPlan, pool sourceConsolidationPool) bool {
	if !s.distributed || host.Plan.MachineCount == 0 {
		return true
	}
	if host.Plan.MachineCount > s.peakMachines {
		return false
	}
	checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	id := host.PlanetID
	if checks[id].failures == 0 || len(host.Mines) == 0 {
		return true
	}
	need := make(map[int]float64)
	for _, m := range host.Mines {
		if m.Kind == "solid" {
			need[m.ItemID] += m.RatePerMinute
		}
	}
	for item, rate := range need {
		connected := pool.connected[id][item]
		if connected > 0 && rate > connected+quant.FlowTolerance(connected, rate) {
			return false
		}
	}
	return true
}

// developmentPrefixes 职责：合并不同选域策略生成的相同撤站集合。使用：只登记同一已验基准上的普通分工。边界：热提示、换工艺、局部迁移独立。
type developmentPrefixes [][]int64

// first 职责：识别本基准的重复撤站组合。使用：按集合比较，不改变原先的尝试顺序。边界：接受新工包即清空。
func (seen *developmentPrefixes) first(ids []int64) bool {
	key := slices.Clone(ids)
	slices.Sort(key)
	for _, prior := range *seen {
		if slices.Equal(prior, key) {
			return false
		}
	}
	*seen = append(*seen, key)
	return true
}
