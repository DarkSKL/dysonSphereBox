package quant

// 文件职责：校验量化输入、编排全链路精确求解并生成产线桥梁、守恒流图、联产收支、统计与冷启动告警；使用：factory Solve 和对拍；边界：零中间浮点运算，最多 5 秒，失败不返回部分结果。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
)

// MachineKind 职责：按原型返回参考机器类型和等级；使用：量化到生成桥梁；边界：不支持的设施返回 -1，不伪造可生成产线。
func MachineKind(id int) (int, int) {
	groups := [][]int{{2302, 2315, 2319}, {2303, 2304, 2305, 2318}, {2308}, {2309, 2317}, {2310}, {2901, 2902}}
	for typ, group := range groups {
		for lv, value := range group {
			if value == id {
				return typ + 1, lv + 1
			}
		}
	}
	return -1, 0
}

// Solve 职责：执行有界金融级精确量化；使用：工作区目标、定量原输入、锁定产线及扩展请求；边界：最多 5 秒，失败不返回部分结果。
// 逻辑流：1. 加载原版数据集并校验混合驱动入参 => 2. 执行配方级全有理数 LP 求解 => 3. 经统一 recipeFact 构造产线与满负荷能力 => 4. 合并最终交付、外供与持续剩余 => 5. 生成精确流图、联产账、统计与冷启动告警。
func Solve(parent context.Context, req Request) (Result, error) {
	out := Result{
		Targets:              []Target{},
		DerivedTargetItemIDs: []int{},
		DerivedTargets:       []DerivedTarget{},
		Productions:          []Production{},
		RawInputs:            []ItemRate{},
		ExternalInputItemIDs: []int{},
		Leftovers:            []ItemRate{},
		Byproducts:           []ByproductBalance{},
		KeyItems:             []int{},
		Warnings:             []string{},
		Amounts:              map[string]float64{},
	}
	ctx, cancel := context.WithTimeout(parent, materialSolveTimeout)
	defer cancel()
	d, err := LoadDataset(req.Dataset)
	if err != nil {
		return out, err
	}
	if req.recipeUnlocked != nil {
		req.Scheme.ItemRecipeChoices = req.unlockedChoices(d)
	}
	solved, err := solveMaterialsExact(ctx, d, req)
	if err != nil {
		return out, err
	}
	if ctx.Err() != nil {
		return out, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
	}

	if len(req.byproductProducts) > 0 && len(solved.leftovers) > 0 {
		out.ByproductTargets = solved.useByproductProducts(ctx, d, req)
		if len(out.ByproductTargets) > 0 {
			solved.canonicalRequestPayload = struct {
				Order            any
				ByproductTargets []Target
			}{solved.canonicalRequestPayload, out.ByproductTargets}
		}
	}
	out.Dataset = d.Info.Key
	out.DataVersion = d.Info.DataVersion
	out.GameVersion = d.Info.GameVersion
	out.LPCost = ratFloat64(solved.lpCost)
	out.LPCostExact = exactFromRat(solved.lpCost)

	canonicalBytes, err := json.Marshal(solved.canonicalRequestPayload)
	if err != nil {
		return out, qerror("Q_E_BAD_REQUEST", "配置包含非有限值")
	}
	sum := sha256.Sum256(canonicalBytes)
	out.PlanID = hex.EncodeToString(sum[:16])
	out.DeliverItemIDs = solved.deliverItemIDs

	// 1. 组装制造产线并累计精确功耗与兼容 Amounts。
	totalPower := ratZero()
	itemTotals := map[int]*big.Rat{}
	activeRunFacts := make([]*recipeFact, 0, len(solved.recipeOrder))
	selfWarning := false
	for _, rIdx := range solved.recipeOrder {
		fact := solved.facts[rIdx]
		runs := solved.runs[rIdx]
		if *solved.settings.ProliferateItself && fact.scheme.ProductionMode > 0 && fact.scheme.IncreasePoints > 0 && !selfWarning {
			out.Warnings = append(out.Warnings, "当前蓝图未生成增产剂自喷设施；已忽略自喷节省假设，内产与外供增产剂均按未自喷消耗计算，不要求预喷增产剂")
			selfWarning = true
		}
		mainID := solved.recipeMainItem[rIdx]
		if mainID == 0 {
			for _, rid := range fact.recipe.Results {
				if v := fact.net[rid]; v != nil && v.Sign() > 0 {
					mainID = rid
					break
				}
			}
		}
		p, powerExact, pErr := fact.buildProduction(d, mainID, runs)
		if pErr != nil {
			return Result{}, pErr
		}
		out.Productions = append(out.Productions, p)
		out.MachineCount += p.MachineCount
		totalPower = ratAdd(totalPower, powerExact)
		activeRunFacts = append(activeRunFacts, fact)
		// Amounts 兼容口径：累加各主产物净产出（同物品多配方时合并为该物品总净产出）。
		if v := fact.net[mainID]; v != nil && v.Sign() > 0 {
			itemTotals[mainID] = ratAdd(itemTotals[mainID], ratMul(v, runs))
		}
	}
	out.PowerMW = ratFloat64(totalPower)
	out.PowerMWExact = exactFromRat(totalPower)
	out.KeyItems = detectCycleKeyItems(d, activeRunFacts)

	// 2. 组装实际外供与去重的显式外供标识。
	externalSet := map[int]bool{}
	for _, id := range solved.itemOrder {
		rate := solved.rawInputs[id]
		if rate == nil || rate.Sign() <= 0 {
			continue
		}
		name := d.ByID[id].Name
		out.RawInputs = append(out.RawInputs, itemRateFromRat(d, id, rate))
		itemTotals[id] = ratAdd(itemTotals[id], rate)
		if !solved.drivers.directResources[id] && solved.unsupportedFactory[id] == "" && (!d.ExternalOnly[name] || solved.settings.MineralizeList[name]) {
			if !externalSet[id] {
				externalSet[id] = true
				out.ExternalInputItemIDs = append(out.ExternalInputItemIDs, id)
			}
		}
		if facName := solved.unsupportedFactory[id]; facName != "" {
			out.UnsupportedInputs = append(out.UnsupportedInputs, out.RawInputs[len(out.RawInputs)-1])
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s 的设施 %s 不在六类可生成制造设备中，需外部供应；其功耗未计入制造功耗", name, facName))
		}
	}
	sort.Ints(out.ExternalInputItemIDs)
	for _, id := range solved.itemOrder {
		if total := itemTotals[id]; total != nil && total.Sign() > 0 {
			out.Amounts[d.ByID[id].Name] = ratFloat64(total)
		}
	}

	// 3. 组装最终合并 Targets 与 DerivedTargets（顺序稳定：原显式目标顺序在前，纯派生交付按物品 ID 升序在后）。
	seenTarget := map[int]bool{}
	targetOrder := make([]int, 0, len(solved.explicitTargetOrder)+len(solved.derivedDeliveries))
	for _, id := range solved.explicitTargetOrder {
		if !seenTarget[id] {
			seenTarget[id] = true
			targetOrder = append(targetOrder, id)
		}
	}
	derivedIDs := make([]int, 0, len(solved.derivedDeliveries))
	for id, rate := range solved.derivedDeliveries {
		if rate != nil && rate.Sign() > 0 {
			derivedIDs = append(derivedIDs, id)
		}
	}
	sort.Ints(derivedIDs)
	for _, id := range derivedIDs {
		rate := solved.derivedDeliveries[id]
		out.DerivedTargetItemIDs = append(out.DerivedTargetItemIDs, id)
		out.DerivedTargets = append(out.DerivedTargets, DerivedTarget{
			ItemID:        id,
			Name:          d.ByID[id].Name,
			RatePerMinute: ratFloat64(rate),
			Exact:         exactFromRat(rate),
		})
		if !seenTarget[id] {
			seenTarget[id] = true
			targetOrder = append(targetOrder, id)
		}
	}
	for _, id := range targetOrder {
		total := ratAdd(solved.explicitDemands[id], solved.derivedDeliveries[id])
		if total.Sign() <= 0 {
			continue
		}
		exact := exactFromRat(total)
		out.Targets = append(out.Targets, Target{
			ItemID:        id,
			RatePerMinute: ratFloat64(total),
			RateExact:     total.RatString(),
			Exact:         exact,
		})
	}

	// 余料加工是独立增量，即使与原订单同物品，也必须单列供施工拆分与交付验收。
	out.Targets = append(out.Targets, out.ByproductTargets...)

	// 4. 组装持续剩余副产物（保留所有精确正余量，不按 1e-8 截断）。
	for _, id := range solved.itemOrder {
		if rate := solved.leftovers[id]; rate != nil && rate.Sign() > 0 {
			out.Leftovers = append(out.Leftovers, itemRateFromRat(d, id, rate))
		}
	}

	// 5. 先归属目标，再构建精确规范流图、联产平衡、统计报告与告警。
	attributeTargets(&out)
	if ctx.Err() != nil {
		return Result{}, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
	}
	flowGraph, err := BuildFlowGraphContext(ctx, out)
	if err != nil {
		return Result{}, err
	}
	out.FlowGraph = &flowGraph
	out.Byproducts = byproductBalances(d, out)
	out.Statistics, err = BuildStatistics(out)
	if err != nil {
		return Result{}, qerror("Q_E_STATISTICS", err.Error())
	}
	out.Warnings = append(out.Warnings, coldStartWarnings(d, activeRunFacts, out.RawInputs)...)
	for _, balance := range out.Byproducts {
		hasSurplus := balance.SurplusPerMinute > 0
		if balance.SurplusExact != nil {
			if r, rErr := ratFromExact(balance.SurplusExact); rErr == nil {
				hasSurplus = r.Sign() > 0
			}
		}
		if hasSurplus {
			surplusText := fmt.Sprintf("%.6g", balance.SurplusPerMinute)
			if balance.SurplusExact != nil {
				if balance.SurplusExact.Decimal != "" && balance.SurplusExact.Decimal != "0" {
					surplusText = balance.SurplusExact.Decimal
				} else if balance.SurplusExact.Numerator != "" && balance.SurplusExact.Denominator != "" {
					surplusText = balance.SurplusExact.Numerator + "/" + balance.SurplusExact.Denominator
				}
			}
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s 持续过剩 %s/min：已优先分配内部需求，剩余需从副产物出口持续外运或消耗；出口或缓存装满会阻塞同配方的其他产物", balance.Name, surplusText))
		}
	}
	if err := validateResultDTO(out); err != nil {
		return Result{}, err
	}
	return out, nil
}

// attributeTargets 职责：沿物料流反向追溯每个目标依赖的产线；使用：Solve 末尾；边界：只读产线 Inputs/Outputs，循环由 visited 截断。
func attributeTargets(out *Result) {
	producers := map[int][]int{}
	for i, p := range out.Productions {
		out.Productions[i].TargetItemIDs = []int{}
		for _, v := range p.Outputs {
			producers[v.ItemID] = append(producers[v.ItemID], i)
		}
	}
	seen := map[int]bool{}
	for _, target := range out.Targets {
		if seen[target.ItemID] {
			continue
		}
		seen[target.ItemID] = true
		visited := map[int]bool{}
		queue := append([]int{}, producers[target.ItemID]...)
		for len(queue) > 0 {
			index := queue[0]
			queue = queue[1:]
			if visited[index] {
				continue
			}
			visited[index] = true
			out.Productions[index].TargetItemIDs = append(out.Productions[index].TargetItemIDs, target.ItemID)
			for _, v := range out.Productions[index].Inputs {
				queue = append(queue, producers[v.ItemID]...)
			}
		}
	}
}

// blueprintMode 职责：转换人工喷涂为游戏参数枚举；使用：量化桥梁；边界：无喷涂为 -1，额外产出为 0，加速为 1。
func blueprintMode(mode int) int {
	if mode == 0 {
		return -1
	}
	if mode == 1 || mode == 3 {
		return 1
	}
	return 0
}
