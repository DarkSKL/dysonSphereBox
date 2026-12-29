package build

// 文件职责：压缩已定型实体图在球面重定位、货物重绑和带速标注之间的复制次数。
// 使用：坐标替换只分配新记录，实体编辑先深拷贝一次再在未发布的副本上提交。边界：不改变装配身份、设备数量、工作流阶段顺序或预览归属。

import (
	"context"
	"unsafe"

	"DysonSphereBox/helper/blueprint"
)

// relocateFrozenRecords 职责：用原有的冻结装配计算新的球面、记录和分区。使用：非原生密铺布局。边界：只借用实体的尺寸、策略及原始区域，球面重定位不修改任何实体。
func relocateFrozenRecords(ctx context.Context, draft GeometryDraft) (GeometryDraft, error) {
	next, err := advanceUnchangedGeometry(ctx, draft, geometryPowerPruned, geometryRelocated)
	if err != nil {
		return GeometryDraft{}, err
	}
	data := next.data
	assembly := data.assembly.data
	view := builder{all: assembly.evidence.all, policy: assembly.policy, zones: assembly.zones, generationCtx: assembly.context.apply(ctx)}
	data.surface, data.records, err = view.relocateDenseSurface(view.generationCtx, assembly.request, data.surface, data.records)
	if err != nil {
		return GeometryDraft{}, err
	}
	if data.surface != nil && data.surface.relocation != nil {
		data.zones = view.relocatedProductionZones(data.records)
	} else {
		data.zones = view.finalProductionZones()
	}
	// 原记录的参数切片只读。新图额外持有区域、纬度计划和一份源坐标。
	data.bytes += int64(cap(data.zones))*int64(unsafe.Sizeof(Zone{})) + int64(cap(data.records))*int64(unsafe.Sizeof(blueprint.Building{})) + 4096
	if err := ctx.Err(); err != nil {
		return GeometryDraft{}, err
	}
	return next, nil
}

// editFrozenRecords 职责：为只更新既有记录的两个步骤提供隔离副本。使用：货物重绑改变锚点和偏移，速率标注替换参数和物流说明。
// 边界：显式列出允许写入的字段，不开放通用回调。深拷贝后的工作图在验证完成前从未对外发布，失败时整体废弃。
func editFrozenRecords(ctx context.Context, draft GeometryDraft, phase geometryPhase) (GeometryDraft, error) {
	from := geometryMonitorsAligned
	if phase == geometryRatesAnnotated {
		from = geometryPrioritiesCommitted
	} else if phase != geometryCargoBound {
		return GeometryDraft{}, ruleProofError("未知实体记录编辑阶段")
	}
	if err := draft.checkPhase(ctx, from); err != nil {
		return GeometryDraft{}, err
	}
	original := draft.data
	a := original.assembly.data
	// 该视图只交给已有的深拷贝路径。所有原始指针必须在同一张身份表中复制，包括预览、喷涂和路线。
	source := a.evidence.cloneSource()
	a.controls.apply(source)
	source.policy, source.models, source.warnings = a.policy, a.models, a.warnings
	source.coaterLinks, source.zones, source.zoneRanges = a.coaterLinks, a.zones, a.zoneRanges
	source.surfaceBlocks = a.surfaceBlocks
	source.denseStreetRoutes = a.denseStreetRoutes
	source.surfaceBusEncoding, source.connectedPowerEncoding = a.surfaceBusEncoding, a.connectedPowerEncoding
	source.connectedBestObjective = a.connectedBestObjective
	source.preview, source.previewEntities = a.preview, a.previewEntities
	work := geometryWork{builder: source, request: a.request, catalog: a.catalog, context: a.context, surface: original.surface, records: original.records, bindings: original.bindings, shared: original.shared, zones: original.zones, addedPoles: original.addedPoles, removedPoles: original.removedPoles}
	next, err := freezeGeometryWork(ctx, &work, phase)
	if err != nil {
		return GeometryDraft{}, err
	}
	data := next.data
	fresh := data.assembly.data
	entities := fresh.evidence
	private := builder{all: entities.all, logistics: entities.logistics, generationCtx: fresh.context.apply(ctx)}
	if phase == geometryCargoBound {
		err = private.rebindReferenceCargo(private.generationCtx, data.surface, data.records)
	} else {
		err = private.finalizeProductionRateAnnotations(data.records)
	}
	if err != nil {
		return GeometryDraft{}, err
	}
	if err := ctx.Err(); err != nil {
		return GeometryDraft{}, err
	}
	// 固定的实体关系与参数均已计入副本。另计新增标记、两份两元素参数、检查说明与切片扩容。
	data.bytes += 4096
	if private.logistics != nil {
		data.bytes += int64(cap(private.logistics.Checks)) * int64(unsafe.Sizeof(LogisticsCheck{}))
		if phase == geometryRatesAnnotated {
			data.bytes += int64(cap(private.logistics.RateAnnotations)) * (int64(unsafe.Sizeof(ProductionRateAnnotation{})) + 128)
		}
	}
	fresh.bytes = data.bytes
	return next, nil
}
