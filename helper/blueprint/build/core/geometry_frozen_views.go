package build

// 文件职责：对不改变实体与记录的几何阶段只发布独占的新元数据。
// 使用：连续纬度复查、配送绑定和空速率标注；边界：前置阶段仍须验证，变更位置、记录或引用关系的其他操作依旧恢复私有工作图。

import (
	"context"
	"unsafe"
)

// computeFrozenRange 职责：用已冻结的线路和记录检查全部纬度，只替换锚点计划、区间和诊断；使用：货物重绑后；边界：不得向原实体、记录、区域表或装配控制写入。
func computeFrozenRange(ctx context.Context, draft GeometryDraft) (GeometryDraft, error) {
	next, err := advanceUnchangedGeometry(ctx, draft, geometryCargoBound, geometryRangeComputed)
	if err != nil {
		return GeometryDraft{}, err
	}
	assembly := *next.data.assembly.data
	evidence := *assembly.evidence
	// 所有路线读取同一套实体指针；规则的临时状态和检查清单由本次调用独占。
	c := newFinalizationCloner()
	view := evidence.readOnlyValidationView(c)
	assembly.controls.apply(view)
	view.policy, view.models = assembly.policy, assembly.models
	view.denseStreetRoutes, view.coaterLinks = assembly.denseStreetRoutes, assembly.coaterLinks
	view.generationCtx = assembly.context.apply(ctx)
	original := next.data.surface
	surface := *original
	surface.positionSnapshot = nil
	surface.plan = copyFinalizationPointer(c, original.plan, c.buildSurfacePlan)
	if original.relocation != nil {
		relocation := *original.relocation
		relocation.safeAnchors = nil
		surface.relocation = &relocation
	}
	if err := view.finalizeDenseRelocationRange(view.generationCtx, assembly.request, &surface, next.data.records); err != nil {
		return GeometryDraft{}, err
	}
	if err := ctx.Err(); err != nil {
		return GeometryDraft{}, err
	}
	// 仍被装配快照共同引用的编码必须指向这次完整验证后的同一份计划。
	if assembly.connectedPowerEncoding == original {
		assembly.connectedPowerEncoding = &surface
	}
	if assembly.surfaceBusEncoding == original {
		assembly.surfaceBusEncoding = &surface
	}
	extra := c.retainedBytes(4096)
	if surface.relocation != nil {
		extra += int64(cap(surface.relocation.safeAnchors)) * int64(unsafe.Sizeof(int(0)))
	}
	if view.logistics != nil {
		extra += int64(cap(view.logistics.Checks)) * int64(unsafe.Sizeof(LogisticsCheck{}))
		for _, check := range view.logistics.Checks[len(evidence.logistics.Checks):] {
			extra += int64(len(check.Message) + len(check.RuleID) + len(check.Status))
		}
	}
	evidence.logistics = view.logistics
	assembly.evidence = &evidence
	next.data.surface = &surface
	next.data.bytes += extra
	assembly.bytes = next.data.bytes
	next.data.assembly.data = &assembly
	return next, nil
}

// bindFrozenFlyRoutes 职责：将配送份额绑定到既有端点的私有路线表；使用：只在配送模式调用；边界：库存和核验份额为临时值，没有来源时不制造带网。
func bindFrozenFlyRoutes(ctx context.Context, draft GeometryDraft) (GeometryDraft, error) {
	next, err := advanceUnchangedGeometry(ctx, draft, geometryRangeComputed, geometryTransportBound)
	if err != nil {
		return GeometryDraft{}, err
	}
	assembly := *next.data.assembly.data
	evidence := *assembly.evidence
	view := builder{flowGraph: evidence.flowGraph, logistics: evidence.logistics, flyEndpoints: evidence.flyEndpoints, transportRoutes: evidence.transportRoutes}
	if err := view.bindFlyTransportRecords(assembly.policy.mode); err != nil {
		return GeometryDraft{}, err
	}
	if err := ctx.Err(); err != nil {
		return GeometryDraft{}, err
	}
	// 路径只引用已计量的原图对象。新增路线、行占位、独立精确份额及指针数组按分配容量保守计入。
	extra := int64(4096) + int64(cap(view.transportRoutes))*int64(unsafe.Sizeof((*transportRoute)(nil)))
	for _, r := range view.transportRoutes {
		extra += int64(unsafe.Sizeof(transportRoute{})+2*unsafe.Sizeof(transportRow{})) + 512
		extra += int64(cap(r.path)) * int64(unsafe.Sizeof((*placed)(nil)))
		if r.rate != nil {
			extra += int64(cap(r.rate.Num().Bits())+cap(r.rate.Denom().Bits())) * int64(unsafe.Sizeof(uint(0)))
		}
	}
	evidence.transportRoutes = view.transportRoutes
	assembly.evidence = &evidence
	next.data.bytes += extra
	assembly.bytes = next.data.bytes
	next.data.assembly.data = &assembly
	return next, nil
}

// hasRateMarkers 职责：检查是否需要向实体同步真实带接点标注；使用：空变换预检；边界：只检查标注存在性，不筛掉无效标注。
func hasRateMarkers(all []*placed) bool {
	for _, p := range all {
		if p == nil || p.productionRate != nil {
			return true
		}
	}
	return false
}

// withoutRateMarkers 职责：空接点仍发布独立的非 nil 标注列表；使用：物流存在、编号一致且没有待标注实体时；边界：不共享可写的摘要头。
func withoutRateMarkers(ctx context.Context, draft GeometryDraft) (GeometryDraft, error) {
	next, err := advanceUnchangedGeometry(ctx, draft, geometryPrioritiesCommitted, geometryRatesAnnotated)
	if err != nil {
		return GeometryDraft{}, err
	}
	assembly := *next.data.assembly.data
	evidence := *assembly.evidence
	logistics := *evidence.logistics
	logistics.RateAnnotations = []ProductionRateAnnotation{}
	evidence.logistics = &logistics
	assembly.evidence = &evidence
	next.data.bytes += int64(unsafe.Sizeof(assembly)+unsafe.Sizeof(evidence)+unsafe.Sizeof(logistics)) + 512
	assembly.bytes = next.data.bytes
	next.data.assembly.data = &assembly
	return next, nil
}
