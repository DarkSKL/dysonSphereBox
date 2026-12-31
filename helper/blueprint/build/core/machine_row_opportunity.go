package build

// 文件职责：在已获选的制造工地上比较实际料带分组和单排几何上限。
// 使用：只筛选有重排价值的备选工地。边界：这里不承诺可落位，获选前仍须完整装配和逐项验收。

import (
	"DysonSphereBox/helper/quant"
)

// CanRaiseLabStack 判断增加研究站层数是否有机会减少底座。使用：筛选已完成常规布局的工地。
// 边界：常规布局以默认层数和存档上限中较低者为准。实际可叠层数仍取决于物料与分拣器。
func CanRaiseLabStack(p quant.Production, setting Setting) bool {
	return p.MachineType == 6 && min(p.MachineCount, setting.MaxLays) > DefaultLabLayers
}

// CompactRowOpportunity 对比原先先按带速分组再切行与一次联合分组的行数。
// 使用普通物流塔的首选跨度，局部纬带、直连组合和供电可能改变结果，最终仍比较实物。
// 堆叠可以独立减少分拣器与底座，不能只用行数判断。
func CompactRowOpportunity(plan quant.Result, setting Setting) bool {
	s, err := normalizeSetting(setting)
	if err != nil {
		return false
	}
	data, err := quant.LoadDataset(plan.Dataset)
	if err != nil {
		return false
	}
	span := stationRowPlans()[0].spec.MaxSpan
	if s.EnableIntermediateBuffer {
		span = bufferedStationSpan
	}
	before, after := 0, 0
	for _, p := range plan.Productions {
		if CanRaiseLabStack(p, s) {
			return true
		}
		idx, ok := data.RecipeByID[p.RecipeID]
		if !ok {
			return false
		}
		r, speed := data.Recipes[idx], data.ByID[p.MachineID].Speed
		ordinary, err := lineCounts(p, r, s, speed)
		if err != nil {
			return false
		}
		rows, err := singleRowCounts(p, r, s, ordinary, span)
		if err != nil {
			return false
		}
		columns, err := singleRowColumns(p, s, span)
		if err != nil {
			return false
		}
		joint, err := lineCountsWithStrategy(p, r, s, speed, false, columns)
		if err != nil {
			return false
		}
		before += len(rows)
		after += len(joint)
	}
	// 工地整体验证包含矿区、制造、物流、电网与分图。预计每二十行能少一行，再投入一次全星重建。
	return before > 0 && (before-after)*20 >= before
}

// CompactModuleSize 使用与紧凑模板一致的行宽、分拣器、带速和层数推算占用。
// 使用：为同一配方的相邻块选取边界。边界：返回预估行数与地面机位，实际落位和机臂负荷仍需按实体核验。
func CompactModuleSize(d *quant.Dataset, p quant.Production, setting Setting) (lines, ground int, ok bool) {
	if d == nil || p.Capacity == nil || p.MachineCount <= 0 || p.IncreaseLv < 0 || p.IncreaseLv > 3 {
		return 0, 0, false
	}
	idx, found := d.RecipeByID[p.RecipeID]
	if !found || idx < 0 || idx >= len(d.Recipes) {
		return 0, 0, false
	}
	s, err := normalizeSetting(setting)
	if err != nil {
		return 0, 0, false
	}
	span := stationRowPlans()[0].spec.MaxSpan
	if s.EnableIntermediateBuffer {
		span = bufferedStationSpan
	}
	columns, err := singleRowColumns(p, s, span)
	if err != nil {
		return 0, 0, false
	}
	recipe := d.Recipes[idx]
	rows, err := lineCountsWithStrategy(p, recipe, s, d.ByID[p.MachineID].Speed, false, columns)
	if err != nil || len(rows) == 0 {
		return 0, 0, false
	}
	if p.MachineType != 6 {
		return len(rows), p.MachineCount, true
	}
	for _, n := range rows {
		ports := planMachineInserters(p, recipe, s, n)
		if ports.capacityError != nil || ports.layers < 1 {
			return 0, 0, false
		}
		ground += (n + ports.layers - 1) / ports.layers
	}
	return len(rows), ground, true
}
