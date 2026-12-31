package quant

// 文件职责：用主订单的净余料核算可选成品。使用：余料候选及正式加工。边界：只增补可行工序，不重选主订单或用新增联产扩大加工预算。

import (
	"context"
	"maps"
	"math/big"
	"slices"
)

// ByproductCandidates 按同一主订单逐一试算余料加工。使用：产业规划界面的成品选择。边界：候选相互独立，不受已选顺序或施工限额影响。
// 逻辑流：1. 求解主订单并校验解锁与机数 => 2. 各候选只读同一净余料 => 3. 超时不返回部分清单。
func ByproductCandidates(parent context.Context, req Request, onlySurplusInputs bool) ([]ItemRate, []Target, error) {
	ctx, cancel := context.WithTimeout(parent, materialSolveTimeout)
	defer cancel()
	d, err := LoadDataset(req.Dataset)
	if err != nil {
		return nil, nil, err
	}
	if req.recipeUnlocked != nil {
		req.Scheme.ItemRecipeChoices = req.unlockedChoices(d)
	}
	plan, err := solveMaterialsExact(ctx, d, req)
	if err != nil {
		return nil, nil, err
	}
	for _, idx := range plan.recipeOrder {
		if _, err = ceilMachineCount(ratQuo(plan.runs[idx], plan.facts[idx].runsPerMachinePerMinute)); err != nil {
			return nil, nil, err
		}
	}
	req.onlySurplusInputs = onlySurplusInputs
	req.byproductOutputLimits = nil
	leftovers := make([]ItemRate, 0, len(plan.leftovers))
	for _, id := range plan.itemOrder {
		if rate := plan.leftovers[id]; rate != nil && rate.Sign() > 0 {
			leftovers = append(leftovers, itemRateFromRat(d, id, rate))
		}
	}
	products := []Target{}
	if len(leftovers) > 0 {
		for _, name := range d.Order {
			if ctx.Err() != nil {
				break
			}
			// 预览不提交增量，所以候选间无需复制整条主订单。
			if t, ok := plan.useByproductProduct(ctx, d, req, d.ByName[name].ID, plan.leftovers, false); ok {
				products = append(products, t)
			}
		}
	}
	if ctx.Err() != nil {
		return nil, nil, qerror("Q_E_TIMEOUT", "余料候选试算超过截止时间")
	}
	return leftovers, products, nil
}

// useByproductProducts 按选择顺序叠加已复核的可选工序。使用：主订单求解后。边界：可用量只减不增，重复或不可制造的成品不影响主单。
func (plan *solvedMaterialPlan) useByproductProducts(ctx context.Context, d *Dataset, req Request) []Target {
	available := maps.Clone(plan.leftovers)
	seen := map[int]bool{}
	var targets []Target
	for _, id := range req.byproductProducts {
		if ctx.Err() != nil {
			break
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if target, ok := plan.useByproductProduct(ctx, d, req, id, available, true); ok {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	// 新配方可带来主订单没有的原料和联产物，沿用主单的配方序、数据集物品序。
	plan.recipeOrder = slices.Sorted(maps.Keys(plan.runs))
	present := make(map[int]bool, len(plan.itemOrder))
	for _, id := range plan.itemOrder {
		present[id] = true
	}
	for id := range plan.rawInputs {
		present[id] = true
	}
	for id := range plan.leftovers {
		present[id] = true
	}
	plan.itemOrder = plan.itemOrder[:0]
	for _, name := range d.Order {
		id := d.ByName[name].ID
		if present[id] {
			plan.itemOrder = append(plan.itemOrder, id)
			delete(present, id)
		}
	}
	plan.itemOrder = append(plan.itemOrder, slices.Sorted(maps.Keys(present))...)
	return targets
}

// useByproductProduct 试算直接消耗原余料的一种产品。使用：预览与施工共用。边界：整笔通过后才允许写回，不能重新填充已占用的余料。
// 逻辑流：1. 展开允许的辅料 => 2. 优先最大化新增交付并最小化补料成本 => 3. 检查机数及各项净额 => 4. 仅正式加工提交余额。
func (plan *solvedMaterialPlan) useByproductProduct(ctx context.Context, d *Dataset, req Request, id int, available map[int]*big.Rat, commit bool) (Target, bool) {
	columns := plan.byproductColumns(d, req, id, available)
	if len(columns) == 0 {
		return Target{}, false
	}
	result, err := plan.solveByproductColumns(ctx, d, req, columns, available)
	if err != nil || result.values[0].Sign() <= 0 {
		return Target{}, false
	}
	output := ratMul(result.values[0], columns[0].net[id])
	exact, rate, err := ToExactNumberChecked(output)
	if err != nil || rate <= 0 {
		return Target{}, false
	}
	delta := map[int]*big.Rat{}
	used := map[int]*big.Rat{}
	raw := map[int]*big.Rat{}
	cost := plan.lpCost
	for i, c := range columns {
		quantity := result.values[i]
		if quantity.Sign() <= 0 {
			continue
		}
		if c.fact != nil {
			idx := c.fact.recipeIndex
			runs := ratAdd(plan.runs[idx], quantity)
			if _, err := ceilMachineCount(ratQuo(runs, c.fact.runsPerMachinePerMinute)); err != nil {
				return Target{}, false
			}
			cost = ratAdd(cost, ratMul(c.cost, quantity))
		} else {
			raw[c.itemID] = ratAdd(plan.rawInputs[c.itemID], quantity)
		}
		for item, coefficient := range c.net {
			if i == 0 && item == id {
				continue
			} // 主产物正净量已经分配给新增交付。
			change := ratMul(coefficient, quantity)
			delta[item] = ratAdd(delta[item], change)
			if available[item] != nil && change.Sign() < 0 {
				used[item] = ratSub(used[item], change)
			}
		}
	}
	// 如果补料恰好补回了所耗的全部原余料，则没有实际消纳，不应改变主单。
	consumed := false
	for item, amount := range used {
		if amount.Cmp(available[item]) > 0 {
			return Target{}, false
		}
		consumed = consumed || delta[item].Sign() < 0
	}
	if !consumed {
		return Target{}, false
	}
	leftovers := map[int]*big.Rat{}
	deliveries := map[int]*big.Rat{}
	for item, change := range delta {
		left := ratAdd(plan.leftovers[item], change)
		if left.Sign() < 0 || (plan.drivers.zeroSurplusItems[item] && left.Sign() != 0) {
			return Target{}, false
		}
		// 联产先替代可变外供，固定配额必须仍满足其约束。回收的原料不补入可选加工预算。
		imported := raw[item]
		if imported == nil {
			imported = plan.rawInputs[item]
		}
		if imported != nil && left.Sign() > 0 && plan.drivers.fixedSupplies[item].mode != "exact" {
			reduction := ratMin(imported, left)
			left = ratSub(left, reduction)
			raw[item] = ratSub(imported, reduction)
		}
		if plan.drivers.deliverableItems[item] {
			if left.Sign() > 0 {
				deliveries[item] = ratAdd(plan.derivedDeliveries[item], left)
				left = ratZero()
			}
		} else {
			overflow, err := itemOverflowCost(req.Scheme, d.ByID[item].Name)
			if err != nil {
				return Target{}, false
			}
			cost = ratAdd(cost, ratMul(overflow, ratSub(left, plan.leftovers[item])))
		}
		if !ratBitLenOk(left) {
			return Target{}, false
		}
		leftovers[item] = left
	}
	if !ratBitLenOk(cost) {
		return Target{}, false
	}
	target := Target{ItemID: id, RatePerMinute: rate, RateExact: output.RatString(), Exact: exact}
	if !commit {
		return target, true
	}
	for i, c := range columns {
		if c.fact == nil || result.values[i].Sign() <= 0 {
			continue
		}
		idx := c.fact.recipeIndex
		plan.facts[idx] = c.fact
		if plan.runs[idx] == nil {
			plan.recipeMainItem[idx] = c.itemID
		}
		plan.runs[idx] = ratAdd(plan.runs[idx], result.values[i])
	}
	for item, amount := range used {
		available[item] = ratSub(available[item], amount)
	}
	maps.Copy(plan.rawInputs, raw)
	maps.Copy(plan.leftovers, leftovers)
	maps.Copy(plan.derivedDeliveries, deliveries)
	plan.lpCost = cost
	return target, true
}
