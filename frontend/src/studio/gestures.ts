import {onBeforeUnmount, reactive, ref, shallowRef} from 'vue'
import type {Layer} from '../services/theme/types'
import {itemTypes} from '../services/theme/items'
import type {StudioCommands} from './commands'
import type {Area, StudioDocument} from './document'
import type {createQuick} from './quick'
import {asPoint, clamp, constrainSphere, inPlane, round, samePlane, setBox, shiftBox, spin, union, type Bounds} from './geometry'

// =============== 选择、吸附与变换 ===============
// 说明：每个手势以起始快照计算，避免连续舍入误差。参考线来自父级边界和同级图层。
function nearby(values: number[], anchors: number[], range: number) {
  let distance = range
  let match: {offset: number; at: number} | undefined
  for (const v of values) for (const at of anchors) {
    if (Math.abs(at - v) <= distance) { match = {offset: at - v, at}; distance = Math.abs(at - v) }
  }
  return match
}
function edges(start: number, size: number) { return [start, start + size / 2, start + size] }

export function createGestures(model: StudioDocument, ui: StudioCommands, quick: ReturnType<typeof createQuick>) {
  const snap = ref(true)
  const guides = ref<{x?: number; y?: number}>({})
  const host = shallowRef<HTMLElement>()
  const marquee = ref<Bounds>()
  const active = ref(false)
  const over = ref<Area>()
  let stop: (() => void) | undefined

  function listen(move: (event: PointerEvent) => void, drop?: (event: PointerEvent) => void) {
    stop?.()
    active.value = true
    model.gesture(true)
    function release(event?: Event) {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', release)
      window.removeEventListener('pointercancel', release)
      window.removeEventListener('blur', release)
      if (event?.type === 'pointerup' && over.value) drop?.(event as PointerEvent)
      over.value = undefined
      guides.value = {}
      marquee.value = undefined
      host.value = undefined
      model.gesture(false)
      active.value = false
      stop = undefined
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', release)
    window.addEventListener('pointercancel', release)
    window.addEventListener('blur', release)
    stop = release
  }
  function empty(event: PointerEvent, area: Area) {
    if (event.button !== 0 || event.defaultPrevented) return
    if (quick.simple) {
      model.editArea('page')
      if (area === 'navigation') model.inspector = 'navigation'
      return
    }
    if (area === 'navigation' && !model.doc.navigation) { model.inspector = 'navigation'; return }
    model.editArea(area)
    const parent = ui.plane()
    if (!parent || !parent.contains(event.target as Node)) return
    const start = inPlane(parent, asPoint(event))
    if (start.x >= parent.clientWidth || start.y >= parent.clientHeight) return
    event.preventDefault()
    host.value = parent
    const boxes = model.tree.filter(item => !item.depth && !item.locked && !item.hidden)
      .map(item => ({id: item.node.id, box: ui.measure(item)}))
    listen(e => {
      const end = inPlane(parent, asPoint(e))
      const rect = {x: Math.min(start.x, end.x), y: Math.min(start.y, end.y),
        width: Math.abs(end.x - start.x), height: Math.abs(end.y - start.y)}
      marquee.value = rect
      model.selection = boxes.filter(({box}) => box.x + box.width >= rect.x && box.y + box.height >= rect.y &&
        box.x <= rect.x + rect.width && box.y <= rect.y + rect.height).map(hit => hit.id)
      model.inspector = 'properties'
    })
  }

  function pointer(node: Layer, event: PointerEvent, handle = 'move') {
    const el = ui.element(node.id)
    if (!el) return
    // 条目拖动只改模板相对偏移，沿用整层手势的坐标换算和单次撤销边界。
    if (handle.startsWith('part/')) {
      const key = handle.slice(5)
      if (!Object.hasOwn(itemTypes.get(node.type)?.parts ?? {}, key)) return
      const target = (event.target as HTMLElement).closest<HTMLElement>('[data-sample-part]')
      const parent = target?.parentElement
      if (!parent) return
      const start = inPlane(parent, asPoint(event))
      const x = node.items?.parts?.[key]?.x ?? 0
      const y = node.items?.parts?.[key]?.y ?? 0
      listen(e => {
        const end = inPlane(parent, asPoint(e))
        const items = node.items ??= {}
        const parts = items.parts ??= {}
        const part = parts[key] ??= {}
        part.x = clamp(round(x + end.x - start.x), -16384, 16384)
        part.y = clamp(round(y + end.y - start.y), -16384, 16384)
      })
      return
    }
    const area = el.closest('[data-theme-nav]') ? 'navigation' : 'page'
    if (model.area !== area) model.editArea(area)
    if (quick.simple) {
      if (area === 'navigation') { model.select(); model.inspector = 'navigation'; return }
      const group = quick.coarse(node)
      if (group.id !== node.id) { pointer(group, event, handle); return }
      model.select(node.id)
      if (handle === 'move' && !quick.freelyMovable(node)) return
    }
    const multi = !quick.simple && (event.ctrlKey || event.shiftKey || event.metaKey)
    if (multi && handle === 'move') { model.select(node.id, true); return }
    if (!model.selection.includes(node.id)) model.select(node.id)
    let selection = ui.rootsOnly()
    if (!samePlane(selection)) { model.select(node.id); selection = ui.rootsOnly() }
    const first = selection[0]
    if (!first) return
    const parent = ui.plane(first.parent)
    if (!parent) return
    const rows = selection.map(row => ({row, box: ui.measure(row),
      offset: {x: row.node.frame?.x ?? 0, y: row.node.frame?.y ?? 0}}))
    const initial = union(rows.map(i => i.box))
    const center = {x: initial.x + initial.width / 2, y: initial.y + initial.height / 2}
    const start = inPlane(parent, asPoint(event))
    const angle = node.rotation ?? 0
    const keepSphere = quick.simple && constrainSphere(node)
    const angleStart = Math.atan2(start.y - center.y, start.x - center.x)
    const xs = edges(0, parent.clientWidth), ys = edges(0, parent.clientHeight)
    for (const row of model.tree) {
      if (row.parent !== first.parent || model.selection.includes(row.node.id) || row.hidden) continue
      const box = ui.measure(row)
      xs.push(...edges(box.x, box.width))
      ys.push(...edges(box.y, box.height))
    }
    host.value = parent
    const other = handle === 'move' && !quick.simple ? ui.canvas.value?.querySelector<HTMLElement>(
      area === 'page' ? '[data-theme-nav]' : '[data-theme-page]') : undefined
    const ownNav = area === 'navigation' ? ui.canvas.value?.querySelector<HTMLElement>('[data-theme-nav]') : undefined
    let moved = false
    listen(e => {
      const pos = inPlane(parent, asPoint(e))
      let dx = pos.x - start.x, dy = pos.y - start.y
      if (!moved && (quick.simple ? Math.hypot(e.clientX - event.clientX, e.clientY - event.clientY) < 4 : Math.abs(dx) + Math.abs(dy) < .5)) return
      moved = true
      if (handle === 'rotate') {
        let value = (angle + (Math.atan2(pos.y - center.y, pos.x - center.x) - angleStart) * 180 / Math.PI) % 360
        if (e.shiftKey) value = Math.round(value / 15) * 15
        node.rotation = round(value)
        return
      }
      const tolerance = snap.value && !e.altKey ? 5 : -1
      if (handle === 'move') {
        const rect = other?.getBoundingClientRect()
        const inside = (box?: DOMRect) => box && e.clientX >= box.left && e.clientX <= box.right &&
          e.clientY >= box.top && e.clientY <= box.bottom
        // 悬浮导航覆盖在页面上，在导航内移动控件时不能落进下方页面。
        over.value = !e.altKey && inside(rect) && !inside(ownNav?.getBoundingClientRect())
          ? (area === 'page' ? 'navigation' : 'page') : undefined
        if (e.shiftKey) { if (Math.abs(dx) > Math.abs(dy)) dy = 0; else dx = 0 }
        const x = nearby(edges(initial.x + dx, initial.width), xs, tolerance)
        const y = nearby(edges(initial.y + dy, initial.height), ys, tolerance)
        guides.value = {x: x?.at, y: y?.at}
        for (const item of rows) {
          shiftBox(item.row, item.box, dx + (x?.offset ?? 0), dy + (y?.offset ?? 0), parent, item.offset, quick.simple)
        }
        return
      }

      // 在图层自身旋转坐标系里改变尺寸，固定对边或对角点，Shift 保持宽高比。
      const xDir = handle.includes('w') ? -1 : handle.includes('e') ? 1 : 0
      const yDir = handle.includes('n') ? -1 : handle.includes('s') ? 1 : 0
      const delta = spin(dx, dy, -angle)
      const x = !angle && xDir ? nearby([initial.x + (xDir > 0 ? initial.width : 0) + dx], xs, tolerance) : undefined
      const y = !angle && yDir ? nearby([initial.y + (yDir > 0 ? initial.height : 0) + dy], ys, tolerance) : undefined
      guides.value = {x: x?.at, y: y?.at}
      let width = clamp(initial.width + xDir * (delta.x + (x?.offset ?? 0)), 1, 16384)
      let height = clamp(initial.height + yDir * (delta.y + (y?.offset ?? 0)), 1, 16384)
      if (e.shiftKey && initial.width && initial.height) {
        if (xDir) height = width * initial.height / initial.width
        else width = height * initial.width / initial.height
      }
      if (keepSphere) {
        const room = (dir: number, middle: number, span: number, size: number) => dir === 0
          ? 2 * Math.min(middle, span - middle) : (dir < 0 ? middle : span - middle) + size / 2
        const w = room(xDir, center.x, parent.clientWidth, initial.width)
        const h = room(yDir, center.y, parent.clientHeight, initial.height)
        const factor = Math.min(1, w / width, h / height)
        width = e.shiftKey ? width * factor : Math.min(width, w)
        height = e.shiftKey ? height * factor : Math.min(height, h)
      }
      const d = spin(xDir * (width - initial.width) / 2, yDir * (height - initial.height) / 2, angle)
      setBox(node, {x: center.x + d.x - width / 2, y: center.y + d.y - height / 2, width, height}, parent)
    }, e => {
      ui.transfer(area === 'page' ? 'navigation' : 'page/' + model.current, asPoint(e), selection)
    })
  }
  onBeforeUnmount(() => stop?.())
  return reactive({host, marquee, snap, guides, over, active, pointer, empty})
}
