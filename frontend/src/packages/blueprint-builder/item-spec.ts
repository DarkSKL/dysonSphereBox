import type {EncyclopediaProperty} from '../../types/encyclopedia'
import {itemDetails, modelIds, recipeDetails, info} from './catalog'
import {fmt, meterWatts} from './production'
import type {Recipe} from './types'

// =============== 建造栏与配方卡数据 ===============
// 9.7、22、25.9、42.7、67.3、96.1 秒的建筑卡都是基础耐久度另列 20% 的结构强化。
// 蓝图不含玩家科技，这一项仅用于说明卡，不改变建筑实体、产能或导出内容。
export const previewDurabilityBonus = 0.2
const power = new Set(['工作功率', '基础工作功率', '待机功率'])
const names: Record<string, string> = {
  燃料热值: '能量',
  生产速度: '制造速度',
  供电半径: '覆盖范围',
  运输速度: '运载量',
  基础发电功率: '发电功率',
  基础工作功率: '工作功率',
}
const throwable = ['投掷伤害', '伤害类型', '爆炸半径']
const order = ['燃料类型', '燃料热值', '机甲功率提升']
export function specValue({label, value, unit}: EncyclopediaProperty): string {
  if (typeof value !== 'number') return value
  if (label === '运输速度') return value + '/s'
  if (label === '生产速度') return value + 'x'
  if (label === '往返速度') return value.toFixed(1) + ' ' + unit
  if (unit === 'W') return value >= 10000 ? meterWatts(value) : value + ' W'
  if (unit === 'J') {
    const exp = Math.max(0, Math.min(4, Math.floor(Math.log10(Math.max(value, 1)) / 3)))
    const n = value / 1000 ** exp
    return n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2) + ' ' + ['J', 'kJ', 'MJ', 'GJ', 'TJ'][exp]
  }
  return (
    (label === '机甲功率提升' && value > 0 ? '+' : '') +
    (unit === '%' ? String(value) : fmt(value, 2)) +
    (unit && unit !== '%' ? ' ' : '') +
    (unit ?? '')
  )
}
export function itemSpecs(id: number, recipe?: Recipe) {
  const entry = itemDetails.get(id)
  const properties = entry?.properties ?? []
  const hp = info(id).properties['基础耐久度'] ?? 0
  const building = !!modelIds[id]
  const fuel = properties.some((p) => p.label === '燃料类型')
  const formula = recipe && recipeDetails.get(recipe.id)
  const manual = formula?.properties?.some((p) => p.label === '手动制作' && p.value === '可以')
  // 图鉴给出生产设备、原料与建筑属性。未在实录里出现的分类沿用图鉴文字。
  let group = entry?.group
  if (group === '运输仓储') group = '物流运输'
  else if ([2201, 2202, 2212].includes(id)) group = '电力运输'
  else if (group === '电力设施') group = '电力设备'
  else if ([2309, 2317].includes(id)) group = '化工设备'
  else if (fuel && properties.some((p) => p.label === '投掷伤害')) group = '组件、燃料'
  else if (id === 1503) group = '成品'
  else if (fuel && id >= 1801 && id <= 1804) group = '成品、燃料'
  else if (fuel && group === '材料') group += '、燃料'
  const shown = properties.filter(
    (p) => !['基础耐久度', '堆叠上限'].includes(p.label) && !/无人机|运输机|运输船|配送范围/.test(p.label),
  )
  const fields = building
    ? [...shown.filter((p) => !power.has(p.label)), ...shown.filter((p) => power.has(p.label))]
    : fuel
      ? order.flatMap((k) => shown.filter((p) => p.label === k))
      : shown
  const rows: {label: string; value: string; disabled?: boolean}[] = []
  if (id === 2210) rows.push({label: '发电类型', value: '离子流'})
  for (const field of fields) {
    if (id === 2210 && field.label === '奇异湮灭燃料棒发电功率') continue
    rows.push({label: names[field.label] ?? field.label, value: specValue(field)})
    if (id >= 2011 && id <= 2013 && field.label === '往返速度') {
      rows.push({label: '装货最大集装', value: '不支持', disabled: true})
    }
  }
  // 燃料行之后是制造方式和投掷参数。仅 106.1 秒的爆破单元有明确的玩家伤害加成，作为说明示例。
  const after = !shown.some((p) => p.label === '投掷伤害')
    ? []
    : throwable.flatMap((label) =>
        shown
          .filter((p) => p.label === label)
          .map((field) => {
            if (label !== '投掷伤害' || typeof field.value !== 'number')
              return {label, value: specValue(field), bonus: 0}
            const bonus = id === 1129 ? field.value : 0
            return {label: '可投掷', value: '伤害 ' + field.value.toFixed(1) + (bonus ? '' : ' hp'), bonus}
          }),
      )
  return {group, hp, bonus: hp * previewDurabilityBonus, rows, manual, after}
}
export function facilityLabel(id: number): string {
  if ([2302, 2315, 2319].includes(id)) return '冶炼设备'
  if ([2309, 2317].includes(id)) return '化工设备'
  if ([2303, 2304, 2305, 2318].includes(id)) return '制造台'
  return info(id).name
}
