import type {Part, Recipe} from './types'

// =============== 单机试产 ===============
// 只在打开的生产窗口记录批次，供电中断或改变工作速度后，从已有进度继续。
// 按配方批次而非首个物品计数，副产物和增产批次才不会漏算，产物也不会混进游戏库存。
export interface Trial {
  pending: number
  finished: number
  progress: number
  bonus: number
}
export const newTrial = (): Trial => ({pending: 0, finished: 0, progress: 0, bonus: 0})

export function advanceTrial(state: Trial, ms: number, cyclesPerMinute: number, extra: number): Trial {
  if (!state.pending || ms <= 0 || cyclesPerMinute <= 0) return state
  const work = Math.min(state.pending - state.progress, (ms * cyclesPerMinute) / 60000)
  const progress = state.progress + work
  const completed = Math.min(state.pending, Math.floor(progress + 1e-9))
  const gain = Math.max(0, extra - 1)
  const bonus = state.bonus + work * gain
  // 末批仍在进行时，这部分增产进度不能提前结算。
  const earned = state.bonus + (completed - state.progress) * gain
  const additional = completed ? Math.floor(earned + 1e-8) : 0
  return {
    pending: state.pending - completed,
    finished: state.finished + completed + additional,
    progress: Math.max(0, progress - completed),
    bonus: Math.max(0, bonus - additional),
  }
}

export function trialProducts(recipe: Recipe | undefined, batches: number): Part[] {
  return recipe?.outputs.map((p) => ({id: p.id, n: p.n * batches})) ?? []
}
