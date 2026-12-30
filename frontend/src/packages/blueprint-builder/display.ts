import {isArm, isBelt, isLab} from './catalog'
import {needsFuel} from './generation'
import {manufacturing, recipeOf, utilization} from './production'
import type {Entity, Settings} from './types'

// =============== 建筑显示偏好 ===============
// 全局开关是本机的上限。单体仅记录关闭的位，旧图默认全部跟随本机；关闭全局项不改工程，也不冲掉单体设置。
// 实录中极速带的纹理约每秒通过 17.6 个箭头，每格约 1.25 个。绘制时每段一个周期，折算为约 14 格/秒。
// 限制一次推进不到半格，帧间隔过长也不会把相邻箭头认成反向移动。三档速度按 1:2:5 共用相位。
export const advanceTread = (phase: number, dt: number): number => (phase + Math.min(0.39, dt * 14)) % 5

export const Motion = 1
export const Detail = 2
export const Hint = 4
// 只在渲染批次中标记失电，不能写入单台偏好或游戏蓝图。
export const Unpowered = 8
export const displayOptions = [
  {key: 'animations', bit: Motion, label: '建筑动画', text: '传送带流动、分拣器往复与设备运转'},
  {key: 'enhancements', bit: Detail, label: '视觉增强', text: '建筑发光、表面细节与近景阴影'},
  {key: 'labels', bit: Hint, label: '建筑提示', text: '缺电、缺配方、物流方向与分拣落点'},
] as const
export function globalDisplay(s: Settings): number {
  return (s.animations ? Motion : 0) | (s.enhancements ? Detail : 0) | (s.labels ? Hint : 0)
}
export function changeDisplay(nodes: readonly Entity[], bit: number, on: boolean): Entity[] {
  const put: Entity[] = []
  for (const n of nodes) {
    const before = n.plan?.hidden ?? 0
    const hidden = on ? before & ~bit : before | bit
    if (hidden !== before) put.push({...n, plan: {...n.plan, hidden: hidden || undefined}})
  }
  return put
}
export function canAnimate(n: Entity): boolean {
  return (
    isArm(n) ||
    isBelt(n) ||
    n.item === 2201 ||
    n.item === 2202 ||
    n.item === 2203 ||
    n.item === 2210 ||
    manufacturing(n.item) ||
    [2040, 2105, 2204, 2208, 2209, 2211, 2213, 2301, 2306, 2307, 2311, 2312, 2314, 2316].includes(n.item)
  )
}
// 远景只保留静态轮廓。没有适用配方的生产设备、主动停机的设备及无连接的分拣器不请求动画帧。
export function displayFlags(n: Entity, global: number, lod: number): number {
  let flags = global & ~(n.plan?.hidden ?? 0)
  if (flags & Motion) {
    const runs =
      lod < 2 &&
      (lod === 0 || isBelt(n)) &&
      canAnimate(n) &&
      !needsFuel(n) &&
      (n.item === 2202 || utilization(n) > 0) &&
      (!isArm(n) || !!(n.input && n.output)) &&
      (!manufacturing(n.item) || !!n.recipe || (isLab(n) && n.params[0] === 2)) &&
      (n.item !== 2209 || !!recipeOf(n))
    if (!runs) flags &= ~Motion
  }
  return flags
}
