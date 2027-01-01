package quant

// 文件职责：把可选加工和补料表达成配方执行量与可变外供列。使用：候选和正式加工同一求解路径。边界：已锁定配方不可增建，辅料不能抵消原余料的占用。

import (
	"context"
	"maps"
	"math/big"
	"slices"
)

// byproductColumn 表示单次执行的净物料系数和成本。使用：余料约束和精确回代。边界：fact 为空时仅表示该物品的外供。
type byproductColumn struct {
	itemID int
	fact   *recipeFact
	net    map[int]*big.Rat
	cost   *big.Rat
}

// selectedMaterialFact 读取玩家当前选中的配方。使用：余料加工和地面原矿下界共用。边界：可直采、明确外供和无制造配方的原料返回空，配置无效则报错。
func (req Request) selectedMaterialFact(d *Dataset, s Settings, direct map[int]bool, id int) (*recipeFact, error) {
	name := d.ByID[id].Name
	if direct[id] || s.MineralizeList[name] || d.ExternalOnly[name] {
		return nil, nil
	}
	choices := d.Choices[name]
	choice := req.Scheme.ItemRecipeChoices[name]
	if choice == 0 {
		choice = 1
	}
	if choice < 1 || choice > len(choices) {
		return nil, qerror("Q_E_NO_RECIPE", name+"没有可用的指定配方")
	}
	idx := choices[choice-1]
	fact, err := buildRecipeFact(d, idx, recipeSchemeAt(req.Scheme, idx), s)
	if err != nil {
		return nil, err
	}
	if fact.net[id] == nil || fact.net[id].Sign() <= 0 {
		return nil, qerror("Q_E_NO_RECIPE", name+"没有可用的正净产出")
	}
	return fact, nil
}

// byproductColumns 展开直接耗余料的成品及辅料生产者。使用：增量 LP 建列。边界：同一配方只建一列，联产不同主物品不重复计机。
// 逻辑流：1. 确认成品确有直耗 => 2. 沿净输入依次补料 => 3. 保留允许的外供或本地配方。
func (plan *solvedMaterialPlan) byproductColumns(d *Dataset, req Request, id int, available map[int]*big.Rat) []byproductColumn {
	seenRecipe, seenItem := map[int]bool{}, map[int]bool{}
	columns := []byproductColumn{}
	queue := []int{id}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		if seenItem[item] {
			continue
		}
		seenItem[item] = true
		supply := plan.drivers.fixedSupplies[item]
		if supply.mode == "exact" {
			continue
		}
		fact, err := req.selectedMaterialFact(d, plan.settings, plan.drivers.directResources, item)
		if item != id && (supply.mode == "cap" && supply.rate.Cmp(ratClone(plan.rawInputs[item])) > 0 || supply.mode == "" && err == nil && fact == nil) {
			columns = append(columns, byproductColumn{itemID: item, net: map[int]*big.Rat{item: ratOne()}, cost: ratZero()})
		}
		if err != nil || fact == nil || fact.unsupportedFactory || seenRecipe[fact.recipeIndex] {
			continue
		}
		if _, pinned := plan.drivers.pinnedRecipes[fact.recipeIndex]; pinned || req.recipeUnlocked != nil && !req.recipeUnlocked(fact.recipe.ID) {
			continue
		}
		if old := plan.facts[fact.recipeIndex]; old != nil && old.scheme != fact.scheme {
			continue
		}
		seenRecipe[fact.recipeIndex] = true
		usesAvailable := false
		for _, input := range slices.Sorted(maps.Keys(fact.net)) {
			if fact.net[input].Sign() >= 0 {
				continue
			}
			if remaining := available[input]; remaining != nil {
				if item == id && remaining.Sign() <= 0 {
					return nil
				}
				usesAvailable = true
			} else if req.onlySurplusInputs {
				return nil
			} else {
				queue = append(queue, input)
			}
		}
		if item == id && !usesAvailable {
			return nil
		}
		cost, err := fact.costPerRun(d, req.Scheme, plan.settings)
		if err != nil {
			return nil
		}
		columns = append(columns, byproductColumn{itemID: item, fact: fact, net: fact.net, cost: cost})
	}
	return columns
}

// solveByproductColumns 联立净投入、主单余料和外供配额。使用：固定首列为成品工序，最大化其运行量后在最优面上最小化制造与溢出成本。
// 边界：成品自身联产不为本轮补料。已耗尽的原余料保留零上限；所有行均由精确求解器独立回代。
func (plan *solvedMaterialPlan) solveByproductColumns(ctx context.Context, d *Dataset, req Request, columns []byproductColumn, available map[int]*big.Rat) (exactLPResult, error) {
	n := len(columns)
	costs, secondary := make([]*big.Rat, n), make([]*big.Rat, n)
	rows := map[int][]*big.Rat{}
	var constraints []exactLPConstraint
	for i, c := range columns {
		costs[i] = ratZero()
		secondary[i] = c.cost
		for item, coefficient := range c.net {
			if i == 0 && item == c.itemID {
				continue
			}
			if !plan.drivers.deliverableItems[item] && !plan.drivers.zeroSurplusItems[item] {
				overflow, err := itemOverflowCost(req.Scheme, d.ByID[item].Name)
				if err != nil {
					return exactLPResult{}, err
				}
				secondary[i] = ratAdd(secondary[i], ratMul(overflow, coefficient))
			}
			if coefficient.Sign() > 0 && (i == 0 || available[item] != nil) {
				continue
			}
			if rows[item] == nil {
				rows[item] = make([]*big.Rat, n)
			}
			rows[item][i] = coefficient
		}
		if c.fact == nil {
			if supply := plan.drivers.fixedSupplies[c.itemID]; supply.mode == "cap" {
				limit := ratSub(supply.rate, plan.rawInputs[c.itemID])
				coeffs := make([]*big.Rat, n)
				for j := range coeffs {
					coeffs[j] = ratZero()
				}
				coeffs[i] = ratOne()
				constraints = append(constraints, exactLPConstraint{name: "补料外供配额", coeffs: coeffs, sense: senseLE, rhs: limit})
			}
		}
	}
	costs[0] = ratInt(-1)
	for _, item := range slices.Sorted(maps.Keys(rows)) {
		coeffs := rows[item]
		for j, c := range coeffs {
			if c == nil {
				coeffs[j] = ratZero()
			}
		}
		sense := senseGE
		if plan.drivers.zeroSurplusItems[item] {
			sense = senseEQ
		}
		constraints = append(constraints, exactLPConstraint{name: d.ByID[item].Name + "净余料", coeffs: coeffs, sense: sense, rhs: ratNeg(available[item])})
	}
	main := columns[0].itemID
	if rate, ok := req.byproductOutputLimits[main]; ok && isFiniteFloat(rate) {
		limit, err := ratFromFloat(max(0, rate))
		if err != nil {
			return exactLPResult{}, err
		}
		coeffs := make([]*big.Rat, n)
		for j := range coeffs {
			coeffs[j] = ratZero()
		}
		coeffs[0] = columns[0].net[main]
		constraints = append(constraints, exactLPConstraint{name: "可选加工交付限额", coeffs: coeffs, sense: senseLE, rhs: limit})
	}
	return solveExactLP(ctx, exactLPSpec{varCount: n, constraints: constraints, primaryCost: costs, secondaryCost: secondary})
}
