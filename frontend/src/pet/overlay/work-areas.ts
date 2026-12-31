import type { petSizes } from '../size'
import type { Point, WorkArea } from './host'

const viewport = { left: 0, top: 0, right: 1, bottom: 1 }

/** 统一约束视口坐标、归一化位置和环盘展开进度。 */
export function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value))
}

// =============== 显示器工作区 ===============
// 宿主按虚拟桌面归一化到 0..1；首项优先。只在投影到实际视口后计算距离与边界。
export function normalizedAreas(areas?: WorkArea[]): WorkArea[] {
  if (!Array.isArray(areas)) return [viewport]
  const usable = areas.filter(area => area && [area.left, area.top, area.right, area.bottom]
    .every(value => Number.isFinite(value) && value >= 0 && value <= 1)
    && area.left < area.right && area.top < area.bottom)
  return usable.length ? usable : [viewport]
}

/** 恢复位置或跨越屏幕空隙时按实际像素选择最近的工作区，同距时优先使用首屏。 */
export function nearestArea(point: Point, areas: WorkArea[], width: number, height: number): WorkArea {
  let closest = areas[0]
  let distance = Infinity
  for (const area of areas) {
    const dx = point.x - clamp(point.x, area.left * width, area.right * width)
    const dy = point.y - clamp(point.y, area.top * height, area.bottom * height)
    const length = dx * dx + dy * dy
    if (length < distance) {
      distance = length
      closest = area
    }
  }
  return {
    left: closest.left * width, top: closest.top * height,
    right: closest.right * width, bottom: closest.bottom * height,
  }
}

function limitToArea(point: Point, inset: number, area: WorkArea): Point {
  const x = Math.min(inset, (area.right - area.left) / 2)
  const y = Math.min(inset, (area.bottom - area.top) / 2)
  return {
    x: clamp(point.x, area.left + x, area.right - x),
    y: clamp(point.y, area.top + y, area.bottom - y),
  }
}

// =============== 球心与展开空间 ===============
// 说明：悬浮球和工具卡片共用屏幕边界，实际球心可随展开临时内收，拖动记忆只保存自由悬浮的位置。
export interface ShellSpace extends Pick<WorkArea, 'left' | 'top'> {
  width: number
  height: number
  edge: number
  orbit: number
  ball: number
  scale: number
}

export function placePet(
  target: Point, area: WorkArea, dimensions: typeof petSizes[number], expanded: boolean, resizing?: Partial<Point>,
): { floating: Point; center: Point; space: ShellSpace } | undefined {
  const width = area.right - area.left
  const height = area.bottom - area.top
  const edge = Math.min(14, width / 20, height / 20)
  const available = Math.min(width, height) - 2 * edge
  if (available <= 0) return
  // 球径只随档位和可用空间变化，环盘开合期间保持不变。
  const ring = Math.min(dimensions.ring, available)
  const ball = Math.min(dimensions.ball, ring * .46)
  const floating = limitToArea(target, edge + ball / 2, area)
  const center = expanded ? limitToArea({ ...floating, ...resizing }, edge + ring / 2, area) : floating
  return {
    floating, center,
    space: { left: area.left, top: area.top, width, height, edge, orbit: ring / 2, ball, scale: dimensions.scale },
  }
}

// 自由球可跨越边缘完全对齐的相邻工作区；展开菜单仍使用单屏工作区。
export function connectedArea(point: Point, areas: WorkArea[], width: number, height: number, clearance: number): WorkArea {
  const result = nearestArea(point, areas, width, height)
  const pixels = areas.map(area => ({
    left: area.left * width, right: area.right * width,
    top: area.top * height, bottom: area.bottom * height,
  }))
  const merged = new Set<WorkArea>()
  const equal = (a: number, b: number) => Math.abs(a - b) < .5
  let changed = true
  while (changed) {
    changed = false
    for (const area of pixels) {
      if (merged.has(area)) continue
      const horizontal = equal(area.top, result.top) && equal(area.bottom, result.bottom)
        && (equal(area.left, result.right) || equal(area.right, result.left))
      const vertical = equal(area.left, result.left) && equal(area.right, result.right)
        && (equal(area.top, result.bottom) || equal(area.bottom, result.top))
      if (!horizontal && !vertical) continue
      result.left = Math.min(result.left, area.left)
      result.right = Math.max(result.right, area.right)
      result.top = Math.min(result.top, area.top)
      result.bottom = Math.max(result.bottom, area.bottom)
      merged.add(area)
      changed = true
    }
  }
  // 高低错位的相邻屏幕只在球体完整通过的重叠走廊内开放边界。
  for (const area of pixels) {
    const top = Math.max(result.top, area.top)
    const bottom = Math.min(result.bottom, area.bottom)
    const left = Math.max(result.left, area.left)
    const right = Math.min(result.right, area.right)
    const seamX = equal(area.left, result.right) ? area.left : equal(area.right, result.left) ? area.right : undefined
    const seamY = equal(area.top, result.bottom) ? area.top : equal(area.bottom, result.top) ? area.bottom : undefined
    if (seamX !== undefined && Math.abs(point.x - seamX) <= clearance
      && point.y >= top + clearance && point.y <= bottom - clearance) {
      return { left: Math.min(result.left, area.left), right: Math.max(result.right, area.right), top, bottom }
    }
    if (seamY !== undefined && Math.abs(point.y - seamY) <= clearance
      && point.x >= left + clearance && point.x <= right - clearance) {
      return { left, right, top: Math.min(result.top, area.top), bottom: Math.max(result.bottom, area.bottom) }
    }
  }
  return result
}
