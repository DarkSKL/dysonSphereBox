package build

// 文件职责：在赤道串供候选中用同一运力目标约束出货侧取和实际交付组。
// 使用：沿用原档位，合流前先校验来源满载毛流。边界：保留原独立带、其它候选和所有物理验收。

import "DysonSphereBox/utils/exact"

// equatorialSupply 职责：限定在赤道的连续工序布局中使用余量策略。
// 使用：交付组和双侧、单侧过滤共用。边界：不接管多目标的端口计划。
func (b *builder) equatorialSupply() bool {
	if b.policy == nil || b.policy.mode != 1 || !b.policy.connectedRows.serialInputs || !b.policy.connectedRows.equatorialRows || b.flowGraph == nil {
		return false
	}
	for _, edge := range b.flowGraph.Edges {
		if edge.FlowKind == "leftover" {
			return true
		}
	}
	return false
}

// equatorialTransportLimit 职责：按原档位为赤道机排的滤料臂和成组交付带保留余量。
// 使用：只改变分支并联数量或一个交付组可合并的来源。边界：原有单源满载带仍按额定上限核验，不改标称容量。
func (b *builder) equatorialTransportLimit(capacity materialRate) materialRate {
	if b.equatorialSupply() {
		return directReserveCapacity(capacity)
	}
	return capacity
}

// equatorialTrunk 职责：两条消费行各自满载且完整时，让占满一台分拣器的末路从主带直接出货。
// 使用：另一路保留过滤臂，主带续接和两端负荷沿用原始校验。边界：共用带、回流、多来源消费和部分负荷保持原分流。
func (b *builder) equatorialTrunk(row *transportRow) *transportRoute {
	if row == nil || len(row.outputs) != 2 || !b.equatorialSupply() || b.policy.separateBelts || row.info.facts == nil ||
		row.count != row.info.MachineCount || row.count < 1 || len(row.recipe.Results) != 1 ||
		recipeHasMachineRecycle(row.recipe) || row.info.IncreasePoints != 0 || row.info.expectedMachineShare != nil {
		return nil
	}
	item := row.recipe.Results[0]
	// 保留规范取料顺序，不能把原有首路改作末路而改变实际优先级。
	for _, r := range row.outputs {
		if r == nil || r.from != row || r.to == nil || r.inputRole != recipeInputRole || r.edge.FlowKind != "internal" || r.edge.ItemID != item || len(r.directArms) != 0 ||
			r.to.count != r.to.info.MachineCount || r.to.info.facts == nil || !exact.IsPositive(r.rate) ||
			!exact.Equal(r.to.info.facts.ConfiguredRecipeInputs[item], r.rate) || b.denseMaterialNetworks != nil && len(b.denseMaterialNetworks.members[r]) != 0 {
			return nil
		}
	}
	tail := row.outputs[1]
	if !exact.Equal(tail.rate, inserterCapacityPerMinute(b.setting.InserterLv, 1)) || exact.Cmp(row.outputs[0].rate, tail.rate) >= 0 {
		return nil
	}
	return tail
}
