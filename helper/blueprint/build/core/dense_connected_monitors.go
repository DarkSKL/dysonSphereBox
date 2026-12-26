package build

// 文件职责：为密铺原料监测统一构造物理边界路线视图。
// 使用：接线后归并共享供给，再拼接街道附件和设施出带；边界：保留规范物流份额和端点，仍逐节点检查物料与净空。

// denseBoundaryMonitorRoutes 职责：从规范份额提取物理入口并延伸到同物料附件；使用：监测器布设与终检；边界：只采用已提交的共享网络与附件，路径仍由公共检查逐节点核验。
func (b *builder) denseBoundaryMonitorRoutes() []*transportRoute {
	// 共享原料绑定按规范路线的身份索引，必须在设施带头或附件生成路线副本前聚合。
	routes := b.uniqueMaterialBoundaryRoutes(b.transportRoutes)
	if len(b.denseConnectedStreets) == 0 {
		return b.directFacilityBoundaryMonitorRoutes(b.denseStationSprayMonitorViews(routes))
	}
	type materialTail struct {
		item  int
		nodes []*placed
	}
	tails := map[*placed]materialTail{}
	for _, work := range b.denseConnectedStreets {
		if !work.assembly.committed {
			continue
		}
		for _, module := range work.assembly.accessories {
			if module.input {
				tails[module.head] = materialTail{module.item, module.material}
			}
		}
		for _, port := range work.assembly.sprayPorts {
			path := []*placed{}
			seen := map[*placed]bool{}
			for node := port.head; node != nil && surfaceIsBelt(node.record.ItemID) && !seen[node] && len(path) < 3; node = node.output {
				seen[node] = true
				path = append(path, node)
			}
			tails[port.head] = materialTail{port.item, path}
		}
	}
	extended := make([]*transportRoute, 0, len(routes))
	for _, route := range routes {
		declared := tails[route.end]
		tail := declared.nodes
		if route.from != nil || route.edge.FlowKind != "external-input" || declared.item != route.edge.ItemID || len(tail) < 2 || len(route.path) == 0 || route.path[len(route.path)-1] != tail[0] {
			extended = append(extended, route)
			continue
		}
		view := *route
		view.path = append(append([]*placed{}, route.path...), tail[1:]...)
		extended = append(extended, &view)
	}
	return b.directFacilityBoundaryMonitorRoutes(b.denseStationSprayMonitorViews(extended))
}

// uniqueMaterialBoundaryRoutes 职责：将共享入口的规范份额合成原物理入口视图；使用：避免为同一带头重复监测；边界：不按位置或物品猜测身份。
func (b *builder) uniqueMaterialBoundaryRoutes(routes []*transportRoute) []*transportRoute {
	plan := b.denseMaterialNetworks
	if plan == nil || !plan.committed {
		return routes
	}
	result := []*transportRoute{}
	seen := map[*transportRoute]bool{}
	for _, route := range routes {
		if binding, ok := plan.bindings[route]; ok && route.from == nil {
			if seen[binding.source] {
				continue
			}
			seen[binding.source] = true
			view := *binding.source
			view.path = append([]*placed(nil), binding.source.path...)
			result = append(result, &view)
		} else {
			result = append(result, route)
		}
	}
	return result
}

// directFacilityBoundaryMonitorRoutes 职责：以设施外的真实出料头作为该份额的监测起点；使用：最终布设与终检采用同一视图；边界：塔端口需为path首带，配送分流从全部并联臂汇入后的route.start起监测，不能把部分臂流量冒充整路覆盖。
func (b *builder) directFacilityBoundaryMonitorRoutes(routes []*transportRoute) []*transportRoute {
	if b.directBoundaryUnits == nil {
		return routes
	}
	views := make([]*transportRoute, 0, len(routes))
	prefixes := map[*placed][]*placed{}
	starts := map[*placed]*placed{}
	if b.denseFlyBlackbox != nil {
		for _, facility := range b.denseFlyBlackbox.facilities {
			if !facility.endpoint.input || !b.setting.EnableFlowMonitor {
				continue
			}
			if len(facility.routes) == 1 && len(facility.endpoint.belts) >= 2 {
				prefixes[facility.routes[0].start] = []*placed{facility.endpoint.belts[1], facility.endpoint.belts[0]}
			}
			for route, head := range facility.monitorHeads {
				starts[route.start] = head
			}
		}
	}
	for _, route := range routes {
		if route == nil || route.from != nil || route.edge.FlowKind != "external-input" || len(route.path) == 0 || route.boundary == nil {
			views = append(views, route)
			continue
		}
		item := route.boundary.record.ItemID
		station := item == 2103 || item == 2104
		delivery := item == 2107 && b.denseFlyBlackbox != nil
		if !station && !delivery || station && route.path[0] != route.start {
			views = append(views, route)
			continue
		}
		desired := route.start
		if starts[route.start] != nil {
			desired = starts[route.start]
		}
		start := -1
		for i, node := range route.path {
			if node == desired {
				start = i
				break
			}
		}
		if start < 0 {
			views = append(views, route)
			continue
		}
		view := *route
		view.path = route.path[start:]
		if prefix := prefixes[route.start]; len(prefix) > 0 {
			view.path = append(append([]*placed{}, prefix...), view.path...)
		}
		view.start, view.boundary = view.path[0], view.path[0]
		views = append(views, &view)
	}
	return views
}
