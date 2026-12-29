import type {build} from '../../../../wailsjs/go/models'
import {addRat, parseExactNumber, ratToExactNumberLike, ZERO_RAT} from './factory-exact'

type FactoryLayoutControls = {
  maxMachineInALine: number
  blockWidthLimit: number
  mergeType: number
  useMixed: boolean
  mix2: boolean
  needCoaterNet: boolean
  enableFlowMonitor: boolean
  enableIntermediateBuffer: boolean
  requestStationWarpers: boolean
  stationInputPilerLevel: number
  disableVerticalBelts?: boolean
  lockTransportLevels?: boolean
  economizeTransport?: boolean
}

/**
 * buildFactoryLayoutRequest 将工作台布局状态整理为生成请求。
 * 职责：防止自动球面模式携带平面专属参数；使用：生成和工作区导出共用；边界：不修改工作区状态，兼容开关始终关闭。
 */
export function buildFactoryLayoutRequest<T extends FactoryLayoutControls>(layout: T, automaticSurface: boolean, mode: number) {
  const {maxMachineInALine, blockWidthLimit, mergeType, stationInputPilerLevel, disableVerticalBelts, ...shared} = layout

  return {
    ...shared,
    // 全部模式共用坡度限制。关闭时沿用原请求和方案码的字段集合。
    ...(disableVerticalBelts ? {disableVerticalBelts: true} : {}),
    // 仅向支持逐段核算的模式发送省料请求。锁档优先，切换模式不删除用户的偏好。
    economizeTransport: mode >= 1 && mode <= 4 && !layout.lockTransportLevels && !layout.enableIntermediateBuffer &&
      (mode < 3 || !(stationInputPilerLevel > 1)) && Boolean(layout.economizeTransport),
    requestStationWarpers: mode === 4 && layout.requestStationWarpers,
    ...((mode === 3 || mode === 4) && stationInputPilerLevel > 1 ? {stationInputPilerLevel} : {}),
    ...(automaticSurface ? {} : {maxMachineInALine, blockWidthLimit, mergeType}),
    useMixed: false,
    mix2: false,
    needCoaterNet: false,
  }
}

/**
 * groupFactoryConnections 按实际接线位置展示外部流量。
 * 职责：同一带口分给多段生产时，玩家只接一条带。使用：保留每条来源分数，界面优先显示合计。
 * 边界：区分方向、物料、建筑和塔槽，未知位置保留原行。旧蓝图缺分数时只合计显示值，不推算精确值或均分结论。
 */
export function groupFactoryConnections(records: readonly build.BoundaryPort[]) {
  const byPort = new Map<string, build.BoundaryPort[]>()
  records.forEach((port, index) => {
    const station = port.stationPort
    const key = Number.isInteger(port.buildingIndex) && port.buildingIndex >= 0 && port.itemId > 0
      ? [port.areaIndex, port.buildingIndex, port.kind, port.itemId, station?.stationIndex, station?.slot, port.x, port.y, port.z].join('/')
      : 'unknown/' + index
    const list = byPort.get(key)
    if (list) list.push(port)
    else byPort.set(key, [port])
  })
  return Array.from(byPort.values(), parts => {
    const first = parts[0]!
    if (parts.length === 1) return {...first, parts}
    let ratePerMinute = 0
    let sum = ZERO_RAT
    let complete = true
    for (const part of parts) {
      ratePerMinute += part.ratePerMinute
      const exact = parseExactNumber(part.ratePerMinuteExact)
      if (exact && complete) sum = addRat(sum, exact)
      else complete = false
    }
    return {...first, parts, ratePerMinute, ratePerMinuteExact: complete ? ratToExactNumberLike(sum) : undefined}
  })
}
