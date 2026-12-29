// 文件职责：把容器指针输入转换为相机指令、恒星选择和悬停投影。
// 使用：容器统一捕获拖拽，场景在本帧投影完成后刷新悬停。WebGL 与降级画布共用交互。
// 边界：只派发恒星索引，选中状态归页面。页面隐藏、丢失捕获和卸载均结束拖拽。

import {Vector2} from 'three'
import type {ChartBody} from './planetary-system'
import type {Orbit} from './orbit'
import type {StarmapHoverInfo} from './types'

interface Handlers {
  pick(x: number, y: number): ChartBody | null
  select(body: ChartBody | null): void
  view(body: ChartBody | null): void
  hover(info: StarmapHoverInfo | null): void
  invalidate(): void
}

interface Drag {
  id: number
  start: Vector2
  last: Vector2
  pan: boolean
  moved: boolean
}

export class ChartControls {
  private readonly events = new AbortController()
  private pointer: Vector2 | null = null
  private drag: Drag | null = null
  private lastHover: StarmapHoverInfo | null = null
  private suppressDouble = false
  private lastTap: {body: ChartBody | null; at: number; point: Vector2} | null = null

  constructor(private readonly host: HTMLElement, private readonly orbit: Orbit, private readonly handlers: Handlers) {
    const {signal} = this.events
    host.addEventListener('pointerdown', this.onDown, {signal})
    host.addEventListener('pointermove', this.onMove, {signal})
    host.addEventListener('pointerleave', this.onLeave, {signal})
    host.addEventListener('pointerup', this.onUp, {signal})
    host.addEventListener('pointercancel', this.onCancel, {signal})
    host.addEventListener('lostpointercapture', this.onCancel, {signal})
    host.addEventListener('dblclick', this.onDoubleClick, {signal})
    host.addEventListener('wheel', this.onWheel, {passive: false, signal})
    host.addEventListener('contextmenu', event => event.preventDefault(), {signal})
  }

  /** 桌面缩放可能改变外接矩形，标签和拾取始终回到布局坐标。 */
  private location(event: MouseEvent): Vector2 {
    const box = this.host.getBoundingClientRect()
    return new Vector2((event.clientX - box.left) * this.orbit.width / Math.max(1, box.width),
      (event.clientY - box.top) * this.orbit.height / Math.max(1, box.height))
  }

  // =============== 手势分流 ===============
  // 说明：只有左键短按可以选择。拖拽越过阈值才移动镜头，保留小幅抖动下的单击和双击。
  private readonly onDown = (event: PointerEvent): void => {
    if (this.drag || (event.button !== 0 && event.button !== 2)) return
    const start = this.location(event)
    this.host.setPointerCapture(event.pointerId)
    this.drag = {id: event.pointerId, start, last: start, moved: false, pan: event.button === 2 || event.shiftKey}
    this.suppressDouble = this.drag.pan
    this.handlers.invalidate()
  }

  private readonly onMove = (event: PointerEvent): void => {
    const drag = this.drag
    if (drag && event.pointerId !== drag.id) return
    const point = this.location(event)
    this.pointer = point
    if (drag) {
      if (!drag.moved && drag.start.distanceToSquared(point) < 16) return
      this.suppressDouble = drag.moved = true
      const dx = point.x - drag.last.x, dy = point.y - drag.last.y
      if (drag.pan) this.orbit.pan(dx, dy)
      else this.orbit.rotate(dx, dy)
      drag.last = point
    }
    this.handlers.invalidate()
  }

  private readonly onUp = (event: PointerEvent): void => {
    const drag = this.drag
    if (!drag || event.pointerId !== drag.id) return
    const point = this.location(event)
    this.drag = null
    this.pointer = event.pointerType === 'touch' ? null : point
    if (!drag.moved && !drag.pan && drag.start.distanceToSquared(point) < 16) {
      // 第一击可能触发抽屉让位和镜头平移。浏览器确认双击前保留原始目标，避免第二击误选邻星。
      const last = this.lastTap
      const body = last && event.timeStamp - last.at < 450 && point.distanceToSquared(last.point) < 16
        ? last.body : this.handlers.pick(point.x, point.y)
      this.lastTap = {body, at: event.timeStamp, point}
      this.handlers.select(body)
    }
    this.handlers.invalidate()
  }

  private readonly onDoubleClick = (event: MouseEvent): void => {
    if (event.button || event.shiftKey || this.suppressDouble) return
    const {x, y} = this.location(event)
    this.handlers.view(this.lastTap ? this.lastTap.body : this.handlers.pick(x, y))
    this.lastTap = null
    this.handlers.invalidate()
  }

  private readonly onWheel = (event: WheelEvent): void => {
    event.preventDefault()
    const {x, y} = this.location(event)
    const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? this.orbit.height : 1
    const leaveSystem = this.orbit.zoom(Math.max(-360, Math.min(360, event.deltaY * unit)), x, y, this.handlers.pick(x, y))
    if (leaveSystem) this.handlers.view(null)
    this.handlers.invalidate()
  }

  private readonly onLeave = (): void => {
    this.pointer = null
    this.handlers.invalidate()
  }

  private readonly onCancel = (event: PointerEvent): void => {
    if (event.pointerId === this.drag?.id) this.clear()
  }

  // =============== 悬停快照 ===============
  // 说明：发出星体中心的容器坐标，镜头运动时同步，静止时不反复触发父组件更新。
  update(wheel: ChartBody | null = null): ChartBody | null {
    const hit = this.pointer && !this.drag ? this.handlers.pick(this.pointer.x, this.pointer.y) : null
    const cursor = this.drag ? 'grabbing' : hit ? 'pointer' : 'grab'
    if (this.host.style.cursor !== cursor) this.host.style.cursor = cursor
    if (hit && 'star' in hit && hit !== wheel) {
      const {x, y} = hit.screen, last = this.lastHover
      if (!last || last.star !== hit.star || last.matched !== hit.matched || Math.abs(x - last.x) + Math.abs(y - last.y) > .1) {
        this.lastHover = {star: hit.star, x, y, distanceToBirth: hit.distance, matched: hit.matched}
        this.handlers.hover(this.lastHover)
      }
    } else if (this.lastHover) {
      this.lastHover = null
      this.handlers.hover(null)
    }
    return hit
  }

  clear(): void {
    this.lastTap = null
    if (this.drag && this.host.hasPointerCapture(this.drag.id)) this.host.releasePointerCapture(this.drag.id)
    this.drag = null
    this.pointer = null
    this.update()
  }

  dispose(): void {
    this.events.abort()
    this.clear()
    this.host.style.removeProperty('cursor')
  }
}
