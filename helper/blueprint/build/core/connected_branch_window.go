package build

// 文件职责：在单带过窄的直连厂按外供带宽和余料出口优先尝试已授权的折排或原生边界排。
// 使用：首窗探测与同组规格排序。边界：不新建物流策略、修改选区或删减候选，仍按原厂区容量和终检规则选定。

// preferSplitMaterialWindow 职责：识别多工序密铺中单带无法容纳理想方形窗口的供料分支。
// 使用：仅当存在同一原料送往不同工序、余料出口及限坡或监测约束时先试一份原生布局。
// 边界：普通、混流、独供、缓存、级联、未授权扩带及其它纬档保留原有顺序。
func (input *PreparedInput) preferSplitMaterialWindow() bool {
	return input != nil && input.request.Mode == 1 && input.policy != nil && !input.policy.separateBelts &&
		(input.request.Setting.DisableVerticalBelts || input.request.Setting.EnableFlowMonitor) && input.splitBranchesNeedRoom()
}

// preferBentGradeInputs 职责：识别严格单带内多条原料带争用狭窄厂界的直连厂。
// 使用：居中窄纬带限坡时，可将串供机排折叠在已有纬度内，给并行带头留出水平入口。
// 边界：只调度已具备串供资格的方案。大厂、授权以外的几何、余料出口及指定级联均维持原序。
func (input *PreparedInput) preferBentGradeInputs() bool {
	if input == nil || input.graph == nil || input.policy == nil || input.policy.separateBelts || input.geometry.Strategy != "strict" {
		return false
	}
	req := input.request
	if req.Mode != 1 || req.Density != densityDense || len(req.productions) < 2 || req.search == nil || req.Plan.MachineCount >= req.search.LargeLayoutThreshold ||
		req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor || !req.Setting.DisableVerticalBelts ||
		req.SurfaceLayout == nil || req.SurfaceLayout.Mode != "explicitTropic" {
		return false
	}
	surface := req.SurfaceLayout
	selected, ok := densityLatitudeSelectionFor(surface.LatitudeZone)
	if !ok || selected.tier < 2 || selected.tier > 3 || selected.position != "center" {
		return false
	}
	band, _, err := densityLatitudeBand(surface.LatitudeZone, surface.GridSegment)
	if err != nil || denseAdjacentIdealRows(req.Plan.MachineCount) <= band.high-band.low+1 || !parallelFactoryImports(req) {
		return false
	}
	for _, edge := range input.graph.Edges {
		if edge.ConsumptionTier > 0 || edge.FlowKind == "leftover" {
			return false
		}
	}
	return true
}

// prioritizeConnectedBranches 职责：在首试中为并行供料口和余料出口预留空间。
// 使用：严格单带时试串供折排；原生监测用地面十字分流和正向双组街道，无监测限坡时先按真实带宽从厂界向内排。
// 边界：只移动首个同组、同物料策略的合格候选，完整保留原有排列的相对顺序与候选集合。
func (input *PreparedInput) prioritizeConnectedBranches(specs []ConnectedCandidateSpec) {
	if input == nil || len(specs) < 2 {
		return
	}
	if input.preferBentGradeInputs() {
		for i, s := range specs {
			if s.LegacyInputs {
				break
			}
			if s.SerialInputs && s.BentRows && s.ProducerSplits && s.CapacityFill && s.SplitterModel == 38 {
				copy(specs[1:i+1], specs[:i])
				specs[0] = s
				break
			}
		}
		return
	}
	if input.geometry.Strategy != "native-window" || !input.geometry.ExpandAdjacent || !input.preferSplitMaterialWindow() {
		return
	}
	// 多带外供先让相邻工序闭合，独立原料入口不用再让出分流器和接入坡道的占位。
	// 若只需一带或无此机排，仍按厂界方向试装，再回退到原有分流方案。
	monitor := input.request.Setting.EnableFlowMonitor
	parallel := !monitor && parallelFactoryImports(input.request)
	choice := -1
	for i, s := range specs {
		if s.LegacyInputs {
			break
		}
		if !s.MaterialNetworks || s.GroundRow || s.SpatialRows || s.PairedOutputs || s.BentRows || s.MachineDirect != nil || s.MallCells.MachinesPerCell != 0 ||
			s.TranslateCompact || s.BufferedShelf || s.PolarNorthAnchor || s.TurnNativeRows {
			continue
		}
		if !monitor && !s.Street && !s.ProducerSplits && s.Refine && s.DenseSpan == 0 {
			if parallel && s.ProductionPacking == conveyorLayout(conveyorByLink) {
				choice = i
				break
			}
			if s.ProductionPacking == conveyorLayout(conveyorFromDelivery) {
				choice = i
				if !parallel {
					break
				}
			}
		}
		if choice >= 0 || !s.ProducerSplits || s.Refine || s.ProductionPacking != (ProductionPackingOptions{}) {
			continue
		}
		match := !s.Street && s.SplitterModel == 39 && !s.CapacityFill && s.DenseSpan > 0
		if monitor {
			match = s.Street && s.StreetGroupLimit == 2 && s.StreetRotation == 0 && s.CapacityFill && s.SplitterModel == 38
		}
		if match {
			choice = i
			if monitor {
				break
			}
		}
	}
	if choice > 0 {
		s := specs[choice]
		copy(specs[1:choice+1], specs[:choice])
		specs[0] = s
	}
}

// wholeInputRowsKey 职责：标识就近原料口独供整排。使用：当前候选创建原料网络。边界：不改变机排的内部用料网络。
type wholeInputRowsKey struct{}

// preferWholeInputRows 职责：给窄带多路并供的机排保留各自带头。
// 使用：限坡厂减少原料分流树。边界：集中入口保留原切片回退，不变更特殊物流和其它入口策略。
func (input *PreparedInput) preferWholeInputRows(spec ConnectedCandidateSpec) bool {
	if input == nil || input.policy == nil || input.policy.separateBelts || spec.LegacyInputs || spec.SerialInputs || spec.GroundRow || spec.BufferedShelf {
		return false
	}
	r := input.request
	if r.Mode != 1 || len(r.productions) < 2 || r.Setting.UseMixed || r.Setting.EnableIntermediateBuffer || r.Setting.EnableFlowMonitor {
		return false
	}
	return input.geometry.Strategy == "native-window" && input.geometry.ExpandAdjacent && spec.MaterialNetworks && spec.Refine && spec.DenseSpan == 0 &&
		spec.ProductionPacking.ConveyorPlan == conveyorByLink && input.preferSplitMaterialWindow() && parallelFactoryImports(r)
}
