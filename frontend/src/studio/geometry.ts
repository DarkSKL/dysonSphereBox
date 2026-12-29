import {effectiveLayout, absolute} from '../services/theme/layout'
import type {Frame, Layer, Surface} from '../services/theme/types'
import type {Located} from './document'

export interface Bounds { x: number; y: number; width: number; height: number }
export interface Point {x: number; y: number}
export const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value))
export const fraction = (a: Frame['anchorX']) => a === 'end' ? 1 : a === 'center' ? .5 : 0
export const round = (n: number) => Math.round(n * 100) / 100
export const union = (boxes: Bounds[]): Bounds => {
  const x = Math.min(...boxes.map(rect => rect.x))
  const y = Math.min(...boxes.map(rect => rect.y))
  return {x, y, width: Math.max(...boxes.map(b => b.x + b.width)) - x, height: Math.max(...boxes.map(b => b.y + b.height)) - y}
}

// 坐标转换只读取当前画布下已登记的图层，适配画布缩放、父级旋转、锚点与滚动区域。
export function inPlane(parent: HTMLElement, point: Point): Point {
  const rect = parent.getBoundingClientRect()
  const matrix = new DOMMatrix()
  for (let node: HTMLElement | null = parent; node; node = node.parentElement) {
    const style = getComputedStyle(node)
    if (style.rotate !== 'none') matrix.rotateSelf(Number.parseFloat(style.rotate))
    if (style.transform !== 'none') {
      const scale = new DOMMatrix(style.transform)
      scale.e = 0
      scale.f = 0
      matrix.preMultiplySelf(scale)
    }
    if (node.hasAttribute('data-design-plane')) break
  }
  const local = new DOMPoint(point.x - rect.left - rect.width / 2, point.y - rect.top - rect.height / 2)
    .matrixTransform(matrix.inverse())
  return {x: local.x + parent.clientWidth / 2 + parent.scrollLeft, y: local.y + parent.clientHeight / 2 + parent.scrollTop}
}

export function nodeBox(row: Located, el?: HTMLElement): Bounds {
  const f = row.node.frame ?? {}
  if (!el?.offsetParent) return {x: f.x ?? 0, y: f.y ?? 0, width: f.width ?? 0, height: f.height ?? 0}
  const parent = el.offsetParent as HTMLElement
  const w = el.offsetWidth, h = el.offsetHeight
  if (absolute(row.node, effectiveLayout(row.parent))) {
    return {x: (parent.clientWidth - w) * fraction(f.anchorX) + (f.x ?? 0),
      y: (parent.clientHeight - h) * fraction(f.anchorY) + (f.y ?? 0), width: w, height: h}
  }
  return {x: el.offsetLeft + (f.x ?? 0), y: el.offsetTop + (f.y ?? 0), width: w, height: h}
}

export function setBox(node: Layer, b: Bounds, parent?: HTMLElement) {
  const frame = node.frame ??= {}
  const left = parent ? (parent.clientWidth - b.width) * fraction(frame.anchorX) : 0
  const top = parent ? (parent.clientHeight - b.height) * fraction(frame.anchorY) : 0
  frame.position = 'absolute'
  frame.x = clamp(round(b.x - left), -16384, 16384)
  frame.y = clamp(round(b.y - top), -16384, 16384)
  frame.width = clamp(round(b.width), 1, 16384)
  frame.height = clamp(round(b.height), 1, 16384)
  if (!parent) { delete frame.anchorX; delete frame.anchorY }
}
export const asLayer = (surface: Surface) => 'type' in surface ? surface as Layer : undefined
export const asPoint = (event: MouseEvent): Point => ({x: event.clientX, y: event.clientY})
export const samePlane = (items: Located[]) => items.length > 0 && items.every(item => item.parent === items[0].parent)

// 拖动自动排列的元素时保留原位置，避免第一下移动就导致相邻工具栏和整列作品重新排版。
export function shiftBox(row: Located, origin: Bounds, x: number, y: number, parent?: HTMLElement, offset?: Point) {
  const frame = row.node.frame ??= {}
  if (absolute(row.node, effectiveLayout(row.parent))) {
    setBox(row.node, {...origin, x: origin.x + x, y: origin.y + y}, parent)
    return
  }
  frame.x = clamp(round((offset?.x ?? frame.x ?? 0) + x), -16384, 16384)
  frame.y = clamp(round((offset?.y ?? frame.y ?? 0) + y), -16384, 16384)
}
export function spin(x: number, y: number, angle: number): Point {
  const rad = Math.PI * angle / 180
  return {x: x * Math.cos(rad) - y * Math.sin(rad), y: y * Math.cos(rad) + x * Math.sin(rad)}
}
