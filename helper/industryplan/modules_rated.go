package industryplan

// 职责：保持扩产试算中同配置的完整制造块具有相同合同；使用：分块后的单配方机器序列。
// 边界：保留总目标、原矿、额定能力、期望功耗与整数台数，无法证明守恒时沿用原分配。

import (
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// fillRatedFactoryBlocks 用同一原型额定向量覆盖完整块，把父行的精确差额留给末块。
func fillRatedFactoryBlocks(data *quant.Dataset, source quant.Production, blocks []quant.Production) {
	firstFacts, err := quant.ValidatedProductionFacts(data, blocks[0])
	if err != nil {
		return
	}
	first := firstFacts.Capacity
	last := len(blocks) - 1
	full := blocks[0]
	fullCap := *first
	full.Capacity = &fullCap
	full.OutputCount = roundedRatedOutput(firstFacts, full.MachineCount)
	full.ExactMachineCount = full.OutputCount / first.OutputPerMachinePerMinute
	full.RoundingMargin = float64(full.MachineCount) - full.ExactMachineCount
	fullCap.Utilization = full.ExactMachineCount / float64(full.MachineCount)
	load := full.OutputCount / first.OutputPerMinute
	full.PowerMW = first.PowerMW * load
	full.Inputs = scaledFactoryRates(first.Inputs, load)
	full.Outputs = scaledFactoryRates(first.Outputs, load)

	tail := blocks[last]
	tailFacts, err := quant.ValidatedProductionFacts(data, tail)
	if err != nil {
		return
	}
	tailRated := tailFacts.Capacity
	copies := float64(last)
	tail.OutputCount = source.OutputCount - copies*full.OutputCount
	if tail.OutputCount <= quant.FlowTolerance(tail.OutputCount, 0) ||
		tail.OutputCount > roundedRatedOutput(tailFacts, tail.MachineCount) {
		return
	}
	tail.ExactMachineCount = tail.OutputCount / tailRated.OutputPerMachinePerMinute
	tail.RoundingMargin = float64(tail.MachineCount) - tail.ExactMachineCount
	tailRated.Utilization = tail.ExactMachineCount / float64(tail.MachineCount)
	tail.PowerMW = source.PowerMW - copies*full.PowerMW
	tailLoad := tail.OutputCount / tailRated.OutputPerMinute
	expectedPower := tailRated.PowerMW * tailLoad
	if math.IsNaN(tail.PowerMW) || math.IsInf(tail.PowerMW, 0) || tail.PowerMW < 0 ||
		math.Abs(tail.PowerMW-expectedPower) > quant.FlowTolerance(tail.PowerMW, expectedPower) {
		return
	}
	tail.Inputs = remainingFactoryRates(source.Inputs, full.Inputs, copies)
	tail.Outputs = remainingFactoryRates(source.Outputs, full.Outputs, copies)
	if len(tail.Inputs) != len(source.Inputs) || len(tail.Outputs) != len(source.Outputs) {
		return
	}
	tail.Capacity = tailRated
	if _, err := quant.ValidatedProductionCapacity(data, tail); err != nil {
		return
	}
	for i := range blocks[:last] {
		// 同一额定合同为只读。每块各有独立的净流和容量切片，供后续布局专用试排可安全复制。
		block := full
		block.Inputs, block.Outputs = slices.Clone(full.Inputs), slices.Clone(full.Outputs)
		capacity := fullCap
		capacity.Inputs, capacity.Outputs = slices.Clone(fullCap.Inputs), slices.Clone(fullCap.Outputs)
		capacity.GrossInputs, capacity.GrossOutputs = slices.Clone(fullCap.GrossInputs), slices.Clone(fullCap.GrossOutputs)
		block.Capacity = &capacity
		blocks[i] = block
	}
	blocks[last] = tail
}

// roundedRatedOutput 按原型精确单机产能计算整块上限。使用：等比例与额定分块。
// 边界：仅在旧接口的十进制投影高于真实上限时回退一个浮点间隔，避免先舍入单机产量再相乘。
func roundedRatedOutput(facts *quant.ProductionFacts, machines int) float64 {
	limit := exact.Mul(facts.SingleMachineOutput, exact.Int(int64(machines)))
	output := exact.Float64(limit)
	projected, err := exact.FromFloat(output)
	if err != nil || projected.Cmp(limit) > 0 {
		return math.Nextafter(output, 0)
	}
	return output
}

// scaledFactoryRates 按实际利用率复制原型净速率。
func scaledFactoryRates(rates []quant.ItemRate, load float64) []quant.ItemRate {
	out := slices.Clone(rates)
	for i := range out {
		out[i].RatePerMinute *= load
	}
	return out
}

// remainingFactoryRates 让尾块承担父行未分配的净速率，无法逐项对应或差额失效时拒绝转换。
func remainingFactoryRates(source, full []quant.ItemRate, copies float64) []quant.ItemRate {
	if len(source) != len(full) {
		return nil
	}
	out := slices.Clone(source)
	for i, row := range out {
		if row.ItemID != full[i].ItemID {
			return nil
		}
		out[i].RatePerMinute -= full[i].RatePerMinute * copies
		if out[i].RatePerMinute <= 0 {
			return nil
		}
	}
	return out
}
