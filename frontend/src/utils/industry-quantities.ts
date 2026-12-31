// =============== 跨星规划数量显示 ===============
// 说明：仅在渲染时区分备料需求和可取走的成品，不回写报告、输入或物料平衡。
const integer = new Intl.NumberFormat('zh-CN')
const input = new Intl.NumberFormat('zh-CN', {maximumSignificantDigits: 17})

// 目标和外供上限来自玩家输入，复述时保留小数，避免把小额上限显示成零。
export function enteredRate(value: number): string {
  return input.format(value)
}

// 与施工说明共用相同的浮点误差范围。只修正非零整数附近的计算噪声，微量正需求仍需备料。
function nearInteger(value: number): number {
  const nearest = Math.round(value)
  const tolerance = Math.min(1e-7, 8 * Number.EPSILON * Math.abs(value))
  return nearest !== 0 && Math.abs(value - nearest) <= tolerance ? nearest : value
}

export function demand(value: number): string {
  return Number.isFinite(value) ? integer.format(Math.ceil(nearInteger(value)) || 0) : '—'
}

export function delivered(value: number): string {
  return Number.isFinite(value) ? integer.format(Math.floor(nearInteger(value)) || 0) : '—'
}

// 时间线保存的是原始退件文字。仅在渲染时处理本档试排报价和实际缺口，不改跟踪事件、上限或其他数值。
export function byproductAttemptText(reason: string): string {
  const split = reason.indexOf('未通过，')
  if (!reason.startsWith('副产物加工第 ') || split < 0) return reason
  const stage = reason.slice(0, split).replace(/ ([0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?) 件\/分钟/g,
    (_, raw: string) => ' ' + demand(Number(raw)) + ' 件/分钟')
  const detail = reason.slice(split).replace(/(供应仍?缺 )([0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?) 件\/分钟/g,
    (_, prefix: string, raw: string) => prefix + demand(Number(raw)) + ' 件/分钟')
  return stage + detail
}

// =============== 原始速率汇总 ===============
// 说明：多条航线、小流量与大宗运输混合时，补偿累加中丢失的低位，合计后才按用途显示。
export function sumRates(values: readonly number[]): number {
  let sum = 0, correction = 0
  for (const value of values) {
    const adjusted = value - correction
    const next = sum + adjusted
    correction = (next - sum) - adjusted
    sum = next
  }
  return sum
}

// 按图中的端口、制造块或连线分组，保持首见顺序。使用新对象承接原始合计，不改逐块图或报告。
export function mergeRatesBy<T extends {rate: number}, K>(rows: readonly T[], keyOf: (row: T) => K): T[] {
  const groups = new Map<K, {sample: T; rates: number[]}>()
  for (const row of rows) {
    const key = keyOf(row)
    const group = groups.get(key)
    if (group) group.rates.push(row.rate)
    else groups.set(key, {sample: row, rates: [row.rate]})
  }
  return [...groups.values()].map(({sample, rates}) => ({...sample, rate: sumRates(rates)}))
}

// 同种货物的翘曲器消耗、同种成品的多处交付各自汇总，保留原始数值用于排序。
export function ratesByItem<T extends {itemId: number}>(rows: readonly T[], rate: (row: T) => number): [number, number][] {
  const groups = new Map<number, number[]>()
  for (const row of rows) {
    const values = groups.get(row.itemId)
    if (values) values.push(rate(row))
    else groups.set(row.itemId, [rate(row)])
  }
  return [...groups].map(([id, values]) => [id, sumRates(values)])
}
