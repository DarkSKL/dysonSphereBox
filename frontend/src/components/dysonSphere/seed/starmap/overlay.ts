// 文件职责：把航路、战术标记和天体名称投影到清晰的 SVG 覆盖层。
// 使用：相机或选择变化时更新几何和避让布局，静止画面只推进选中准星的旋转。
// 边界：覆盖层不参与命中，坐标均为容器内 CSS 像素。名称只通过 textContent 写入。

import {Vector3} from 'three'
import {describeStarType} from '../../../../services/dysonSphere/seed-presentation'
import type {ChartStar, StarCatalog} from './catalog'
import type {Orbit} from './orbit'
import type {ChartBody, PlanetarySystem} from './planetary-system'
import type {StarmapProps} from './types'

const NS = 'http://www.w3.org/2000/svg'

function append<K extends keyof SVGElementTagNameMap>(root: SVGElement, tag: K, role: string): SVGElementTagNameMap[K] {
  const node = document.createElementNS(NS, tag)
  node.setAttribute('class', role)
  root.append(node)
  return node
}

function attr(node: SVGElement, name: string, value: string | number): void {
  const text = String(value)
  if (node.getAttribute(name) !== text) node.setAttribute(name, text)
}

function at(x: number, y: number): string {
  return x.toFixed(1) + ',' + y.toFixed(1)
}

function circle(x: number, y: number, r: number): string {
  const arc = 'a' + at(r, r) + ' 0 1 0 '
  return 'M' + at(x - r, y) + arc + at(2 * r, 0) + arc + at(-2 * r, 0)
}

function segment(a: Vector3, b: Vector3, padA: number, padB: number): string {
  const dx = b.x - a.x, dy = b.y - a.y
  const length = Math.hypot(dx, dy)
  if (length < padA + padB + 2) return ''
  return 'M' + at(a.x + padA * dx / length, a.y + padA * dy / length)
    + 'L' + at(b.x - padB * dx / length, b.y - padB * dy / length)
}

function markerRadius(node: ChartStar): number {
  return Math.max(8, node.radius + (node.star.type === 'BlackHole' ? 8 : 5))
}

// =============== 星名布局 ===============
// 说明：新星系或字体加载完成后批量量取原生文字宽度。按优先级依次尝试八个方向，重要天体允许延长引线。
interface Rect {
  left: number
  top: number
  right: number
  bottom: number
}

function overlaps(a: Rect, b: Rect): boolean {
  return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom
}

interface StarLabel {
  node: ChartStar
  text: SVGTextElement
  width: number
  priority: number
}

function priority(node: ChartStar): number {
  if (node.selected) return 9
  if (node.star.index === 0) return 8
  if (node.weight < .5) return 0
  if (node.star.type === 'BlackHole' || node.star.type === 'NeutronStar') return 7
  if (node.matched || node.resource) return 6
  if (node.star.type === 'GiantStar') return 5
  return node.star.spectr === 'O' ? 4 : 0
}

const directions = [[1, -1], [-1, -1], [1, 1], [-1, 1], [1, 0], [-1, 0], [0, -1], [0, 1]]
const placements = [0, 18, 36, 54].flatMap(gap => directions.map(([sx, sy]) => ({sx, sy, gap})))

function fits(rect: Rect, orbit: Orbit, occupied: Rect[]): boolean {
  const {safe, width, height} = orbit
  return rect.left > safe.left && rect.top > safe.top && rect.right < width - safe.right
    && rect.bottom < height - safe.bottom && !occupied.some(other => overlaps(other, rect))
}

export class ChartOverlay {
  private readonly lines: SVGGElement
  private readonly routes: SVGPathElement
  private readonly vector: SVGPathElement
  private readonly drops: SVGPathElement
  private readonly feet: SVGPathElement
  private readonly birth: SVGPathElement
  private readonly bearing: SVGPathElement
  private readonly systemMarks: SVGGElement
  private readonly planetMarker: SVGPathElement
  private readonly planetName: SVGTextElement
  private readonly planetLink: SVGPathElement
  private readonly matched: SVGPathElement
  private readonly resource: SVGPathElement
  private readonly hover: SVGPathElement
  private readonly target: SVGGElement
  private readonly reticle: SVGCircleElement
  private readonly sights: SVGPathElement
  private readonly leaders: SVGPathElement
  private readonly measure: SVGTextElement
  private readonly names: SVGGElement
  private labels: StarLabel[] = []
  private lastCatalog?: StarCatalog
  private measureWidths = true

  constructor(private readonly root: SVGSVGElement) {
    this.lines = append(root, 'g', 'map-lines')
    this.routes = append(this.lines, 'path', 'routes')
    this.vector = append(this.lines, 'path', 'vector')
    this.drops = append(this.lines, 'path', 'drops')
    this.feet = append(this.lines, 'path', 'feet')
    this.leaders = append(this.lines, 'path', 'leaders')
    this.birth = append(this.lines, 'path', 'birth')
    this.bearing = append(this.lines, 'path', 'bearing')
    this.matched = append(this.lines, 'path', 'matched')
    this.resource = append(this.lines, 'path', 'resource')
    this.hover = append(this.lines, 'path', 'hover')
    this.target = append(this.lines, 'g', 'target')
    this.reticle = append(this.target, 'circle', 'reticle')
    attr(this.reticle, 'pathLength', 120)
    this.sights = append(this.target, 'path', 'sights')
    attr(this.sights, 'd', 'M-1.2,0H-.89M.89,0H1.2M0,-1.2V-.89M0,.89V1.2')
    attr(this.sights, 'vector-effect', 'non-scaling-stroke')
    this.systemMarks = append(root, 'g', 'map-lines system-marks')
    this.planetMarker = append(this.systemMarks, 'path', 'planet-target')
    this.planetLink = append(this.systemMarks, 'path', 'drops')
    this.planetName = append(this.systemMarks, 'text', 'active')
    this.measure = append(root, 'text', 'measure')
    this.names = append(root, 'g', 'names')
  }

  invalidateFonts(): void {
    this.measureWidths = true
  }

  private syncNames(catalog: StarCatalog): void {
    if (this.lastCatalog !== catalog) {
      this.lastCatalog = catalog
      this.names.replaceChildren()
      this.labels = catalog.stars.map(node => {
        const text = append(this.names, 'text', 'name')
        const {type, spectr, name} = node.star
        text.textContent = name || describeStarType(type, spectr)
        return {node, text, priority: 0, width: 0}
      })
      this.measureWidths = true
    }
    if (this.measureWidths) {
      for (const label of this.labels) label.width = Math.ceil(label.text.getComputedTextLength()) + 3
      this.measureWidths = false
    }
  }

  // =============== 目标与测距 ===============
  // 说明：邻接导丝与目标测距共用开关，独立的高度投影跟随悬停和选中。端点留出星核半径，减少细线穿过光球。
  private drawLinks(catalog: StarCatalog, orbit: Orbit, props: StarmapProps,
    selection: ChartStar | undefined, hovered: ChartStar | null, occupied: Rect[]): void {
    let routes = '', vector = '', drops = '', feet = ''
    const {birth} = catalog
    if (props.showLinks) {
      for (const [a, b] of catalog.routes) {
        if (a.depth <= orbit.camera.near || b.depth <= orbit.camera.near) continue
        if ((a === birth && b === selection) || (a === selection && b === birth)) continue
        routes += segment(a.screen, b.screen, a.radius + 2, b.radius + 2)
      }
      if (birth && selection && selection !== birth && birth.depth > orbit.camera.near && selection.depth > orbit.camera.near) {
        vector = segment(birth.screen, selection.screen, birth.radius + 2, selection.radius + 2)
        if (vector) this.placeDistance(birth, selection, orbit, occupied)
      }
    }
    for (const node of [selection, hovered === selection ? null : hovered]) {
      if (!node?.visible || Math.abs(node.world.y) < .1) continue
      const foot = orbit.foot(node)
      if (foot) {
        const line = segment(node.screen, foot, node.radius + 3, 2)
        if (line) {
          drops += line
          feet += circle(foot.x, foot.y, 2.2)
        }
      }
    }
    if (!vector) attr(this.measure, 'visibility', 'hidden')
    attr(this.routes, 'd', routes)
    attr(this.routes, 'opacity', props.highlightOnly ? .42 : 1)
    attr(this.vector, 'd', vector)
    attr(this.drops, 'd', drops)
    attr(this.feet, 'd', feet)
  }

  private placeDistance(birth: ChartStar, star: ChartStar, orbit: Orbit, occupied: Rect[]): void {
    const a = birth.screen, b = star.screen
    const x = (a.x + b.x) / 2, y = (a.y + b.y) / 2
    const dx = b.x - a.x, dy = b.y - a.y, length = Math.hypot(dx, dy)
    const reading = star.distance.toFixed(1) + ' ly'
    if (this.measure.textContent !== reading) this.measure.textContent = reading
    const place = (px: number, py: number, obstacles: Rect[]): boolean => {
      const box = {left: px - 22, top: py - 9, right: px + 22, bottom: py + 9}
      if (!fits(box, orbit, obstacles)) return false
      occupied.push(box)
      attr(this.measure, 'visibility', 'visible')
      attr(this.measure, 'x', Math.round(px))
      attr(this.measure, 'y', Math.round(py) + 4)
      return true
    }
    // 优先选择线段中点两侧。垂直航线按半个字宽让位，密集处沿线移动一小段，避免压住星核。
    const clearance = 13 + Math.abs(dy / length) * 13
    for (const gap of [clearance, clearance + 14, clearance + 28]) {
      for (const shift of [0, -.12, .12, -.24, .24]) {
        for (const side of [1, -1]) {
          const px = x + dx * shift + side * dy / length * gap
          const py = y + dy * shift - side * dx / length * gap
          if (place(px, py, occupied)) return
        }
      }
    }
    // 高密度星区可能整条测距线都被标记环占满。在中点附近寻找避开实际星核的空白。
    const cores = this.labels.filter(label => label.node.visible).map(({node}) => {
      const {x, y} = node.screen
      const r = node.radius + 1
      return {left: x - r, top: y - r, right: x + r, bottom: y + r}
    })
    for (const {sx, sy, gap} of placements) {
      if (place(x + sx * (gap + 8), y + sy * (gap + 8), cores)) return
    }
    attr(this.measure, 'visibility', 'hidden')
  }

  private drawMarkers(catalog: StarCatalog, selection: ChartStar | undefined, hovered: ChartStar | null, wheel: ChartBody | null): void {
    let birth = '', bearing = '', matched = '', resource = '', hover = ''
    for (const node of catalog.stars) {
      if (!node.visible) continue
      const {x, y} = node.screen, radius = markerRadius(node)
      if (node === wheel) continue
      if (node.star.index === 0) {
        const d = Math.max(14, radius + 5)
        birth = circle(x, y, d)
        bearing = 'M' + at(x + d - 1, y - 3) + 'l10,5l-3,-6l4,-5Z'
      }
      if (node.matched) matched += circle(x, y, radius)
      if (node.resource) resource += circle(x, y, radius + 3.3)
      if (hovered === node && !node.selected) hover = circle(x, y, radius + 6)
    }
    attr(this.birth, 'd', birth)
    attr(this.bearing, 'd', bearing)
    if (selection === wheel || selection === catalog.birth) selection = undefined
    attr(this.matched, 'd', matched)
    attr(this.resource, 'd', resource)
    attr(this.hover, 'd', hover)
    attr(this.target, 'visibility', selection?.visible ? 'visible' : 'hidden')
    if (selection?.visible) {
      const r = markerRadius(selection) + 9
      // 圆周以自身半径参与 pathLength 分段；只缩放方位刻线，避免非缩放描边把圆弧压成点阵。
      attr(this.target, 'transform', 'translate(' + at(selection.screen.x, selection.screen.y) + ')')
      attr(this.reticle, 'r', r)
      attr(this.sights, 'transform', 'scale(' + r + ')')
    }
  }

  private drawNames(orbit: Orbit, occupied: Rect[], show: boolean, wheel: ChartBody | null): void {
    let leaders = ''
    for (const label of this.labels) label.priority = show && label.node.visible && label.node !== wheel ? priority(label.node) : 0
    this.labels.sort((a, b) => b.priority - a.priority || a.node.star.index - b.node.star.index)
    for (const {node, width, text, priority} of this.labels) {
      let placed = false
      if (priority) {
        const {x, y} = node.screen
        const r = markerRadius(node) + (node.selected ? 11 : 3)
        for (const {sx, sy, gap} of placements) {
          if (gap && priority < 7) break
          const px = Math.round(x + sx * (r + 9 + gap) - (sx === 1 ? 0 : sx === 0 ? width / 2 : width))
          const py = Math.round(y + sy * (r + (sx ? 2 : 10) + gap))
          const box = {left: px - 4, top: py - 9, right: px + width + 4, bottom: py + 9}
          if (!fits(box, orbit, occupied)) continue
          occupied.push(box)
          attr(text, 'x', px)
          attr(text, 'y', py + 4)
          attr(text, 'class', node.selected ? 'active' : node.star.index === 0 ? 'home' : node.matched ? 'hit' : 'name')
          if (sx) {
            const end = sx > 0 ? px - 3 : px + width + 1
            const norm = sy ? .707 : 1
            leaders += 'M' + at(x + sx * r * norm, y + sy * r * norm) + 'L' + at(end - sx * 4, py) + 'H' + end
          } else if (gap) {
            leaders += 'M' + at(x, y + sy * r) + 'V' + (py - sy * 10)
          }
          placed = true
          break
        }
      }
      attr(text, 'visibility', placed ? 'visible' : 'hidden')
    }
    attr(this.leaders, 'd', leaders)
  }

  // =============== 恒星系近景标注 ===============
  // 说明：近景只保留行星方位、瞄准环与当前名称；轮盘已经显示同一目标的信息时不重复叠字。
  private drawSystem(system: PlanetarySystem, orbit: Orbit, props: StarmapProps,
    hover: ChartBody | null, wheel: ChartBody | null): void {
    const selected = system.planets.find(body => body.planet.index === props.selectedPlanetIndex)
    const node = hover ?? selected
    const primary = system.primary
    let link = ''
    if (selected?.visible && props.showLinks && primary.visible) {
      link = segment(primary.screen, selected.screen, primary.radius + 6, selected.radius + 4)
    }
    attr(this.planetLink, 'd', link)
    attr(this.planetMarker, 'd', node?.visible && node !== wheel ? circle(node.screen.x, node.screen.y, node.radius + 5) : '')
    if (!node?.visible || !props.showLabels || wheel) {
      attr(this.planetName, 'visibility', 'hidden')
      return
    }
    const text = 'planet' in node ? primary.star.name + ' - ' + (node.planet.index + 1) + ' 号星' : node.star.name
    if (this.planetName.textContent !== text) this.planetName.textContent = text
    attr(this.planetName, 'visibility', 'visible')
    const flip = orbit.width - orbit.safe.right - node.screen.x < 174 && node.screen.x - orbit.safe.left > 174
    const dy = node.screen.y < orbit.safe.top + 22 ? 17 : -8
    attr(this.planetName, 'text-anchor', flip ? 'end' : 'start')
    attr(this.planetName, 'x', Math.round(node.screen.x + (node.radius + 9) * (flip ? -1 : 1)))
    attr(this.planetName, 'y', Math.round(node.screen.y + dy))
  }

  update(catalog: StarCatalog, orbit: Orbit, props: StarmapProps, hover: ChartBody | null,
    system: PlanetarySystem | null, wheel: ChartBody | null): void {
    const galaxyMode = !system && orbit.systemMix < .5
    attr(this.lines, 'display', galaxyMode ? 'inline' : 'none')
    attr(this.names, 'display', galaxyMode ? 'inline' : 'none')
    attr(this.systemMarks, 'display', system && orbit.systemMix > .8 ? 'inline' : 'none')
    if (!galaxyMode) {
      attr(this.measure, 'visibility', 'hidden')
      if (system) this.drawSystem(system, orbit, props, hover, wheel)
      return
    }
    const hovered = hover && 'star' in hover ? hover : null
    this.syncNames(catalog)
    const selection = catalog.stars.find(star => star.selected)
    const occupied: Rect[] = []
    for (const node of catalog.stars) {
      if (!node.visible) continue
      const {x, y} = node.screen
      const r = node.selected ? markerRadius(node) + 8 : node.matched || node.resource ? markerRadius(node) : node.radius + 2
      occupied.push({left: x - r, top: y - r, right: x + r, bottom: y + r})
    }
    this.drawMarkers(catalog, selection, hovered, wheel)
    if (wheel?.visible) {
      const {x, y} = wheel.screen
      occupied.push({left: x - 119, top: y - 57, right: x + 193, bottom: y + 94})
    }
    this.drawLinks(catalog, orbit, props, selection, hovered, occupied)
    if (wheel?.visible && wheel === selection) attr(this.measure, 'visibility', 'hidden')
    this.drawNames(orbit, occupied, props.showLabels, wheel)
  }

  animate(time: number): void {
    if (this.target.getAttribute('visibility') === 'visible') attr(this.reticle, 'transform', 'rotate(' + (time * 8).toFixed(2) + ')')
  }

  dispose(): void {
    this.root.replaceChildren()
  }
}
