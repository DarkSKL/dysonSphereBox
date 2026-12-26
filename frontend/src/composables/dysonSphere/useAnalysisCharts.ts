import {computed, ref, type ComputedRef} from 'vue'
import {useThemeMode} from '../useThemeMode'
import {factoryIconStyle} from '../../services/dysonSphere/factory-icons'
import type {ShareEntry, ShareMetric} from '../../utils/dysonSphere/factory-analysis'

// =============== 量化分析图表基础 ===============
// 职责：为 G6 图表、SVG 占比环与 three.js 平台提供随日夜主题切换的调色板、字体与浮层图标；使用：量化分析各图表组件。
// 边界：Canvas 不解析 CSS 变量，颜色在此显式维护并与平面预览的平台配色对齐；只负责视觉，不处理统计口径。

export interface AnalysisPalette {
  readonly dark: boolean
  readonly text: string
  readonly sub: string
  readonly muted: string
  readonly grid: string
  /** 用电地层按矿蓝、青瓷、珊瑚、鸢紫等色相区分建筑，留出恒星金标识总量峰值。 */
  readonly powerLayers: readonly string[]
  /** 整体占比四个口径各自的单色相明度梯：建筑蓝、电力金、生产青、空间紫，四条梯的明度逐级对齐；台地与占比环共用 */
  readonly shareRamps: Readonly<Record<ShareMetric, readonly string[]>>
  /** 等距块侧壁混入的冷色阴影：顶面最亮，侧面按受光向它混合，得到纪念碑谷式三面明暗 */
  readonly shadeTint: string
  /** 唯一强调色：持续剩余等需要处理的量 */
  readonly hero: string
  /** 占比台地的弱化色与基座颜色。 */
  readonly tileB: string
  readonly cliffLeft: string
  readonly fontUi: string
  readonly fontDisplay: string
}

type PaletteSource = Omit<AnalysisPalette, 'fontUi' | 'fontDisplay'>
// 夜间：深空背景上的能量梯（色相取自应用夜间的炫蓝、恒星金、启用青与渐变紫）；日间：行星白昼下的低饱和梯。平台色取自平面预览调色板。
// 四条占比梯按 OKLCH 推导：沿用建筑梯每一级的明度与彩度，只替换色相，四张卡片因此同样醒目。
const DARK_BUILDING = ['#16253f', '#1a3a5e', '#1f5683', '#2a78b0', '#3c9fdc', '#86d3ff']
const LIGHT_BUILDING = ['#dbe3ee', '#b8cbe1', '#8daace', '#5d86bb', '#2f629f', '#173c6c']
const SOURCES: Readonly<Record<'dark' | 'light', PaletteSource>> = {
  dark: {
    dark: true,
    text: '#eceef8', sub: 'rgba(214, 216, 236, 0.78)', muted: 'rgba(170, 172, 200, 0.62)',
    grid: 'rgba(140, 170, 230, 0.13)',
    powerLayers: ['#508cb1', '#6bb6ac', '#dc9489', '#a698ca', '#bdab79', '#7898cd', '#89af88', '#c089a9'],
    shareRamps: {
      building: DARK_BUILDING,
      power: ['#332202', '#4c3402', '#6c4c00', '#956901', '#c28b09', '#f6be57'],
      production: ['#022d21', '#004433', '#02614b', '#058668', '#0daf89', '#66e3bc'],
      space: ['#24203f', '#37315f', '#504885', '#6e65b4', '#9187e4', '#c4c0ff'],
    },
    shadeTint: '#01040b',
    hero: '#ffc15a',
    tileB: '#0f1626', cliffLeft: '#182038',
  },
  light: {
    dark: false,
    text: '#18181a', sub: 'rgba(24, 24, 26, 0.74)', muted: '#707072',
    grid: 'rgba(24, 40, 70, 0.09)',
    powerLayers: ['#567e9a', '#52978e', '#be8073', '#9283ad', '#aa976b', '#7185ad', '#789675', '#ad8099'],
    shareRamps: {
      building: LIGHT_BUILDING,
      power: ['#e9e1d5', '#d7c6ad', '#bea379', '#a47c39', '#805801', '#513700'],
      production: ['#d8e6e1', '#b3d1c6', '#82b4a3', '#43957e', '#02725b', '#014838'],
      space: ['#e1e1ee', '#c6c6e2', '#a4a2cf', '#807abc', '#5e54a0', '#3a326c'],
    },
    shadeTint: '#1b2333',
    hero: '#c0841f',
    tileB: '#dfe6ef', cliffLeft: '#c2ccdb',
  },
}

// =============== Canvas 字体 ===============
// 说明：读取全局字体栈；Oxanium 加载完成后再更新数值字体，避免首帧图表固定使用回退字体。
const fontUi = ref('')
const fontDisplay = ref('')
let fontProbe: Promise<void> | undefined
const loadAnalysisFonts = (): void => {
  if (fontProbe) return
  const style = getComputedStyle(document.documentElement)
  fontUi.value = style.getPropertyValue('--ds-font-ui').trim()
  const display = style.getPropertyValue('--ds-font-display').trim()
  fontProbe = document.fonts.load('600 12px Oxanium').then(() => { fontDisplay.value = display }).catch(() => { fontDisplay.value = display })
}

/** 当前主题的分析调色板；主题切换或字体加载完成后图表配置随之重新计算 */
export const useAnalysisPalette = (): ComputedRef<AnalysisPalette> => {
  const {themeMode} = useThemeMode()
  loadAnalysisFonts()
  return computed(() => {
    const ui = fontUi.value || 'sans-serif'
    return {...SOURCES[themeMode.value === 'dark' ? 'dark' : 'light'], fontUi: ui, fontDisplay: fontDisplay.value || ui}
  })
}

/** 用户偏好减少动态效果时关闭图表入场动画 */
export const analysisReducedMotion = (): boolean => window.matchMedia('(prefers-reduced-motion: reduce)').matches

// =============== 颜色工具 ===============
const parseHex = (hex: string): [number, number, number] => {
  const value = /^#([0-9a-f]{6})$/i.exec(hex)?.[1] ?? '000000'
  return [0, 2, 4].map(offset => Number.parseInt(value.slice(offset, offset + 2), 16)) as [number, number, number]
}
const toHex = (channels: readonly number[]): string => `#${channels.map(channel => Math.round(Math.min(255, Math.max(0, channel))).toString(16).padStart(2, '0')).join('')}`
/** #rrggbb 线性混合，t=0 为 a，t=1 为 b */
export const mixHex = (a: string, b: string, t: number): string => {
  const from = parseHex(a)
  const to = parseHex(b)
  return toHex(from.map((channel, index) => channel + (to[index] - channel) * t))
}
/** 按 0–1 在明度梯上插值 */
export const rampAt = (ramp: readonly string[], t: number): string => {
  const clamped = Math.min(1, Math.max(0, Number.isFinite(t) ? t : 0))
  const position = clamped * (ramp.length - 1)
  const index = Math.min(ramp.length - 2, Math.floor(position))
  return mixHex(ramp[index], ramp[index + 1], position - index)
}
/**
 * 整体占比条目的顶面色：台地与占比环共用，同一条目在两处颜色一致。
 * ratio 为该项数值 ÷ 当前口径最大项，按明度梯 0.3–1 取色，最小的块也不会融进背景；
 * 空间构成按角色取固定明度，空地返回 null，由调用方画成空置样式。
 */
export const shareEntryTone = (palette: AnalysisPalette, metric: ShareMetric, entry: ShareEntry, ratio: number): string | null => {
  const ramp = palette.shareRamps[metric]
  if (entry.kind === 'space') return entry.role === 'empty' ? null : rampAt(ramp, entry.role === 'building' ? 0.92 : 0.6)
  return rampAt(ramp, 0.3 + 0.7 * Math.min(1, Math.max(0, ratio)))
}

/** 浮层里的物品图标：复用图鉴精灵背景样式拼成行内 HTML；图标缺失时返回同尺寸空位，保持文字对齐 */
export const iconHtml = (name: string, size = 18): string => {
  const style = factoryIconStyle(name, size)
  const css = Object.entries(style ?? {width: `${size}px`, height: `${size}px`}).map(([key, value]) => `${key.replace(/[A-Z]/g, char => `-${char.toLowerCase()}`)}:${value}`).join(';')
  return `<span style="display:inline-block;flex:0 0 auto;vertical-align:-4px;margin-right:6px;background-repeat:no-repeat;${css}"></span>`
}
