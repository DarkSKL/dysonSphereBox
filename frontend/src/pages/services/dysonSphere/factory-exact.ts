import type {factorycontract, quant} from '../../../../wailsjs/go/models'

// =============== 金融级精确数值展示与下游配方索引 ===============
// 职责：为量化画布与面板提供无损分数展示、自循环毛/净差值精确计算与下游扩展配方筛选。
// 边界：只做纯展示格式化与只读数据集检索，不在前端执行任何替代 Go 的求解逻辑。

// 支持蓝图制造产线的六类原版设备 ID（与后端 quant.MachineKind 严格同步）。
const SUPPORTED_FACTORY_IDS = new Set([2302, 2315, 2319, 2303, 2304, 2305, 2318, 2308, 2309, 2317, 2310, 2901, 2902])

export interface DownstreamRecipeOption {
  recipeId: number
  recipeIndex: number
  recipeName: string
  mainItemId: number
  mainItemName: string
  consumeItemId: number
  consumeNetCount: number
  mainNetCount: number
  formulaText: string
  isMultiOutput: boolean
  isSelfLoop: boolean
  /** 若扩展产物的某产物与原输入形成典型闭环/反哺，标记建议角色 */
  suggestedRole: 'forward' | 'consume' | 'cycle'
}

export interface SelfRecycleEntry {
  itemId: number
  name: string
  decimal: string
  fraction: string
}

// =============== 精确十进制与分数格式化 ===============
// 说明：优先消费后端 ExactNumber.decimal；仅在旧快照缺少精确字段时回退到浮点本地格式化。
export function formatExactDecimalDisplay(exact: quant.ExactNumber | undefined, fallback: number | undefined, maxDecimals = 2): string {
  const raw = exact?.decimal?.trim()
  if (raw) return trimDecimalDisplay(raw, maxDecimals)
  const value = fallback ?? 0
  if (!Number.isFinite(value)) return '0'
  return value.toLocaleString('zh-CN', {maximumFractionDigits: Math.max(0, Math.min(8, maxDecimals))})
}

// 说明：悬停提示同时展示高精度十进制与无损最简分数（整数不重复显示分母 1）。
export function formatExactTooltip(exact: quant.ExactNumber | undefined, unit = '/min'): string {
  if (!exact) return ''
  const frac = exact.denominator === '1' ? exact.numerator : `${exact.numerator}/${exact.denominator}`
  if (exact.denominator === '1') return `精确值：${exact.decimal}${unit}`
  return `精确十进制：${exact.decimal}${unit}（无损分数 ${frac}${unit}）`
}

// 说明：把任意十进制文本按四舍五入截断到展示小数位并去尾零；极小非零正数保留有效首位，防止把真实微量流误显为 0。
function trimDecimalDisplay(decimal: string, maxDecimals: number): string {
  const neg = decimal.startsWith('-')
  const body = neg ? decimal.slice(1) : decimal
  const dot = body.indexOf('.')
  if (dot < 0) return decimal
  const intPart = body.slice(0, dot)
  const fracPart = body.slice(dot + 1)
  if (fracPart.length <= maxDecimals) return decimal
  const scale = Math.max(0, maxDecimals)
  if (scale === 0) {
    const roundUp = Number(fracPart[0] ?? '0') >= 5
    const next = roundUp ? (BigInt(intPart || '0') + 1n).toString() : (intPart || '0')
    if (next === '0' && /[1-9]/.test(fracPart)) return formatTinyPositive(body, neg)
    return neg && next !== '0' ? `-${next}` : next
  }
  const keep = fracPart.slice(0, scale)
  const nextDigit = Number(fracPart[scale] ?? '0')
  let digits = (intPart || '0') + keep
  if (nextDigit >= 5) digits = (BigInt(digits) + 1n).toString()
  if (digits.length <= scale) digits = '0'.repeat(scale - digits.length + 1) + digits
  const outInt = digits.slice(0, digits.length - scale)
  const outFrac = digits.slice(digits.length - scale).replace(/0+$/, '')
  if (outInt === '0' && outFrac === '' && /[1-9]/.test(fracPart)) return formatTinyPositive(body, neg)
  const combined = outFrac ? `${outInt}.${outFrac}` : outInt
  return neg && combined !== '0' ? `-${combined}` : combined
}

function formatTinyPositive(absDecimal: string, neg: boolean): string {
  const dot = absDecimal.indexOf('.')
  if (dot < 0) return neg ? `-${absDecimal}` : absDecimal
  const frac = absDecimal.slice(dot + 1)
  const firstNonZero = frac.search(/[1-9]/)
  if (firstNonZero < 0) return '0'
  const compact = `0.${frac.slice(0, Math.min(frac.length, firstNonZero + 2)).replace(/0+$/, '')}`
  return neg ? `-${compact}` : compact
}

// 说明：将用户输入数值规范化为无损十进制文本，避免在 Wails 桥接层经由非必要浮点转换。
export function toExactInputText(value: number | string | null | undefined): string {
  if (typeof value === 'string') return value.trim()
  if (typeof value !== 'number' || !Number.isFinite(value)) return ''
  return String(value)
}

// =============== 纯 BigInt 有理数自循环回流计算 ===============
// 说明：从产线 capacity.grossInputs 与期望负载率（utilizationExact）直接做精确分数乘减，得出内部自回流速率（如重整精炼 2/3 精炼油回流）。
interface BigRat { num: bigint; den: bigint }

function gcdBigInt(a: bigint, b: bigint): bigint {
  let x = a < 0n ? -a : a
  let y = b < 0n ? -b : b
  while (y !== 0n) {
    const t = x % y
    x = y
    y = t
  }
  return x === 0n ? 1n : x
}

function makeRat(num: bigint, den: bigint): BigRat {
  if (den === 0n) return {num: 0n, den: 1n}
  const sign = den < 0n ? -1n : 1n
  const n = num * sign
  const d = den * sign
  const g = gcdBigInt(n, d)
  return {num: n / g, den: d / g}
}

function parseExactNumber(exact: quant.ExactNumber | undefined): BigRat | null {
  if (!exact?.numerator || !exact?.denominator) return null
  try {
    return makeRat(BigInt(exact.numerator), BigInt(exact.denominator))
  } catch {
    return null
  }
}

function ratToDecimalString(r: BigRat, scale = 4): string {
  if (r.num === 0n) return '0'
  const neg = r.num < 0n
  const num = neg ? -r.num : r.num
  const factor = 10n ** BigInt(scale)
  const scaled = num * factor
  let q = scaled / r.den
  const rem = scaled % r.den
  if (rem * 2n >= r.den) q += 1n
  let s = q.toString()
  if (s.length <= scale) s = '0'.repeat(scale - s.length + 1) + s
  const intPart = s.slice(0, s.length - scale)
  const fracPart = s.slice(s.length - scale).replace(/0+$/, '')
  const out = fracPart ? `${intPart}.${fracPart}` : intPart
  return neg && out !== '0' ? `-${out}` : out
}

export function exactSelfRecycleRates(production: quant.Production | undefined): SelfRecycleEntry[] {
  const capacity = production?.capacity
  if (!production || !capacity) return []
  const util = parseExactNumber(capacity.utilizationExact)
  if (!util || util.num <= 0n) return []
  const netInMap = new Map<number, BigRat>()
  for (const item of production.inputs ?? []) {
    const r = parseExactNumber(item.exact)
    if (r) netInMap.set(item.itemId, r)
  }
  const grossOutIds = new Set((capacity.grossOutputs ?? []).map(item => item.itemId))
  const entries: SelfRecycleEntry[] = []
  for (const grossIn of capacity.grossInputs ?? []) {
    if (!grossOutIds.has(grossIn.itemId)) continue
    const gRat = parseExactNumber(grossIn.exact)
    if (!gRat) continue
    // 期望毛输入 = 满负荷毛输入 * 精确负载率；自回流 = 期望毛输入 - 期望净输入。
    const expectedGross = makeRat(gRat.num * util.num, gRat.den * util.den)
    const netIn = netInMap.get(grossIn.itemId) ?? {num: 0n, den: 1n}
    const recycle = makeRat(expectedGross.num * netIn.den - netIn.num * expectedGross.den, expectedGross.den * netIn.den)
    if (recycle.num > 0n) {
      entries.push({
        itemId: grossIn.itemId,
        name: grossIn.name,
        decimal: ratToDecimalString(recycle, 4),
        fraction: recycle.den === 1n ? recycle.num.toString() : `${recycle.num}/${recycle.den}`,
      })
    }
  }
  return entries
}

// =============== 下游扩展配方索引 ===============
// 说明：找出所有以 itemId 为严格净消耗原料（net[itemId] < 0）且制造设施受支持的真实配方，供右键向后扩展菜单展示。
// 边界：例如 X 射线裂解（1 精炼油 + 2 氢 -> 3 氢 + 1 高能石墨）对氢净产出为 +1，不会误列为“消耗氢”的下游配方，但会正常列为“消耗精炼油”的下游配方。
export function downstreamRecipesFor(
  detail: factorycontract.DatasetDetail | null,
  itemId: number,
  itemName: (id: number) => string,
): DownstreamRecipeOption[] {
  if (!detail || itemId <= 0) return []
  const options: DownstreamRecipeOption[] = []
  detail.recipes.forEach((recipe, recipeIndex) => {
    if (recipe.type === -1 || !(recipe.factories?.length)) return
    if (!recipe.factories.some(factoryId => SUPPORTED_FACTORY_IDS.has(factoryId))) return
    let inCount = 0
    let outCount = 0
    recipe.items.forEach((id, idx) => { if (id === itemId) inCount += recipe.itemCounts[idx] ?? 0 })
    recipe.results.forEach((id, idx) => { if (id === itemId) outCount += recipe.resultCounts[idx] ?? 0 })
    const consumeNet = inCount - outCount
    if (consumeNet <= 0) return

    // 计算该配方的净产出候选，优先选非自循环的主产物。
    const netResults: {id: number; net: number}[] = []
    let isSelfLoop = false
    for (let i = 0; i < recipe.results.length; i++) {
      const rid = recipe.results[i]
      const rOut = recipe.resultCounts[i] ?? 0
      let rIn = 0
      for (let j = 0; j < recipe.items.length; j++) {
        if (recipe.items[j] === rid) rIn += recipe.itemCounts[j] ?? 0
      }
      if (rIn > 0 && rOut > 0) isSelfLoop = true
      if (rOut - rIn > 0) netResults.push({id: rid, net: rOut - rIn})
    }
    if (!netResults.length) return
    // X 射线裂解（#58）同时净产氢与高能石墨，展示主产物优先取高能石墨（非自循环产物）或首个净产物。
    const preferred = netResults.find(entry => !recipe.items.includes(entry.id)) ?? netResults[0]
    const inputsText = recipe.items.map((id, idx) => `${recipe.itemCounts[idx]}${itemName(id)}`).join(' + ')
    const outputsText = recipe.results.map((id, idx) => `${recipe.resultCounts[idx]}${itemName(id)}`).join(' + ')
    const suggestedRole: DownstreamRecipeOption['suggestedRole'] = isSelfLoop ? 'cycle' : 'forward'
    options.push({
      recipeId: recipe.id,
      recipeIndex,
      recipeName: recipe.name,
      mainItemId: preferred.id,
      mainItemName: itemName(preferred.id),
      consumeItemId: itemId,
      consumeNetCount: consumeNet,
      mainNetCount: preferred.net,
      formulaText: `${inputsText} → ${outputsText}`,
      isMultiOutput: recipe.results.length > 1,
      isSelfLoop,
      suggestedRole,
    })
  })
  return options
}
