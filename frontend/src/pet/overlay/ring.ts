import { ringFace, sectorPath } from './ring-face.js'
import { clamp } from './work-areas'
import './ring.css'

// =============== 环形菜单绘制 ===============
// 同一进度控制指示灯、符号和外径，反向收起时沿用当前半径。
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
  const wheel = host.querySelector<SVGSVGElement>('.orbit-wheel')!
  const sectors = Array.from(wheel.querySelectorAll<SVGUseElement>('.orbit-target'))
  const labels = wheel.querySelectorAll<SVGTextElement>('.orbit-name')
  const grids = wheel.querySelectorAll<SVGPatternElement>('pattern')
  const tile = wheel.querySelector<SVGPathElement>('.orbit-tile')!
  const base = wheel.querySelector<SVGCircleElement>('.orbit-base')!
  const innerRim = wheel.querySelector<SVGCircleElement>('.orbit-inner-rim')!
  const cover = wheel.querySelector<SVGCircleElement>('.orbit-cover')!
  const source = wheel.querySelector<SVGRadialGradientElement>('.orbit-source')!
  const guide = wheel.querySelector<SVGPathElement>('.orbit-guide')!
  const sides = wheel.querySelector<SVGPathElement>('.orbit-sides')!
  const edges = wheel.querySelectorAll<SVGGElement>('.orbit-edge')
  const rails = wheel.querySelectorAll<SVGGElement>('.orbit-rail')
  const contents = sectors.map(target => target.parentElement!.querySelectorAll<SVGGElement>('.orbit-content'))
  const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const innerGap = 14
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

  // 外沿、底盘、暖黄边和命中区使用同一半径。纹理和图标保持原有的像素密度。
  function paint(): void {
    wheel.style.visibility = phase ? 'visible' : 'hidden'
    if (!phase) {
      host.inert = !open
      if (outer) {
        outer = 0
        onGeometry(0)
      }
      return
    }
    const progress = ease(0, 1, phase)
    const inner = radius + innerGap
    outer = radius - 2 + (201 - radius) * progress
    const edge = outer - 3
    tile.setAttribute('d', sectorPath(inner, edge))
    base.setAttribute('r', String(outer - 1))
    cover.setAttribute('r', String(outer - .5))

    // 导光弧在球后露出，分区的窄边只延伸到当前外沿。
    const rail = radius + innerGap / 2
    rails.forEach(node => { node.style.opacity = String(ease(rail - 4, rail + 5, outer)) })
    const end = Math.max(inner, edge - 8)
    const start = Math.min(inner + 4, end)
    const side = (r: number, sign: number) => (r * .5 - 1.25) * sign + ' ' + (-r * .866)
    sides.setAttribute('d', `M${side(start, 1)}L${side(end, 1)} M${side(start, -1)}L${side(end, -1)}`)
    edges.forEach(node => {
      node.setAttribute('transform', 'scale(' + outer / 199 + ')')
      node.style.opacity = String(ease(inner + 4, inner + 30, outer))
    })

    // 两层符号共用同一个落点，底板上的微孔保持在盘面坐标系里。
    const distance = (inner + 184) / 2
    const ink = ease(.55, .92, progress)
    contents.forEach((layers, i) => {
      const a = i * Math.PI / 3
      const r = distance - (1 - ink) * 9
      const transform = `translate(${Math.sin(a) * r} ${-Math.cos(a) * r})`
      layers.forEach(content => {
        content.setAttribute('transform', transform)
        content.style.opacity = String(ink)
      })
    })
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

  // =============== 焦点与示范高亮 ===============
  // 初次展开沿用原型的暖黄示范。操作、收起或停用动画立即结束示范，避免覆盖真实选择。
  function stopPreview(): void {
    window.clearTimeout(preview)
    preview = undefined
  }

  function motionChanged(): void {
    if (preview !== undefined) light(selected)
    animate()
  }
  motion.addEventListener('change', motionChanged)

  function light(index: number | null): void {
    stopPreview()
    if (active === index) return
    active = index
    sectors.forEach((target, i) => target.parentElement!.classList.toggle('is-lit', i === index))
    onHover(index)
  }

  function setOpen(value: boolean, tool: number | null = null): void {
    if (value === open) return
    open = value
    pressed = undefined
    // 收起期间底盘仍接住鼠标，防止连点穿过圆盘误触卡片的关闭键和握把。
    if (open) host.inert = false
    host.setAttribute('aria-hidden', String(!open))
    for (const target of sectors) target.tabIndex = open ? 0 : -1
    if (!open) focusPending = false
    selected = open ? tool : null
    wheel.classList.toggle('is-open', open)
    animate()
    if (open && selected === null && motionEnabled && !motion.matches) {
      light(0)
      preview = window.setTimeout(() => light(null), 1100)
    } else {
      light(selected)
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
    setOpen,
    get progress() { return ease(0, 1, phase) },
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
      cancelAnimationFrame(frame)
      stopPreview()
      motion.removeEventListener('change', motionChanged)
      wheel.remove()
    },
  }
}
