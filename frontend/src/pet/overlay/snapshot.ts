import { tools, type ToolId } from '../catalog'
import type { Point } from './host'
import { clamp } from './work-areas'
import type { SizePreference } from './tool-resize'

export const defaultPosition: Point = { x: .86, y: .7 }
type ToolSizes = Partial<Record<ToolId, SizePreference>>

export interface Snapshot {
  position: Point
  tool: number | null
  sizes: ToolSizes
  memo?: string
}

// =============== 兼容原有布局快照 ===============
// 此顺序只解释第一版的数字字段，不随轮盘重排。后续新增的工具只需写入稳定标识。
const legacyOrder: readonly ToolId[] = ['calculator', 'encyclopedia', 'blueprint', 'brain', 'monitor', 'notes']

interface StoredLayout {
  v: 1
  memo?: string
  position: Point
  toolId?: ToolId | null
  sizesById?: ToolSizes
  tool: number | null
  sizes: (SizePreference | null)[]
}

// 旧版仍能读取 tool 和 sizes。新页面只在序列化时将选择下标映射回稳定标识。
export function writeSnapshot(position: Point, index: number | null, sizes: ToolSizes, memo = ''): string {
  const toolId = index === null ? null : tools[index][2]
  const legacy = toolId === null ? -1 : legacyOrder.indexOf(toolId)
  const saved: StoredLayout = {
    v: 1,
    memo: memo.slice(0, 240),
    position: { x: Number(position.x.toFixed(5)), y: Number(position.y.toFixed(5)) },
    toolId,
    sizesById: sizes,
    tool: legacy < 0 ? null : legacy,
    sizes: legacyOrder.map(id => sizes[id] ?? null),
  }
  return JSON.stringify(saved)
}

// =============== 快照校验 ===============
// 仅恢复仍在工具表中的项。显式关闭和已移除的工具不能回落到同位置的其他工具。
export function readSnapshot(json: string, initialPosition: Point): Snapshot {
  const fallback: Snapshot = { position: initialPosition, tool: null, sizes: {} }
  if (!json || json.length > 8192) return fallback

  try {
    const raw = JSON.parse(json) as Partial<StoredLayout> | null
    if (raw?.v !== 1) return fallback
    const { position, tool, sizes, toolId, sizesById } = raw
    const previous = typeof tool === 'number' && Number.isInteger(tool) ? legacyOrder[tool] : undefined
    const selected = toolId === undefined ? previous : toolId
    const index = tools.findIndex(([, , id]) => id === selected)
    const restored: ToolSizes = {}
    for (const [, , id] of tools) {
      const legacy = Array.isArray(sizes) ? sizes[legacyOrder.indexOf(id)] : undefined
      const value = sizesById?.[id] ?? legacy
      if (!value) continue
      restored[id] = { width: validSize(value.width), height: validSize(value.height) }
    }
    return {
      position: Number.isFinite(position?.x) && Number.isFinite(position?.y) && position
        ? { x: clamp(position.x, 0, 1), y: clamp(position.y, 0, 1) }
        : fallback.position,
      tool: index < 0 ? null : index,
      sizes: restored,
      memo: typeof raw.memo === 'string' ? raw.memo.slice(0, 240) : '',
    }
  } catch {
    return fallback
  }
}

function validSize(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.min(32768, value) : undefined
}
