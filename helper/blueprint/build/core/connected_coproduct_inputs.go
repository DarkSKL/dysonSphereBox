package build

// 文件职责：为有真实联产余料出口的大型直连工厂补充原料短链串供。
// 使用：原生窗口首个候选与独立装配。边界：复用密铺的带宽、连通、出口和碰撞证明，保留原方案顺序与退路。

import (
	"slices"

	"DysonSphereBox/utils/exact"
)

// usesCoproductSerialInputs 职责：将外供短链限定在已有的原生窗口。使用：枚举与装配。边界：其他窗口保持原路线。
func (input *PreparedInput) usesCoproductSerialInputs() bool {
	return input != nil && input.geometry.Strategy == "native-window" && input.preferCoproductSerialWindow()
}

// preferCoproductSerialWindow 职责：辨别可以将外部输入按近端机排独立串接的多工序工厂。
// 使用：候选和装配共用。边界：单工序、没有余料的双向供料、受限坡道和高纬狭窄区域不调整。
func (input *PreparedInput) preferCoproductSerialWindow() bool {
	if input == nil {
		return false
	}
	req := input.request
	if len(req.productions) < 2 || req.search == nil || req.search.LargeLayoutThreshold < 1 || req.Plan.MachineCount < req.search.LargeLayoutThreshold ||
		req.Setting.DisableVerticalBelts || req.Setting.StationInputPilerLevel > 1 || req.SurfaceLayout == nil ||
		!req.SurfaceLayout.ExpandAdjacent || !connectedSerialInputsEligible(input) {
		return false
	}
	zone, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || zone.tier != 1 || zone.position != "center" {
		return false
	}

	sources := map[string]int{}
	for _, node := range input.graph.Nodes {
		if node.Kind == "production" && node.ProductionIndex >= 0 && node.ProductionIndex < len(req.productions) && len(req.productions[node.ProductionIndex].Outputs) > 1 {
			sources[node.ID] = node.ProductionIndex
		}
	}
	// 两个联产源可能向同一物品供料，必须联合切分内需和外送，不能只缩短原料链。
	if len(sources) != 1 && directTailFor(req, input.graph).item == 0 {
		return false
	}
	for _, edge := range input.graph.Edges {
		index, ok := sources[edge.SourceNodeID]
		if !ok || edge.FlowKind != "leftover" || !exact.IsPositive(edgeAmount(edge)) {
			continue
		}
		for _, out := range req.productions[index].Outputs {
			if out.ItemID == edge.ItemID {
				return true
			}
		}
	}
	return false
}

// firstCoproductSerialInputs 职责：在同一窗口和机排宽度上试一次外供短链。
// 使用：已有一般候选完成去重后。边界：不接管直递、独立工厂或侧架，不删除既有候选。
func (input *PreparedInput) firstCoproductSerialInputs(specs []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	if len(specs) == 0 || !input.usesCoproductSerialInputs() {
		return specs
	}
	for _, spec := range specs {
		if spec.GroundRow || spec.MachineDirect != nil || spec.MallCells.MachinesPerCell > 0 || spec.BufferedShelf {
			continue
		}
		if spec.SerialInputs {
			return specs
		}
		spec.SerialInputs = true
		if slices.Contains(specs, spec) {
			return specs
		}
		return append([]ConnectedCandidateSpec{spec}, specs...)
	}
	return specs
}

// coproductChainLimit 职责：按整组独立出料的带宽缩短外供机排链。
// 使用：仅计算原生窗口中额外的串供候选。边界：内部供料和配置能力不变，外部每组仍通过真实带宽和全路线检查。
func coproductChainLimit(rows []*transportRow, capacity materialRate) int {
	limit, source := 4, -1
	multiple, wideTail := false, false
	for _, r := range rows {
		if len(r.info.Outputs) != 2 {
			continue
		}
		if source < 0 {
			source = r.owner
		}
		multiple = multiple || source != r.owner
		if r.committedItem == 0 || r.info.expectedMachineShare == nil {
			wideTail = wideTail || r.count == 1 && exact.Cmp(r.info.netOutputs[r.info.MainItemID], capacity) > 0
			continue
		}
		// 已有独占组时缩短外供路线，超过两带总量时只串供相邻两排。
		limit = min(limit, 3)
		if exact.Cmp(r.info.netOutputs[r.committedItem], exact.Mul(capacity, exact.Int(2))) > 0 {
			limit = 2
		}
	}
	// 多源共供的独立尾机面对多带外送时，最多将原料接入相邻两排，限制上游共用的跨度。
	if multiple && wideTail {
		return 2
	}
	return limit
}
