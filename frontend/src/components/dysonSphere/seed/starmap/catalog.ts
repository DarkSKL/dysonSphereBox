// 文件职责：把只读星系投影整理成星表，计算光谱、视觉半径、航路及屏幕命中。
// 使用：换种子时重建星表与航路，渲染、标注、拾取共用每颗星的同一份投影。
// 边界：光年坐标与索引始终使用引擎值，视觉缩放和筛选不会修改星系数据。

import {Color, MathUtils, Vector3} from 'three'
import type {GalaxyView, SpectrType, StarView} from '../../../../types/seed'
import {starDistanceToBirth, starIndicatorColor} from '../../../../services/dysonSphere/seed-presentation'
import type {StarmapProps} from './types'

// =============== 光谱与星等 ===============
// 说明：用列表与轨道仪的光谱色作色标，在相邻色标间按引擎温度参数连续插值，保留谱型的辨识度。
const spectrum: readonly [number, SpectrType][] = [
  [0, 'M'], [.13, 'K'], [.26, 'G'], [.44, 'F'], [.66, 'A'], [.89, 'B'], [1, 'O'],
]

function spectralColor(star: StarView, dark: boolean): Color {
  const base = new Color(starIndicatorColor(star, dark))
  if (star.spectr === 'X' || star.color === undefined) return base
  const t = MathUtils.clamp(star.color, 0, 1)
  const i = Math.max(1, spectrum.findIndex(([p]) => p >= t))
  const [lo, a] = spectrum[i - 1], [hi, b] = spectrum[i]
  const stop = (spectr: SpectrType) => new Color(starIndicatorColor({type: star.type, spectr}, dark))
  return base.lerp(stop(a).lerp(stop(b), (t - lo) / (hi - lo)), .68)
}

/** 映射到总览下的 CSS 像素半径，压缩巨星尺寸差，同时保留白矮星的亮点。 */
function discRadius(star: StarView): number {
  switch (star.type) {
    case 'BlackHole': return 3.75
    case 'NeutronStar': return 1.88
    case 'WhiteDwarf': return 1.25
    case 'GiantStar': return 2.2 + Math.sqrt(star.radius) * .34
    default: return .58 + .45 * Math.sqrt(star.radius) + .37 * star.luminosity
  }
}

export class ChartStar {
  readonly world: Vector3
  readonly screen = new Vector3()
  readonly dark: Color
  readonly light: Color
  readonly baseRadius: number
  readonly distance: number
  readonly special: boolean
  readonly spike: number
  depth = 0
  radius = 0
  visible = false
  weight = 1
  matched = false
  resource = false
  selected = false

  constructor(readonly star: StarView) {
    this.world = new Vector3(...star.position)
    this.distance = starDistanceToBirth(star)
    this.baseRadius = discRadius(star)
    this.dark = spectralColor(star, true)
    this.light = spectralColor(star, false)
    this.special = star.type !== 'MainSeqStar' || star.spectr === 'O'
    this.spike = star.type === 'WhiteDwarf' ? .69 : star.type === 'GiantStar' ? 1
      : ({O: 1, B: .86, A: .6} as Partial<Record<SpectrType, number>>)[star.spectr] ?? 0
  }

  /** 规则和矿脉两种命中可同时出现。当前选中星始终保留完整读数。 */
  update(props: StarmapProps, blend: number, behindWheel: boolean): void {
    const index = this.star.index
    this.matched = props.matchedSet.has(index)
    this.resource = props.resourceHighlightSet?.has(index) ?? false
    this.selected = index === props.selectedStarIndex
    const dim = props.highlightOnly && !this.matched && !this.resource && !this.selected
    const target = dim ? .2 : behindWheel ? .48 : 1
    this.weight = Math.abs(this.weight - target) < .001 ? target : MathUtils.lerp(this.weight, target, blend)
  }
}

export type Route = readonly [ChartStar, ChartStar]

// =============== 邻近航路 ===============
// 说明：先用 Kruskal 算法连通星团，再补短程边。星系最多 64 星，全量排序只在换星系时发生。
// 边界：星表顺序可以随相机深度调整，航路始终引用端点本身，不通过数组下标反查。
export function buildRoutes(stars: readonly ChartStar[]): Route[] {
  const edges: {a: number; b: number; length: number}[] = []
  const groups = stars.map((_, i) => i)
  const degree = stars.map(() => 0)
  for (let a = 0; a < stars.length; a++) {
    for (let b = a + 1; b < stars.length; b++) {
      edges.push({a, b, length: stars[a].world.distanceTo(stars[b].world)})
    }
  }
  edges.sort((a, b) => a.length - b.length)
  const routes: Route[] = []
  const nearby: typeof edges = []
  function connect(a: number, b: number): void {
    routes.push([stars[a], stars[b]])
    degree[a]++
    degree[b]++
  }
  for (const edge of edges) {
    const {a, b, length} = edge
    const from = groups[a], to = groups[b]
    if (from === to) {
      if (length <= 5.7) nearby.push(edge)
      continue
    }
    connect(a, b)
    for (let i = 0; i < groups.length; i++) {
      if (groups[i] === from) groups[i] = to
    }
  }
  for (const {a, b} of nearby) {
    if (Math.max(degree[a], degree[b]) < 4 && Math.min(degree[a], degree[b]) < 3) connect(a, b)
  }
  return routes
}

export class StarCatalog {
  readonly stars: ChartStar[]
  readonly routes: Route[]
  readonly birth?: ChartStar

  constructor(galaxy: GalaxyView | null) {
    this.stars = galaxy?.stars.map(star => new ChartStar(star)) ?? []
    this.routes = buildRoutes(this.stars)
    this.birth = this.stars.find(node => node.star.index === 0)
  }

  /** 在 CSS 像素空间拾取，距离相近时优先近景、命中星和特殊天体。 */
  pick(x: number, y: number): ChartStar | null {
    let best: ChartStar | null = null
    let score = Infinity
    for (const node of this.stars) {
      if (!node.visible) continue
      const distance = Math.hypot(node.screen.x - x, node.screen.y - y)
      if (distance > Math.max(18, node.radius + 5)) continue
      const rank = distance + Math.min(3, node.depth * .035)
        - (node.matched || node.resource ? 2.2 : 0) - (node.special ? 1.1 : 0)
      if (rank < score) {
        score = rank
        best = node
      }
    }
    return best
  }
}
