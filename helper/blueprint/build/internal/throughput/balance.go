package throughput

// 文件职责：在原料入口上联合试算整图同料均分。使用：成品定稿后提供一种可选的接线办法。
// 边界：只对直接接带的非混料入口求解，保留每一种原料的总量、所有成品口和余料口的计划份额。

import (
	"context"
	"math/big"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// EqualSupply 职责：描述同一物品均分后的每个外部带口。使用：仅在所有物料同时均分的整图检查通过后发布。
// 边界：不代表上游能够自动完成分配，数值为用户需要接入的计划流量。
type EqualSupply struct {
	// Item、Count 职责：保存物料和真实入口数量。使用：给出接带说明。边界：不返回只有一个入口的物料。
	Item, Count int
	// Rate 职责：保存每个入口应提供的精确份额。使用：按每分钟件数发布。边界：不按带速向上取整。
	Rate *big.Rat
}

// EqualInputs 职责：对所有同料多口同时施加相等的外供约束并重新求流。
// 使用：按原有端口顺序输出每一组，已具备等分的组也参与整图复核。
// 边界：返回值第二项只表示存在多口，不表示有解。运力、几何或时间不足时不返回可选份额，不改原始合同。
func EqualInputs(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int) ([]EqualSupply, bool) {
	if ctx.Err() != nil || len(ports) < 2 || len(records) > 50000 || len(ports) > 100000 {
		return nil, false
	}
	index := make(map[int]int)
	// 多条计划边可落在同一条端带上。先合计同口的原料，不把一次接带重复算成多个入口。
	occupied := make(map[int]int)
	adjusted := make([]Port, 0, len(ports))
	groups := make([]EqualSupply, 0, len(ports))
	for i, p := range ports {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, false
		}
		if !p.Supply {
			adjusted = append(adjusted, p)
			continue
		}
		if p.Index < 0 || p.Index >= len(records) || !belt(records[p.Index].ItemID) || p.Item <= 0 || p.Rate == nil || p.Rate.Sign() <= 0 {
			return nil, false
		}
		if item, exists := occupied[p.Index]; exists {
			if item != p.Item {
				return nil, false
			}
			g := &groups[index[p.Item]]
			g.Rate.Add(g.Rate, p.Rate)
			continue
		}
		occupied[p.Index] = p.Item
		adjusted = append(adjusted, p)
		k, ok := index[p.Item]
		if !ok {
			k = len(groups)
			index[p.Item] = k
			groups = append(groups, EqualSupply{Item: p.Item, Rate: new(big.Rat)})
		}
		group := &groups[k]
		group.Count++
		group.Rate.Add(group.Rate, p.Rate)
	}
	multiple := false
	for _, g := range groups {
		if g.Count > 1 {
			multiple = true
			g.Rate.Quo(g.Rate, big.NewRat(int64(g.Count), 1))
		}
	}
	if !multiple {
		return nil, false
	}
	for i, p := range adjusted {
		if p.Supply {
			adjusted[i].Rate = groups[index[p.Item]].Rate
		}
	}
	if !Fits(ctx, records, plan, lines, adjusted, percent, nil) || ctx.Err() != nil {
		return nil, true
	}
	return slices.DeleteFunc(groups, func(g EqualSupply) bool { return g.Count < 2 }), true
}
