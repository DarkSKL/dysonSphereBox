import {nextTick, onDeactivated, reactive, ref, watch, type Ref} from 'vue'

type SeedTab = 'star' | 'galaxy' | 'viewer'
type Direction = -1 | 1

const slideDuration = 560
const wheelGestureGap = 200
// 返回条件需连续收到至少两次向上滚动，并达到累计位移；给分次拨动滚轮留出更长间隔。
const returnWheelGap = 420
const returnWheelSteps = 2
const wheelThreshold = {up: 180, down: 56}
const swipeThreshold = {up: 86, down: 68}

// =============== 地图种子整屏翻页 ===============
// 说明：每个标签保留自己的屏位置；手势只在当前屏及其内层列表滚到边缘后接管。
// 边界：一次滚轮手势只翻一屏；横向滑动、缩放和表单按键仍由原控件处理。
export function useSeedSectionNavigation(tab: Ref<SeedTab>) {
  const viewport = ref<HTMLElement>()
  const showingResults = reactive({star: false, galaxy: false, viewer: false})
  const slideStyle = {'--seed-slide-duration': `${slideDuration}ms`}
  let transitionUntil = 0
  let wheelTime = -Infinity
  let wheelDelta = 0
  let wheelSteps = 0
  let wheelHandled = false
  let touchStart: {id: number; x: number; y: number; up: boolean; down: boolean} | undefined

  function resetWheelInput(): void {
    wheelDelta = 0
    wheelSteps = 0
  }

  function resetGesture(): void {
    wheelTime = -Infinity
    resetWheelInput()
    wheelHandled = false
    transitionUntil = 0
    touchStart = undefined
  }

  watch(tab, resetGesture, {flush: 'sync'})
  onDeactivated(resetGesture)

  async function moveTo(mode: SeedTab, results: boolean, resetScroll = false): Promise<void> {
    if (tab.value !== mode) return
    if (showingResults[mode] !== results) {
      const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      transitionUntil = performance.now() + (reducedMotion ? 0 : slideDuration)
      showingResults[mode] = results
    }
    await nextTick()
    if (tab.value !== mode || showingResults[mode] !== results) return
    const stage = viewport.value?.querySelector<HTMLElement>(`#seed-${results ? 'results' : 'conditions'}-${mode}`)
    if (!stage) return
    if (resetScroll) stage.scrollTop = 0
    stage.focus({preventScroll: true})
  }

  function canScroll(target: EventTarget | null, direction: Direction): boolean {
    for (let node = target instanceof HTMLElement ? target : target instanceof Element ? target.parentElement : null;
      node && node !== viewport.value; node = node.parentElement) {
      if (node.scrollHeight - node.clientHeight <= 1 || !/^(auto|scroll)$/.test(getComputedStyle(node).overflowY)) continue
      if (direction < 0 ? node.scrollTop > 1 : node.scrollTop + node.clientHeight < node.scrollHeight - 1) return true
    }
    return false
  }

  function onWheel(event: WheelEvent): void {
    if (event.defaultPrevented || event.ctrlKey || event.shiftKey || Math.abs(event.deltaX) >= Math.abs(event.deltaY)) return
    const direction = event.deltaY > 0 ? 1 : -1
    const now = performance.now()
    const gap = direction < 0 && !wheelHandled ? returnWheelGap : wheelGestureGap
    if (now - wheelTime > gap) {
      wheelHandled = false
      resetWheelInput()
    }
    wheelTime = now
    if (wheelHandled || now < transitionUntil) {
      event.preventDefault()
      return
    }
    if (canScroll(event.target, direction)) {
      resetWheelInput()
      return
    }
    if (Math.sign(wheelDelta) !== direction) resetWheelInput()
    if (showingResults[tab.value] === (direction > 0)) return
    event.preventDefault()
    const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.value?.clientHeight ?? 1 : 1
    wheelDelta += event.deltaY * unit
    wheelSteps += 1
    const threshold = direction < 0 ? wheelThreshold.up : wheelThreshold.down
    if (Math.abs(wheelDelta) < threshold || (direction < 0 && wheelSteps < returnWheelSteps)) return
    wheelHandled = true
    void moveTo(tab.value, direction > 0)
  }

  function onKeydown(event: KeyboardEvent): void {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey
      || (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable], [role="combobox"]'))) return
    const direction = event.key === 'PageDown' ? 1 : event.key === 'PageUp' ? -1 : 0
    if (!direction || canScroll(event.target, direction) || showingResults[tab.value] === (direction > 0)) return
    event.preventDefault()
    if (!event.repeat && performance.now() >= transitionUntil) void moveTo(tab.value, direction > 0)
  }

  function onTouchStart(event: TouchEvent): void {
    const touch = event.touches.length === 1 ? event.touches[0] : undefined
    touchStart = touch && {
      id: touch.identifier, x: touch.clientX, y: touch.clientY,
      up: canScroll(event.target, -1), down: canScroll(event.target, 1),
    }
  }

  function onTouchEnd(event: TouchEvent): void {
    const start = touchStart
    touchStart = undefined
    if (!start || performance.now() < transitionUntil) return
    const end = Array.from(event.changedTouches).find(touch => touch.identifier === start.id)
    if (!end) return
    const dy = start.y - end.clientY
    const threshold = dy < 0 ? swipeThreshold.up : swipeThreshold.down
    if (Math.abs(dy) < threshold || Math.abs(dy) <= Math.abs(start.x - end.clientX)) return
    if (dy > 0 ? start.down : start.up) return
    if (showingResults[tab.value] !== (dy > 0)) void moveTo(tab.value, dy > 0)
  }

  return {viewport, showingResults, slideStyle, moveTo, onWheel, onKeydown, onTouchStart, onTouchEnd}
}
