package planet

// 文件职责：把制造试摆分块的反馈映回确实可迁移的原分工；使用：快速初筛；边界：没有可靠映射时继续原星验证。

import (
	"strings"

	"DysonSphereBox/helper/industryplan"
)

// factoryParentRow 按细分过程给出的父序号和实际 BlockID 复核同一工序。
func factoryParentRow(original, parts industryplan.PlanetPlan, parents []int, child int) int {
	if child < 0 || child >= len(parents) || len(parents) != len(parts.Plan.Productions) ||
		len(parts.BlockIDs) != len(parents) || len(original.BlockIDs) != len(original.Plan.Productions) {
		return -1
	}
	parent := parents[child]
	if parent < 0 || parent >= len(original.BlockIDs) || original.BlockIDs[parent] == "" {
		return -1
	}
	id, originalID := parts.BlockIDs[child], original.BlockIDs[parent]
	if id != originalID && !strings.HasPrefix(id, originalID+"/工区") {
		return -1
	}
	return parent
}

// factoryTailCut 仅允许保留非空的已试前缀，并要求尾部每个块有真实分工身份。
func factoryTailCut(site industryplan.PlanetPlan, first int) bool {
	if first <= 0 || first >= len(site.BlockIDs) || len(site.BlockIDs) != len(site.Plan.Productions) {
		return false
	}
	for _, id := range site.BlockIDs[first:] {
		if id == "" {
			return false
		}
	}
	return true
}
