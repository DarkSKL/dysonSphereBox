// 文件职责：把后端验证过的最佳候选交给立体预览。
// 使用：量化页面在 setup 中注册，按任务和组件生命周期释放。边界：不重放施工差量，不修改正式蓝图。

import {onBeforeUnmount, reactive, watch} from 'vue'
import {observeFactoryGenerationEvents} from '../../pages/services/dysonSphere/factory-progress'
import {BLUEPRINT_PREVIEW_BUILDING_LIMIT} from '../../pages/services/dysonSphere/blueprint-preview-host'
import type {BlueprintViewerBridgeApi} from '../../pages/services/dysonSphere/blueprint-editor-bridge'
import type {FactoryGenerationProgress} from '../../types/factory-progress'
import {BlueprintPreviewSnapshot} from '../../utils/blueprint-preview-snapshot'
import type {QuantWorkspace} from './useQuantWorkspace'

type BlueprintPreviewTarget = Pick<BlueprintViewerBridgeApi, 'showPreviewScene' | 'getPreviewing'>

export interface BlueprintPreviewFeedState {
  phase: 'idle' | 'wait-result' | 'buffering' | 'showing'
  /** 当前已验证场景的建筑数，超出自动预览规模时仍显示进展。 */
  buildings: number
  /** 当前任务实际交付和放弃的快照数。 */
  applied: number
  discarded: number
  /** 几何组装和同步提交耗时，不含后续 GPU 绘制。 */
  lastMs: number
  peakMs: number
}

export interface BlueprintPreviewFeed {
  state: BlueprintPreviewFeedState
  finishTask(): void
}

export const useBlueprintPreviewFeed = (
  w: QuantWorkspace,
  target: () => BlueprintPreviewTarget | null,
  visible: () => boolean,
): BlueprintPreviewFeed => {
  const state = reactive<BlueprintPreviewFeedState>({
    phase: 'idle', buildings: 0, applied: 0, discarded: 0, lastMs: 0, peakMs: 0,
  })
  let receiving: BlueprintPreviewSnapshot | undefined
  let panel: BlueprintPreviewTarget | null = null
  let shown: string | undefined

  /** 只清理由本任务临时展示的几何。正式编码和失败恢复由工作区负责。 */
  const withdraw = (): void => {
    if (shown && state.phase === 'showing' && panel?.getPreviewing()) {
      if (!panel.showPreviewScene(null)) throw new Error('候选撤销失败')
    }
    shown = undefined
    state.buildings = 0
    state.phase = 'buffering'
  }

  const finishTask = (): void => {
    panel = null
    shown = undefined
    receiving = undefined
    state.phase = 'idle'
    state.buildings = 0
  }

  const withdrawAndFinish = (): void => {
    try { withdraw() } catch { /* 渲染器可能已销毁，正式结果仍由工作区接管。 */ }
    finishTask()
  }

  const abandon = (): void => {
    state.discarded++
    withdrawAndFinish()
    state.phase = 'wait-result'
  }

  /** 单次替换会触发库的自动对焦。缺块、错区或悬空连线均只影响本次预览。 */
  const present = (event: FactoryGenerationProgress): void => {
    const snapshot = receiving
    receiving = undefined
    if ((event.buildingCount ?? 0) > BLUEPRINT_PREVIEW_BUILDING_LIMIT) {
      withdraw()
      shown = event.candidateId
      state.buildings = event.buildingCount ?? 0
      state.phase = 'wait-result'
      return
    }
    const start = performance.now()
    const scene = snapshot?.finish(event)
    if (!scene || !panel?.showPreviewScene(scene)) { abandon(); return }
    state.lastMs = performance.now() - start
    state.peakMs = Math.max(state.peakMs, state.lastMs)
    state.applied++
    shown = event.candidateId
    state.buildings = scene.buildings.length
    state.phase = 'showing'
  }

  const onEvent = (event: FactoryGenerationProgress): void => {
    if (event.stage === 'preview-stream-incomplete' || event.kind === 'search-failed') {
      if (panel) abandon()
      return
    }
    if (event.stage === 'preview-stream-end') { finishTask(); return }
    if (event.protocolVersion !== 4) return
    if (event.kind === 'search-start') {
      finishTask()
      const current = target()
      if (visible() && current?.getPreviewing()) {
        panel = current
        state.phase = 'buffering'
      }
      return
    }
    if (!panel) return
    if (!visible() || !panel.getPreviewing() || target() !== panel) { withdrawAndFinish(); return }
    try {
      if (event.kind === 'preview-snapshot') {
        // 同一事务的所有块与标记串行发布。最终编码通过另一入口交付，不重复渲染收尾快照。
        if ((event.chunkIndex ?? 0) === 0) receiving = new BlueprintPreviewSnapshot(event, BLUEPRINT_PREVIEW_BUILDING_LIMIT)
        if (receiving && !receiving.add(event)) receiving = undefined
      } else if (event.kind === 'candidate-best') {
        present(event)
      } else if (event.kind === 'candidate-best-cleared'
        || (event.kind === 'candidate-finish' && event.candidateStatus !== 'valid' && shown === event.candidateId)) {
        withdraw()
      } else if (event.kind === 'preview-complete') {
        if (shown && shown !== event.winnerCandidateId) withdraw()
        finishTask()
      }
    } catch { abandon() }
  }

  const stop = observeFactoryGenerationEvents(onEvent, () => true, () => w.generationTaskId)
  watch(() => w.generationTaskId, () => {
    finishTask()
    state.applied = state.discarded = state.lastMs = state.peakMs = 0
  }, {flush: 'sync'})
  watch([visible, () => w.generationFailed, () => w.generating], ([active, failed, running]) => {
    if (panel && (!active || failed)) withdrawAndFinish()
    else if (!running) finishTask()
  }, {flush: 'sync'})
  onBeforeUnmount(() => { stop(); finishTask() })
  return {state, finishTask}
}
