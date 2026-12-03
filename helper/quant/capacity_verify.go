package quant

// 文件职责：基于与求解器共享的精确配方事实引擎独立复核产线满负荷能力与精确台数；使用：蓝图生成与统计防伪边界；边界：精确字段以零容差 Rat.Cmp 校验，旧无精确字段快照保留浮点投影兼容。

import (
	"fmt"
	"math"
	"math/big"
)

// VerifyProductionCapacity 职责：独立重算并逐项复核蓝图配置能力；使用：生成端接收量化快照；边界：旧快照可缺少 Capacity，供剂一律不假定未生成的自喷设施。
func VerifyProductionCapacity(d *Dataset, p Production) error {
	_, err := ValidatedProductionCapacity(d, p)
	return err
}

// productionHasAnyExact 职责：判定一条产线快照是否包含任意精确有理数字段，用于严格区分完整旧快照与局部篡改/缺损的新精确快照；使用：ValidatedProductionCapacity 与 flow/statistics；边界：纯只读检查。
func productionHasAnyExact(p Production) bool {
	if p.OutputExact != nil || p.RunsPerMinuteExact != nil || p.ExactMachineCountExact != nil || p.RoundingMarginExact != nil || p.PowerMWExact != nil {
		return true
	}
	for _, r := range p.Inputs {
		if r.Exact != nil {
			return true
		}
	}
	for _, r := range p.Outputs {
		if r.Exact != nil {
			return true
		}
	}
	if c := p.Capacity; c != nil {
		if c.OutputPerMinuteExact != nil || c.OutputPerMachinePerMinuteExact != nil || c.CyclesPerMinuteExact != nil || c.UtilizationExact != nil || c.PowerMWExact != nil {
			return true
		}
		for _, list := range [][]ItemRate{c.Inputs, c.Outputs, c.GrossInputs, c.GrossOutputs} {
			for _, r := range list {
				if r.Exact != nil {
					return true
				}
			}
		}
	}
	return false
}

// ValidatedProductionCapacity 职责：校验产线并返回由原版精确事实重算的规范能力；使用：生成前规范化额定流量及精确台数；边界：新精确快照强制全量精确字段存在、零容差 Rat.Cmp == 0 且与兼容浮点投影一致，并先核验配方原型成员资格再允许同线回流抵消；纯旧快照按浮点投影容差复核。
// 逻辑流：1. 判定新精确快照或纯旧快照 => 2. 重建原版精确 recipeFact 并校验输入输出物品原型合法性 => 3. 计算精确执行量、台数、功耗与满负荷能力 => 4. 逐项以零中间浮点比对净流、毛流及精确/投影一致性 => 5. 返回规范能力。
func ValidatedProductionCapacity(d *Dataset, p Production) (*ProductionCapacity, error) {
	invalid := func() error {
		return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("配方 %d 的物料流、满负荷能力或精确台数与原版配置不符，请重新量化；增产剂须按未自喷消耗计算，不支持把自定义倍率当作实体能力", p.RecipeID))
	}
	if p.Capacity != nil && p.Capacity.Basis != ProductionCapacityBasisConfiguredFullLoad || !capacityFinitePositive(p.OutputCount) || !capacityFinitePositive(p.ExactMachineCount) || p.MachineCount <= 0 {
		return nil, invalid()
	}
	fact, err := configuredRecipeFactForProduction(d, p)
	if err != nil {
		return nil, invalid()
	}
	// 先核验产线两侧物品均属于该配方合法毛输入/毛输出原型，禁止配方外物品通过输入输出等量抵消绕过检查。
	for _, r := range p.Inputs {
		if fact.grossInputs[r.ItemID] == nil || fact.grossInputs[r.ItemID].Sign() <= 0 {
			return nil, invalid()
		}
	}
	for _, r := range p.Outputs {
		if fact.grossOutputs[r.ItemID] == nil || fact.grossOutputs[r.ItemID].Sign() <= 0 {
			return nil, invalid()
		}
	}

	strictExact := productionHasAnyExact(p)
	var outputRat *big.Rat
	if strictExact {
		if p.OutputExact == nil || p.RunsPerMinuteExact == nil || p.ExactMachineCountExact == nil || p.RoundingMarginExact == nil || p.PowerMWExact == nil {
			return nil, invalid()
		}
		outputRat, err = ratFromExactWithFloat(p.OutputExact, p.OutputCount)
	} else {
		outputRat, err = ratFromFloat(p.OutputCount)
	}
	if err != nil || outputRat.Sign() <= 0 {
		return nil, invalid()
	}

	singleOutput, err := fact.singleMachineNetOutput(p.MainItemID)
	if err != nil {
		return nil, invalid()
	}
	runsRat := ratQuo(outputRat, fact.net[p.MainItemID])
	exactMachines := ratQuo(outputRat, singleOutput)
	marginRat := ratSub(ratInt(int64(p.MachineCount)), exactMachines)
	if marginRat.Sign() < 0 {
		return nil, invalid()
	}
	expectedPower := ratMul(exactMachines, fact.powerPerMachineMW)

	expected, err := fact.buildCapacity(d, p.MainItemID, p.MachineCount, exactMachines)
	if err != nil {
		return nil, invalid()
	}

	if strictExact {
		actualRuns, rErr := ratFromExact(p.RunsPerMinuteExact)
		if rErr != nil || actualRuns.Cmp(runsRat) != 0 {
			return nil, invalid()
		}
		actualExact, eErr := ratFromExact(p.ExactMachineCountExact)
		if eErr != nil || actualExact.Cmp(exactMachines) != 0 {
			return nil, invalid()
		}
		// 兼容下游消费方（normalizeProductionRateBasis）从兼容字段按 OutputCount/OutputPerMachinePerMinute 重算的精确台数投影。
		consumerExactFloat := p.OutputCount / expected.OutputPerMachinePerMinute
		if !exactFloatMatches(p.ExactMachineCount, exactMachines) && (!isFiniteFloat(p.ExactMachineCount) || p.ExactMachineCount != consumerExactFloat) {
			return nil, invalid()
		}
		actualMargin, mErr := ratFromExact(p.RoundingMarginExact)
		if mErr != nil || actualMargin.Cmp(marginRat) != 0 {
			return nil, invalid()
		}
		// 兼容下游消费方（normalizeProductionRateBasis）以 float64(MachineCount) - ExactMachineCount 重算的取整余量（如 1 - 59.0/60.0），同时保留对无损余量 RoundingMarginExact 的零容差核验。
		consumerMarginFloat := float64(p.MachineCount) - p.ExactMachineCount
		if !exactFloatMatches(p.RoundingMargin, marginRat) && (!isFiniteFloat(p.RoundingMargin) || p.RoundingMargin != consumerMarginFloat) {
			return nil, invalid()
		}
		actualPower, pErr := ratFromExactWithFloat(p.PowerMWExact, p.PowerMW)
		if pErr != nil || actualPower.Cmp(expectedPower) != 0 {
			return nil, invalid()
		}
	} else {
		if !capacityNumberMatches(p.ExactMachineCount, ratFloat64(exactMachines)) || !capacityNumberMatches(p.RoundingMargin, ratFloat64(marginRat)) {
			return nil, invalid()
		}
	}

	expectedInputs, expectedOutputs := fact.exactNetFlows(d, runsRat)
	if strictExact {
		// 新精确快照的 Inputs/Outputs 必须已是规范净流，逐侧严格核对（禁止在同线两侧凭空同时放大回流项）。
		if !verifyItemRatesMatch(p.Inputs, expectedInputs, true) || !verifyItemRatesMatch(p.Outputs, expectedOutputs, true) {
			return nil, invalid()
		}
	} else {
		// 纯旧快照保留允许的同配方合法回流抵消兼容路径。
		actualInputs, actualOutputs, okNet := normalizeVerifiedNetRates(p.Inputs, p.Outputs, false)
		if !okNet || !verifyItemRatesMatch(actualInputs, expectedInputs, false) || !verifyItemRatesMatch(actualOutputs, expectedOutputs, false) {
			return nil, invalid()
		}
	}

	actual := p.Capacity
	if actual != nil {
		if !verifyExactScalar(actual.OutputPerMinute, actual.OutputPerMinuteExact, expected.OutputPerMinute, expected.OutputPerMinuteExact, strictExact) ||
			!verifyExactScalar(actual.OutputPerMachinePerMinute, actual.OutputPerMachinePerMinuteExact, expected.OutputPerMachinePerMinute, expected.OutputPerMachinePerMinuteExact, strictExact) ||
			!verifyExactScalar(actual.CyclesPerMinute, actual.CyclesPerMinuteExact, expected.CyclesPerMinute, expected.CyclesPerMinuteExact, strictExact) ||
			!verifyExactScalar(actual.Utilization, actual.UtilizationExact, expected.Utilization, expected.UtilizationExact, strictExact) ||
			!verifyExactScalar(actual.PowerMW, actual.PowerMWExact, expected.PowerMW, expected.PowerMWExact, strictExact) ||
			!verifyItemRatesMatch(actual.Inputs, expected.Inputs, strictExact) ||
			!verifyItemRatesMatch(actual.Outputs, expected.Outputs, strictExact) ||
			!verifyItemRatesMatch(actual.GrossInputs, expected.GrossInputs, strictExact) ||
			!verifyItemRatesMatch(actual.GrossOutputs, expected.GrossOutputs, strictExact) {
			return nil, invalid()
		}
	}
	if !strictExact {
		// 纯旧快照回写重建能力时剥离 Exact 指针，确保下游归一化后仍保持一致的纯旧快照精度身份。
		return stripCapacityExact(expected), nil
	}
	return expected, nil
}

// stripCapacityExact 职责：深拷贝满负荷能力并剥离全部 Exact 字段；使用：ValidatedProductionCapacity 面向纯旧快照返回规范能力；边界：防止旧快照在下游写回 Capacity 后被误判为局部缺损的新精确快照。
func stripCapacityExact(c *ProductionCapacity) *ProductionCapacity {
	if c == nil {
		return nil
	}
	stripRates := func(list []ItemRate) []ItemRate {
		out := make([]ItemRate, len(list))
		for i, r := range list {
			r.Exact = nil
			out[i] = r
		}
		return out
	}
	return &ProductionCapacity{
		Basis:                     c.Basis,
		OutputPerMinute:           c.OutputPerMinute,
		OutputPerMachinePerMinute: c.OutputPerMachinePerMinute,
		CyclesPerMinute:           c.CyclesPerMinute,
		Inputs:                    stripRates(c.Inputs),
		Outputs:                   stripRates(c.Outputs),
		GrossInputs:               stripRates(c.GrossInputs),
		GrossOutputs:              stripRates(c.GrossOutputs),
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
			if r.ItemID <= 0 || !capacityFinitePositive(r.RatePerMinute) {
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
			if r.ItemID <= 0 || !capacityFinitePositive(r.RatePerMinute) {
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
