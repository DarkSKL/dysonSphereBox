import type { Point } from './host'

// =============== 外壳与命中轮廓 ===============
// 球窝、缩放路径和原生区域复用同一组圆角，外侧只包含可见的半像素描边。
export function corners(w: number, h: number, inset: number, r: number) {
  const corner = Math.max(0, Math.min(16, h / 2, (w - inset - r) / 2))
  return { corner, near: Math.min(corner, (inset - r) * .75) }
}

export function hitOutline(w: number, h: number, inset: number, r: number): Point[] {
  const pad = .5
  const { corner, near } = corners(w, h, inset, r)
  const left = -pad
  const right = w + pad
  const top = -pad
  const bottom = h + pad
  const d = corner + pad
  const n = near + pad
  const points: Point[] = [{ x: left, y: top + n }]

  // 按原轮廓的二次贝塞尔曲线采样四个圆角。
  function turn(control: Point, end: Point): void {
    const start = points[points.length - 1]
    for (let i = 1; i <= 4; i += 1) {
      const t = i / 4
      const s = 1 - t
      points.push({
        x: s * s * start.x + 2 * s * t * control.x + t * t * end.x,
        y: s * s * start.y + 2 * s * t * control.y + t * t * end.y,
      })
    }
  }

  turn({ x: left, y: top }, { x: left + n, y: top })
  // 半圆接触线宽 2px，窗口应包含金色内沿，不占据球与内沿之间的缝隙。
  const lip = Math.max(0, r - 1)
  points.push({ x: inset - lip, y: top })
  for (let i = 0; i <= 24; i += 1) {
    const angle = Math.PI - i * Math.PI / 24
    points.push({ x: inset + lip * Math.cos(angle), y: lip * Math.sin(angle) })
  }
  points.push({ x: inset + lip, y: top }, { x: right - d, y: top })
  turn({ x: right, y: top }, { x: right, y: top + d })
  points.push({ x: right, y: bottom - d })
  turn({ x: right, y: bottom }, { x: right - d, y: bottom })
  points.push({ x: left + d, y: bottom })
  turn({ x: left, y: bottom }, { x: left, y: bottom - d })
  return points
}
