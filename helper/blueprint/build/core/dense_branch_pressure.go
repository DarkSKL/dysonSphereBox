package build

// 文件职责：识别单带受限且原料分支与余料出口同时占用厂界的密铺任务。
// 使用：直连、配送与物流塔各按自己的真实端口选择已支持的首试方案。
// 边界：只读冻结图和已授权纬带，仍保留原候选、精修、运输验收及形状检查。

// splitBranchesNeedRoom 职责：比较原选区实际行数与现有机排规模估计。
// 使用：各模式检查自身策略后。边界：明确排除混流、缓存、级联、未授权扩带及其它纬档。
func (input *PreparedInput) splitBranchesNeedRoom() bool {
	if input == nil || input.graph == nil {
		return false
	}
	req := input.request
	if req.Density != densityDense || len(req.productions) < 2 || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer ||
		req.SurfaceLayout == nil ||
		req.SurfaceLayout.Mode != "explicitTropic" || !req.SurfaceLayout.ExpandAdjacent {
		return false
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || selection.tier < 2 || selection.tier > 3 {
		return false
	}
	band, _, err := densityLatitudeBand(req.SurfaceLayout.LatitudeZone, req.SurfaceLayout.GridSegment)
	if err != nil || denseAdjacentIdealRows(req.Plan.MachineCount) <= band.high-band.low+1 {
		return false
	}
	return input.splitFeedCountWithLeftover() > 0
}

// splitFeedCountWithLeftover 职责：识别余料出口和多个外部供料分支同时占用厂界的拓扑。
// 使用：按物料分别统计不同去向，重复边不重复计数。边界：没有余料或指定级联顺序时不改变候选次序。
func (input *PreparedInput) splitFeedCountWithLeftover() int {
	type feed struct {
		first string
		split bool
	}
	materials := map[int]feed{}
	count, leftover := 0, false
	for _, edge := range input.graph.Edges {
		if edge.ConsumptionTier > 0 {
			return 0
		}
		switch edge.FlowKind {
		case "external-input":
			old, seen := materials[edge.ItemID]
			if !seen {
				materials[edge.ItemID] = feed{first: edge.TargetNodeID}
			} else if !old.split && old.first != edge.TargetNodeID {
				old.split = true
				materials[edge.ItemID] = old
				count++
			}
		case "leftover":
			leftover = true
		}
	}
	if !leftover {
		return 0
	}
	return count
}

// stationGradeWindow 职责：表示多原料塔厂在原授权区内的首选试装位置。
// 使用：首个窗口与实际塔排从同一判据取值。边界：只描述次序，不携带面积或扩大纬带许可。
type stationGradeWindow uint8

const (
	stationGradeDefault stationGradeWindow = iota // 保留初始顺序
	stationGradeSingle                            // 常规原生单带
	stationGradePrecise                           // 按真实原型轮廓装配的原生单带
	stationGradeWide                              // 超出单带排长时按已授权的原生邻带装配
)

// preferredStationGradeWindow 职责：识别多种并行原料各自分流且要留出余料与缓坡的塔厂。
// 使用：边缘机排优先真实轮廓，赤道大厂按理想行数与已配置的单带规格选窗。
// 边界：混带、监测、缓存、极区、无并行进料和未授权邻带的请求保持原序。
func (input *PreparedInput) preferredStationGradeWindow() stationGradeWindow {
	if input == nil || input.graph == nil {
		return stationGradeDefault
	}
	req := input.request
	if (req.Mode != 3 && req.Mode != 4) || req.Density != densityDense || req.SurfaceLayout == nil || req.SurfaceLayout.Mode != "explicitTropic" ||
		!req.SurfaceLayout.ExpandAdjacent || req.search == nil || len(req.search.NativeWindowRows) == 0 || !req.Setting.DisableVerticalBelts ||
		req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor || len(req.productions) < 2 {
		return stationGradeDefault
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || selection.tier > 3 {
		return stationGradeDefault
	}
	if !parallelFactoryImports(req) || input.splitFeedCountWithLeftover() < 2 {
		return stationGradeDefault
	}
	large := req.Plan.MachineCount >= req.search.LargeLayoutThreshold
	if large {
		if selection.tier != 1 || selection.position != "center" {
			return stationGradeDefault
		}
		maxRows := 0
		for _, rows := range req.search.NativeWindowRows {
			maxRows = max(maxRows, rows)
		}
		if denseAdjacentIdealRows(req.Plan.MachineCount) > maxRows {
			return stationGradeWide
		}
		return stationGradeSingle
	}
	if selection.position == "center" {
		return stationGradeDefault
	}
	return stationGradePrecise
}

// stationGradeProbe 职责：返回是否优先原生单带及其精度。
// 使用：严格窗口枚举。边界：需邻带的机排仍由独立的获准扩带组枚举。
func (input *PreparedInput) stationGradeProbe() (prefer, precise bool) {
	choice := input.preferredStationGradeWindow()
	return choice == stationGradeSingle || choice == stationGradePrecise, choice == stationGradePrecise
}

// permitsWideGradeRows 职责：限制双向坡道试排只在用户已授权的、恰好符合规模估计的原生邻带上运行。
// 使用：枚举和实际装配共用。边界：不覆盖偏置、旋转、镜像或更宽的备用窗口。
func (input *PreparedInput) permitsWideGradeRows() bool {
	if input == nil {
		return false
	}
	g := input.geometry
	return g.Strategy == "native-window" && g.ExpandAdjacent && !g.OffsetWindow && !g.TurnLongRows && !g.Mirror &&
		g.ExtentRows == denseAdjacentIdealRows(input.request.Plan.MachineCount) && input.preferredStationGradeWindow() == stationGradeWide
}

// prioritizeWideGradeRows 职责：预先剔除从另一端复核会超限的斜坡，避免整厂接通后才因球面坡度过大而重排。
// 使用：从现有横向基础排派生一个试装，按余料能否用单带外送选择独立或共享出口。
// 边界：无对应基础排时不新增方案，旧候选和完整终检均保留；主路与接头共用原静态取样和坡度限值。
func (input *PreparedInput) prioritizeWideGradeRows(specs []StationCandidateSpec) []StationCandidateSpec {
	if !input.permitsWideGradeRows() {
		return specs
	}
	shared := parallelFactoryFlowsAtLeast(input.request.Setting.BeltLv, input.request.Plan.Leftovers, 2)
	best := -1
	for i, s := range specs {
		if s.WideRampRows {
			return specs
		}
		want := StationCandidateSpec{Kind: "blackbox", Density: densityDense, StationID: s.StationID, InputFingerprint: s.InputFingerprint, WarperStock: s.WarperStock, Order: 2, HeightChoice: 1, MaxSpan: s.MaxSpan, SharedOutputs: shared}
		if s == want && s.MaxSpan > 0 && (best < 0 || specs[best].MaxSpan < s.MaxSpan) {
			best = i
		}
	}
	if best < 0 {
		return specs
	}
	trial := specs[best]
	trial.WideRampRows = true
	return append([]StationCandidateSpec{trial}, specs...)
}

// preferMeasuredSupplyWindow 职责：识别同时受原料分支和监测直段约束的中型配送或物流塔厂。
// 使用：规模达到既有首档原生窗口时启用。边界：禁垂直、高负荷专用布局和小厂沿用原策略。
func (input *PreparedInput) preferMeasuredSupplyWindow() bool {
	if input == nil {
		return false
	}
	req := input.request
	return req.Mode >= 2 && req.Mode <= 4 && req.Setting.EnableFlowMonitor && !req.Setting.DisableVerticalBelts &&
		req.search != nil && len(req.search.NativeWindowRows) > 0 && req.Plan.MachineCount < req.search.LargeLayoutThreshold &&
		denseAdjacentIdealRows(req.Plan.MachineCount) >= req.search.NativeWindowRows[0] && input.splitBranchesNeedRoom()
}

// prioritizeMonitoredSupplyTowers 职责：让同物料塔口先在可共用的独立料线上分流。
// 使用：行星塔优先面向消费端的一字塔列；星际塔优先紧凑的物料枢纽。
// 边界：只移动已有的共享进料黑盒，不合并供料量、不改塔槽或候选内容，不覆盖单带及专用回退。
func (input *PreparedInput) prioritizeMonitoredSupplyTowers(specs []StationCandidateSpec) {
	if len(specs) < 2 || input.geometry.Strategy != "native-window" || !input.geometry.ExpandAdjacent ||
		(input.request.Mode != 3 && input.request.Mode != 4) || !input.preferMeasuredSupplyWindow() {
		return
	}
	consumer := input.request.Mode == 3
	for i, s := range specs {
		expected := StationCandidateSpec{
			Kind: "blackbox", Density: densityDense, StationID: s.StationID, InputFingerprint: s.InputFingerprint, WarperStock: s.WarperStock,
			Order: s.Order, MaxSpan: s.MaxSpan, HeightChoice: s.HeightChoice, LatitudeSpan: s.LatitudeSpan,
			MaterialOrder: true, MaterialNetworks: true, SharedInputs: true, ConsumerFirst: consumer, LinearTowers: consumer,
		}
		if s.LatitudeSpan > 0 && s == expected {
			copy(specs[1:i+1], specs[:i])
			specs[0] = s
			return
		}
	}
}
