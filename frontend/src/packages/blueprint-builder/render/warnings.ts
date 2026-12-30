import {powerGrid, type PowerNetwork} from '../power'
import {nominal, utilization} from '../production'
import {needsFuel} from '../generation'
import type {Workshop} from '../store'
import type {Entity} from '../types'

// =============== 缺电提示 ===============
// 仅检查电塔半径无法识别孤网或超载。小图立即给出结果，大图将全局负荷检查拆开执行，主线程优先响应操作。
export class PowerWarnings {
  private timer = 0
  private network?: PowerNetwork
  private revision = -1
  constructor(private invalidate: () => void) {}
  stop(): boolean {
    const pending = !!this.timer
    if (this.timer) window.clearTimeout(this.timer)
    this.timer = 0
    this.network = undefined
    return pending
  }
  forNode(n: Entity, store: Workshop): 'power' | 'overload' | undefined {
    if (!nominal(n)) return
    const grid = powerGrid(store)
    if (!grid.network(n)) return 'power'
    if (!this.ready(store, grid)) return
    const status = grid.status(n)
    if (status === '电力充足') return
    return status === '本网缺电' ? 'overload' : 'power'
  }
  energized(n: Entity, store: Workshop): boolean {
    const grid = powerGrid(store)
    return this.ready(store, grid) && !!grid.summary().get(grid.network(n))?.supply
  }
  inactiveStar(n: Entity, store: Workshop): boolean {
    return needsFuel(n) || !utilization(n) || n.plan?.power === 0 || this.idle(n, store)
  }
  /** 发电设施空载时只显示环形机身。大图沿用缺电标记的分帧检查。 */
  idle(n: Entity, store: Workshop): boolean {
    const grid = powerGrid(store)
    return !this.ready(store, grid) || !grid.summary().get(grid.network(n))?.draw
  }
  private ready(store: Workshop, grid: PowerNetwork): boolean {
    if (grid.measured || store.nodes.size <= 1500) return true
    if (this.network !== grid || this.revision !== store.loadRevision) this.schedule(store, grid)
    return false
  }
  private schedule(store: Workshop, grid: PowerNetwork): void {
    this.stop()
    const job = grid.summarySteps()
    this.network = grid
    this.revision = store.loadRevision
    const step = () => {
      this.timer = 0
      if (store.loadRevision !== this.revision) return
      const until = performance.now() + 2
      do {
        if (grid.measured || job.next().done) {
          this.network = undefined
          this.invalidate()
          return
        }
      } while (performance.now() < until)
      this.timer = window.setTimeout(step, 0)
    }
    this.timer = window.setTimeout(step, 0)
  }
}

// 58.75–62.95 秒逐帧观察，缺电方牌约一秒显示、一秒隐藏，切换约 80 毫秒。
// 稳定区间只约下一次变更。整屏共用一次更新，不为每台缺电设备设置定时器。
export function powerPulse(ms: number) {
  const phase = ms % 2000
  const t = phase % 1000
  const f = Math.min(1, t / 80)
  const smooth = f * f * (3 - 2 * f)
  return {scale: phase < 1000 ? smooth : 1 - smooth, delay: t >= 80 ? 1000 - t : 16}
}
