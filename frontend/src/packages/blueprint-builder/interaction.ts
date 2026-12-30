import {family, grade, groups, info, isBelt, isPowerNode, label, levelLimit, modelIds} from './catalog'
import {bounds, clamp, DEG, distance, LAYER, mod, point, snap, world} from './planet'
import {boxSelection, type Cursor, type Hit, pick, type Rect, rectangle, targets} from './picking'
import {
  copySelection,
  copySettings,
  join,
  keepOffsets,
  placement,
  type Proposal,
  transformed,
  upgrade,
} from './placement'
import {armSlot, endpoint, sprayFeed, stackedPorts} from './connections'
import {sorterReach} from './sorter-reach'
import {attachedSorters} from './sorter-pattern'
import {TransferCheck, type Stamp, type TransferState} from './relocation'
import {nominal, recipeOf, trips} from './production'
import {powerGrid} from './power'
import {guidedRoute, upstream} from './routes'
import type {BuilderScene} from './render/scene'
import type {Overlay} from './render/overlay'
import type {Workshop} from './store'
import type {BuildMode, CameraState, Entity, RoutePoint, Settings, Site, Slot, Tool} from './types'

// =============== 编辑意图与键鼠输入 ===============
// 将命中、预览和确认拆开。每帧最多对最后一个移动位置重算，松开按键时强制处理最后一次输入。
// 面板和存档通过事件接入，避免把包含三维对象和大数组的场景变成深响应式数据。
export const defaultTool = (): Tool => ({
  mode: 'select',
  item: 0,
  yaw: 0,
  variant: 0,
  spacing: 0,
  level: 0,
  tilt: 0,
  path: 0,
  late: false,
  scope: 'single',
  size: 5,
  grade: 1,
  include: {building: true, belt: true, arm: true},
  filter: 0,
})
export interface Hud {
  group: number
  selected: Set<number>
  hover?: Entity
  hint: string
  detail: string
  bad: boolean
  pin?: Site
  pointer?: Cursor
  rect?: Rect
  camera: CameraState
  anchor?: RoutePoint
  first?: Slot
  portFocus?: {id: number; slot: number}
  contact?: {first?: Slot; target?: Slot; reversed: boolean}
  gradeNotice?: {x: number; y: number; delta: number; key: number}
  beltHeight?: {from: number; to: number; slope: number}
  sorter?: {
    direction: '输入' | '输出' | '桥接' | '无连接'
    angle: number
    x: number
    y: number
    speed: number
    source: number
    filter: number
    options: number[]
  }
}
export interface Actions {
  message: (message: string, error?: boolean) => void
  inspect: (n?: Entity) => void
  inspected?: () => number
  command: (id: string) => void
  cancel: () => boolean
  blocked: () => boolean
  /** 桌面宿主外层弹窗、菜单或引导处于激活状态时，整体让出包括 Esc 与 Ctrl+S 在内的全部快捷键。 */
  overlayBlocked?: () => boolean
}
interface Gesture {
  origin: Cursor
  previous: Cursor
  base: Hit
  kind: 'orbit' | 'pan' | 'click' | 'box'
  dragged: boolean
  button: number
  id: number
}
const noSelection: ReadonlySet<number> = new Set<number>()
const pathKind = ['先沿纬线', '先沿经线', '自由斜线']
const modeOf = (n: number): BuildMode => (n >= 2001 && n <= 2003 ? 'belt' : n >= 2011 && n <= 2014 ? 'arm' : 'place')
const changed = (a: Cursor, b: Cursor) => Math.hypot(a.x - b.x, a.y - b.y)
const insideForm = (e: KeyboardEvent): boolean =>
  e.target instanceof HTMLElement &&
  (e.target.isContentEditable || ['INPUT', 'SELECT', 'TEXTAREA'].includes(e.target.tagName))
const site = (p: Site): Site => point(p.x, p.y, p.h)
export class Interaction {
  private readonly transfer = new TransferCheck()
  private source?: Stamp
  private moving?: Stamp
  private copied?: Entity
  private draft?: Proposal
  private hit: Hit = {slots: []}
  private gesture?: Gesture
  private pointer?: Cursor
  private noticeId = 0
  private pending = false
  private lastPlan = ''
  private stroke?: Cursor
  private beltElevation?: number
  private keys = new Set<string>()
  private sweeping = new Map<number, Entity>()
  private enabled = false
  private lastFocus?: CameraState
  constructor(
    private canvas: HTMLCanvasElement,
    readonly scene: BuilderScene,
    private store: Workshop,
    readonly tool: Tool,
    readonly state: Hud,
    private settings: Settings,
    private actions: Actions,
  ) {
    scene.onMotion = (dt) => this.step(dt)
    scene.onCamera = () => {
      state.camera = {...scene.rig.current}
      if (this.pointer) this.preview(true)
    }
    this.activate(true)
  }
  get rig() {
    return this.scene.rig
  }
  get selection(): Entity[] {
    return [...this.state.selected].map((id) => this.store.nodes.get(id)).filter((n): n is Entity => !!n)
  }
  get current(): Entity | undefined {
    return this.state.hover ?? this.store.nodes.get(this.state.selected.values().next().value ?? 0)
  }
  setStore(next: Workshop): void {
    this.beltElevation = undefined
    this.state.portFocus = undefined
    this.store = next
    this.scene.reset(next)
    this.lastFocus = undefined
    this.mode('select')
    this.state.camera = {...this.rig.current}
    this.state.gradeNotice = undefined
    this.preview()
  }
  private hint(title: string, subtitle = '', bad = false): void {
    this.state.hint = title
    this.state.detail = subtitle
    this.state.bad = bad
  }
  select(ids: Iterable<number>, open = false): void {
    this.state.selected = new Set(ids)
    if (open) this.actions.inspect(this.selection[0])
    this.preview()
  }
  focus(nodes = this.selection, instant = false): void {
    const selected = nodes.length ? nodes : [...this.store.nodes.values()]
    this.rig.focus(selected, instant)
    if (this.rig.goal.distance < 300 && selected.some((n) => n.item === 2104 || n.item === 2103))
      this.rig.set(
        {
          elevation: 10,
          distance: Math.max(this.rig.goal.distance, selected.length === 1 ? 53 : 74),
          pitch: 35,
        },
        instant,
      )
    if (selected.length === 1) this.scene.fit(selected[0], instant)
    else if (!instant) this.scene.fitGroup(selected, instant)
    this.state.camera = {...this.rig.current}
    this.scene.refresh()
  }
  goTo(p: Site, distance = 26): void {
    this.rig.goto(p, distance, 55, p.h)
    this.scene.refresh()
  }
  globe(): void {
    if (this.rig.goal.distance < 300) {
      this.lastFocus = {...this.rig.goal}
      this.rig.overview()
    } else this.rig.set(this.lastFocus ?? {distance: 30, pitch: 54})
    this.scene.refresh()
  }
  mode(mode: BuildMode, item = 0, source?: Entity): void {
    this.transfer.cancel()
    const prev = this.tool
    const keepPath = mode === 'belt' && prev.mode === 'belt'
    const anchor = keepPath ? this.state.anchor : undefined
    const keepArm = mode === 'arm' && prev.mode === 'arm' && !source
    if (!keepPath && prev.mode === 'belt' && this.beltElevation != null) {
      this.rig.set({elevation: this.beltElevation})
      this.beltElevation = undefined
    }
    const preserveScope = [mode, prev.mode].every((m) => m === 'remove' || m === 'upgrade')
    const tool = defaultTool()
    if (preserveScope) Object.assign(tool, {scope: prev.scope, size: prev.size, include: prev.include})
    if (keepPath) Object.assign(tool, {level: prev.level, tilt: prev.tilt, path: prev.path, late: prev.late})
    if (keepArm) tool.filter = prev.filter
    if (source)
      Object.assign(tool, {
        source,
        yaw: source.yaw,
        variant: source.item === 2020 ? source.model - modelIds[2020] : 0,
        filter: source.filter,
      })
    Object.assign(this.tool, tool, {mode, item, source})
    if (!keepArm) {
      this.reverse = false
      this.quickFilter = undefined
      this.state.first = undefined
    }
    this.state.anchor = anchor
    this.state.gradeNotice = undefined
    this.state.rect = undefined
    this.gesture = undefined
    this.moving = undefined
    this.stroke = undefined
    this.sweeping.clear()
    this.scene.dragging = false
    this.state.selected = new Set()
    this.actions.inspect()
    this.preview()
  }
  part(item: number, source?: Entity): void {
    const index = groups.findIndex((g) => g.items.includes(item))
    if (index >= 0) this.state.group = index
    if (modelIds[item]) this.mode(modeOf(item), item, source)
  }
  category(index: number): void {
    this.mode('select')
    this.state.group = index
  }
  rotate(rev = false): void {
    const d = rev ? -1 : 1,
      t = this.tool
    if (t.mode === 'belt') t.path = mod(t.path + d, 3)
    else if (['place', 'paste', 'move'].includes(t.mode)) {
      const step = t.item === 2301 || t.item === 2316 ? 15 : 90
      t.yaw = mod(t.yaw + d * step, 360)
    } else if (t.mode === 'select' && this.selection.length) {
      const group = this.selection,
        center = group.length === 1 ? group[0] : snap(bounds(group).center)
      const p = transformed(this.store, group, center, center, d * 90, true)
      if (!p.error) this.commit(p)
      else this.actions.message(p.error, true)
    } else if (t.mode === 'arm') return this.reverseArm()
    this.preview()
  }
  // Tab 过滤只对这次取货端生效，R 切向后不能把副产物条件写进反向送料的分拣器。
  private quickFilter?: {source: number; id: number}
  setFilter(id: number): void {
    this.quickFilter = undefined
    this.tool.filter = id
    this.preview()
  }
  private reverse = false
  reverseArm(): void {
    this.reverse = !this.reverse
    this.actions.message(this.reverse ? '分拣方向已反转' : '使用起点取货')
    this.preview()
  }
  private stepFilter(step: number): void {
    // 只给多产物的实际取货设备提供快捷项。配方模式和仓库格数都不是物品 ID。
    const guide = this.state.sorter
    const choices = guide?.options
    if (!guide || !choices?.length) {
      this.actions.command('filter')
      return
    }
    const i = choices.indexOf(guide.filter)
    this.quickFilter = {source: guide.source, id: choices[mod((i < 0 ? 0 : i) + step, choices.length)]}
    this.preview()
  }
  variant(): void {
    const t = this.tool
    if (t.item === 2020) t.variant = mod(t.variant + 1, 3)
    else if (t.mode === 'place' && t.source && attachedSorters(this.store, t.source).length) {
      t.include.arm = !t.include.arm
      this.actions.message(t.include.arm ? '带上可接驳的分拣器' : '只复制建筑设置')
    } else if (t.mode === 'belt') t.late = !t.late
    else if (t.mode === 'arm') return this.stepFilter(1)
    this.preview()
  }
  clear(): void {
    if (this.transfer.locked) {
      this.transfer.cancel()
      this.actions.message('已取消本次落点')
      this.preview()
      return
    }
    this.gesture = undefined
    this.state.rect = undefined
    this.stroke = undefined
    this.sweeping.clear()
    this.scene.dragging = false
    if (this.actions.cancel()) return
    this.quickFilter = undefined
    if (this.state.first) this.state.first = undefined
    else if (this.state.anchor) this.state.anchor = undefined
    else if (this.tool.mode !== 'select' || this.state.selected.size) this.mode('select')
    else if (this.rig.globe) this.globe()
    else if (this.state.group >= 0) this.state.group = -1
    this.preview()
  }
  copy(move = false): void {
    const group = this.selection.length ? this.selection : this.current ? [this.current] : []
    if (!group.length) {
      this.mode('box')
      this.actions.message('拖动框选要复制的建筑')
      return
    }
    const nodes = move
      ? group
      : copySelection(
          this.store,
          group.map((n) => n.id),
        )
    if (!nodes.length) {
      this.source = undefined
      this.actions.message('请同时选择底座或接驳端点', true)
      return
    }
    const stamp = {
      nodes,
      keepOffsets: keepOffsets(nodes),
      anchor: nodes.length === 1 ? point(nodes[0].x, nodes[0].y) : snap(bounds(nodes).center),
    }
    if (!move) {
      this.source = stamp
      this.actions.message('已复制 ' + nodes.length + ' 个对象，按 Ctrl / ⌘ + V 粘贴')
    } else {
      this.mode('move')
      this.moving = stamp
      this.preview()
    }
  }
  paste(): void {
    if (!this.source) {
      this.actions.message('请先复制建筑或选区')
      return
    }
    this.mode('paste')
  }
  settingsCopy(n = this.current): void {
    if (!n) return
    this.copied = n
    this.actions.message('已复制' + label(n) + '设置')
  }
  settingsPaste(targets = this.state.hover ? [this.state.hover] : this.selection): void {
    const ref = this.copied
    if (!ref) {
      this.actions.message('请先复制建筑设置')
      return
    }
    const put = this.store
      .labColumns(targets)
      .map((n) => copySettings(ref, n, this.store))
      .filter((n): n is Entity => !!n)
    if (!put.length) {
      this.actions.message('没有兼容的目标建筑', true)
      return
    }
    this.store.commit({label: '粘贴设置', put, remove: []})
    this.actions.message('已更新 ' + put.length + ' 个对象')
    this.preview()
  }

  // =============== 经纬度精确建造 ===============
  // 经纬导航与鼠标使用同一套预检。底座与加装设备要求选中实体，不猜测目标。
  private request(target: Site, align: boolean) {
    const t = this.tool
    const stamp = t.mode === 'paste' ? this.source : t.mode === 'move' ? this.moving : undefined
    if (stamp)
      return {
        store: this.store,
        stamp,
        target,
        turn: t.yaw,
        move: t.mode === 'move',
        align: align && !stamp.keepOffsets,
      }
  }
  coordinatePlan(
    p: Site,
    align: boolean,
    check: TransferCheck,
    notify: (s: TransferState) => void,
  ): Proposal | undefined {
    const req = this.request(p, align)
    if (req) {
      const state = check.read(req, notify, false)
      if (!state.plan) notify(state)
      return state.plan
    }
    check.cancel()
    if (this.tool.mode === 'place') return placement(this.store, p, this.tool)
  }
  placeAt(p: Site, align: boolean, check: TransferCheck): boolean {
    const data = this.coordinatePlan(p, align, check, () => undefined)
    if (!data) return false
    const ids = this.commit(data)
    if (!ids.length) return false
    if (this.tool.mode === 'move') {
      this.mode('select')
      this.select(ids)
    }
    const placed = ids.map((id) => this.store.nodes.get(id)!).filter(Boolean)
    if (placed.length > 1) this.focus(placed)
    else {
      this.goTo(p)
      this.scene.fitGroup(placed)
    }
    return true
  }

  private transferStatus = (stage: TransferState): void => {
    if (
      !this.enabled ||
      this.actions.blocked() ||
      this.store !== stage.store ||
      this.store.revision !== stage.revision
    ) {
      this.transfer.cancel()
      return
    }
    if (!stage.plan) {
      this.hint(
        '检查碰撞　' + stage.progress + '%',
        stage.locked ? '已锁定落点　Esc 取消' : stage.stamp.nodes.length + ' 个对象　点击锁定落点',
      )
      return
    }
    if (stage.locked) {
      this.transfer.cancel()
      this.confirmTransfer(stage.plan)
    }
    this.preview()
  }
  private confirmTransfer(plan: Proposal): void {
    const ids = this.commit(plan)
    if (this.tool.mode === 'move' && ids.length) {
      this.mode('select')
      this.select(ids)
    }
  }

  // =============== 端口对照 ===============
  /** 只标记当前建筑的端口，防止旧窗口退出时清除新窗口的目标。 */
  highlightPort(id: number, slot?: number): void {
    if (slot == null ? this.state.portFocus?.id !== id : this.actions.inspected?.() !== id) return
    this.state.portFocus = slot == null ? undefined : {id, slot}
    this.preview()
  }

  // =============== 实时预览 ===============
  refresh(): void {
    this.transfer.cancel()
    // 跨窗口修改工程时，拖接的起点也不能继续引用旧模型。取消失效的手势，避免把抬起误判成新起点。
    const g = this.gesture
    if (this.tool.mode === 'arm' && g?.kind === 'click' && g.base.socket) {
      const {id, slot} = g.base.socket
      const owner = this.store.nodes.get(id)
      const current = owner && endpoint(owner, slot)
      if (current?.slot === slot && !this.store.occupied(id, slot)) g.base.socket = current
      else this.idle()
    }
    if (this.state.first) {
      // 宿主在两次点击之间可能移动、替换或删除设备。重取同一槽的空间位置，已被占用时释放锁定。
      const {id, slot} = this.state.first
      const owner = this.store.nodes.get(id)
      const current = owner && endpoint(owner, slot)
      this.state.first = current?.slot === slot && !this.store.occupied(id, slot) ? current : undefined
      if (!this.state.first) this.quickFilter = undefined
    }
    const attached = this.state.anchor?.port ?? this.state.anchor?.belt
    if (attached && !this.store.nodes.has(attached)) this.state.anchor = undefined
    if ([...this.state.selected].some((id) => !this.store.nodes.has(id))) {
      this.state.selected = new Set(this.selection.map((n) => n.id))
    }
    this.preview()
  }
  preview(continuous = false): void {
    this.pending = false
    const s = this.state,
      t = this.tool,
      w = this.store,
      c = this.pointer
    // 101.03–101.34 秒，光标离开建筑进入面板后机身恢复原色，框选仍保持高亮。
    const inspector = this.actions.inspected?.() ?? 0
    const inspecting = s.selected.size === 1 && s.selected.has(inspector)
    const view: Overlay = {mode: t.mode, selection: inspecting ? noSelection : s.selected}
    if (t.mode === 'select' && inspector) {
      view.inspected = w.nodes.get(inspector)
      if (this.state.portFocus?.id === inspector) view.portFocus = this.state.portFocus.slot
    }
    if (t.mode === 'belt') view.start = s.anchor
    if (t.mode === 'arm') {
      // 鼠标经过工具栏、切换过滤器或离开画布时只清除候选，保留已经点下的端点。
      view.arm = s.first
      view.reversed = this.reverse
    }
    if (this.transfer.locked && !this.actions.blocked()) return
    if (!c || this.actions.blocked()) {
      this.transfer.cancel()
      this.hit = {slots: []}
      this.draft = undefined
      this.lastPlan = ''
      this.hint('')
      s.hover = undefined
      s.pointer = undefined
      s.sorter = undefined
      s.contact = t.mode === 'arm' ? {first: view.arm, reversed: this.reverse} : undefined
      s.beltHeight = undefined
      s.pin = undefined
      this.scene.preview(view)
      return
    }
    const g = this.gesture
    const dragged = g?.dragged && g.kind === 'click'
    const first = s.first ?? (dragged ? g.base.socket : undefined)
    const reachable =
      t.mode === 'arm' && first && this.settings.labels && !this.rig.globe && !c.ctrl
        ? sorterReach(w, t.item, first, this.reverse)
        : undefined
    const hit = (this.hit = pick(this.rig, w, t, c, first, this.hit.socket, this.scene.pickShell, reachable))
    const {hover, point: p, socket, route} = hit
    s.hover = hover
    s.pointer = c
    s.pin = this.rig.globe && t.mode === 'select' ? (hover ?? p) : (p ?? hover)
    view.hover = hover
    view.point = p
    // 仅在连续移动且命中同一吸附点时复用上次方案。工具、设置、历史及确认动作总是主动刷新。
    const stable = t.mode === 'select' || t.mode === 'arm'
    const signature = [
      w.revision,
      t.mode,
      hover?.id,
      !!p,
      socket?.slot,
      stable ? '' : p?.x,
      stable ? '' : p?.y,
      p?.h,
      g?.kind,
      dragged,
      c.ctrl,
      c.shift,
      this.rig.globe,
      t.mode === 'arm' && s.sorter
        ? [
            this.rig.current.azimuth,
            this.rig.current.pitch,
            this.rig.current.distance,
            this.rig.current.x,
            this.rig.current.y,
          ].join(',')
        : '',
    ].join('/')
    if (!p || g?.kind === 'orbit' || g?.kind === 'pan') this.transfer.cancel()
    if (continuous && signature === this.lastPlan && g?.kind !== 'box') return
    this.lastPlan = signature
    s.contact = undefined
    s.sorter = undefined
    s.beltHeight = undefined
    this.draft = undefined
    this.hint('')
    if (this.rig.globe && t.mode === 'select') {
      if (hover && this.settings.tips) this.hint(label(hover) + '　#' + hover.id, '点击聚焦建筑')
    } else if (g?.kind === 'box' && g.dragged) {
      s.rect = rectangle(g.origin, c)
    } else if (t.mode === 'place' && p) {
      const start = dragged ? g.base.point : undefined
      const plan = placement(w, p, t, hover, start, c.shift || c.ctrl)
      this.draft = plan
      const count = plan.delta.put.length - (plan.links?.matched ?? 0)
      const building = plan.delta.put[0]
      if (building?.item === 2313 && !plan.error) view.supply = sprayFeed(building)?.point
      let electric = ''
      if (!start && !plan.error && building) {
        if (isPowerNode(t.item)) {
          const count = powerGrid(w).connections(building).length
          electric = count > 1 ? '　连通 ' + count + ' 个电网' : count ? '　可接电网' : '　独立电网'
        } else if (nominal(building) && !powerGrid(w).network(building)) electric = '　未覆盖供电'
      }
      const links = plan.links
        ? '　分拣器 ' + plan.links.matched + '/' + plan.links.expected
        : t.source && !t.include.arm
          ? '　不带分拣器'
          : ''
      this.hint(
        plan.error || (start ? '松开连续建造 (' + count + ')' : '点击鼠标建造'),
        info(t.item).name +
          (t.item === 2020 ? ' · 样式 ' + (t.variant + 1) : '') +
          (start ? '　间距 +' + t.spacing : '') +
          links +
          electric,
        !!plan.error,
      )
    } else if ((t.mode === 'paste' || t.mode === 'move') && p) {
      const req = this.request(p, !c.shift)
      if (req && g?.kind !== 'pan' && g?.kind !== 'orbit') {
        const stage = this.transfer.read(req, this.transferStatus)
        if (stage.plan) {
          this.draft = stage.plan
          this.hint(
            stage.plan.error || '点击确认' + (req.move ? '移动' : '粘贴'),
            req.stamp.nodes.length +
              ' 个对象　' +
              t.yaw +
              '°' +
              (c.shift ? '　保距' : req.stamp.keepOffsets ? '　锚点吸附，保持间距' : '　吸附'),
            !!stage.plan.error,
          )
        } else {
          view.parts = stage.preview
          view.pending = true
          this.transferStatus(stage)
        }
      }
    } else if (t.mode === 'belt') {
      view.slots = hit.slots
      view.socket = socket
      view.supply = hit.supply
      const twin = socket?.port && hit.slots.find((pin) => stackedPorts(socket, pin))
      const level = twin && socket ? (socket.h > twin.h ? '上层 ' : '下层 ') : ''
      const gate = socket?.port ? level + (socket.slot + 1) + ' 号口' : ''
      const a = s.anchor ?? (dragged ? g.base.route : undefined)
      view.start = a
      if (route && a && (distance(a, route) > 0.05 || route.port !== a.port)) {
        const plan = guidedRoute(w, a, route, t)
        this.draft = plan
        view.path = plan.path
        view.blocked = plan.blocked
        if (a.h || route.h) s.beltHeight = {from: a.h, to: route.h, slope: plan.slope}
        const head = a.belt && w.nodes.get(a.belt)
        view.reversed = !!head && upstream(w, head)
        const direction = gate
          ? gate + (view.reversed ? '输出' : '输入')
          : view.reversed
            ? '向上游延伸'
            : '点击鼠标建造'
        this.hint(
          plan.error || direction + ' (' + plan.path.length + ')',
          info(t.item).name +
            '　' +
            (plan.mode === t.path ? '' : '绕行 · ') +
            pathKind[plan.mode] +
            '　' +
            (t.late ? '后段升降' : '前段升降') +
            '　' +
            route.h +
            ' 层',
          !!plan.error,
        )
      } else {
        if (route) view.path = [route]
        const h = route?.h ?? t.level
        if (h) s.beltHeight = {from: h, to: h, slope: 0}
        const taken = socket && w.occupied(socket.id, socket.slot)
        this.hint(
          taken
            ? gate + '已占用'
            : a
              ? '选择下一个落点'
              : hit.supply && route === hit.supply
                ? '喷涂机供剂口'
                : route?.port
                  ? '从' + gate + '输出'
                  : route?.belt
                    ? hover && upstream(w, hover)
                      ? '从带头向上游延伸'
                      : hover?.output
                        ? '请选择传送带端点'
                        : '从已有带尾延伸'
                    : '选择起始位置',
          info(t.item).name + '　' + (route?.h ?? t.level) + ' 层',
          !!taken,
        )
      }
      if (socket?.port) {
        const owner = a?.port != null ? w.nodes.get(a.port) : undefined
        const firstPort = owner && a?.slot != null ? endpoint(owner, a.slot, true) : undefined
        s.contact = {first: firstPort, target: socket, reversed: !!view.reversed}
      }
    } else if (t.mode === 'arm') {
      const a = first
      view.arm = a
      view.reachable = reachable
      s.contact = {first: a, target: socket, reversed: this.reverse}
      view.slots = hit.slots
      view.socket = socket
      if (socket && a && socket.id !== a.id) {
        const start = this.reverse ? socket : a,
          end = this.reverse ? a : socket
        const src = w.nodes.get(start.id),
          dest = w.nodes.get(end.id)
        const out =
          src && !isBelt(src)
            ? recipeOf(src)
                ?.outputs.map((q) => q.id)
                .filter((id) => id > 0)
            : undefined
        const outputs = new Set(out)
        const options = outputs.size > 1 ? [0, ...outputs] : []
        const quick = this.quickFilter
        const filter = quick?.source === start.id && options.includes(quick.id) ? quick.id : t.filter
        const plan = join(w, t.item, start, end, filter)
        this.draft = plan
        const n = plan.delta.put[0]
        const p = this.rig.screen(world(armSlot(start, n.input!), 0.75)),
          q = this.rig.screen(world(armSlot(end, n.output!), 0.75))
        s.sorter = {
          direction: plan.error ? '无连接' : isBelt(src) ? (isBelt(dest) ? '桥接' : '输入') : '输出',
          angle: (Math.atan2(q.y - p.y, q.x - p.x) * 180) / Math.PI + 90,
          speed: trips(n),
          source: start.id,
          filter,
          options: plan.error ? [] : options,
          x: (q.x + p.x) / 2,
          y: (q.y + p.y) / 2,
        }
        const occupied = w.occupied(start.id, start.slot) ? start : w.occupied(end.id, end.slot) ? end : undefined
        this.hint(
          occupied ? occupied.slot + 1 + ' 号槽已占用' : plan.error || '点击鼠标建造',
          info(t.item).name + '　' + n.params[0] + ' 格' + (filter ? '　' + info(filter).name : ''),
          !!plan.error,
        )
      } else {
        const busy = socket && w.occupied(socket.id, socket.slot)
        const action = this.reverse ? '卸货' : '取货'
        const focus = socket && (socket.slot < 0 ? '传送带' + action + '点' : action + '口 ' + (socket.slot + 1))
        const hint = busy
          ? socket.slot + 1 + ' 号槽已占用'
          : a && socket && a.slot !== socket.slot
            ? '改用' + focus
            : a
              ? this.reverse
                ? '选择取货点'
                : '选择卸货点'
              : focus || '选择' + action + '点'
        this.hint(hint, info(t.item).name + (t.filter ? '　' + info(t.filter).name : ''), !!busy)
      }
    } else if (t.mode === 'remove' || t.mode === 'upgrade') {
      const op = t.mode === 'remove' ? '拆除' : t.grade === 1 ? '升级' : '降级'
      let items = targets(w, t, hit, c.shift)
      if (g?.kind === 'click') {
        // 在两帧之间插值取样，快速掠过狭窄设施时也能完整涂选。松手后只提交一次历史。
        const prev = this.stroke ?? g.origin
        const step = clamp(((t.scope === 'area' ? t.size : 1) * 0.51) / this.rig.pixel, 5, 50)
        const samples = Math.min(120, Math.ceil(changed(prev, c) / step))
        for (let j = 1; j < samples; j++) {
          const cursor = {...c, x: prev.x + ((c.x - prev.x) * j) / samples, y: prev.y + ((c.y - prev.y) * j) / samples}
          for (const o of targets(w, t, pick(this.rig, w, t, cursor), c.shift)) this.sweeping.set(o.id, o)
        }
        this.stroke = c
        for (const n of items) this.sweeping.set(n.id, n)
        items = [...this.sweeping.values()]
      }
      view.targets = items
      view.brush = t.scope === 'area' && !c.shift ? t.size : 0
      view.down = t.grade < 0
      if (items.length) {
        this.draft =
          t.mode === 'upgrade'
            ? upgrade(w, items, t.grade)
            : {delta: w.deletion(items.map((n) => n.id)), invalid: new Set(), error: ''}
        if (t.mode === 'upgrade') {
          const ids = new Set(this.draft.delta.put.map((n) => n.id))
          if (ids.size !== items.length) {
            items = Array.from(ids, (id) => w.nodes.get(id)!)
            view.targets = items
          }
        }
      }
      const error = this.draft?.error
      const target = hover && items.some((n) => n.id === hover.id) ? hover : items[0]
      const desc = view.brush || g?.dragged ? '(' + items.length + ')' : target ? label(target) : ''
      const limit =
        hover &&
        t.mode === 'upgrade' &&
        t.include[family(hover)] &&
        !grade(hover.item, t.grade) &&
        grade(hover.item, -t.grade)
      this.hint(
        error ||
          (desc ? op + ' ' + desc : limit && !s.gradeNotice ? (t.grade > 0 ? '已是最高等级' : '已是最低等级') : ''),
        this.settings.tips && desc ? '按住SHIFT进行连锁' + op : '',
        !!error,
      )
    } else if (t.mode === 'box') this.hint('拖动框选', '按住 Shift 追加选区')
    else if (hover) this.hint(label(hover))
    const draft = this.draft
    if (draft && t.mode !== 'remove' && t.mode !== 'upgrade') {
      view.parts = draft.delta.put
      view.invalid = draft.invalid
      view.error = draft.error
    }
    if (g?.kind === 'pan' || g?.kind === 'orbit') this.hint('')
    this.scene.preview(view)
  }
  private commit(plan: Proposal): number[] {
    if (plan.error) {
      this.actions.message(plan.error, true)
      return []
    }
    try {
      const ids = this.store.commit(plan.delta)
      if (plan.links && plan.links.matched < plan.links.expected) {
        this.actions.message(
          '已放置建筑，自动接驳 ' + plan.links.matched + '/' + plan.links.expected + ' 个分拣器。未匹配的带点已跳过',
        )
      }
      return ids
    } catch (e) {
      this.actions.message(String(e), true)
      return []
    }
  }
  private confirm(g: Gesture): void {
    const s = this.state,
      t = this.tool,
      w = this.store
    const {hover, point: p, socket, route} = this.hit
    if (this.rig.globe && t.mode === 'select') {
      // 塔冠可能伸出球的轮廓。命中建筑时以基座和整座模型取景，无须射线同时碰到地面。
      if (hover) this.focus([hover])
      else if (p) this.goTo(p, 36)
      return
    }
    if (g.kind === 'box') {
      const result = s.rect ? boxSelection(w, this.rig, s.rect) : hover ? [hover] : []
      const toggle = g.origin.ctrl && !s.rect
      const ids = new Set(g.origin.shift || toggle ? s.selected : [])
      for (const n of result) {
        if (toggle && ids.has(n.id)) ids.delete(n.id)
        else ids.add(n.id)
      }
      s.rect = undefined
      t.mode = 'select'
      this.select(ids)
      return
    }
    if (t.mode === 'select') {
      if (g.origin.shift && hover) {
        this.part(hover.item, hover)
        return
      }
      if (hover) this.select([hover.id], true)
      else this.select([], true)
      return
    }
    if (t.mode === 'arm' && !s.first && g.dragged && g.base.socket) {
      const start = g.base.socket
      if (w.occupied(start.id, start.slot)) {
        this.actions.message(start.slot + 1 + ' 号槽已占用', true)
        return
      }
      // 拖接失败时允许直接重选 B 点。只有两端都通过时才在工程历史中留下建造记录。
      if (w.nodes.has(start.id)) s.first = start
      if (!this.draft && (!socket || socket.id === start.id)) return
    }
    if (this.draft?.error) {
      this.actions.message(t.mode === 'arm' ? s.hint || this.draft.error : this.draft.error, true)
      return
    }
    if (t.mode === 'belt' && route) {
      if (this.draft) {
        const endExisting = w.at(route)
        const ids = this.commit(this.draft)
        if (!ids.length) return
        const tip = w.at(route)
        s.anchor = route.port || endExisting ? undefined : {...site(route), belt: tip?.id}
        t.level = route.h
      } else if (s.anchor) s.anchor = undefined
      else {
        if (socket && w.occupied(socket.id, socket.slot)) {
          this.actions.message('此端口已占用', true)
          return
        }
        if (hover && isBelt(hover) && hover.output && !upstream(w, hover)) {
          this.actions.message('请选择传送带的带头或带尾', true)
          return
        }
        s.anchor = route
        t.level = route.h
      }
    } else if (t.mode === 'arm') {
      if (this.draft) {
        if (this.commit(this.draft).length) {
          s.first = undefined
          this.quickFilter = undefined
        }
      } else if (socket && !w.occupied(socket.id, socket.slot)) {
        if (s.first?.id !== socket.id || s.first.slot !== socket.slot) {
          s.first = socket
          this.quickFilter = undefined
        }
      } else this.actions.message(s.bad ? s.hint : '请选择传送带或可用槽位', true)
    } else if (t.mode === 'upgrade' && this.draft) {
      const ids = this.commit(this.draft)
      if (ids.length && s.pointer)
        s.gradeNotice = {x: s.pointer.x, y: s.pointer.y, delta: t.grade, key: ++this.noticeId}
    } else if (this.draft) this.confirmTransfer(this.draft)
    else if ((t.mode === 'move' || t.mode === 'paste') && this.transfer.lock()) {
      this.hint('正在检查落点', '通过后自动放置　Esc 取消')
    }
  }

  // =============== 手势生命周期 ===============
  private pos(e: PointerEvent | WheelEvent): Cursor {
    const r = this.canvas.getBoundingClientRect()
    return {x: e.clientX - r.left, y: e.clientY - r.top, shift: e.shiftKey, ctrl: e.ctrlKey || e.metaKey}
  }
  private pointerDown = (e: PointerEvent): void => {
    if (this.actions.blocked() || this.gesture || e.button > 2) return
    if (this.transfer.locked) {
      if (e.button === 2) this.clear()
      return
    }
    this.canvas.focus({preventScroll: true})
    this.canvas.setPointerCapture(e.pointerId)
    e.preventDefault()
    const c = (this.pointer = this.pos(e))
    this.preview()
    const orbit = e.button === 1 || e.altKey
    const pan = e.button === 2 || this.keys.has('Space')
    const box = this.tool.mode === 'box' || (this.tool.mode === 'select' && c.ctrl)
    const kind = orbit ? 'orbit' : pan ? 'pan' : box ? 'box' : 'click'
    this.gesture = {origin: c, previous: c, id: e.pointerId, base: this.hit, kind, dragged: false, button: e.button}
    if (kind === 'pan' || kind === 'orbit') this.rig.hold()
    if (kind === 'click' && ['remove', 'upgrade'].includes(this.tool.mode)) this.preview()
  }
  private pointerMove = (e: PointerEvent): void => {
    const g = this.gesture
    if (g && e.pointerId !== g.id) return
    const c = (this.pointer = this.pos(e))
    if (g) {
      if (!g.dragged && changed(g.origin, c) > 4) {
        g.dragged = true
        if (g.kind === 'click' && this.tool.mode === 'select' && !g.base.hover) g.kind = 'pan'
      }
      if (g.dragged && (g.kind === 'pan' || g.kind === 'orbit')) {
        const dx = c.x - g.previous.x,
          dy = c.y - g.previous.y
        this.scene.dragging = true
        if (g.kind === 'orbit') {
          this.rig.orbit(dx * this.settings.orbit, dy * this.settings.orbit * (this.settings.inverse ? -1 : 1))
          this.ensureLayer()
        } else this.rig.pan(dx * this.settings.pan, dy * this.settings.pan)
      }
      g.previous = c
    }
    this.pending = true
    this.scene.requestInput()
  }
  private pointerUp = (e: PointerEvent): void => {
    const g = this.gesture
    if (!g || e.pointerId !== g.id) return
    this.pointerMove(e)
    this.preview()
    const c = this.pointer!
    this.gesture = undefined
    this.stroke = undefined
    this.sweeping.clear()
    this.scene.dragging = false
    if (this.canvas.hasPointerCapture(e.pointerId)) this.canvas.releasePointerCapture(e.pointerId)
    if (g.button === 2 && !g.dragged) this.clear()
    else if (
      c.x >= 0 &&
      c.x <= this.canvas.clientWidth &&
      c.y >= 0 &&
      c.y <= this.canvas.clientHeight &&
      (g.kind === 'click' || g.kind === 'box')
    )
      this.confirm(g)
    this.state.rect = undefined
    this.preview()
  }
  private leave = (): void => {
    if (this.gesture) return
    this.pointer = undefined
    this.preview()
  }
  private idle = (): void => {
    this.transfer.cancel()
    this.gesture = undefined
    this.scene.dragging = false
    this.state.rect = undefined
    this.keys.clear()
    this.stroke = undefined
    this.sweeping.clear()
    this.leave()
  }
  private double = (e: MouseEvent): void => {
    if (e.button || this.actions.blocked() || this.tool.mode !== 'select') return
    if (this.hit.hover) this.focus([this.hit.hover])
    else if (this.hit.point) this.goTo(this.hit.point, 28)
  }
  private wheel = (e: WheelEvent): void => {
    if (this.actions.blocked()) return
    e.preventDefault()
    const c = (this.pointer = this.pos(e))
    const sign = e.deltaY < 0 ? 1 : -1
    if (e.shiftKey && this.tool.mode === 'belt') this.lift(sign)
    else if (e.shiftKey && ['remove', 'upgrade', 'place'].includes(this.tool.mode)) this.spacing(sign)
    else {
      this.rig.zoom(e.deltaY * (e.deltaMode ? 16 : 1) * this.settings.zoom, c.x, c.y)
      this.ensureLayer()
    }
    this.pending = true
    this.scene.invalidate()
  }
  private step(dt: number): boolean {
    if (this.actions.blocked()) {
      this.keys.clear()
      return false
    }
    const x = Number(this.keys.has('KeyA')) - Number(this.keys.has('KeyD'))
    const y = Number(this.keys.has('KeyW')) - Number(this.keys.has('KeyS'))
    if (x || y) {
      const rate = dt * this.canvas.clientHeight * this.settings.pan * 0.72
      this.rig.pan(x * rate, y * rate)
    }
    if (this.pending) this.preview(true)
    return !!(x || y)
  }
  spacing(d: number): void {
    const t = this.tool
    if (t.mode === 'place') t.spacing = clamp(t.spacing + d, 0, 15)
    else {
      t.scope = 'area'
      t.size = clamp(t.size + 2 * d, 1, 31)
    }
    this.preview()
  }
  // 录屏中连续抬带时地面的参照点保持原位。只有编辑面可能越过相机才调整观察高度。
  private ensureLayer(): void {
    const t = this.tool
    if (t.mode !== 'belt' || this.rig.globe) return
    const g = this.rig.goal
    const room = Math.max(0, Math.floor((g.distance * Math.sin(g.pitch * DEG) * 0.65 - 0.58) / LAYER))
    const origin = this.beltElevation ?? g.elevation
    const elevation = Math.max(origin, t.level - room)
    if (elevation !== g.elevation) {
      this.beltElevation = origin
      this.rig.set({elevation})
    }
  }
  lift(d: number): void {
    const t = this.tool
    if (t.mode !== 'belt') return
    t.level = clamp(t.level + d, 0, levelLimit)
    this.ensureLayer()
    this.preview()
  }
  private noContext = (e: Event): void => e.preventDefault()

  // =============== 快捷键与页面切换 ===============
  private keyDown = (e: KeyboardEvent): void => {
    if (e.isComposing || this.actions.overlayBlocked?.()) return
    const code = e.code,
      t = this.tool
    if (code === 'Escape') {
      e.preventDefault()
      this.clear()
      return
    }
    if ((e.ctrlKey || e.metaKey) && code === 'KeyS' && !e.altKey) {
      const field = e.target
      if (insideForm(e) && field instanceof HTMLElement && !this.canvas.parentElement?.contains(field)) return
      e.preventDefault()
      if (e.repeat) return
      if (insideForm(e) && field instanceof HTMLElement) field.blur()
      this.actions.command('save')
      return
    }
    if (insideForm(e) || this.actions.blocked() || this.transfer.locked) return
    if (code === 'Tab' && this.state.selected.size && t.mode === 'select') {
      e.preventDefault()
      this.actions.command('configure')
      return
    }
    if (e.ctrlKey || e.metaKey) {
      const actions: Record<string, () => void> = {
        KeyZ: () => this.actions.command(e.shiftKey ? 'redo' : 'undo'),
        KeyY: () => this.actions.command('redo'),
        KeyO: () => this.actions.command('open'),
        KeyC: () => this.copy(),
        KeyV: () => this.paste(),
        KeyX: () => this.copy(true),
        KeyA: () => {
          this.mode('select')
          this.select(this.store.nodes.keys())
        },
      }
      if (actions[code]) {
        e.preventDefault()
        actions[code]()
        return
      }
      // 仅消费建造器主动支持的组合键，保留浏览器与桌面窗口的刷新、窗口切换和缩放命令。
      if (!/^(Control|Meta|Shift)/.test(code)) return
    }
    if (['KeyW', 'KeyS', 'KeyA', 'KeyD', 'Space'].includes(code)) {
      e.preventDefault()
      this.keys.add(code)
      this.scene.invalidate()
      return
    }
    if (e.repeat && !['Equal', 'Minus', 'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(code)) return
    const edit = t.mode === 'remove' || t.mode === 'upgrade'
    const digit = /^Digit([0-9])$/.exec(code)
    const fn = /^F(10|[1-9])$/.exec(code)
    if (digit) {
      if (digit[1] === '0') this.actions.command('open')
      else this.category(+digit[1] - 1)
    } else if (fn) {
      const index = +fn[1] - 1
      if (edit) {
        if (index < 3) t.scope = (['single', 'area', 'chain'] as const)[index]
        else if (index < 6) {
          const k = (['building', 'belt', 'arm'] as const)[index - 3]
          t.include[k] = !t.include[k]
        }
        if (index === 6 && t.mode === 'upgrade') t.grade = t.grade === 1 ? -1 : 1
      } else {
        const item = groups[this.state.group]?.items[index]
        if (item) this.part(item)
      }
    } else
      switch (code) {
        case 'ShiftLeft':
        case 'ShiftRight':
        case 'ControlLeft':
        case 'ControlRight':
        case 'MetaLeft':
        case 'MetaRight':
          if (this.pointer) this.pointer = {...this.pointer, shift: e.shiftKey, ctrl: e.ctrlKey || e.metaKey}
          break
        case 'KeyQ':
          if (this.current) this.part(this.current.item, this.current)
          break
        case 'KeyX':
          this.mode(t.mode === 'remove' ? 'select' : 'remove')
          break
        case 'KeyU':
          this.mode(t.mode === 'upgrade' ? 'select' : 'upgrade')
          break
        case 'KeyB':
          this.mode('select')
          break
        case 'KeyR':
          this.rotate(e.shiftKey)
          break
        case 'KeyM':
          this.globe()
          break
        case 'KeyN':
          this.rig.resetNorth()
          break
        case 'KeyF':
          this.focus()
          break
        case 'KeyG':
          this.settings.grid = !this.settings.grid
          this.scene.refresh()
          break
        case 'KeyH':
          this.settings.materials = !this.settings.materials
          this.scene.refresh()
          break
        case 'KeyJ':
          this.actions.command('planet')
          break
        case 'KeyP':
          this.settings.power = !this.settings.power
          this.scene.refresh()
          break
        case 'KeyT':
          this.actions.command('stats')
          break
        case 'KeyE':
          this.actions.command('inventory')
          break
        case 'KeyV':
          this.mode('box')
          break
        case 'Tab':
          this.variant()
          break
        case 'Comma':
          this.settingsCopy()
          break
        case 'Period':
          this.settingsPaste()
          break
        case 'Minus':
        case 'NumpadSubtract':
          if (edit || t.mode === 'place') this.spacing(-1)
          break
        case 'Equal':
        case 'NumpadAdd':
          if (edit || t.mode === 'place') this.spacing(1)
          break
        case 'ArrowUp':
        case 'ArrowDown':
          if (t.mode === 'belt') this.lift(code === 'ArrowUp' ? 1 : -1)
          else if (t.mode === 'upgrade') t.grade = code === 'ArrowUp' ? 1 : -1
          break
        case 'ArrowLeft':
        case 'ArrowRight':
          if (t.mode === 'belt') t.tilt = clamp(t.tilt + (code === 'ArrowLeft' ? -15 : 15), -90, 90)
          else if (t.mode === 'arm' && this.state.sorter?.options.length) this.stepFilter(code === 'ArrowLeft' ? -1 : 1)
          else this.rotate(code === 'ArrowLeft')
          break
        case 'Numpad0':
          this.lift(-levelLimit)
          t.tilt = 0
          break
        case 'Delete':
        case 'Backspace':
          if (this.state.selected.size) this.actions.command('delete')
          break
        case 'Slash':
          this.settings.tips = !this.settings.tips
          this.preview()
          break
        default:
          return
      }
    e.preventDefault()
    this.preview()
  }
  private keyUp = (e: KeyboardEvent): void => {
    this.keys.delete(e.code)
    if (this.pointer && /^(Shift|Control|Meta)/.test(e.code)) {
      this.pointer = {...this.pointer, shift: e.shiftKey, ctrl: e.ctrlKey || e.metaKey}
      this.preview()
    }
  }
  activate(value: boolean): void {
    if (value === this.enabled) return
    this.enabled = value
    const canvas = this.canvas
    if (value) {
      canvas.addEventListener('contextmenu', this.noContext)
      canvas.addEventListener('pointerdown', this.pointerDown)
      canvas.addEventListener('pointermove', this.pointerMove)
      canvas.addEventListener('pointerup', this.pointerUp)
      canvas.addEventListener('pointerleave', this.leave)
      canvas.addEventListener('pointercancel', this.idle)
      canvas.addEventListener('dblclick', this.double)
      canvas.addEventListener('wheel', this.wheel, {passive: false})
      window.addEventListener('keydown', this.keyDown)
      window.addEventListener('keyup', this.keyUp)
      window.addEventListener('blur', this.idle)
    } else {
      canvas.removeEventListener('contextmenu', this.noContext)
      canvas.removeEventListener('pointerdown', this.pointerDown)
      canvas.removeEventListener('pointermove', this.pointerMove)
      canvas.removeEventListener('pointerup', this.pointerUp)
      canvas.removeEventListener('pointerleave', this.leave)
      canvas.removeEventListener('pointercancel', this.idle)
      canvas.removeEventListener('dblclick', this.double)
      canvas.removeEventListener('wheel', this.wheel)
      window.removeEventListener('keydown', this.keyDown)
      window.removeEventListener('keyup', this.keyUp)
      window.removeEventListener('blur', this.idle)
      this.idle()
    }
    this.scene.activate(value)
  }
  dispose(): void {
    this.activate(false)
    this.scene.dispose()
  }
}
