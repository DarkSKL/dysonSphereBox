package quant

// 文件职责：给固定配方和外供设置的原料需求提供物料守恒下界。
// 使用：施工求解器排除矿源不可能满足的具体工艺。边界：不推测采速、运输、电力与其它工艺的可行性。

import (
	"context"
	"math"
	"math/big"
)

// RawInputFloor 计算当前工艺交付所有目标至少需要的指定地面原料。调用方在改配方或外供后须重新计算。
// 已有独立产线及不认识的采集来源返回零。数值求解只提议对偶解，只有通过精确有理数核对的价格才可出证。
func RawInputFloor(ctx context.Context, req Request, rawID int) (float64, error) {
	d, err := LoadDataset(req.Dataset)
	if err != nil {
		return 0, err
	}
	raw := d.ByID[rawID].Name
	if !d.HasGroundSource(rawID) || req.Settings.MineralizeList[raw] || len(req.Settings.NaturalProductionLine) != 0 {
		return 0, nil
	}
	if req.recipeUnlocked != nil {
		req.Scheme.ItemRecipeChoices = req.unlockedChoices(d)
	}
	g, err := makeGraph(d, req.Scheme, req.Settings)
	if err != nil {
		return 0, err
	}
	if source := g.nodes[raw]; source == nil || !source.raw || source.unsupportedFactory {
		return 0, nil
	}
	// 每个物料有非负影子价格。新采原料的单价至多为1，其余进口免费；
	// 每次配方执行的全部净输出价值不得超过输入，允许任意弃置副产品或生产额外燃料。
	names := g.order
	index := make(map[string]int, len(names))
	exact := make([]map[string]*big.Rat, len(names))
	for i, name := range names {
		index[name] = i
		exact[i] = make(map[string]*big.Rat)
	}
	matrix := make([][]float64, len(names))
	limits, objective := make([]float64, len(names)), make([]float64, len(names))
	bounds := newRates()
	for i, name := range names {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n := g.nodes[name]
		column := map[string]*big.Rat{name: big.NewRat(1, 1)}
		if !n.raw && n.invalid == "" && n.runNet > 0 {
			column = g.exactMaterialColumn(name)
		}
		if name == raw {
			limits[i] = -1
			bounds.set(name, -1)
		}
		matrix[i] = make([]float64, len(names))
		for product, net := range column {
			j, ok := index[product]
			if !ok {
				return 0, nil
			}
			exact[j][name] = new(big.Rat).Neg(net)
			matrix[i][j], _ = exact[j][name].Float64()
		}
	}
	for _, target := range req.Targets {
		j, ok := index[d.ByID[target.ItemID].Name]
		if !ok || target.RatePerMinute <= 0 || math.IsNaN(target.RatePerMinute) || math.IsInf(target.RatePerMinute, 0) {
			return 0, nil
		}
		objective[j] -= target.RatePerMinute
	}
	var basis []int
	if _, _, err = minimize(ctx, matrix, limits, objective, &basis); err != nil {
		return 0, err
	}
	prices, err := exactMaterialSolution(ctx, exact, names, func(name string) *big.Rat { return materialNumber(bounds.values[name]) }, basis)
	if err != nil {
		return 0, err
	}
	// 回代所有列（包括松弛约束），防止浮点择基或约束容差把可选联产漏掉。
	slack := make(map[string]*big.Rat, len(names))
	for i, name := range names {
		slack[name] = new(big.Rat).Neg(materialNumber(limits[i]))
	}
	for j, price := range prices {
		if price.Sign() < 0 {
			return 0, nil
		}
		for name, coefficient := range exact[j] {
			slack[name].Add(slack[name], new(big.Rat).Mul(coefficient, price))
		}
	}
	for _, margin := range slack {
		if margin.Sign() < 0 {
			return 0, nil
		}
	}
	required := new(big.Rat)
	for _, target := range req.Targets {
		price := prices[index[d.ByID[target.ItemID].Name]]
		required.Add(required, new(big.Rat).Mul(materialNumber(target.RatePerMinute), price))
	}
	floor, _ := required.Float64()
	return math.Nextafter(floor, 0), nil
}
