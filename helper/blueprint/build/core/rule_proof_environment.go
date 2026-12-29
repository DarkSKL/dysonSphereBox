package build

// 文件职责：为单项规则创建独占临时读视图并保留必要输出。
// 使用：CheckRule固定分派；边界：不保留可变Builder，不调度后续规则，不向输入快照写报告。

import (
	"context"
	"reflect"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// ruleEnvironment 职责：保存单项计算的局部视图；使用：规则执行期间；边界：执行完成后只签发独立报告及值证明。
type ruleEnvironment struct {
	// geometry/ctx 职责：固定输入及当前取消；使用：只读计算；边界：不保留到证明中。
	geometry GeometrySnapshot
	ctx      context.Context
	// cloner/document/request/surface 职责：隔离检查输入；使用：派生缓存及错误写入检测；边界：不与公开容器共享。
	cloner   *finalizationCloner
	document blueprint.Document
	// temporary 职责：持有本条规则的可写建筑副本；使用：通过未修改校验后归还；边界：保留产物不得引用该暂存。
	temporary *ruleBuildingScratch
	request   Request
	surface   *surfaceEncoding
	// builder 职责：按需重建短时实体关系图；使用：机器和物流检查；边界：不进入最终RuleProof。
	builder *builder
	// kind 职责：决定规则视图的隔离范围；使用：在实体校验前选取视图；边界：有重建或写入能力的规则使用完整副本。
	kind RuleKind
	// logistics/audit/checks/density/networkCount 职责：保存当前规则必要输出；使用：封闭签发；边界：不推进实体版本。
	logistics    *ruleLogisticsState
	audit        *RuleAudit
	checks       []LogisticsCheck
	density      *DensityReport
	networkCount int
}

// newRuleEnvironment 职责：复制单项所需内容并显式消费前置结果；使用：CheckRule；边界：不运行前置规则。
func newRuleEnvironment(ctx context.Context, g GeometrySnapshot, kind RuleKind, parents []RuleProof) *ruleEnvironment {
	c := newFinalizationCloner()
	temporary := borrowRuleBuildings()
	e := &ruleEnvironment{temporary: temporary, geometry: g, ctx: g.data.rules.validationContext(ctx), cloner: c, kind: kind, document: temporary.copyDocument(c, g.data.document), request: c.buildRequest(ruleRequestInput(g.data.request, kind, g.data.evidence)), surface: copyRuleSurface(c, g.data.surface)}
	for _, parent := range parents {
		if e.logistics == nil && parent.data.logistics != nil {
			e.logistics = cloneRuleLogisticsState(c, parent.data.logistics)
		}
	}
	return e
}

// ruleRequestInput 职责：只复制当前规则确实读取的需求字段。使用：建立独占副本和校验副本未变时用相同的投影。
// 边界：机器和联合周期塔保留规范产线。级联关系、专项工艺、未知规则及缺少策略的路径仍用完整输入。
func ruleRequestInput(req Request, kind RuleKind, source *finalizationEvidence) Request {
	switch kind {
	case RuleMachines, RuleTransportTopology:
		if source == nil || source.policy == nil || source.policy.stripCasimir || source.policy.directFoundry {
			return req
		}
		req.Plan = quant.Result{Dataset: req.Plan.Dataset}
		if kind == RuleTransportTopology && !source.policy.logistics.periodicJoined {
			req.productions = nil
		}
	case RuleByproductPriority:
		if source == nil || source.flowGraph == nil || len(req.Plan.DeliverItemIDs) > 0 || hasCascadeOutputs(source.flowGraph) {
			return req
		}
		req.Plan = quant.Result{Dataset: req.Plan.Dataset}
		req.productions = nil
	case RuleReferences, RuleLatitude, RulePastedSlots, RuleBeltDistance, RuleStaticColliders,
		RuleTankPorts, RulePowerSpacing, RuleStationSpacing, RuleBeltCrossings, RuleBeltBuildingOccupancy,
		RuleInserterGeometry, RuleSplitterClearance, RuleStationPorts, RuleStorageRoof, RulePowerNetwork,
		RuleSprayChannels, RuleBuffers, RuleDeliveries, RuleProducerSplits, RuleMaterialNetworks,
		RuleRoutes, RuleRecycles, RuleSelfSpray, RuleLeftovers, RuleSharedCapacity, RuleConservation,
		RuleBoundaries, RuleLayoutMetrics, RuleDensityReport, RuleMonitors:
		req.Plan = quant.Result{Dataset: req.Plan.Dataset}
		req.productions = nil
	}
	return req
}

// canInspectFrozenEntities 职责：限定机器和运输拓扑检查可共享的只读实体。使用：实体视图选择。
// 边界：未审查的装配策略仍隔离整图，不把报告、警告或临时重绑结果交给其他规则。
func canInspectFrozenEntities(p *assemblyPolicy) bool {
	if p == nil || p.stripCasimir || p.packedCollider || p.directFoundry || p.logistics.periodicJoined {
		return false
	}
	switch p.records {
	case recordConnected, recordStation, recordFlyBlackbox, recordStationBlackbox, recordFly:
		return true
	}
	return false
}

// entityView 职责：按需创建当前检查的独占关系图；使用：真正需要指针证据的规则；边界：只应用已有证明中的报告和索引值，不补跑规则。
func (e *ruleEnvironment) entityView() *builder {
	if e.builder != nil {
		return e.builder
	}
	source := e.geometry.data.evidence
	var b *builder
	switch e.kind {
	case RuleMachines, RuleTransportTopology:
		// 普通机器核验只读取实体并写本条报告。配送拓扑重绑只替换当前视图的路线表。
		// 保留特殊工艺、周期拼接和未知策略的原有完整副本。
		if !canInspectFrozenEntities(source.policy) {
			b = source.validationView(e.cloner)
			break
		}
		fallthrough
	case RuleByproductPriority, RuleBuffers, RuleDeliveries, RuleProducerSplits, RuleMaterialNetworks,
		RuleRoutes, RuleRecycles, RuleSelfSpray, RuleLeftovers, RuleSharedCapacity, RuleConservation,
		RuleBoundaries, RuleMonitors, RuleLayoutMetrics, RuleDensityReport:
		view := *source
		if e.logistics != nil {
			// 父规则的报告已在 newRuleEnvironment 中独立复制，无需再复制一份即将被覆盖的几何初稿。
			view.logistics = nil
		}
		b = view.readOnlyValidationView(e.cloner)
	default:
		b = source.validationView(e.cloner)
	}
	b.generationCtx = e.ctx
	b.warnings = append([]string(nil), e.geometry.data.warnings...)
	if e.logistics != nil {
		b.logistics = e.logistics.summary
		b.warnings = append([]string(nil), e.logistics.warnings...)
		if b.mode1Deliveries != nil && e.logistics.deliveryChecked {
			b.mode1Deliveries.verified = true
			b.mode1Deliveries.edges = map[[2]*placed]bool{}
			for edge, value := range e.logistics.deliveryEdges {
				b.mode1Deliveries.edges[[2]*placed{b.all[edge[0]], b.all[edge[1]]}] = value
			}
		}
	}
	e.builder = b
	return b
}

// checkUnchanged 职责：拒绝单项检查误改文档或请求；使用：签发前；边界：不为新内容重签旧指纹。
func (e *ruleEnvironment) checkUnchanged() error {
	// 定稿摘要在首项检查前核对；用独占副本和定稿逐值比较，避免逐项重新编码并计算同一摘要。
	if !sameRuleDocument(e.document, e.geometry.data.document) || !reflect.DeepEqual(e.request, ruleRequestInput(e.geometry.data.request, e.kind, e.geometry.data.evidence)) {
		return ruleProofError("单项规则意外修改冻结实体或需求")
	}
	return nil
}

// execute 职责：把一个固定ID交给同职责真实实现；使用：CheckRule；边界：一次只运行一项，不循环补齐其它证明。
func (e *ruleEnvironment) execute(kind RuleKind) error {
	switch kind {
	case RuleReferences:
		_, err := executePlanetRule(e.ctx, kind, e.request, e.surface, e.document.Buildings)
		if err == nil && e.request.Plan.Dataset != "" {
			_, err = quant.LoadDataset(e.request.Plan.Dataset)
		}
		return err
	case RuleLatitude:
		var plan *SurfacePlan
		if e.geometry.data.surface != nil {
			plan = e.surface.plan
		}
		if err := validateDensityLatitudePlan(e.request.SurfaceLayout, plan); err != nil {
			return err
		}
		if e.geometry.data.surface != nil {
			return e.surface.validateDenseStaticLatitude(e.ctx, e.request.SurfaceLayout, e.document.Buildings)
		}
		return nil
	case RuleMachines:
		b := e.entityView()
		if b.policy.stripCasimir {
			p, err := proveStripCasimir(e.ctx, e.document.Buildings, e.surface, e.request)
			if err != nil {
				return err
			}
			b.retainStripBoundary(p)
		}
		if b.policy.directFoundry {
			if _, err := proveDirectFoundry(e.ctx, e.document.Buildings, e.surface, e.request.Plan); err != nil {
				return err
			}
		}
		before := len(b.logistics.Checks)
		if err := b.verifyMachineDirectSpans(e.ctx, e.surface, e.document.Buildings); err != nil {
			return err
		}
		if err := b.verifyGroundRackSpans(e.ctx, e.surface, e.document.Buildings); err != nil {
			return err
		}
		if err := b.checkFinalMachineIntegrity(e.ctx, e.request, e.geometry.data.dataset); err != nil {
			return err
		}
		e.checks = append([]LogisticsCheck(nil), b.logistics.Checks[before:]...)
		return nil
	case RuleSprayChannels:
		return e.checkSprayChannels()
	case RuleTransportTopology, RuleByproductPriority, RuleBuffers, RuleDeliveries, RuleProducerSplits, RuleMaterialNetworks, RuleRoutes, RuleRecycles, RuleSelfSpray, RuleLeftovers, RuleSharedCapacity, RuleConservation, RuleBoundaries, RuleMonitors:
		return e.executeLogistics(kind)
	case RuleLayoutMetrics:
		return e.measureLayout()
	case RuleDensityReport:
		var err error
		e.density, err = e.entityView().densityReport(e.request, "", e.logistics.summary.Metrics.EnvelopeArea)
		return err
	default:
		count, err := executePlanetRule(e.ctx, kind, e.request, e.surface, e.document.Buildings)
		e.networkCount = count
		return err
	}
}

// checkSprayChannels 职责：独立证明实际喷涂先后与每个供剂宿主可达；使用：机器证明后的喷涂工具；边界：不创建供剂或把喷涂参数当持续供给证明。
func (e *ruleEnvironment) checkSprayChannels() error {
	// 先排除没有装配喷涂、共享宿主或实体喷涂机的情形。即使无喷涂，也要拒绝悬空的共享剂口。
	evidence := e.geometry.data.evidence
	if evidence != nil && evidence.policy != nil && !evidence.policy.sprayStreets {
		plain := true
		for _, line := range evidence.machineLines {
			if line == nil || len(line.coaters) > 0 {
				plain = false
				break
			}
		}
		if plain {
			for i := range e.document.Buildings {
				if e.document.Buildings[i].ItemID == 2313 {
					plain = false
					break
				}
			}
		}
		if plain {
			view := builder{denseMaterialNetworks: evidence.denseMaterialNetworks, transportRoutes: evidence.transportRoutes}
			if !view.hasStationSharedCoaters() {
				if err := e.ctx.Err(); err != nil {
					return err
				}
				_, err := view.validateStationSharedCoaters(e.ctx, nil)
				return err
			}
		}
	}
	b := e.entityView()
	matches, err := proveSurfaceSprayChannels(e.ctx, e.surface, e.document.Buildings)
	if err != nil {
		return err
	}
	positions := make(map[*placed]int, len(b.all))
	alive := map[*placed]bool{}
	for i, entity := range b.all {
		alive[entity] = true
		positions[entity] = i
	}
	graph := finalMaterialGraphFromLive(b.all, alive)
	belts := indexFinalCoaterBelts(b.all)
	b.appendProductionBufferEdges(graph)
	filter := func(rows [][]*placed) [][]*placed {
		out := make([][]*placed, len(rows))
		for i, row := range rows {
			for _, node := range row {
				if alive[node] {
					out[i] = append(out[i], node)
				}
			}
		}
		return out
	}
	shared, err := b.validateStationSharedCoaters(e.ctx, alive)
	if err != nil {
		return err
	}
	for _, registered := range b.machineLines {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		view := *registered
		view.inputs = filter(view.inputs)
		view.outputs = filter(view.outputRows())
		if len(view.outputs) > 0 {
			view.output = view.outputs[0]
		}
		// 共享街道由后续全图支配检查验证实际先后，旧局部喷涂照常验证。
		if !view.sprayStreetShared || b.policy == nil || !b.policy.sprayStreets {
			if err := validateLineSprayOrderExcept(&view, shared[registered]); err != nil {
				return err
			}
		}
		if err := verifySurfaceLineDoses(&view, b.all, positions, matches, belts, graph); err != nil {
			return err
		}
	}
	return b.checkSprayStreetDominance(alive)
}
