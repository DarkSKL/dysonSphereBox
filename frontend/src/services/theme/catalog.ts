import modules from '../../../../helper/theme/spec/catalog.json'
import type {Action, Layer, OfficialModule, OfficialPart, Theme, ThemePage, Target} from './types'

// =============== 发布目录 ===============
// 说明：编译器、文件手册、画布和正式渲染器共享模块标识，布局副本使用独立实例。
export const catalog: OfficialModule[] = modules
export const byModule = new Map(catalog.map(module => [module.id, module]))
export const byType = new Map(catalog.flatMap(module =>
  module.parts.map(part => [module.id + '.' + part.key, {module, part}] as const)))
export const basic: Record<string, string> = {
  text: '文本', image: '图片动图', button: '快捷按钮', icon: '图标',
  rectangle: '矩形', circle: '圆形', line: '直线', divider: '分隔线', gradient: '渐变',
  container: '自由容器', row: '横向排列', column: '纵向排列', grid: '网格', group: '分组',
}
export const containers = new Set(['container', 'group', 'column', 'row', 'grid'])
export const actionLabels: Record<Action, string> = {
  themes: '我的主题', account: '账号信息', sponsor: '赞助中心', toggleMode: '切换日夜模式',
  notifications: '通知中心', settings: '全局设置', logs: '操作日志', home: '游戏首页', community: '社区首页',
  encyclopedia: '游戏图鉴', headless: '开服管理', blueprints: '蓝图库', mods: '模组库',
  industry: '特殊蓝图（跨星球产业线）', seed: '地图种子',
  tools: '量化与蓝图', resources: '本地资源',
}
export const routeActions: Partial<Record<Action, string>> = {
  settings: 'system.settings', logs: 'system.log', home: 'game.home', community: 'community.home',
  encyclopedia: 'encyclopedia', headless: 'game.headless', blueprints: 'game.resources', mods: 'game.resources',
  industry: 'game.industry', seed: 'game.seed',
  tools: 'game.blueprint', resources: 'game.resources',
}
export const typeTitle = (type: string) => basic[type] ?? byType.get(type)?.part.name ?? type
export const labelOf = (node: Layer) => node.title || node.props?.text || typeTitle(node.type)
export const isTarget = (to: Target) => Boolean(to.action || to.route || to.page)
export const pagePath = (route: string, slug?: string) => {
  const module = byModule.get(route)
  if (!module) return ''
  if (route === 'community.activity' && slug === 'co-creator-form') return '/community/activity/co-creator#apply'
  const path = module.path.replace(/\/index$/, '').replace('[slug]', encodeURIComponent(slug || 'co-creator'))
  return '/' + path
}
export const homePage = (theme: Theme) => theme.pages?.find(p => p.id === theme.home) ?? theme.pages?.[0]
export const clone = <T>(value: T): T => JSON.parse(JSON.stringify(value)) as T
export const freshId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)),
  digit => digit.toString(16).padStart(2, '0')).join('')
export const keyOf = (prefix: string) => prefix + '-' + freshId().slice(0, 12)
export const businessKey = (node: Layer) => node.instance ? 'instance/' + node.instance : 'single/' + node.id
export function descendants(nodes: Layer[] = []): Layer[] {
  return nodes.flatMap(child => [child, ...descendants(child.children)])
}
export const allLayers = (theme: Theme) => [
  ...descendants(theme.navigation?.children), ...(theme.pages ?? []).flatMap(p => descendants(p.children)),
]

// =============== 两个入口共用的起点 ===============
// 说明：模板是普通的层级数据，插入后一律可拆、可移动。手册的示例使用稳定可读的英文 ID。
export function blankPage(id: string, title: string): ThemePage {
  return {id, title, adapt: 'reflow', width: 1280, height: 760, layout: {type: 'free'}, children: []}
}

export function blankTheme(): Theme {
  return {version: 1, name: '未命名主题', home: 'home', pages: [blankPage('home', '首页')]}
}

// 官方标题、分类栏和编辑区各有不同的最小内容高度。文件起点和拖入控件使用同一组建议尺寸。
const controlSize: Record<string, [number, number]> = {
  'game.home.title': [440, 56], 'game.home.settings': [44, 44],
  'game.control.title': [440, 72], 'game.control.suggestions': [580, 54],
  'game.control.composer': [650, 155], 'game.chat.composer': [650, 145],
  'game.mods.source': [154, 38], 'game.mods.language': [56, 38],
  'game.headless.title': [380, 56], 'game.headless.meta': [840, 52],
  'game.headless.network': [560, 390], 'game.headless.logs': [600, 446],
  'game.headless.dependency': [520, 242],
  'game.headless.configPanel': [410, 290], 'game.headless.archive': [320, 40],
  'game.industry.title': [268, 44], 'game.industry.saves': [426, 44], 'game.industry.settings': [332, 580],
  'game.industry.goals': [334, 208], 'game.industry.byproducts': [334, 182], 'game.industry.conditions': [334, 348],
  'game.industry.energy': [334, 220], 'game.industry.photons': [334, 168], 'game.industry.mining': [334, 320],
  'game.industry.recipes': [334, 168], 'game.industry.logistics': [334, 222], 'game.industry.compute': [334, 186],
  'game.industry.run': [632, 84], 'game.industry.views': [500, 50], 'game.industry.results': [1024, 630],
  'game.seed.toolbar': [960, 68], 'game.seed.scanner': [360, 542], 'game.seed.inspector': [320, 542],
  'game.seed.results': [1024, 630],
  'game.blueprint.palette': [280, 480], 'game.blueprint.canvasTools': [680, 62],
  'game.blueprint.cascadePanel': [520, 360], 'game.chat.history': [268, 490],
  'system.log.advanced': [730, 335], 'system.log.dates': [400, 40],
  'game.settings.path': [750, 146], 'game.settings.bepin': [750, 210],
  'encyclopedia.categories': [560, 82], 'encyclopedia.source': [376, 44],
  'community.home.discussions': [900, 460], 'community.profile.profile': [900, 300],
  'community.feedback.status': [430, 68], 'community.feedback.stars': [300, 270],
  'community.activity.tools': [680, 56],
  'system.log.search': [320, 42], 'system.credits.title': [270, 62],
  'system.settings.server': [720, 122], 'system.settings.scale': [720, 142],
  'system.settings.animation': [720, 165], 'system.settings.update': [720, 385],
}
export function defaultBox(type: string): [number, number] {
  if (Object.hasOwn(controlSize, type)) return controlSize[type]
  const kind = byType.get(type)?.part.kind
  if (kind === 'results') return [580, 420]
  if (kind === 'search' || kind === 'input') return [280, 38]
  if (kind === 'button') return [112, 38]
  if (kind === 'text') return [220, 40]
  if (kind === 'tabs') return [360, 48]
  if (kind === 'region') return [450, 180]
  switch (type) {
    case 'icon': return [42, 42]
    case 'text': return [230, 50]
    case 'button': return [132, 42]
    case 'line': case 'divider': return [260, 2]
    case 'circle': return [120, 120]
    case 'container': case 'row': case 'column': case 'group': case 'grid': return [480, 280]
    default: return [240, 156]
  }
}

export function makeLayer(type: string): Layer {
  const node: Layer = {id: keyOf('layer'), type, title: typeTitle(type)}
  const [width, height] = defaultBox(type)
  node.frame = {width, height}
  if (type === 'text') {
    node.props = {text: '在这里输入文字'}
    node.style = {fontSize: 22}
  } else if (type === 'button') {
    node.props = {text: '我的主题', icon: 'palette'}
    node.action = 'themes'
  } else if (type === 'icon') {
    node.props = {icon: 'orbit'}
  } else if (['circle', 'rectangle', 'gradient', 'line'].includes(type)) {
    node.style = type === 'gradient'
      ? {backgroundColor: '#1647a5', gradientTo: '#66d6ff', angle: 120, radius: 4}
      : {backgroundColor: '#478ebc', radius: type === 'rectangle' ? 4 : undefined}
  } else if (containers.has(type)) {
    node.children = []
    node.layout = {type: type === 'row' || type === 'column' || type === 'grid' ? type : 'free', gap: 10}
  }
  return node
}

function templateControl(part: OfficialPart, module: string, prefix: string, multiple: boolean): Layer {
  const type = module + '.' + part.key
  const [width, height] = defaultBox(type)
  const frame = part.kind === 'results' ? {grow: 1}
    : part.kind === 'search' || part.kind === 'input' ? {height, grow: 1}
    : part.kind === 'region' ? {height, grow: multiple ? 1 : 0}
    : {height, ...(multiple ? {width} : {})}
  const priority = type === 'system.about.authors' ? {z: 2} : {}
  return {id: prefix + '-' + part.key, type, frame, instance: prefix, ...priority}
}

export function officialPage(module: OfficialModule, prefix: string): ThemePage {
  const page = blankPage(prefix + '-page', module.label)
  page.layout = {type: 'column', gap: 12}
  if (module.id !== 'game.home') page.style = {padding: 18}
  page.children = module.template.map((row, i): Layer => {
    const controls = row.map(key => templateControl(module.parts.find(part => part.key === key)!, module.id, prefix, row.length > 1))
    if (controls.length === 1) return controls[0]
    return {id: prefix + '-bar-' + i, type: 'row', title: '工具栏', layout: {type: 'row', gap: 10, align: 'center', wrap: true}, children: controls}
  })
  return page
}

export function officialTheme(module: OfficialModule): Theme {
  const page = officialPage(module, 'main')
  return {version: 1, name: module.label, instances: {main: module.id}, home: page.id, pages: [page]}
}

export function comparisonTheme(): Theme {
  const column = (id: string): Layer => ({
    id, type: 'column', layout: {type: 'column', gap: 10},
    children: [
      {id: id + '-query', type: 'encyclopedia.search', instance: id},
      {id: id + '-list', type: 'encyclopedia.results', instance: id},
    ],
  })
  return {
    version: 1, name: '星空对照', home: 'compare',
    navigation: {
      dock: 'bottom', height: 60,
      items: [
        {id: 'nav-compare', title: '图鉴对照', page: 'compare', icon: 'book'},
        {id: 'nav-mods', title: '模组', route: 'game.mods', icon: 'boxes'},
        {id: 'nav-themes', title: '我的主题', action: 'themes', icon: 'palette'},
      ],
    },
    instances: {left: 'encyclopedia', right: 'encyclopedia'},
    pages: [{
      id: 'compare', title: '图鉴对照', adapt: 'reflow',
      layout: {type: 'grid', columns: 2, minColumnWidth: 480, gap: 16}, style: {padding: 16},
      children: [column('left'), column('right')],
    }],
  }
}
