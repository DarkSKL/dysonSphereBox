package build

// 文件职责：在冻结的配方和流量图上派生以实物带头为约束的完整布局。
// 使用：直连、配送、物流塔共用工序网络和物理接驳策略。
// 边界：保留原需求、设备档位、供料比例、纬带预算和终检。不同候选拥有独立的装配器。

import "context"

// 走线方案职责：标记本次工序布局所采用的物料网策略。使用：排布、接线与候选派生。边界：零值保持已有布局。
const (
	// conveyorByReach 职责：按已知接线距离聚拢工序。使用：普通排的基准通道。边界：保留机排原接驳区间。
	conveyorByReach = 1 + iota
	// conveyorByLink 职责：优先闭合相邻工序的物料通道。使用：根据带头方向预留通道。边界：端点只能在证明独占的轨道上收回。
	conveyorByLink
	// conveyorFromDelivery 职责：从成品和原料带头展开布局。使用：把厂界占位纳入估价。边界：不改变对外供需。
	conveyorFromDelivery
)

// conveyorPlanning 职责：读取本候选的有向布线策略；使用：机排、全局摆放、厂界和路径协同；边界：上下文不在任务间共享。
func conveyorPlanning(ctx context.Context) bool {
	return productionPackingOptions(ctx).ConveyorPlan != 0
}

// conveyorLayout 职责：让行内短带、通道和出入口共用一次规划；使用：新候选不依赖之前哪张图胜出；边界：不修改原始设置。
func conveyorLayout(order int) ProductionPackingOptions {
	return ProductionPackingOptions{ConveyorPlan: order, CompactPorts: true, ClusterRows: true, ShortBelts: true, GroupConnectedUnits: true}
}

// canPlanConveyors 职责：检查能否从独立供需图构成工序网；使用：在拓扑展开前排除混带和空图；边界：内部回流和副产物仍由原有物料规划器分配。
func canPlanConveyors(input *PreparedInput) bool {
	return input != nil && input.policy != nil && !input.request.Setting.UseMixed && input.request.Plan.MachineCount > 1 && len(input.request.productions) > 0
}

// planConveyorLayouts 职责：给直连增加面向物流通道的机排和装箱顺序；使用：在分配厂界和组装带路之前执行；边界：沿用当前窗口预算，不扩充街道、专用单元或回退树。
// 逻辑流：1. 排除专用模板与混带 => 2. 复制合格种子及跨度 => 3. 派生独立方向方案并保留所有原候选。
func planConveyorLayouts(input *PreparedInput, planned []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	if !canPlanConveyors(input) || input.policy.separateBelts || len(input.request.productions) < 2 {
		return planned
	}
	dense := input.Density() == densityDense
	for _, src := range planned {
		if src.Street || src.GroundRow || src.ProducerSplits || src.BentRows || src.BufferedShelf || src.PolarNorthAnchor || src.TurnNativeRows || src.PairedOutputs || src.TranslateCompact || !dense && !src.SpatialRows {
			continue
		}
		primary := src
		primary.DenseOrder, primary.GlobalPower, primary.Refine = 3, true, !dense
		primary.ProductionPacking = conveyorLayout(conveyorByReach)
		if dense {
			primary.ProductionPacking = conveyorLayout(conveyorByLink)
		}
		// 较长的连续轨按真实带宽分排。短排方案保留本轮的用户跨度。
		along := primary
		along.DenseSpan, along.Refine = 0, true
		along.ProductionPacking = conveyorLayout(conveyorByLink)
		terminal := along
		terminal.ProductionPacking = conveyorLayout(conveyorFromDelivery)
		return append([]ConnectedCandidateSpec{primary, along, terminal}, planned...)
	}
	return planned
}

// planDistributorConveyors 职责：沿用配送器容量、分组和条件备用边，只派生本组的工序接线；使用：基础策略去重之后；边界：分离式布局及混带独立处理。
func planDistributorConveyors(input *PreparedInput, planned []DistributorCandidateSpec) []DistributorCandidateSpec {
	if input.Mode() != 2 || !canPlanConveyors(input) {
		return planned
	}
	for i, s := range planned {
		if s.Recovery || s.Street || s.LargeField || !originalDistributorPrimary(s) || s.Topology != DistributorStandardField && s.Topology != DistributorDenseBlackbox {
			continue
		}
		s.ProductionPacking = conveyorLayout(conveyorByLink)
		out := make([]DistributorCandidateSpec, 0, len(planned)+1)
		out = append(out, planned[:i]...)
		out = append(out, s)
		return append(out, planned[i:]...)
	}
	return planned
}

// planStationConveyors 职责：从本轮允许的通用塔布局抽取工序网；使用：沿用同一座塔的容量和供需工序；边界：不借用专用分区、固定生产线或强制按街道组合的模板。
func planStationConveyors(input *PreparedInput, planned []StationCandidateSpec) []StationCandidateSpec {
	if !canPlanConveyors(input) {
		return planned
	}
	for i, s := range planned {
		if s.Kind != "blackbox" || s.ProductionTrialClass() != "general" || s.Street || s.Quadrants || s.HubModules || s.BranchChains || s.CasimirTracks || s.WidebandRails || s.BentRows || s.SprayStreets || s.ProducerSplits || s.ProductionPacking != (ProductionPackingOptions{}) {
			continue
		}
		s.ProductionPacking = conveyorLayout(conveyorByLink)
		s.Refine = true
		out := make([]StationCandidateSpec, 0, len(planned)+1)
		out = append(out, planned[:i]...)
		out = append(out, s)
		return append(out, planned[i:]...)
	}
	return planned
}

// prepareConveyorRows 职责：把端口和接线要求带到机器排构建之前；使用：保留当前生产模式与校验档位；边界：候选持有独立策略副本。
func (b *builder) prepareConveyorRows(ctx context.Context) context.Context {
	if !conveyorPlanning(ctx) {
		return ctx
	}
	policy := *b.policy
	policy.connectedRows.preferGroundSlots = true
	policy.groundRowGeometry = true
	b.policy = &policy
	ctx = context.WithValue(ctx, denseGroundTracksKey{}, true)
	b.generationCtx = ctx
	return ctx
}
