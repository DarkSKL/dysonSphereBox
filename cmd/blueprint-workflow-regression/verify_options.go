package main

// 文件职责：用发布实体和最终规则核对可选配置。使用：发布蓝图的结构、物料和机器核验之后。边界：只计入真实设施，不推定游戏供电、库存和运行产量。

import (
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// verifiedOptions 职责：记录已核验的可选设施与机器参数。使用：按同一配置比较回归结果。边界：结果描述解码实体和离线规则。
type verifiedOptions struct {
	// PowerPoles、PowerNetworks 职责：记录感应塔实物和引擎覆盖的电网数。使用：检查开关。边界：不计外部电源。
	PowerPoles    int `json:"powerPoles"`
	PowerNetworks int `json:"powerNetworks"`
	// FlowMonitors、DeliveryRateMonitors 职责：记录同带有宿主的监测器及带交付净速率期望的子集。使用：检查监测覆盖。边界：期望值不表示实际测产。
	FlowMonitors         int `json:"flowMonitors"`
	DeliveryRateMonitors int `json:"deliveryRateMonitors"`
	// BufferBoxes、BufferTanks 职责：记录已识别主带旁路的固体和流体库存。使用：验证可选缓存。边界：配送箱和直接交付箱另计。
	BufferBoxes      int `json:"bufferBoxes"`
	BufferTanks      int `json:"bufferTanks"`
	DistributorBoxes int `json:"distributorBoxes"`
	DeliveryBoxes    int `json:"deliveryBoxes"`
	// Coaters、SprayedLines 职责：记录喷涂机、实际配方喷涂参数和对应供剂品种。使用：区分额外产出、加速和特殊配方。边界：共享喷涂机不按产线重复计数。
	Coaters      int                 `json:"coaters"`
	SprayedLines []verifiedSprayLine `json:"sprayedLines,omitempty"`
	// RemoteStations、DedicatedWarperSlots、ReusedWarperSlots 职责：记录星际业务塔及两种补给槽。使用：对照翘曲器开关。边界：只证明已配置的库存上限和供需角色。
	RemoteStations       int `json:"remoteStations"`
	DedicatedWarperSlots int `json:"dedicatedWarperSlots"`
	ReusedWarperSlots    int `json:"reusedWarperSlots"`
	// StackedFeedTowers、MaxStationFeedStack 职责：记录明确设置多层货包的塔及最大层数。使用：对照塔集装科技场景。边界：自动、单层及外置集装机不计入。
	StackedFeedTowers   int `json:"stackedFeedTowers"`
	MaxStationFeedStack int `json:"maxStationFeedStack,omitempty"`
}

// verifiedSprayLine 职责：对应采用喷涂的真实产线和全部机器。使用：确认机器模式已按量化写入。边界：Mode 是量化模式，剂量点数来自可信配方配置。
type verifiedSprayLine struct {
	// ProductionIndex、Mode、DoseItemID、Points、MachineCount 职责：保存产线、模式、剂种、等级和实体台数。使用：逐产线比较。边界：机器参数只编码游戏模式，不编码剂库存。
	ProductionIndex int `json:"productionIndex"`
	Mode            int `json:"mode"`
	DoseItemID      int `json:"doseItemId"`
	Points          int `json:"points"`
	MachineCount    int `json:"machineCount"`
}

// optionGeometry 职责：索引最终建筑记录和真实连接。使用：可选设施的独立核验。边界：对象引用按记录编号，机器绑定和物流端口仍按数组下标。
type optionGeometry struct {
	// records、entering、leaving 职责：定位记录、声明输出到该记录的实体和声明从该记录输入的实体。使用：箱臂、罐口及分流器。边界：只记录非负引用。
	records  map[int32]blueprint.Building
	entering map[int32][]blueprint.Building
	leaving  map[int32][]blueprint.Building
}

// verifyOptions 职责：将可选请求与已发布配置对应。使用：严格解码和机器绑定通过后。边界：同时核对最终审计和实体，失败不发布通过记录。
func verifyOptions(plan quant.Result, result build.Result, buildings []blueprint.Building, row *caseResult) error {
	evidence := &verifiedOptions{PowerPoles: row.EntityCountsByItem[2201], PowerNetworks: result.RuleAudit.PowerNetworkCount,
		FlowMonitors: row.EntityCountsByItem[2030], Coaters: row.EntityCountsByItem[2313]}
	row.Options = evidence
	powerRequested := row.Case.Setting.NeedPower == nil || *row.Case.Setting.NeedPower
	powerFacilities := 0
	for item := int16(2201); item <= 2213; item++ {
		powerFacilities += row.EntityCountsByItem[item]
	}
	// power-coverage 的 passed/unverified 已按请求核对，此处要求同一发布蓝图含对应实物。
	if powerRequested && (evidence.PowerPoles == 0 || evidence.PowerNetworks != 1) ||
		!powerRequested && (powerFacilities != 0 || evidence.PowerNetworks != 0) {
		return fmt.Errorf("供电开关与实际电力设施 %d 座或电网 %d 个不符", powerFacilities, evidence.PowerNetworks)
	}

	proofs := make(map[string]bool, len(result.LogisticsSummary.Checks))
	for _, check := range result.LogisticsSummary.Checks {
		previous, seen := proofs[check.RuleID]
		proofs[check.RuleID] = check.Status == "passed" && (!seen || previous)
	}
	geometry := optionGeometry{records: make(map[int32]blueprint.Building, len(buildings)),
		entering: make(map[int32][]blueprint.Building), leaving: make(map[int32][]blueprint.Building)}
	for _, building := range buildings {
		geometry.records[building.Index] = building
		if building.InputObjIdx >= 0 {
			geometry.leaving[building.InputObjIdx] = append(geometry.leaving[building.InputObjIdx], building)
		}
		if building.OutputObjIdx >= 0 {
			geometry.entering[building.OutputObjIdx] = append(geometry.entering[building.OutputObjIdx], building)
		}
	}
	setting := row.Case.Setting
	if err := verifyFlowMonitorOption(setting.EnableFlowMonitor, row.Case.Mode, buildings, geometry, result.LogisticsSummary, proofs, evidence); err != nil {
		return err
	}
	if err := verifyBufferOption(setting.EnableIntermediateBuffer, buildings, geometry, result.LogisticsSummary, proofs["production-buffers"], evidence); err != nil {
		return err
	}
	if err := verifySprayOptions(plan, result.Bindings, buildings, proofs["final-machine-material-access"], evidence); err != nil {
		return err
	}
	if err := verifyStationFeedStack(setting.StationInputPilerLevel, buildings,
		proofs["station-dedicated-input-stacks"] || proofs["station-stack-fields"], evidence); err != nil {
		return err
	}
	return verifyWarperOption(row.Case.Mode == 4 && setting.RequestStationWarpers, buildings, evidence)
}

// optionIsBelt 职责：识别本验收的三个原版传送带原型。使用：连接分类。边界：不推测模组原型。
func optionIsBelt(building blueprint.Building) bool {
	return building.ItemID >= 2001 && building.ItemID <= 2003
}

// optionIsInserter 职责：识别本验收的四级原版分拣器。使用：核对取放和机器带。边界：不推测模组原型。
func optionIsInserter(building blueprint.Building) bool {
	return building.ItemID >= 2011 && building.ItemID <= 2014
}

// verifyFlowMonitorOption 职责：复核监测器的唯一真实宿主及交付监测净速率。使用：最终监测覆盖证明配合解码记录。边界：只在存在独立物料带时要求覆盖，普通监测沿用无参数默认值。
func verifyFlowMonitorOption(enabled bool, mode int, buildings []blueprint.Building, geometry optionGeometry, summary *build.LogisticsSummary, proofs map[string]bool, evidence *verifiedOptions) error {
	proof := proofs["final-flow-monitor-coverage"]
	sharedDeliveries := mode == 1 && proofs["left-boundary-shared-deliveries"]
	if !enabled {
		if evidence.FlowMonitors != 0 || proof {
			return fmt.Errorf("未启用流速监测却发布了监测器或覆盖记录")
		}
		return nil
	}
	type position struct {
		area  int8
		point blueprint.Point
	}
	beltsAt := make(map[position][]blueprint.Building)
	eligible := len(summary.RateAnnotations) > 0
	for _, record := range buildings {
		if optionIsBelt(record) {
			key := position{record.AreaIndex, record.LocalOffset}
			beltsAt[key] = append(beltsAt[key], record)
		}
		if optionIsInserter(record) {
			input, output := geometry.records[record.InputObjIdx], geometry.records[record.OutputObjIdx]
			eligible = eligible || input.RecipeID > 0 && optionIsBelt(output) || output.RecipeID > 0 && optionIsBelt(input)
		}
	}
	type delivery struct {
		item int
		rate float64
	}
	deliveries := make(map[int32]delivery)
	for _, port := range summary.ExternalPorts {
		record := buildings[port.BuildingIndex]
		eligible = eligible || (mode == 1 && optionIsBelt(record))
		if port.Kind == "target-output" || port.Kind == "leftover" {
			index := record.Index
			group := deliveries[index]
			if group.item != 0 && group.item != port.ItemID {
				group.item = -1
			} else {
				group.item = port.ItemID
			}
			group.rate += port.RatePerMinute
			deliveries[index] = group
		}
	}
	hasMonitors := evidence.FlowMonitors > 0
	if proof != hasMonitors || (eligible && !proof) {
		return fmt.Errorf("启用流速监测后缺少真实监测器或最终监测覆盖证明")
	}
	claimed := make(map[int32]bool, evidence.FlowMonitors)
	rateMonitored := make(map[int32]bool, len(deliveries))
	for _, monitor := range buildings {
		if monitor.ItemID != 2030 {
			continue
		}
		if monitor.FilterID != 0 || monitor.RecipeID != 0 || monitor.InputObjIdx >= 0 || monitor.OutputObjIdx >= 0 ||
			monitor.LocalOffset2 != monitor.LocalOffset {
			return fmt.Errorf("流速监测器 %d 的过滤字段或实体连接不符合默认合同", monitor.Index)
		}
		var host blueprint.Building
		matches := 0
		for _, belt := range beltsAt[position{monitor.AreaIndex, monitor.LocalOffset}] {
			if math.Abs(math.Remainder(float64(monitor.Yaw-belt.Yaw), 360)) < 1e-3 &&
				math.Abs(math.Remainder(float64(monitor.Yaw2-belt.Yaw), 360)) < 1e-3 {
				host, matches = belt, matches+1
			}
		}
		if matches != 1 || claimed[host.Index] {
			return fmt.Errorf("流速监测器 %d 缺少独立的同区同点同向宿主带", monitor.Index)
		}
		claimed[host.Index] = true
		if len(monitor.Parameters) == 0 {
			continue
		}
		endIndex := host.Index
		_, atEnd := deliveries[endIndex]
		if !atEnd && optionIsBelt(geometry.records[host.OutputObjIdx]) {
			endIndex = host.OutputObjIdx // 合并交付也允许挂在末端前一节。
		}
		group := deliveries[endIndex]
		if !sharedDeliveries || rateMonitored[endIndex] || len(monitor.Parameters) != 128 || len(host.Parameters) == 0 || group.item <= 0 ||
			int(host.Parameters[0]) != group.item || monitor.Parameters[3] != 3600 ||
			float64(monitor.Parameters[2]) != math.Round(group.rate*10) {
			return fmt.Errorf("流速监测器 %d 的一分钟期望未匹配真实交付净速率", monitor.Index)
		}
		for i, value := range monitor.Parameters {
			if i != 2 && i != 3 && value != 0 {
				return fmt.Errorf("流速监测器 %d 含未请求的过滤、报警或沙盒参数", monitor.Index)
			}
		}
		rateMonitored[endIndex] = true
		evidence.DeliveryRateMonitors++
	}
	if sharedDeliveries && len(rateMonitored) != len(deliveries) {
		return fmt.Errorf("合并交付端缺少独立的一分钟期望监测器")
	}
	return nil
}

// verifyBufferOption 职责：识别同带箱臂及绕罐主带，并核对启用边界。使用：净产物及最终缓存规则。边界：配送箱和直接成品交付箱独立计数。
func verifyBufferOption(enabled bool, buildings []blueprint.Building, geometry optionGeometry, summary *build.LogisticsSummary, proof bool, evidence *verifiedOptions) error {
	deliveryBoxes := map[int32]bool{}
	for _, port := range summary.ExternalPorts {
		record := buildings[port.BuildingIndex]
		if port.Kind == "target-output" && record.ItemID == 2101 {
			deliveryBoxes[record.Index] = true
		}
	}
	bufferedItems := map[int]bool{}
	for _, store := range buildings {
		var item int
		switch store.ItemID {
		case 2101:
			distribution := false
			for _, consumer := range geometry.leaving[store.Index] {
				distribution = distribution || consumer.ItemID == 2107 && consumer.InputFromSlot == 13
			}
			if distribution {
				evidence.DistributorBoxes++
				continue
			}
			if deliveryBoxes[store.Index] {
				evidence.DeliveryBoxes++
				continue
			}
			item = boxBufferItem(store, geometry)
			if item == 0 {
				return fmt.Errorf("储物箱 %d 缺少可核实的配送、交付或旁路缓存用途", store.Index)
			}
			evidence.BufferBoxes++
		case 2106:
			item = tankBufferItem(store, geometry)
			if item == 0 {
				return fmt.Errorf("储液罐 %d 缺少独立主带及真实溢流/回补连接", store.Index)
			}
			evidence.BufferTanks++
		default:
			continue
		}
		bufferedItems[item] = true
	}
	if !enabled {
		if len(bufferedItems) != 0 || proof {
			return fmt.Errorf("中转缓存关闭时仍存在实际旁路缓存或缓存证明")
		}
		return nil
	}
	netOutputs := map[int]bool{}
	// verifyLogistics 已按规范图复核各路线。非外供路线来自生产节点，其物品才需要净产物缓存。
	for _, lane := range summary.Lanes {
		if lane.FlowKind != "external-input" {
			netOutputs[lane.ItemID] = true
		}
	}
	for item := range netOutputs {
		if !bufferedItems[item] {
			return fmt.Errorf("启用中转缓存后净产物 %d 缺少解码的实际旁路库存", item)
		}
	}
	for item := range bufferedItems {
		if !netOutputs[item] {
			return fmt.Errorf("旁路缓存的物品 %d 不属于量化净产物", item)
		}
	}
	if (len(netOutputs) > 0) != proof {
		return fmt.Errorf("中转缓存的最终旁路规则证据与净产物不符")
	}
	return nil
}

// boxBufferItem 职责：从实际两只取放臂识别单物料旁路。使用：排除配送与交付箱后。边界：主带必须从取料点直接通向回补点。
func boxBufferItem(store blueprint.Building, geometry optionGeometry) int {
	intake, outlet := geometry.entering[store.Index], geometry.leaving[store.Index]
	if len(store.Parameters) != 110 || store.Parameters[0] != 0 || len(intake) != 1 || len(outlet) != 1 {
		return 0
	}
	take, fill := intake[0], outlet[0]
	item := int(take.FilterID)
	if !optionIsInserter(take) || !optionIsInserter(fill) || item <= 0 || isFluidBufferItem(item) || fill.FilterID != take.FilterID ||
		take.OutputToSlot < 0 || take.OutputToSlot > 11 || fill.InputFromSlot < 0 || fill.InputFromSlot > 11 ||
		take.OutputToSlot == fill.InputFromSlot || !optionIsBelt(geometry.records[fill.OutputObjIdx]) ||
		!beltReaches(take.InputObjIdx, fill.OutputObjIdx, geometry.records) {
		return 0
	}
	return item
}

// beltReaches 职责：沿存活传送带的真实输出链核对主通道。使用：缓存的取放或分流器路径。边界：环路或非带实体不能冒充主带。
func beltReaches(start, target int32, records map[int32]blueprint.Building) bool {
	for steps, current := 0, start; steps < len(records) && optionIsBelt(records[current]); steps++ {
		if current == target {
			return true
		}
		current = records[current].OutputObjIdx
	}
	return false
}

// isFluidBufferItem 职责：按原版缓存合同识别应使用罐体的物品。使用：实体类型检查。边界：使用生成器公开的实际类型集合。
func isFluidBufferItem(item int) bool {
	switch item {
	case 1000, 1007, 1114, 1116, 1120, 1121:
		return true
	}
	return false
}

// tankBufferItem 职责：核对罐体进出及分流器旁通。使用：确认液体缓存的实物。边界：优先参数的旋转、方向和库存隔离由生产缓存硬规则覆盖。
func tankBufferItem(store blueprint.Building, geometry optionGeometry) int {
	intake, outlet := geometry.entering[store.Index], geometry.leaving[store.Index]
	if !slices.Equal(store.Parameters, []int32{1, 1}) || len(intake) != 1 || len(outlet) != 1 ||
		intake[0].OutputToSlot != 1 || outlet[0].InputFromSlot != 3 {
		return 0
	}
	first, last := intake[0], outlet[0]
	for steps := 0; steps < len(geometry.records) && optionIsBelt(first) && first.InputObjIdx < 0; steps++ {
		previous := geometry.entering[first.Index]
		if len(previous) != 1 {
			return 0
		}
		first = previous[0]
	}
	for steps := 0; steps < len(geometry.records) && optionIsBelt(geometry.records[last.OutputObjIdx]); steps++ {
		last = geometry.records[last.OutputObjIdx]
	}
	split, merge := geometry.records[first.InputObjIdx], geometry.records[last.OutputObjIdx]
	item := int(merge.FilterID)
	if !optionIsBelt(first) || !optionIsBelt(last) || split.ItemID != 2020 || merge.ItemID != 2020 ||
		first.InputFromSlot != 3 || last.OutputToSlot != 3 || split.Index == merge.Index || !isFluidBufferItem(item) ||
		split.FilterID != 0 || !slices.Equal(split.Parameters, []int32{0, 0, 1, 0, 4, 0}) ||
		!slices.Equal(merge.Parameters, []int32{1, 0, 0, 0, 1, int32(item)}) {
		return 0
	}
	for _, straight := range geometry.leaving[split.Index] {
		if straight.InputFromSlot != 2 {
			continue
		}
		for _, mainInput := range geometry.entering[merge.Index] {
			if mainInput.OutputToSlot == 0 && beltReaches(straight.Index, mainInput.Index, geometry.records) {
				return item
			}
		}
	}
	return 0
}

// verifySprayOptions 职责：核对编码机器的运行模式与量化支持的实际配方配置。使用：产线绑定与物料规则通过后。边界：原版参数 0 也用于未喷涂，必须结合剂种、实际喷涂机和已通过的供剂终检。
func verifySprayOptions(plan quant.Result, bindings []build.ProductionBinding, buildings []blueprint.Building, proof bool, evidence *verifiedOptions) error {
	for _, binding := range bindings {
		p := plan.Productions[binding.ProductionIndex]
		want := int32(max(0, p.ProductionMode))
		for _, index := range binding.MachineIndices {
			machine := buildings[index]
			valid := slices.Equal(machine.Parameters, []int32{want})
			if p.MachineType == 6 {
				// 矩阵研究站首字固定为生产档，第二字才是加速开关，各堆叠层都核对。
				valid = slices.Equal(machine.Parameters, []int32{1, want})
			}
			if !valid {
				return fmt.Errorf("产线 %d 的建筑 %d 配方 %d 的喷涂模式参数不符", binding.ProductionIndex, machine.Index, machine.RecipeID)
			}
		}
		// 配方能力与可喷等级已由 ValidatedProductionCapacity 核对；量化未启用的配方无需供剂。
		if p.ProliferatorMode > 0 && p.IncreasePoints > 0 {
			evidence.SprayedLines = append(evidence.SprayedLines, verifiedSprayLine{ProductionIndex: binding.ProductionIndex,
				Mode: p.ProliferatorMode, DoseItemID: 1140 + p.IncreaseLv, Points: p.IncreasePoints, MachineCount: len(binding.MachineIndices)})
		}
	}
	if len(evidence.SprayedLines) > 0 && (evidence.Coaters == 0 || !proof) ||
		len(evidence.SprayedLines) == 0 && evidence.Coaters != 0 {
		return fmt.Errorf("实际喷涂机或最终物料/供剂规则与可喷产线配置不符")
	}
	return nil
}

// verifyStationFeedStack 职责：复核塔原生出带的固定集装参数和已证明的独占进料。使用：塔装配的最终物流证据。边界：声明科技上限允许获选布局继续使用普通单层。
func verifyStationFeedStack(level int, buildings []blueprint.Building, proof bool, evidence *verifiedOptions) error {
	for _, record := range buildings {
		if record.ItemID != 2103 && record.ItemID != 2104 {
			continue
		}
		if len(record.Parameters) != 2048 {
			return fmt.Errorf("物流塔 %d 缺少完整出带集装参数", record.Index)
		}
		stack := int(record.Parameters[328])
		if stack < 0 || stack > 4 || (stack > 1 && (stack > level || !proof)) {
			return fmt.Errorf("物流塔 %d 的出带集装层数 %d 超出场景或缺少专用进料证明", record.Index, stack)
		}
		if stack > 1 {
			evidence.StackedFeedTowers++
			evidence.MaxStationFeedStack = max(evidence.MaxStationFeedStack, stack)
		}
	}
	if proof && evidence.StackedFeedTowers == 0 {
		return fmt.Errorf("专用进料集装证明缺少实际设置多层出带的物流塔")
	}
	return nil
}

// verifyWarperOption 职责：核对星际业务塔的补给槽、业务槽复用和关闭状态。使用：塔原型与端口规则通过后。边界：只验收物品 1210 的角色及配置上限，非星际模式经引擎归一后不启用。
func verifyWarperOption(enabled bool, buildings []blueprint.Building, evidence *verifiedOptions) error {
	kinds, err := transport.StationItemKindLimit(2104)
	if err != nil {
		return err
	}
	stock := int32(buildcore.DefaultStationSearchOptions().WarperStock)
	for _, tower := range buildings {
		if tower.ItemID != 2104 {
			continue
		}
		if len(tower.Parameters) != 2048 {
			return fmt.Errorf("星际物流塔 %d 缺少完整库存参数", tower.Index)
		}
		remote, dedicated, reused := false, false, false
		for i := 0; i < kinds; i++ {
			slot := tower.Parameters[6*i : 6*i+4]
			if slot[0] == 0 {
				continue
			}
			if slot[0] != 1210 {
				remote = remote || slot[2] != 0
				continue
			}
			if slot[1] == 0 {
				if dedicated || !enabled || slot[2] != 2 || slot[3] != stock {
					return fmt.Errorf("星际物流塔 %d 的专用翘曲器补给槽与请求、角色或库存上限不符", tower.Index)
				}
				dedicated = true
				continue
			}
			remote = remote || slot[2] != 0
			reused = slot[1] == slot[2] && (slot[2] == 1 || slot[2] == 2) && slot[3] >= stock
		}
		if dedicated && !remote || enabled && remote && !dedicated && !reused {
			return fmt.Errorf("星际物流塔 %d 的翘曲器补给与实际星际业务角色不符", tower.Index)
		}
		if remote {
			evidence.RemoteStations++
		}
		if dedicated {
			evidence.DedicatedWarperSlots++
		}
		if enabled && reused {
			evidence.ReusedWarperSlots++
		}
	}
	return nil
}
