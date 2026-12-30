import type {useBlueprintBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {knownItem, modelIds} from '../catalog'
import {coverOf} from '../cover'
import {fields, integer, list, numberIn} from '../input'
import {cells, coords, point, wrap} from '../planet'
import {sorterStage} from '../sorter-hud'
import type {Entity, Site, Slot} from '../types'
import type {
  BuilderCommands,
  BuilderCommand,
  BuilderErrorCode,
  Coordinate,
  GridInfo,
  PanelInfo,
  ProjectInfo,
  SyncInfo,
  ToolInfo,
} from './contract'

// =============== 宿主边界 ===============
export type Workspace = ReturnType<typeof useBlueprintBuilder>
export type Handlers = {
  [K in BuilderCommand]: (input: BuilderCommands[K][0]) => BuilderCommands[K][1] | Promise<BuilderCommands[K][1]>
}
export function failure(code: BuilderErrorCode, message: string) {
  return Object.assign(Error(message), {code})
}
export function itemId(value: number, building = false): number {
  integer(value, 1, 32767)
  if (building ? !modelIds[value] : !knownItem(value)) throw Error(building ? '未知建筑' : '未知物品')
  return value
}
export function target(state: Workspace, id: number): Entity {
  const n = state.work.value.nodes.get(integer(id, 1, 2147483647))
  if (!n) throw Error('找不到建筑 #' + id)
  return n
}
export function targets(state: Workspace, ids: number[], empty = false) {
  const selected = [...new Set(list(ids, 300000))].map((id) => target(state, id))
  if (!empty && !selected.length) throw Error('请选中建筑')
  return selected
}
export function at(p: Coordinate): Site {
  fields(p, 'x y h')
  return point(wrap(numberIn(p.x, -500, 500)), numberIn(p.y, -250, 250), numberIn(p.h === undefined ? 0 : p.h, 0, 40))
}
export function coordinate(p: Site): GridInfo {
  return {x: p.x, y: p.y, h: p.h, longitude: p.x * 0.36, latitude: p.y * 0.36, cells: cells(p.y), coords: coords(p)}
}
export function textField(value: unknown, limit: number): string {
  if (typeof value !== 'string' || value.length > limit) throw Error('文本长度上限为 ' + limit)
  return value
}
export function project({work, ui}: Workspace): ProjectInfo {
  const w = work.value
  return {
    revision: ui.revision,
    name: w.name,
    cover: coverOf(w),
    customCover: !!w.cover,
    description: w.description,
    count: w.nodes.size,
    dirty: w.dirty,
    canUndo: w.canUndo,
    canRedo: w.canRedo,
  }
}
export function panel({ui, showPack}: Workspace): PanelInfo {
  return {
    panel: ui.panel,
    inspector: ui.inspector,
    stationTab: ui.stationTab,
    tab: ui.panel === 'stats' ? ui.tab : ui.panel === 'file' ? ui.tabKey : undefined,
    inventory: showPack.value,
  }
}
function portRef(pin?: Slot) {
  return pin && {id: pin.id, slot: pin.slot}
}
export function toolInfo({tool, hud}: Workspace): ToolInfo {
  const {mode, item, yaw, level, spacing, variant, path, tilt, late} = tool
  const result: ToolInfo = {mode, item, yaw, level, spacing, variant, path, tilt, late}
  if (mode === 'arm') {
    result.sorter = {
      phase: sorterStage(hud),
      first: portRef(hud.contact?.first),
      target: portRef(hud.contact?.target),
      reversed: hud.contact?.reversed ?? false,
      filter: hud.sorter?.filter ?? tool.filter,
      reason: hud.bad ? hud.hint : undefined,
    }
  }
  return result
}
export function dimensions({ui}: Workspace) {
  return {width: Math.round(ui.width * ui.scale), height: Math.round(ui.height * ui.scale)}
}
export function syncInfo({file}: Workspace): SyncInfo {
  const {mode, phase, savedAt, pending} = file.sync
  return {mode, phase: phase.value, savedAt: savedAt.value, pending: pending()}
}
export function checkRevision(state: Workspace, revision: number) {
  if (revision !== state.ui.revision) throw failure('CONFLICT', '工程已改变，请重新读取后提交')
}
