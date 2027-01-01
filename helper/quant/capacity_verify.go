package quant

// 文件职责：基于与求解器共享的精确配方事实引擎独立复核产线满负荷能力与精确台数；使用：蓝图生成与统计防伪边界；边界：精确字段以零容差 Rat.Cmp 校验，旧无精确字段快照保留浮点投影兼容。

import (
	"fmt"
	"math/big"

	"DysonSphereBox/utils/exact"
)

// VerifyProductionCapacity 职责：独立重算并逐项复核蓝图配置能力；使用：生成端接收量化快照；边界：旧快照可缺少 Capacity，供剂一律不假定未生成的自喷设施。
func VerifyProductionCapacity(d *Dataset, p Production) error {
	_, err := ValidatedProductionFacts(d, p)
	return err
}

// ValidatedProductionCapacity 职责：校验产线并返回由原版精确事实重算的规范能力；使用：兼容既有调用方；边界：委托 ValidatedProductionFacts 保持单一事实来源。
func ValidatedProductionCapacity(d *Dataset, p Production) (*ProductionCapacity, error) {
	facts, err := ValidatedProductionFacts(d, p)
	if err != nil {
		return nil, err
	}
	return facts.Capacity, nil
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

// ValidatedProductionFacts 职责：一次性核验产线并返回完整只读的金融级精确产线事实（运行次数、单机/全线满负荷毛净流、期望毛净流、配方与供剂角色拆账、同线回流与规范能力）；使用：蓝图生成与统计入口；边界：新精确快照强制全量精确字段存在、零容差 Rat.Cmp == 0 且与兼容浮点投影一致；纯旧快照按浮点投影容差复核并剥离返回 Capacity 的 Exact 指针。
// 逻辑流：1. 判定新精确快照或纯旧快照 => 2. 重建原版精确 recipeFact 并校验输入输出物品原型合法性 => 3. 计算精确执行量、台数、余量、利用率、功耗与满负荷能力 => 4. 逐项以零中间浮点比对净流、毛流及精确/投影一致性 => 5. 组装并返回只读 ProductionFacts。
func ValidatedProductionFacts(d *Dataset, p Production) (*ProductionFacts, error) {
	invalid := func() error {
		return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("配方 %d 的物料流、满负荷能力或精确台数与原版配置不符，请重新量化；增产剂须按未自喷消耗计算，不支持把自定义倍率当作实体能力", p.RecipeID))
	}
	strictExact := productionHasAnyExact(p)
	if p.Capacity != nil && p.Capacity.Basis != ProductionCapacityBasisConfiguredFullLoad || p.MachineCount <= 0 {
		return nil, invalid()
	}
	if strictExact {
		if !isFiniteFloat(p.OutputCount) || p.OutputCount < 0 || !isFiniteFloat(p.ExactMachineCount) || p.ExactMachineCount < 0 {
			return nil, invalid()
		}
	} else if !capacityFinitePositive(p.OutputCount) || !capacityFinitePositive(p.ExactMachineCount) {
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
	if strictExact {
		expectedCount, cErr := ceilMachineCount(exactMachines)
		if cErr != nil || p.MachineCount != expectedCount {
			return nil, invalid()
		}
	}
	countRat := ratInt(int64(p.MachineCount))
	marginRat := ratSub(countRat, exactMachines)
	if marginRat.Sign() < 0 {
		return nil, invalid()
	}
	utilization := ratQuo(exactMachines, countRat)
	expectedPower := ratMul(exactMachines, fact.powerPerMachineMW)
	fullOutput := ratMul(singleOutput, countRat)
	fullPower := ratMul(fact.powerPerMachineMW, countRat)

	expected, err := fact.buildCapacity(d, p.MainItemID, p.MachineCount, exactMachines)
	if err != nil {
		return nil, invalid()
	}

	if strictExact {
		actualRuns, rErr := ratFromExact(p.RunsPerMinuteExact)
		if rErr != nil || actualRuns.Cmp(runsRat) != 0 {
			return nil, invalid()
		}
		actualExact, eErr := ratFromExactWithFloat(p.ExactMachineCountExact, p.ExactMachineCount)
		if eErr != nil || actualExact.Cmp(exactMachines) != 0 {
			return nil, invalid()
		}
		actualMargin, mErr := ratFromExactWithFloat(p.RoundingMarginExact, p.RoundingMargin)
		if mErr != nil || actualMargin.Cmp(marginRat) != 0 {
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
	var netInMap, netOutMap map[int]*big.Rat
	if strictExact {
		// 新精确快照的 Inputs/Outputs 必须已是规范净流，逐侧严格核对（禁止在同线两侧凭空同时放大回流项）。
		if !verifyItemRatesMatch(p.Inputs, expectedInputs, true) || !verifyItemRatesMatch(p.Outputs, expectedOutputs, true) {
			return nil, invalid()
		}
		netInMap, netOutMap = netMapsFromFact(fact.net, runsRat)
	} else {
		// 纯旧快照保留允许的同配方合法回流抵消兼容路径，并用核验通过的净流作为跨节点精确账，与流图边总量严格一致。
		actualInputs, actualOutputs, okNet := normalizeVerifiedNetRates(p.Inputs, p.Outputs, false)
		if !okNet || !verifyItemRatesMatch(actualInputs, expectedInputs, false) || !verifyItemRatesMatch(actualOutputs, expectedOutputs, false) {
			return nil, invalid()
		}
		netInMap = itemRatesToRatMap(actualInputs)
		netOutMap = itemRatesToRatMap(actualOutputs)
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

	outCapacity := expected
	if !strictExact {
		// 纯旧快照回写重建能力时剥离 Exact 指针，确保下游归一化后仍保持一致的纯旧快照精度身份。
		outCapacity = stripCapacityExact(expected)
	}

	fullRuns := ratMul(fact.runsPerMachinePerMinute, countRat)
	cfgNetIn, cfgNetOut := netMapsFromFact(fact.net, fullRuns)
	expGrossIn := scaleRatMap(fact.grossInputs, runsRat)
	expGrossOut := scaleRatMap(fact.grossOutputs, runsRat)
	expRecycle := map[int]*big.Rat{}
	for id, outV := range expGrossOut {
		if inV := expGrossIn[id]; exact.IsPositive(inV) && exact.IsPositive(outV) {
			expRecycle[id] = exact.Min(inV, outV)
		}
	}

	return &ProductionFacts{
		RecipeID:                  p.RecipeID,
		MainItemID:                p.MainItemID,
		MachineID:                 p.MachineID,
		MachineCount:              p.MachineCount,
		StrictExact:               strictExact,
		SprayItemID:               fact.sprayItemID,
		RunsPerMinute:             exact.Clone(runsRat),
		CyclesPerMinute:           exact.Clone(fact.runsPerMachinePerMinute),
		ExactMachineCount:         exact.Clone(exactMachines),
		RoundingMargin:            exact.Clone(marginRat),
		Utilization:               exact.Clone(utilization),
		OutputPerMinute:           exact.Clone(outputRat),
		FullOutputPerMinute:       exact.Clone(fullOutput),
		SingleMachineOutput:       exact.Clone(singleOutput),
		PowerMW:                   exact.Clone(expectedPower),
		FullPowerMW:               exact.Clone(fullPower),
		PowerPerMachineMW:         exact.Clone(fact.powerPerMachineMW),
		PowerMultiplier:           exact.Clone(fact.powerMultiplier),
		RecipeInputPerRun:         cloneRatMap(fact.recipeInputsPerRun),
		SprayInputPerRun:          exact.Clone(fact.sprayInputPerRun),
		GrossInputPerRun:          cloneRatMap(fact.grossInputs),
		GrossOutputPerRun:         cloneRatMap(fact.grossOutputs),
		NetPerRun:                 cloneRatMap(fact.net),
		ExpectedNetInputs:         netInMap,
		ExpectedNetOutputs:        netOutMap,
		ExpectedGrossInputs:       expGrossIn,
		ExpectedGrossOutputs:      expGrossOut,
		ExpectedRecipeInputs:      scaleRatMap(fact.recipeInputsPerRun, runsRat),
		ExpectedSprayInput:        exact.Mul(fact.sprayInputPerRun, runsRat),
		ExpectedLocalRecycle:      expRecycle,
		ConfiguredNetInputs:       cfgNetIn,
		ConfiguredNetOutputs:      cfgNetOut,
		ConfiguredGrossInputs:     scaleRatMap(fact.grossInputs, fullRuns),
		ConfiguredGrossOutputs:    scaleRatMap(fact.grossOutputs, fullRuns),
		ConfiguredRecipeInputs:    scaleRatMap(fact.recipeInputsPerRun, fullRuns),
		ConfiguredSprayInput:      exact.Mul(fact.sprayInputPerRun, fullRuns),
		SingleMachineGrossInputs:  scaleRatMap(fact.grossInputs, fact.runsPerMachinePerMinute),
		SingleMachineGrossOutputs: scaleRatMap(fact.grossOutputs, fact.runsPerMachinePerMinute),
		SingleMachineRecipeInputs: scaleRatMap(fact.recipeInputsPerRun, fact.runsPerMachinePerMinute),
		SingleMachineSprayInput:   exact.Mul(fact.sprayInputPerRun, fact.runsPerMachinePerMinute),
		Capacity:                  outCapacity,
	}, nil
}

// netMapsFromFact 职责：把单次净物料映射按执行速率拆分为正值净输入与正值净输出映射；使用：ValidatedProductionFacts；边界：不修改原映射。
func netMapsFromFact(net map[int]*big.Rat, runs *big.Rat) (map[int]*big.Rat, map[int]*big.Rat) {
	inMap, outMap := map[int]*big.Rat{}, map[int]*big.Rat{}
	for id, perRun := range net {
		if perRun == nil || perRun.Sign() == 0 {
			continue
		}
		v := exact.Mul(perRun, runs)
		if v.Sign() < 0 {
			inMap[id] = exact.Neg(v)
		} else if v.Sign() > 0 {
			outMap[id] = v
		}
	}
	return inMap, outMap
}

// itemRatesToRatMap 职责：把已验证的 ItemRate 列表转为精确有理数映射；使用：纯旧快照构建 ProductionFacts 净流表；边界：优先读 Exact，否则解析有限浮点。
func itemRatesToRatMap(list []ItemRate) map[int]*big.Rat {
	out := make(map[int]*big.Rat, len(list))
	for _, r := range list {
		if v, err := parseExactNumberInput(r.Exact, r.RatePerMinute); err == nil && v.Sign() > 0 {
			out[r.ItemID] = exact.Add(out[r.ItemID], v)
		}
	}
	return out
}
