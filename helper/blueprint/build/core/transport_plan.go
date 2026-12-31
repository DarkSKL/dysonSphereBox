package build

// 文件职责：把守恒边分配到具体机器行、物料端口与可实现的单带分组。
// 使用：mode 1 几何装配前执行；边界：不改量化机器数、配方或流量，无法表示的端口明确失败。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// transportRow 职责：保存一组机器与其明确物料端口；使用：流量分配和装配；边界：同一量化产线可以拆行但不复制机器。
type transportRow struct {
	// quarterTurns 职责：记录局部端口随全场排布的四分之一转；使用：路由入口方向；边界：普通布局为零。
	quarterTurns int
	owner, count int
	info         quant.Production
	recipe       quant.Recipe
	line         *line
	inputs       map[int]*placed
	outputs      []*transportRoute
	// inputStubs 职责：保留原料入口至机器带的真实链；使用：回流接入时保留上游预充口；边界：不能用零净流催化剂伪造外供边。
	inputStubs map[int][]*placed
	// sprayInput/sprayStub 职责：保留供剂用途的独立真实入口；使用：同item同时为配方原料和喷涂剂；边界：不能覆盖inputs中的机器原料头。
	sprayInput *placed
	sprayStub  []*placed
	// recycles 职责：登记本行独立物品的优先回流结构；使用：毛流容量、路由与机器出口追踪；边界：不属于规范净流边。
	recycles []*machineRecycle
	// buffers 职责：登记逐净产物的实际中转设施；使用：输出源及全链核验；边界：回流先于缓存，不缓存机器催化剂毛流。
	buffers map[int]*productionBuffer
	// selfSpray 职责：保存同一机器行的自产喷涂剂回流；使用：直连模式最终追踪和毛流核算；边界：不作为规范净流边或外供入口。
	selfSpray *connectedSelfSpray
}

// transportRoute 职责：在重排期间保留规范 lane 与真实指针；使用：装配、路由和最终编号；边界：不以建筑位置反推物品。
type transportRoute struct {
	// placementWeight 职责：设置位置搜索的软关联权重；使用：缓存优先靠近原生产端；边界：零表示一，不改变物料流量或实际线路代价。
	placementWeight float64
	// entryDirection 职责：记录外供入口朝向工厂的第一步；使用：密铺四侧边界；边界：零值兼容原西侧入口。
	entryDirection vector
	// inputRole 职责：标识消费者实际用途；使用：同物品两路净流分配与最终连通证明；边界：不改变规范edge ID或总额。
	inputRole productionInputRole
	edge      quant.FlowEdge
	rate      float64
	paired    bool
	from, to  *transportRow
	filters   []*placed
	path      []*placed
	// sharedPath 职责：记录同一产物各份额在分支前共用的干线；使用：聚合共享带容量；边界：不同产物不共用机器输出带，也不作为单条lane的端到端路径。
	sharedPath []*placed
	start, end *placed
	// routingEntry 职责：在边界固定前缀末端开始全局搜索；使用：原料直入短带；边界：start 和 boundary 仍保留唯一真实外供头，不改规范容量身份。
	routingEntry *placed
	// priorityInput 职责：指定联产优先门的实际入口；使用：与外部补料分开接线；边界：不改变原消费者或规范份额。
	priorityInput *placed
	boundary      *placed
}

// transportSource 职责：取得真实全局接线起点；使用：几何寻路及提交；边界：没有固定前缀时保持原来的 start，容量和外部接口仍读取 start/boundary。
func (route *transportRoute) transportSource() *placed {
	if route.routingEntry != nil {
		return route.routingEntry
	}
	return route.start
}

// rowFlow 职责：记录某机器行尚未分配的物料；使用：稳定贪心配对；边界：只消耗当前规范节点内的供需。
type rowFlow struct {
	row       *transportRow
	remaining float64
	role      productionInputRole
}

// newLogisticsSummary 职责：创建所有模式共用的诊断口径；使用：规范流图建立后；边界：带等级来自归一化设置而非旧 BeltSpeed。
func newLogisticsSummary(graph quant.FlowGraph, setting Setting) *LogisticsSummary {
	capacity, _ := transport.BeltCapacityPerMinute(setting.BeltLv)
	return &LogisticsSummary{FlowGraphDigest: graph.Digest, BeltLevel: setting.BeltLv, BeltCapacityPerMinute: capacity, Lanes: []TransportLane{}, ExternalPorts: []BoundaryPort{}, Checks: []LogisticsCheck{{RuleID: "flow-conservation", Status: "passed", Message: "按可信量化字段重建期望净供需边，逐物品守恒已通过"}, {RuleID: "machine-rounding", Status: "passed", Message: "保留全部整数机器；规范流边表示期望净流量，设备满负荷能力另列，不把取整余量重复加入守恒边，也未对设备写入降速"}, {RuleID: "game-runtime", Status: "unverified", Message: "离线数值与协议检查不等价于 Unity Physics、地形或游戏内连续运行验收"}}}
}

// planTransportRows 职责：按统一容量拆机器行并把每条供需边分配给实际行；使用：mode 1；边界：保留所有边、循环和副产物，不静默补供或减量。
func (b *builder) planTransportRows(ctx context.Context, req Request, dataset *quant.Dataset) ([]*transportRow, error) {
	rows := []*transportRow{}
	byOwner := map[int][]*transportRow{}
	nodeOwner := map[string]int{}
	for _, node := range b.flowGraph.Nodes {
		if node.Kind == "production" {
			nodeOwner[node.ID] = node.ProductionIndex
		}
	}
	for _, owner := range b.flowGraph.ProductionOrder {
		if ctx.Err() != nil {
			return nil, &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "物料端口规划已取消或超时"}
		}
		p := req.Plan.Productions[owner]
		if err := validateProductionCapacity(p, dataset, b.setting); err != nil {
			return nil, err
		}
		ri, exists := dataset.RecipeByID[p.RecipeID]
		if !exists || p.MachineCount <= 0 || p.MachineCount > 10000 || p.IncreaseLv < 0 || p.IncreaseLv > 3 {
			return nil, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("产线 %d 的配方、机器数或喷涂等级无效", owner)}
		}
		r := dataset.Recipes[ri]
		effective, recipeErr := effectiveProductionRecipe(p, r)
		if recipeErr != nil {
			return nil, recipeErr
		}
		r = effective
		validFactory := false
		for _, id := range r.Factories {
			validFactory = validFactory || id == p.MachineID
		}
		if !validFactory {
			return nil, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("产线 %d 设施与配方不匹配", owner)}
		}
		// 取整机器只能提供不低于精确需求的能力；若旧量化快照出现下取整或不一致，生成必须关闭而不能擅改产量。
		if p.ExactMachineCount > float64(p.MachineCount)+1e-9 {
			return nil, &blueprint.Error{Code: "GEN_E_PLAN_ROUNDING", Message: fmt.Sprintf("产线 %d 的取整机器数 %d 小于精确需求 %.6f，拒绝生成以避免隐形欠产", owner, p.MachineCount, p.ExactMachineCount)}
		}
		if b.setting.UseMixed || len(r.Items)+len(r.Results) > 6 && !labSevenPorts(p, r) || len(r.Results) == 0 {
			return nil, &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: fmt.Sprintf("配方 %d 需要独立物料带且原料与产物合计至多六种；循环混带端口尚无已验证逐物品过滤拓扑，请取消混带输入或更换模式", r.ID)}
		}
		if _, err := productionMaterialFlows(p, r); err != nil {
			return nil, err
		}
		capacityFill := b.denseCapacityFill && b.denseSpatial && req.Mode == 1 && req.Density == densityDense && b.policy != nil && b.policy.mode == 1
		speed := dataset.ByID[p.MachineID].Speed
		var counts []int
		var err error
		if req.CompactMachineRows && b.denseSpatial && b.denseMaxSpan > 0 && b.policy != nil && b.policy.density == densityStandard {
			// 先合并同一工序的带速与几何上限，再分配流量。禁止在接带后拼接不同合同。
			columns, columnErr := singleRowColumns(p, b.setting, b.denseMaxSpan)
			if columnErr != nil {
				return nil, columnErr
			}
			counts, err = lineCountsWithStrategy(p, r, b.setting, speed, false, columns)
		} else {
			counts, err = layoutLineCountsWithStrategy(p, r, b.setting, speed, req.Density, capacityFill)
		}
		if err != nil {
			return nil, err
		}
		if b.denseSpatial && b.denseMaxSpan > 0 {
			counts, err = b.layoutSpatialRows(p, r, counts, b.denseMaxSpan)
			if err != nil {
				return nil, err
			}
		}
		if capacityFill {
			b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "dense-capacity-fill-grouping", Status: "passed", Message: fmt.Sprintf("配方%d保留%d台机器及原带/臂/层数设置，按真实单带毛能力优先填满并接受本候选跨度约束，实际分组%v；仍须完整路线、货物采样和最终规则核验", p.RecipeID, p.MachineCount, counts)})
		}
		// 分拣器在机器行内按真实空槽并联和堆叠高度规划，不能在实体方案形成前按旧单臂布局拒绝。
		for _, count := range counts {
			row := &transportRow{owner: owner, count: count, info: p, recipe: r, inputs: map[int]*placed{}, inputStubs: map[int][]*placed{}}
			rows, byOwner[owner] = append(rows, row), append(byOwner[owner], row)
		}
	}
	supplies, demands := map[string]map[int][]*rowFlow{}, map[string]map[int][]*rowFlow{}
	for node, owner := range nodeOwner {
		supplies[node], demands[node] = map[int][]*rowFlow{}, map[int][]*rowFlow{}
		for _, row := range byOwner[owner] {
			share := float64(row.count) / float64(row.info.MachineCount)
			for _, rate := range row.info.Outputs {
				supplies[node][rate.ItemID] = append(supplies[node][rate.ItemID], &rowFlow{row: row, remaining: rate.RatePerMinute * share})
			}
			for _, rate := range row.info.Inputs {
				if req.Mode != 1 && b.directBoundaryUnits == nil {
					demands[node][rate.ItemID] = append(demands[node][rate.ItemID], &rowFlow{row: row, remaining: rate.RatePerMinute * share})
					continue
				}
				for _, role := range []productionInputRole{recipeInputRole, sprayInputRole} {
					part, err := productionRoleInputRate(row.info, row.recipe, rate.ItemID, role)
					if err != nil {
						return nil, err
					}
					if part > 0 {
						demands[node][rate.ItemID] = append(demands[node][rate.ItemID], &rowFlow{row: row, remaining: part * share, role: role})
					}
				}
			}
		}
	}
	capacity := b.logistics.BeltCapacityPerMinute
	for _, edge := range b.flowGraph.Edges {
		left := edge.RatePerMinute
		from, hasFrom := supplies[edge.SourceNodeID]
		to, hasTo := demands[edge.TargetNodeID]
		for left > max(1e-8, edge.RatePerMinute*1e-10) {
			part := math.Min(left, capacity)
			if (!hasFrom || !hasTo) && b.directBoundaryUnits != nil && b.directBoundaryLaneLimit > 0 {
				part = math.Min(part, b.directBoundaryLaneLimit)
			}
			var source, target *rowFlow
			if hasFrom {
				source = nextRowFlow(from[edge.ItemID])
				if source == nil {
					return nil, transportAllocationError(edge, left, "生产输出端口不足")
				}
				part = math.Min(part, source.remaining)
			}
			if hasTo {
				target = nextRowFlow(to[edge.ItemID])
				if target == nil {
					return nil, transportAllocationError(edge, left, "消费输入端口不足")
				}
				part = math.Min(part, target.remaining)
			}
			route := &transportRoute{edge: edge, rate: part}
			if source != nil {
				route.from = source.row
				source.row.outputs = append(source.row.outputs, route)
				source.remaining = math.Max(0, source.remaining-part)
			}
			if target != nil {
				route.to = target.row
				route.inputRole = target.role
				target.remaining = math.Max(0, target.remaining-part)
			}
			b.transportRoutes = append(b.transportRoutes, route)
			left = math.Max(0, left-part)
		}
	}
	for _, row := range rows {
		type inputKey struct {
			item int
			role productionInputRole
		}
		inputRates := map[inputKey]float64{}
		outputRates := map[int]float64{}
		for _, route := range b.transportRoutes {
			if route.to == row {
				inputRates[inputKey{route.edge.ItemID, route.inputRole}] += route.rate
			}
			if route.from == row {
				outputRates[route.edge.ItemID] += route.rate
			}
		}
		for key, rate := range inputRates {
			if rate > capacity+1e-6 {
				return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: fmt.Sprintf("机器行 %d 物品 %d 的独立输入用途汇入 %.3f/min，超过输入带容量 %.3f/min", row.owner, key.item, rate, capacity)}
			}
		}
		for _, item := range row.recipe.Results {
			if rate := outputRates[item]; rate > capacity+1e-6 {
				return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: fmt.Sprintf("机器行 %d 产物 %d 独立输出 %.3f/min，超过单带容量 %.3f/min", row.owner, item, rate, capacity)}
			}
		}
	}
	if ordinal, _ := ctx.Value(stationPairKey{}).(int); ordinal > 0 && req.Mode == 4 && req.CompactMachineRows && b.directBoundaryUnits != nil {
		if err := b.planStationPair(rows, ordinal-1); err != nil {
			return nil, err
		}
		return rows, nil
	}
	if err := b.planDenseMaterialNetworks(ctx, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// validateProductionCapacity 职责：拒绝量化取整后机器总能力不足的陈旧方案；使用：mode1 端口规划前；边界：不修改量化机器数，浮点误差按统一容差处理。
func validateProductionCapacity(p quant.Production, dataset *quant.Dataset, setting Setting) error {
	if err := quant.VerifyProductionCapacity(dataset, p); err != nil {
		return &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: err.Error()}
	}
	ri, ok := dataset.RecipeByID[p.RecipeID]
	if !ok || p.MachineCount <= 0 {
		return &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("产线配方 %d 或机器数量无效", p.RecipeID)}
	}
	denom := p.ExactMachineCount
	if denom <= 0 {
		denom = float64(p.MachineCount)
	}
	if float64(p.MachineCount)+1e-8 < denom {
		return &blueprint.Error{Code: "GEN_E_MACHINE_CAPACITY", Message: fmt.Sprintf("配方 %d 取整机器 %d 少于精确需求 %.6f，拒绝欠能力蓝图", p.RecipeID, p.MachineCount, denom)}
	}
	r := dataset.Recipes[ri]
	if effective, err := effectiveProductionRecipe(p, r); err != nil {
		return err
	} else {
		r = effective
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
		if !inputIDs[flow.ItemID] || !finitePositive(flow.RatePerMinute) {
			return &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("配方 %d 的原料流 %d 不在配方或速率无效", p.RecipeID, flow.ItemID)}
		}
	}
	for _, flow := range p.Outputs {
		if !outputIDs[flow.ItemID] || !finitePositive(flow.RatePerMinute) {
			return &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: fmt.Sprintf("配方 %d 的产物流 %d 不在配方或速率无效", p.RecipeID, flow.ItemID)}
		}
	}
	return nil
}

// finitePositive 职责：检查量化流量为有限正数；使用：生成前快照校验；边界：不改变量化值或补造流量。
func finitePositive(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

// nextRowFlow 职责：按机器行稳定顺序选择仍有容量的端口；使用：供需贪心；边界：只忽略浮点舍入残差。
func nextRowFlow(flows []*rowFlow) *rowFlow {
	for _, flow := range flows {
		if flow.remaining > 1e-8 {
			return flow
		}
	}
	return nil
}

// transportAllocationError 职责：为端口分配失败补充物料和边信息；使用：流量规划失败；边界：不得返回已装配的局部结果。
func transportAllocationError(edge quant.FlowEdge, rate float64, reason string) error {
	return &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: fmt.Sprintf("物品 %d、边 %s、%.6f/min：%s", edge.ItemID, edge.ID, rate, reason)}
}

// inserterCapacityPerMinute 职责：提供已核对普通分拣器的单臂保守吞吐；使用：端口与过滤分支；边界：白爪仅取蓝爪已知下界，不假定未知集装科技。
func inserterCapacityPerMinute(level, reach int) float64 {
	capacity, err := transport.InserterCapacityPerMinute(level, reach)
	if err != nil {
		return 0
	}
	return capacity
}
