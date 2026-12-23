import {nextTick, onActivated, onBeforeUnmount, onMounted, ref, watch, type ComputedRef, type Ref} from 'vue'

// =============== 检查器竖向分段滚动导航与监听 ===============
// 说明：统一服务「发布资源」与「发布帖子」右侧单列检查器的竖向锚点分段器：
//       点击分段项时平滑滚动右侧容器至对应分区，并在滚动动画期间锁定高亮防抖动；
//       手动滚轮/拖动滚动时实时追踪当前可见分区并同步高亮对应竖向分段。
// 使用：由 StudioResourceInspector 与 ForumEditorInspector 传入滚动容器、锚点清单与目标解析函数。
// 边界：只操作指定滚动容器自身的 scrollTop，不触发外层画布或窗口滚动；遵循减弱动态偏好与页面动画开关。

export type InspectorAnchorStatus = 'pending' | 'error'

export interface InspectorAnchorCheckLike {
  readonly key: string
  readonly status: 'ok' | 'pending' | 'error'
  readonly detail?: string
}

export interface InspectorAnchorStatusPatch {
  readonly status?: InspectorAnchorStatus
  readonly statusDetail?: string
}

export interface InspectorAnchorItem {
  readonly key: string
  readonly label: string
  readonly tooltip: string
  readonly badge?: number | string
  /** 对应发布检查项未通过时的提醒级别：pending 表示待补充/未达标，error 表示校验报错/阻断。 */
  readonly status?: InspectorAnchorStatus
  /** 检查未通过时的具体说明，悬停对应分段标签时随提示文案一起展示。 */
  readonly statusDetail?: string
}

/** 根据发布检查清单与局部校验错误，为对应竖向锚点解析未通过状态与提示文案。 */
export function resolveInspectorAnchorCheck(
  checks: readonly InspectorAnchorCheckLike[],
  key: string,
  extraError = false,
  fallbackErrorDetail = '',
): InspectorAnchorStatusPatch {
  let pendingMatch: InspectorAnchorCheckLike | undefined
  for (const entry of checks) {
    if (entry.key !== key) continue
    if (entry.status === 'error') {
      return {status: 'error', statusDetail: entry.detail}
    }
    if (entry.status === 'pending' && !pendingMatch) {
      pendingMatch = entry
    }
  }
  if (extraError) {
    return {status: 'error', statusDetail: fallbackErrorDetail || pendingMatch?.detail}
  }
  if (pendingMatch) {
    return {status: 'pending', statusDetail: pendingMatch.detail}
  }
  return {}
}

export interface InspectorScrollOptions {
  /** 可选自定义聚焦元素（如定位子分区内的某个校验字段），未提供时按锚点 key 解析。 */
  readonly targetEl?: HTMLElement | null
  /** 是否在到达目标分区时触发轻微到焦脉冲反馈。 */
  readonly pulse?: boolean
}

export function useInspectorSectionNav(options: {
  readonly scrollContainer: Ref<HTMLElement | null>
  readonly anchors: ComputedRef<readonly InspectorAnchorItem[]>
  readonly resolveTarget: (key: string) => HTMLElement | null
}) {
  const activeKey = ref('')
  const pulsedKey = ref('')

  let lockedKey = ''
  let lockReleaseTimer: ReturnType<typeof setTimeout> | null = null
  let pulseTimer: ReturnType<typeof setTimeout> | null = null
  let scrollRafId: number | null = null
  let resizeObserver: ResizeObserver | null = null
  let boundContainer: HTMLElement | null = null

  function prefersReducedMotion(): boolean {
    if (typeof window === 'undefined') return true
    if (document.documentElement.classList.contains('ds-page-animations-off')) return true
    return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
  }

  function clearLock(): void {
    lockedKey = ''
    if (lockReleaseTimer) {
      clearTimeout(lockReleaseTimer)
      lockReleaseTimer = null
    }
  }

  function triggerPulse(key: string): void {
    if (pulseTimer) {
      clearTimeout(pulseTimer)
      pulseTimer = null
    }
    pulsedKey.value = ''
    void nextTick(() => {
      pulsedKey.value = key
      pulseTimer = setTimeout(() => {
        pulsedKey.value = ''
        pulseTimer = null
      }, 820)
    })
  }

  // 计算目标元素相对于滚动容器顶部的真实偏移，避免嵌套相对定位干扰。
  function measureOffsetTop(container: HTMLElement, target: HTMLElement): number {
    const containerRect = container.getBoundingClientRect()
    const targetRect = target.getBoundingClientRect()
    return Math.max(0, container.scrollTop + (targetRect.top - containerRect.top))
  }

  // =============== 滚动同步（Scroll-Spy） ===============
  function syncActiveAnchor(): void {
    const items = options.anchors.value
    if (!items.length) {
      activeKey.value = ''
      return
    }
    if (lockedKey && items.some((item) => item.key === lockedKey)) {
      activeKey.value = lockedKey
      return
    }
    const container = options.scrollContainer.value
    if (!container || container.clientHeight <= 0) {
      if (!activeKey.value || !items.some((item) => item.key === activeKey.value)) {
        activeKey.value = items[0].key
      }
      return
    }

    const scrollTop = container.scrollTop
    const maxScroll = Math.max(0, container.scrollHeight - container.clientHeight)

    if (scrollTop <= 4) {
      activeKey.value = items[0].key
      return
    }
    if (maxScroll > 4 && scrollTop >= maxScroll - 6) {
      activeKey.value = items[items.length - 1].key
      return
    }

    const threshold = scrollTop + Math.min(64, Math.max(28, container.clientHeight * 0.14))
    let matched = items[0].key
    for (const item of items) {
      const target = options.resolveTarget(item.key)
      if (!target) continue
      const top = measureOffsetTop(container, target)
      if (top <= threshold) {
        matched = item.key
      } else {
        break
      }
    }
    activeKey.value = matched
  }

  function scheduleSync(): void {
    if (scrollRafId !== null) return
    scrollRafId = requestAnimationFrame(() => {
      scrollRafId = null
      syncActiveAnchor()
    })
  }

  // 用户主动滚轮、触摸或拖拉滚动条时立即解除点击锁，恢复实时跟随。
  function handleManualInteraction(): void {
    if (lockedKey) {
      clearLock()
      scheduleSync()
    }
  }

  function handleScrollEnd(): void {
    if (lockedKey) {
      clearLock()
    }
  }

  // =============== 点击分段平滑滚动定位 ===============
  async function scrollToAnchor(key: string, scrollOptions: InspectorScrollOptions = {}): Promise<void> {
    const items = options.anchors.value
    if (items.some((item) => item.key === key)) {
      activeKey.value = key
    }
    await nextTick()

    const container = options.scrollContainer.value
    const target = scrollOptions.targetEl ?? options.resolveTarget(key)
    if (!container || !target) return

    clearLock()
    lockedKey = key
    const instant = prefersReducedMotion()
    const targetTop = measureOffsetTop(container, target)
    const maxScroll = Math.max(0, container.scrollHeight - container.clientHeight)
    const clampedTop = Math.min(targetTop, maxScroll)

    container.scrollTo({
      top: clampedTop,
      behavior: instant ? 'auto' : 'smooth',
    })

    if (scrollOptions.pulse !== false) {
      triggerPulse(key)
    }

    lockReleaseTimer = setTimeout(() => {
      lockedKey = ''
      lockReleaseTimer = null
    }, instant ? 60 : 520)
  }

  function unbindContainer(): void {
    if (boundContainer) {
      boundContainer.removeEventListener('scroll', scheduleSync)
      boundContainer.removeEventListener('scrollend', handleScrollEnd)
      boundContainer.removeEventListener('wheel', handleManualInteraction)
      boundContainer.removeEventListener('pointerdown', handleManualInteraction)
      boundContainer.removeEventListener('touchstart', handleManualInteraction)
      boundContainer = null
    }
    resizeObserver?.disconnect()
    resizeObserver = null
  }

  function bindContainer(el: HTMLElement | null): void {
    if (el === boundContainer) return
    unbindContainer()
    if (!el) return
    boundContainer = el
    el.addEventListener('scroll', scheduleSync, {passive: true})
    el.addEventListener('scrollend', handleScrollEnd, {passive: true})
    el.addEventListener('wheel', handleManualInteraction, {passive: true})
    el.addEventListener('pointerdown', handleManualInteraction, {passive: true})
    el.addEventListener('touchstart', handleManualInteraction, {passive: true})
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        scheduleSync()
      })
      resizeObserver.observe(el)
    }
    scheduleSync()
  }

  watch(options.scrollContainer, (el) => {
    bindContainer(el)
  }, {immediate: true})

  watch(
    () => options.anchors.value.map((item) => item.key).join('|'),
    () => {
      const items = options.anchors.value
      if (!items.length) {
        activeKey.value = ''
        return
      }
      if (!items.some((item) => item.key === activeKey.value)) {
        activeKey.value = items[0].key
      }
      void nextTick(syncActiveAnchor)
    },
    {immediate: true},
  )

  onMounted(() => {
    bindContainer(options.scrollContainer.value)
    void nextTick(syncActiveAnchor)
  })

  onActivated(() => {
    void nextTick(syncActiveAnchor)
  })

  onBeforeUnmount(() => {
    clearLock()
    if (pulseTimer) {
      clearTimeout(pulseTimer)
      pulseTimer = null
    }
    if (scrollRafId !== null) {
      cancelAnimationFrame(scrollRafId)
      scrollRafId = null
    }
    unbindContainer()
  })

  return {
    activeKey,
    pulsedKey,
    scrollToAnchor,
    syncActiveAnchor,
  }
}
