import type {blueprint} from '../../../wailsjs/go/models'
import {isArm, isBelt, isLab, make, modelIds, stackPitch} from './catalog'
import {armCenter, armEnds} from './connections'
import {withCover} from './cover'
import {bearing, cells, clamp, gridKey, mod, point, wrap} from './planet'
import type {Design, GameData, Entity, ImportOrigin, Link, Site} from './types'

// =============== 游戏区域与全球坐标 ===============
// 游戏码描述相对主区域的区域树，单纬带通常没有绝对经纬度。以最接近目标纬度且各区分段吻合的位置作锚点。
// 编辑器草稿直接保留绝对球面坐标，无需反推。原区域内只修改设备参数时保留全部原始区域、地基和扩展字段。
interface Band {
  id: number
  start: number
  x: number
  scale: number
  height: number
}
export function resolveBands(doc: ImportOrigin['header'], target = point(), anchor?: Site): Map<number, Band> {
  const all = new Map(doc.areas.map((a) => [a.index, a]))
  if (all.size !== doc.areas.length) throw Error('蓝图包含重复区域')
  const active = new Set<number>(),
    bands = new Map<number, Band>()
  function visit(id: number): Band {
    const found = bands.get(id)
    if (found) return found
    const a = all.get(id)
    if (!a || active.has(id) || a.areaSegments < 1 || a.areaSegments > 500)
      throw Error('蓝图包含无效区域或循环父子关系')
    active.add(id)
    const parent = id === doc.primaryAreaIndex ? null : visit(a.parentIndex)
    const scale = a.areaSegments / 200
    // 子区相对父区的回归线锚点按父区格距展开，再扣除子区自己的锚点偏移。
    const x = parent ? parent.x + (a.tropicAnchor || 0) / parent.scale - a.anchorLocalOffsetX / scale : 0
    const b = {
      id,
      scale,
      x,
      height: Math.max(1, a.height),
      start: (parent?.start ?? 0) + (parent ? a.anchorLocalOffsetY : 0),
    }
    active.delete(id)
    bands.set(id, b)
    return b
  }
  const root = visit(doc.primaryAreaIndex)
  for (const id of all.keys()) visit(id)
  const chunks = [...bands.values()]
  const bottom = Math.min(...chunks.map((a) => a.start)),
    top = Math.max(...chunks.map((a) => a.start + a.height - 1))
  if (top - bottom > 500) throw Error('区域范围超过原版星球，无法安全投影')
  const low = -250 - bottom,
    high = 250 - top
  const middle = (top + bottom) / 2
  let start = clamp(Math.round(target.y - middle), low, high),
    score = Infinity
  for (let y = low; !anchor && y <= high; y++) {
    let s = Math.abs(y + middle - target.y)
    for (const a of chunks) {
      if (cells(y + a.start) !== a.scale * 1000) s += 1000
      if (cells(y + a.start + a.height - 1) !== a.scale * 1000) s += 1000
    }
    if (s < score) {
      score = s
      start = y
    }
  }
  const shiftX = (Math.round(target.x * root.scale) - Math.floor(all.get(root.id)!.width / 2)) / root.scale
  for (const b of chunks) {
    b.start += anchor?.y ?? start
    b.x = wrap(b.x + (anchor?.x ?? shiftX))
  }
  return bands
}
const place = (b: Band, p: blueprint.Point): Site => {
  const pt = point(wrap(b.x + p.x / b.scale), b.start + p.y, p.z)
  if (![pt.x, pt.y, pt.h].every(Number.isFinite) || Math.abs(pt.y) > 250.01 || pt.h < -4 || pt.h > 80)
    throw Error('存在超出星球范围的建筑')
  pt.y = clamp(pt.y, -250, 250)
  return pt
}
/** 较早的工程只把实际夹爪坐标保存在原始游戏记录里。按当时的区域锚点恢复，不受打开文件时的镜头影响。 */
export function restorePins(design: Design): void {
  if (!design.origin) return
  const {header, anchor} = design.origin
  let bands: Map<number, Band> | undefined
  for (const n of design.entities) {
    if (!n.original || !isArm(n) || !n.input || !n.output || n.input.pin || n.output.pin) continue
    bands ??= resolveBands(header, point(), anchor)
    const band = bands.get(n.original.areaIndex)
    if (!band) throw Error('分拣器原始区域缺失')
    n.input = {...n.input, pin: place(band, n.original.localOffset)}
    n.output = {...n.output, pin: place(band, n.original.localOffset2)}
  }
}
export function importGame(doc: blueprint.Document, target = point()): Design {
  const {buildings, ...header} = doc
  if (!buildings?.length || !doc.areas?.length) throw Error('蓝图未包含建筑')
  const bands = resolveBands(doc, target)
  const ids = new Map<number, number>()
  for (let i = 0; i < buildings.length; i++) {
    const original = buildings[i]
    if (ids.has(original.index) || original.index < 0) throw Error('蓝图的建筑编号存在冲突')
    ids.set(original.index, i + 1)
  }
  const link = (id: number, slot: number, own: number, offset: number): Link | undefined => {
    if (id < 0) return
    const ref = ids.get(id)
    if (!ref) throw Error('找不到建筑连接 #' + id)
    return {id: ref, slot, own, offset}
  }
  const belts = new Map<string, number>()
  const entities = buildings.map((b, i): Entity => {
    const band = bands.get(b.areaIndex)
    if (!band) throw Error('缺少区域 #' + b.areaIndex)
    const loc = place(band, b.localOffset)
    const o = make(b.itemId, loc, i + 1, b.yaw)
    o.model = b.modelIndex
    o.recipe = b.recipeId
    o.filter = b.filterId
    o.tilt = b.tilt
    o.params = b.parameters ?? []
    if (o.item === 2208 && o.params[0] === 1208) o.plan = {resource: 11208}
    o.content = b.content
    o.input = link(b.inputObjIdx, b.inputFromSlot, b.inputToSlot, b.inputOffset)
    o.output = link(b.outputObjIdx, b.outputToSlot, b.outputFromSlot, b.outputOffset)
    o.original = b
    if (isBelt(o)) belts.set(gridKey(o), o.id)
    if (isArm(o)) {
      const end = place(band, b.localOffset2)
      if (o.input) o.input.pin = loc
      if (o.output) o.output.pin = end
      Object.assign(o, armCenter(loc, end))
    }
    return o
  })
  for (const n of entities) {
    if (n.item === 2030 || n.item === 2313) n.parent = belts.get(gridKey(n))
    const host = n.input && entities[n.input.id - 1]
    if (host && (n.item === 2107 || (stackPitch(host.item) && n.input!.slot >= 13))) n.parent = host.id
  }
  const root = bands.get(doc.primaryAreaIndex)!
  return {
    name: doc.name || '导入蓝图',
    description: doc.description ?? '',
    entities,
    origin: {header, anchor: point(root.x, root.start)},
  }
}

// =============== 从选区重新分带 ===============
// 在最大空弧处切开经度，保证跨 180° 的两段带仍然相邻。跨回归线保留每圈等角比例，区域之间只引用直接父区。
interface Layout {
  areas: blueprint.Area[]
  primaryAreaIndex: number
  cursorTargetArea: number
  cursorOffset: blueprint.PointInt
  dragBoxSize: blueprint.PointInt
  bandOf: (p: Site) => Band
}
function layout(poses: readonly Site[]): Layout {
  const xs: number[] = []
  let min = 250,
    max = -250
  for (const p of poses) {
    min = Math.min(min, Math.floor(p.y + 1e-5))
    max = Math.max(max, Math.ceil(p.y - 1e-5))
    xs.push(wrap(p.x))
  }
  xs.sort((a, b) => a - b)
  let cut = xs[0],
    gap = xs[0] + 1000 - xs[xs.length - 1]
  for (let i = 1; i < xs.length; i++) {
    const d = xs[i] - xs[i - 1]
    if (d > gap) {
      cut = xs[i]
      gap = d
    }
  }
  const list: Band[] = []
  const rows = new Map<number, Band>()
  let primary = 0
  for (let y = min; y <= max; y++) {
    const scale = cells(y) / 1000
    let band = list.at(-1)
    if (!band || band.scale !== scale) {
      band = {id: list.length, start: y, scale, x: cut, height: 0}
      list.push(band)
      if (scale > list[primary].scale) primary = band.id
    }
    band.height++
    rows.set(y, band)
  }
  const east = list[primary].scale
  const origin = Math.floor(cut * east + 1e-7) / east
  const width = Math.min(Math.round(east * 1000), Math.ceil((1000 - gap + cut - origin) * east - 1e-6) + 1)
  const areas = list.map((b, i) => {
    b.x = origin
    const parent = i === primary ? -1 : i < primary ? i + 1 : i - 1
    return {
      index: i,
      parentIndex: parent,
      areaSegments: Math.round(b.scale * 200),
      tropicAnchor: 0,
      anchorLocalOffsetX: 0,
      anchorLocalOffsetY: parent < 0 ? 0 : b.start - list[parent].start,
      width: 1 + Math.ceil(((width - 1) * b.scale) / east - 1e-6),
      height: b.height,
    }
  })
  return {
    primaryAreaIndex: primary,
    areas,
    cursorTargetArea: primary,
    cursorOffset: {x: 0, y: 0},
    dragBoxSize: {x: width, y: max - min + 1},
    bandOf: (p) => rows.get(clamp(Math.round(p.y), min, max))!,
  }
}
function local(b: Band, p: Site): blueprint.Point {
  const dx = mod(p.x - b.x, 1000)
  return {x: (dx > 999.99999 ? 0 : dx) * b.scale, y: p.y - b.start, z: p.h}
}
function defaultHeader(createdAt = Date.now()): ImportOrigin['header'] {
  return {
    envelopeVersion: 1,
    binaryVersion: 2,
    patch: 1,
    gameVersion: '0.10.35.29151',
    author: '',
    checksum: '',
    checksumValid: false,
    name: '',
    description: '',
    createdAt: new Date(createdAt).toISOString(),
    areas: [],
    primaryAreaIndex: 0,
    cursorTargetArea: 0,
    cursorOffset: {x: 0, y: 0},
    dragBoxSize: {x: 1, y: 1},
    trailingBytes: 0,
    summary: {buildingCount: 0, areaCount: 0, itemCounts: {}},
  }
}

/** 稳定的编辑器 ID 在出库时一次性映射回原生 index。编辑设置不重新计算已有分拣器的两端姿态。 */
export function exportGame(design: Design): GameData {
  const {name, description, entities, origin} = design
  if (!entities.length) throw Error('请先建造至少一个建筑')
  const header = withCover(origin?.header ?? defaultHeader(design.createdAt), design.cover)
  const retain = !!origin && entities.every((n) => !!n.original)
  if (!retain && header.reform?.rects?.length)
    throw Error('此图纸带有地基，重排区域会改变地基位置。请保存工程或导出建筑选区')
  const lookup = new Map(entities.map((o) => [o.id, o]))
  const index = new Map(entities.map((o, i) => [o.id, retain ? o.original!.index : i]))
  const ref = (id?: number): number => {
    if (id == null) return -1
    const value = index.get(id)
    if (value === undefined) throw Error('存在指向选区外的连接')
    return value
  }
  const poses = new Map<number, [Site, Site]>()
  const sites: Site[] = []
  if (!retain)
    for (const n of entities) {
      const pins = isArm(n) ? armEnds(n, lookup) : undefined
      if (isArm(n) && !pins) throw Error('请先修复分拣器 #' + n.id + ' 的两端连接')
      if (!modelIds[n.item] && !n.original) throw Error('无法导出未识别的建筑 #' + n.item)
      poses.set(n.id, pins ?? [n, n])
      if (pins) sites.push(...pins)
      else sites.push(n)
    }
  const shape = retain ? null : layout(sites)
  const buildings = entities.map((n) => {
    const old = n.original
    const [a, b] = poses.get(n.id) ?? [n, n]
    const band = shape?.bandOf(a)
    // 分拣器两端分别按当地切面编码。高纬度两点的北向可能相差数十度，不能让带端复用另一端的方位角。
    const newArm = isArm(n) && !!band
    const yaw = newArm ? bearing(a, b) : n.yaw
    const yaw2 = newArm ? mod(bearing(b, a) + 180, 360) : yaw
    const mounted = n.parent != null && n.item !== 2030 && n.item !== 2313
    const input = mounted ? n.parent : n.input?.id
    const stacked = isLab(n) || n.item === 2313 || n.item === 2020 || (mounted && n.item !== 2107)
    const keep = retain ? old : undefined
    // 反转已导入的分拣器时互换两端姿态，保留原区域及地基。再次反向仍可恢复原始记录。
    const flipped =
      isArm(n) &&
      keep &&
      keep.outputObjIdx >= 0 &&
      keep.outputObjIdx === ref(input) &&
      keep.inputObjIdx === ref(n.output?.id)
        ? keep
        : undefined
    const record: GameData['buildings'][number] = {
      ...old,
      num: old?.num ?? -102,
      recordLayout: old?.recordLayout || 'v2',
      index: ref(n.id),
      itemId: n.item,
      modelIndex: n.model,
      areaIndex: band ? band.id : old!.areaIndex,
      localOffset: band ? local(band, a) : (flipped?.localOffset2 ?? old!.localOffset),
      localOffset2: band ? local(band, b) : (flipped?.localOffset ?? old!.localOffset2),
      yaw: flipped ? mod(flipped.yaw2 + 180, 360) : yaw,
      tilt: flipped ? -flipped.tilt2 : n.tilt,
      pitch: flipped ? -flipped.pitch2 : (keep?.pitch ?? 0),
      yaw2: flipped ? mod(flipped.yaw + 180, 360) : (keep?.yaw2 ?? yaw2),
      tilt2: flipped ? -flipped.tilt : (keep?.tilt2 ?? 0),
      pitch2: flipped ? -flipped.pitch : (keep?.pitch2 ?? 0),
      outputObjIdx: ref(n.output?.id),
      inputObjIdx: ref(input),
      outputToSlot: n.output?.slot ?? old?.outputToSlot ?? (stacked ? 14 : 0),
      inputFromSlot: n.input?.slot ?? old?.inputFromSlot ?? (stacked ? 15 : n.item === 2107 ? 13 : 0),
      outputFromSlot: n.output?.own ?? old?.outputFromSlot ?? (stacked ? 15 : 0),
      inputToSlot: n.input?.own ?? old?.inputToSlot ?? (stacked ? 14 : isBelt(n) || isArm(n) ? 1 : 0),
      outputOffset: n.output?.offset ?? old?.outputOffset ?? 0,
      inputOffset: n.input?.offset ?? old?.inputOffset ?? 0,
      recipeId: n.recipe,
      filterId: n.filter,
      parameters: Array.from(n.params),
      content: n.content ?? '',
    }
    return record
  })
  const meta = shape
    ? {
        areas: shape.areas,
        primaryAreaIndex: shape.primaryAreaIndex,
        cursorTargetArea: shape.cursorTargetArea,
        cursorOffset: shape.cursorOffset,
        dragBoxSize: shape.dragBoxSize,
      }
    : {}
  return {...header, ...meta, name, description, buildings}
}
