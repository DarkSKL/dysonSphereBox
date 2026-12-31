import { send, type Circle, type Point } from './host'

type Shapes = { circles: Circle[]; polygons: Point[][] }

// =============== 原生命中区域 ===============
// 视口位置变化时合并到一帧发送；CSS 位移及裁切动画期间继续采样，
// 稳定时停止采样。球的表情、光效及扇区高亮不会触发消息。
export function createRegionReporter(
  field: HTMLElement,
  movingElements: Element[],
  measure: () => Shapes,
) {
  const transitions = new Map<EventTarget, Set<string>>()
  const layoutProperties = new Set(['left', 'top', 'width', 'height', 'clip-path'])
  let enabled = false
  let frame = 0
  let last = ''

  function publish(): void {
    const width = field.clientWidth
    const height = field.clientHeight
    if (!width || !height) return
    const shapes = enabled ? measure() : { circles: [], polygons: [] }
    const circles = shapes.circles.map(({ x, y, r }) => ({ x: round(x), y: round(y), r: round(r) }))
    const polygons = shapes.polygons.map(polygon => polygon.map(({ x, y }) => ({ x: round(x), y: round(y) })))
    const signature = JSON.stringify([width, height, circles, polygons])
    if (signature === last) return
    last = signature
    send({ type: 'regions', width, height, circles, polygons })
  }

  function queue(): void {
    if (!enabled || frame) return
    frame = requestAnimationFrame(() => {
      frame = 0
      publish()
      if (transitions.size) queue()
    })
  }

  function onTransition(event: TransitionEvent): void {
    if (!event.target || !movingElements.includes(event.target as Element) || !layoutProperties.has(event.propertyName)) return
    if (event.type === 'transitionrun') {
      if (!enabled) return
      const properties = transitions.get(event.target) ?? new Set<string>()
      properties.add(event.propertyName)
      transitions.set(event.target, properties)
    } else {
      const properties = transitions.get(event.target)
      properties?.delete(event.propertyName)
      if (!properties?.size) transitions.delete(event.target)
    }
    queue()
  }

  const events = ['transitionrun', 'transitionend', 'transitioncancel'] as const
  for (const event of events) field.addEventListener(event, onTransition)
  return {
    queue,
    // 拖动和轮盘在动画帧内直接提交，合并尚未执行的单次测量。
    sample() {
      if (!enabled) return
      if (frame && !transitions.size) {
        cancelAnimationFrame(frame)
        frame = 0
      }
      publish()
    },
    refresh() {
      last = ''
      publish()
    },
    setEnabled(next: boolean) {
      if (enabled === next) return
      enabled = next
      cancelAnimationFrame(frame)
      frame = 0
      transitions.clear()
      publish()
    },
    destroy() {
      cancelAnimationFrame(frame)
      for (const event of events) field.removeEventListener(event, onTransition)
    },
  }
}

function round(value: number): number {
  return Math.round(value * 4) / 4
}

export function circleFor(el: Element): Circle {
  const { left, top, width, height } = el.getBoundingClientRect()
  return { x: left + width / 2, y: top + height / 2, r: Math.min(width, height) / 2 }
}

export function menuOutline(rect: DOMRect, scale: number): Point[] {
  const radius = Math.min(4 * scale, rect.width / 2, rect.height / 2)
  const corners = [
    { x: rect.right - radius, y: rect.top + radius },
    { x: rect.right - radius, y: rect.bottom - radius },
    { x: rect.left + radius, y: rect.bottom - radius },
    { x: rect.left + radius, y: rect.top + radius },
  ]
  return corners.flatMap(({ x, y }, corner) => Array.from({ length: 5 }, (_, i) => {
    const angle = (corner - 1) * Math.PI / 2 + i * Math.PI / 8
    return { x: x + Math.cos(angle) * radius, y: y + Math.sin(angle) * radius }
  }))
}

// =============== 轮廓裁切 ===============
// 圆心固定在卡片的一条边上，轮廓最多取半圈。预先计算法向量，留足 96 个顶点中的圆角和球窝份额。
const sides = 80
const normals = Array.from({ length: sides }, (_, i) => {
  const angle = i * 2 * Math.PI / sides
  return { dx: Math.cos(angle), dy: Math.sin(angle) }
})

// 一个凹多边形覆盖卡片、球窝和边缘手柄。将近似误差均分到圆内外，收起后不留下透明热区。
const clipRatio = 2 / (1 + 1 / Math.cos(Math.PI / sides))
export function clipCard(points: Point[], rect: DOMRect, clipPath: string, scale: number): Point[] {
  const clip = /^circle\(([\d.]+)px at ([\d.]+)px ([\d.]+)px\)$/.exec(clipPath)
  if (clip) {
    // 浏览器返回的是缩放前的裁切半径和圆心，轮廓与 DOMRect 已是屏幕 CSS 像素。
    const [radius, x, y] = clip.slice(1).map(value => Number(value) * scale)
    if (!radius) return []
    const cx = rect.left + x
    const cy = rect.top + y
    // 仅在动画切到轮廓时做圆形裁切。稳定后的卡片随球拖动只需平移各顶点。
    if (points.some(point => (point.x - cx) ** 2 + (point.y - cy) ** 2 > radius ** 2)) {
      const reach = radius * clipRatio
      for (const { dx, dy } of normals) {
        points = clipHalfPlane(points, point => reach - (point.x - cx) * dx - (point.y - cy) * dy)
        if (!points.length) return points
      }
    }
  }
  points = clipHalfPlane(points, point => point.x)
  points = clipHalfPlane(points, point => point.y)
  points = clipHalfPlane(points, point => document.documentElement.clientWidth - point.x)
  return clipHalfPlane(points, point => document.documentElement.clientHeight - point.y)
}

function clipHalfPlane(points: Point[], distance: (point: Point) => number): Point[] {
  if (!points.length) return points
  const clipped: Point[] = []
  let previous = points[points.length - 1]
  let before = distance(previous)
  for (const point of points) {
    const after = distance(point)
    if ((before < 0) !== (after < 0)) {
      const ratio = before / (before - after)
      clipped.push({ x: previous.x + (point.x - previous.x) * ratio, y: previous.y + (point.y - previous.y) * ratio })
    }
    if (after >= 0) clipped.push(point)
    previous = point
    before = after
  }
  return clipped
}
