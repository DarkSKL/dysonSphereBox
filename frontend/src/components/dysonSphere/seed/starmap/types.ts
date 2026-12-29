// 文件职责：定义地图种子页面与三维戴森球星图组件之间的公开状态、悬停投影与控制句柄契约。
// 使用：pages/dysonSphere/seed.vue 与 components/dysonSphere/seed/galaxy-starmap.vue 共同引用本契约。
// 边界：仅声明类型，不引入 Three.js 运行时或页面响应式状态。

import type {GalaxyView, StarView} from '../../../../types/seed'

export type StarmapTheme = 'dark' | 'light'

export interface StarmapInsets {
  readonly left: number
  readonly right: number
  readonly top: number
  readonly bottom: number
}

export interface StarmapProps {
  /** 当前展示的星系完整投影；为空时呈现静默星图底场。 */
  readonly galaxy: GalaxyView | null
  /** 当前选中的恒星索引（0 基）。 */
  readonly selectedStarIndex: number | null
  /** 当前选中的行星索引（0 基，用于三维轨道视图与右侧面板联动）。 */
  readonly selectedPlanetIndex?: number | null
  /** 非空时进入该恒星系的三维行星轨道特写视图（对应游戏内“查看天体”）。 */
  readonly inspectedStarIndex?: number | null
  /** 当前规则或搜索命中的恒星索引集合。 */
  readonly matchedSet: ReadonlySet<number>
  /** 矿脉反查高亮的恒星索引集合（用于与规则命中区分展示）。 */
  readonly resourceHighlightSet?: ReadonlySet<number>
  /** 开启后弱化非命中恒星，保留空间位置参考。 */
  readonly highlightOnly: boolean
  /** 显示邻近星际航路导丝与母星测距矢量线。 */
  readonly showLinks: boolean
  /** 显示恒星标签（重要天体与命中星）。 */
  readonly showLabels: boolean
  /** 原生引擎 正在批量扫描时呈现克制的星图扫描波。 */
  readonly scanning: boolean
  /** 是否正在切换或重新生成星系。 */
  readonly loading: boolean
  /** 当前日/夜视觉主题。 */
  readonly theme: StarmapTheme
  /** 减少动态效果或全局关闭动画时降低粒子运动与平滑过渡。 */
  readonly reducedMotion: boolean
  /** 周围展开 HUD 抽屉占用的边距（px），用于让星团居中在可见画布中心。 */
  readonly insets: StarmapInsets
}

export interface StarmapHoverInfo {
  readonly star: StarView
  readonly x: number
  readonly y: number
  readonly distanceToBirth: number
  readonly matched: boolean
}

export interface StarmapExpose {
  /** 平滑复位相机到完整星团总览视角（并退出单恒星轨道特写）。 */
  resetView(): void
  /** 将观察焦点平滑移动至指定恒星（0 基索引）。 */
  focusStar(index: number): void
  /** 平滑进入指定恒星系的三维行星轨道视图（对应“查看天体”）。 */
  enterSystemView?(index: number): void
  /** 平滑退出单恒星轨道视图，返回银河星团总览。 */
  exitSystemView?(): void
  /** 在恒星轨道视图中聚焦指定行星。 */
  focusPlanet?(starIndex: number, planetIndex: number): void
}
