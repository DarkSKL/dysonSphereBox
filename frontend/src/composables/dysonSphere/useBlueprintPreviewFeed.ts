import { onBeforeUnmount, reactive, watch } from 'vue'
import type { AlgoVizProgress } from '../../packages/algorithm-viz/src'
import { observeFactoryGenerationEvents } from '../../pages/services/dysonSphere/factory-progress'
import type { FactoryGenerationProgress, FactoryPreviewOperation } from '../../types/factory-progress'
import type { QuantWorkspace } from './useQuantWorkspace'
import { useAlgorithmActivity } from './useAlgorithmActivity'
import { resetTabIntent, showAlgorithmTab, showPreviewTab, tab as previewTab, userSwitched } from './useBlueprintPreviewTabs'

// =============== 蓝图候选缓存分发层 ===============
// 职责：在预算内缓存生成期间的候选差量；在 preview-complete 时根据 winnerCandidateId 取出对应数据，
//       重写对象身份后全量下发（Replay）给 viewer，发送完成后清理缓存。
// 使用：量化与蓝图页面在 setup 中调用，退订随组件卸载；返回的状态供调试侧栏观测。
// 边界：v3 不参与；不消费 preview-snapshot 分块；最终画面仍由 commitPreview 提交，但推迟到本层重放动画结束后执行。
//       算法页可见时，重放要等平面预览器的播放队列收敛后再开始，切换回蓝图预览也由这一时刻驱动。

export interface BlueprintPreviewTarget {
  applyPreviewDelta(event: FactoryGenerationProgress): boolean
  /** 内部 viewer 实例是否就绪；未就绪时增量预览调用全部静默失败 */
  isReady(): boolean
  /** 库当前是否处于增量预览态 */
  getPreviewing?(): boolean
  /** 本轮首条差量入池：预告要重放，让预览层先挂起到达的完整蓝图，避免整份蓝图在切换标签前就落进场景。 */
  beginPreviewReplay?(): void
  /** 立刻删完分批清场剩余的建筑：切换回蓝图预览 / 开始重放之前调用，保证动画落在空场景上。 */
  finishPreviewClear?(): void
  /** 量差动画收尾（播放完毕或被中断）；预览层在此刻才加载动画期间缓存的完整蓝图。 */
  finishPreviewReplay?(): void
  getPreviewStats?(): unknown
}

export type FeedPhase = 'idle' | 'wait-result' | 'buffering' | 'replaying'

export interface BlueprintPreviewStats {
  events?: number
  operations?: number
  droppedEvents?: number
  unknownRemoves?: number
  unknownReplaces?: number
  alive?: number
  peakAlive?: number
  filteredByThrash?: number
  lastIngestMs?: number
  maxIngestMs?: number
  coordinateSystem?: string | null
}

export interface BlueprintPreviewFeedState {
  phase: FeedPhase
  /** 应用计数（重放阶段会批量增加） */
  applied: number
  /** 放弃计数 */
  discarded: number
  stats: BlueprintPreviewStats | null
}

export interface BlueprintPreviewFeed {
  state: BlueprintPreviewFeedState
  refreshStats(): void
}

// =============== 算法舞台收敛判定 ===============
// 说明：渲染包只提供逐栋建筑通知（algorithm:building:before/after），没有"整轮播完"事件；
//       因此以舞台进度收敛作为判据——播放队列、过渡动画、候选下坠全部归零且只剩至多一个候选。
// 边界：进度回调本身按 100ms 节流，判定需要等真实的空闲快照；用户暂停播放或舞台卡住时按超时放行。
const SCENE_IDLE_TIMEOUT = 20000
const SCENE_IDLE_GRACE = 500

const sceneBusy = (progress: AlgoVizProgress): boolean =>
  progress.pending > 0 || progress.animating > 0 || progress.falling > 0 || progress.candidates > 1

/** 重写操作的 objectId 并同步内部引用 */
const rewriteOperation = (prefix: string, operation: FactoryPreviewOperation): FactoryPreviewOperation => {
  const objectId = prefix + operation.objectId
  if (operation.type === 'remove') return { type: 'remove', objectId }
  const building = operation.building
  const reference = (value: string | undefined): string | undefined => (value ? prefix + value : value)
  return {
    type: operation.type,
    objectId,
    building: { ...building, inputObjectId: reference(building.inputObjectId), outputObjectId: reference(building.outputObjectId) }
  }
}

/** 剥离候选维度，保留单场景 viewer 需要的差量字段 */
const singleSceneDelta = (candidateId: string, event: FactoryGenerationProgress): FactoryGenerationProgress => {
  const prefix = `${candidateId}:`
  return {
    kind: 'preview-delta',
    sequence: event.sequence,
    stage: event.stage,
    message: event.message,
    current: event.current,
    total: event.total,
    coordinateSystem: event.coordinateSystem,
    areas: event.areas,
    primaryAreaIndex: event.primaryAreaIndex,
    operations: (event.operations ?? []).map(operation => rewriteOperation(prefix, operation)),
  }
}

export const useBlueprintPreviewFeed = (
  w: QuantWorkspace,
  target: () => BlueprintPreviewTarget | null,
  visible: () => boolean = () => true,
): BlueprintPreviewFeed => {
  const state = reactive<BlueprintPreviewFeedState>({
    phase: 'idle',
    applied: 0,
    discarded: 0,
    stats: null
  })

  // 缓存只用于获选方案的动画。超过预算时释放本轮缓存，仍由正式蓝图完成渲染。
  const cachePool = new Map<string, FactoryGenerationProgress[]>()
  const operationBudget = 50000
  let bufferedOperations = 0
  let phase: FeedPhase = 'idle'
  // 用于打断异步重放的令牌。每次 reset、停止重放或重新开始重放时自增。
  let replayGeneration = 0
  let timer: number | undefined
  // 本轮是否已合上预览层的提交闸门；每轮只合一次，reset 时复位。
  let replayArmed = false
  // 每轮生成只自动切一次算法可视化；用户手动切过标签后，本轮不再由数据层改写。
  let autoSwitched = false
  // 算法舞台的最新进度由渲染包回调写入共享记录，这里只读取，不参与渲染
  const activity = useAlgorithmActivity()

  const viewer = (): BlueprintPreviewTarget | null => {
    const value = target()
    return value && value.isReady() ? value : null
  }

  const refreshStats = (): void => {
    try {
      state.stats = (target()?.getPreviewStats?.() ?? null) as BlueprintPreviewStats | null
    } catch { /* 预览层已释放 */ }
  }

  const syncPhase = (next: FeedPhase): void => {
    phase = next
    state.phase = next
  }

  const clearBuffer = (): void => {
    cachePool.clear()
    bufferedOperations = 0
  }

  /** 停止当前重放：打断异步循环、放行预览层的待提交蓝图并清空缓存 */
  const stopReplay = (): void => {
    replayGeneration++
    window.clearTimeout(timer)
    timer = undefined
    const armed = replayArmed || phase === 'replaying'
    replayArmed = false
    // 动画被打断时也让预览层收尾（提交已缓存的完整蓝图），避免悬挂的待提交状态吞掉后续 code 变化
    if (armed) viewer()?.finishPreviewReplay?.()
    clearBuffer()
    syncPhase('idle')
  }

  /** 新一轮生成：停止上一轮并清除本轮自动切换意图 */
  const resetRound = (): void => {
    stopReplay()
    autoSwitched = false
    resetTabIntent()
    state.applied = 0
    state.stats = null
  }

  // =============== 算法播放收敛 ===============
  // 说明：等待算法舞台把队列、过渡动画与候选下坠播完；舞台空闲由进度快照判定，不靠逐栋通知计数。
  // 边界：只等待首个"空闲且发生在开始时点之后"的快照；初始就空闲时给正式结果入队留出宽限期。
  const waitAlgorithmPlayback = (): Promise<void> => new Promise(resolve => {
    let busySeen = Boolean(activity.latest.value && sceneBusy(activity.latest.value))
    let grace = 0
    let timeout = 0
    let unwatch: (() => void) | null = null
    const finish = (): void => {
      window.clearTimeout(grace)
      window.clearTimeout(timeout)
      unwatch?.()
      resolve()
    }
    unwatch = watch(activity.latest, progress => {
      if (!progress) return
      if (sceneBusy(progress)) {
        busySeen = true
        window.clearTimeout(grace)
        return
      }
      // 只采信"先忙后闲"的收敛，避免拿到上一轮遗留的空闲快照就提前放行
      if (busySeen) finish()
    })
    timeout = window.setTimeout(finish, SCENE_IDLE_TIMEOUT)
    if (!busySeen) grace = window.setTimeout(finish, SCENE_IDLE_GRACE)
  })

  /** 核心：将选中的候选数据全量下发给 Viewer（每个差量按总时长自适应节流） */
  const flushToViewer = async (candidateId: string): Promise<void> => {
    // 兜底：不论本轮有没有经过算法页，重放开始前正式场景都必须是空的（清场可能是分批进行中的）
    viewer()?.finishPreviewClear?.()
    const panel = viewer()
    const events = cachePool.get(candidateId)

    if (!panel || !events || events.length === 0) {
      resetRound()
      return
    }

    const currentGen = ++replayGeneration
    replayArmed = false
    syncPhase('replaying')
    const step = Math.min(100, 3000 / events.length)

    // 1. 按顺序重写并应用全量事件
    for (let i = 0; i < events.length; i++) {
      // 在每次循环前检查令牌，如果被 reset 或被新任务覆盖则直接退出
      if (currentGen !== replayGeneration) return

      // 检查 viewer 是否依然就绪（防止中途切走页面或销毁）
      const currentPanel = viewer()
      if (!currentPanel) break
      if (currentPanel.getPreviewing?.() === false) break

      try {
        if (currentPanel.applyPreviewDelta(singleSceneDelta(candidateId, events[i]))) {
          state.applied++
        } else {
          state.discarded++
          stopReplay()
          return
        }
      } catch {
        state.discarded++
        stopReplay()
        return
      }

      // 如果这不是最后一个事件，等待节流时间再执行下一个
      if (i < events.length - 1) {
        await new Promise(resolve => window.setTimeout(resolve, step))
      }
    }

    // 2. 重放完成后，确认没有被外部打断，再通知预览层收尾并清理
    if (currentGen === replayGeneration) {
      // 量差动画已播完：此刻才让预览层加载动画期间缓存的完整蓝图，避免整份蓝图提前覆盖动画画面
      viewer()?.finishPreviewReplay?.()
      refreshStats()
      clearBuffer()
      syncPhase('idle')
    }
  }

  /** 收尾：算法页播完后切回蓝图预览，再逐条重放获选候选；算法页不可见时直接重放 */
  const switchBackThenReplay = async (candidateId: string): Promise<void> => {
    const currentGen = replayGeneration
    if (previewTab.value === 'algorithm') {
      await waitAlgorithmPlayback()
      if (currentGen !== replayGeneration) return
      // 响应已到、准备切页：先把分批清场剩余的建筑一次删完，再切回蓝图预览，动画才落在空场景上
      viewer()?.finishPreviewClear?.()
      if (previewTab.value === 'algorithm' && !userSwitched.value) showPreviewTab()
    }
    if (currentGen !== replayGeneration) return
    await flushToViewer(candidateId)
  }

  const onEvent = (event: FactoryGenerationProgress): void => {
    if (event.stage === 'preview-stream-incomplete' || event.kind === 'search-failed') {
      state.discarded++
      resetRound()
      return
    }
    if (event.stage === 'preview-stream-end') {
      if (phase === 'buffering') stopReplay()
      return
    }
    if (event.protocolVersion !== 4) return

    // 1. 任务开始，重置状态并进入缓冲
    if (event.kind === 'search-start') {
      resetRound()
      if (visible() && viewer()?.getPreviewing?.()) syncPhase('buffering')
      return
    }

    if (phase !== 'buffering') return
    if (!viewer()) { stopReplay(); return }

    const id = event.candidateId
    if (event.kind === 'candidate-finish' && id && event.candidateStatus !== 'valid') {
      // 失效候选的差量立即释放，避免占用预算
      const events = cachePool.get(id)
      if (events) {
        for (const item of events) bufferedOperations -= item.operations?.length ?? 0
        cachePool.delete(id)
      }
      return
    }

    // 2. 持续写入缓存
    if (event.kind === 'preview-delta' && id && event.operations?.length) {
      // 本轮已有差量、确定要重放：立刻合上预览层的提交闸门。
      // 重放要等算法舞台播完、切回蓝图预览后才真正开始，这段空档里 generate() 的完整蓝图随时会到；
      // 闸门晚合上就会让整份蓝图先落进场景，重放的 add 全变成重复新增，动画等于没播。
      if (!replayArmed) {
        replayArmed = true
        viewer()?.beginPreviewReplay?.()
      }

      // 收到候选数据：命令切到算法可视化，方便跟随生成过程；用户手动切过标签则不再夺回。
      if (!autoSwitched && !userSwitched.value) {
        autoSwitched = true
        showAlgorithmTab()
      }

      bufferedOperations += event.operations.length
      if (bufferedOperations > operationBudget) {
        stopReplay()
        state.discarded++
        syncPhase('wait-result')
        return
      }

      let events = cachePool.get(id)
      if (!events) {
        events = []
        cachePool.set(id, events)
      }
      events.push(event)
      return
    }

    // 3. 完成：算法页播完后切回蓝图预览，再按 winnerCandidateId 触发重放
    if (event.kind === 'preview-complete') {
      const winnerId = event.winnerCandidateId ?? ''
      if (winnerId) {
        // 异步执行，不阻塞事件循环
        void switchBackThenReplay(winnerId)
      } else {
        resetRound()
      }
    }
  }

  const stop = observeFactoryGenerationEvents(onEvent, () => true, () => w.generationTaskId)

  watch(() => w.generationTaskId, () => {
    stopReplay()
    state.applied = state.discarded = 0
    state.stats = null
  }, { flush: 'sync' })
  watch(visible, shown => { if (!shown) stopReplay() })
  onBeforeUnmount(() => { stop(); stopReplay() })

  return { state, refreshStats }
}
