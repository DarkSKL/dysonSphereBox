import {point, transfer} from './planet'
import {importGame, resolveBands} from './game'
import {checked} from './draft'
import {audit} from './inspection'
import {keepOffsets, transformed, transformSteps, type Proposal} from './placement'
import {Workshop} from './store'
import type {Design, Entity, Site} from './types'

// =============== 相对蓝图的首次定位 ===============
// 游戏码没有绝对经纬度。密铺图即使纬带相符，在带内平移一两行也可能超出带长或分拣器跨度。
// 仅首次打开时尝试邻近的完整落点。工程恢复、手动点选和经纬度放置始终使用指定坐标。
export function importNearby(doc: Parameters<typeof importGame>[0], target = point()): Design {
  const initial = checked(importGame(doc, target))
  const size = initial.entities.length
  const origin = initial.origin
  // 限制首次导入的额外几何工作量。大图直接落在最近兼容纬带，仍可按帧执行完整的施工检查。
  if (!origin || size > 2048 || !keepOffsets(initial.entities)) return initial
  const valid = (d: Design) => !audit(new Workshop(d), 1).some((f) => f.kind === 'error')
  if (valid(initial)) return initial
  const scale = doc.areas.find((a) => a.index === doc.primaryAreaIndex)!.areaSegments / 200
  const seen = new Set([origin.anchor.x + '/' + origin.anchor.y])
  let budget = 8192 - size
  const probe = (east: number, north: number) => {
    const cursor = point(target.x + east / scale, target.y + north)
    const band = resolveBands(origin.header, cursor).get(doc.primaryAreaIndex)!
    const key = band.x + '/' + band.start
    if (seen.has(key) || Math.abs(band.start - origin.anchor.y) > 5 || budget < size) return
    seen.add(key)
    budget -= size
    let candidate: Design
    try {
      candidate = importGame(doc, cursor)
    } catch {
      // 原始几何已通过字段检查。换行后小数端点可能越过极点，跳过这个候选。
      return
    }
    return valid(candidate) ? candidate : undefined
  }
  for (let d = 1; d <= 5 && budget >= size; d++) {
    const match = probe(0, -d) ?? probe(0, d) ?? (d === 1 ? (probe(-1, 0) ?? probe(1, 0)) : undefined)
    if (match) return match
  }
  return initial
}

// =============== 大选区的连续预览 ===============
// 拖动时只变换少量轮廓点。停稳后按帧完成全量校验，点击时锁住这一次目标坐标，允许 Esc 取消。
export interface Stamp {
  nodes: Entity[]
  anchor: Site
  keepOffsets?: boolean
}
interface Request {
  store: Workshop
  stamp: Stamp
  target: Site
  turn: number
  move: boolean
  align: boolean
}
export interface TransferState extends Request {
  revision: number
  preview: Entity[]
  progress: number
  plan?: Proposal
  locked: boolean
}

function same(a: TransferState, b: Request): boolean {
  const p = a.target,
    q = b.target
  return (
    a.stamp === b.stamp &&
    a.store === b.store &&
    a.revision === b.store.revision &&
    a.turn === b.turn &&
    a.move === b.move &&
    a.align === b.align &&
    p.x === q.x &&
    p.y === q.y &&
    p.h === q.h
  )
}

export class TransferCheck {
  private delay = 0
  private frame = 0
  private task?: TransferState
  private start?: () => void
  get locked(): boolean {
    return !!this.task?.locked
  }
  cancel(): void {
    if (this.delay) window.clearTimeout(this.delay)
    if (this.frame) window.cancelAnimationFrame(this.frame)
    this.frame = this.delay = 0
    this.task = this.start = undefined
  }
  /** 松手时若检查尚未结束，优先处理当前点。点击之后的指针位置不能更改待提交的图纸。 */
  lock(): boolean {
    if (!this.task || this.task.plan) return false
    this.task.locked = true
    if (this.delay) {
      window.clearTimeout(this.delay)
      this.start?.()
    }
    return true
  }
  read(request: Request, notify: (s: TransferState) => void, outline = true): TransferState {
    if (this.task && same(this.task, request)) return this.task
    this.cancel()
    const {store, stamp, target, turn, move, align} = request
    const {nodes, anchor} = stamp
    const state: TransferState = {
      ...request,
      revision: store.revision,
      preview: [],
      progress: 0,
      locked: false,
    }
    this.task = state
    if (nodes.length <= 768) {
      state.plan = transformed(store, nodes, anchor, target, turn, move, align)
      state.progress = 100
      return state
    }
    if (outline) {
      const shift = transfer(anchor, target, turn, align)
      for (let i = 0; i < 768; i++) {
        const n = nodes[Math.round((i * (nodes.length - 1)) / 767)]
        state.preview.push({...n, ...shift(n)})
      }
    }
    const steps = transformSteps(store, nodes, anchor, target, turn, move, align)
    const next = () => {
      this.frame = 0
      if (this.task !== state) return
      if (state.revision !== store.revision) return this.cancel()
      const end = performance.now() + 4.5
      do {
        const part = steps.next()
        if (part.done) {
          state.plan = part.value
          state.progress = 100
          state.preview = []
          notify(state)
          return
        }
        state.progress = Math.floor(part.value * 100)
      } while (performance.now() < end)
      this.frame = window.requestAnimationFrame(next)
      notify(state)
    }
    this.start = () => {
      this.start = undefined
      this.delay = 0
      this.frame = window.requestAnimationFrame(next)
    }
    this.delay = window.setTimeout(this.start, 64)
    return state
  }
}
