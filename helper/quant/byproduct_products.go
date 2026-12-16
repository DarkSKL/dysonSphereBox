package quant

// 文件职责：用原订单的净剩余核算额外加工；使用：候选预览及正式量化；边界：不重选主订单、不把新联产计为加工预算。

import (
	"context"
	"maps"
	"math"
	"math/big"
)

// ByproductCandidates 职责：返回原订单净余料与可加工成品；使用：规划界面按当前量化设置和补料模式筛选下拉选项；边界：逐项独立试算，不叠加已选成品或施工限额，不承诺落地交付。
// 逻辑流：1. 求解主订单的精确净物料账 => 2. 用同一余额独立核算候选 => 3. 超时不返回部分列表。
func ByproductCandidates(parent context.Context, req Request, onlySurplusInputs bool) ([]ItemRate, []Target, error) {
	ctx, cancel := context.WithTimeout(parent, materialSolveTimeout)
	defer cancel()
	g, needs, err := prepareMaterialGraph(&req)
	if err != nil {
		return nil, nil, err
	}
	materials, err := g.calculateMaterials(ctx, needs)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range g.order {
		execution := materials.executions[name]
		if execution == nil || g.nodes[name].raw {
			continue
		}
		if typ, _ := MachineKind(g.nodes[name].factory.ID); typ < 0 {
			continue
		}
		amount, _ := execution.Float64()
		if amount > 1e-8 {
			if _, _, err := g.requiredProductionCount(req, name, amount); err != nil {
				return nil, nil, err
			}
		}
	}
	req.onlySurplusInputs = onlySurplusInputs
	req.byproductOutputLimits = nil
	products := []Target{}
	if len(materials.leftovers) > 0 {
		for _, name := range g.order {
			if ctx.Err() != nil {
				break
			}
			// 预览只读主单账目，候选之间不共享增量，也不必逐项复制整条生产链。
			amount, _ := g.useByproductProduct(ctx, req, name, materials.leftovers, materials.executions, nil)
			if amount > 0 {
				products = append(products, Target{ItemID: g.dataset.ByName[name].ID, RatePerMinute: amount})
			}
		}
	}
	if ctx.Err() != nil {
		return nil, nil, qerror("Q_E_TIMEOUT", "余料候选试算超过截止时间")
	}
	return g.materialLeftovers(materials.leftovers), products, nil
}

// useByproductProducts 职责：顺序叠加通过守恒核对的耗余料工序；使用：原订单执行量确定后；边界：每种产品只处理一次，无法制造的候选不影响原订单。
func (g *graph) useByproductProducts(ctx context.Context, req Request, executions, leftovers map[string]*big.Rat) ([]Target, float64) {
	available := maps.Clone(leftovers)
	seen := map[int]bool{}
	var targets []Target
	var cost float64
	for _, id := range req.byproductProducts {
		if ctx.Err() != nil {
			break
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		amount, extraCost := g.useByproductProduct(ctx, req, g.dataset.ByID[id].Name, available, executions, leftovers)
		if amount > 0 {
			targets = append(targets, Target{ItemID: id, RatePerMinute: amount})
			cost += extraCost
		}
	}
	// 新联产可以替代同种原料原有的外部输入，但不能回补原订单的可选加工预算。
	if len(targets) != 0 {
		for name, remaining := range leftovers {
			if rate := executions[name]; g.nodes[name].raw && rate != nil && remaining.Sign() > 0 {
				reduction := rate
				if remaining.Cmp(rate) < 0 {
					reduction = remaining
				}
				executions[name] = new(big.Rat).Sub(rate, reduction)
				leftovers[name] = new(big.Rat).Sub(remaining, reduction)
			}
		}
	}
	return targets, cost
}

// useByproductProduct 职责：找出单个候选可交付的净产量并仅提交可行增量；使用：按选定顺序逐一计算；边界：消费已分配的余量不允许进口或靠新联产补回。
// 逻辑流：1. 从已选配方取净消耗 => 2. 约束原订单余量并展开允许的辅料 => 3. 最大化额外交付并按原成本补料 => 4. 精确核对收支后更新余额。
func (g *graph) useByproductProduct(ctx context.Context, req Request, product string, available, executions, leftovers map[string]*big.Rat) (float64, float64) {
	n := g.nodes[product]
	if n == nil || n.raw || !g.byproductUsableRecipe(req, n) {
		return 0, 0
	}
	// 毛投入连一种可用余料都不含时，无需展开精确系数。联产、回流和喷涂仍按下方净投入复核。
	usesAvailable := false
	for item := range n.runInputs.values {
		if quantity := available[item]; quantity != nil && quantity.Sign() > 0 {
			usesAvailable = true
			break
		}
	}
	if !usesAvailable {
		return 0, 0
	}
	direct := g.exactMaterialColumn(product)
	inputColumn := make(map[string]*big.Rat)
	hasSurplus := false
	for name, coefficient := range direct {
		if coefficient.Sign() >= 0 {
			continue
		}
		if remaining := available[name]; remaining != nil {
			if remaining.Sign() <= 0 {
				return 0, 0
			}
			hasSurplus = true
		} else if req.onlySurplusInputs {
			return 0, 0
		}
		inputColumn[name] = coefficient
	}
	if !hasSurplus {
		return 0, 0
	}

	variables := []string{product}
	columns := []map[string]*big.Rat{direct}
	// 可选工序自身的新产出不会给该工序或辅料循环供料。辅料不能生产原先有余的种类供本轮抵扣。
	constraints := []map[string]*big.Rat{inputColumn}
	active := map[string]bool{}
	for name := range inputColumn {
		active[name] = true
	}
	if !req.onlySurplusInputs {
		seen := map[string]bool{product: true}
		var queue []string
		for _, name := range n.runInputs.keys() {
			if inputColumn[name] != nil {
				queue = append(queue, name)
			}
		}
		for i := 0; i < len(queue); i++ {
			name := queue[i]
			if seen[name] || available[name] != nil {
				continue
			}
			seen[name] = true
			aux := g.nodes[name]
			if aux == nil || !g.byproductUsableRecipe(req, aux) {
				continue
			}
			column := g.exactMaterialColumn(name)
			filtered := make(map[string]*big.Rat, len(column))
			for item, coefficient := range column {
				if coefficient.Sign() != 0 && (coefficient.Sign() < 0 || available[item] == nil) {
					filtered[item] = coefficient
					active[item] = true
				}
			}
			for _, item := range aux.runInputs.keys() {
				if coefficient := column[item]; coefficient != nil && coefficient.Sign() < 0 {
					queue = append(queue, item)
				}
			}
			variables = append(variables, name)
			columns = append(columns, column)
			constraints = append(constraints, filtered)
		}
	}
	rows := make([]string, 0, len(active))
	for _, name := range g.order {
		if active[name] {
			rows = append(rows, name)
		}
	}
	objective := make([]float64, len(variables))
	objective[0] = -1
	demand := func(name string) *big.Rat { return new(big.Rat).Neg(materialValue(available, name)) }
	solved, _, err := solveMaterialProgram(ctx, rows, constraints, demand, objective)
	if err != nil {
		return 0, 0
	}
	solved[0] = req.limitByproductQuantity(g.dataset.ByName[product].ID, solved[0])
	output, _ := solved[0].Float64()
	if output <= 1e-8 || math.IsInf(output, 0) {
		return 0, 0
	}
	var cost float64
	for i, name := range variables {
		objective[i] = g.materialCost(name, g.order, columns[i])
		if math.IsInf(objective[i], 0) || math.IsNaN(objective[i]) {
			return 0, 0
		}
	}
	if len(variables) > 1 {
		// 固定可交付的最大产量，以原量化成本选择足够的辅料，避免在同样产量下多造机器。
		quantity := solved[0]
		atQuantity := func(name string) *big.Rat {
			balance := demand(name)
			return balance.Sub(balance, new(big.Rat).Mul(materialValue(inputColumn, name), quantity))
		}
		auxiliary, _, err := solveMaterialProgram(ctx, rows, constraints[1:], atQuantity, objective[1:])
		if err != nil {
			return 0, 0
		}
		copy(solved[1:], auxiliary)
	}
	for _, name := range rows {
		remaining := new(big.Rat).Neg(demand(name))
		for i, column := range constraints {
			if coefficient := column[name]; coefficient != nil {
				remaining.Add(remaining, new(big.Rat).Mul(coefficient, solved[i]))
			}
		}
		if remaining.Sign() < 0 {
			return 0, 0
		}
	}

	delta := make(map[string]*big.Rat)
	used := make(map[string]*big.Rat)
	increments := make(map[string]*big.Rat)
	for i, name := range variables {
		if solved[i].Sign() <= 0 {
			continue
		}
		rate, _ := solved[i].Float64()
		cost += rate * objective[i]
		executionName, increment := name, solved[i]
		if node := g.nodes[name]; !node.raw && executions[name] == nil && increments[name] == nil {
			// 同一配方配置的不同净产物只是同一执行量的不同单位，不为联产另开一条线。
			for _, other := range g.order {
				if executions[other] == nil && increments[other] == nil {
					continue
				}
				existing := g.nodes[other]
				ratio := columns[i][other]
				if !existing.raw && existing.recipe == node.recipe && existing.scheme == node.scheme &&
					ratio != nil && ratio.Sign() > 0 {
					executionName, increment = other, new(big.Rat).Mul(solved[i], ratio)
					break
				}
			}
		}
		increments[executionName] = new(big.Rat).Add(materialValue(increments, executionName), increment)
		for item, coefficient := range columns[i] {
			if i == 0 && item == product {
				continue // 该净产出已整体分配给新增交付。
			}
			change := new(big.Rat).Mul(coefficient, solved[i])
			delta[item] = new(big.Rat).Add(materialValue(delta, item), change)
			if available[item] != nil && change.Sign() < 0 {
				used[item] = new(big.Rat).Sub(materialValue(used, item), change)
			}
		}
	}
	if math.IsInf(cost, 0) || math.IsNaN(cost) {
		return 0, 0
	}
	// 增开质能储存补氢可能把已投入的反物质等量补回。至少一种原余料必须实际减少。
	consumesSurplus := false
	for item := range used {
		if delta[item].Sign() < 0 {
			consumesSurplus = true
			break
		}
	}
	if !consumesSurplus {
		return 0, 0
	}
	for name, increment := range increments {
		total := new(big.Rat).Add(materialValue(executions, name), increment)
		if node := g.nodes[name]; !node.raw {
			value, _ := total.Float64()
			if _, _, err := requiredMachineCount(value, machineOutputPerMinute(node)); err != nil {
				return 0, 0
			}
		}
		increments[name] = total
	}
	// 只有正式加工传入结算账本。菜单预览也必须经过上面的守恒与机数校验。
	if leftovers == nil {
		return output, cost
	}
	for name, total := range increments {
		executions[name] = total
	}
	for item, quantity := range used {
		available[item] = new(big.Rat).Sub(available[item], quantity)
	}
	for item, change := range delta {
		leftovers[item] = new(big.Rat).Add(materialValue(leftovers, item), change)
	}
	return output, cost
}

// byproductUsableRecipe 职责：识别符合当前存档和量化配置的制造或原料供给；使用：可选工序构图；边界：未解锁的制造配方不阻塞原订单。
func (g *graph) byproductUsableRecipe(req Request, n *node) bool {
	return n.raw || n.invalid == "" && n.runNet > 0 && (req.recipeUnlocked == nil || req.recipeUnlocked(g.dataset.Recipes[n.recipe].ID))
}

// materialValue 职责：读有理数物料账；使用：汇总净额或计算配料约束；边界：缺省视为零，返回值不能作为可变接收器。
func materialValue(values map[string]*big.Rat, name string) *big.Rat {
	if value := values[name]; value != nil {
		return value
	}
	return new(big.Rat)
}
