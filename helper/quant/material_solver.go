package quant

// 文件职责：建立统一配方级精确物料守恒模型并调用有理数两阶段单纯形求解；使用：Solve 主入口；边界：零中间浮点运算，支持目标逆推、定量原输入、限量配额、锁定台数、副产物消化与同物品多配方油氢闭环。
// 逻辑流：1. 解析校验目标、定量供给、锁定产线与扩展配方 => 2. 沿毛输入展开活跃配方与物品闭包 => 3. 代入固定量并构建精确 LP 矩阵与成本 => 4. 执行全有理数单纯形与次级最优面去空转 => 5. 逐物品精确回代守恒并拆分派生交付与持续剩余。

import (
	"context"
	"fmt"
	"math/big"
)

// solveMaterialsExact 职责：执行全链路精确有理数配方级物料求解；使用：Solve 主流程；边界：所有守恒、配额、锁定、消化与多配方闭环均通过无损有理数验证。
func solveMaterialsExact(ctx context.Context, d *Dataset, req Request) (*solvedMaterialPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
	}
	drivers, err := parseMaterialDrivers(d, req)
	if err != nil {
		return nil, err
	}
	closure, err := expandMaterialDrivers(ctx, d, req, drivers)
	if err != nil {
		return nil, err
	}
	settings, explicitTargetOrder, explicitDemands := drivers.settings, drivers.explicitTargetOrder, drivers.explicitDemands
	pinnedRecipes, fixedSupplies := drivers.pinnedRecipes, drivers.fixedSupplies
	zeroSurplusItems, deliverableItems := drivers.zeroSurplusItems, drivers.deliverableItems
	naturalLines, activeRecipes, recipeMainItem := closure.naturalLines, closure.activeRecipes, closure.recipeMainItem
	unsupportedExternal, expandableRecipes := closure.unsupportedExternal, closure.expandableRecipes
	selectedDeliveries, itemOrder, allRecipeOrder := closure.selectedDeliveries, closure.itemOrder, closure.allRecipeOrder
	lpDemands := explicitDemands

	// 8. 分配自由 LP 决策变量与固定代入常量。
	fixedRuns := map[int]*big.Rat{}
	fixedExt := map[int]*big.Rat{}
	fixedPrimaryCost := ratZero()
	for _, rIdx := range allRecipeOrder {
		if pin, ok := pinnedRecipes[rIdx]; ok {
			fixedRuns[rIdx] = ratClone(pin.runs)
			unitCost, cErr := activeRecipes[rIdx].costPerRun(d, req.Scheme, settings)
			if cErr != nil {
				return nil, cErr
			}
			fixedPrimaryCost = ratAdd(fixedPrimaryCost, ratMul(unitCost, pin.runs))
			if !ratBitLenOk(fixedPrimaryCost) {
				return nil, qerror("Q_E_BAD_REQUEST", "固定产线累计成本位宽超出限制")
			}
		}
	}
	for _, id := range itemOrder {
		if fs, ok := fixedSupplies[id]; ok && fs.mode == "exact" {
			fixedExt[id] = ratClone(fs.rate)
		}
	}

	colRecipe := map[int]int{}
	colExt := map[int]int{}
	colSurplus := map[int]int{}
	primaryCost := []*big.Rat{}
	secondaryCost := []*big.Rat{}

	for _, rIdx := range allRecipeOrder {
		if _, isFixed := fixedRuns[rIdx]; isFixed {
			continue
		}
		// 仅由已有产线引入、未被用户选作新增配方的产线保持固定既有产能，不自动赋予自由扩建列。
		if _, hasNat := naturalLines[rIdx]; hasNat && !expandableRecipes[rIdx] {
			continue
		}
		unitCost, cErr := activeRecipes[rIdx].costPerRun(d, req.Scheme, settings)
		if cErr != nil {
			return nil, cErr
		}
		colRecipe[rIdx] = len(primaryCost)
		primaryCost = append(primaryCost, unitCost)
		secondaryCost = append(secondaryCost, ratOne())
	}
	cappedItems := []int{}
	for _, id := range itemOrder {
		if _, isFixed := fixedExt[id]; isFixed {
			continue
		}
		name := d.ByID[id].Name
		if fs, hasFS := fixedSupplies[id]; hasFS {
			// cap 模式覆盖 ExternalOnly 与 MineralizeList；配额为 0 时不建外供列。
			if fs.mode == "cap" && fs.rate.Sign() > 0 {
				colExt[id] = len(primaryCost)
				primaryCost = append(primaryCost, ratZero())
				secondaryCost = append(secondaryCost, ratOne())
				cappedItems = append(cappedItems, id)
			}
			continue
		}
		if drivers.directResources[id] || d.ExternalOnly[name] || settings.MineralizeList[name] || unsupportedExternal[id] != "" {
			colExt[id] = len(primaryCost)
			primaryCost = append(primaryCost, ratZero())
			secondaryCost = append(secondaryCost, ratOne())
		}
	}
	overflowCosts := map[int]*big.Rat{}
	for _, id := range itemOrder {
		// 仅对未声明交付的持续剩余物料收取溢出惩罚；可派生交付产物直接作为交付出货，不计入余料惩罚。
		if zeroSurplusItems[id] || deliverableItems[id] {
			continue
		}
		ov, oErr := itemOverflowCost(req.Scheme, d.ByID[id].Name)
		if oErr != nil {
			return nil, oErr
		}
		if ov.Sign() != 0 {
			overflowCosts[id] = ov
			colSurplus[id] = len(primaryCost)
			primaryCost = append(primaryCost, ov)
			secondaryCost = append(secondaryCost, ratZero())
		}
	}

	varCount := len(primaryCost)
	constraints := make([]exactLPConstraint, 0, len(itemOrder)+len(cappedItems))
	itemRowCount := 0
	for _, id := range itemOrder {
		coeffs := make([]*big.Rat, varCount)
		for j := 0; j < varCount; j++ {
			coeffs[j] = ratZero()
		}
		// 守恒式：sum(N_ik * r_k) + e_i - w_i = d_i
		// 移项代入固定列与已有产线预置下界：sum_free(N_ik * r_k) + e_i_free [- w_i] {== | >=} d_i - sum_fixed(N_ik * r_k) - sum_nat(N_ik * r_nat) - e_i_fixed
		rhs := ratClone(lpDemands[id])
		for _, rIdx := range allRecipeOrder {
			netCoeff := activeRecipes[rIdx].net[id]
			if netCoeff == nil || netCoeff.Sign() == 0 {
				continue
			}
			if fixedR, isFixed := fixedRuns[rIdx]; isFixed {
				rhs = ratSub(rhs, ratMul(netCoeff, fixedR))
			} else {
				if nat, hasNat := naturalLines[rIdx]; hasNat {
					rhs = ratSub(rhs, ratMul(netCoeff, nat.runs))
				}
				if cIdx, hasFree := colRecipe[rIdx]; hasFree {
					coeffs[cIdx] = ratClone(netCoeff)
				}
			}
		}
		if fixedE, isFixed := fixedExt[id]; isFixed {
			rhs = ratSub(rhs, fixedE)
		} else if cIdx, hasExt := colExt[id]; hasExt {
			coeffs[cIdx] = ratOne()
		}
		sense := senseGE
		if zeroSurplusItems[id] {
			sense = senseEQ
		} else if sIdx, hasSurplusCol := colSurplus[id]; hasSurplusCol {
			coeffs[sIdx] = ratInt(-1)
			sense = senseEQ
		}
		rowLabel := fmt.Sprintf("物品 %s(%d) 物料平衡", d.ByID[id].Name, id)
		if zeroSurplusItems[id] {
			rowLabel = fmt.Sprintf("物品 %s(%d) 零剩余消耗约束", d.ByID[id].Name, id)
		} else if fs, ok := fixedSupplies[id]; ok && fs.mode == "exact" {
			rowLabel = fmt.Sprintf("定量原输入 %s(%d) 物料平衡", d.ByID[id].Name, id)
		}
		constraints = append(constraints, exactLPConstraint{
			name:   rowLabel,
			coeffs: coeffs,
			sense:  sense,
			rhs:    rhs,
		})
		itemRowCount++
	}
	// 配额上界行：e_i <= cap_i。
	for _, id := range cappedItems {
		coeffs := make([]*big.Rat, varCount)
		for j := 0; j < varCount; j++ {
			coeffs[j] = ratZero()
		}
		coeffs[colExt[id]] = ratOne()
		constraints = append(constraints, exactLPConstraint{
			name:   fmt.Sprintf("物品 %s(%d) 外供配额上限", d.ByID[id].Name, id),
			coeffs: coeffs,
			sense:  senseLE,
			rhs:    ratClone(fixedSupplies[id].rate),
		})
	}

	// 9. 执行全有理数两阶段单纯形求解。
	lpRes, err := solveExactLP(ctx, exactLPSpec{
		varCount:      varCount,
		constraints:   constraints,
		primaryCost:   primaryCost,
		secondaryCost: secondaryCost,
		sizeDiag:      fmt.Sprintf("物品约束 %d 行，配额上界 %d 行，决策变量 %d 列", itemRowCount, len(cappedItems), varCount),
	})
	if err != nil {
		return nil, err
	}

	// 10. 还原各配方精确执行速率与外供量（已有产线预置执行量叠加可选的自由增建量，确保守恒账闭合）。
	runs := map[int]*big.Rat{}
	activeRunOrder := []int{}
	for _, rIdx := range allRecipeOrder {
		var val *big.Rat
		if fixedR, isFixed := fixedRuns[rIdx]; isFixed {
			val = ratClone(fixedR)
		} else {
			val = ratZero()
			if cIdx, hasFree := colRecipe[rIdx]; hasFree {
				val = ratAdd(val, lpRes.values[cIdx])
			}
			if nat, hasNat := naturalLines[rIdx]; hasNat {
				val = ratAdd(val, nat.runs)
			}
		}
		if val.Sign() < 0 {
			return nil, qerror("Q_E_INFEASIBLE", fmt.Sprintf("配方 %d 出现负执行量", activeRecipes[rIdx].recipe.ID))
		}
		if val.Sign() > 0 {
			if req.recipeUnlocked != nil && !req.recipeUnlocked(activeRecipes[rIdx].recipe.ID) {
				return nil, qerror("Q_E_RECIPE_LOCKED", fmt.Sprintf("当前存档尚未解锁「%s」配方", activeRecipes[rIdx].recipe.Name))
			}
			runs[rIdx] = val
			activeRunOrder = append(activeRunOrder, rIdx)
		}
	}
	rawInputs := map[int]*big.Rat{}
	for _, id := range itemOrder {
		var val *big.Rat
		if fixedE, isFixed := fixedExt[id]; isFixed {
			val = ratClone(fixedE)
		} else if cIdx, hasExt := colExt[id]; hasExt {
			val = ratClone(lpRes.values[cIdx])
		} else {
			val = ratZero()
		}
		if val.Sign() < 0 {
			return nil, qerror("Q_E_INFEASIBLE", fmt.Sprintf("物品 %s 出现负外供", d.ByID[id].Name))
		}
		if val.Sign() > 0 {
			rawInputs[id] = val
		}
	}

	// 11. 独立精确回代全部物品守恒，拆分派生交付 y_i 与持续剩余 w_i（禁止用进口制造派生交付）。
	derivedDeliveries := map[int]*big.Rat{}
	leftovers := map[int]*big.Rat{}
	for _, id := range itemOrder {
		localNet := ratZero()
		for _, rIdx := range activeRunOrder {
			if netC := activeRecipes[rIdx].net[id]; netC != nil && netC.Sign() != 0 {
				localNet = ratAdd(localNet, ratMul(netC, runs[rIdx]))
			}
		}
		imported := ratClone(rawInputs[id])
		demanded := ratClone(lpDemands[id])
		remaining := ratSub(ratAdd(localNet, imported), demanded)
		if remaining.Sign() < 0 {
			return nil, qerror("Q_E_INFEASIBLE", fmt.Sprintf("物料平衡回代缺少 %s %s/min", d.ByID[id].Name, ratNeg(remaining).RatString()))
		}
		if zeroSurplusItems[id] && remaining.Sign() != 0 {
			return nil, qerror("Q_E_INFEASIBLE", fmt.Sprintf("物品 %s 未满足零剩余约束，残余 %s/min", d.ByID[id].Name, remaining.RatString()))
		}
		if remaining.Sign() > 0 {
			// 回代后只允许本地正净产物进入余量交付，进口与显式需求继续独立核算。
			isExactSupply := fixedSupplies[id].mode == "exact"
			if deliverableItems[id] && !isExactSupply && localNet.Sign() > 0 && imported.Sign() == 0 {
				derivedDeliveries[id] = remaining
			} else {
				leftovers[id] = remaining
			}
		}
	}

	totalLPCost := ratAdd(fixedPrimaryCost, lpRes.primaryObj)
	if !ratBitLenOk(totalLPCost) {
		return nil, qerror("Q_E_BAD_REQUEST", "求解总成本位宽超出限制")
	}

	// 12. 构造包含完整无损精确值的规范请求指纹载荷（确保 15 与 15.0000000000000000001 指纹不同）。
	req.DeliverItemIDs = selectedDeliveries
	canonicalPayload := buildCanonicalRequestFingerprint(d, req, settings, explicitTargetOrder, explicitDemands, fixedSupplies, pinnedRecipes)

	return &solvedMaterialPlan{
		settings:                settings,
		drivers:                 drivers,
		recipeOrder:             activeRunOrder,
		facts:                   activeRecipes,
		recipeMainItem:          recipeMainItem,
		runs:                    runs,
		itemOrder:               itemOrder,
		rawInputs:               rawInputs,
		unsupportedFactory:      unsupportedExternal,
		explicitTargetOrder:     explicitTargetOrder,
		explicitDemands:         explicitDemands,
		deliverItemIDs:          selectedDeliveries,
		derivedDeliveries:       derivedDeliveries,
		leftovers:               leftovers,
		lpCost:                  totalLPCost,
		canonicalRequestPayload: canonicalPayload,
	}, nil
}
