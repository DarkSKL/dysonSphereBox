package planet

// 文件职责：在同一颗星的制造工区内合并相邻同配方的低流量块。
// 使用：仅改变已选定分工的备选施工副本。边界：原始分工、矿权和船运合同均不改写，失败时保留独立工区。

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// combineProductionPair 只合并设备、配方、增产与目标一致，且合并后每种额定毛流仍能走一条带的两块。
// 先分别验原能力，再根据总台数从原型重算，禁止用净流掩盖多条满带或借用取整余量。
func combineProductionPair(d *quant.Dataset, a, b quant.Production, belt float64) (quant.Production, bool) {
	if a.Capacity == nil || b.Capacity == nil || a.MachineCount <= 0 || b.MachineCount <= 0 ||
		a.MachineCount+b.MachineCount > directModuleMachines || a.RecipeID != b.RecipeID || a.MachineID != b.MachineID || a.ProductionMode != b.ProductionMode ||
		a.IncreaseLv != b.IncreaseLv || a.IncreasePoints != b.IncreasePoints ||
		a.MachineType != b.MachineType || a.MachineLv != b.MachineLv || a.MainItemID != b.MainItemID || a.BeltLv != b.BeltLv ||
		a.ProliferatorMode != b.ProliferatorMode || !slices.Equal(a.TargetItemIDs, b.TargetItemIDs) {
		return quant.Production{}, false
	}
	if quant.VerifyProductionCapacity(d, a) != nil || quant.VerifyProductionCapacity(d, b) != nil {
		return quant.Production{}, false
	}
	combine := func(x, y []quant.ItemRate) ([]quant.ItemRate, bool) {
		if len(x) != len(y) {
			return nil, false
		}
		result := slices.Clone(x)
		for i, flow := range y {
			if result[i].ItemID != flow.ItemID {
				return nil, false
			}
			result[i].RatePerMinute += flow.RatePerMinute
		}
		return result, true
	}
	var ok bool
	if a.Inputs, ok = combine(a.Inputs, b.Inputs); !ok {
		return quant.Production{}, false
	}
	if a.Outputs, ok = combine(a.Outputs, b.Outputs); !ok {
		return quant.Production{}, false
	}
	a.MachineCount += b.MachineCount
	a.ExactMachineCount += b.ExactMachineCount
	a.RoundingMargin += b.RoundingMargin
	a.OutputCount += b.OutputCount
	a.PowerMW += b.PowerMW
	a.Capacity = nil
	verified, err := quant.ValidatedProductionCapacity(d, a)
	if err != nil {
		return quant.Production{}, false
	}
	over := func(flow quant.ItemRate) bool { return !(flow.RatePerMinute <= belt+1e-6) }
	if slices.ContainsFunc(verified.GrossInputs, over) || slices.ContainsFunc(verified.GrossOutputs, over) {
		return quant.Production{}, false
	}
	a.Capacity = verified
	return a, true
}

// combinationCost 只比较连续同配方块，先减少地面机位、带路行数与工区数量，等效时均衡各工区大小。
type combinationCost struct {
	ground, lines, groups int
	squared               int64
}

// withGroup 把同一段的实体估算与后续已经选好的工区相加。
func (c combinationCost) withGroup(lines, ground, count int) combinationCost {
	return combinationCost{c.ground + ground, c.lines + lines, c.groups + 1, c.squared + int64(count)*int64(count)}
}

// better 确定相同布局成本的稳定次序，不用耗时或物品编号作阈值。
func (c combinationCost) better(old combinationCost) bool {
	return cmp.Or(cmp.Compare(c.ground, old.ground), cmp.Compare(c.lines, old.lines), cmp.Compare(c.groups, old.groups), cmp.Compare(c.squared, old.squared)) < 0
}

// combineAdjacentWorks 保持原先工序次序。从后向前比较所有带宽可承载的连续段，避免先塞满一组后留下需要多列的尾段。
func combineAdjacentWorks(ctx context.Context, site industryplan.PlanetPlan, setting build.Setting) (industryplan.PlanetPlan, error) {
	rows := site.Plan.Productions
	if len(rows) < 2 || len(site.BlockIDs) > 0 && len(site.BlockIDs) != len(rows) {
		return site, nil
	}
	belt, err := transport.BeltCapacityPerMinute(setting.BeltLv)
	if err != nil {
		return site, nil
	}
	d, err := quant.LoadDataset(site.Plan.Dataset)
	if err != nil {
		return site, nil
	}
	cost := make([]combinationCost, len(rows)+1)
	end := make([]int, len(rows))
	chosen := slices.Clone(rows)
	for i := len(rows) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return site, err
		}
		end[i] = i + 1
		part := rows[i]
		// 单独工序按原分组保留，只有相邻的同配方行参与比较。
		adjacent := i > 0 && rows[i-1].RecipeID == part.RecipeID || i+1 < len(rows) && rows[i+1].RecipeID == part.RecipeID
		if !adjacent {
			cost[i] = cost[i+1]
			continue
		}
		lines, ground, ok := buildcore.CompactModuleSize(d, part, setting)
		if !ok {
			cost[i] = cost[i+1]
			continue
		}
		cost[i] = cost[i+1].withGroup(lines, ground, part.MachineCount)
		for j := i + 1; j < len(rows); j++ {
			pair, ok := combineProductionPair(d, part, rows[j], belt)
			if !ok {
				break
			}
			part = pair
			lines, ground, ok := buildcore.CompactModuleSize(d, part, setting)
			if !ok {
				break
			}
			option := cost[j+1].withGroup(lines, ground, part.MachineCount)
			if option.better(cost[i]) {
				chosen[i], end[i], cost[i] = pair, j+1, option
			}
		}
	}
	parts := make([]quant.Production, 0, len(rows))
	var ids []string
	for i := 0; i < len(rows); i = end[i] {
		parts = append(parts, chosen[i])
		if len(site.BlockIDs) > 0 {
			ids = append(ids, strings.Join(site.BlockIDs[i:end[i]], "+"))
		}
	}
	if len(parts) == len(rows) {
		return site, nil
	}
	next := site
	next.Plan.Productions, next.BlockIDs = parts, ids
	graph, err := quant.BuildFlowGraphContext(ctx, next.Plan)
	if err != nil {
		// 不能逐项守恒就按原合同独立排布，用户取消时必须一并退出。
		return site, ctx.Err()
	}
	next.Plan.FlowGraph = &graph
	return next, nil
}
