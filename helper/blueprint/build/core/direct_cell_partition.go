package build

// 文件职责：为直连厂选择可完整复制的主区与至多一个尾区。
// 使用：先按目标带宽缩小分区，再逐工序核对精确台数。边界：不靠增机、减速或跨分区借料弥补取整误差。

import (
	"DysonSphereBox/utils/exact"
)

// directCellPlan 职责：描述每种几何单元占整图的精确份额。使用：主区只装配一次。边界：尾区为零时无需第二次布线。
type directCellPlan struct {
	// copies 只计算主区数量。
	copies int
	// main 和 tail 是整图规范毛流的比例，主区乘份数后加尾区必须为一。
	main, tail materialRate
}

// length 职责：计算所有分区数。使用：候选签名与装配核对。边界：未找到可行解时保持零。
func (p directCellPlan) length() int {
	if exact.IsPositive(p.tail) {
		return p.copies + 1
	}
	return p.copies
}

// cellMachineCount 职责：把精确台数按本区占比向上取整。使用：逐行独立满足预期毛流。边界：不允许单个区调用超过整个工序的设备数。
func cellMachineCount(line productionLine, share materialRate) int {
	if line.facts == nil || !exact.IsPositive(share) {
		return 0
	}
	n, err := exact.CeilIntBounded(exact.Mul(line.facts.ExactMachineCount, share), int64(line.MachineCount))
	if err != nil {
		return 0
	}
	return n
}

// conserves 职责：证明每条生产线的配置整机数守恒。使用：识别可分的取整余量。边界：尾区和主区不得复用同一台机器。
func (p directCellPlan) conserves(lines []productionLine) bool {
	if p.copies < 1 || p.length() < 2 || !exact.IsPositive(p.main) {
		return false
	}
	total := exact.Mul(p.main, exact.Int(int64(p.copies)))
	if exact.IsPositive(p.tail) {
		total = exact.Add(total, p.tail)
	}
	if !exact.Equal(total, exact.Int(1)) {
		return false
	}
	for _, line := range lines {
		main := cellMachineCount(line, p.main)
		tail := cellMachineCount(line, p.tail)
		if main <= 0 || exact.IsPositive(p.tail) && tail <= 0 || main*p.copies+tail != line.MachineCount {
			return false
		}
	}
	return true
}

// fitDirectCells 职责：优先复用同规格厂区，无法均分时再考虑完整主区和不同宽度的尾区。
// 使用：只依据满负荷整数工序的公约数枚举精确切点。边界：不能分割的任一工序都使整组失效，保留全厂搜索。
// 逻辑流：1. 取整数工序的公共台数单位 => 2. 用单带上限求主区单位数 => 3. 对所有工序及尾区证明整机守恒。
func fitDirectCells(lines []productionLine, target, limit materialRate) directCellPlan {
	var none directCellPlan
	if !exact.IsPositive(target) || !exact.IsPositive(limit) || exact.Cmp(target, limit) <= 0 {
		return none
	}
	exactLines := make([]productionLine, 0, len(lines))
	for _, line := range lines {
		if line.MachineCount < 2 || line.facts == nil || !exact.IsPositive(line.facts.ExactMachineCount) {
			return none
		}
		if exact.Equal(line.facts.ExactMachineCount, exact.Int(int64(line.MachineCount))) {
			exactLines = append(exactLines, line)
		}
	}
	units, _ := periodicRepeatCount(exactLines)
	if units < 2 {
		return none
	}
	most := rateFloorCount(exact.MustQuo(exact.Mul(limit, exact.Int(int64(units))), target))
	if most < 1 {
		return none
	}
	n := independentDivisor(units, target, limit)
	if n > 1 && n == (units+most-1)/most {
		uniform := directCellPlan{copies: n, main: exact.Frac(1, int64(n))}
		if uniform.conserves(lines) {
			return uniform
		}
	}
	// 主区优先全速整机，把不能均分的取整余量集中到尾区。只在最少分区数这一档竞争，
	// 避免为减少取整再增加更多独立的供料带和出口。
	var first directCellPlan
	for size := most; size > 0; size-- {
		if first.copies > 0 && (units+size-1)/size > first.length() {
			break
		}
		plan := directCellPlan{copies: units / size, main: exact.Frac(int64(size), int64(units))}
		if remainder := units % size; remainder != 0 {
			plan.tail = exact.Frac(int64(remainder), int64(units))
		}
		if !plan.conserves(lines) {
			continue
		}
		if first.copies == 0 {
			first = plan
		}
		full := true
		for _, line := range lines {
			if !exact.Mul(line.facts.ExactMachineCount, plan.main).IsInt() {
				full = false
				break
			}
		}
		if full {
			return plan
		}
	}
	return first
}
