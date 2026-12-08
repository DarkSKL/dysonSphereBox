package quant

// 文件职责：直接按配方执行向量建立守恒模型，避免循环历史足迹重复计算副产物。
// 使用：Solve的统一量化入口；边界：变量仍是所选物品配方的净产出，不自动换配方、不把缓存作为消耗。

import (
	"context"
	"fmt"
	"math"
	"math/big"
)

// materialResult 职责：保存精确回代后交给制造桥梁的流量及额外目标；使用：Solve；边界：不携带整机满负荷速率。
type materialResult struct {
	// amounts 职责：承载各配方及原料执行量；使用：构造制造桥梁；边界：不含满负荷溢出。
	amounts *rates
	// surplus 职责：承载所有净剩余；使用：生成真实持续出口；边界：已扣除额外交付。
	surplus *rates
	// cost 职责：合计求解成本；使用：量化诊断；边界：不是游戏运行成本。
	cost float64
	// byproductTargets 职责：记录可选工序交付；使用：和原订单合并；边界：不包含未做的候选。
	byproductTargets []Target
}

// calculateMaterials 职责：联立求解目标、全部原料及副产物；使用：量化主流程；边界：只扩展目标连通的已选配方，所有回代残差必须满足守恒。
// 逻辑流：1. 展开已选配方 => 2. 联立净供需 => 3. 外供只补真实缺口 => 4. 回代剩余 => 5. 按余量叠加可选工序。
func (g *graph) calculateMaterials(ctx context.Context, requested *rates, req Request) (materialResult, error) {
	needs := requested.clone()
	if err := g.balanceNatural(needs); err != nil {
		return materialResult{}, err
	}
	active := map[string]bool{}
	queue := append([]string(nil), needs.keys()...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if active[name] {
			continue
		}
		n := g.nodes[name]
		if n == nil {
			return materialResult{}, qerror("Q_E_NO_RECIPE", "物料没有来源: "+name)
		}
		active[name] = true
		if n.raw || n.invalid != "" {
			continue
		}
		queue = append(queue, n.runInputs.keys()...)
		queue = append(queue, n.runOutputs.keys()...)
	}
	names, variables := []string{}, []string{}
	for _, name := range g.order {
		if !active[name] {
			continue
		}
		names = append(names, name)
		if n := g.nodes[name]; n.raw || n.invalid == "" && n.runNet > 0 {
			variables = append(variables, name)
		}
	}
	exactColumns := make([]map[string]*big.Rat, len(variables))
	costs := make([]float64, len(variables))
	for column, name := range variables {
		exactColumns[column] = g.exactMaterialColumn(name)
		costs[column] = g.materialCost(name, names, exactColumns[column])
		if math.IsNaN(costs[column]) || math.IsInf(costs[column], 0) {
			return materialResult{}, qerror("Q_E_BAD_REQUEST", "物料平衡成本包含非有限值")
		}
	}
	solved, cost, err := solveMaterialProgram(ctx, names, exactColumns, func(name string) *big.Rat { return materialNumber(needs.values[name]) }, costs)
	if err != nil {
		return materialResult{}, err
	}
	// 同一配方的多个主产物只是相同执行向量的不同单位；统一到单位成本最低的表述，避免重复制造行及浮点择基改变几何。
	for i, name := range variables {
		first := g.nodes[name]
		if first.raw || solved[i].Sign() == 0 {
			continue
		}
		for j, other := range variables {
			second := g.nodes[other]
			if second.raw || first.recipe != second.recipe || first.scheme != second.scheme || costs[j] >= costs[i]-1e-10 {
				continue
			}
			ratio := exactColumns[i][other]
			if ratio == nil || ratio.Sign() <= 0 {
				continue
			}
			equivalent := true
			for _, item := range names {
				left, right := exactColumns[i][item], exactColumns[j][item]
				if left == nil {
					left = new(big.Rat)
				}
				if right == nil {
					right = new(big.Rat)
				}
				if left.Cmp(new(big.Rat).Mul(right, ratio)) != 0 {
					equivalent = false
					break
				}
			}
			if equivalent {
				solved[j].Add(solved[j], new(big.Rat).Mul(solved[i], ratio))
				solved[i].SetInt64(0)
				break
			}
		}
	}
	// 外部原料为可控供给，零成本退化解中也只能进口真实缺口，不能同时进口和丢弃同物料。
	for column, name := range variables {
		if !g.nodes[name].raw {
			continue
		}
		deficit := materialNumber(needs.values[name])
		for other, rate := range solved {
			if coefficient := exactColumns[other][name]; other != column && coefficient != nil {
				deficit.Sub(deficit, new(big.Rat).Mul(coefficient, rate))
			}
		}
		if deficit.Sign() < 0 {
			deficit.SetInt64(0)
		}
		solved[column] = deficit
	}
	executions, leftovers := map[string]*big.Rat{}, map[string]*big.Rat{}
	for column, name := range variables {
		if solved[column].Sign() > 0 {
			executions[name] = solved[column]
		}
	}
	for _, name := range names {
		remaining := new(big.Rat).Neg(materialNumber(needs.values[name]))
		for column, rate := range solved {
			if coefficient := exactColumns[column][name]; coefficient != nil {
				remaining.Add(remaining, new(big.Rat).Mul(coefficient, rate))
			}
		}
		if remaining.Sign() < 0 {
			return materialResult{}, qerror("Q_E_INFEASIBLE", fmt.Sprintf("物料平衡回代缺少%s %s/min", name, new(big.Rat).Neg(remaining).FloatString(9)))
		}
		if remaining.Sign() > 0 {
			leftovers[name] = remaining
		}
	}
	var targets []Target
	if len(req.byproductProducts) != 0 && len(leftovers) != 0 {
		var extraCost float64
		targets, extraCost = g.useByproductProducts(ctx, req, executions, leftovers)
		cost += extraCost
	}
	result, surplus := newRates(), newRates()
	for _, name := range g.order {
		if execution := executions[name]; execution != nil && execution.Sign() > 0 {
			value, _ := execution.Float64()
			result.set(name, value)
		}
		if remaining := leftovers[name]; remaining != nil && remaining.Sign() > 0 {
			value, _ := remaining.Float64()
			surplus.set(name, value)
		}
	}
	return materialResult{amounts: result, surplus: surplus, cost: cost, byproductTargets: targets}, nil
}

// materialCost 职责：计算制造及净溢出成本；使用：原订单与补料的 LP 目标；边界：需求常数不会改变最优解。
func (g *graph) materialCost(name string, names []string, column map[string]*big.Rat) float64 {
	cost := g.itemCost(name)
	for _, item := range names {
		var rate float64
		if coefficient := column[item]; coefficient != nil {
			rate, _ = coefficient.Float64()
		}
		cost += rate * g.scheme.CostWeight.ItemExtraCost[item].OverflowCost
	}
	return cost
}
