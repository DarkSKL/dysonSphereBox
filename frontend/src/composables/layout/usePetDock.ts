import {
  computed, inject, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted,
  provide, shallowRef, watch, type CSSProperties, type InjectionKey, type Ref, type ShallowRef,
} from 'vue'
import {useRoute} from 'vue-router'
import {petOverlayVisible} from '../../services/pet-overlay'

// =============== 宠物停靠与连续位移动态 ===============
// 说明：全应用仅维护一个宠物实例。路由切换或同页切换高亮轮次时，只做一次直接 Teleport 到目标停靠点，
//       再以纯 GPU FLIP 完成连续移动，既彻底避免 scale(0) 消失瞬移，也避免经由 body 二次迁移导致画布短暂失焦空白。
// 边界：离开停靠页时延迟一帧清空，若目标页（如主控 ↔ 对话）立即接管则直接跨页直飞，不折返快捷栏。
interface PetDockContext {
  dock: ShallowRef<HTMLElement | null>
  transitioning: ShallowRef<boolean>
  appearance: {power: number; lift: number}
  setDock: (el: HTMLElement | null) => void
  captureBeforeLeave: () => void
  consumeSnapshot: () => DOMRect | null
  registerHostElement: (el: Ref<HTMLElement | undefined>) => void
}

const dockKey: InjectionKey<PetDockContext> = Symbol('petDock')

export function providePetDock(): void {
  const dock = shallowRef<HTMLElement | null>(null)
  const transitioning = shallowRef(false)
  const appearance = {power: .4, lift: 0}
  let hostEl: Ref<HTMLElement | undefined> | null = null
  let pendingSnapshot: DOMRect | null = null
  let clearTimer = 0

  function cancelPendingClear(): void {
    if (clearTimer) {
      window.clearTimeout(clearTimer)
      clearTimer = 0
    }
  }

  function captureBeforeLeave(): void {
    const rect = hostEl?.value?.getBoundingClientRect()
    if (rect && rect.width > 0 && rect.height > 0) {
      pendingSnapshot = rect
    }
  }

  function setDock(el: HTMLElement | null): void {
    cancelPendingClear()
    if (el) {
      if (dock.value !== el) {
        if (!pendingSnapshot) captureBeforeLeave()
        dock.value = el
      }
      return
    }
    // 失活清空延迟 24ms：主控 ↔ 对话在同帧微任务内接管并取消清空；切往其他页面则稳定落回快捷栏并触发缩弹。
    captureBeforeLeave()
    clearTimer = window.setTimeout(() => {
      clearTimer = 0
      dock.value = null
    }, 24)
  }

  function consumeSnapshot(): DOMRect | null {
    const snap = pendingSnapshot
    pendingSnapshot = null
    return snap
  }

  function registerHostElement(el: Ref<HTMLElement | undefined>): void {
    hostEl = el
  }

  const route = useRoute()
  watch(() => route.path, () => {
    setDock(null)
  }, {flush: 'sync'})

  onBeforeUnmount(cancelPendingClear)

  provide(dockKey, {
    dock,
    transitioning,
    appearance,
    setDock,
    captureBeforeLeave,
    consumeSnapshot,
    registerHostElement,
  })
}

/** 页面或对话高亮轮次提供停靠点，画布、表情和动作时钟始终由快捷栏唯一宿主维护。 */
export function usePagePetDock() {
  const ctx = inject(dockKey)!
  const target = shallowRef<HTMLElement | null>(null)
  let active = false

  function sync(): void {
    if (!active) return
    if (target.value) ctx.setDock(target.value)
  }

  watch(target, (next, prev) => {
    if (!active) return
    if (next) {
      ctx.setDock(next)
    } else if (prev && ctx.dock.value === prev) {
      ctx.setDock(null)
    }
  }, {flush: 'sync'})

  const attach = () => {
    active = true
    sync()
  }
  const detach = () => {
    active = false
    if (target.value && ctx.dock.value === target.value) {
      ctx.setDock(null)
    }
  }

  onMounted(attach)
  onActivated(attach)
  onDeactivated(detach)
  onBeforeUnmount(detach)

  // 外窗占用宠物时，主控页暂停依赖中心球的光效与唤醒提示。
  const settled = computed(() => !!target.value && ctx.dock.value === target.value
    && !ctx.transitioning.value && !petOverlayVisible.value)

  return {petDock: target, settled, appearance: ctx.appearance}
}

/** 查找最近的可滚动祖先容器，用于区分“同会话内移球”与“跨页飞行”。 */
function findScrollParent(el: HTMLElement | null): HTMLElement | null {
  let node = el?.parentElement ?? null
  while (node && node !== document.body) {
    const style = getComputedStyle(node)
    if (/(auto|scroll)/.test(style.overflowY)) return node
    node = node.parentElement
  }
  return null
}

// =============== 唯一球体双模动效（跨页/同对话直移 + 快捷栏原地缩弹） ===============
// 说明：
// 1. 主控 ↔ 对话、同对话切换高亮轮次（两端均在页面停靠位）：单次 Teleport + 纯 2 关键帧 GPU FLIP 平滑直移，零抖动。
// 2. 快捷栏左下角 ↔ 主控/对话页面停靠位：先在原位微膨后缩小收起，再在目标位放大弹跳落定；
//    收起到 scale(0.04) + opacity: 0 而非 scale(0)，兼顾完全隐身观感与 IntersectionObserver 不断流，杜绝画布空白。
export function usePetTransition(button: Ref<HTMLElement | undefined>, motion: Ref<boolean>) {
  const ctx = inject(dockKey)!
  const {dock, transitioning, appearance} = ctx
  ctx.registerHostElement(button)

  const outgoing = shallowRef<CSSProperties>()
  // 快捷栏常驻，Rail → Stage 阶段保持在原槽位缩起；Stage → Rail 阶段因原页面正在退场，暂驻 body 固定坐标缩起。
  const destination = computed<HTMLElement | null>(() => (
    outgoing.value ? (dock.value ? null : document.body) : dock.value
  ))
  let animation: Animation | undefined
  let activeFlight: {fromRect: DOMRect; targetRect: DOMRect; startTime: number; duration: number} | null = null
  let lastDockEl: HTMLElement | null = null
  let flightToken = 0
  let mountTime = performance.now()

  function finish(): void {
    flightToken++
    if (animation) {
      animation.onfinish = null
      animation.cancel()
      animation = undefined
    }
    activeFlight = null
    outgoing.value = undefined
    transitioning.value = false
  }

  /** 原地微膨缩小 → 切换停靠位 → 目标位放大弹跳（用于快捷栏左下角 ↔ 主控/对话页面切换）。 */
  async function playShrinkBounce(
    element: HTMLElement,
    target: HTMLElement | null,
    fromRect: DOMRect,
    token: number,
  ): Promise<void> {
    transitioning.value = true
    outgoing.value = target
      ? {}
      : {
          position: 'fixed',
          zIndex: 31,
          left: `${fromRect.left}px`,
          top: `${fromRect.top}px`,
          width: `${fromRect.width}px`,
          height: `${fromRect.height}px`,
        }
    // 同步 watch 处于 Vue 3.5 startBatch 期间，连续两次 nextTick 确保 rail-pet 已完成 Teleport 与 fixed 定位后再起播。
    await nextTick()
    await nextTick()
    if (token !== flightToken || !element.isConnected) return

    const shrink = element.animate([
      {transform: 'scale(1)', opacity: 1, easing: 'ease-out'},
      {transform: `scale(${target ? 1.22 : 1.08})`, opacity: 1, offset: 0.4, easing: 'ease-in'},
      {transform: 'scale(0.04)', opacity: 0},
    ], {duration: 230, fill: 'both'})
    animation = shrink

    const runPop = async () => {
      if (token !== flightToken) return
      outgoing.value = undefined
      await nextTick()
      await nextTick()
      if (token !== flightToken || !element.isConnected) return
      shrink.cancel()

      const pop = element.animate([
        {transform: 'scale(0.04)', opacity: 0, easing: 'cubic-bezier(0.28, 0.18, 0.24, 1)'},
        {transform: `scale(${target ? 1.1 : 1.14})`, opacity: 1, offset: 0.55, easing: 'ease-in-out'},
        {transform: 'scale(0.97)', opacity: 1, offset: 0.8, easing: 'ease-out'},
        {transform: 'scale(1)', opacity: 1},
      ], {duration: 360, fill: 'both'})
      animation = pop

      const done = () => {
        if (token !== flightToken) return
        pop.cancel()
        animation = undefined
        transitioning.value = false
      }
      pop.onfinish = done
      pop.oncancel = done
    }
    shrink.onfinish = () => { void runPop() }
    shrink.oncancel = () => {
      if (token !== flightToken) return
      outgoing.value = undefined
      animation = undefined
      transitioning.value = false
    }
  }

  watch(dock, async (target, previous) => {
    const element = button.value
    const liveRect = element?.getBoundingClientRect()
    const snapshot = ctx.consumeSnapshot()
    // 离开停靠页回快捷栏时优先使用离开前同步采集的坐标，确保原地固定缩起零偏移。
    const fromRect = !target
      ? (snapshot ?? (liveRect && liveRect.width > 0 && liveRect.height > 0 ? liveRect : null))
      : ((liveRect && liveRect.width > 0 && liveRect.height > 0) ? liveRect : snapshot)
    const prevEl = previous ?? lastDockEl
    lastDockEl = target

    const wasAnimating = !!animation
    const prevFlight = activeFlight
    if (animation) {
      animation.onfinish = null
      animation.cancel()
      animation = undefined
    }
    activeFlight = null
    outgoing.value = undefined
    const token = ++flightToken

    if (!element || !motion.value || document.hidden || !fromRect || !fromRect.width || !fromRect.height) {
      transitioning.value = false
      return
    }

    // 快捷栏 ↔ 主控/对话页面停靠位：使用“原地缩小 → 目标位放大弹跳”切换。
    if (!previous || !target) {
      // 应用冷启动直接落在主控页时无需回放快捷栏缩起，直接清晰就位。
      if (!previous && target && performance.now() - mountTime < 140) {
        transitioning.value = false
        return
      }
      // 快速连续切页打断旧缩弹时直接落位，避免反复横跳。
      if (wasAnimating && !prevFlight) {
        transitioning.value = false
        return
      }
      await playShrinkBounce(element, target, fromRect, token)
      return
    }

    const sameScrollFlow = !!(target && prevEl && findScrollParent(target) && findScrollParent(target) === findScrollParent(prevEl))

    transitioning.value = true
    // 连续两次 nextTick 确保 Vue 3.5 批处理下的 Teleport 与同帧滚底全部落盘后再测落点，仍在首次绘制之前。
    await nextTick()
    await nextTick()
    if (token !== flightToken || !element.isConnected) return

    const toRect = element.getBoundingClientRect()
    if (!toRect.width || !toRect.height) {
      transitioning.value = false
      return
    }

    // 飞行途中若仅是同槽位节点接棒（如首轮乐观占位切至真实首轮），沿原起点与原进度无缝续播，杜绝二次加速抖动。
    if (wasAnimating && prevFlight && target) {
      const targetShift = Math.hypot(
        (toRect.left + toRect.width / 2) - (prevFlight.targetRect.left + prevFlight.targetRect.width / 2),
        (toRect.top + toRect.height / 2) - (prevFlight.targetRect.top + prevFlight.targetRect.height / 2),
      )
      const scaleShift = Math.abs(toRect.width - prevFlight.targetRect.width)
      const elapsed = performance.now() - prevFlight.startTime
      if (targetShift < 16 && scaleShift < 4 && elapsed > 0 && elapsed < prevFlight.duration - 16) {
        const contDx = (prevFlight.fromRect.left + prevFlight.fromRect.width / 2) - (toRect.left + toRect.width / 2)
        const contDy = (prevFlight.fromRect.top + prevFlight.fromRect.height / 2) - (toRect.top + toRect.height / 2)
        const contScale = prevFlight.fromRect.width / toRect.width
        activeFlight = {...prevFlight, targetRect: toRect}
        animation = element.animate([
          {transform: `translate3d(${contDx}px, ${contDy}px, 0) scale(${contScale})`},
          {transform: 'translate3d(0, 0, 0) scale(1)'},
        ], {
          duration: prevFlight.duration,
          easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
        })
        animation.currentTime = elapsed
        animation.onfinish = () => {
          if (token !== flightToken) return
          animation = undefined
          activeFlight = null
          transitioning.value = false
        }
        return
      }
    }

    const dx = (fromRect.left + fromRect.width / 2) - (toRect.left + toRect.width / 2)
    const dyRaw = (fromRect.top + fromRect.height / 2) - (toRect.top + toRect.height / 2)
    const scale = fromRect.width / toRect.width

    if (Math.hypot(dx, dyRaw) < 2 && Math.abs(scale - 1) < 0.03) {
      transitioning.value = false
      return
    }

    if (sameScrollFlow) {
      // 同对话滚动流内切换高亮轮次：静止起飞限制超远跳距沿左轨干脆到位；飞行中续飞保留真实偏移。
      const dy = wasAnimating ? dyRaw : Math.max(-260, Math.min(260, dyRaw))
      const duration = wasAnimating ? 200 : 240
      activeFlight = {fromRect, targetRect: toRect, startTime: performance.now(), duration}
      animation = element.animate([
        {transform: `translate3d(${dx}px, ${dy}px, 0) scale(${scale})`},
        {transform: 'translate3d(0, 0, 0) scale(1)'},
      ], {
        duration,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
      })
    } else {
      // 主控 ↔ 对话跨页直移：采用纯 2 关键帧单段平滑斜飞，避免多关键帧分段缓动引发中段刹停与二次加速抖动。
      const duration = 420
      activeFlight = {fromRect, targetRect: toRect, startTime: performance.now(), duration}
      animation = element.animate([
        {transform: `translate3d(${dx}px, ${dyRaw}px, 0) scale(${scale})`},
        {transform: 'translate3d(0, 0, 0) scale(1)'},
      ], {
        duration,
        easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
      })
    }

    animation.onfinish = () => {
      if (token !== flightToken) return
      animation = undefined
      activeFlight = null
      transitioning.value = false
    }
  }, {flush: 'sync'})

  // 外窗接管或关闭动画时同步结束位移。
  watch(motion, enabled => { if (!enabled) finish() }, {flush: 'sync'})
  onMounted(() => {
    mountTime = performance.now()
    window.addEventListener('resize', finish)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('resize', finish)
    finish()
  })

  function syncAppearance(power: number, lift: number): void {
    appearance.power = power
    appearance.lift = lift
  }

  return {destination, outgoing, flying: transitioning, syncAppearance}
}
