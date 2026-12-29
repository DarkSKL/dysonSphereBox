package build

// 文件职责：按实际目标与额定毛流识别跨距造成的余量消耗。
// 使用：普通共轨行与等档短跨排之间比较；边界：不降低额定硬约束、不跨物品挪用容量。

import "math/big"

// armReserveTight 职责：核对单层单臂的目标流量是否超过运力的 95%；使用：已验证机器事实；边界：缺失需求时不推测容量。
func armReserveTight(p productionLine, rate materialRate, level, reach int) bool {
	if p.facts == nil || p.MachineCount <= 0 || p.facts.ExactMachineCount == nil || rate == nil {
		return false
	}
	cap := inserterCapacityPerMinute(level, reach)
	var load, maxRate, scale big.Rat
	scale.SetInt64(reserveDenominator)
	load.Mul(p.facts.ExactMachineCount, rate).Mul(&load, &scale)
	scale.SetInt64(int64(p.MachineCount) * reserveNumerator)
	maxRate.Mul(cap, &scale)
	return load.Cmp(&maxRate) > 0
}

// preferShortArmRow 职责：将满载对排向有余量的短跨单排回退；使用：没有额外外轨或叠层的同物料组；边界：单排任一口无法改善时保留原方案。
func preferShortArmRow(p productionLine, rates []materialRate, paired, single []int, level int) bool {
	issue := false
	for j, i := range paired {
		if armReserveTight(p, rates[i], level, max(j+1, len(paired)-j)) {
			issue = true
			break
		}
	}
	if !issue {
		return false
	}
	for j, i := range single {
		if armReserveTight(p, rates[i], level, j+1) {
			return false
		}
	}
	return true
}

// preferDirectHeadroom 职责：限制设备取放和分排的余量偏好；使用：直连主装配；边界：独立备用行、喷涂、混带、监测与缓存保持原约束。
func preferDirectHeadroom(policy *assemblyPolicy, setting Setting, p productionLine) bool {
	return p.IncreasePoints == 0 && preferDirectLayoutMargin(policy, setting)
}

// preferDirectLayoutMargin 职责：界定直连物流档位的辅助选择；使用：单排设备或已排除喷涂的制造组；边界：不接管独立备用带、缓存或监测。
func preferDirectLayoutMargin(policy *assemblyPolicy, setting Setting) bool {
	return policy != nil && policy.mode == 1 && !policy.separateBelts && !setting.EnableIntermediateBuffer && !setting.EnableFlowMonitor && !setting.UseMixed
}
