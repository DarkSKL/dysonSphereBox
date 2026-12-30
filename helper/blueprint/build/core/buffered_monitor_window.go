package build

// 文件职责：为缓存支路与流速监测共同占据厂界的密铺余料厂选择首试窗口及机排。
// 使用：根据原产能和用户所在纬带计算空间压力，再从现有同组规格中移动一个首选。
// 边界：不改工序、运输能力或球面许可，不改后续精修、候选判分和整图验收。

// bufferedMonitorNeedsRoom 职责：识别机排、监测直段和缓存出口争用同一窄纬厂界的中型工厂。
// 使用：可垂升时先试已许可的相邻带；限坡直连多带分流则先在同带内按真实格距走坡。
// 边界：居中选区、独供、级联、混流及其余专用设备策略保持原有顺序。
func (input *PreparedInput) bufferedMonitorNeedsRoom() bool {
	if input == nil || input.policy == nil || input.policy.separateBelts || input.graph == nil {
		return false
	}
	req := input.request
	if req.Density != densityDense || !req.Setting.EnableIntermediateBuffer || !req.Setting.EnableFlowMonitor || req.Setting.UseMixed ||
		(req.Mode != 1 && req.Mode != 3 && req.Mode != 4) || len(req.productions) < 2 || req.search == nil || req.Plan.MachineCount >= req.search.LargeLayoutThreshold ||
		req.SurfaceLayout == nil || req.SurfaceLayout.Mode != "explicitTropic" || len(req.Plan.Leftovers) == 0 || hasCascadeOutputs(input.graph) {
		return false
	}
	sel, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || sel.tier < 2 || sel.tier > 3 || sel.position == "center" {
		return false
	}
	band, _, err := densityLatitudeBand(req.SurfaceLayout.LatitudeZone, req.SurfaceLayout.GridSegment)
	rows, ideal := band.high-band.low+1, denseAdjacentIdealRows(req.Plan.MachineCount)
	// 与已有塔缓存分支采用相同的半倍空间估计，实际可用范围仍由球面枚举和验收决定。
	if err != nil || ideal*3/2 <= rows {
		return false
	}
	if req.Setting.DisableVerticalBelts {
		return req.Mode == 1 && ideal <= rows && parallelFactoryImports(req) && input.splitFeedCountWithLeftover() > 0
	}
	// 朝赤道时相邻带经向格数更多，优先尝试较宽邻带；朝极时保留原窗口顺序。
	equatorward := sel.hemisphere > 0 && sel.position == "south" || sel.hemisphere < 0 && sel.position == "north"
	return req.SurfaceLayout.ExpandAdjacent && equatorward
}

// prioritizeBufferedMonitorRows 职责：把首个依赖顺序机排提到同组前面。
// 使用：垂升用占地代价，限坡用接线距离代价，避免坡道被多次跨组接线占用。
// 边界：只使用配置中原有的基础跨度，不跨越集中入口、精修、容量或专用布局。
func (input *PreparedInput) prioritizeBufferedMonitorRows(specs []ConnectedCandidateSpec) {
	if len(specs) < 2 || input.geometry.Strategy != "native-window" || input.geometry.ExpandAdjacent == input.request.Setting.DisableVerticalBelts || !input.bufferedMonitorNeedsRoom() {
		return
	}
	order := 1
	if input.request.Setting.DisableVerticalBelts {
		order = 3
	}
	for i, s := range specs {
		if s.LegacyInputs {
			return
		}
		want := ConnectedCandidateSpec{Limit: s.Limit, GlobalPower: s.GlobalPower, Compact: s.Compact, DenseOrder: order, DenseSpan: s.DenseSpan}
		if s.DenseSpan > 0 && s == want {
			copy(specs[1:i+1], specs[:i])
			specs[0] = s
			return
		}
	}
}

// prioritizeBufferedMonitorTowers 职责：一字塔列优先按依赖和接线距离排列，给余料和缓存留出独立入口。
// 使用：实际进入获准邻带后。边界：保留塔型、翘曲器设定、容量、几何和指纹，后续规格次序不变。
func (input *PreparedInput) prioritizeBufferedMonitorTowers(specs []StationCandidateSpec) {
	if len(specs) < 2 || input.geometry.Strategy != "native-window" || !input.geometry.ExpandAdjacent || !input.bufferedMonitorNeedsRoom() {
		return
	}
	for i, s := range specs {
		want := StationCandidateSpec{Kind: "blackbox", Density: densityDense, StationID: s.StationID, InputFingerprint: s.InputFingerprint, WarperStock: s.WarperStock,
			Order: 3, MaxSpan: s.MaxSpan, HeightChoice: s.HeightChoice, LinearTowers: true}
		if s == want {
			copy(specs[1:i+1], specs[:i])
			specs[0] = s
			return
		}
	}
}
