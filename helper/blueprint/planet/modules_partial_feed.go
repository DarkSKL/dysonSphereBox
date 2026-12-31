package planet

// 文件职责：识别并列制造仍需外星补料的双行候选。使用：决定直连试摆顺序。
// 边界：只读取工序和本星供需合同，不改变物流分配或实际运力验收。

import (
	"math"

	"DysonSphereBox/helper/quant"
)

// incompleteParallelFeed 判断多条同规格单产工序合供后，唯一的多料下游是否仍要进口。
// 单独直连其中一条无法省掉下游收料口。报价阶段从计划带口核对进口，不依赖实装船单或模板缓存。
func incompleteParallelFeed(rows []quant.Production, group []int, limits map[int]*localCargoLimit) bool {
	if len(group) != 2 || group[0] == group[1] || len(limits) == 0 {
		return false
	}
	for _, index := range group {
		if index < 0 || index >= len(rows) {
			return false
		}
	}
	for side, index := range group {
		source, consumer := rows[index], group[1-side]
		if len(source.Outputs) != 1 || len(rows[consumer].Inputs) < 2 {
			continue
		}
		out := source.Outputs[0]
		v := limits[out.ItemID]
		if v == nil || v.manual || !(out.RatePerMinute > 0 && v.incoming > 0 && v.made > 0 && v.used > 0) ||
			v.mined > 0 || v.fuel > 0 || math.IsInf(v.incoming, 0) || v.made+quant.FlowTolerance(v.made, v.used) >= v.used {
			continue
		}
		var given, needed float64
		count, other, mixed := 0, false, false
		for i, row := range rows {
			for _, input := range row.Inputs {
				if input.ItemID == out.ItemID && input.RatePerMinute > 0 {
					mixed = mixed || i != consumer
					needed += input.RatePerMinute
				} else if i == consumer && input.ItemID != out.ItemID && input.RatePerMinute > 0 {
					other = true
				}
			}
			for _, output := range row.Outputs {
				if output.ItemID == out.ItemID && output.RatePerMinute > 0 {
					mixed = mixed || len(row.Outputs) != 1 || !quant.SameProductionSpec(source, row)
					given += output.RatePerMinute
					count++
				}
			}
		}
		if mixed || !other || count < 2 || math.IsInf(given, 0) || math.IsInf(needed, 0) ||
			math.Abs(given-v.made) > quant.FlowTolerance(given, v.made) ||
			math.Abs(needed-v.used) > quant.FlowTolerance(needed, v.used) {
			continue
		}
		// 浮点尾差不是补货需求，外部货量也必须足以覆盖本地缺口。
		if given+quant.FlowTolerance(given, needed) < needed &&
			given+v.incoming+quant.FlowTolerance(given+v.incoming, needed) >= needed {
			return true
		}
	}
	return false
}
