package build

// 文件职责：把六槽机器端口的重复有理数运算移到有限排列搜索之前。
// 使用：所有基准端口无法满足实际需求时做精确分配，另在同侧空间内比较预留能力；边界：不改变配方、等级、带数、层数或单端毛流硬约束。

import (
	"math"
	"math/big"

	"DysonSphereBox/utils/exact"
)

// machineArmNeeds 职责：按逻辑口与跨度预存精确所需臂数；使用：一个层数下的所有排列共用；边界：4 表示三槽也无法承载，不是第四槽。
type machineArmNeeds [6][3]int

// machinePortAt 职责：按逻辑配方顺序读取槽位；使用：输入在前、产物在后；边界：调用者已检查口数。
func machinePortAt(plan *machineInserterPlan, i int) *machineInserterPort {
	if i < len(plan.inputs) {
		return &plan.inputs[i]
	}
	return &plan.outputs[i-len(plan.inputs)]
}

// machineArmRequirements 职责：核对满负荷及指定目标在各跨度所需的同级臂数；使用：原始毛流为硬下界，按需追加目标余量门槛；边界：上取整全部用精确值。
func machineArmRequirements(rates []materialRate, level, layers int, factor materialRate) (result machineArmNeeds) {
	var caps [3]materialRate
	for j := range 3 {
		caps[j] = inserterCapacityPerMinute(level, j+1)
	}
	for i, rate := range rates {
		load := exact.Mul(rate, exact.Int(int64(layers)))
		if factor != nil {
			load.Mul(load, factor)
		}
		for j, cap := range caps {
			n := 4
			if exact.Sign(cap) > 0 {
				var mult big.Rat
				for k := 1; k <= 3; k++ {
					mult.SetInt64(int64(k))
					mult.Mul(&mult, cap)
					if load.Cmp(&mult) <= 0 {
						n = k
						break
					}
				}
			}
			result[i][j] = n
		}
	}
	return
}

// selectMachineArmAssignment 职责：在预计算的容量上枚举逻辑端口次序；使用：硬约束搜索先排列再分界，保持原平局次序；边界：余量搜索只重排同侧，无法留足余量时保留原已验收几何。
func selectMachineArmAssignment(rates []materialRate, level int, base machineInserterPlan, layers int, factor materialRate) (machineInserterPlan, bool) {
	n := len(rates)
	if n == 0 || n > 6 {
		return machineInserterPlan{}, false
	}
	need := machineArmRequirements(rates, level, layers, factor)
	low, high := max(0, n-3), min(3, n)
	maxArms := 6
	if factor != nil {
		low, high = base.bottom, base.bottom
		maxArms = 1
		for i := range n {
			maxArms += len(machinePortAt(&base, i).slots)
		}
	}
	var order, best [6]int
	bestCost, bestBottom := math.MaxInt, 0
	var visit func(int, uint8)
	visit = func(j int, used uint8) {
		if j < n {
			for k := 0; k < n; k++ {
				if used&(1<<k) != 0 || factor != nil && machinePortAt(&base, k).top != (j >= low) {
					continue
				}
				order[j] = k
				visit(j+1, used|(1<<k))
			}
			return
		}
		for bottom := low; bottom <= high; bottom++ {
			score := 0
			var arms [2]int
			for pos, item := range order[:n] {
				side, reach := 0, pos+1
				if pos >= bottom {
					side, reach = 1, pos+1-bottom
				}
				count := need[item][reach-1]
				arms[side] += count
				if arms[side] > 3 || arms[0]+arms[1] > maxArms {
					score = math.MaxInt
					break
				}
				ref := machinePortAt(&base, item)
				if (side == 1) != ref.top {
					score += 10
				}
				score += 100*(count-1) + absInt(reach-ref.reach)
				if score >= bestCost {
					break
				}
			}
			if score < bestCost {
				bestCost, bestBottom, best = score, bottom, order
			}
		}
	}
	visit(0, 0)
	if bestCost == math.MaxInt {
		return machineInserterPlan{}, false
	}
	plan := orderedMachineInserters(len(base.inputs), len(base.outputs), layers, bestBottom, best[:n])
	next := [2]int{bestBottom, n - bestBottom}
	for j := range n {
		port := machinePortAt(&plan, j)
		side := 0
		if port.top {
			side = 1
		}
		for len(port.slots) < need[j][port.reach-1] {
			port.slots = append(port.slots, next[side])
			next[side]++
		}
	}
	return plan, true
}

// balanceMachineArms 职责：在已有端口计划上识别接近满载的同侧轨；使用：有效目标超过已选臂能力的 95% 时争取较短跨度或单个空槽；边界：不主动降档、不改变堆叠或侧别，硬约束始终按机器满负荷计算。
func balanceMachineArms(p productionLine, level int, rates []materialRate, base machineInserterPlan) machineInserterPlan {
	if p.IncreasePoints != 0 || p.facts == nil || p.MachineCount <= 0 || p.facts.ExactMachineCount == nil || len(rates) > 6 || len(rates) != len(base.inputs)+len(base.outputs) || base.capacityError != nil {
		return base
	}
	// 精确目标/配置数量不超过 95% 时，满负荷硬约束已保证目标余量。
	var factor, den big.Rat
	den.SetInt64(int64(p.MachineCount) * 19)
	factor.SetInt64(20)
	factor.Mul(&factor, p.facts.ExactMachineCount)
	if factor.Cmp(&den) <= 0 {
		return base
	}
	factor.Quo(&factor, &den)
	for _, rate := range rates {
		if rate == nil {
			return base
		}
	}
	for j, rate := range rates {
		port := machinePortAt(&base, j)
		cap := inserterCapacityPerMinute(level, port.reach)
		var load, total big.Rat
		load.SetInt64(int64(base.layers))
		load.Mul(&load, rate).Mul(&load, &factor)
		total.SetInt64(int64(len(port.slots)))
		if load.Cmp(total.Mul(&total, cap)) <= 0 {
			continue
		}
		if selected, ok := selectMachineArmAssignment(rates, level, base, base.layers, &factor); ok {
			return selected
		}
		break
	}
	return base
}
