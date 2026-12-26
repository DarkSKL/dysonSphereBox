// =============== 盒子宠物材质 ===============
// 说明：球壳沿用盒子日间的石墨灰与夜间的深空蓝。分开控制环境光、主光、轮廓光和底部反射，
// 让球面跟随侧栏底色变换，眼睛的亮度和语义色由独立的点阵调色板控制。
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

// 日间用中性棚光勾出球壳，待机眼睛呼应首页恒星和快捷栏的金色点缀。
const light: PetPalette = {
  base: [22, 22, 24],
  sky: [46, 46, 49],
  key: [230, 230, 232],
  rim: [182, 182, 188],
  bounce: [141, 118, 88],
  dim: '#18181a',
  lattice: '#c9c9cd',
  bloom: .34,
  inks: {
    primary: ['#ffbc46', '#fff1c2', '#e69626'],
    bright: ['#ffcf69', '#fff7dd', '#f3ae38'],
    gold: ['#edb448', '#fff0bf', '#d49408'],
    lemon: ['#ffda77', '#fff6c9', '#dca53b'],
    honey: ['#ffb654', '#ffe4a3', '#b97826'],
    orange: ['#fa8c58', '#ffdbac', '#ce6336'],
    red: ['#f77378', '#ffd5cf', '#a8434a'],
    pink: ['#f28ca7', '#ffe0e1', '#ca5679'],
    mauve: ['#cab8e9', '#f7edff', '#906dbb'],
    blue: ['#aec5dc', '#ebf5ff', '#657f9a'],
    ice: ['#dedee2', '#ffffff', '#acacb2'],
    cyan: ['#afdbdd', '#efffff', '#5c959a'],
    mint: ['#8dd5af', '#e0ffef', '#4a7560'],
  },
}

// 夜间主光及边缘对应 --ds-brand 和戴森壳蓝色高光，暖色留给提醒和情绪。
const dark: PetPalette = {
  base: [3, 8, 17],
  sky: [13, 35, 61],
  key: [148, 213, 255],
  rim: [76, 194, 255],
  bounce: [91, 96, 221],
  dim: '#03060d',
  lattice: '#9fe2ff',
  bloom: .68,
  inks: {
    primary: ['#4cc2ff', '#dff4ff', '#1a92f4'],
    bright: ['#7dd4ff', '#ecfbff', '#38adff'],
    gold: ['#ffc93a', '#fff3ce', '#ff9d24'],
    lemon: ['#ffe27d', '#fff9de', '#ffc15a'],
    honey: ['#ffc15a', '#ffedc0', '#ff922b'],
    orange: ['#ff805e', '#ffdeb1', '#fa513f'],
    red: ['#ff6b7f', '#ffcedc', '#f5415a'],
    pink: ['#ff89ba', '#ffe6ed', '#f84e94'],
    mauve: ['#b69cff', '#efebff', '#7a6cff'],
    blue: ['#6aa8ff', '#e2f2ff', '#3a79ff'],
    ice: ['#bfeaff', '#f4fcff', '#5fb4ff'],
    cyan: ['#5fe0ff', '#d8faff', '#23bfff'],
    mint: ['#3ee0b0', '#cefff0', '#10c693'],
  },
}

export const petPalettes: Readonly<Record<PetTheme, PetPalette>> = {light, dark}
