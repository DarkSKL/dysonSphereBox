// =============== 盒子宠物材质 ===============
// 说明：日夜主题改变黑色球壳的环境反射，屏幕保持琥珀边缘与奶油色亮芯。
export type PetTheme = 'light' | 'dark'
type RGB = readonly [red: number, green: number, blue: number]
type Ink = readonly [face: string, core: string, glow: string]
export type Tone = 'primary' | 'bright' | 'gold' | 'lemon' | 'honey' | 'orange' | 'red'
  | 'pink' | 'mauve' | 'blue' | 'ice' | 'cyan' | 'mint'

export interface PetPalette {
  readonly base: RGB
  readonly sky: RGB
  readonly key: RGB
  readonly rim: RGB
  readonly bounce: RGB
  readonly dim: string
  readonly lattice: string
  readonly bloom: number
  readonly inks: Record<Tone, Ink>
}

const gold: Ink = ['#ffae28', '#fff4bf', '#ff8a09']
const cool: Ink = ['#66cfe5', '#ddfbff', '#159acc']
const inks: Record<Tone, Ink> = {
  primary: gold, gold,
  bright: ['#ffc746', '#fffbe0', '#ffa91c'],
  lemon: ['#ffcb43', '#fff8be', '#ffa816'],
  honey: ['#ff9f1e', '#ffe9a2', '#f67d0c'],
  orange: ['#ff862b', '#ffe0a3', '#fa6110'],
  red: ['#ff5351', '#ffbca6', '#ff3224'],
  pink: ['#ff7991', '#ffe2d7', '#ff596f'],
  mauve: gold, blue: cool, ice: gold, cyan: cool,
  mint: ['#42d8a4', '#ccffe1', '#14c188'],
}

const light: PetPalette = {
  base: [6, 7, 10],
  sky: [31, 33, 38],
  key: [222, 228, 239],
  rim: [182, 194, 215],
  bounce: [126, 125, 133],
  dim: '#08090c',
  lattice: '#c9c9cd',
  bloom: .53,
  inks,
}

const dark: PetPalette = {
  base: [4, 6, 11],
  sky: [24, 29, 40],
  key: [188, 213, 246],
  rim: [137, 171, 217],
  bounce: [112, 139, 186],
  dim: '#03060d',
  lattice: '#aec9ea',
  bloom: .46,
  inks,
}

export const orbPalettes: Readonly<Record<PetTheme, PetPalette>> = { light, dark }

// 数字雨从公共入口读取主色和暗部。保留原有日夜配色，避免球壳与眼睛改色影响控制台。
export const petPalettes: Readonly<Record<PetTheme, PetPalette>> = {
  light: { ...light, dim: '#18181a', inks: { ...inks, primary: ['#ffbc46', '#fff1c2', '#e69626'] } },
  dark: { ...dark, inks: { ...inks, primary: ['#4cc2ff', '#dff4ff', '#1a92f4'] } },
}
