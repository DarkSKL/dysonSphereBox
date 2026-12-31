package quant

// 文件职责：为固定工艺的地面原矿需求计算可证明的守恒下界。使用：施工试排排除矿源不足的工艺。边界：不推测采速、运输、电力或其它工艺的可行性。

import (
	"context"
	"maps"
	"math"
	"math/big"
	"slices"
)

// RawInputFloor 计算至少需要新采的指定地面原料。使用：改动配方、直采或外供后需要重算。
// 边界：已有独立产线或扩展来源不在该下界模型内，返回零。只有精确逐行复核过的非负影子价格才可用于排除候选。
// 逻辑流：1. 读取所有可用工艺的净系数 => 2. 从目标逆推可能有价的物料 => 3. 精确求解并回代每种联产约束 => 4. 向零保守投影。
func RawInputFloor(ctx context.Context, req Request, rawID int) (float64, error) {
	d, err := LoadDataset(req.Dataset)
	if err != nil {
		return 0, err
	}
	if !d.HasGroundSource(rawID) || req.Settings.MineralizeList[d.ByID[rawID].Name] || len(req.Settings.NaturalProductionLine) > 0 ||
		len(req.FixedSupplies) > 0 || len(req.PinnedRecipes) > 0 || len(req.Extensions) > 0 {
		return 0, nil
	}
	if req.recipeUnlocked != nil {
		req.Scheme.ItemRecipeChoices = req.unlockedChoices(d)
	}
	s, err := normalizeSettings(req.Settings)
	if err != nil {
		return 0, err
	}
	direct, err := req.directResources(d)
	if err != nil {
		return 0, err
	}
	if !direct[rawID] && !d.ExternalOnly[d.ByID[rawID].Name] {
		return 0, nil
	}

	// 未知、不可用或免费进口的物品价格固定为零。按配方去重，但必须保留所有联产列，包括给其它工序补燃料的配方。
	priceable := map[int]bool{rawID: true}
	recipes := map[int]*recipeFact{}
	producers := map[int][]*recipeFact{}
	for _, name := range d.Order {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		id := d.ByName[name].ID
		fact, err := req.selectedMaterialFact(d, s, direct, id)
		if err != nil || fact == nil || fact.unsupportedFactory {
			continue
		}
		priceable[id] = true
		if recipes[fact.recipeIndex] != nil {
			continue
		}
		recipes[fact.recipeIndex] = fact
		for item, net := range fact.net {
			if net.Sign() > 0 {
				producers[item] = append(producers[item], fact)
			}
		}
	}

	// 目标之外的价格可置零。对所有能产出有价物品的配方递归引入净投入，使每列约束仍在原问题上成立。
	values := map[int]*big.Rat{}
	queue := []int{}
	enqueue := func(id int) {
		if priceable[id] && values[id] == nil {
			values[id] = ratZero()
			queue = append(queue, id)
		}
	}
	for _, target := range req.Targets {
		quantity, err := parseTargetExactRate(target, false)
		if err != nil || quantity.Sign() <= 0 {
			return 0, nil
		}
		enqueue(target.ItemID)
		if values[target.ItemID] != nil {
			values[target.ItemID] = ratSub(values[target.ItemID], quantity)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, fact := range producers[queue[i]] {
			for item, net := range fact.net {
				if net.Sign() < 0 {
					enqueue(item)
				}
			}
		}
	}
	if values[rawID] == nil {
		return 0, nil
	}

	ids := slices.Sorted(maps.Keys(values))
	objective, limit := make([]*big.Rat, len(ids)), make([]*big.Rat, len(ids))
	for i, id := range ids {
		objective[i], limit[i] = values[id], ratZero()
		if id == rawID {
			limit[i] = ratOne()
		}
	}
	// 新采原料的价格至多为 1。每次执行的正净输出总价值不能超过全部净投入价值。
	rows := []exactLPConstraint{{name: "原矿单价上限", coeffs: limit, sense: senseLE, rhs: ratOne()}}
	for _, idx := range slices.Sorted(maps.Keys(recipes)) {
		fact := recipes[idx]
		active := false
		for item, net := range fact.net {
			if values[item] != nil && net.Sign() > 0 {
				active = true
				break
			}
		}
		if !active {
			continue
		}
		coeffs := make([]*big.Rat, len(ids))
		for j, id := range ids {
			coeffs[j] = ratClone(fact.net[id])
		}
		rows = append(rows, exactLPConstraint{name: fact.recipe.Name, coeffs: coeffs, sense: senseLE, rhs: ratZero()})
	}
	result, err := solveExactLP(ctx, exactLPSpec{varCount: len(ids), constraints: rows, primaryCost: objective})
	if err != nil {
		return 0, err
	}
	// solveExactLP 已独立回代原约束和目标，向零再移一位避免上取的浮点投影高估必要矿量。
	return math.Nextafter(ratFloat64(ratNeg(result.primaryObj)), 0), nil
}
