// 文件职责：把一份通过终检的 v4 候选转换为立体视图所需的几何数据。
// 使用：按序接收快照分块，见到同版本的最佳标记才交付。边界：保留一份场景，不携带生产参数，不编码或写回正式蓝图。

import type {FactoryGenerationProgress, FactoryPreviewArea, FactoryPreviewBuilding} from '../types/factory-progress'
import type {BlueprintBuilding, BlueprintData} from '../packages/dsp-blueprint-editor/dsp-blueprint-editor.esm.js'

/** 只读展示所需的区域和实体。编码、标题和最终统计由正式生成结果独立提供。 */
export type BlueprintPreviewScene = Pick<BlueprintData, 'primaryAreaIdx' | 'areas' | 'buildings'>

/** 同一快照的所有块必须共用一套区域坐标。首区零值在 Go 的 JSON 中可省略。 */
const sameFrame = (a: FactoryGenerationProgress, b: FactoryGenerationProgress): boolean => {
  const other = b.areas
  return a.coordinateSystem === 'blueprint-area-local-v1' && b.coordinateSystem === a.coordinateSystem
    && (a.primaryAreaIndex ?? 0) === (b.primaryAreaIndex ?? 0)
    && !!a.areas?.length && a.areas.length === other?.length
    && a.areas.every((area, i) => sameArea(area, other[i]))
}

const sameArea = (a: FactoryPreviewArea, b: FactoryPreviewArea): boolean =>
  a.index === b.index && a.parentIndex === b.parentIndex && a.tropicAnchor === b.tropicAnchor
  && a.areaSegments === b.areaSegments && a.anchorLocalOffset.x === b.anchorLocalOffset.x
  && a.anchorLocalOffset.y === b.anchorLocalOffset.y && a.size.x === b.size.x && a.size.y === b.size.y

/** 只投影已验证的位姿及连线。库需要的非渲染字段沿用空值，不尝试重建分拣器或储物箱配置。 */
const renderBuilding = (b: FactoryPreviewBuilding, input: number, output: number): BlueprintBuilding => ({
  index: b.index, areaIndex: b.areaIndex, itemId: b.itemId, modelIndex: b.modelIndex,
  localOffset: [{...b.localOffset}, {...b.localOffset2}], yaw: [b.yaw, b.yaw2], tilt: b.tilt,
  inputObjIdx: input, outputObjIdx: output, inputFromSlot: b.inputFromSlot, outputToSlot: b.outputToSlot,
  inputToSlot: 0, outputFromSlot: 0, inputOffset: 0, outputOffset: 0, recipeId: b.recipeId ?? 0,
  filterId: 0, parameters: null,
})

/** 职责：以候选和版本标识一次事务。使用：事件入口已经校验字段类型并按序补发。边界：丢弃任意坏块所在的整份快照。 */
export class BlueprintPreviewSnapshot {
  private readonly ids = new Map<string, number>()
  private readonly objects = new Map<number, FactoryPreviewBuilding>()
  private readonly areaIds: Set<number>
  private received = 0

  constructor(private readonly first: FactoryGenerationProgress, private readonly limit: number) {
    this.areaIds = new Set(first.areas?.map(area => area.index))
  }

  private matches(event: FactoryGenerationProgress): boolean {
    return !!event.candidateId && event.candidateId === this.first.candidateId
      && event.snapshotRevision === this.first.snapshotRevision && event.chunkCount === this.first.chunkCount
      && sameFrame(this.first, event)
  }

  /** 检查连续分块及内存上限。任何缺块、重复实体或错区都不能替换当前画面。 */
  add(event: FactoryGenerationProgress): boolean {
    const count = event.chunkCount ?? 0
    const operations = event.operations
    if (event.kind !== 'preview-snapshot' || !this.matches(event) || !operations?.length || count < 1
      || count > this.limit || (event.chunkIndex ?? 0) !== this.received || this.received >= count
      || this.objects.size + operations.length > this.limit || this.areaIds.size !== event.areas?.length) return false
    for (const op of operations) {
      if (op.type !== 'add' || op.building.isTemporary || !op.objectId || this.ids.has(op.objectId)
        || this.objects.has(op.building.index) || !this.areaIds.has(op.building.areaIndex)) return false
      this.ids.set(op.objectId, op.building.index)
      this.objects.set(op.building.index, op.building)
    }
    this.received++
    return true
  }

  /** 按正式下标生成独立视图，可跨块引用。缺少主区、实体或上下游时整笔不显示。 */
  finish(marker: FactoryGenerationProgress): BlueprintPreviewScene | undefined {
    const primaryAreaIdx = marker.primaryAreaIndex ?? 0
    if (marker.kind !== 'candidate-best' || !this.matches(marker) || marker.chunkCount !== this.received
      || marker.buildingCount !== this.objects.size || !this.objects.size || !marker.areas
      || !this.areaIds.has(primaryAreaIdx)) return
    const buildings: BlueprintBuilding[] = []
    for (let i = 0; i < this.objects.size; i++) {
      const b = this.objects.get(i)
      if (!b) return
      const input = b.inputObjectId ? this.ids.get(b.inputObjectId) : -1
      const output = b.outputObjectId ? this.ids.get(b.outputObjectId) : -1
      if (input === undefined || output === undefined) return
      buildings.push(renderBuilding(b, input, output))
    }
    const areas = marker.areas.map(a => ({...a, size: {...a.size}, anchorLocalOffset: {...a.anchorLocalOffset}}))
    return {primaryAreaIdx, areas, buildings}
  }
}
