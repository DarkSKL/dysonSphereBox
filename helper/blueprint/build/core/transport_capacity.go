package build

// 文件职责：核验机器产能、配方端口与分拣器吞吐上限。
// 使用：装配前复核量化结果，运输行规划按约束分流。
// 边界：只校验已有配置，保持物料流量与错误分类不变。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// validateProductionCapacity 职责：拒绝量化取整后机器总能力不足的陈旧方案；使用：mode1 端口规划前；边界：不修改量化机器数，精确快照逐分数复核。
func validateProductionCapacity(p productionLine, dataset *quant.Dataset) error {
	if err := quant.VerifyProductionCapacity(dataset, p.Production); err != nil {
		return &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: err.Error()}
	}
	_, err := validateProductionPorts(p, dataset)
	return err
}

// validateProductionPorts 职责：核对整数台数和有效物料端点；使用：能力重算通过后的同版本生产事实；边界：直接调用者须先独立核对原型配置。
func validateProductionPorts(p productionLine, dataset *quant.Dataset) (quant.Recipe, error) {
	if _, ok := dataset.RecipeByID[p.RecipeID]; !ok || p.MachineCount <= 0 {
		return quant.Recipe{}, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("产线配方 %d 或机器数量无效", p.RecipeID)}
	}
	if exact.Cmp(exact.Int(int64(p.MachineCount)), p.facts.ExactMachineCount) < 0 {
		return quant.Recipe{}, &blueprint.Error{Code: "GEN_E_MACHINE_CAPACITY", Message: fmt.Sprintf("配方 %d 取整机器 %d 少于精确需求 %.6f，拒绝欠能力蓝图", p.RecipeID, p.MachineCount, exact.Float64(p.facts.ExactMachineCount))}
	}
	r, err := datasetRecipeForProduction(dataset, p)
	if err != nil {
		return quant.Recipe{}, err
	}
	inputIDs, outputIDs := map[int]bool{}, map[int]bool{}
	for _, id := range r.Items {
		inputIDs[id] = true
	}
	if spray := productionSprayItem(p); spray > 0 {
		// 量化净输入包含喷涂剂，实体由喷涂机附加供剂带接收，不占机器配方槽。
		inputIDs[spray] = true
	}
	for _, id := range r.Results {
		outputIDs[id] = true
	}
	for _, flow := range p.Inputs {
		if !inputIDs[flow.ItemID] || !exact.IsPositive(itemAmount(flow)) {
			return quant.Recipe{}, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("配方 %d 的原料流 %d 不在配方或速率无效", p.RecipeID, flow.ItemID)}
		}
	}
	for _, flow := range p.Outputs {
		if !outputIDs[flow.ItemID] || !exact.IsPositive(itemAmount(flow)) {
			return quant.Recipe{}, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("配方 %d 的产物流 %d 不在配方或速率无效", p.RecipeID, flow.ItemID)}
		}
	}
	return r, nil
}

// finitePositive 职责：检查量化流量为有限正数；使用：生成前快照校验；边界：不改变量化值或补造流量。
func finitePositive(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

// transportAllocationError 职责：为端口分配失败补充物料和边信息；使用：流量规划失败；边界：不得返回已装配的局部结果。
func transportAllocationError(edge quant.FlowEdge, rate materialRate, reason string) error {
	return &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: fmt.Sprintf("物品 %d、边 %s、%s/min：%s", edge.ItemID, edge.ID, exact.CanonicalKey(rate), reason)}
}

// inserterCapacityPerMinute 职责：提供已核对普通分拣器的单臂保守吞吐；使用：端口与过滤分支；边界：按已验证等级、跨度和原版 tick 核算，未知档位容量为零。
func inserterCapacityPerMinute(level, reach int) materialRate {
	capacity, err := transport.InserterCapacityRat(level, reach)
	if err != nil {
		return exact.Zero()
	}
	return capacity
}
