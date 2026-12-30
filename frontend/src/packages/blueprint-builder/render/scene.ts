import * as T from 'three'
import {PlanetRig} from '../camera'
import {isArm, isBelt, isLab, researching, isPowerNode, modelKey} from '../catalog'
import {isGenerator, needsFuel} from '../generation'
import {CELL, clamp, world} from '../planet'
import {manufacturing} from '../production'
import type {Workshop} from '../store'
import {waitingForFeed} from '../throughput'
import type {CameraState, Change, Entity, PerformanceInfo, Settings} from '../types'
import type {VisualPick} from '../collision'
import {VisibleShells, frameBuilding, frameSelection} from './silhouette'
import {drawEntity} from './entities'
import {InstancePool} from './instances'
import {Detail, Hint, Motion, Unpowered, displayFlags, globalDisplay} from '../display'
import {badge, powerOverlay, powerPoint, drawOverlay, type Overlay} from './overlay'
import {prepareMechanism} from './mechanism'
import {Palette} from './palette'
import {MaterialMarkers} from './markers'
import {Overview} from './overview'
import {PowerWarnings, powerPulse} from './warnings'
import {PlanetSurface} from './surface'

// =============== 按需绘制与明细层级 ===============
// 静止时让出 RAF。镜头运动时只更新进出视野的实例，遮挡与可见性来自空间分桶。关闭页签解除事件并释放显存。
export class BuilderScene {
  readonly rig = new PlanetRig()
  private readonly renderer: T.WebGLRenderer
  private readonly scene = new T.Scene()
  private readonly planet: PlanetSurface
  private readonly art: Palette
  private animating = false
  private pulsing = false
  private pulseStart?: number
  private covered = false
  private wind = false
  private windAt = 0
  private overview = new Overview()
  private readonly warnings = new PowerWarnings(() => {
    // 大图分帧算完供需后，同步失电标记和正在工作的网格。
    this.overview.refreshPower()
    this.cull = this.labels = true
    this.invalidate()
  })
  private readonly markers = new MaterialMarkers(() => this.invalidate())
  private actors = new InstancePool()
  private readonly effects = new InstancePool()
  private readonly ghost = new InstancePool()
  private readonly observer: ResizeObserver
  private readonly frustum = new T.Frustum()
  private readonly visible = new Map<number, number>()
  private readonly shells = new VisibleShells()
  private awaiting?: {keys: Set<string>; revision: number; goal: CameraState; resume: () => void}
  readonly pickShell: VisualPick = (ray, limit, ignore) =>
    (this.overview.root.visible ? this.overview.shells : this.shells).pick(ray, limit, ignore)
  private readonly missing = new Map<string, Set<number>>()
  private readonly needModel = new Set<number>()
  private alive = true
  private disposed = false
  private dirty = true
  private cull = true
  private terrain = true
  private labels = true
  private updated = true
  private activeFrame = 0
  private idleTimer = 0
  private sharpTimer = 0
  private fullResolution = true
  private stamp = 0
  private statsAt = 0
  private frameMs = 16
  private stable = 0
  private travelling = false
  private movingBudget = 72000
  private meshCost = 0
  private width = 0
  private height = 0
  private pendingSize = false
  private sizeTimer = 0
  private ratio = 1
  private scale = 1
  private lastQuality = ''
  private overlay: Overlay = {mode: 'select', selection: new Set()}
  private disconnect: () => void
  dragging = false
  onMotion?: (dt: number) => boolean
  onCamera?: () => void
  onStats?: (stats: PerformanceInfo) => void
  onFailure?: (reason: string) => void
  constructor(
    private canvas: HTMLCanvasElement,
    private store: Workshop,
    private settings: Settings,
  ) {
    this.renderer = new T.WebGLRenderer({
      canvas,
      antialias: true,
      stencil: true,
      alpha: false,
      powerPreference: 'high-performance',
    })
    this.renderer.shadowMap.type = T.PCFShadowMap
    this.renderer.shadowMap.autoUpdate = false
    this.planet = new PlanetSurface(this.scene, this.renderer)
    this.art = new Palette(this.renderer, this.planet)
    this.art.variants.onSettled = () => this.refresh()
    this.scene.add(this.overview.root, this.markers.points, this.actors.root, this.ghost.root, this.effects.root)
    this.disconnect = this.art.library.onSettled((key) => {
      if (this.disposed) return
      prepareMechanism(this.art.library.get(key))
      const pending = this.awaiting
      if (pending && pending.keys.delete(key) && !pending.keys.size) {
        this.awaiting = undefined
        // 只在所有相关模型到齐后调整一次。用户移动视角、切图或改动几何时，迟到的任务不得接管相机。
        const keys = Object.keys(pending.goal) as (keyof CameraState)[]
        if (
          this.store.geometryRevision === pending.revision &&
          keys.every((k) => pending.goal[k] === this.rig.goal[k])
        ) {
          pending.resume()
          this.onCamera?.()
        }
      }
      for (const id of this.missing.get(key) ?? []) this.needModel.add(id)
      this.missing.delete(key)
      this.cull = this.updated = this.terrain = true
      this.invalidate()
    })
    // 初始取景在首帧之前会用到画幅。浏览器窗口和盒子内分栏分别通过 resize 与布局观察更新。
    this.measure()
    this.observer = new ResizeObserver(this.resize)
    this.observer.observe(canvas)
    window.addEventListener('resize', this.resize)
    this.resize()
    canvas.addEventListener('webglcontextlost', this.lost)
    canvas.addEventListener('webglcontextrestored', this.restored)
    document.addEventListener('visibilitychange', this.visibility)
  }
  /** 等待当前取景的模型、视角与绘制缓冲区完成更新。设备循环动画不影响就绪条件。 */
  settle(timeout = 15000): Promise<void> {
    return new Promise((resolve, reject) => {
      let frame = 0
      const finish = (error?: Error) => {
        window.cancelAnimationFrame(frame)
        window.clearTimeout(timer)
        if (error) reject(error)
        else resolve()
      }
      const timer = window.setTimeout(
        () => finish(Object.assign(Error('等待画面就绪超时'), {code: 'TIMEOUT'})),
        timeout,
      )
      const check = () => {
        if (this.disposed || !this.alive || document.hidden) return finish(Error('请先显示编辑器'))
        if (this.renderer.getContext().isContextLost()) return finish(Error('请等待画布恢复'))
        if (
          !this.cull &&
          !this.updated &&
          !this.pendingSize &&
          !this.sizeTimer &&
          !this.travelling &&
          this.fullResolution &&
          !this.awaiting &&
          !this.missing.size
        )
          return finish()
        frame = window.requestAnimationFrame(check)
      }
      // 宿主可在改完 iframe 尺寸的同一帧查询，早于 ResizeObserver。重读画幅并等待延迟的清晰帧。
      this.pendingSize = true
      this.refresh()
      frame = window.requestAnimationFrame(check)
    })
  }
  /** 仅在用户拍摄时补绘一次，避免常开 preserveDrawingBuffer。PNG 不含面板和施工预览。 */
  async capture(): Promise<Blob> {
    if (this.renderer.getContext().isContextLost()) throw Error('请等待画布恢复后拍摄')
    const before = this.ghost.root.visible
    try {
      this.ghost.root.visible = false
      this.applySize(true)
      this.renderer.render(this.scene, this.rig.camera)
      return new Promise((resolve, reject) =>
        this.canvas.toBlob((blob) => (blob ? resolve(blob) : reject(Error('无法导出当前视图'))), 'image/png'),
      )
    } finally {
      this.ghost.root.visible = before
      this.invalidate()
    }
  }
  fit(n: Entity, instant = false): void {
    this.awaiting = undefined
    if (isBelt(n) || isArm(n)) return
    const subject = modelKey(n)
    if (!subject) return
    const layers = []
    for (const node of this.store.column(n)) {
      const key = modelKey(node)
      if (!key) continue
      const entry = this.art.library.get(key)
      if (entry.status === 'loading') {
        this.awaiting = {
          keys: new Set([key]),
          revision: this.store.geometryRevision,
          goal: {...this.rig.goal},
          resume: () => this.fit(n, instant),
        }
        return
      }
      if (entry.geometry) layers.push({node, entry})
    }
    const {aspect, fov} = this.rig.camera
    const fit = frameBuilding(n, this.art.library.get(subject), aspect, fov, layers)
    if (fit) this.rig.set(fit, instant)
  }
  /** 仅在主动聚焦或打开无镜头的原生图纸时使用。每种原型只发起一次加载。 */
  fitGroup(nodes: readonly Entity[], instant = false): void {
    this.awaiting = undefined
    if (!nodes.length || this.rig.goal.distance >= 300) return
    const library = this.art.library
    const keys = new Set<string>()
    for (const n of nodes)
      if (!isBelt(n) && !isArm(n)) {
        const key = modelKey(n)
        if (key) keys.add(key)
      }
    for (const key of keys) if (library.get(key).status !== 'loading') keys.delete(key)
    const apply = (now = instant) => {
      const {aspect, fov} = this.rig.camera
      const fit = frameSelection(nodes, (k) => library.peek(k), this.rig.goal, aspect, fov)
      if (fit) this.rig.set(fit, now)
    }
    if (keys.size)
      this.awaiting = {keys, revision: this.store.geometryRevision, goal: {...this.rig.goal}, resume: apply}
    else apply(instant)
  }
  private lost = (event: Event): void => {
    event.preventDefault()
    this.cancel()
    // 三维库在 restored 事件中重建内部状态。先在原上下文失效期间释放旧缓冲，
    // 否则它们的销毁回调会在新上下文中删除失效的句柄。
    this.planet.releaseGpu()
    this.art.library.releaseGpu()
    // 常规模型、星球与图标会复用 CPU 数据。清除上个上下文登记的 GPU 资源，恢复时由渲染器重新上传。
    this.scene.traverse((obj) => {
      if (obj instanceof T.DirectionalLight && obj.shadow.map) {
        obj.shadow.dispose()
        obj.shadow.map = null
      }
      if (!(obj instanceof T.Mesh || obj instanceof T.Points || obj instanceof T.Line)) return
      if (obj instanceof T.InstancedMesh) obj.dispose()
      obj.geometry.dispose()
      for (const mat of Array.isArray(obj.material) ? obj.material : [obj.material]) {
        for (const entry of Object.values(mat)) if (entry instanceof T.Texture) entry.dispose()
        if (mat instanceof T.ShaderMaterial)
          for (const u of Object.values(mat.uniforms)) if (u.value instanceof T.Texture) u.value.dispose()
        mat.dispose()
      }
    })
    this.overview.dispose()
    this.actors.dispose()
    this.art.variants.clearSheets()
    this.art.towers.reset()
    this.visible.clear()
    this.shells.clear()
    this.onFailure?.('显卡上下文已中断，工程仍保留。等待浏览器恢复绘制')
  }
  private restored = (): void => {
    this.overview = new Overview()
    this.actors = new InstancePool()
    this.scene.add(this.overview.root, this.actors.root)
    this.refresh()
  }
  private visibility = (): void => {
    if (document.hidden) this.cancel()
    else if (this.alive) this.activate(true)
  }
  // =============== 画幅与绘图缓冲区 ===============
  // ResizeObserver 可以在本帧绘制结束后触发。此处只排队，不改画布像素，防止浏览器合成一张空图。
  private resize = (): void => {
    this.pendingSize = true
    this.invalidate()
  }
  private measure(): boolean {
    const w = this.canvas.clientWidth,
      h = this.canvas.clientHeight
    if (!w || !h || (w === this.width && h === this.height)) return false
    this.width = w
    this.height = h
    this.rig.resize(w, h)
    const line = clamp(h / 560, 1.15, 2.3)
    this.art.outlineSize.set((2 * line) / w, (2 * line) / h)
    this.cull = this.updated = true
    return true
  }
  private applySize(capture = false): boolean {
    if (!this.pendingSize && !capture) return false
    this.pendingSize = false
    const changed = this.measure()
    const w = this.width,
      h = this.height
    if (!w || !h) return false
    const mode = this.settings.quality
    const budget = mode === 'high' ? 4200000 : mode === 'auto' ? 2300000 : 1050000
    const scale = mode === 'auto' && !this.fullResolution ? this.scale : 1
    const ratio = clamp(Math.min(window.devicePixelRatio || 1, Math.sqrt(budget / (w * h))) * scale, 0.57, 2)
    const width = Math.floor(w * ratio),
      height = Math.floor(h * ratio)
    const resizing = changed || !!this.sizeTimer
    window.clearTimeout(this.sizeTimer)
    this.sizeTimer = 0
    // 拖动时继续按新画幅绘制和拾取。小幅变化复用原缓冲区，偏差超过 1/8、停稳或拍摄时更新分辨率。
    const same = this.canvas.width === width && this.canvas.height === height
    if (
      !same &&
      resizing &&
      !capture &&
      this.lastQuality === mode &&
      Math.abs(this.canvas.width - width) <= width / 8 &&
      Math.abs(this.canvas.height - height) <= height / 8
    ) {
      this.ratio = this.canvas.height / h
      this.sizeTimer = window.setTimeout(() => {
        this.sizeTimer = 0
        this.resize()
      }, 100)
    } else {
      if (!same || this.renderer.getPixelRatio() !== ratio) {
        this.renderer.setDrawingBufferSize(w, h, ratio)
        // Three 设置画幅时视口四舍五入，画布和阴影绘制返回主屏时却向下取整。
        // 立即按主屏规则对齐，避免分数像素比下网格随阴影刷新来回偏移一像素。
        this.renderer.setRenderTarget(null)
      }
      this.ratio = ratio
    }
    this.lastQuality = mode
    this.labels = !this.overview.root.visible
    return changed
  }
  refresh(): void {
    this.cull = this.labels = this.updated = this.terrain = true
    this.invalidate()
  }
  activate(active: boolean): void {
    this.alive = active
    if (active) {
      this.pendingSize = true
      this.refresh()
    } else this.cancel()
  }
  private cancel(): void {
    if (this.warnings.stop()) this.overview.refreshPower()
    window.cancelAnimationFrame(this.activeFrame)
    window.clearTimeout(this.idleTimer)
    window.clearTimeout(this.sharpTimer)
    window.clearTimeout(this.sizeTimer)
    this.sizeTimer = 0
    this.fullResolution = true
    this.travelling = false
    this.activeFrame = this.idleTimer = this.sharpTimer = this.stamp = 0
  }
  private schedule(): void {
    if (
      !this.alive ||
      this.disposed ||
      document.hidden ||
      this.activeFrame ||
      this.renderer.getContext().isContextLost()
    )
      return
    if (this.idleTimer) window.clearTimeout(this.idleTimer)
    this.idleTimer = 0
    this.activeFrame = window.requestAnimationFrame(this.loop)
  }
  /** 文件和统计等模态窗口挡住场景时暂停运转，保留对定位、设置改动和资源就绪的响应。 */
  cover(active: boolean): void {
    if (this.covered === active) return
    this.covered = active
    this.stamp = 0
    this.invalidate()
  }
  requestInput(): void {
    this.schedule()
  }
  invalidate(): void {
    this.dirty = true
    this.schedule()
  }
  private previewPower = false
  private connecting = false
  preview(o: Overlay): void {
    const power = o.mode === 'place' && !!o.parts?.length && isPowerNode(o.parts[0].item)
    if (power !== this.previewPower) {
      this.previewPower = power
      this.labels = true
    }
    // 接驳时缩小缺电和配方标记。只有切换工具才重建警报层，移动鼠标只刷新施工预览。
    const connecting = o.mode === 'arm' || o.mode === 'belt'
    if (this.connecting !== connecting) {
      this.connecting = connecting
      this.labels = true
    }
    this.overlay = o
    this.updated = true
    this.invalidate()
  }
  change(event: Change): void {
    if (!event.displayOnly && this.warnings.stop()) this.cull = true
    if (this.overview.root.visible) this.cull = this.terrain = true
    if (!event.touched.size) {
      // 参数更新不改空间索引。仅当显示状态、启停和生产状态变化时才需要重新分配可见批次。
      if (!this.cull) {
        const enabled = globalDisplay(this.settings)
        this.cull = event.after.some((n, i) => {
          // 电源可能在画布之外。燃料和发电计划变化也会影响当前视野内的用电设备。
          if (!event.displayOnly && isPowerNode(n.item)) return true
          const lod = this.visible.get(n.id)
          return lod != null && displayFlags(n, enabled, lod & 3) !== displayFlags(event.before[i], enabled, lod & 3)
        })
      }
      this.labels = this.updated = true
      this.invalidate()
      return
    }
    for (const n of event.after) if (n.item === 2202) this.art.towers.place(n)
    for (const id of event.touched) {
      this.art.towers.remove(id)
      this.actors.remove(id)
      this.shells.remove(id)
      this.visible.delete(id)
      this.needModel.delete(id)
    }
    this.refresh()
  }
  reset(w: Workshop): void {
    this.warnings.stop()
    this.store = w
    this.awaiting = undefined
    this.shells.clear()
    this.overview.reset()
    this.art.towers.reset()
    this.visible.clear()
    this.missing.clear()
    this.needModel.clear()
    this.actors.clear()
    this.refresh()
  }
  private sync(time: number): void {
    this.pulsing = this.animating = this.wind = false
    // M 的首帧已越过中景。直接复用航程两端的实例，避免为只经过一两帧的机型烘焙整套图集。
    const distance = this.rig.current.distance
    const transit = this.travelling && distance > 115 && (this.rig.goal.distance > 300 || this.overview.root.visible)
    const overview = this.rig.globe || transit
    this.actors.root.visible = !overview
    this.effects.root.visible = !overview
    if (this.overview.root.visible !== overview) this.updated = this.terrain = true
    this.overview.root.visible = overview
    if (overview) {
      if (this.art.towers.animating)
        for (const id of this.visible.keys()) if (this.art.towers.get(id)) this.needModel.add(id)
      this.art.towers.reset()
      this.markers.begin()
      this.overview.show(this.store, this.art, this.settings, this.warnings)
      this.cull = this.labels = false
      return
    }
    const camera = this.rig.camera
    const matrix = new T.Matrix4().multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse)
    this.frustum.setFromProjectionMatrix(matrix)
    const entries = this.store.spatial.visible(this.frustum, camera.position)
    const ids = new Set<number>()
    const enabled = globalDisplay(this.settings)
    // 带面相距数十像素时仍可看到纹路。全球视角和密集远景统一静止，避免无意义地唤醒 GPU。
    const flags = distance < 118 && entries.length <= 3600 ? enabled : enabled & ~Motion
    const high = this.settings.quality === 'high'
    const fast = this.settings.quality === 'fast'
    const small = entries.length < 256 && !fast
    const far = (!small && distance > (high ? 290 : 195)) || entries.length > 15000
    // 异步装入多种模型时不反复构建高精度塔体。一次加载完成或镜头停稳后再提升远景中大型设施的细节。
    const restoreTowers = !this.travelling && !fast && !this.missing.size
    const medium = distance > (high ? 150 : fast ? 62 : 105) || entries.length > (high ? 4000 : 1900)
    // 复杂车间优先为镜头中心保留完整网格。用固定分带替代全场排序，避免移动一格引发大范围重排。
    const detailLimit = this.travelling
      ? fast
        ? 44000
        : high
          ? 490000
          : this.movingBudget
      : fast
        ? 145000
        : high
          ? 1850000
          : 490000
    const origin = world(this.rig.center)
    const buckets = Array.from({length: 9}, () => [] as typeof entries)
    if (entries.length > 70) {
      const band = distance * distance * 0.07
      for (const entry of entries) {
        const i =
          isBelt(entry.node) || isArm(entry.node)
            ? 8
            : Math.min(7, Math.floor(entry.center.distanceToSquared(origin) / band))
        buckets[i].push(entry)
      }
    } else buckets[0] = entries
    let triangles = 0
    for (const bucket of buckets)
      for (const {node: n, center} of bucket) {
        const id = n.id
        ids.add(id)
        const key = isBelt(n) ? '' : modelKey(n)
        let lod = far ? 2 : medium ? 1 : 0
        if (key && (lod === 0 || !isArm(n))) {
          const entry = this.art.library.get(key)
          if (entry.status === 'loading') {
            let set = this.missing.get(key)
            if (!set) this.missing.set(key, (set = new Set()))
            set.add(id)
          }
          if (entry.geometry) {
            const faces = (entry.geometry.index?.count ?? entry.geometry.getAttribute('position').count) / 3
            const arm = isArm(n)
            const d2 = center.distanceToSquared(camera.position)
            const large = !arm && (entry.geometry.boundingSphere?.radius ?? 0) > 7
            if (lod === 2 && large && restoreTowers) lod = 1
            if (lod === 0 && (triangles > detailLimit * 0.46 || d2 > 145 ** 2)) lod = 1
            if (lod === 1 && !small && !large && !high && this.travelling && d2 > 135 ** 2) lod = 2
            if (lod === 1 && !arm) {
              const simple = this.art.variants.simplified(entry)
              const amount = simple?.triangles ?? faces
              if ((!small && !large && d2 > 210 ** 2) || triangles + amount > detailLimit) lod = 2
              else {
                if (!simple) lod = 0
                triangles += amount
              }
            } else if (lod === 0) triangles += faces
          }
        }
        let style = displayFlags(n, flags, lod)
        // 传送带无需供电。用电设备未接电或电网完全失去电源时停转并关掉工作灯。
        // 部分供电仍保留动作，不改建筑显示偏好。不依赖用户是否打开了缺电图标。
        if (n.item === 2202) {
          // 即使关闭灯光和动画，通电后的机械姿态仍须正确。中远景沿用简化模型。
          const entry = this.art.library.peek(key)
          if (!lod && entry?.geometry) {
            const pose = this.art.towers.get(id)
            const live = this.warnings.energized(n, this.store)
            if (!this.art.towers.sync(n, entry, live, !!(style & Motion), time)) style |= Unpowered
            // 收拢和展开初期都没有灯光，显示位相同仍须切换活动网格。
            if (pose !== this.art.towers.get(id)) {
              this.needModel.add(id)
              if (this.overlay.mode === 'remove') this.updated = true
            }
          } else this.art.towers.remove(id)
          // 只在合拢和展开之间唤醒渲染。
          style &= ~Motion
        } else if (
          !lod &&
          !isBelt(n) &&
          style & (Motion | Detail) &&
          (n.item === 2201 ? !this.warnings.energized(n, this.store) : this.warnings.forNode(n, this.store) === 'power')
        )
          style = (style & ~Motion) | Unpowered
        // 实录 72 秒已有一组燃料，未带负荷时仍无核心。只在实际带载后点亮。
        if (n.item === 2210 && lod < 2 && this.warnings.inactiveStar(n, this.store))
          style = (style & ~Motion) | Unpowered
        const variant = (style << 2) | lod
        if (style & Motion) {
          this.animating = true
          if ((n.item === 2201 || n.item === 2203 || n.item === 2210) && style & Detail) this.wind = true
        }
        if (variant === this.visible.get(id) && !this.needModel.has(id)) continue
        this.actors.remove(id)
        this.shells.remove(id)
        if (key && lod < 2 && !isArm(n)) {
          const entry = this.art.library.peek(key)
          if (entry?.geometry) {
            const bounds = entry.geometry.boundingSphere
            if (bounds && bounds.radius >= 4)
              this.store.spatial.expandView(id, (bounds.center.length() + bounds.radius) * CELL)
            this.shells.add(n, n.item === 2202 ? (this.art.towers.get(n.id) ?? entry) : entry)
          }
        }
        this.visible.set(id, variant)
        if (this.overlay.selection.has(id) || this.overlay.hover?.id === id) this.updated = true
        drawEntity(this.actors, this.art, n, this.store.nodes, lod, undefined, this.store.reverse.get(id), style)
        this.terrain = true
      }
    for (const id of this.visible.keys())
      if (!ids.has(id)) {
        this.art.towers.remove(id)
        this.actors.remove(id)
        this.shells.remove(id)
        this.visible.delete(id)
      }
    this.needModel.clear()
    this.meshCost = triangles
    this.actors.flush()
    this.cull = false
    this.labels = true
  }
  private marks(): void {
    this.pulsing = false
    const pool = this.effects
    pool.clear()
    const power = this.settings.power || this.previewPower
    const tags = this.settings.labels && this.rig.current.distance < 78
    // 空载人造恒星即使关闭动画和增强也需要读取电网。待完成的检查由变更和场景退出统一取消。
    const products = this.settings.materials && this.rig.current.distance < 95
    this.markers.begin()
    if (power) powerOverlay(pool, this.art, this.store, this.frustum, this.rig.camera.position)
    if (tags || products)
      for (const id of this.visible.keys()) {
        const n = this.store.nodes.get(id)
        if (!n) continue
        if ((n.plan?.hidden ?? 0) & Hint) continue
        const hints = tags
        if (isBelt(n) || isArm(n)) {
          if (hints || products) this.markers.add(n, this.rig, products, this.art, this.store.nodes)
          continue
        }
        // 同一列共享配方和电网，只在能看见的最高一层标一次。若手动强调某一层，仍保留该层警报。
        let above: Entity | undefined
        if (isLab(n)) {
          above = this.store
            .neighbors(id)
            .find((o) => o.parent === id && isLab(o) && this.visible.has(o.id) && this.rig.screen(world(o)).visible)
        }
        if (above && !n.plan?.alarm && !((above.plan?.hidden ?? 0) & Hint)) continue
        const issue = hints ? this.warnings.forNode(n, this.store) : undefined
        if (power && hints && !n.parent) {
          if (isGenerator(n.item))
            powerPoint(pool, this.art, n, !needsFuel(n) && this.warnings.energized(n, this.store))
          else if (manufacturing(n.item) && !isLab(n)) powerPoint(pool, this.art, n, issue !== 'power')
        }
        if (products && !above) {
          const waiting = hints && !issue && waitingForFeed(this.store, n)
          this.markers.add(n, this.rig, true, this.art, this.store.nodes, waiting)
        }
        if (!hints) continue
        const recipeMissing = needsFuel(n) || (manufacturing(n.item) && !n.recipe && !researching(n))
        const maxSize = this.connecting ? (n.plan?.alarm ? 44 : 32) : 128
        const size = clamp(1.72 / this.rig.pixel, n.plan?.alarm ? 42 : 17, maxSize)
        if (issue) {
          const pulse =
            !this.connecting && issue === 'power' && this.settings.animations && !((n.plan?.hidden ?? 0) & Motion)
          if (badge(pool, this.art, this.rig, n, issue, size, pulse)) this.pulsing = true
        } else if (recipeMissing) badge(pool, this.art, this.rig, n, 'warning', size)
      }
    this.markers.flush(this.ratio)
    pool.flush()
    this.labels = false
  }
  // 自适应画质仅在持续慢帧时缩小移动中的全精度范围，停稳后仍使用原有面数和像素比。
  private travelBudget(): number {
    return this.frameMs > 41 ? 16000 : this.frameMs > 28 ? 30000 : this.frameMs > 18 ? 54000 : 98000
  }
  private loop = (time: number): void => {
    this.activeFrame = 0
    if (!this.alive || this.disposed || document.hidden) return
    const elapsed = time - this.stamp
    const dt = this.stamp ? clamp(elapsed / 1000, 0.001, 0.07) : 1 / 60
    this.stamp = time
    const moving = !!this.onMotion?.(dt)
    const camera = this.rig.step(dt, this.dragging)
    if (camera !== this.travelling) {
      this.travelling = camera
      // 只在运动期间降低像素比。镜头停稳后重画一帧清晰图，保留已学习的运动预算，避免静止时长期发糊。
      window.clearTimeout(this.sharpTimer)
      if (camera) {
        if (this.fullResolution) {
          this.fullResolution = false
          if (this.settings.quality === 'auto' && this.scale < 1) this.pendingSize = true
        }
      } else if (this.settings.quality === 'auto' && this.scale < 1) {
        this.sharpTimer = window.setTimeout(() => {
          if (!this.travelling && this.alive && !this.disposed && !document.hidden) {
            this.fullResolution = true
            this.resize()
          }
        }, 180)
      } else this.fullResolution = true
      this.movingBudget = this.travelBudget()
      this.cull = this.updated = this.dirty = true
    }
    if (camera) this.cull = this.updated = this.dirty = true
    if (this.lastQuality !== this.settings.quality) {
      this.scale = 1
      this.pendingSize = this.dirty = true
    }
    const resized = this.applySize()
    if (camera || resized) this.onCamera?.()
    const towers = this.art.towers
    if (towers.animating && !this.covered) {
      towers.tick(time, this.needModel)
      if (this.needModel.size) this.dirty = this.cull = this.updated = true
    }
    if (this.cull) this.sync(time)
    const playing = (this.animating || towers.animating) && !this.covered
    if (playing && this.animating) this.art.tick(dt)
    if (this.dirty) {
      if (this.labels) this.marks()
      if (this.updated)
        drawOverlay(
          this.ghost,
          this.art,
          this.rig,
          this.store,
          this.overlay,
          this.overview.root.visible ? undefined : this.visible,
        )
      this.updated = false
      const light = this.planet.update(this.rig.center, this.rig.camera, this.settings, this.overlay.mode)
      const high = this.settings.quality === 'high'
      const shadows =
        this.settings.enhancements &&
        this.settings.quality !== 'fast' &&
        (this.overview.root.visible
          ? this.settings.landscape && this.overview.casts
          : this.visible.size < 2000 &&
            (this.rig.current.distance < 100 || (this.settings.landscape && this.meshCost > 0)) &&
            (high ||
              (this.meshCost < (this.travelling ? 52000 : 170000) &&
                this.visible.size < (this.travelling ? 150 : 560))))
      this.planet.setShadows(shadows, this.terrain || light)
      this.terrain = false
    }
    // 图标缩放只改一个 uniform。背景静止时不逐帧刷新，暂停和关闭提示后不留计时器。
    let pulseDelay = 0,
      changed = false
    if (this.pulsing && !this.covered) {
      this.pulseStart ??= time - 80
      const {scale, delay} = powerPulse(time - this.pulseStart)
      changed = this.art.powerScale.value !== scale
      this.art.powerScale.value = scale
      pulseDelay = delay
    } else this.pulseStart = undefined
    if (this.dirty || playing || changed) {
      if (playing && (this.wind || towers.animating) && this.renderer.shadowMap.enabled && time - this.windAt >= 60) {
        this.windAt = time
        this.renderer.shadowMap.needsUpdate = true
      }
      this.dirty = false
      this.renderer.render(this.scene, this.rig.camera)
      if (elapsed > 1 && elapsed < 500 && camera) this.frameMs = this.frameMs * 0.89 + elapsed * 0.11
      if (this.settings.stats && time - this.statsAt > 270) {
        const {calls, triangles} = this.renderer.info.render
        this.onStats?.({
          calls,
          triangles,
          visible: this.rig.globe ? this.store.nodes.size : this.visible.size,
          frameMs: this.frameMs,
          ratio: this.ratio,
        })
        this.statsAt = time
      }
      if (camera && this.settings.quality === 'auto' && this.frameMs > 30) this.movingBudget = this.travelBudget()
      if (camera && this.settings.quality === 'auto' && ++this.stable > (this.frameMs > 30 ? 5 : 17)) {
        this.movingBudget = this.travelBudget()
        const scale = clamp(
          this.scale + (this.frameMs > 38 ? -0.21 : this.frameMs > 25 ? -0.11 : this.frameMs < 17.7 ? 0.08 : 0),
          0.61,
          1,
        )
        if (Math.abs(scale - this.scale) > 0.02) {
          this.scale = scale
          this.resize()
        }
        this.stable = 0
      }
    }
    if (camera || moving || (playing && this.settings.quality === 'high')) this.schedule()
    else if (playing) {
      // 停止操作后只更新材质的共享时钟。输入会取消本次延时，在下个浏览器帧立即响应。
      const delay = this.settings.quality === 'fast' ? 42 : 28
      this.idleTimer = window.setTimeout(() => this.schedule(), Math.max(0, delay - (performance.now() - time)))
    } else {
      this.stamp = 0
      if (pulseDelay) this.idleTimer = window.setTimeout(() => this.schedule(), pulseDelay)
    }
  }
  dispose(): void {
    this.disposed = true
    this.cancel()
    this.disconnect()
    this.observer.disconnect()
    window.removeEventListener('resize', this.resize)
    this.canvas.removeEventListener('webglcontextlost', this.lost)
    this.canvas.removeEventListener('webglcontextrestored', this.restored)
    document.removeEventListener('visibilitychange', this.visibility)
    for (const pool of [this.actors, this.ghost, this.effects]) pool.dispose()
    this.shells.clear()
    this.markers.dispose()
    this.overview.dispose()
    this.planet.dispose()
    this.art.dispose()
    this.renderer.dispose()
  }
}
