import type { Point } from './host'

// =============== 悬浮球指针手势 ===============
// 说明：一次指针捕获只提交轻触、长按或拖动中的一种。页面负责窗口状态、布局和快照。
interface OrbActions {
  enabled(): boolean
  toggle(keyboard: boolean): void
  hold(): void
  beginDrag(): void
  place(preview?: Point): Point | undefined
  commit(point: Point): void
}

interface Press {
  id: number
  start: Point
  center: Point
  held: boolean
  target?: Point
}

// 长按时菜单可能向左展开并盖住触点。浏览器补发的点击会重新命中菜单，
// 因此在窗口捕获阶段只拦截这次触摸；下一次主动按下立即解除，不能按时间屏蔽后续点击。
function guardHoldRelease(pointerId: number): void {
  function clear(): void {
    window.removeEventListener('pointerdown', clear, true)
    window.removeEventListener('click', consume, true)
  }
  function consume(event: MouseEvent): void {
    if (!(event instanceof PointerEvent) || event.pointerType !== 'touch' || event.pointerId !== pointerId) return
    clear()
    event.preventDefault()
    event.stopPropagation()
  }
  window.addEventListener('pointerdown', clear, true)
  window.addEventListener('click', consume, true)
}

/** 保留鼠标、键盘和触摸各自的点击语义，取消时只撤销预览，不改已记忆的球心。 */
export function bindOrbPointer(button: HTMLButtonElement, anchor: HTMLElement, actions: OrbActions) {
  let press: Press | undefined
  let holdTimer: number | undefined
  let ignorePointerClick = false

  button.addEventListener('pointerdown', event => {
    if (press || !event.isPrimary || event.button !== 0 || !actions.enabled()) return
    ignorePointerClick = false
    const rect = anchor.getBoundingClientRect()
    press = {
      id: event.pointerId, start: { x: event.clientX, y: event.clientY },
      center: { x: rect.left, y: rect.top }, held: false,
    }
    button.setPointerCapture(event.pointerId)
    if (event.pointerType === 'touch') {
      // 阻止松手时补发的鼠标按下事件夺走菜单焦点，轻触在指针抬起时提交。
      event.preventDefault()
      holdTimer = window.setTimeout(() => {
        if (!press || press.target) return
        press.held = true
        actions.hold()
      }, 580)
    }
  })

  button.addEventListener('pointermove', event => {
    if (press?.id !== event.pointerId || press.held) return
    const dx = event.clientX - press.start.x
    const dy = event.clientY - press.start.y
    if (!press.target) {
      if (Math.hypot(dx, dy) < (event.pointerType === 'touch' ? 9 : 6)) return
      window.clearTimeout(holdTimer)
      anchor.dataset.dragging = ''
      actions.beginDrag()
    }
    // 每次以按下时的坐标计算位移，越过屏幕空隙时不累积前一帧的夹取误差。
    const point = { x: press.center.x + dx, y: press.center.y + dy }
    press.target = actions.place(point) ?? point
  })

  function finish(cancelled: boolean): void {
    if (!press) return
    const { id, target } = press
    press = undefined
    window.clearTimeout(holdTimer)
    if (button.hasPointerCapture(id)) button.releasePointerCapture(id)
    if (target) {
      if (!cancelled) actions.commit(target)
      actions.place()
    }
    if (target || cancelled) ignorePointerClick = true
    delete anchor.dataset.dragging
  }

  for (const type of ['pointerup', 'pointercancel', 'lostpointercapture'] as const) {
    button.addEventListener(type, event => {
      if (press?.id !== event.pointerId) return
      const touchUp = type === 'pointerup' && event.pointerType === 'touch'
      if (touchUp && press.held) guardHoldRelease(press.id)
      const tap = touchUp && !press.target && !press.held
      finish(type !== 'pointerup')
      // 触摸拖动后的下一次轻触可能没有兼容点击事件，直接处理并跳过补发的点击。
      if (tap && actions.enabled()) {
        ignorePointerClick = true
        actions.toggle(false)
      }
    })
  }

  button.addEventListener('click', event => {
    if (press || !actions.enabled()) return
    if (event.detail > 0 && ignorePointerClick) {
      ignorePointerClick = false
      return
    }
    actions.toggle(event.detail === 0)
  })

  return {
    get active() { return !!press },
    get preview() { return press?.target },
    get blocksMenu() { return !!press && !press.held },
    cancel() { finish(true) },
  }
}
