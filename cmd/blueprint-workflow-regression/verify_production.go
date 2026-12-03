package main

// 文件职责：核对生成密度、物流端口和额定产能。使用：解码蓝图与量化输入逐项对照。边界：额定速率由配置推导，游戏供料与电力另行决定。

import (
	"crypto/sha256"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// verifiedProductionRate 职责：保存逐产线主产物期望与实际台数的额定能力。使用：定位产能及量化取整差异。边界：均按每分钟计，配置能力依赖实际供料、供电和出货。
type verifiedProductionRate struct {
	// ProductionIndex、ItemID 职责：定位量化产线和主产物。使用：配对明细。边界：索引属于本次量化方案。
	ProductionIndex int `json:"productionIndex"`
	ItemID          int `json:"itemId"`
	// PlannedPerMinute、ConfiguredPerMinute 职责：记录需求和解码实体复算能力。使用：核对设备满足需求。边界：不声称游戏实测。
	PlannedPerMinute    float64 `json:"plannedPerMinute"`
	ConfiguredPerMinute float64 `json:"configuredPerMinute"`
}

// verifyDensity 职责：核对密度报告、蓝图摘要和逐行覆盖。使用：密度规范化后。边界：单机或单列可以维持 dense 且 Applied 为 false。
func verifyDensity(plan quant.Result, result build.Result, density string, row *caseResult) error {
	report := result.DensityReport
	if report == nil || report.Requested != density || report.ProfileVersion != build.DensityProfileVersion ||
		report.BlueprintSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(result.Blueprint))) ||
		report.LayoutEnvelopeArea != row.EnvelopeAreaGrid2 || len(report.Productions) != len(plan.Productions) {
		return fmt.Errorf("密度报告缺失或与请求、编码结果及布局度量不一致")
	}
	row.DensityApplied = &report.Applied
	seen := make(map[int]bool, len(report.Productions))
	referenceUsed := false
	for _, coverage := range report.Productions {
		i := coverage.ProductionIndex
		if i < 0 || i >= len(plan.Productions) || seen[i] {
			return fmt.Errorf("密度报告中的产线 %d 越界或重复", i)
		}
		seen[i] = true
		production := plan.Productions[i]
		paired, rows, single, reference := coverage.PairedMachines, coverage.RowMachines, coverage.SingleMachines, coverage.ReferenceMachines
		if coverage.MachineID != production.MachineID || coverage.MachineCount != production.MachineCount ||
			paired < 0 || paired > coverage.MachineCount || rows < 0 || rows > coverage.MachineCount ||
			single < 0 || single > coverage.MachineCount || reference < 0 || reference > paired+single {
			return fmt.Errorf("产线 %d 的密度布局及机器计数与量化不符", i)
		}
		if density == "standard" && (report.Applied || paired+rows+single != 0) ||
			density == "dense" && (paired+rows+single != coverage.MachineCount || (!report.Applied && paired+rows > 0)) {
			return fmt.Errorf("产线 %d 的密度覆盖与实际应用状态不符", i)
		}
		referenceUsed = referenceUsed || reference > 0
	}
	if referenceUsed != (report.ReferenceSourceSHA256 != "") {
		return fmt.Errorf("密度参考单元计数与来源摘要不符")
	}
	return nil
}

// verifyLogistics 职责：按公开模式查验设施及规范物料份额。使用：严格解码后。边界：塔和配送器可通过库存及机队衔接，内部份额不能据此标成已经游戏实测或强制为实体直连。
func verifyLogistics(plan quant.Result, buildings []blueprint.Building, summary *build.LogisticsSummary, row *caseResult) error {
	mode := row.Case.Mode
	switch mode {
	case 1:
		if row.TowerCount != 0 || row.DistributorCount != 0 {
			return fmt.Errorf("机器直连模式出现物流塔或配送器")
		}
	case 2:
		if row.TowerCount != 0 || row.DistributorCount == 0 {
			return fmt.Errorf("配送模式必须有配送器且不能有物流塔")
		}
		for _, building := range buildings {
			if building.ItemID != 2107 {
				continue
			}
			box := int(building.InputObjIdx)
			if box < 0 || box >= len(buildings) || buildings[box].Index != building.InputObjIdx ||
				buildings[box].ItemID != 2101 || building.InputFromSlot != 13 || building.InputToSlot != 0 || building.FilterID <= 0 {
				return fmt.Errorf("配送器 %d 缺少匹配的储物箱连接或物料过滤", building.Index)
			}
		}
	case 3, 4:
		stationID := int16(2100 + mode)
		if row.TowerCount == 0 || row.EntityCountsByItem[stationID] != row.TowerCount || row.DistributorCount != 0 {
			return fmt.Errorf("塔原型 %d 及数量不符合模式 %d", stationID, mode)
		}
	default:
		return fmt.Errorf("模式 %d 不属于公开生成接口", mode)
	}

	graph, err := quant.BuildFlowGraph(plan)
	if err != nil {
		return err
	}
	capacity, err := transport.BeltCapacityPerMinute(summary.BeltLevel)
	if err != nil || capacity != summary.BeltCapacityPerMinute || summary.FlowGraphDigest != graph.Digest {
		return fmt.Errorf("公布的物流图摘要或实际带级容量不一致")
	}
	edges := make(map[string]quant.FlowEdge, len(graph.Edges))
	for _, edge := range graph.Edges {
		edges[edge.ID] = edge
	}
	totals := make(map[string]float64, len(edges))
	for _, lane := range summary.Lanes {
		edge, ok := edges[lane.EdgeID]
		if !ok || lane.ItemID != edge.ItemID || lane.SourceNodeID != edge.SourceNodeID ||
			lane.TargetNodeID != edge.TargetNodeID || lane.FlowKind != edge.FlowKind || len(lane.BuildingIndices) == 0 ||
			!positive(lane.RatePerMinute) || !positive(lane.CapacityPerMinute) || lane.RatePerMinute > lane.CapacityPerMinute+1e-6 {
			return fmt.Errorf("物流线路 %q 的物料边、实体证据或流量与能力不符", lane.EdgeID)
		}
		if mode == 1 && edge.FlowKind == "internal" && !lane.InternalConnected {
			return fmt.Errorf("机器直连的内部物料边 %q 缺少实体接通证明", lane.EdgeID)
		}
		for _, index := range lane.BuildingIndices {
			if index < 0 || index >= len(buildings) {
				return fmt.Errorf("物流线路 %q 引用了不存在的建筑 %d", lane.EdgeID, index)
			}
		}
		totals[lane.EdgeID] += lane.RatePerMinute
	}
	portRates := make(map[string]float64, len(edges))
	boundaryRates := make(map[string]map[int]float64)
	for _, port := range summary.ExternalPorts {
		edge, ok := edges[port.EdgeID]
		if !ok || edge.FlowKind == "internal" || port.Kind != edge.FlowKind || port.ItemID != edge.ItemID ||
			!positive(port.RatePerMinute) || port.BuildingIndex < 0 || port.BuildingIndex >= len(buildings) {
			return fmt.Errorf("外部端口 %q 的物料、方向、流量或引用无效", port.EdgeID)
		}
		record := buildings[port.BuildingIndex]
		point := record.LocalOffset
		if port.AreaIndex != int(record.AreaIndex) || port.X != float64(point.X) || port.Y != float64(point.Y) || port.Z != float64(point.Z) {
			return fmt.Errorf("外部端口 %q 的区域或局部坐标与编码建筑不符", port.EdgeID)
		}
		if address := port.StationPort; address != nil {
			index := address.StationIndex
			if (mode != 3 && mode != 4) || index < 0 || index >= len(buildings) ||
				buildings[index].ItemID != int16(2100+mode) || address.Slot < 0 || address.Slot >= 12 {
				return fmt.Errorf("外部端口 %q 的物流塔槽引用无效", port.EdgeID)
			}
		}
		portRates[port.EdgeID] += port.RatePerMinute
		if boundaryRates[port.Kind] == nil {
			boundaryRates[port.Kind] = make(map[int]float64)
		}
		boundaryRates[port.Kind][port.ItemID] += port.RatePerMinute
	}
	for _, edge := range graph.Edges {
		tolerance := math.Max(1e-6, edge.RatePerMinute*1e-8)
		if math.Abs(totals[edge.ID]-edge.RatePerMinute) > tolerance ||
			(edge.FlowKind != "internal" && math.Abs(portRates[edge.ID]-edge.RatePerMinute) > tolerance) {
			return fmt.Errorf("物料边 %q 的线路或对外端口份额不守恒", edge.ID)
		}
	}
	row.BoundaryRates = boundaryRates
	return nil
}

// verifyMachines 职责：从解码实体和绑定逐行核对设备、配方和满负荷能力。使用：容量验收；边界：期望需求沿用可信量化，额定能力按原版原型重算。
func verifyMachines(plan quant.Result, result build.Result, buildings []blueprint.Building, row *caseResult) error {
	dataset, err := quant.LoadVanillaDataset(plan.Dataset)
	if err != nil {
		return err
	}
	if len(result.Bindings) != len(plan.Productions) || result.Statistics.ProductionMachineCount != plan.MachineCount {
		return fmt.Errorf("量化、生成绑定或统计的制造设备数量不匹配")
	}
	seenProductions := make(map[int]bool, len(result.Bindings))
	seenMachines := make(map[int]bool, plan.MachineCount)
	rates := make([]verifiedProductionRate, len(plan.Productions))
	assigned := make(map[int]int, len(buildings))
	for _, entity := range result.SharedBuildingIndices {
		if _, exists := assigned[entity]; exists || entity < 0 || entity >= len(buildings) {
			return fmt.Errorf("共用建筑 %d 越界或重复绑定", entity)
		}
		assigned[entity] = -1
	}
	for _, binding := range result.Bindings {
		index := binding.ProductionIndex
		if index < 0 || index >= len(plan.Productions) || seenProductions[index] {
			return fmt.Errorf("产线绑定 %d 无效或重复", index)
		}
		seenProductions[index] = true
		for _, entity := range binding.BuildingIndices {
			if _, exists := assigned[entity]; exists || entity < 0 || entity >= len(buildings) {
				return fmt.Errorf("产线 %d 的建筑 %d 越界或重复绑定", index, entity)
			}
			assigned[entity] = index
		}
		production := plan.Productions[index]
		capacity, err := quant.ValidatedProductionCapacity(dataset, production)
		if err != nil {
			return err
		}
		configured := capacity.OutputPerMachinePerMinute * float64(len(binding.MachineIndices))
		if len(binding.MachineIndices) != production.MachineCount || production.Capacity == nil ||
			!positive(configured) || !positive(production.OutputCount) || configured+1e-7 < production.OutputCount {
			return fmt.Errorf("产线 %d 配方 %d 的实体台数或能力不足", index, production.RecipeID)
		}
		for _, entity := range binding.MachineIndices {
			if owner, assignedToLine := assigned[entity]; !assignedToLine || owner != index || seenMachines[entity] ||
				int(buildings[entity].ItemID) != production.MachineID || int(buildings[entity].RecipeID) != production.RecipeID {
				return fmt.Errorf("产线 %d 的实体 %d 无效、重复或原型/配方不匹配", index, entity)
			}
			seenMachines[entity] = true
		}
		rates[index] = verifiedProductionRate{ProductionIndex: index, ItemID: production.MainItemID,
			PlannedPerMinute: production.OutputCount, ConfiguredPerMinute: configured}
	}
	if len(assigned) != len(buildings) || len(seenMachines) != plan.MachineCount {
		return fmt.Errorf("最终实体或制造设备绑定计数与蓝图或量化不符")
	}
	for index, entity := range buildings {
		if kind, _ := quant.MachineKind(int(entity.ItemID)); kind > 0 && !seenMachines[index] {
			return fmt.Errorf("制造实体 %d 无产线绑定", index)
		}
	}
	row.VerifiedMachines = len(seenMachines)
	row.ProductionRates = rates
	return nil
}
