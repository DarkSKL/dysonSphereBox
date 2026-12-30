import {
  computed,
  inject,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  provide,
  reactive,
  shallowReactive,
  shallowRef,
  triggerRef,
  watch,
  type InjectionKey,
  type Ref,
} from 'vue'
import {applyFilter, filterOf, patchDevice} from '../../packages/blueprint-builder/device'
import type {DevicePatch} from '../../packages/blueprint-builder/api/contract'
import {beltPorts, stationParams} from '../../packages/blueprint-builder/logistics'
import {loadCatalogShard} from '../../packages/blueprint-builder/encyclopedia'
import {builderRepository} from '../../services/blueprint-builder-repository'
import {BuilderScene} from '../../packages/blueprint-builder/render/scene'
import {
  byMachine,
  setCatalog,
  isStation,
  label,
  param,
  isLab,
  isArm,
  isStore,
  isBelt,
} from '../../packages/blueprint-builder/catalog'
import {Interaction, defaultTool, type Hud} from '../../packages/blueprint-builder/interaction'
import {Workshop} from '../../packages/blueprint-builder/store'
import {
  configured,
  manufacturing,
  Production,
  productionSetting,
  recipeOf,
  speedMode,
} from '../../packages/blueprint-builder/production'
import {fuelType} from '../../packages/blueprint-builder/generation'
import {example} from '../../packages/blueprint-builder/examples'
import {
  patchStation,
  stationReading,
  type StationPatch,
  type StationReading,
} from '../../packages/blueprint-builder/station'
import {station} from '../../packages/blueprint-builder/logistics'
import {inspectionSteps} from '../../packages/blueprint-builder/inspection'
import {reverseArm, reverseLane} from '../../packages/blueprint-builder/routes'
import {copySettings, upgrade} from '../../packages/blueprint-builder/placement'
import type {Change, Diagnostic, Draft, Entity, PerformanceInfo, Planning} from '../../packages/blueprint-builder/types'
import {useBuilderLibrary, type BuilderHostHooks} from './useBuilderLibrary'

// =============== 窗口通信 ===============
export type Panel = 'none' | 'file' | 'stats' | 'help' | 'options' | 'entity' | 'inventory' | 'planet' | 'find'
export interface Picker {
  title: string
  mode: 'recipe' | 'material'
  items?: number[]
  grid?: boolean
  clear?: boolean
  fromPack?: boolean
  value?: number
  choose: (id: number) => void
}
const context: InjectionKey<ReturnType<typeof createWorkspace>> = Symbol('BlueprintBuilder')
export function useBuilder() {
  const state = inject(context)
  if (!state) throw Error('蓝图页面未装载')
  return state
}
// =============== 桌面宿主浮层检测 ===============
// 说明：当账号弹窗、赞助弹窗、更新弹窗、通知抽屉、全局菜单或新手引导覆盖在建造页之上时，让出全部画布快捷键。
// 边界：跳过位于当前建造视口内部的窗口，确保建造页自身的 Esc 关闭与 Ctrl+S 存档不受影响。
const EXTERNAL_OVERLAY_SELECTOR =
  '#app-global-menu, .n-modal-container, .n-drawer-container, [role="dialog"], [aria-modal="true"]'
function hasExternalOverlay(viewport?: HTMLElement): boolean {
  if (typeof document === 'undefined') return false
  if (document.body.classList.contains('driver-active')) return true
  const nodes = Array.from(document.querySelectorAll<HTMLElement>(EXTERNAL_OVERLAY_SELECTOR))
  for (const node of nodes) {
    if (viewport?.contains(node)) continue
    if (node.getClientRects().length === 0) continue
    const style = window.getComputedStyle(node)
    if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') continue
    return true
  }
  return false
}

interface BuilderElements {
  canvas: Ref<HTMLCanvasElement | undefined>
  viewport: Ref<HTMLElement | undefined>
}
export function useBlueprintBuilder(
  elements: BuilderElements,
  immersive = false,
  standalone = false,
  host?: BuilderHostHooks,
  isolated = false,
) {
  const state = createWorkspace(elements, immersive, standalone, host, isolated)
  provide(context, state)
  return state
}
function createWorkspace(
  {canvas, viewport}: BuilderElements,
  immersive: boolean,
  standalone: boolean,
  host?: BuilderHostHooks,
  isolated = false,
) {
  const edit = shallowRef<Interaction>()
  const work = shallowRef(new Workshop(example('new')))
  const options = reactive(builderRepository.preferences(isolated))
  const tool = reactive(defaultTool())
  const favorites = shallowRef<number[]>(isolated ? [] : builderRepository.favorites())
  function pin(id: number, slot?: number): void {
    // 左侧三列允许空格，移除某格时不挪动其余快捷物品。重复指定同一物品时交换位置。
    const list = Array.from({length: 36}, (_, i) => favorites.value[i] || 0)
    const existing = id ? list.indexOf(id) : -1
    const next = slot ?? (existing >= 0 ? existing : list.indexOf(0))
    if (next < 0 || next >= list.length) {
      message('快捷栏已满，请先右键移除一个物品', true)
      return
    }
    if (existing >= 0 && existing !== next) list[existing] = list[next]
    list[next] = slot == null && existing >= 0 ? 0 : id
    favorites.value = list
    try {
      if (!isolated) builderRepository.storeFavorites(favorites.value)
    } catch {
      message('当前窗口无法记忆快捷物品', true)
    }
  }
  const hud = shallowReactive<Hud>({
    group: 4,
    selected: new Set(),
    hint: '',
    detail: '',
    bad: false,
    camera: {x: 0, y: 0, azimuth: 0, pitch: 50, distance: 30, elevation: 0},
  })
  const ui = reactive({
    panel: 'none' as Panel,
    immersive,
    standalone,
    isolated,
    active: true,
    ready: false,
    error: '',
    width: 1440,
    height: 900,
    scale: 1,
    message: '',
    bad: false,
    progress: -1,
    tab: 'all',
    tabKey: 'open',
    inspector: 0,
    stationTab: 'settings' as 'settings' | 'ports',
    packOpen: undefined as boolean | undefined,
    revision: 0,
    geometryRevision: 0,
    anchorX: 0,
    anchorY: 0,
    entityWindow: {x: 0, y: 0},
    packWindow: {x: 0, y: 0},
    fps: {calls: 0, triangles: 0, frameMs: 0, ratio: 1, visible: 0} as PerformanceInfo,
  })
  const picker = shallowRef<Picker>()
  const chosen = computed(() => work.value.nodes.get(ui.inspector))
  // 71–72 秒、135–138 秒。清单与电站、物流站分别收放，E 不清除正在编辑的设备。
  const hasPack = computed(
    () => ui.panel === 'entity' && !!chosen.value && (isStation(chosen.value) || !!fuelType(chosen.value.item)),
  )
  const paired = computed(() => hasPack.value && ui.width >= 1070 && ui.width * ui.scale >= 840)
  // 端口页默认让出场景给接线，切回设置时恢复清单。显式打开或收起清单仍以用户选择为准。
  const showPack = computed(
    () => ui.panel === 'inventory' || (hasPack.value && (ui.packOpen ?? (paired.value && ui.stationTab !== 'ports'))),
  )
  watch(
    [() => ui.panel, () => ui.inspector],
    () => {
      ui.packOpen = undefined
    },
    {flush: 'sync'},
  )
  const ledger = shallowRef(new Production([]))
  const diagnostics = shallowRef<Diagnostic[]>([])
  const selected = computed(() =>
    [...hud.selected].map((id) => work.value.nodes.get(id)).filter((n): n is Entity => !!n),
  )
  // =============== 建造数量提示 ===============
  // 按事务归并同类数量。只显示图纸的净变化，不把撤销、移动或配置改动显示成新建。
  const recent = shallowRef<{item: number; amount: number; count: number}[]>([])
  let recentTimer = 0
  function summarize(before: Entity[], after: Entity[]) {
    const delta = new Map<number, number>()
    for (const n of before) delta.set(n.item, (delta.get(n.item) ?? 0) - 1)
    for (const n of after) delta.set(n.item, (delta.get(n.item) ?? 0) + 1)
    const next = [...delta]
      .filter(([, v]) => v !== 0)
      .map(([item, amount]) => ({item, amount, count: work.value.counts.get(item) ?? 0}))
    if (!next.length) return
    recent.value = [...next, ...recent.value.filter((prev) => !delta.has(prev.item))].slice(0, 3)
    window.clearTimeout(recentTimer)
    recentTimer = window.setTimeout(() => {
      recent.value = []
    }, 2800)
  }
  const file = useBuilderLibrary(work, {message, replace, editor: () => edit.value}, host, isolated)
  let stopped = false,
    messageTimer = 0,
    scanTimer = 0,
    scanFrame = 0
  let observer: ResizeObserver | undefined
  function message(s: string, bad = false): void {
    window.clearTimeout(messageTimer)
    ui.bad = bad
    ui.message = s
    messageTimer = window.setTimeout(
      () => {
        ui.message = ''
      },
      bad ? 4200 : 2450,
    )
  }
  function cancel(): boolean {
    if (picker.value) {
      picker.value = undefined
      return true
    }
    if (hasPack.value && !paired.value && showPack.value) {
      ui.packOpen = false
      return true
    }
    if (ui.panel !== 'none') {
      ui.panel = 'none'
      ui.inspector = 0
      return true
    }
    if (ui.immersive && tool.mode === 'select' && hud.group < 0 && !hud.selected.size) {
      ui.immersive = false
      return true
    }
    return false
  }
  function inspect(o?: Entity): void {
    picker.value = undefined
    if (o) {
      ui.anchorX = hud.pointer ? hud.pointer.x / ui.scale : ui.width * 0.5
      ui.anchorY = hud.pointer ? hud.pointer.y / ui.scale : ui.height * 0.5
      if (ui.inspector !== o.id) ui.stationTab = 'settings'
      ui.inspector = o.id
      ui.panel = 'entity'
    } else if (ui.panel === 'entity') {
      ui.inspector = 0
      ui.panel = 'none'
    }
  }
  function open(panel: Panel): void {
    picker.value = undefined
    if (panel === 'file') {
      void file.refresh()
      if (ui.tabKey === 'box' && file.boxAvailable.value) void file.loadBoxLibrary()
    }
    if (panel === 'stats') {
      ui.tab = 'all'
    }
    if (panel !== 'entity') ui.inspector = 0
    ui.panel = panel
  }
  // =============== 分帧检查 ===============
  // 每帧最多连续工作约 5ms。切换工程、编辑、离开检查面板都废弃未完成的任务。
  function stopScan(): void {
    window.clearTimeout(scanTimer)
    cancelAnimationFrame(scanFrame)
    ui.progress = -1
  }
  function scan(): void {
    stopScan()
    const project = work.value,
      revision = project.revision
    const chunks = inspectionSteps(project, 500)
    ui.progress = 0
    diagnostics.value = []
    const run = () => {
      if (
        stopped ||
        project !== work.value ||
        revision !== project.revision ||
        !ui.active ||
        ui.panel !== 'stats' ||
        ui.tab !== 'audit'
      )
        return
      const until = performance.now() + 5
      do {
        const step = chunks.next()
        if (step.done) {
          diagnostics.value = step.value
          ui.progress = -1
          return
        }
        ui.progress = Math.floor(step.value * 100)
      } while (performance.now() < until)
      scanFrame = requestAnimationFrame(run)
    }
    if (project.nodes.size < 500) run()
    else scanFrame = requestAnimationFrame(run)
  }
  function choose(value: number): void {
    try {
      picker.value?.choose(value)
      picker.value = undefined
    } catch (e) {
      message(e instanceof Error ? e.message : String(e), true)
    }
  }
  function locate(id: number, settings = false): void {
    const n = work.value.nodes.get(id)
    if (!n) return
    const controller = edit.value
    controller?.mode('select')
    controller?.select([id], settings)
    controller?.focus([n])
    if (!settings) open('none')
  }
  function command(key: string): void {
    const w = work.value,
      e = edit.value
    if (!e) return
    switch (key) {
      case 'photo':
        void e.scene
          .capture()
          .then((blob) => {
            const url = URL.createObjectURL(blob)
            const link = document.createElement('a')
            link.href = url
            link.download = (w.name || '蓝图').replace(/[\\/:*?"<>|]/g, '_') + '.png'
            link.click()
            window.setTimeout(() => URL.revokeObjectURL(url), 5000)
          })
          .catch((err) => message(err instanceof Error ? err.message : '无法拍摄当前视图', true))
        break
      case 'save':
        void file.save()
        break
      case 'open':
        ui.tabKey = 'open'
        open('file')
        break
      case 'export':
        ui.tabKey = 'export'
        open('file')
        break
      case 'delete':
        if (hud.selected.size) {
          w.commit(w.deletion(hud.selected))
          inspect()
          e.select([])
        }
        break
      case 'undo':
      case 'redo': {
        const title = key === 'undo' ? w.undo() : w.redo()
        if (title) {
          hud.anchor = undefined
          hud.first = undefined
          hud.gradeNotice = undefined
          if (!chosen.value) inspect()
          message((key === 'undo' ? '撤销 · ' : '重做 · ') + title)
          e.refresh()
        }
        break
      }
      case 'configure': {
        const n = chosen.value ?? e.current
        if (!n) break
        if (!chosen.value) e.select([n.id], true)
        configure(n)
        break
      }
      case 'filter':
        picker.value = {
          title: '设置分拣器过滤',
          mode: 'material',
          clear: true,
          value: tool.filter,
          choose: (id) => {
            e.setFilter(id)
          },
        }
        break
      case 'immersive':
        if (standalone && document.fullscreenEnabled) {
          const operation = document.fullscreenElement ? document.exitFullscreen() : viewport.value?.requestFullscreen()
          void operation?.catch(() => message('当前浏览器不支持全屏', true))
        } else ui.immersive = !ui.immersive
        break
      case 'north':
        e.rig.resetNorth()
        e.scene.refresh()
        break
      case 'globe':
        e.globe()
        break
      case 'grid':
        options.grid = !options.grid
        break
      case 'power':
        options.power = !options.power
        break
      case 'focus':
        e.focus()
        break
      case 'inventory':
        if (hasPack.value) ui.packOpen = !showPack.value
        else open(ui.panel === 'inventory' ? 'none' : 'inventory')
        break
      case 'find':
      case 'options':
      case 'planet':
      case 'stats':
      case 'help':
        open(ui.panel === key ? 'none' : key)
        break
    }
  }
  // =============== 设备的主要设置入口 ===============
  // Tab、模型弹窗和设备的物品按钮共享字段语义，避免把带标记、监测器条件误写成分拣过滤器。
  function configure(n: Entity, slot?: number): void {
    // 弹窗打开期间宿主也可能切换配方、修改设备或删除建筑。
    const source = work.value
    const latest = () => {
      const record = work.value.nodes.get(n.id)
      if (work.value !== source || !record || record.item !== n.item) throw Error('建筑已更改，请重新选取')
      return record
    }
    if (isStation(n)) {
      const i = slot ?? station(n).storage.findIndex((v) => !v)
      if (i < 0) {
        message('货物栏位已满，请点击要更换的物品', true)
        return
      }
      const current = n.params[i * 6] || 0
      picker.value = {
        title: '物品选取',
        mode: 'material',
        value: current,
        clear: !!current,
        choose: (id) => {
          if ((latest().params[i * 6] || 0) !== id)
            changeStation(n.id, {storage: [{slot: i, itemId: id}]}, '设置物流货物')
        },
      }
      return
    }
    const list = byMachine.get(n.item)
    if (list) {
      const r = recipeOf(n)
      picker.value = {
        title: manufacturing(n.item) ? '配方选取' : productionSetting(n.item),
        mode: 'recipe',
        clear: true,
        grid: manufacturing(n.item),
        value: r?.id,
        items: list.map((r) => r.id),
        choose: (id) => {
          const now = latest()
          update(
            now,
            configured(now, id, now.plan?.spray, !!recipeOf(now) && speedMode(now)),
            '设置' + productionSetting(now.item),
          )
        },
      }
      return
    }
    if (isStore(n) || n.item === 3009) {
      const i = slot ?? 0
      picker.value = {
        title: '储物仓格子筛选',
        mode: 'material',
        clear: true,
        value: n.params[1] === 9 ? n.params[10 + i] : 0,
        choose: (id) =>
          changeDevice(
            latest(),
            {kind: n.item === 3009 ? 'base' : 'storage', filters: [{slot: i, itemId: id}]},
            '修改储物仓筛选',
          ),
      }
      return
    }
    if (n.item === 2020 && !beltPorts(work.value, n).some((p) => p.priority && p.dir === '输出')) {
      message('先选定优先输出口，再点击同一端口选择过滤物品')
      return
    }
    if (isArm(n) || isBelt(n) || [2107, 2020, 2030].includes(n.item)) {
      const value = filterOf(n)
      picker.value = {
        title: isBelt(n) ? '传送带标记' : isArm(n) ? '物品选取' : '设置物品过滤',
        mode: 'material',
        clear: true,
        value,
        choose: (id) => {
          const now = latest()
          update(now, applyFilter(work.value, now, id))
        },
      }
    }
  }
  // =============== 设备参数事务 ===============
  // 从最新记录上应用局部补丁，派生指标使用原子事务同步增减。研究站整塔共享矩阵配方与增产模式。
  function update(o: Entity, change: Partial<Entity>, title = '调整建筑参数'): void {
    const w = work.value
    const now = w.nodes.get(o.id)
    if (!now) return
    const next = {...now, ...change, id: now.id}
    const put = [next]
    if (
      isLab(next) &&
      (next.recipe !== now.recipe ||
        next.params !== now.params ||
        next.plan?.spray !== now.plan?.spray ||
        next.plan?.acceleration !== now.plan?.acceleration)
    ) {
      for (const n of w.labColumns([now]))
        if (n.id !== now.id) {
          put.push({
            ...n,
            // 整列只同步模式和增产设置，保留每层在原生图纸中的扩展字段。
            params: param(n, {0: next.params[0] ?? 1, 1: next.params[1] ?? 0}),
            recipe: next.recipe,
            plan: {...n.plan, spray: next.plan?.spray, acceleration: next.plan?.acceleration},
          })
        }
    }
    w.commit({put, remove: [], label: title})
  }
  function parameters(n: Entity, data: Record<number, number>): void {
    const current = work.value.nodes.get(n.id)
    if (current)
      update(current, {
        params: param(isStation(current) ? {...current, params: stationParams(current)} : current, data),
      })
  }
  function plan(n: Entity, data: Partial<Planning>): void {
    update(n, {plan: {...work.value.nodes.get(n.id)?.plan, ...data}}, '调整规划')
  }
  function changeDevice(n: Entity, patch: DevicePatch, title = '调整设备设置'): void {
    const current = work.value.nodes.get(n.id)
    if (!current || current.item !== n.item) throw Error('设备已更改，请重新选择')
    const next = patchDevice(work.value, current, patch)
    if (next !== current) update(current, next, title)
  }
  function changeStation(id: number, patch: StationPatch, title = '调整物流站设置'): void {
    const n = work.value.nodes.get(id)
    if (!n) throw Error('物流站已移除')
    const next = patchStation(work.value, n, patch)
    if (next !== n) update(n, next, title)
  }
  // 宿主读数不进入可撤销的工程数据。换图、删除或替换货物时失效。
  const readings = shallowReactive(new Map<number, StationReading>())
  // 单个站更新只派发这个站的变化。高频读数不需要复制或扫描全图的物流站。
  const readingChange = shallowRef<{id: number; reading: StationReading | null}>()
  function setReading(id: number, reading: StationReading | null) {
    if (reading) readings.set(id, reading)
    else if (!readings.delete(id)) return
    readingChange.value = {id, reading}
  }
  function readStation(id: number, data: StationReading | null) {
    const n = work.value.nodes.get(id)
    if (!n || !isStation(n)) throw Error('物流站不存在')
    setReading(id, data === null ? null : stationReading(n, data))
  }
  function applySame(n: Entity): void {
    const w = work.value
    const put: Entity[] = []
    for (const target of w.nodes.values()) {
      if (target.id === n.id || target.item !== n.item) continue
      const val = copySettings(n, target, w)
      if (val) put.push(val)
    }
    if (!put.length) {
      message('没有同型号的其他建筑')
      return
    }
    w.commit({put, remove: [], label: '批量同步' + label(n) + '设置'})
    message('已同步 ' + put.length + ' 个同型号对象，可撤销')
  }
  function changeGrade(items: Entity[], direction: number): void {
    const p = upgrade(work.value, items, direction)
    if (p.error || !p.delta.put.length) {
      message(p.error || '所选建筑没有对应等级', true)
      return
    }
    work.value.commit(p.delta)
    message(p.delta.label)
  }
  function reverse(n: Entity): void {
    const p = isArm(n) ? reverseArm(n) : reverseLane(work.value, n)
    if (p.error) message(p.error, true)
    else work.value.commit(p.delta)
  }

  // =============== 生命周期和增量同步 ===============
  // 变更只在事务完成时交给订阅者，避免在响应式对象中保留上一批模型数据。
  const editEvents = new Set<(change?: Change) => void>()
  const isHub = (o: Entity) => isStation(o) || o.item === 2107
  function bind(w: Workshop): void {
    stopScan()
    for (const id of readings.keys()) setReading(id, null)
    work.value = w
    recent.value = []
    ledger.value = new Production(w.nodes.values())
    diagnostics.value = []
    ui.revision++
    for (const notify of editEvents) notify()
    ui.geometryRevision++
    let lastGeometry = w.geometryRevision
    w.onChange = (event) => {
      if (readings.size)
        for (const before of event.before) {
          const data = readings.get(before.id)
          if (!data) continue
          const n = w.nodes.get(before.id)
          if (!n || n.item !== before.item) setReading(before.id, null)
          else if (data.storage?.some((row) => row.itemId !== n.params[row.slot * 6])) {
            setReading(before.id, {
              ...data,
              storage: data.storage.filter((row) => row.itemId === n.params[row.slot * 6]),
            })
          }
        }
      if (lastGeometry !== w.geometryRevision) {
        ui.geometryRevision++
        lastGeometry = w.geometryRevision
      }
      if (!event.displayOnly) {
        summarize(event.before, event.after)
        ledger.value.change(event)
        triggerRef(ledger)
      }
      triggerRef(work)
      ui.revision++
      edit.value?.scene.change(event)
      edit.value?.refresh()
      if (ui.panel === 'entity' && !w.nodes.has(ui.inspector)) inspect()
      diagnostics.value = []
      if (ui.panel === 'stats' && ui.tab === 'audit') {
        stopScan()
        ui.progress = 0
        scanTimer = window.setTimeout(scan, 180)
      }
      file.changed(event.displayOnly)
      for (const notify of editEvents) notify(event)
    }
  }
  function view(d: Draft): void {
    const e = edit.value!
    if (d.camera) e.rig.set(d.camera, true)
    else {
      e.focus([], true)
      if (
        work.value.nodes.size > 1 &&
        work.value.nodes.size < 120 &&
        (e.rig.current.distance < 55 ||
          (ui.height > ui.width && ![...work.value.nodes.values()].some(isHub) && e.rig.current.distance < 85))
      ) {
        e.rig.set({azimuth: 344, pitch: 46, distance: e.rig.current.distance * 0.86, elevation: 0.5}, true)
      }
      if (d.origin && work.value.nodes.size > 1) e.scene.fitGroup([...work.value.nodes.values()], true)
    }
    hud.camera = {...e.rig.current}
    e.scene.refresh()
  }
  function replace(d: Draft): void {
    const w = new Workshop(d)
    work.value.onChange = undefined
    bind(w)
    open('none')
    edit.value!.setStore(w)
    view(d)
  }
  const resize = () => {
    const el = viewport.value
    if (!el || !el.clientWidth || !el.clientHeight) return
    const width = el.clientWidth,
      height = el.clientHeight
    ui.scale = Math.min(1.6, Math.max(0.54, height / 900), Math.max(0.45, width / 1190))
    ui.width = width / ui.scale
    ui.height = height / ui.scale
  }
  watch(options, () => {
    try {
      if (!isolated) builderRepository.storePreferences(options)
    } catch {
      message('当前窗口无法记忆偏好设置', true)
    }
    edit.value?.scene.refresh()
  })
  watch(
    () => ui.panel,
    (panel) => {
      edit.value?.scene.cover(['file', 'stats', 'planet', 'find'].includes(panel))
      edit.value?.preview()
    },
  )
  watch(
    () => [ui.panel, ui.tab, ui.active],
    () => {
      if (ui.active && ui.panel === 'stats' && ui.tab === 'audit') scan()
      else stopScan()
    },
  )
  onMounted(async () => {
    try {
      observer = new ResizeObserver(resize)
      observer.observe(viewport.value!)
      resize()
      const [items, buildings, formulas] = await Promise.all([
        loadCatalogShard('item'),
        loadCatalogShard('building'),
        loadCatalogShard('recipe'),
      ])
      if (stopped) return
      setCatalog([...items, ...buildings], formulas)
      // 恢复草稿时需要图鉴的燃料类别，避免慢网或首次载入将合法燃料当作损坏数据。
      const draft = await file.restore()
      if (stopped) return
      bind(new Workshop(draft))
      const scene = new BuilderScene(canvas.value!, work.value, options)
      edit.value = new Interaction(canvas.value!, scene, work.value, tool, hud, options, {
        message,
        inspect,
        inspected: () => (ui.panel === 'entity' ? ui.inspector : 0),
        command,
        cancel,
        blocked: () => !!picker.value || file.busy.value || !['none', 'entity', 'inventory'].includes(ui.panel),
        overlayBlocked: () => !standalone && hasExternalOverlay(viewport.value),
      })
      scene.onStats = (s) => {
        ui.fps = s
      }
      scene.onFailure = (s) => message(s, true)
      view(draft)
      ui.ready = true
      if (!ui.active) edit.value.activate(false)
    } catch (e) {
      ui.error = e instanceof Error ? e.message : '无法创建三维画布'
      if (import.meta.env.MODE !== 'builder-preview') {
        void Promise.all([import('../../pages/services/diagnostics'), import('../../utils/diagnostics')])
          .then(([{recordFrontendLog}, {errorEvidence, frontendEntry}]) => {
            recordFrontendLog(
              frontendEntry('蓝图建造初始化失败', 'system.frontend.builderInitError', ui.error, {
                route: '/dysonSphere/blueprint-builder',
                error: errorEvidence(e),
              }),
            )
          })
          .catch(() => undefined)
      }
    }
  })
  onActivated(() => {
    ui.active = true
    edit.value?.activate(true)
  })
  onDeactivated(() => {
    ui.active = false
    edit.value?.activate(false)
    file.flush()
  })
  onBeforeUnmount(() => {
    stopped = true
    window.clearTimeout(recentTimer)
    observer?.disconnect()
    window.clearTimeout(messageTimer)
    stopScan()
    work.value.onChange = undefined
    edit.value?.dispose()
  })
  return {
    canvas,
    viewport,
    work,
    options,
    recent,
    favorites,
    hasPack,
    paired,
    showPack,
    pin,
    tool,
    hud,
    edit,
    ui,
    picker,
    chosen,
    selected,
    ledger,
    diagnostics,
    file,
    open,
    choose,
    locate,
    cancel,
    command,
    configure,
    message,
    inspect,
    plan,
    update,
    parameters,
    applySame,
    changeStation,
    changeDevice,
    editEvents,
    readings,
    readingChange,
    readStation,
    changeGrade,
    reverse,
    scan,
  }
}
