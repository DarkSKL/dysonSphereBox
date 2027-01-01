package quant

// 文件职责：识别相邻同规格或同流量产线。使用：施工试排及流图规范化。边界：仅可复用已校验的相同输入，不跳过不同精确量的复核。

import (
	"math"
	"slices"
)

// SameProductionSpec 职责：判断两行是否使用同规格工艺和设备。使用：试排相邻同规格工区、预检净流缓存。
// 边界：同规格不代表同流量，不能据此共用带速、库存、功率或实际落位结果。
func SameProductionSpec(a, b Production) bool {
	return a.RecipeID == b.RecipeID && a.MachineCount == b.MachineCount &&
		a.ProliferatorMode == b.ProliferatorMode && a.MachineType == b.MachineType &&
		a.MachineLv == b.MachineLv && a.BeltLv == b.BeltLv && a.MachineID == b.MachineID &&
		a.MainItemID == b.MainItemID && a.ProductionMode == b.ProductionMode &&
		a.IncreaseLv == b.IncreaseLv && a.IncreasePoints == b.IncreasePoints
}

// sameFlowProduction 判断邻接生产块能否共用规范化净流数据。JSON 保留生产标量的负零，必须逐位比较。
func sameFlowProduction(a, b Production) bool {
	return SameProductionSpec(a, b) &&
		math.Float64bits(a.ExactMachineCount) == math.Float64bits(b.ExactMachineCount) &&
		math.Float64bits(a.RoundingMargin) == math.Float64bits(b.RoundingMargin) &&
		math.Float64bits(a.OutputCount) == math.Float64bits(b.OutputCount) &&
		math.Float64bits(a.PowerMW) == math.Float64bits(b.PowerMW) &&
		sameFlowExact(a.ExactMachineCountExact, b.ExactMachineCountExact) &&
		sameFlowExact(a.RoundingMarginExact, b.RoundingMarginExact) &&
		sameFlowExact(a.RunsPerMinuteExact, b.RunsPerMinuteExact) &&
		sameFlowExact(a.OutputExact, b.OutputExact) && sameFlowExact(a.PowerMWExact, b.PowerMWExact) &&
		slices.EqualFunc(a.Inputs, b.Inputs, sameFlowRate) && slices.EqualFunc(a.Outputs, b.Outputs, sameFlowRate) &&
		slices.Equal(a.TargetItemIDs, b.TargetItemIDs)
}

// sameFlowExact 逐字段比较规范分数和十进制文本。使用：相邻行缓存。边界：缺失与零有区别，异址同值允许复用。
func sameFlowExact(a, b *ExactNumber) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// sameFlowRate 检查相邻生产块单项原料和产出。使用：仅用于缓存判断。边界：精确值或浮点投影变化都需要重新校验。
func sameFlowRate(a, b ItemRate) bool {
	return a.ItemID == b.ItemID && a.Name == b.Name && a.RatePerMinute == b.RatePerMinute && sameFlowExact(a.Exact, b.Exact)
}
