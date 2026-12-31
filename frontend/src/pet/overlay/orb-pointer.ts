import type { Point } from './host'

// =============== 悬浮球指针手势 ===============
// 说明：一次指针捕获只提交轻触、长按或拖动中的一种。页面负责窗口状态、布局和快照。
interface OrbActions {
  enabled(): boolean
  toggle(keyboard: boolean): void
  hold(): void
  beginDrag(): void
  endDrag(): void
  place(preview?: Point): Point | undefined
  commit(point: Point): void
  animated(): boolean
  pose(velocity: Point, pressure: Point, impact: boolean): void
  shake(): void
}

interface Press {
  id: number
  start: Point
  center: Point
  held: boolean
  target?: Point
  desired?: Point
  velocity: Point
  sample: Point
  sampleTime: number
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
  let frame = 0
  let glide: { point: Point; velocity: Point; frictionTime: number } | undefined
  let previousTime = 0
  let contact = false
  let lastDirection = 0
  let lastTurn = 0
  let turns = 0
  let lastShake = -Infinity
  const zero = { x: 0, y: 0 }
  const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)')
  const animated = () => actions.animated() && !reducedMotion.matches

  // 合并指针事件，并以真实时间推进弹性跟随与短距离惯性。
  function queue(): void {
    if (!frame) frame = requestAnimationFrame(step)
  }

  function stopGlide(commit: boolean): void {
    cancelAnimationFrame(frame)
    frame = 0
    const current = glide
    glide = undefined
    previousTime = 0
    contact = false
    if (current && commit) actions.commit(current.point)
    actions.pose(zero, zero, false)
    if (current) {
      actions.endDrag()
      actions.place()
      delete anchor.dataset.dragging
    }
  }

  function step(now: number): void {
    frame = 0
    const dt = previousTime ? Math.min(32, now - previousTime) : 16
    previousTime = now
    if (press?.target && press.desired) {
      const desired = press.desired
      const current = press.target
      const blend = animated() ? 1 - Math.exp(-dt / 24) : 1
      const lag = Math.max(1, button.clientWidth * .15)
      const requested = {
        x: desired.x - Math.max(-lag, Math.min(lag, (desired.x - current.x) * (1 - blend))),
        y: desired.y - Math.max(-lag, Math.min(lag, (desired.y - current.y) * (1 - blend))),
      }
      press.target = actions.place(requested) ?? current
      // 只计算工作区实际裁掉的位移，跟随延迟不产生碰撞压力。
      const pressure = { x: requested.x - press.target.x, y: requested.y - press.target.y }
      const hit = Math.hypot(pressure.x, pressure.y) > 2
      const speed = now - press.sampleTime < 100 ? press.velocity : zero
      actions.pose(speed, hit ? pressure : zero, hit && !contact)
      contact = hit
      const movingX = !pressure.x && Math.abs(requested.x - desired.x) > .5
      const movingY = !pressure.y && Math.abs(requested.y - desired.y) > .5
      if (movingX || movingY || speed !== zero) queue()
    } else if (glide) {
      const current = glide
      // 对指数衰减速度积分，让不同刷新率下的滑行距离一致。
      const decay = Math.exp(-dt / current.frictionTime)
      const travel = current.frictionTime * (1 - decay)
      const requested = {
        x: current.point.x + current.velocity.x * travel,
        y: current.point.y + current.velocity.y * travel,
      }
      const placed = actions.place(requested) ?? current.point
      const pressure = { x: requested.x - placed.x, y: requested.y - placed.y }
      const hit = Math.abs(pressure.x) > .5 || Math.abs(pressure.y) > .5
      current.point = placed
      current.velocity.x *= decay * (Math.abs(pressure.x) > .5 ? -.35 : 1)
      current.velocity.y *= decay * (Math.abs(pressure.y) > .5 ? -.35 : 1)
      actions.pose(current.velocity, pressure, hit && !contact)
      contact = hit
      if (!animated() || Math.hypot(current.velocity.x, current.velocity.y) < .024) {
        stopGlide(true)
      } else queue()
    }
  }

  button.addEventListener('pointerdown', event => {
    if (press || !event.isPrimary || event.button !== 0 || !actions.enabled()) return
    stopGlide(true)
    lastDirection = 0
    turns = 0
    if (animated()) anchor.dataset.pressed = ''
    ignorePointerClick = false
    const rect = anchor.getBoundingClientRect()
    press = {
      id: event.pointerId, start: { x: event.clientX, y: event.clientY },
      center: { x: rect.left, y: rect.top }, held: false,
      velocity: { ...zero }, sample: { x: event.clientX, y: event.clientY }, sampleTime: performance.now(),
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
      delete anchor.dataset.pressed
      press.target = press.center
      actions.beginDrag()
    }
    // 每次以按下时的坐标计算位移，越过屏幕空隙时不累积前一帧的夹取误差。
    const point = { x: press.center.x + dx, y: press.center.y + dy }
    const now = performance.now()
    // 高频鼠标按采样间隔加权，避免固定最小间隔压低甩动速度。
    const dt = Math.max(1, now - press.sampleTime)
    const weight = 1 - Math.exp(-dt / 26)
    if (dt > 100) press.velocity = { ...zero }
    press.velocity = {
      x: (1 - weight) * press.velocity.x + weight * (event.clientX - press.sample.x) / dt,
      y: (1 - weight) * press.velocity.y + weight * (event.clientY - press.sample.y) / dt,
    }
    // 快速反向甩动达到三次才触发表情，正常定位时不触发。
    if (animated() && Math.abs(press.velocity.x) > .8) {
      const direction = Math.sign(press.velocity.x)
      if (lastDirection && direction !== lastDirection) {
        turns = now - lastTurn < 550 ? turns + 1 : 1
        lastTurn = now
        if (turns >= 3 && now - lastShake > 2500) {
          lastShake = now
          turns = 0
          actions.shake()
        }
      }
      lastDirection = direction
    }
    press.sample = { x: event.clientX, y: event.clientY }
    press.sampleTime = now
    press.desired = point
    queue()
  })

  function finish(cancelled: boolean): void {
    if (!press) return
    const { id, target, desired, velocity, sampleTime } = press
    cancelAnimationFrame(frame)
    frame = 0
    previousTime = 0
    press = undefined
    delete anchor.dataset.pressed
    window.clearTimeout(holdTimer)
    if (button.hasPointerCapture(id)) button.releasePointerCapture(id)
    if (target) {
      if (!cancelled) {
        const finalPoint = actions.place(desired ?? target) ?? target
        // 短暂停手优先精确放置，快速释放时按球径软限制最大滑行距离。
        const age = performance.now() - sampleTime
        const speed = Math.hypot(velocity.x, velocity.y)
        const releaseSpeed = speed * Math.max(0, 1 - Math.max(0, age - 20) / 80)
        if (animated() && releaseSpeed > .22) {
          const strength = 1 - Math.exp(-(releaseSpeed - .22) / 1.45)
          const frictionTime = 90 + 85 * strength
          const distance = button.clientWidth * 3.4 * strength
          const factor = distance / (frictionTime * speed)
          glide = {
            point: finalPoint,
            velocity: { x: velocity.x * factor, y: velocity.y * factor },
            frictionTime,
          }
          queue()
        } else actions.commit(finalPoint)
      }
      if (!glide) {
        actions.endDrag()
        actions.place()
      }
    }
    if (target || cancelled) ignorePointerClick = true
    if (!glide) {
      actions.pose(zero, zero, false)
      contact = false
      delete anchor.dataset.dragging
    }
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
    if (glide) stopGlide(true)
    actions.toggle(event.detail === 0)
  })

  return {
    get active() { return !!press || !!glide },
    get preview() { return press?.target ?? glide?.point },
    get blocksMenu() { return !!glide || (!!press && !press.held) },
    cancel() { finish(true); stopGlide(false) },
  }
}
