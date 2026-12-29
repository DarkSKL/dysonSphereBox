import {computed, ref, shallowRef} from 'vue'
import {byType, clone, containers, defaultBox, descendants, keyOf, makeLayer} from '../services/theme/catalog'
import {absolute, effectiveLayout} from '../services/theme/layout'
import {initialSphereX, sphereFrame} from '../services/theme/sphere-frame'
import type {Layer, Surface} from '../services/theme/types'
import {clearUnused, duplicateTree, type Located, type StudioDocument} from './document'
import {asLayer, clamp, inPlane, nodeBox, samePlane, setBox, shiftBox, union, type Bounds, type Point} from './geometry'

export type Alignment = 'left' | 'right' | 'top' | 'bottom' | 'centerX' | 'centerY' | 'gapX' | 'gapY'
export type Order = 'front' | 'back' | 'up' | 'down'
interface InsertOptions {
  target?: string
  point?: Point
  asset?: string
  companion?: Layer
  floating?: boolean
  separate?: boolean
}

// =============== 画布操作 ===============
// 说明：修改文档树中的节点。一次命令在历史中占一笔，复制仅存在本进程的内存里。
export function createCommands(model: StudioDocument, warn: (message: string) => void) {
  const canvas = shallowRef<HTMLElement>()
  const clipboard = ref<Layer[]>([])
  const canGroup = computed(() => model.editable.length >= 2 && samePlane(model.editable))
  const element = (id: string) => canvas.value?.querySelector<HTMLElement>('[data-layer="' + CSS.escape(id) + '"]') ?? undefined
  const plane = (surface: Surface = model.root) => {
    const layer = asLayer(surface)
    if (layer) return element(layer.id)?.querySelector<HTMLElement>(':scope > .layer-body')
    return canvas.value?.querySelector<HTMLElement>(model.area === 'navigation' ? '[data-theme-nav]' : '[data-theme-page]')
  }
  const measure = (item: Located) => nodeBox(item, element(item.node.id))
  function rootsOnly(rows = model.editable) {
    const already = new Set(rows.flatMap(row => descendants(row.node.children).map(node => node.id)))
    return rows.filter(row => !already.has(row.node.id))
  }
  function removeFromTree(row: Located) {
    const children = row.parent.children
    const at = children?.findIndex(n => n.id === row.node.id) ?? -1
    if (at >= 0) children?.splice(at, 1)
  }
  function containerForClick(): Surface {
    const row = model.selected.at(-1)
    if (!row || row.locked) return model.root
    return containers.has(row.node.type) ? row.node : row.parent
  }
  function add(type: string, {target, point, asset, companion, floating, separate}: InsertOptions = {}) {
    if (model.area === 'page' && !model.page) model.addPage()
    const parent = target === undefined ? containerForClick() : (model.lookup.get(target)?.node ?? model.root)
    if (asLayer(parent) && !containers.has(asLayer(parent)!.type)) return
    const parentID = asLayer(parent)?.id
    if (parentID && model.lookup.get(parentID)?.locked) { warn('请先解锁目标容器'); return }
    model.transaction(() => {
      const node = makeLayer(type)
      if (asset) node.props = {source: asset, fit: 'contain'}
      // 手写的单个控件可能没有显式实例。只有用户主动拆出旁边的控件时，才为它们补上同一个编号。
      if (companion && !companion.instance) model.assignInstance(companion, '')
      model.assignInstance(node, separate ? '' : companion?.instance, parent)
      const layout = effectiveLayout(parent)
      const items = parent.children ??= []
      const frame = node.frame!
      if (type === 'game.home.scene' && parent === model.page && (model.page.adapt !== 'scale' || floating)) {
        // 页面级独立球体不挤压主控或列表。拖入时以落点为球心，点击添加时避开左侧输入区。
        const host = plane(parent)
        node.frame = point && host?.clientWidth && host.clientHeight
          ? sphereFrame(point.x / host.clientWidth, point.y / host.clientHeight)
          : sphereFrame(initialSphereX(items))
      } else if (layout.type === 'free' || floating) {
        const host = plane(parent)
        const x = (host?.clientWidth || model.page?.width || 1280)
        const y = (host?.clientHeight || model.page?.height || 760)
        const width = Math.min(frame.width!, x)
        const height = Math.min(frame.height!, y)
        const shift = items.length % 8 * 16
        const left = point ? point.x - width / 2 : floating ? (x - width) / 2 + shift : 32 + shift
        const top = point ? point.y - height / 2 : floating ? (y - height) / 2 + shift : 32 + shift
        if (floating && host) { frame.anchorX = 'center'; frame.anchorY = 'center' }
        setBox(node, {width, height, x: clamp(left, 0, x - width), y: clamp(top, 0, y - height)}, floating ? host ?? undefined : undefined)
      } else {
        if (layout.type !== 'row') delete frame.width
        if (byType.get(type)?.part.kind === 'results') { frame.grow = 1; delete frame.height; if (separate) delete frame.width }
        frame.position = 'flow'
      }
      node.z = Math.max(0, ...items.map(n => n.z ?? 0))
      items.push(node)
      model.select(node.id)
    })
  }
  function remove() {
    if (!model.editable.length) return
    model.transaction(() => {
      rootsOnly().forEach(removeFromTree)
      clearUnused(model.doc)
      model.select()
    })
  }
  function copy() { clipboard.value = clone(rootsOnly(model.selected).map(row => row.node)) }
  function paste(repeat = false) {
    if (!clipboard.value.length) return
    if (model.area === 'page' && !model.page) model.addPage()
    if (model.area === 'navigation') model.ensureNav()
    model.transaction(() => {
      const items = duplicateTree(model.doc, clipboard.value)
      const parent = model.selected.at(-1)?.parent ?? model.root
      const children = parent.children ??= []
      for (const node of items) {
        node.locked = false
        if (effectiveLayout(parent).type === 'free' || node.frame?.position === 'absolute') {
          const frame = node.frame ??= {}
          const step = frame.unit ? 1.5 : 16
          frame.x = Math.min(16384, (frame.x ?? 0) + step)
          frame.y = Math.min(16384, (frame.y ?? 0) + step)
        }
        children.push(node)
      }
      model.selection = items.map(item => item.id)
      model.inspector = 'properties'
      if (repeat) clipboard.value = clone(items)
    })
  }
  function duplicate() { if (model.selected.length) { copy(); paste(true) } }
  function order(action: Order) {
    const items = rootsOnly()
    if (!samePlane(items)) return warn('请先选择同一个容器里的图层')
    model.transaction(() => {
      const parent = items[0].parent
      const nodes = [...(parent.children ?? [])].sort((a, b) => (a.z ?? 0) - (b.z ?? 0))
      const up = action === 'front' || action === 'up'
      const ids = new Set(items.map(i => i.node.id))
      const steps = action === 'up' || action === 'down' ? 1 : nodes.length
      if (up) nodes.reverse()
      for (let i = 0; i < steps; i++) {
        for (let j = 1; j < nodes.length; j++) {
          if (ids.has(nodes[j].id) && !ids.has(nodes[j - 1].id)) {
            const previous = nodes[j - 1]
            nodes[j - 1] = nodes[j]
            nodes[j] = previous
          }
        }
      }
      if (up) nodes.reverse()
      nodes.forEach((n, i) => { n.z = i })
      parent.children = nodes
    })
  }
  function group() {
    if (!canGroup.value) return warn('请选择同一容器里的两个或更多未锁定图层')
    const rows = [...model.editable].sort((a,b) => a.index - b.index)
    const parent = rows[0].parent
    const boxes = rows.map(measure)
    const rect = union(boxes)
    model.transaction(() => {
      const node: Layer = {id: keyOf('group'), type: 'group', title: '分组', layout: {type: 'free'},
        z: Math.max(...rows.map(row => row.node.z ?? 0)), children: rows.map(row => row.node)}
      setBox(node, rect)
      rows.forEach((row, i) => {
        removeFromTree(row)
        const box = boxes[i]
        setBox(row.node, {...box, x: box.x - rect.x, y: box.y - rect.y})
      })
      parent.children!.splice(rows[0].index, 0, node)
      model.select(node.id)
    })
  }
  function moveTo(target: string, rows = rootsOnly()) {
    const dest = target ? model.lookup.get(target)?.node : model.root
    if (!dest || (target && !model.containerOptions.some(row => row.node.id === target))) return
    const host = plane(dest)
    const boxes: Bounds[] = rows.map(row => {
      const el = element(row.node.id), box = measure(row)
      if (!el || !host) return box
      const rect = el.getBoundingClientRect()
      const center = inPlane(host, {x: rect.left + rect.width / 2, y: rect.top + rect.height / 2})
      return {...box, x: center.x - box.width / 2, y: center.y - box.height / 2}
    })
    model.transaction(() => {
      for (const [i,row] of rows.entries()) {
        if (row.parent === dest) continue
        removeFromTree(row)
        const list = dest.children ??= []
        list.push(row.node)
        if (effectiveLayout(dest).type === 'free') {
          const b = boxes[i]
          if (host && (b.x + b.width < 1 || b.x >= host.clientWidth || b.y + b.height < 1 || b.y >= host.clientHeight)) {
            b.x = 12 * i; b.y = 12 * i
          }
          setBox(row.node, b)
        } else row.node.frame = {position: 'flow', height: boxes[i].height}
      }
    })
  }

  // =============== 跨画布移动 ===============
  // 导航栏和页面可互相接收原控件。保留 id 与业务实例，同组搜索和结果不因换位置而断开。
  function transfer(destination: string, point?: Point, rows = rootsOnly()) {
    if (!rows.length) return
    const toNav = destination === 'navigation'
    const page = model.doc.pages?.find(p => 'page/' + p.id === destination)
    if (!toNav && !page) return
    const boxes = rows.map(measure)
    const bounds = union(boxes)
    const host = canvas.value?.querySelector<HTMLElement>(toNav ? '[data-theme-nav]' : '[data-theme-page]')
    const cursor = host && point ? inPlane(host, point) : undefined
    model.transaction(() => {
      if (toNav && !model.doc.navigation && !host) {
        const nav = model.ensureNav()
        Object.assign(nav, {dock: 'top', direction: 'horizontal', height: 60})
        delete nav.width
      }
      const nav = toNav ? model.ensureNav() : undefined
      if (nav?.dock === 'hidden') { nav.dock = 'top'; nav.height = 60; delete nav.width; nav.direction = 'horizontal' }
      const dest = nav ?? page!
      const vertical = nav && ['left', 'right'].includes(nav.dock ?? 'left')
      const width = (toNav || page === model.page ? host?.clientWidth : 0) ||
        (nav ? nav.frame?.width ?? nav.width ?? (vertical ? 164 : model.page?.width) : page?.width) || 1280
      const height = (toNav || page === model.page ? host?.clientHeight : 0) ||
        (nav ? nav.frame?.height ?? nav.height ?? (vertical ? model.page?.height : 60) : page?.height) || 760
      rows.forEach((row, i) => {
        const node = row.node, b = boxes[i]
        const [defaultWidth, defaultHeight] = defaultBox(node.type)
        // 栏中不继承原有工具栏的伸展宽度，以免搜索框覆盖所有菜单。
        const natural = !node.frame?.width && !absolute(node, effectiveLayout(row.parent))
        const w = Math.min(Math.max(width - 12, 1), natural ? defaultWidth : b.width || defaultWidth)
        const h = Math.min(Math.max(height - 12, 1), b.height || defaultHeight)
        const x = cursor ? cursor.x - w / 2 + b.x - bounds.x : nav && !vertical ? width - w - 14 - i * 14 : 12 + i * 14
        const y = cursor ? cursor.y - h / 2 + b.y - bounds.y : nav ? vertical ? height - h - 14 - i * 14 : (height - h) / 2 : 12 + i * 14
        removeFromTree(row)
        ;(dest.children ??= []).push(node)
        setBox(node, {x: clamp(x, 0, width - w), y: clamp(y, 0, height - h), width: w, height: h})
        if (nav && !cursor) {
          if (vertical) { node.frame!.anchorY = 'end'; node.frame!.y = Math.max(-height + h, -14 - i * 14) }
          else { node.frame!.anchorX = 'end'; node.frame!.x = Math.max(-width + w, -14 - i * 14) }
        }
      })
      if (nav) model.editArea('navigation')
      else model.switchPage(page!.id)
      model.selection = rows.map(r => r.node.id)
      model.inspector = 'properties'
    })
  }
  function ungroup() {
    const row = model.editable[0]
    if (!row || !containers.has(row.node.type) || !row.node.children?.length) return
    const list = row.node.children.map(node => model.lookup.get(node.id)!)
    const host = plane(row.parent)
    const boxes = list.map(child => {
      const el = element(child.node.id)
      const box = measure(child)
      if (!el || !host) return box
      const rect = el.getBoundingClientRect()
      const center = inPlane(host, {x: rect.left + rect.width / 2, y: rect.top + rect.height / 2})
      return {...box, x: center.x - box.width / 2, y: center.y - box.height / 2}
    })
    model.transaction(() => {
      row.parent.children!.splice(row.index, 1, ...list.map(i => i.node))
      list.forEach((child, i) => {
        setBox(child.node, boxes[i])
        child.node.rotation = ((child.node.rotation ?? 0) + (row.node.rotation ?? 0)) % 360
      })
      model.selection = list.map(i => i.node.id)
    })
  }
  function align(action: Alignment) {
    const rows = model.editable
    if (!samePlane(rows) || rows.length < 2) return warn('请选择同一容器内的多个图层')
    const planeElement = plane(rows[0].parent)
    const measured = rows.map(row => ({node: row.node, rect: measure(row)}))
    const bounds = union(measured.map(row => row.rect))
    if (action === 'gapX' || action === 'gapY') {
      if (rows.length < 3) return warn('等间距分布至少需要三个图层')
      const axis = action === 'gapX' ? 'x' : 'y', side = action === 'gapX' ? 'width' : 'height'
      measured.sort((a, b) => a.rect[axis] - b.rect[axis])
      const distance = (bounds[side] - measured.reduce((sum, next) => sum + next.rect[side], 0)) / (rows.length - 1)
      let cursor = bounds[axis]
      for (const {rect} of measured) { rect[axis] = cursor; cursor += distance + rect[side] }
    } else for (const {rect} of measured) {
      switch (action) {
        case 'left': rect.x = bounds.x; break
        case 'right': rect.x = bounds.x + bounds.width - rect.width; break
        case 'centerX': rect.x = bounds.x + (bounds.width - rect.width) / 2; break
        case 'top': rect.y = bounds.y; break
        case 'bottom': rect.y = bounds.y + bounds.height - rect.height; break
        case 'centerY': rect.y = bounds.y + (bounds.height - rect.height) / 2; break
      }
    }
    model.transaction(() => measured.forEach(({node, rect}) => setBox(node, rect, planeElement ?? undefined)))
  }
  function nudge(x: number, y: number, simple = false) {
    const rows = rootsOnly().map(row => ({row, box: measure(row)}))
    model.transaction(() => rows.forEach(({row, box}) => {
      shiftBox(row, box, x, y, plane(row.parent) ?? undefined, undefined, simple)
    }))
  }
  function toggle(property: 'hidden' | 'locked', item?: Layer) {
    const nodes = item ? [item] : model.selected.map(row => row.node)
    const next = !nodes.every(layer => layer[property])
    model.transaction(() => nodes.forEach(layer => { layer[property] = next }))
  }
  return {canvas, clipboard, canGroup, plane, element, measure, rootsOnly, add, remove, copy, paste, duplicate,
    group, ungroup, order, align, moveTo, transfer, nudge, toggle}
}
export type StudioCommands = ReturnType<typeof createCommands>
