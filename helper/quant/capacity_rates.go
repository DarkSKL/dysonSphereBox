package quant

// 文件职责：按快照精度逐项核对额定和期望流量。使用：产能独立复核。边界：完整精确值禁止缺失或按近似值放行。

import (
	"math"
	"math/big"
)

// stripCapacityExact 职责：深拷贝满负荷能力并剥离全部 Exact 字段；使用：ValidatedProductionCapacity 面向纯旧快照返回规范能力；边界：防止旧快照在下游写回 Capacity 后被误判为局部缺损的新精确快照。
func stripCapacityExact(c *ProductionCapacity) *ProductionCapacity {
	if c == nil {
		return nil
	}
	return &ProductionCapacity{
		Basis:                     c.Basis,
		OutputPerMinute:           c.OutputPerMinute,
		OutputPerMachinePerMinute: c.OutputPerMachinePerMinute,
		CyclesPerMinute:           c.CyclesPerMinute,
		Inputs:                    industryRates(c.Inputs),
		Outputs:                   industryRates(c.Outputs),
		GrossInputs:               industryRates(c.GrossInputs),
		GrossOutputs:              industryRates(c.GrossOutputs),
		Utilization:               c.Utilization,
		PowerMW:                   c.PowerMW,
	}
}

// verifyExactScalar 职责：校验单个标量字段，新精确快照强制 ExactNumber 存在、零容差相等且与兼容浮点投影一致，纯旧快照按浮点容差兼容；使用：ValidatedProductionCapacity；边界：拒绝非有限值与篡改投影。
func verifyExactScalar(actualFloat float64, actualExact *ExactNumber, expectedFloat float64, expectedExact *ExactNumber, strictExact bool) bool {
	if !strictExact {
		return capacityNumberMatches(actualFloat, expectedFloat)
	}
	if actualExact == nil || expectedExact == nil {
		return false
	}
	aRat, err1 := ratFromExactWithFloat(actualExact, actualFloat)
	eRat, err2 := ratFromExact(expectedExact)
	if err1 != nil || err2 != nil {
		return false
	}
	return aRat.Cmp(eRat) == 0
}

// normalizeVerifiedNetRates 职责：对产线合法输入输出按精确有理数做同物品回流抵消；使用：ValidatedProductionCapacity；边界：新精确快照强制每条速率携带规范 Exact 且投影一致，纯旧快照使用有限浮点解析。
func normalizeVerifiedNetRates(inputs, outputs []ItemRate, strictExact bool) ([]ItemRate, []ItemRate, bool) {
	inMap := map[int]*big.Rat{}
	outMap := map[int]*big.Rat{}
	names := map[int]string{}
	add := func(m map[int]*big.Rat, list []ItemRate) bool {
		for _, r := range list {
			if r.ItemID <= 0 || !isFiniteFloat(r.RatePerMinute) || r.RatePerMinute < 0 || (!strictExact && r.RatePerMinute <= 0) {
				return false
			}
			var v *big.Rat
			var err error
			if strictExact {
				if r.Exact == nil {
					return false
				}
				v, err = ratFromExactWithFloat(r.Exact, r.RatePerMinute)
			} else {
				v, err = ratFromFloat(r.RatePerMinute)
			}
			if err != nil || v.Sign() <= 0 {
				return false
			}
			m[r.ItemID] = ratAdd(m[r.ItemID], v)
			names[r.ItemID] = r.Name
		}
		return true
	}
	if !add(inMap, inputs) || !add(outMap, outputs) {
		return nil, nil, false
	}
	outIn, outOut := []ItemRate{}, []ItemRate{}
	ids := map[int]bool{}
	for id := range inMap {
		ids[id] = true
	}
	for id := range outMap {
		ids[id] = true
	}
	for id := range ids {
		diff := ratSub(outMap[id], inMap[id])
		if diff.Sign() < 0 {
			rate := ratNeg(diff)
			item := ItemRate{ItemID: id, Name: names[id], RatePerMinute: ratFloat64(rate)}
			if strictExact {
				item.Exact = exactFromRat(rate)
			}
			outIn = append(outIn, item)
		} else if diff.Sign() > 0 {
			item := ItemRate{ItemID: id, Name: names[id], RatePerMinute: ratFloat64(diff)}
			if strictExact {
				item.Exact = exactFromRat(diff)
			}
			outOut = append(outOut, item)
		}
	}
	return outIn, outOut, true
}

// verifyItemRatesMatch 职责：以纯有理数累加逐物品复核物料速率列表（零中间 float64 累加）；使用：ValidatedProductionCapacity；边界：新精确快照强制 Exact 存在、投影一致且 Rat.Cmp == 0，纯旧快照在最终一次性投影后做容差比较。
func verifyItemRatesMatch(actual, expected []ItemRate, strictExact bool) bool {
	collect := func(list []ItemRate, requireExact bool) (map[int]*big.Rat, bool) {
		out := make(map[int]*big.Rat, len(list))
		for _, r := range list {
			if r.ItemID <= 0 || !isFiniteFloat(r.RatePerMinute) || r.RatePerMinute < 0 || (!requireExact && r.RatePerMinute <= 0) {
				return nil, false
			}
			var v *big.Rat
			var err error
			if requireExact {
				if r.Exact == nil {
					return nil, false
				}
				if _, dup := out[r.ItemID]; dup {
					return nil, false
				}
				v, err = ratFromExactWithFloat(r.Exact, r.RatePerMinute)
			} else {
				v, err = ratFromFloat(r.RatePerMinute)
			}
			if err != nil || v.Sign() <= 0 {
				return nil, false
			}
			out[r.ItemID] = ratAdd(out[r.ItemID], v)
		}
		return out, true
	}
	left, ok1 := collect(actual, strictExact)
	right, ok2 := collect(expected, true)
	if !ok1 || !ok2 || len(left) != len(right) {
		return false
	}
	for id, expRat := range right {
		actRat, exists := left[id]
		if !exists {
			return false
		}
		if strictExact {
			if actRat.Cmp(expRat) != 0 {
				return false
			}
		} else if !capacityNumberMatches(ratFloat64(actRat), ratFloat64(expRat)) {
			return false
		}
	}
	return true
}

// capacityFinitePositive 职责：排除非正或非有限的配置数值；使用：能力可信性复核；边界：不做取整或修复。
func capacityFinitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

// capacityNumberMatches 职责：只允许浮点投影层舍入误差；使用：兼容浮点标量及无 Exact 旧快照比较；边界：精确字段另走 Rat.Cmp == 0。
func capacityNumberMatches(actual, expected float64) bool {
	return !math.IsNaN(actual) && !math.IsInf(actual, 0) && !math.IsNaN(expected) && !math.IsInf(expected, 0) && math.Abs(actual-expected) <= 1e-8*math.Max(1, math.Max(math.Abs(actual), math.Abs(expected)))
}
