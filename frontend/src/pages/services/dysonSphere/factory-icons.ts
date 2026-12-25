import {computed, shallowRef} from 'vue'
import itemData from '../../../data/encyclopedia/item.json'
import buildingData from '../../../data/encyclopedia/building.json'
import resourceData from '../../../data/encyclopedia/resource.json'
import {encyclopediaManifest, encyclopediaSpriteReady, loadLocalIconPack} from '../encyclopedia/catalog'

// =============== 量化物品图标 ===============
// 说明：先登记原版物品和建筑的正式名称、数字 ID 与稳定键，再补旧称，避免别名覆盖同名的真实条目。
type IconEntry = {id: string; gameId?: number; name?: {zh?: string}; aliases?: string[]; icon?: {x: number; y: number}}
const normalize = (name: string): string => name.replace(/\s+/g, ' ').trim()
// 本地追加到图鉴精灵的格子：来源与坐标记录在 public/encyclopedia-icons/NOTICE.txt，按稳定键索引供量化界面引用。
// 边界：重新导入图鉴素材会覆盖图集，需按 NOTICE 补回对应格子，否则该键只显示空白格。
const appendedIcons: Record<string, {x: number; y: number}> = {
  // 禁用增产剂：增产剂 Mk.I 叠加禁用标记，表示不喷涂。
  'proliferator-disabled': {x: 896, y: 1408},
}
const buildIndex = (): Map<string, IconEntry> => {
  const map = new Map<string, IconEntry>()
  const register = (entry: IconEntry, keys: string[]) => {
    for (const key of keys) {
      const normalized = normalize(key)
      if (normalized && !map.has(normalized)) map.set(normalized, entry)
    }
  }
  const entities: IconEntry[] = [...itemData, ...buildingData]
  for (const entry of entities) register(entry, [entry.id, String(entry.gameId ?? ''), entry.name?.zh ?? ''])
  for (const entry of entities) register(entry, entry.aliases ?? [])
  for (const entry of resourceData as IconEntry[]) register(entry, [entry.id, entry.name?.zh ?? '', ...entry.aliases ?? []])
  for (const [id, icon] of Object.entries(appendedIcons)) map.set(id, {id, icon})
  return map
}
const iconIndex = buildIndex()
/** 没有匹配原版编号的建筑用名称回查稳定键，兼容旧称和译文中的不间断空格。 */
export const factoryEncyclopediaName = (name: string): string => iconIndex.get(normalize(name))?.id ?? normalize(name)

export const factoryIconsReady = computed(() => encyclopediaSpriteReady.value)
export function ensureFactoryIcons(): void {
  void loadLocalIconPack()
}
/** 返回名称对应的精灵格坐标（像素，左上角为原点）；精灵未就绪或名称未收录时返回 null。 */
export function factoryIconCell(name: string): {x: number; y: number} | null {
  const icon = iconIndex.get(normalize(name))?.icon
  return icon && encyclopediaSpriteReady.value ? icon : null
}
/** 返回指定尺寸下的精灵背景样式；缺失时返回 null。 */
export function factoryIconStyle(name: string, size: number): Record<string, string> | null {
  const icon = factoryIconCell(name)
  if (!icon) return null
  const sprite = encyclopediaManifest.sprite
  const ratio = size / sprite.cell
  return {width: `${size}px`, height: `${size}px`, backgroundImage: `url("${sprite.path}")`, backgroundSize: `${sprite.width * ratio}px ${sprite.height * ratio}px`, backgroundPosition: `${-icon.x * ratio}px ${-icon.y * ratio}px`}
}

// =============== Canvas 图标 ===============
// 职责：把图鉴精灵中的一格裁成独立画布，供 ECharts 富文本与主色采样等 Canvas 场景使用；使用：量化分析图表与总线量化表。
// 边界：精灵未加载完成或名称未收录时返回 null，调用方按降级方案渲染；按格子与像素尺寸缓存，主题切换不影响。
let spriteImage: HTMLImageElement | null = null
/** 精灵原图可供 Canvas 裁切时为 true；在计算属性里读取以便加载完成后重新生成图表或线路色。 */
export const factoryIconImageReady = shallowRef(false)
const iconCanvasCache = new Map<string, HTMLCanvasElement>()

const ensureSpriteImage = (): HTMLImageElement => {
  ensureFactoryIcons()
  if (!spriteImage) {
    spriteImage = new Image()
    spriteImage.onload = () => { factoryIconImageReady.value = true }
    spriteImage.src = encyclopediaManifest.sprite.path
  }
  return spriteImage
}

export function factoryIconCanvas(name: string, size: number): HTMLCanvasElement | null {
  const image = ensureSpriteImage()
  const cell = factoryIconCell(name)
  if (!cell || !factoryIconImageReady.value) return null
  const pixels = Math.round(size * Math.min(3, Math.max(1, window.devicePixelRatio || 1)))
  const key = `${cell.x}:${cell.y}:${pixels}`
  const cached = iconCanvasCache.get(key)
  if (cached) return cached
  const canvas = document.createElement('canvas')
  canvas.width = pixels
  canvas.height = pixels
  const context = canvas.getContext('2d')
  if (!context) return null
  context.imageSmoothingQuality = 'high'
  const cellSize = encyclopediaManifest.sprite.cell
  context.drawImage(image, cell.x, cell.y, cellSize, cellSize, 0, 0, pixels, pixels)
  iconCanvasCache.set(key, canvas)
  return canvas
}

// =============== 图标主色采样 ===============
// 职责：统计图标内出现最多的有效像素颜色，并按明暗主题做可读性亮度收敛，供总线量化表等按物品原色标注流向线路。
// 边界：精灵未就绪、无有效像素或画布读取受限时返回 null，调用方回退默认主题色。
interface SampledHsl {
  h: number
  s: number
  l: number
}

const ICON_SAMPLE_SIZE = 32
// 同一图标只采样一次，并缓存两套主题字符串。未加载完成时不写缓存。
const wireColorsByCell = new Map<string, Record<'light' | 'dark', string> | null>()
let sampleCanvas: HTMLCanvasElement | null = null
let sampleCtx: CanvasRenderingContext2D | null = null

/** 图标像素采样依赖的响应式就绪信号。 */
export const factoryIconColorReady = computed(() =>
  (encyclopediaSpriteReady.value ? 1 : 0) + (factoryIconImageReady.value ? 2 : 0),
)

const rgbToHsl = (r: number, g: number, b: number): SampledHsl => {
  const rn = r / 255
  const gn = g / 255
  const bn = b / 255
  const max = Math.max(rn, gn, bn)
  const min = Math.min(rn, gn, bn)
  const l = (max + min) / 2
  const delta = max - min
  if (delta === 0) return {h: 0, s: 0, l}
  const s = l > 0.5 ? delta / (2 - max - min) : delta / (max + min)
  let h = 0
  if (max === rn) h = ((gn - bn) / delta + (gn < bn ? 6 : 0)) * 60
  else if (max === gn) h = ((bn - rn) / delta + 2) * 60
  else h = ((rn - gn) / delta + 4) * 60
  return {h, s, l}
}

const extractDominantHsl = (
  draw: (ctx: CanvasRenderingContext2D, size: number) => void,
): SampledHsl | null => {
  if (!sampleCanvas) {
    sampleCanvas = document.createElement('canvas')
    sampleCanvas.width = ICON_SAMPLE_SIZE
    sampleCanvas.height = ICON_SAMPLE_SIZE
    sampleCtx = sampleCanvas.getContext('2d', {willReadFrequently: true})
  }
  if (!sampleCtx) return null
  sampleCtx.clearRect(0, 0, ICON_SAMPLE_SIZE, ICON_SAMPLE_SIZE)
  draw(sampleCtx, ICON_SAMPLE_SIZE)
  let data: Uint8ClampedArray
  try {
    data = sampleCtx.getImageData(0, 0, ICON_SAMPLE_SIZE, ICON_SAMPLE_SIZE).data
  } catch {
    return null
  }

  interface SamplePixel {r: number; g: number; b: number; s: number; l: number}
  const opaque: SamplePixel[] = []
  const filtered: SamplePixel[] = []
  for (let i = 0; i < data.length; i += 4) {
    if (data[i + 3] < 140) continue
    const r = data[i]
    const g = data[i + 1]
    const b = data[i + 2]
    const {s, l} = rgbToHsl(r, g, b)
    const px: SamplePixel = {r, g, b, s, l}
    opaque.push(px)
    // 排除纯白高光与极暗描边，避免金属反光或阴影抢占物品本体主色。
    if (!(l > 0.92 && s < 0.22) && !(l < 0.1 && s < 0.25)) filtered.push(px)
  }
  if (!opaque.length) return null
  const pixels = filtered.length >= Math.max(12, opaque.length * 0.18) ? filtered : opaque

  // 按 32 级色桶聚类（8×8×8），将 3D 图标同材质渐变收敛到同一桶，优先统计占比最多的主色。
  interface ColorBucket {count: number; sumR: number; sumG: number; sumB: number; sumS: number}
  const buckets = new Map<number, ColorBucket>()
  for (const px of pixels) {
    const key = ((px.r >> 5) << 6) | ((px.g >> 5) << 3) | (px.b >> 5)
    const bucket = buckets.get(key)
    if (bucket) {
      bucket.count += 1
      bucket.sumR += px.r
      bucket.sumG += px.g
      bucket.sumB += px.b
      bucket.sumS += px.s
    } else {
      buckets.set(key, {count: 1, sumR: px.r, sumG: px.g, sumB: px.b, sumS: px.s})
    }
  }

  let best: ColorBucket | null = null
  let bestScore = -1
  for (const bucket of buckets.values()) {
    const avgS = bucket.sumS / bucket.count
    // 以像素数量为主，仅叠加轻微饱和度权重，确保纯灰金属仍保留原灰、彩体图标不被暗边抢色。
    const score = bucket.count * (1 + avgS * 0.45)
    if (score > bestScore) {
      bestScore = score
      best = bucket
    }
  }
  if (!best) return null
  return rgbToHsl(best.sumR / best.count, best.sumG / best.count, best.sumB / best.count)
}

const formatWireHsl = (hsl: SampledHsl, theme: 'light' | 'dark'): string => {
  const {h} = hsl
  let {s, l} = hsl
  if (theme === 'light') {
    // 浅底模式下黄/青绿视觉亮度更高，略压低上限保证细线与速率文字清晰可辨。
    const maxL = h >= 40 && h <= 85 ? 0.4 : h > 85 && h <= 190 ? 0.43 : 0.48
    l = Math.min(maxL, Math.max(0.24, l))
    if (s >= 0.12) s = Math.min(0.78, s * 1.08)
  } else {
    // 深底模式下深蓝色视觉偏暗，略抬高下限保证对比度。
    const minL = h >= 215 && h <= 265 ? 0.62 : 0.56
    l = Math.min(0.74, Math.max(minL, l))
    if (s >= 0.12) s = Math.min(0.82, s * 1.05)
  }
  return `hsl(${Math.round(h)} ${Math.round(s * 100)}% ${Math.round(l * 100)}%)`
}

const cacheWireColors = (key: string, draw: (ctx: CanvasRenderingContext2D, size: number) => void): Record<'light' | 'dark', string> | null => {
  const sampled = extractDominantHsl(draw)
  const colors = sampled ? {light: formatWireHsl(sampled, 'light'), dark: formatWireHsl(sampled, 'dark')} : null
  wireColorsByCell.set(key, colors)
  return colors
}

/** 采集物品图标占比最多的主色，并按当前明暗主题返回适合线路与标签标注的 CSS 颜色；未就绪或无图标时返回 null。 */
export function factoryIconWireColor(name: string, theme: 'light' | 'dark'): string | null {
  if (!name) return null
  const image = spriteImage ?? ensureSpriteImage()
  const cell = factoryIconCell(name)
  if (!cell || !factoryIconImageReady.value) return null
  const key = `${cell.x}:${cell.y}`
  const cached = wireColorsByCell.get(key)
  if (cached !== undefined) return cached?.[theme] ?? null
  const cellSize = encyclopediaManifest.sprite.cell
  return cacheWireColors(key, (ctx, size) => {
    ctx.drawImage(image, cell.x, cell.y, cellSize, cellSize, 0, 0, size, size)
  })?.[theme] ?? null
}
