package build

// 文件职责：将成品的实际运力建议转成独立、仍待验证的几何候选。
// 使用：区域验收后仅分析一次，规则、选区、预览和编码仍走公共工作流。边界：不改变计划、端口、带线或初始档位，不继承旧证明。

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"DysonSphereBox/helper/blueprint/build/internal/throughput"
)

// TransportRefinement 职责：把不可变的逐件建议绑定到原图与候选身份。使用：仅交给同一基线的精修步骤。边界：不携带校验权限。
type TransportRefinement struct {
	source      *ruleProofIdentity
	fingerprint [32]byte
	plan        throughput.Estimate
	percent     int
	moves       []beltAdjustment
	fallback    []beltAdjustment
	// taps 职责：整组替换提案，仅在独立运力复核成立后使用。边界：失败可回退原带爪方案。
	taps []tapReplacement
	// savings 职责：保存用户允许的低档替换。使用：按整厂同种物料和单机上界核对。边界：不合并取料，不改变拓扑。
	savings []throughput.Change
}

// Available 职责：判断是否有可比较的变化。使用：决定是否进入精修分支。边界：无建议时保留原图。
func (p TransportRefinement) Available() bool {
	return p.source != nil && (len(p.plan.Changes) > 0 || len(p.moves) > 0 || len(p.taps) > 0 || len(p.savings) > 0)
}

// Count 职责：发布可供工作流逐一验证的精修数量。使用：首个通过即停止。边界：仅在有备用错位或可单独尝试升档时追加一轮。
func (p TransportRefinement) Count() int {
	if !p.Available() {
		return 0
	}
	if len(p.fallback) > 0 || (len(p.taps) > 0 || len(p.savings) > 0) && len(p.plan.Changes) > 0 {
		return 2
	}
	return 1
}

// EstimatedBytes 职责：估计封闭提案内存。使用：工作流预算。边界：不持有整份基线快照。
func (p TransportRefinement) EstimatedBytes() int64 {
	return 256 + int64(cap(p.plan.Changes)+cap(p.moves)+cap(p.fallback)+cap(p.taps)+cap(p.savings))*48
}

// PlanTransportRefinement 职责：逐端口、逐机器和逐段带爪求解固定需求下的运输余量。使用：只检查已完整验收的单张获选图。
// 边界：用料按带一二三级 1/2/4、爪一至四级 1/2/3/6 计权。未覆盖设施、预算不足或无改进都保持原图。
func (v VerifiedSnapshot) PlanTransportRefinement(ctx context.Context, percent, maxExtra int, clearance, combine bool) TransportRefinement {
	d, proof := v.geometry.data, v.validation.data
	if percent <= 0 || percent > 100 || maxExtra < 0 || maxExtra > 100 || ctx.Err() != nil || d == nil || d.evidence == nil || d.refinement.Available() || proof == nil || proof.geometry != d || proof.fingerprint != d.fingerprint || proof.logistics == nil || d.request.Mode < 1 || d.request.Mode > 4 {
		return TransportRefinement{}
	}
	if p := d.evidence.policy; p != nil && (p.packedCollider || p.stripCasimir || p.directFoundry) {
		return TransportRefinement{}
	}
	if len(d.evidence.all) != len(d.document.Buildings) {
		return TransportRefinement{}
	}
	proposal := TransportRefinement{source: d.proofIdentity, fingerprint: d.fingerprint, percent: percent}
	if proof.logistics.Metrics.localBeltRisk {
		if !clearance || d.request.Density != densityDense || d.surface == nil {
			return TransportRefinement{}
		}
		large := largeRailAdjustment(d.request)
		proposal.moves = planBeltClearance(ctx, d.document, proof.logistics, false, large)
		if len(proposal.moves) == 0 || ctx.Err() != nil {
			return TransportRefinement{}
		}
		other := planBeltClearance(ctx, d.document, proof.logistics, true, large)
		if !slices.Equal(other, proposal.moves) {
			proposal.fallback = other
		}
		// 位移和合爪、省料互斥。若实物已经没有可升档的设备，无需再作空的升档搜索；
		// 对完整候选的容量、球面、采样及选区检查仍由统一工作流执行。
		if large && !railUpgradeAvailable(d.document.Buildings) {
			return proposal
		}
	}
	if maxExtra == 0 || d.request.Setting.LockTransportLevels {
		return proposal
	}
	lines, ports, ok := transportEndpoints(d.bindings, proof.logistics.ExternalPorts)
	if !ok {
		return proposal
	}
	plan, ok := throughput.Evaluate(ctx, d.document.Buildings, d.request.Plan, lines, ports, percent)
	if ctx.Err() != nil {
		return TransportRefinement{}
	}
	if ok && len(plan.Changes) > 0 && plan.Extra*100 <= maxExtra*plan.Weight {
		proposal.plan = plan
	}
	if combine && len(proposal.moves) == 0 {
		proposal.taps = planTapReplacements(ctx, d, proposal.plan, lines, ports, percent)
	}
	if d.request.Setting.EconomizeTransport && d.request.Setting.StationInputPilerLevel <= 1 && !d.request.Setting.EnableIntermediateBuffer &&
		len(proof.logistics.PacketBelts) == 0 && len(proposal.taps) == 0 && len(proposal.moves) == 0 {
		proposal.savings = throughput.Conserve(ctx, d.document.Buildings, d.request.Plan, lines, ports, percent, proposal.plan.Changes)
	}
	if ctx.Err() != nil {
		return TransportRefinement{}
	}
	return proposal
}

// matchesTransport 职责：检查运输设施与装配规格一致，或属于在该规格上授权的换档或取料组替换。使用：机器、端口及路线的档位检查。
// 边界：只有私有定稿副本能标记替换。单独改动实体、未授权降级、跨类别或单换型号均不能通过。
func (p *placed) matchesTransport(item int) bool {
	if p == nil {
		return false
	}
	if p.transportBase == 0 {
		return p.transferCount == 0 && !p.transportReduced && int(p.record.ItemID) == item
	}
	if p.transportReduced {
		if p.transferCount != 0 || int(p.transportBase) != item || p.record.ItemID >= p.transportBase || p.record.ModelIndex != p.transportModel || p.transportModel <= 0 {
			return false
		}
		if item == 2002 || item == 2003 {
			return surfaceIsBelt(p.record.ItemID)
		}
		if (item != 2012 && item != 2013) || p.record.ItemID < 2011 || p.input == nil || p.output == nil {
			return false
		}
		a, b := p.input.record, p.output.record
		return a.RecipeID > 0 && surfaceIsBelt(b.ItemID) || b.RecipeID > 0 && surfaceIsBelt(a.ItemID)
	}
	if p.transferCount > 0 {
		if p.transferCount < 2 || p.transferCount > 4 || int(p.transportBase) != item || p.record.ModelIndex != p.transportModel || p.transportModel <= 0 {
			return false
		}
		if p.input == nil || p.output == nil || !surfaceIsBelt(p.input.record.ItemID) || !surfaceIsBelt(p.output.record.ItemID) || p.record.FilterID <= 0 || len(p.record.Parameters) != 1 || p.record.Parameters[0] != 1 || p.record.InputFromSlot != -1 || p.record.OutputToSlot != -1 {
			return false
		}
		return item == 2011 && (p.record.ItemID == 2012 && p.transferCount == 2 || p.record.ItemID == 2013) || item == 2012 && p.record.ItemID == 2013 && p.transferCount == 2
	}
	return int(p.transportBase) == item && p.record.ItemID == p.transportBase+1 && p.record.ModelIndex == p.transportModel && p.transportModel > 0 &&
		(item == 2001 || item == 2002 || item == 2011 || item == 2012)
}

// message 职责：按设备和档位说明相对用料。使用：物流检查与结果提示。边界：固定需求可行不表示游戏一定满产。
func (p TransportRefinement) message() string {
	prefix := ""
	if len(p.moves) > 0 {
		prefix = fmt.Sprintf("已错开 %d 处密铺带段，端口和连接未变。", len(p.moves))
	}
	if len(p.taps) > 0 {
		total, second, third := 0, 0, 0
		for _, g := range p.taps {
			total += g.count
			if g.to == 2012 {
				second++
			} else {
				third++
			}
		}
		var list []string
		if second > 0 {
			list = append(list, fmt.Sprintf("二级 %d 个", second))
		}
		if third > 0 {
			list = append(list, fmt.Sprintf("三级 %d 个", third))
		}
		prefix += fmt.Sprintf("合并 %d 组并联取料，原有 %d 个分拣器，现用%s，减少 %d 个。传送带、机器和外部接口保持原位。", len(p.taps), total, strings.Join(list, "、"), total-len(p.taps))
	}
	if len(p.savings) > 0 {
		var belts, arms int
		for _, e := range p.savings {
			if surfaceIsBelt(e.From) {
				belts++
			} else {
				arms++
			}
		}
		var list []string
		if belts > 0 {
			list = append(list, fmt.Sprintf("%d 节传送带", belts))
		}
		if arms > 0 {
			list = append(list, fmt.Sprintf("%d 个分拣器", arms))
		}
		prefix += "按配置满载上界省料，" + strings.Join(list, "和") + "改用低档型号。"
	}
	if len(p.plan.Changes) == 0 && len(p.taps) == 0 && len(p.savings) == 0 {
		return prefix
	}
	counts := [2][2]int{}
	for _, e := range p.plan.Changes {
		if surfaceIsBelt(e.From) {
			counts[0][e.From-2001]++
		} else {
			counts[1][e.From-2011]++
		}
	}
	parts := make([]string, 0, 4)
	for j, name := range []string{"传送带", "分拣器"} {
		for k, n := range counts[j] {
			if n > 0 {
				parts = append(parts, fmt.Sprintf("%s Mk.%d→Mk.%d 共 %d 件", name, k+1, k+2, n))
			}
		}
	}
	if len(parts) > 0 {
		prefix += fmt.Sprintf("在基础档位上局部升档，%s。", strings.Join(parts, "，"))
	}
	return prefix + fmt.Sprintf("按计划外口和单层运输核算，存在带爪负荷不超过 %d%% 的分流。物流摘要顶部显示布线基准档位，实际型号见建筑统计。供电、机队和持续产量需在游戏内验证。", p.percent)
}

// RefineTransport 职责：复制实体关系和最终记录，逐项同步设备与模型。使用：独立候选接收原图的封闭提案。
// 边界：只共享不可变输入，必须经新纬度复测、定稿及完整验收，任一条目不匹配都不提交半成品。
func (v VerifiedSnapshot) RefineTransport(ctx context.Context, p TransportRefinement, index int) (GeometryDraft, error) {
	d := v.geometry.data
	if d == nil || index < 0 || index >= p.Count() || !p.Available() || p.source != d.proofIdentity || p.fingerprint != d.fingerprint || d.refinement.Available() {
		return GeometryDraft{}, ruleProofError("局部换档提案与获选图身份不一致")
	}
	if err := checkFinalGeometry(ctx, v.geometry); err != nil {
		return GeometryDraft{}, err
	}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return GeometryDraft{}, err
	}
	c := newFinalizationCloner()
	evidence := captureFinalizationEvidence(d.evidence.cloneSource(), c)
	doc := d.document
	doc.Buildings = slices.Clone(d.document.Buildings)
	if index == 1 {
		p.moves = p.fallback
		p.taps = nil
		p.savings = nil
	}
	if len(p.savings) > 0 && (d.request.Setting.LockTransportLevels || !d.request.Setting.EconomizeTransport || len(p.taps) > 0 || len(p.moves) > 0) {
		return GeometryDraft{}, ruleProofError("当前布局不允许降档省料")
	}
	for group, changes := range [][]throughput.Change{p.plan.Changes, p.savings} {
		for _, e := range changes {
			if e.Index < 0 || e.Index >= len(doc.Buildings) || e.Index >= len(evidence.all) || evidence.all[e.Index] == nil {
				return GeometryDraft{}, ruleProofError("局部换档记录下标无效")
			}
			a, b := evidence.all[e.Index], &doc.Buildings[e.Index]
			if int(b.Index) != e.Index || a.transportBase != 0 || a.record.ItemID != e.From || b.ItemID != e.From || a.record.ModelIndex != b.ModelIndex || facts.models[int(e.From)] != b.ModelIndex {
				return GeometryDraft{}, ruleProofError("局部换档源设备与实体不一致")
			}
			a.transportBase, a.transportModel = e.From, facts.models[int(e.To)]
			a.transportReduced = group == 1
			a.record.ItemID, a.record.ModelIndex = e.To, a.transportModel
			if !a.matchesTransport(int(e.From)) {
				return GeometryDraft{}, ruleProofError("局部换档设备、模型或方向不匹配")
			}
			b.ItemID, b.ModelIndex = e.To, a.transportModel
		}
	}
	p.fallback = nil
	zones := d.zones
	if len(p.moves) > 0 {
		// 运输拓扑按原有指针注册。与密铺重定位一致，局部坐标以最终记录为准。
		for _, m := range p.moves {
			if m.index < 0 || m.index >= len(doc.Buildings) {
				return GeometryDraft{}, ruleProofError("局部带段下标无效")
			}
			rec := &doc.Buildings[m.index]
			if !surfaceIsBelt(rec.ItemID) || rec.LocalOffset != m.before || rec.LocalOffset2 != m.before || rec.LocalOffset.Z != m.after.Z {
				return GeometryDraft{}, ruleProofError("局部带段提案与原位置不符")
			}
			if len(rec.Parameters) != 0 && (!largeRailAdjustment(d.request) || v.validation.data == nil || v.validation.data.geometry != d || !internalRailIcon(d.document, v.validation.data.logistics, m.index)) {
				return GeometryDraft{}, ruleProofError("不能移动未核实的物料或速率标记")
			}
			rec.LocalOffset, rec.LocalOffset2 = m.after, m.after
		}
		view := builder{all: evidence.all, zones: d.zones}
		zones = view.relocatedProductionZones(doc.Buildings)
	}
	if evidence.logistics != nil && requiresRelocationRange(d.request, d.surface) {
		evidence.logistics.Checks = slices.DeleteFunc(evidence.logistics.Checks, func(x LogisticsCheck) bool {
			return x.RuleID == "dense-surface-rigid-relocation" || x.RuleID == "dense-surface-orthogonal"
		})
	}
	work := &geometryDraftData{phase: geometryCargoBound, surface: d.surface, records: doc.Buildings, bindings: d.bindings, shared: d.shared, zones: zones, refinement: p}
	if len(p.taps) > 0 {
		if !compactTapDraft(work, evidence, c, facts.models) {
			return GeometryDraft{}, ruleProofError("并联取料合并后不能完整保留原有归属和连接")
		}
		p = work.refinement
	}
	assembly := &assemblySnapshotData{evidence: evidence, policy: evidence.policy, models: facts.models, context: d.geometryContext, controls: d.controls, request: d.request, catalog: geometryCatalog{dataset: d.dataset}, warnings: append(slices.Clip(d.warnings), p.message())}
	if d.previewScene != nil {
		session := previewFromContext(ctx)
		if session == nil || session == d.previewScene.session {
			return GeometryDraft{}, ruleProofError("运输精修缺少独立预览会话")
		}
		session.start()
		assembly.preview = session
		for _, a := range evidence.all {
			a.previewID = ""
		}
	}
	if err := ctx.Err(); err != nil {
		return GeometryDraft{}, err
	}
	// 原型或取料组合改变后，交给原有范围工具逐起点检查。记录、过滤和机带编号已经同步，不重复添加路线。
	assembly.bytes = c.retainedBytes(d.bytes + p.EstimatedBytes() + 4096)
	work.assembly, work.bytes = AssemblySnapshot{assembly}, assembly.bytes
	return GeometryDraft{data: work}, nil
}

// FreezeTransportRefinement 职责：在连续纬度复测完成后生成新版内容。使用：拓扑、速率标注及优先级与已验收母图相同。边界：不能给普通未标注的草稿跨阶段定稿。
func FreezeTransportRefinement(ctx context.Context, draft GeometryDraft) (GeometrySnapshot, error) {
	if err := draft.checkPhase(ctx, geometryRangeComputed); err != nil {
		return GeometrySnapshot{}, err
	}
	if !draft.data.refinement.Available() {
		return GeometrySnapshot{}, ruleProofError("缺少基于成品的运输精修")
	}
	return freezeGeometryContent(ctx, draft.data)
}

// preservesLatitudeRange 职责：确保已有粘贴纬度仍在精修图的实测范围内。使用：两张成品完成区域验收后比较。边界：不将缺省范围推断为任意纬度。
func preservesLatitudeRange(next, old *SurfacePlan) bool {
	if old == nil {
		return next == nil
	}
	if next == nil || next.AnchorLatitudeGrid != old.AnchorLatitudeGrid {
		return false
	}
	if low := old.SafeLatitudeMinDegrees; low != nil && (next.SafeLatitudeMinDegrees == nil || *next.SafeLatitudeMinDegrees > *low) {
		return false
	}
	if high := old.SafeLatitudeMaxDegrees; high != nil && (next.SafeLatitudeMaxDegrees == nil || *next.SafeLatitudeMaxDegrees < *high) {
		return false
	}
	return true
}

// PreferTransportRefinement 职责：只接受刚刚验收的同图精修方案。使用：与本次基线比较。边界：其他几何、无变化或不同来源均不能取代原图。
func PreferTransportRefinement(next, base VerifiedSnapshot) bool {
	a, b := next.geometry.data, base.geometry.data
	if a == nil || b == nil || next.validation.data == nil || base.validation.data == nil || next.validation.data.geometry != a || base.validation.data.geometry != b {
		return false
	}
	p := a.refinement
	first, old := next.Metrics(), base.Metrics()
	if first.localBeltRisk || !preservesLatitudeRange(next.validation.data.surfacePlan, base.validation.data.surfacePlan) {
		return false
	}
	if len(p.taps) > 0 || len(p.savings) > 0 {
		prior, nextProof := base.validation.data.logistics, next.validation.data.logistics
		if prior == nil || nextProof == nil || first.EnvelopeArea > old.EnvelopeArea+1e-6 || first.TotalBeltLengthMeters > old.TotalBeltLengthMeters+1e-6 ||
			!sameTapPorts(prior.ExternalPorts, nextProof.ExternalPorts, tapRemap(len(b.document.Buildings), p.taps)) {
			return false
		}
	}
	if len(p.moves) > 0 {
		// 一个调整点最多多用半米，多点全图最多一米。高纬图以复测后的实际弧长为准。
		extra := min(1., .5*float64(len(p.moves)), .005*max(100., old.TotalBeltLengthMeters))
		// 等档调距不能用新扭折、穿线或斜带交换局部间距。
		if largeRailAdjustment(b.request) && first.BeltReversals > old.BeltReversals ||
			first.BeltDiagonalEdges > old.BeltDiagonalEdges || first.BeltDiagonalRuns > old.BeltDiagonalRuns ||
			first.BeltTurns > old.BeltTurns || first.BeltTightTurns > old.BeltTightTurns || first.BeltNarrowReturns > old.BeltNarrowReturns ||
			first.BeltOverlapGrid > old.BeltOverlapGrid+1e-6 || first.BeltCrossings > old.BeltCrossings || first.BeltVerticalContacts > old.BeltVerticalContacts {
			return false
		}
		if first.EnvelopeArea > old.EnvelopeArea+1e-6 || first.TotalBeltLengthMeters > old.TotalBeltLengthMeters+extra {
			return false
		}
	}
	return p.Available() && p.source == b.proofIdentity && p.fingerprint == b.fingerprint && a.fingerprint != b.fingerprint
}
