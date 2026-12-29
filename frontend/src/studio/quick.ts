import {computed, reactive, ref} from 'vue'
import {byModule, byType, containers, descendants, labelOf, keyOf} from '../services/theme/catalog'
import {absolute, effectiveLayout} from '../services/theme/layout'
import type {Layer, NavItem, Navigation, ThemePage} from '../services/theme/types'
import type {StudioDocument} from './document'
import type {StudioCommands} from './commands'
import {asLayer} from './geometry'

// =============== 简易调整 ===============
// 这是同一文档的另一个视图。打开旧作品、切换模式、查看页面都不写入文档，编辑才生成历史。
export type QuickShelf = 'pages' | 'modules' | 'templates'
export function quickLabel(node: Layer) {
  const part = byType.get(node.type)
  if (part?.part.kind === 'results') return part.module.label
  if (!node.title && node.children?.length) {
    const sources = descendants(node.children).map(n => byType.get(n.type)).filter(p => p?.part.kind === 'results')
    if (sources.length === 1) return sources[0]!.module.label
  }
  if (['text', 'button'].includes(node.type)) return node.props?.text || labelOf(node)
  return labelOf(node)
}
export interface PageLink {item: NavItem; list: NavItem[]; group?: string}
export function pageLinks(items: NavItem[] = [], group?: string): PageLink[] {
  return items.flatMap((item): PageLink[] => item.children?.length ? pageLinks(item.children, item.title) :
    item.page ? [{item, list: items, group}] : [])
}

export function createQuick(model: StudioDocument, commands: StudioCommands) {
  const simple = ref(true)
  const tab = ref<QuickShelf>('pages')
  const links = computed(() => pageLinks(model.doc.navigation?.items))
  const active = computed(() => model.area === 'page' ? model.primary : undefined)
  const content = computed(() => (model.page?.children ?? []).filter(n => !n.hidden))
  const modules = computed(() => content.value.filter(n => byType.get(n.type)?.part.kind === 'results'))
  const sole = computed(() => modules.value.length === 1 ? modules.value[0] : undefined)
  const home = computed(() => {
    const homes = modules.value.filter(n => n.type === 'game.home.results')
    return homes.length === 1 ? homes[0] : undefined
  })
  // 给同一页的多份相同功能加上可区分的序号，不改变原有标题、图层或业务实例。
  const labels = computed(() => {
    const numbers = new Map<string, number>()
    const names = new Map<string, string>()
    for (const node of model.page?.children ?? []) {
      const name = quickLabel(node)
      const index = (numbers.get(name) || 0) + 1
      numbers.set(name, index)
      names.set(node.id, index > 1 ? name + ' ' + index : name)
    }
    return names
  })
  const label = (node: Layer) => labels.value.get(node.id) ?? quickLabel(node)
  const canArrange = computed(() => modules.value.length > 1 && content.value.every(n =>
    !n.locked && (modules.value.includes(n) || n.frame?.position === 'absolute')))
  function coarse(node: Layer) {
    let row = model.lookup.get(node.id)
    while (row && asLayer(row.parent)) row = model.lookup.get(asLayer(row.parent)!.id)
    return row?.node ?? node
  }
  function changeMode(value: boolean) {
    if (simple.value === value) return
    simple.value = value
    if (value) {
      tab.value = 'pages'
      if (model.area === 'navigation') model.inspector = 'navigation'
      else if (model.primary) model.select(coarse(model.primary).id)
    } else model.shelf = model.primary ? 'layers' : 'controls'
  }
  function showPage(id?: string) {
    if (id) model.switchPage(id)
    else model.editArea('page')
    tab.value = 'pages'
  }
  function addPage(id?: string) {
    if (!id) model.addPage()
    else if (byModule.has(id)) model.addPage(byModule.get(id), undefined, true)
    showPage()
  }
  function addModule(id: string) {
    const module = byModule.get(id)
    if (!module) return
    model.transaction(() => {
      if (!model.page) model.addPage()
      model.editArea('page')
      const p = model.page!
      if (!p.children?.length && effectiveLayout(p).type === 'free') p.layout = {type: 'column', gap: 12}
      commands.add(id + '.results', {target: '', separate: true})
      if (model.primary) model.primary.title = module.label
    })
    tab.value = 'pages'
  }
  function arrange(direction: 'row' | 'column') {
    if (!canArrange.value || !model.page) return
    model.transaction(() => {
      model.page!.layout = {type: direction, gap: 12}
      for (const node of modules.value) node.frame = {grow: 1}
      model.select()
    })
  }
  function fill() {
    const node = active.value
    if (!node || model.selected[0]?.locked || !model.page || !modules.value.includes(node)) return
    model.transaction(() => {
      if (model.page?.layout?.type === 'free' || !model.page?.layout) {
        // 其他自由元素保留原坐标。整块功能回归自适应大小。
        for (const other of model.page!.children ?? []) {
          if (other !== node) (other.frame ??= {}).position = 'absolute'
        }
        model.page!.layout = {type: 'column'}
      }
      node.frame = {grow: 1}
      delete node.rotation
    })
  }
  function freelyMovable(node: Layer) {
    const row = model.lookup.get(node.id)
    return row && (absolute(node, effectiveLayout(row.parent)) || !byType.has(node.type) && !containers.has(node.type))
  }
  function dock(where: NonNullable<Navigation['dock']>) {
    model.transaction(() => {
      const nav = model.ensureNav()
      const vertical = where === 'left' || where === 'right'
      const wasVertical = !nav.dock || nav.dock === 'left' || nav.dock === 'right'
      nav.width = vertical ? (wasVertical ? nav.width ?? 168 : 168) : undefined
      nav.height = vertical ? undefined : (!wasVertical && nav.height || 58)
      nav.dock = where
      nav.direction = vertical ? 'vertical' : 'horizontal'
    })
  }
  function togglePage(page: ThemePage) {
    model.transaction(() => {
      const nav = model.ensureNav()
      const link = links.value.find(l => l.item.page === page.id)
      if (link) link.item.hidden = !link.item.hidden
      else (nav.items ??= []).push({id: keyOf('nav'), title: page.title.slice(0, 48), page: page.id, icon: page.icon})
    })
  }
  function setPageIcon(icon?: string) {
    const page = model.page
    if (!page) return
    model.transaction(() => {
      for (const {item} of links.value) if (item.page === page.id && item.icon === page.icon) item.icon = icon
      page.icon = icon
    })
  }
  return reactive({simple, tab, active, content, modules, sole, home, canArrange, links, label,
    coarse, changeMode, showPage, addPage, addModule, arrange, fill, freelyMovable, dock, togglePage, setPageIcon})
}
