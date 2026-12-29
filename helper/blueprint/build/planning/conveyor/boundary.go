package conveyor

// 文件职责：把直连入口和交付组同时投影到西侧接口区。
// 使用：确认物料归属及每个带头的切向之后，在生成任何外接实体之前调用。
// 边界：只分配地面整数行。容量不足或无法按序排列时由调用方进入分层规划。

import (
	"context"
	"math"
	"sort"
)

// BoundaryRequest 职责：代表一条实际入口或一个已核验毛流的出货组。
// 使用：同一物理口的每条到达线都参与计价。边界：不合并同物品的不同容量组。
type BoundaryRequest struct {
	// Output 职责：区分交付和进料。使用：反向带口保留法定隔离。边界：原料口为 false。
	Output bool
	// Heads 职责：保留每条接入线的实际格坐标及朝外切向。使用：投影和偏移估算。边界：顺序和内容不改写。
	Heads []Port
}

// boundaryApproach 职责：沿机排真实切向找最近可转入水平线的整格行。使用：选择同价地面接口。
// 边界：仅靠近的竖直腿需要留出带间距，另一轴由通道控制点决定，不假定两轴偏移相同。
func boundaryApproach(head Port, minimum float64) (float64, bool) {
	if minimum <= 0 || head.Z != 0 || math.Abs(head.DX) > 1e-6 || math.Abs(head.DY) < 1-1e-6 {
		return 0, false
	}
	row := math.Ceil(head.Y)
	if head.DY < 0 {
		row = math.Floor(head.Y)
	}
	return row, math.Abs(head.Y-row) >= minimum
}

// boundaryOffset 职责：比较候选行与沿真实切向直出的偏差。使用：联合排布。
// 边界：额外转向按一进一回估价，分数格按偏移插值。实际带段仍须通过最终净空校验。
func boundaryOffset(head Port, y float64) float64 {
	dy := y - head.Y
	cost := math.Abs(dy - head.DY)
	switch {
	case head.DX < -.999:
		cost += 2 * min(1, math.Abs(dy))
	case head.DY*dy < -1e-6:
		cost += 2
	case head.DX > .999 && math.Abs(dy) < 1:
		cost += 2 * (1 - math.Abs(dy))
	}
	return cost
}

// BoundaryRows 职责：为同侧供料和出货联合分配地面行。使用：顺序与原请求一一对应。
// 边界：pitch 是最小同向间隔，混合方向至少两格。minimum 是实际节点净距的格数，只用于同成本时的入口投影。无解返回 nil。
// 逻辑流：1. 按各组接头投影的中位数稳定排序 => 2. 逐口比较跳过和使用当前行的最优前缀 => 3. 按原身份回溯。
func BoundaryRows(ctx context.Context, requests []BoundaryRequest, bottom, top, pitch int, minimum float64) ([]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if top < bottom || pitch < 1 || len(requests) == 0 || len(requests) > (top-bottom)/pitch+1 {
		return nil, nil
	}
	// order 只调整求解顺序；返回时仍使用原下标，不能按物品或相同纬度重新归并。
	order := make([]int, len(requests))
	projected := make([]float64, len(requests))
	var goals []float64
	for i, request := range requests {
		if len(request.Heads) == 0 {
			return nil, nil
		}
		goals = goals[:0]
		for _, head := range request.Heads {
			goals = append(goals, head.Y+head.DY)
		}
		sort.Float64s(goals)
		order[i], projected[i] = i, goals[len(goals)/2]
	}
	sort.SliceStable(order, func(i, j int) bool { return projected[order[i]] < projected[order[j]] })
	gap := func(i int) int {
		if i > 0 && requests[order[i]].Output != requests[order[i-1]].Output {
			return max(2, pitch)
		}
		return pitch
	}
	width := top - bottom + 2
	take := make([]bool, len(order)*width)
	// slotCost 职责：按原走廊代价排序，等价时才比能直接接入的端口数。使用：动态规划每个前缀。边界：不因预先取整改变物料顺序。
	type slotCost struct {
		corridor float64
		approach int
	}
	prev, curr := make([]slotCost, width), make([]slotCost, width)
	for i, key := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		curr[0] = slotCost{corridor: math.Inf(1)}
		step := gap(i)
		goals = goals[:0]
		// 只估算西侧原料短带沿水平方向接入的机会，出货仍以原交付组和汇合点为准。
		if !requests[key].Output {
			for _, head := range requests[key].Heads {
				if row, ok := boundaryApproach(head, minimum); ok {
					goals = append(goals, row)
				}
			}
		}
		for j := 1; j < width; j++ {
			y := float64(bottom + j - 1)
			cost := prev[max(0, j-step)]
			for _, head := range requests[key].Heads {
				cost.corridor += boundaryOffset(head, y)
			}
			for _, row := range goals {
				if row == y {
					cost.approach++
				}
			}
			curr[j] = curr[j-1]
			if cost.corridor < curr[j].corridor || cost.corridor == curr[j].corridor && cost.approach > curr[j].approach {
				curr[j] = cost
				take[i*width+j] = true
			}
		}
		prev, curr = curr, prev
	}
	if math.IsInf(prev[width-1].corridor, 1) {
		return nil, nil
	}
	result := make([]int, len(order))
	for i, j := len(order)-1, width-1; i >= 0; {
		if !take[i*width+j] {
			j--
			continue
		}
		result[order[i]] = bottom + j - 1
		j -= gap(i)
		i--
	}
	return result, nil
}
