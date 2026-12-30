package build

// 文件职责：识别小型制造组中单台炉子既满载、又必须为多台接收机分流的情形。
// 使用：在机对机分配之前复核规范需求。边界：另一台炉子有充足余量才允许均分，输入和输出由同一单机份额一起重建。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// mallSplitSaturatedSource 职责：判断两台独立供给的炉子是否应改为共同承担大支路。
// 使用：分给单台接收机的轻支路保持独立取货口，其余负荷允许两个供给端汇流。边界：两台设备分担后要保留目标余量，不能打散原本可一对一连接的支路。
func mallSplitSaturatedSource(owner int, productions []productionLine, nodeOwner map[string]int, graph *quant.FlowGraph, unit, total materialRate) bool {
	if exact.Cmp(total, unit) <= 0 || exact.Cmp(total, directReserveCapacity(exact.Add(unit, unit))) > 0 {
		return false
	}
	large, single := false, false
	for _, edge := range graph.Edges {
		if id, ok := nodeOwner[edge.SourceNodeID]; !ok || id != owner {
			continue
		}
		id, ok := nodeOwner[edge.TargetNodeID]
		if !ok || id < 0 || id >= len(productions) || edge.FlowKind != "internal" {
			return false
		}
		n := productions[id].MachineCount
		amount := edgeAmount(edge)
		switch {
		case !large && n > 2 && exact.Equal(amount, unit):
			large = true
		case !single && n == 1 && exact.IsPositive(amount) && exact.Equal(exact.Add(amount, unit), total):
			single = true
		default:
			return false
		}
	}
	return large && single
}
