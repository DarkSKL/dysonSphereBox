import {byModule, byType, catalog, blankPage, descendants, keyOf, routeActions} from './catalog'
import type {Layer, NavItem, OfficialModule, Target, Theme, ThemePage} from './types'
import {defaultTitleBar} from './title-bar'

// =============== 从盒子原有功能开始 ===============
// 每个完整功能只放置一次原内容区，保留内部工具条、搜索与列表的关系。
// 手写文件和设计器共用普通的 v1 节点，没有专属的存档格式或运行分支。
const icons: Record<string, string> = {
  'game.home': 'house', 'game.control': 'sparkle', 'game.chat': 'message', 'game.mods': 'boxes',
  'game.resources': 'folder', 'game.blueprint': 'cpu', encyclopedia: 'book', 'game.headless': 'server',
  'game.industry': 'orbit', 'game.seed': 'stars', 'game.settings': 'tools', 'community.home': 'globe', 'community.forum': 'message', 'community.market': 'package',
  'community.multiplayer': 'users', 'community.feedback': 'stars', 'community.studio': 'edit',
  'community.profile': 'account', 'community.activity': 'activity', 'system.about': 'orbit', 'system.credits': 'heart',
  'system.log': 'log', 'system.settings': 'settings',
}
export const moduleIcon = (id: string) => icons[id] ?? 'dashboard'
export const moduleGroups = [
  {label: '游戏', items: catalog.filter(m => m.id.startsWith('game.') || m.id === 'encyclopedia')},
  {label: '社区', items: catalog.filter(m => m.id.startsWith('community.'))},
  {label: '系统', items: catalog.filter(m => m.id.startsWith('system.'))},
]
export function wholeModule(module: OfficialModule, id: string): Layer {
  return {id: id + '-content', title: module.label, type: module.id + '.results', instance: id, frame: {grow: 1}}
}
export function modulePage(module: OfficialModule, prefix = keyOf('view')): ThemePage {
  const page = blankPage(prefix + '-page', module.label)
  page.icon = moduleIcon(module.id)
  page.layout = {type: 'column', gap: 12}
  page.children = [wholeModule(module, prefix)]
  return page
}

export function starterTheme(): Theme {
  const pages: ThemePage[] = []
  const instances: Record<string, string> = {}
  function start(module: OfficialModule): NavItem {
    const id = module.id.replaceAll('.', '-')
    const page = modulePage(module, id)
    if (id === 'game-home') page.title = '首页'
    if (id === 'game-industry') page.title = '特殊蓝图'
    if (id === 'encyclopedia') page.title = '图鉴'
    instances[id] = module.id
    pages.push(page)
    return {id: id + '-link', title: page.title, icon: page.icon, page: page.id}
  }
  // 对话和活动一般从其他页面进入，仍能通过添加页面单独放置。
  const items = ['game.home', 'game.control', 'game.mods', 'game.resources', 'game.blueprint',
    'game.industry', 'encyclopedia', 'game.seed', 'game.headless', 'game.settings'].map(id => start(byModule.get(id)!))
  items.push({id: 'community', title: '社区', icon: 'globe',
    children: moduleGroups[1].items.filter(m => m.id !== 'community.activity').map(start)})
  items.push({id: 'system', title: '更多', icon: 'menu', children: moduleGroups[2].items.map(start)})
  return {version: 1, name: '我的盒子', home: pages[0].id, pages, instances, titleBar: defaultTitleBar(),
    navigation: {dock: 'left', width: 168, direction: 'vertical', items}}
}

// 设计和预览在内存中展示官方入口，绝不调用真实业务路由。只有显式添加才写入作品。
export function previewModule(target: Target) {
  return byModule.get(target.route || (target.action && routeActions[target.action]) || '')
}
export function previewDocument(theme: Theme, module: OfficialModule) {
  const page = modulePage(module, 'sample')
  return {...theme, pages: [page], home: page.id, navigation: theme.navigation ?? (
    (theme.pages?.length ?? 0) > 1 ? {dock: 'left' as const, width: 164, items: theme.pages!.map(p => ({
      id: p.id, title: p.title, page: p.id, icon: p.icon,
    }))} : undefined)}
}

// 查找这一屏明确拆出的部件。预览需要让原位置留空，避免同一标题或搜索框出现两次。
export function visibleParts(theme: Theme, page?: ThemePage) {
  const result = new Map<string, Set<string>>()
  for (const layer of [...descendants(page?.children),
    ...descendants(theme.navigation?.dock === 'hidden' ? [] : theme.navigation?.children)]) {
    if (!layer.instance || !byType.has(layer.type)) continue
    const parts = result.get(layer.instance) ?? new Set<string>()
    parts.add(layer.type)
    result.set(layer.instance, parts)
  }
  return result
}
