package industryplan

import (
	"maps"
	"math"
)

// LocalFleetError 记录当前工地按实际塔位核算的无人机需求和机位。规划器用同一物料改派工序或货源，再次实摆。
// 机位预算超限只描述这份施工合同，不能用于推断全存档缺矿。
type LocalFleetError struct {
	ItemID   int
	Required int
	Capacity int
	Err      error
}

// Error 保留包含物料、机位与施工位置的原始诊断。
func (e *LocalFleetError) Error() string { return e.Err.Error() }

// Unwrap 允许施工与界面分别识别底层失败原因。
func (e *LocalFleetError) Unwrap() error { return e.Err }

// fixedBlockMoves 以本轮实际分工锁定现有工序，保留同批反馈刚改派的工序。每个待试候选拥有独立的映射。
func (policy assignment) fixedBlockMoves(previous Result) map[string]int64 {
	moves := maps.Clone(policy.moves)
	if moves == nil {
		moves = map[string]int64{}
	}
	for _, site := range previous.Planets {
		for _, block := range site.BlockIDs {
			id := site.PlanetID
			if dest := policy.moves[block]; policy.changed[block] && dest != 0 {
				id = dest
			}
			moves[block] = id
		}
	}
	return moves
}

// divertMineExports 给本候选中机位超额的矿区减去一部分外销量。先留足原分工在本星使用的矿，再让其余货源承担差额。
// 按机位比例得到的是下一次试摆的分配量，存档矿量和获选合同的采集回执保持各自的口径。
func (e *LocalFleetError) divertMineExports(policy assignment, site PlanetPlan) (assignment, bool) {
	if e.ItemID <= 0 || e.Capacity <= 0 || e.Required <= e.Capacity {
		return policy, false
	}
	var extracted, outgoing float64
	smallestRoute := math.Inf(1)
	for _, mine := range site.Mines {
		if mine.ItemID == e.ItemID {
			extracted += mine.RatePerMinute
		}
	}
	for _, port := range site.Ports {
		if port.Kind == "export" && port.ItemID == e.ItemID && port.RatePerMinute > 0 {
			outgoing += port.RatePerMinute
			smallestRoute = min(smallestRoute, port.RatePerMinute)
		}
	}
	transfer := min(extracted, outgoing)
	if !finite(transfer) || !significant(transfer) {
		return policy, false
	}
	relief := transfer * float64(e.Required-e.Capacity) / float64(e.Required)
	capacity := extracted - min(transfer, max(smallestRoute, relief))
	key := resourceSite{site.PlanetID, e.ItemID}
	if old, found := policy.sourceLimits[key]; found && capacity >= old {
		return policy, false
	}
	policy.sourceLimits = maps.Clone(policy.sourceLimits)
	if policy.sourceLimits == nil {
		policy.sourceLimits = map[resourceSite]float64{}
	}
	policy.sourceLimits[key] = capacity
	return policy, true
}
