// =============== 电路生长 ===============
// 说明：品牌区固定若干条纵向分带，每条分带同一时间只有一条随机走线；走线按“生长 → 脉冲 → 淡出”
//       播放一个周期，周期结束（animationend）后在同一分带内重新随机生成，不重复固定轨道。
// 边界：时间轴百分比由样式中的 account-circuit-* 关键帧定义，这里只提供周期时长与起始延迟。
export interface CircuitTrace {
  readonly id: number
  readonly slot: number
  readonly d: string
  readonly end: readonly [number, number]
  readonly cycle: number
  readonly delay: number
}

const CIRCUIT_SLOT_COUNT = 5
const CIRCUIT_AREA = {top: 70, bottom: 500, startX: -10, maxX: 250}
const circuitRandom = (min: number, max: number): number => min + Math.random() * (max - min)

/** 每个账号弹窗独立编号，重开时继续递增，避免旧 SVG 节点被复用。 */
export function createAccountCircuit(): {
  seedCircuitTraces: () => CircuitTrace[]
  nextCircuitTrace: (slot: number) => CircuitTrace
} {
  let circuitSerial = 0

  // 生成一条从左侧出发的折线：水平段为主，穿插垂直段与 45° 斜段，终点限制在 maxX 内。
  const createCircuitTrace = (slot: number, delay: number): CircuitTrace => {
    const bandHeight = (CIRCUIT_AREA.bottom - CIRCUIT_AREA.top) / CIRCUIT_SLOT_COUNT
    const bandTop = CIRCUIT_AREA.top + slot * bandHeight
    const bandBottom = bandTop + bandHeight
    const points: Array<[number, number]> = [[CIRCUIT_AREA.startX, circuitRandom(bandTop + 8, bandBottom - 8)]]
    const segmentCount = 4 + Math.floor(Math.random() * 3)
    let length = 0
    for (let index = 0; index < segmentCount; index += 1) {
      const [x, y] = points[points.length - 1]
      if (x >= CIRCUIT_AREA.maxX - 12) break
      // 偶数段水平前进；奇数段随机选垂直或 45° 斜段，方向朝分带内较空的一侧
      let nextX = x
      let nextY = y
      if (index % 2 === 0) {
        nextX = Math.min(CIRCUIT_AREA.maxX, x + circuitRandom(36, 96))
      } else {
        const span = circuitRandom(14, 44)
        const direction = Math.random() < (bandBottom - y) / (bandBottom - bandTop) ? 1 : -1
        nextY = Math.min(bandBottom + 12, Math.max(bandTop - 12, y + direction * span))
        if (Math.random() < 0.4) nextX = Math.min(CIRCUIT_AREA.maxX, x + Math.abs(nextY - y))
      }
      if (nextX === x && nextY === y) continue
      length += Math.hypot(nextX - x, nextY - y)
      points.push([nextX, nextY])
    }
    const end = points[points.length - 1]
    circuitSerial += 1
    return {
      id: circuitSerial,
      slot,
      d: points.map(([x, y], index) => `${index === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`).join(' '),
      end: [end[0], end[1]],
      // 周期随走线长度增长，使长短走线的生长速度接近
      cycle: 6 + length / 70 + circuitRandom(0, 1.5),
      delay,
    }
  }

  // 初始走线用负延迟错开相位，弹窗打开时各分带不会同时从零开始生长
  const seedCircuitTraces = (): CircuitTrace[] => (
    Array.from({length: CIRCUIT_SLOT_COUNT}, (_, slot) => {
      const trace = createCircuitTrace(slot, 0)
      return {...trace, delay: circuitRandom(-trace.cycle * 0.75, 0.6)}
    })
  )

  return {
    seedCircuitTraces,
    nextCircuitTrace: slot => createCircuitTrace(slot, circuitRandom(0.3, 2.2)),
  }
}
