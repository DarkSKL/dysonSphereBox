import { ringFace, sectorPath } from './ring-face.js'
import { clamp } from './work-areas'
import './ring.css'

// =============== 环形菜单绘制 ===============
// 起步就向外移动，到位时减速。贴边位移和反向收起始终复用同一条曲线。
function expansion(phase: number): number {
  return phase * (1 + phase * (1 - phase))
}

function ease(a: number, b: number, x: number): number {
  const u = clamp((x - a) / (b - a), 0, 1)
  return u * u * (3 - 2 * u)
}

// 宿主负责球和窗口，环台只管理扇区选择、点亮及按键导航。
export function createRing(
  host: HTMLElement,
  onHover: (index: number | null) => void,
  onSelect: (index: number) => void,
  onGeometry: (progress: number) => void,
) {
  host.innerHTML = ringFace()
  const wheel = host.querySelector<HTMLDivElement>('.orbit-wheel')!
  const sectors = Array.from(wheel.querySelectorAll<SVGUseElement>('.orbit-target'))
  const labels = wheel.querySelectorAll<SVGTextElement>('.orbit-name')
  const grids = wheel.querySelectorAll<SVGPatternElement>('pattern')
  const tile = wheel.querySelector<SVGPathElement>('.orbit-tile')!
  const back = wheel.querySelector<SVGSVGElement>('.orbit-back')!
  const reveal = wheel.querySelector<HTMLDivElement>('.orbit-reveal')!
  const bezel = wheel.querySelector<SVGSVGElement>('.orbit-bezel')!
  const ticks = wheel.querySelector<SVGGElement>('.orbit-edges')!
  const ink = wheel.querySelector<SVGSVGElement>('.orbit-ink')!
  const innerRim = wheel.querySelector<SVGCircleElement>('.orbit-inner-rim')!
  const source = wheel.querySelector<SVGRadialGradientElement>('.orbit-source')!
  const guide = wheel.querySelector<SVGPathElement>('.orbit-guide')!
  const sides = wheel.querySelector<SVGPathElement>('.orbit-sides')!
  const edges = wheel.querySelectorAll<SVGGElement>('.orbit-edge')
  const icons = wheel.querySelectorAll<SVGGElement>('.orbit-icon')
  const parts = sectors.map((target, i) => [target.parentElement!, icons[i], edges[i]])
  const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const innerGap = 14
  const fullRadius = 199
  let active: number | null = null
  let lastDiameter = 0
  let lastScale = 0
  let open = false
  let selected: number | null = null
  let motionEnabled = false
  let radius = 0
  let outer = 0
  let phase = 0
  let focusPending = false
  let preview: number | undefined
  let frame = 0
  let previous = 0
  let pressed: { id: number; index: number; x: number; y: number; moved: boolean } | undefined

  // 文字随 400 单位的轮盘整体缩放，较小档位只补偿部分字号，实际约为 10.2、11.3 和 12.4 像素。
  // 下半盘的四字标签比图标更靠近斜边，字号变大时向扇区中间收，给分割线留白。
  function fitLabels(scale: number): void {
    const font = 18 + 8 * (1 - scale)
    const extra = font - 18
    const offset = [0, 5, -9 + extra * 3, 0, 9 - extra * 3, -5]
    labels.forEach((label, i) => {
      label.style.fontSize = font + 'px'
      label.setAttribute('x', String(offset[i]))
      label.setAttribute('y', String(i === 1 || i === 5 ? 21 : 24 - extra * .4))
    })
  }

  // 扇区被多处引用，逐帧改路径会连带重绘点阵、裁切和背光。只在球径比例改变时给盘面定型。
  function fitFace(inner: number): void {
    const edge = fullRadius - 3
    tile.setAttribute('d', sectorPath(inner, edge))
    const end = edge - 8
    const side = (r: number, sign: number) => (r * .5 - 1.25) * sign + ' ' + (-r * .866)
    sides.setAttribute('d', `M${side(inner + 4, 1)}L${side(end, 1)} M${side(inner + 4, -1)}L${side(end, -1)}`)

    const distance = (inner + 184) / 2
    icons.forEach((icon, i) => {
      const a = i * Math.PI / 3
      const transform = `translate(${Math.sin(a) * distance} ${-Math.cos(a) * distance})`
      icon.querySelectorAll('.orbit-content').forEach(layer => layer.setAttribute('transform', transform))
    })
  }

  // 只缩放底盘与外圈。中层按同心圆揭开，扇区与指针热区一同裁切，球窝始终贴着宠物。
  function paint(): void {
    if (!phase && !open) {
      host.inert = true
      if (outer) {
        wheel.style.visibility = 'hidden'
        outer = 0
        onGeometry(0)
      }
      return
    }
    if (!outer) wheel.style.visibility = 'visible'
    const progress = expansion(phase)
    const start = radius + 2
    outer = start + (fullRadius - start) * progress
    // 外圈描边中心与宿主上报的半径一致，容器自身的尺寸保持不变。
    const scale = 'scale(' + (outer - .5) / (fullRadius - .5) + ')'
    back.style.transform = scale
    bezel.style.transform = scale
    // 400 单位的正方形内，裁到倒角内侧，底盘继续承接缝隙和收起期间的点击。
    reveal.style.clipPath = `circle(${(outer - 1) / 4}%)`
    const inner = radius + innerGap
    const edgeOpacity = String(ease(inner + 4, inner + 30, outer))
    const inkOpacity = String(ease(.55, .92, progress))
    if (ticks.style.opacity !== edgeOpacity) ticks.style.opacity = edgeOpacity
    if (ink.style.opacity !== inkOpacity) ink.style.opacity = inkOpacity
    onGeometry(progress)
    if (focusPending) {
      focusPending = false
      sectors[selected ?? 0].focus({ preventScroll: true })
    }
  }

  function tick(now: number): void {
    const elapsed = Math.max(0, now - previous)
    previous = now
    const end = Number(open)
    phase = !motionEnabled || motion.matches ? end : clamp(phase + (open ? elapsed / 380 : -elapsed / 235), 0, 1)
    // 先登记下一帧，再同步本帧外沿。切换菜单时才能正确取消待执行的绘制。
    frame = phase === end ? 0 : requestAnimationFrame(tick)
    paint()
  }

  // 连点时从当前进度反向，不会播放上一轮的收尾。
  function animate(): void {
    cancelAnimationFrame(frame)
    previous = performance.now()
    tick(previous)
  }

  // =============== 首次盘面预绘 ===============
  // 等小球入场结束后只绘制两帧。首击优先，已开始预绘或真实展开后都不再安排。
  let prepainted = false
  let prepaintFrame: number | undefined

  function stopPrepaint(): void {
    if (prepaintFrame !== undefined) cancelAnimationFrame(prepaintFrame)
    prepaintFrame = undefined
    if (!wheel.dataset.prepaint) return
    parts[0].forEach(part => part.classList.remove('is-lit'))
    delete wheel.dataset.prepaint
  }

  function prepaint(): void {
    if (prepainted || open || !host.inert || !radius || !motionEnabled || motion.matches) return
    prepainted = true
    // 入场结束事件可能早于本帧回调，两种盘面分别放在不同的绘制帧。
    prepaintFrame = requestAnimationFrame(() => {
      wheel.dataset.prepaint = 'partial'
      parts[0].forEach(part => part.classList.add('is-lit'))
      prepaintFrame = requestAnimationFrame(() => {
        wheel.dataset.prepaint = 'full'
        prepaintFrame = requestAnimationFrame(stopPrepaint)
      })
    })
  }

  // =============== 焦点与示范高亮 ===============
  // 初次展开沿用原型的暖黄示范。操作、收起或停用动画立即结束示范，避免覆盖真实选择。
  function stopPreview(): void {
    window.clearTimeout(preview)
    preview = undefined
  }

  function motionChanged(): void {
    stopPrepaint()
    if (preview !== undefined) light(selected)
    animate()
  }
  motion.addEventListener('change', motionChanged)

  // 初始高亮跟随盘面显现。保持同一选择时保留标记，避免补播脉冲。
  function light(index: number | null, initial = false): void {
    stopPreview()
    if (active === index) return
    if (active !== null) parts[active].forEach(part => part.classList.remove('is-lit', 'is-initial'))
    active = index
    if (index !== null) parts[index].forEach(part => {
      part.classList.add('is-lit')
      if (initial) part.classList.add('is-initial')
    })
    onHover(index)
  }

  function setOpen(value: boolean, tool: number | null = null): void {
    if (value === open) return
    if (value) {
      const interrupted = !!wheel.dataset.prepaint
      stopPrepaint()
      prepainted = true
      // 首击落在预绘帧内时，先在 inert 下结清临时高亮，避免切到别的工具时首扇区还在淡出。
      if (interrupted) void getComputedStyle(wheel).visibility
    }
    open = value
    pressed = undefined
    // 收起期间底盘仍接住鼠标，防止连点穿过圆盘误触卡片的关闭键和握把。
    if (open) host.inert = false
    host.setAttribute('aria-hidden', String(!open))
    for (const target of sectors) target.tabIndex = open ? 0 : -1
    if (!open) focusPending = false
    selected = open ? tool : null
    wheel.classList.toggle('is-open', open)
    const initial = open && phase === 0
    animate()
    if (open && selected === null && motionEnabled && !motion.matches) {
      light(0, initial)
      preview = window.setTimeout(() => light(null), 1100)
    } else {
      light(selected, initial)
    }
  }

  for (const [index, target] of sectors.entries()) {
    target.addEventListener('pointerenter', () => { if (open) light(index) })
    target.addEventListener('pointerdown', event => {
      if (!open || !event.isPrimary || event.button !== 0) return
      pressed = { id: event.pointerId, index, x: event.clientX, y: event.clientY, moved: false }
    })
    target.addEventListener('pointermove', event => {
      if (!pressed || pressed.id !== event.pointerId || !event.buttons) return
      const distance = Math.hypot(event.clientX - pressed.x, event.clientY - pressed.y)
      if (distance >= (event.pointerType === 'touch' ? 9 : 6)) pressed.moved = true
    })
    target.addEventListener('pointercancel', () => { pressed = undefined })
    target.addEventListener('pointerleave', () => {
      if (active === index && !target.matches(':focus-visible')) light(selected)
    })
    target.addEventListener('focus', () => { if (open) light(index) })
    target.addEventListener('blur', () => { if (active === index) light(selected) })
    target.addEventListener('click', event => {
      event.stopPropagation()
      const tap = pressed?.index === index && !pressed.moved
      pressed = undefined
      if (open && (event.detail === 0 || tap)) onSelect(index)
    })
    target.addEventListener('keydown', event => {
      if (!open || event.ctrlKey || event.metaKey || event.altKey) return
      if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault()
        if (!event.repeat) onSelect(index)
        return
      }
      const step = {ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1}[event.key]
      if (step) {
        event.preventDefault()
        sectors[(index + step + sectors.length) % sectors.length].focus({ preventScroll: true })
      }
    })
  }

  return {
    prepaint,
    setOpen,
    get progress() { return expansion(phase) },
    get radiusRatio() { return outer ? (outer - .5) / 200 : 0 },
    setMotionEnabled(value: boolean) {
      if (motionEnabled === value) return
      motionEnabled = value
      motionChanged()
    },
    focus() {
      if (phase) sectors[selected ?? 0].focus({ preventScroll: true })
      else focusPending = true
    },
    setSize(diameter: number, ball: number, scale: number) {
      // 普通屏紧凑档至少 3 个像素一个周期，避免灯珠被采样成整条灰带。
      if (scale !== lastScale) {
        fitLabels(scale)
        lastScale = scale
      }
      if (diameter !== lastDiameter) {
        const spacing = Math.max(1, 3 * 400 / (diameter * 2.9))
        grids.forEach(grid => grid.setAttribute('patternTransform', 'scale(' + spacing + ')'))
        lastDiameter = diameter
      }
      const next = 200 * ball / diameter
      if (next === radius) return
      radius = next
      const inner = radius + innerGap
      fitFace(inner)
      const rail = radius + innerGap / 2
      const x = Math.sin(Math.PI / 8) * rail
      const y = -Math.cos(Math.PI / 8) * rail
      guide.setAttribute('d', `M${-x} ${y} A${rail} ${rail} 0 0 1 ${x} ${y}`)
      innerRim.setAttribute('r', String(radius + 2))
      source.setAttribute('cy', String(-inner))
      source.setAttribute('r', String(205 - inner))
      paint()
    },
    destroy() {
      prepainted = true
      stopPrepaint()
      cancelAnimationFrame(frame)
      stopPreview()
      motion.removeEventListener('change', motionChanged)
      wheel.remove()
    },
  }
}
