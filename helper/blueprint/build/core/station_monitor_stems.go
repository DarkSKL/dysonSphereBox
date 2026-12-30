package build

// 文件职责：在塔口与全局布线之间预留可监测的地面直段。
// 使用：获准扩带的密铺缓存塔候选。边界：不挪动塔口及库存槽；监测选点、供电、合流前物料及球面净空仍由全场检查决定。

// monitoredStationRampRequest 职责：识别外部监测、缓存和限坡同时占用塔口空间的工厂。
// 使用：获准扩带时排序窗口和塔排。边界：不改变普通、无限坡、混流或单工序方案。
func monitoredStationRampRequest(req Request) bool {
	return (req.Mode == 3 || req.Mode == 4) && req.Density == densityDense &&
		req.Setting.EnableFlowMonitor && req.Setting.EnableIntermediateBuffer && req.Setting.DisableVerticalBelts &&
		!req.Setting.UseMixed && len(req.productions) > 1 && req.SurfaceLayout != nil &&
		req.SurfaceLayout.ExpandAdjacent && req.SurfaceLayout.Mode == "explicitTropic"
}

// permitsStationMonitorStems 职责：识别可以为外供口试装监测直段的原生窗口。
// 使用：枚举与装配共用。边界：不跨越用户选区或把单带改成扩带候选。
func (input *PreparedInput) permitsStationMonitorStems() bool {
	return input != nil && input.geometry.Strategy == "native-window" && input.geometry.ExpandAdjacent && monitoredStationRampRequest(input.request)
}

// prioritizeStationMonitorStems 职责：为原生塔排增加一次有监测直段的限坡试装。
// 使用：星际塔先尝试消费端朝向物料干线的线形塔列，其余使用基础排。
// 边界：只从已枚举的基础或独立物料黑盒派生，不替换旧规格；原有先后顺序完整保留。
func prioritizeStationMonitorStems(input *PreparedInput, specs []StationCandidateSpec) []StationCandidateSpec {
	if !input.permitsStationMonitorStems() {
		return specs
	}
	plan := input.sharedBranchBuffers()
	base, material := -1, -1
	for i, spec := range specs {
		if spec.MonitorStems {
			return specs
		}
		plain := StationCandidateSpec{Kind: "blackbox", Density: densityDense, StationID: spec.StationID,
			InputFingerprint: spec.InputFingerprint, WarperStock: spec.WarperStock, MaxSpan: spec.MaxSpan}
		if base < 0 && spec == plain {
			base = i
		}
		if input.request.Mode != 4 && plan == nil || material >= 0 || spec.LatitudeSpan <= 0 {
			continue
		}
		// 使用该任务经地理归一的排长及纬带跨度，过滤合流、回流、共享进料和专用工序模板。
		plain.MaterialOrder, plain.MaterialNetworks, plain.ConsumerFirst, plain.LinearTowers = true, true, true, true
		plain.Order, plain.HeightChoice, plain.LatitudeSpan = spec.Order, spec.HeightChoice, spec.LatitudeSpan
		if spec == plain {
			material = i
		}
	}
	if input.request.Mode == 4 && material >= 0 {
		base = material
	}
	if base < 0 {
		return specs
	}
	trial := specs[base]
	trial.MonitorStems = true
	// 余量产品被不同工序取用时，先保留面向消费端的独立干线，原有监测直段仍按原序试装。
	if plan != nil && material >= 0 {
		branch := specs[material]
		branch.BranchBuffers, branch.MonitorStems = true, true
		return append([]StationCandidateSpec{branch, trial}, specs...)
	}
	return append([]StationCandidateSpec{trial}, specs...)
}

// reserveStationMonitorStem 职责：将塔外首节点、监测候选宿主、全局接线起点连成同向三节点。
// 使用：入口塔单元落位前，连同塔体整体旋转及装箱。边界：仅接收已分配的十二个真实外供槽位，既有头节点与供料身份保持不变。
// 逻辑流：按塔面从原接头向外平推两格 => 更新实体输出与物料路径 => 将单元接线方向对准新末端。
func (b *builder) reserveStationMonitorStem(route *transportRoute, slot int, port *denseStreetPort) {
	direction := [4]vector{{y: 1}, {x: -1}, {y: -1}, {x: 1}}[slot/3]
	head := route.start.a
	nodes := b.byPath([]vector{
		{head.x + direction.x, head.y + direction.y, head.z},
		{head.x + 2*direction.x, head.y + 2*direction.y, head.z},
	})
	connect(route.start, nodes[0])
	route.path = append(route.path, nodes...)
	route.routingEntry = nodes[1]
	port.head, port.inner = nodes[1], nodes[0]
}
