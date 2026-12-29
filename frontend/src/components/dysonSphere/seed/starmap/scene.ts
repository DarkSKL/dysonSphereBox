// 文件职责：协调星表、相机、渲染和 SVG 标注的生命周期。
// 使用：Vue 挂载时创建，属性变化时请求一次重绘，缓存页通过 setActive 暂停和恢复。
// 边界：不持有搜索或筛选状态，不修改全局主题。尺寸为零、不可见和销毁时均不保留动画帧。

import {MathUtils, Matrix4} from 'three'
import {StarCatalog} from './catalog'
import {ChartControls} from './controls'
import {drawFallback} from './fallback'
import {Orbit} from './orbit'
import {ChartOverlay} from './overlay'
import {PlanetarySystem, type BodyInfo, type ChartBody} from './planetary-system'
import {ChartRenderer} from './renderer'
import type {StarmapExpose, StarmapHoverInfo, StarmapProps} from './types'

interface Elements {
  host: HTMLElement
  canvas: HTMLCanvasElement
  fallback: HTMLCanvasElement
  labels: SVGSVGElement
  wheel: HTMLElement
}

interface Handlers {
  selectStar(index: number): void
  selectPlanet(starIndex: number, planetIndex: number): void
  hover(info: StarmapHoverInfo | null): void
  inspect(index: number | null): void
  wheel(info: BodyInfo | null): void
}

export class StarmapScene implements StarmapExpose {
  private readonly orbit = new Orbit()
  private readonly overlay: ChartOverlay
  private readonly controls: ChartControls
  private readonly events = new AbortController()
  private readonly observer: ResizeObserver
  private readonly intersection: IntersectionObserver
  private readonly lastCamera = new Matrix4()
  private readonly lastProjection = new Matrix4()
  private renderer: ChartRenderer | null = null
  private galaxy: StarmapProps['galaxy'] = null
  private catalog = new StarCatalog(null)
  private time = 0
  private pendingFocus: number | null = null
  private pendingPlanet: number | null = null
  private requestedSystem: number | null
  private system: PlanetarySystem | null = null
  private renderedSystem: PlanetarySystem | null = null
  private wheelTarget: ChartBody | null = null
  private wheelMix = 0
  private day: number
  private width = 0
  private height = 0
  private ratio = 1
  private active = true
  private intersecting = true
  private disposed = false
  private dirty = true
  private raf = 0
  private lastTime = 0

  constructor(private readonly elements: Elements, private readonly props: StarmapProps,
    private readonly handlers: Handlers) {
    this.requestedSystem = props.inspectedStarIndex ?? null
    const {host, canvas} = elements
    this.day = Number(props.theme === 'light')
    this.overlay = new ChartOverlay(elements.labels)
    this.controls = new ChartControls(host, this.orbit, {
      pick: (x, y) => this.system ? this.system.pick(x, y) : this.catalog.pick(x, y),
      select: body => this.selectBody(body),
      view: body => this.viewBody(body),
      hover: info => handlers.hover(this.system ? null : info),
      invalidate: this.invalidate,
    })
    const {signal} = this.events
    canvas.addEventListener('webglcontextlost', this.onLost, {signal})
    canvas.addEventListener('webglcontextrestored', this.createRenderer, {signal})
    document.addEventListener('visibilitychange', this.syncVisibility, {signal})
    window.addEventListener('resize', this.resize, {signal})
    document.addEventListener('keydown', this.onKey, {signal})
    document.fonts.addEventListener('loadingdone', () => {
      this.overlay.invalidateFonts()
      this.invalidate()
    }, {signal})
    this.intersection = new IntersectionObserver(entries => {
      this.intersecting = entries[entries.length - 1].isIntersecting
      this.syncVisibility()
    })
    this.intersection.observe(host)
    this.observer = new ResizeObserver(this.resize)
    this.observer.observe(host)
    this.createRenderer()
    this.resize()
  }

  // =============== 视口与上下文 ===============
  // 说明：丢失上下文时让浏览器尝试恢复，期间只显示二维画布。恢复后重新创建后处理目标，避免复用失效纹理。
  private readonly createRenderer = (): void => {
    if (this.disposed) return
    this.useFallback()
    try {
      this.renderer = ChartRenderer.create(this.elements.canvas, this.orbit)
      if (this.width && this.height) this.renderer?.resize(this.width, this.height, this.ratio)
    } catch (error) {
      this.useFallback(error)
    }
    this.invalidate()
  }

  private useFallback(error?: unknown): void {
    if (error) console.warn('三维星图不可用，已切换为二维投影。', error)
    this.renderer?.dispose()
    this.renderer = null
  }

  private readonly onLost = (event: Event): void => {
    event.preventDefault()
    this.useFallback()
    this.invalidate()
  }

  private get visible(): boolean {
    return !this.disposed && this.active && this.intersecting && !document.hidden && this.width > 0 && this.height > 0
  }

  private readonly resize = (): void => {
    const {host} = this.elements
    const width = host.clientWidth, height = host.clientHeight
    const ratio = Math.min(window.devicePixelRatio || 1, 2, Math.sqrt(3_200_000 / Math.max(1, width * height)))
    if (width === this.width && height === this.height && ratio === this.ratio) return
    this.width = width
    this.height = height
    this.ratio = ratio
    if (!width || !height) {
      this.syncVisibility()
      return
    }
    this.renderer?.resize(width, height, ratio)
    this.dirty = true
    // 画布重设尺寸会清空缓冲。观察器在合成前运行，本次回调内必须完成重绘，避免抽屉过渡闪白。
    if (this.visible) this.draw(0)
    this.syncVisibility()
  }

  setActive(active: boolean): void {
    this.active = active
    if (active) this.resize()
    this.syncVisibility()
  }

  private readonly syncVisibility = (): void => {
    if (this.visible) this.invalidate()
    else {
      cancelAnimationFrame(this.raf)
      this.raf = 0
      this.lastTime = 0
      this.controls.clear()
    }
  }

  // =============== 帧调度与投影 ===============
  // 逻辑流：归并输入与属性变化，推进相机和主题，按纵深投影，再更新悬停与文字。减弱动效或二维降级时按需绘制。
  readonly invalidate = (): void => {
    this.dirty = true
    if (this.visible && !this.raf) this.raf = requestAnimationFrame(this.tick)
  }

  private readonly tick = (now: number): void => {
    this.raf = 0
    if (!this.visible) return
    const dt = this.lastTime ? Math.min(.08, (now - this.lastTime) / 1000) : 1 / 60
    this.lastTime = now
    this.draw(dt)
    if (this.visible && this.renderer && !this.props.reducedMotion && !this.raf) this.raf = requestAnimationFrame(this.tick)
  }

  private syncGalaxy(): void {
    if (this.galaxy === this.props.galaxy) return
    this.galaxy = this.props.galaxy
    this.catalog = new StarCatalog(this.galaxy)
    this.system = this.renderedSystem = null
    this.closeWheel()
    this.controls.clear()
    this.dirty = true
  }

  private syncSystem(): void {
    if ((this.system?.primary.star.index ?? null) === this.requestedSystem) return
    const primary = this.catalog.stars.find(item => item.star.index === this.requestedSystem)
    if (!primary && !this.system) return
    this.system = primary ? new PlanetarySystem(primary) : null
    if (this.system) this.renderedSystem = this.system
    this.closeWheel()
    this.controls.clear()
    this.dirty = true
  }

  private draw(dt: number): void {
    const {props, orbit, width, height, elements} = this
    this.syncGalaxy()
    this.syncSystem()
    const animate = !!this.renderer && !props.reducedMotion
    const blend = animate ? 1 - Math.exp(-dt * 11) : 1
    if (animate) this.time += dt
    this.day = MathUtils.lerp(this.day, Number(props.theme === 'light'), blend)
    this.wheelMix = MathUtils.lerp(this.wheelMix, this.wheelTarget?.visible ? 1 : 0, blend)
    const oldMix = orbit.systemMix
    orbit.frame(this.catalog.stars, width, height, props.insets, blend, this.system)
    if (!this.system && !orbit.systemMix) this.renderedSystem = null
    if (this.pendingPlanet !== null && this.system) {
      const planet = this.system.planets.find(body => body.planet.index === this.pendingPlanet)
      this.pendingPlanet = null
      if (planet) {
        orbit.focusPlanet(planet)
        orbit.frame(this.catalog.stars, width, height, props.insets, blend, this.system)
      }
    }
    if (this.pendingFocus !== null && !this.system) {
      const focus = this.catalog.stars.find(item => item.star.index === this.pendingFocus)
      this.pendingFocus = null
      if (focus) {
        orbit.focus(focus)
        orbit.frame(this.catalog.stars, width, height, props.insets, blend)
      }
    }
    let layout = this.dirty || oldMix !== orbit.systemMix || !this.lastCamera.equals(orbit.camera.matrixWorld)
      || !this.lastProjection.equals(orbit.camera.projectionMatrix)
    this.dirty = false
    for (const star of this.catalog.stars) {
      const previous = star.weight
      star.update(props, blend, !!this.wheelTarget?.visible && this.wheelTarget !== star)
      if (star.weight !== previous) layout = true
    }
    if (layout) {
      this.lastCamera.copy(orbit.camera.matrixWorld)
      this.lastProjection.copy(orbit.camera.projectionMatrix)
      orbit.projectStars(this.catalog.stars)
      this.renderedSystem?.project(orbit)
      const hovered = this.controls.update(this.wheelTarget)
      this.positionWheel()
      this.overlay.update(this.catalog, orbit, props, hovered, this.system, this.wheelTarget)
    }
    this.overlay.animate(this.time)
    if (this.renderer) {
      try {
        this.renderer.render(this.catalog, props, this.time, this.day, this.renderedSystem, this.wheelMix)
      } catch (error) {
        this.useFallback(error)
      }
    }
    if (!this.renderer) drawFallback(elements.fallback, this.catalog, orbit, props, this.ratio, this.system)
    const fallback = !this.renderer
    if (elements.canvas.hidden !== fallback) elements.canvas.hidden = fallback
    if (elements.fallback.hidden === fallback) elements.fallback.hidden = !fallback
  }

  // =============== 天体选择与三扇区轮盘 ===============
  // 说明：初始选中索引只用于联动。用户明确点选才展开轮盘，空白点击、切换视图或更换种子时收起。
  private selectBody(body: ChartBody | null): void {
    if (!body) return this.closeWheel()
    this.wheelTarget = body
    if ('planet' in body) {
      this.handlers.wheel({star: body.primary.star, planet: body.planet})
      this.handlers.selectPlanet(body.primary.star.index, body.planet.index)
    } else {
      this.handlers.wheel({star: body.star, planet: null})
      this.handlers.selectStar(body.star.index)
    }
    this.orbit.reveal(body)
  }

  private viewBody(body: ChartBody | null): void {
    if (!body) this.resetView()
    else if ('planet' in body) this.focusPlanet(body.primary.star.index, body.planet.index)
    else this.enterSystemView(body.star.index)
  }

  private positionWheel(): void {
    const {wheel} = this.elements, body = this.wheelTarget
    wheel.hidden = !body?.visible
    if (!body?.visible) return
    const {x, y} = body.screen
    wheel.style.transform = 'translate3d(' + x.toFixed(1) + 'px,' + y.toFixed(1) + 'px,0)'
    const {safe, width, height} = this.orbit
    // 浮签优先挂接右下；抽屉同时展开时可落在轮盘正下方，避免翻到更窄的另一侧。
    const roomRight = width - safe.right - x, roomLeft = x - safe.left
    const flip = roomRight < 219 && roomLeft >= 269
    const stack = roomRight < 219 && !flip
    wheel.classList.toggle('is-tight', roomLeft < 115 || roomRight < 172 || flip || stack)
    wheel.classList.toggle('is-flipped', flip)
    wheel.classList.toggle('is-stacked', stack)
    wheel.classList.toggle('is-raised', y > height - safe.bottom - (stack ? 175 : 113))
    if (stack) {
      const panelWidth = Math.min(212, Math.max(1, width - safe.left - safe.right - 8))
      const left = MathUtils.clamp(-panelWidth / 2, 4 - roomLeft, roomRight - panelWidth - 4)
      wheel.style.setProperty('--readout-width', panelWidth + 'px')
      wheel.style.setProperty('--readout-x', left + 'px')
    }
  }

  closeWheel(): void {
    if (!this.wheelTarget) return
    this.wheelTarget = null
    this.handlers.wheel(null)
    this.invalidate()
  }

  viewWheel(): void {
    if (this.wheelTarget) this.viewBody(this.wheelTarget)
  }

  private readonly onKey = (event: KeyboardEvent): void => {
    if (!this.visible || event.defaultPrevented || event.key !== 'Escape') return
    if (event.target instanceof HTMLElement && event.target.closest('input, textarea, [contenteditable="true"], [role="dialog"]')) return
    if (this.system) this.exitSystemView()
    else this.closeWheel()
  }

  // =============== 外部镜头句柄 ===============
  // 说明：允许页面在换种子的同一轮更新中调用聚焦，索引不存在时保留原机位。
  /** 属性同步只改变本地视图，轮盘与命令式调用另行通知页面，防止事件回送。 */
  syncInspection(index: number | null): void {
    if (index === this.requestedSystem) return
    this.requestedSystem = index
    this.pendingPlanet = this.pendingFocus = null
    this.closeWheel()
    this.invalidate()
  }

  enterSystemView(index: number): void {
    this.closeWheel()
    if (this.requestedSystem !== index) {
      this.syncInspection(index)
      this.handlers.inspect(index)
    } else if (this.system) this.orbit.frameSystem(this.system)
    this.invalidate()
  }

  exitSystemView(): void {
    if (this.requestedSystem !== null) {
      this.syncInspection(null)
      this.handlers.inspect(null)
    }
    this.closeWheel()
    this.orbit.reset()
    this.invalidate()
  }

  resetView(): void {
    this.pendingFocus = this.pendingPlanet = null
    this.exitSystemView()
  }

  focusPlanet(starIndex: number, planetIndex: number): void {
    this.enterSystemView(starIndex)
    this.pendingPlanet = planetIndex
    this.invalidate()
  }

  focusStar(index: number): void {
    // 等待本轮 Vue 属性提交与新星表自动取景结束，再应用外部聚焦请求。
    if (this.requestedSystem !== null) this.exitSystemView()
    this.closeWheel()
    this.pendingFocus = index
    this.invalidate()
  }

  dispose(): void {
    if (this.disposed) return
    this.disposed = true
    cancelAnimationFrame(this.raf)
    this.events.abort()
    this.observer.disconnect()
    this.intersection.disconnect()
    this.controls.dispose()
    this.overlay.dispose()
    this.renderer?.dispose()
    this.renderer = null
  }
}
