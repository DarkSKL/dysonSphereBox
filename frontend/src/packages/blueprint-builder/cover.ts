import {LAYOUT_SLOTS} from '../../pages/services/dysonSphere/blueprint-icon-layout'
import type {BlueprintCover} from './api/contract'
import {knownItem} from './catalog'
import {fields, integer, list} from './input'
import type {Workshop} from './store'
import type {Design, ImportOrigin} from './types'

// =============== 蓝图封面 ===============
// 新封面默认排布沿用 helper/blueprint/icons.go。既有图纸的信号、科技、稀疏槽和未知布局不自动重排。
const layouts = [0, 10, 20, 30, 40, 51]
export function coverLayouts(count: number): number[] {
  return count === 0
    ? [0]
    : Object.keys(LAYOUT_SLOTS)
        .map(Number)
        .filter((k) => LAYOUT_SLOTS[k].length === count)
}
export function coverOf(data: Pick<Design, 'cover' | 'origin'>): BlueprintCover {
  if (data.cover) return data.cover
  const raw = data.origin?.header.envelopeFields
  const icons: number[] = []
  for (let index = 0; index < 5; index++) {
    const value = Number(raw?.[index + 2])
    icons.push(Number.isSafeInteger(value) && value > 0 ? value : 0)
  }
  while (icons.length && !icons[icons.length - 1]) icons.pop()
  return {icons, layout: Number(raw?.[1]) || 0}
}
export function coverGeometry(cover: BlueprintCover) {
  const entries = cover.icons.map((id, index) => ({id, index})).filter((e) => e.id)
  if (!entries.length) return []
  const {layout} = cover
  const declared = LAYOUT_SLOTS[layout]
  const count = entries.length
  const slots =
    count === 1
      ? LAYOUT_SLOTS[layout === 11 ? 11 : 10]
      : declared?.length === count || layout === 50 || (count === 2 && (layout === 32 || layout === 33))
        ? declared
        : LAYOUT_SLOTS[count === 3 ? 32 : layouts[count]]
  return entries.map(({id, index}, i) => ({id, ...slots[layout === 50 && count > 1 ? index : i]}))
}
export function normalizeCover(cover: {icons: readonly number[]; layout?: number}): BlueprintCover {
  fields(cover, 'icons layout')
  const icons = Array.from(list(cover.icons, 5))
  const layout = cover.layout === undefined ? layouts[icons.length] : integer(cover.layout, 0, 99)
  if (!coverLayouts(icons.length).includes(layout)) throw Error('封面布局与图标数量不匹配')
  if (icons.some((id) => !knownItem(id))) throw Error('请选择图鉴中的物品或建筑')
  if (new Set(icons).size !== icons.length) throw Error('封面中已包含该物品')
  return {icons, layout}
}
export function changeMetadata(
  w: Workshop,
  data: {name?: string; description?: string; cover?: {icons: readonly number[]; layout?: number} | null},
) {
  const name = data.name === undefined ? w.name : data.name.trim()
  const description = data.description === undefined ? w.description : data.description
  if (!name || (data.name !== undefined && name.length > 100)) throw Error('请填写最多 100 字的蓝图名称')
  if (data.description !== undefined && description.length > 1000) throw Error('蓝图说明最多 1000 字')
  const cover = data.cover === undefined ? w.cover : data.cover === null ? undefined : normalizeCover(data.cover)
  if (
    name === w.name &&
    description === w.description &&
    cover?.layout === w.cover?.layout &&
    cover?.icons.join(',') === w.cover?.icons.join(',')
  )
    return
  w.commit({put: [], remove: [], label: '修改蓝图信息', name, description, cover: cover ?? null})
}
export function withCover(header: ImportOrigin['header'], cover?: BlueprintCover) {
  if (!cover) return header
  // 只改布局和 5 个图标位，其余字段保留原编码。新工程的缺省前缀与 Go 信封编码器保持一致。
  const size = header.envelopeVersion === 1 ? 15 : 12
  let words = header.envelopeFields?.slice()
  if (!words || words.length < size) {
    words = new Array<string>(size).fill('')
    words.fill('0', 0, 8)
    words[0] = String(header.envelopeVersion)
    words[8] = '621355968000000000'
    words[9] = header.gameVersion
  }
  words[1] = String(cover.layout)
  for (let i = 0; i < 5; i++) words[i + 2] = String(cover.icons[i] ?? 0)
  return {...header, envelopeFields: words}
}
