package build

// 文件职责：给多目标大厂的满带成品保留独立生产线，并按整行毛量组织上游原料入口。
// 使用：严格赤道窗口中的多工序密铺直连。边界：只加一次试装，所有原候选、成品交付口、机器数量和布线验证均保留。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// terminalDemandItems 职责：找出接近单带上限且完全外送的成品。
// 使用：先核对独立成品出口及共享原料，再决定是否需要串供。边界：多来源成品、联产余料和同一产品兼内用的工厂沿用原策略。
func terminalDemandItems(graph *quant.FlowGraph, capacity materialRate) map[int]bool {
	if graph == nil || !exact.IsPositive(capacity) {
		return nil
	}
	reserve := directReserveCapacity(capacity)
	targets, internal := map[int]bool{}, map[int]bool{}
	raw := map[int]materialRate{}
	shared := false
	for _, edge := range graph.Edges {
		switch edge.FlowKind {
		case "external-input":
			previous := raw[edge.ItemID]
			raw[edge.ItemID] = exact.Add(previous, edgeAmount(edge))
			if previous != nil && exact.Cmp(raw[edge.ItemID], capacity) > 0 {
				shared = true
			}
		case "internal":
			internal[edge.ItemID] = true
		case "target-output":
			if _, ok := targets[edge.ItemID]; ok {
				return nil
			}
			targets[edge.ItemID] = exact.Cmp(edgeAmount(edge), reserve) > 0
		default:
			return nil
		}
	}
	if !shared || len(targets) < 2 {
		return nil
	}
	for item, nearFull := range targets {
		if internal[item] || raw[item] != nil {
			return nil
		}
		if !nearFull {
			delete(targets, item)
		}
	}
	return targets
}

// terminalSerialLimit 职责：控制满带成品与其他目标共用原料时的试装宽度。
// 使用：把连续机排控制在赤道两侧约 13 度，避免长排受高纬度横向压缩。边界：普通单目标、非标准球面及额外物流设置保留原候选。
func (input *PreparedInput) terminalSerialLimit() float64 {
	if input == nil || input.geometry.Strategy != "strict" || len(input.request.Plan.Targets) < 2 {
		return 0
	}
	r := input.request
	s := r.SurfaceLayout
	if r.search == nil || r.search.LargeLayoutThreshold < 1 || r.Plan.MachineCount < r.search.LargeLayoutThreshold ||
		s == nil || s.polarRoot || s.GridSegment != defaultSurfaceGridSegment || s.Mode != "explicitTropic" || s.LatitudeZone != "equator" ||
		r.Setting.StationInputPilerLevel > 1 || connectedSerialTargetCount(input) != len(r.Plan.Targets) || hasCascadeOutputs(input.graph) {
		return 0
	}
	for _, p := range r.productions {
		if len(p.Outputs) != 1 || p.facts == nil || !p.facts.StrictExact {
			return 0
		}
	}
	capacity, err := transport.BeltCapacityRat(r.Setting.BeltLv)
	if err != nil || len(terminalDemandItems(input.graph, capacity)) == 0 {
		return 0
	}
	// 标准球面一周为 5×GridSegment 格，南北各 13° 共 26/360 周。
	return float64(s.GridSegment * 5 * 26 / 360)
}

// firstTerminalSerialInputs 职责：取已有的相邻工序布局，在相同的物料策略下先按整排串供。
// 使用：在常规候选去重后调用。边界：缺少对应原规格时不生成，原切片和分流候选顺序不变。
func (input *PreparedInput) firstTerminalSerialInputs(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	limit := input.terminalSerialLimit()
	if limit <= 0 {
		return specs
	}
	for _, s := range specs {
		if s.EquatorialRows {
			return specs
		}
		want := equatorialRowSpec(s.Limit)
		want.SerialInputs = false
		if s == want && s.Limit >= limit {
			s.SerialInputs, s.EquatorialRows, s.Limit = true, true, limit
			return append([]ConnectedCandidateSpec{s}, specs...)
		}
	}
	return specs
}

// terminalIngredientChoice 职责：把同时供给满带成品和其他工序的中间品分给独立完整的机器组。
// 使用：按各消费工序需求向上取整，同时确定本组每台设备所有原料的份额。边界：无整数解、已有专属组或有同机回流时返回空。
func terminalIngredientChoice(base, rows []*transportRow, parts []transportRowAllocation, graph *quant.FlowGraph, targets map[int]bool) consumerSupplyPlan {
	if len(targets) == 0 || len(base) == 0 || len(parts) < 2 {
		return consumerSupplyPlan{}
	}
	first := base[0]
	p := first.info
	if p.facts == nil || !p.facts.StrictExact || p.MachineCount < 2 || p.IncreasePoints != 0 || len(first.recipe.Results) != 1 ||
		len(p.Inputs) == 0 || len(p.Outputs) != 1 || recipeHasMachineRecycle(first.recipe) {
		return consumerSupplyPlan{}
	}
	for _, part := range parts {
		if part.to < 0 || part.to >= len(rows) || !targets[rows[part.to].info.MainItemID] {
			continue
		}
		width := unassignedSupplyWidth(base)
		if width > 0 {
			return splitSupplyByDemand(p, first.recipe.Results[0], width, rows, parts, graph, internalDemandOnly)
		}
		break
	}
	return consumerSupplyPlan{}
}

// acceptsTerminalSerialInputs 职责：只允许实际枚举的多目标串供规格。使用：装配时复核。边界：不能通过串供开关启用其他模板。
func (input *PreparedInput) acceptsTerminalSerialInputs(spec ConnectedCandidateSpec) bool {
	limit := input.terminalSerialLimit()
	if limit <= 0 {
		return false
	}
	wanted := equatorialRowSpec(limit)
	wanted.EquatorialRows, wanted.ObjectiveBound = true, spec.ObjectiveBound
	return spec == wanted
}
