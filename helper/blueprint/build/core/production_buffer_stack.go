package build

// 文件职责：将单一成品的出塔前缓存做成直通分流器上方的小型储物仓。
// 使用：装配和最终核验共用同一适用范围。边界：不假设箱内有库存，不增加额定运力，不接多物料和分配支路。

import (
	"slices"

	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// permitsStackedOutputBuffer 职责：识别可直接穿过分流器的单层终端产物带。
// 使用：仅物流站模式的独占固体目标出口。边界：叠箱返回的货物按单件计算，整行配置满载也必须由单层带独立承载。
func (b *builder) permitsStackedOutputBuffer(buffer *productionBuffer) bool {
	if !b.setting.EnableIntermediateBuffer || b.policy == nil || (b.policy.mode != 3 && b.policy.mode != 4) ||
		b.setting.UseMixed || bufferFluid(buffer.item) {
		return false
	}
	// 高纬跨带的紧凑塔区需同时保留监测直段与坡道接近距离。
	// 分流器改变了箱体占位和接线落点，沿用已验证的塔区窗口结构。
	// 同时试装直通共享工序和塔口的独立候选，保留原塔排作为后续回退。
	if b.policy.branchBuffers == nil && b.compactBufferLayout() && b.setting.DisableVerticalBelts && b.setting.EnableFlowMonitor && b.generationCtx != nil {
		native, _ := b.generationCtx.Value(densityPolarRootKey{}).(bool)
		expand, _ := b.generationCtx.Value(denseAdjacentLatitudeKey{}).(bool)
		zone, _ := b.generationCtx.Value(densityLatitudeKey{}).(string)
		if selection, ok := densityLatitudeSelectionFor(zone); native && expand && ok && selection.tier >= 3 {
			return false
		}
	}
	row := buffer.row
	if row == nil || len(row.recipe.Results) != 1 || row.recipe.Results[0] != buffer.item ||
		recipeHasMachineRecycle(row.recipe) || len(row.outputs) != 1 {
		return false
	}
	route := row.outputs[0]
	if route == nil || route.to != nil || route.edge.ItemID != buffer.item || route.edge.FlowKind != "target-output" ||
		!exact.IsPositive(route.rate) || exact.Cmp(route.rate, buffer.rate) > 0 {
		return false
	}
	// 塔口集装只影响出塔原料。入塔前新生产的成品由机器分拣器重新放上单层带，
	// 喷涂配方也按增产后的配置毛量逐行复算，不能借用出塔堆叠额度。
	if (b.setting.StationInputPilerLevel > 1 || row.info.IncreasePoints != 0) && !b.freshSingleLayerOutput(buffer, route) {
		return false
	}
	capacity, err := transport.BeltCapacityRat(b.setting.BeltLv)
	return err == nil && exact.Cmp(buffer.rate, capacity) <= 0
}

// buildStackedOutputBuffer 职责：将原生储物仓底槽接至双层直通分流器顶槽。
// 使用：沿用配送设施的 Model39 与 Model51 叠放关系。边界：只接地面 0 入 2 出，另一层不接带，主带不经过取放臂。
func (b *builder) buildStackedOutputBuffer(buffer *productionBuffer) error {
	gate := b.recycleGate(0, 0, 2, 0)
	gate.record.ModelIndex = 39
	intake, err := b.buildBufferGatePort(gate, 0, true)
	if err != nil {
		return err
	}
	outlet, err := b.buildBufferGatePort(gate, 2, false)
	if err != nil {
		return err
	}
	box := b.make(2101, 0, 0, 2)
	box.record.Yaw, box.record.Yaw2 = 0, 0
	box.record.Parameters = make([]int32, 110)
	for _, node := range []*placed{gate, box} {
		node.record.InputFromSlot, node.record.InputToSlot = 15, 14
		node.record.OutputFromSlot, node.record.OutputToSlot = 15, 14
	}
	box.input = gate
	buffer.store, buffer.gates = box, []*placed{gate}
	buffer.intake, buffer.outlet = intake, outlet
	buffer.main = append(append(slices.Clone(intake), gate), outlet...)
	return nil
}

// validStackedOutputBuffer 职责：从已落位对象重建单带主通道和唯一上叠关系。
// 使用：通用存活、断链和带等级核验之后。边界：与 validateBufferIsolation 共同拒绝换箱、换槽、额外分支或锁仓。
func (b *builder) validStackedOutputBuffer(buffer *productionBuffer) bool {
	if (!b.permitsStackedOutputBuffer(buffer) && !b.permitsIntermediateStackedBuffer(buffer)) || len(buffer.gates) != 1 || len(buffer.inArms)+len(buffer.outArms) != 0 ||
		len(buffer.storeIntake)+len(buffer.storeOutlet) != 0 || len(buffer.intake) == 0 || len(buffer.outlet) == 0 {
		return false
	}
	box, gate := buffer.store, buffer.gates[0]
	if gate == nil || gate.record.ItemID != 2020 || gate.record.ModelIndex != 39 || gate.input != nil || gate.output != nil ||
		!slices.Equal(gate.record.Parameters, []int32{0, 0, 1, 0, 4, 0}) ||
		box == nil || box.record.ItemID != 2101 || box.record.ModelIndex != 51 || box.input != gate || box.output != nil ||
		box.a.x != gate.a.x || box.a.y != gate.a.y || box.a.z-gate.a.z != 2 || len(box.record.Parameters) != 110 {
		return false
	}
	for _, node := range []*placed{gate, box} {
		if node.record.InputFromSlot != 15 || node.record.InputToSlot != 14 || node.record.OutputFromSlot != 15 ||
			node.record.OutputToSlot != 14 || node.record.FilterID != 0 {
			return false
		}
	}
	for _, value := range box.record.Parameters {
		if value != 0 {
			return false
		}
	}
	n := len(buffer.intake)
	if len(buffer.main) != n+1+len(buffer.outlet) || buffer.main[n] != gate ||
		!slices.Equal(buffer.main[:n], buffer.intake) || !slices.Equal(buffer.main[n+1:], buffer.outlet) {
		return false
	}
	// 运输省料可能已按实物流量降档，只按最终记录中最低档带的单层运力验收。
	level := b.setting.BeltLv
	for i, node := range buffer.main {
		if i != n {
			if node == nil || !surfaceIsBelt(node.record.ItemID) {
				return false
			}
			level = min(level, int(node.record.ItemID)-2000)
		}
	}
	capacity, err := transport.BeltCapacityRat(level)
	if err != nil || exact.Cmp(buffer.rate, capacity) > 0 {
		return false
	}
	in, out := buffer.intake[n-1], buffer.outlet[0]
	return in.output == gate && in.record.OutputToSlot == 0 && out.input == gate && out.record.InputFromSlot == 2
}

// freshSingleLayerOutput 职责：核验机器新产出的成品流不依赖原料堆叠和额外喷涂。
// 使用：仅在已确认唯一成品口、无回流时调用。边界：不覆盖集装分拣器，增产后整行毛流不得截断或折减。
func (b *builder) freshSingleLayerOutput(buffer *productionBuffer, route *transportRoute) bool {
	row := buffer.row
	p := row.info
	if route.from != row || route.edge.ConsumptionTier > 0 || len(row.recycles) != 0 || row.selfSpray != nil ||
		b.setting.InserterLv < 1 || b.setting.InserterLv > 3 || p.facts == nil || !p.facts.StrictExact ||
		row.count < 1 || row.count > p.MachineCount {
		return false
	}
	gross := p.facts.ConfiguredGrossOutputs[buffer.item]
	return exact.IsPositive(gross) && exact.Equal(gross, p.facts.ConfiguredNetOutputs[buffer.item]) &&
		exact.Equal(buffer.rate, exact.Mul(gross, exact.Frac(int64(row.count), int64(p.MachineCount))))
}
