package build

// 文件职责：在每个已核验容量组内共用保守机器拆分算法。
// 使用：普通单排、密铺单排/双排、化工和炼油模板；边界：原组独立守恒，行上限由实际模板给出，不扩大运输能力。

import (
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

func splitCapacityGroups(counts []int, limitFor func(int) (int, error), whole bool) ([]int, error) {
	result := make([]int, 0, len(counts))
	for _, count := range counts {
		if count < 1 {
			return nil, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: "容量组缺少真实机器"}
		}
		limit, err := limitFor(count)
		if err != nil {
			return nil, err
		}
		if limit < 1 {
			return nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "实际机器模板没有可用列容量"}
		}
		parts := (count + limit - 1) / limit
		for index := 0; index < parts; index++ {
			n := count / parts
			if index < count%parts {
				n++
			}
			if whole {
				n = min(limit, count-index*limit)
			}
			result = append(result, n)
		}
	}
	return result, nil
}

// alignLabRows 在划分物料边之前让同一工序优先使用完整堆叠。保持最少带路数、原设备数和逐行上限，
// 只有减少地面列数时才改变均衡分组。余量先放入较短行，避免每行都多出一个未满的底座。
func alignLabRows(counts []int, limit, layers int) []int {
	if len(counts) < 2 || layers < 2 || limit <= layers {
		return counts
	}
	total, columns := 0, 0
	for _, n := range counts {
		total += n
		columns += (n + layers - 1) / layers
	}
	if columns == (total+layers-1)/layers {
		return counts
	}
	rows := len(counts)
	full := min(total/layers, rows*(limit/layers))
	left := total - full*layers
	aligned := make([]int, rows)
	for i := rows - 1; i >= 0; i-- {
		n := (full + rows - 1 - i) / rows * layers
		extra := min(left, limit-n)
		aligned[i] = n + extra
		left -= extra
		columns -= (aligned[i] + layers - 1) / layers
	}
	if left != 0 || columns <= 0 {
		return counts
	}
	return aligned
}

// singleRowColumns 按真实中心节距计算单排地面列数，供容量规划和实际装配共用。
func singleRowColumns(p productionLine, setting Setting, maxSpan float64) (int, error) {
	facts, err := loadAssemblyFacts()
	if err != nil {
		return 0, err
	}
	geometry, ok := facts.geometry[p.MachineType]
	if !ok {
		return 0, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "普通行缺少机器几何事实"}
	}
	pitch := machineSpacing(p.MachineType, geometry, setting.extraSpace(p.MachineType))
	return max(1, int(math.Floor(maxSpan/pitch))+1), nil
}

// singleRowCounts 只估算普通单排，保留各容量组边界。共带、双排和短轴模板由实物候选独立验证。
func singleRowCounts(p productionLine, r quant.Recipe, setting Setting, counts []int, maxSpan float64) ([]int, error) {
	return standardRowCounts(p, r, setting, counts, maxSpan, &assemblyPolicy{density: densityStandard, separateBelts: true})
}

// compactLineCounts 在分配物料边之前联合核定同一工序的带速、单排跨度和堆叠层数，不跨工序合并。
func compactLineCounts(p productionLine, r quant.Recipe, s Setting, columns int) ([]int, error) {
	if columns < 1 {
		return nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "普通行缺少可用机器列"}
	}
	limit, err := productionBeltRowLimit(p, r, s, s.productionRowLimit(p.MachineType))
	if err != nil {
		return nil, err
	}
	layers := 1
	if p.MachineType == 6 {
		ports := planMachineInserters(p, r, s, p.MachineCount)
		if ports.capacityError != nil {
			return nil, ports.capacityError
		}
		layers = ports.layers
	}
	limit = min(limit, min(columns, p.MachineCount)*layers)
	counts := splitMachineRows(p.MachineCount, limit, false)
	return alignLabRows(counts, limit, layers), nil
}

// standardRowCounts 按普通布局可用的地面列数细分原容量组；双排只扩展可容纳机器的位置，单带承载和用户配置上限仍然有效。
func standardRowCounts(p productionLine, r quant.Recipe, setting Setting, counts []int, maxSpan float64, policy *assemblyPolicy) ([]int, error) {
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil, err
	}
	geometry, ok := facts.geometry[p.MachineType]
	if !ok {
		return nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "普通行缺少机器几何事实"}
	}
	pitch := setting.productionRowPitch(p.MachineType, geometry, policy)
	rack, shortAxis := planShortMachineRack(p, r, setting, policy)
	if shortAxis {
		pitch = float64(rack.pitch)
	}
	columns := max(1, int(math.Floor(maxSpan/pitch))+1)
	pairedLimit := 0
	smallestPair := 4
	if !policy.separateBelts {
		if plan, ok := planStandardSharedTracks(p, r, setting); ok {
			pairedLimit = 2 * columns
			if len(plan.ports) == 3 && float64(columns-1)*pitch+1 > maxSpan {
				pairedLimit--
			}
		}
	}
	if shortAxis && rack.paired {
		smallestPair = 2
		pairedLimit = 2 * columns
		if len(rack.rails) == 3 && float64(columns-1)*pitch+1 > maxSpan {
			pairedLimit--
		}
	}
	if limit := setting.productionRowLimit(p.MachineType); limit > 0 && p.MachineType != 6 {
		columns = min(columns, limit)
		pairedLimit = min(pairedLimit, 2*limit)
	}
	return splitCapacityGroups(counts, func(count int) (int, error) {
		limit := columns
		if pairedLimit >= smallestPair && count/((count+pairedLimit-1)/pairedLimit) >= smallestPair {
			limit = pairedLimit
		}
		if p.MachineType == 6 {
			ports := planMachineInserters(p, r, setting, count)
			if ports.capacityError != nil {
				return 0, ports.capacityError
			}
			return columns * max(1, ports.layers), nil
		}
		return max(1, limit), nil
	}, false)
}

// connectedCapacityGroups 用真实物理排数分配共带单元。单排替代和专用塔站仍有各自的分组，
// 共轨的负载上限始终按原带级、各物料和满载机器复算。
func (b *builder) connectedCapacityGroups(p productionLine, r quant.Recipe, density string, fill, compact bool) ([]int, error) {
	if _, ok := b.planStandardCompactPair(p, r); ok {
		return lineCountsWithinRows(p, r, b.setting, fill, min(10000, 2*b.setting.productionRowLimit(p.MachineType)))
	}
	if b.usesCapacityPairedTracks(p, r) {
		limit := b.setting.productionRowLimit(p.MachineType)
		return lineCountsWithinRows(p, r, b.setting, fill, min(10000, 2*limit))
	}
	if counts, ok, err := b.compactProcessCapacity(p, r); ok || err != nil {
		return counts, err
	}
	limit := b.setting.productionRowLimit(p.MachineType)
	if density == densityStandard && b.policy.usesGroundRows() &&
		b.policy.neighborPacking && b.policy.sharedSupply && !b.policy.separateBelts &&
		b.denseSpatial && b.denseMaxSpan > 0 && !b.denseStreetCandidate && p.MachineCount > limit {
		rack, hasRack := planShortMachineRack(p, r, b.setting, b.policy)
		_, tracks := planStandardSharedTracks(p, r, b.setting)
		if hasRack && rack.paired || tracks && limit >= 3 {
			return lineCountsWithinRows(p, r, b.setting, false, min(10000, 2*limit))
		}
	}
	if compact && b.denseSpatial && b.denseMaxSpan > 0 && b.policy != nil && b.policy.density == densityStandard {
		columns, err := singleRowColumns(p, b.setting, b.denseMaxSpan)
		if err != nil {
			return nil, err
		}
		return compactLineCounts(p, r, b.setting, columns)
	}
	return layoutLineCountsWithStrategy(p, r, b.setting, density, fill)
}
