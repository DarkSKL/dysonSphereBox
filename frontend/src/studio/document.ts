import {computed, reactive, ref, shallowRef, watch} from 'vue'
import {allLayers, blankPage, blankTheme, byType, clone, containers,
  descendants, homePage, keyOf, officialPage} from '../services/theme/catalog'
import type {Layer, Navigation, NavItem, OfficialModule, Surface, Theme, ThemePage, TitleBar, TitleBarKind, TitleBarZone, TitleSelection} from '../services/theme/types'
import {defaultTitleBar, restoreThemeButton, titleZone} from '../services/theme/title-bar'
import {modulePage} from '../services/theme/starter'

export type Inspector = 'properties' | 'navigation' | 'theme' | 'titleBar'
export type Shelf = 'controls' | 'layers' | 'pages' | 'templates'
export type Area = 'page' | 'navigation'
export interface Located {
  node: Layer
  parent: Surface
  index: number
  depth: number
  locked: boolean
  hidden: boolean
}

// =============== 文档树 ===============
// 使用稳定 id 定位，不持有跨撤销的旧对象。嵌套层仍能逐个定位，祖先的隐藏与锁定会向下生效。
export function entries(parent: Surface, depth = 0, locked = false, hidden = false): Located[] {
  return (parent.children ?? []).flatMap((node, index): Located[] => {
    const row = {node, parent, index, depth, locked: locked || !!node.locked, hidden: hidden || !!node.hidden}
    return [row, ...entries(node, depth + 1, row.locked, row.hidden)]
  })
}

export function clearUnused(doc: Theme) {
  const active = new Set(allLayers(doc).map(layer => layer.instance))
  for (const key of Object.keys(doc.instances ?? {})) if (!active.has(key)) delete doc.instances![key]
}

// 复制一组图层时保持组内搜索与结果的关系。所有业务副本均分配独立实例。
export function duplicateTree(doc: Theme, nodes: Layer[]): Layer[] {
  const fresh = clone(nodes)
  const ids = new Map<string, string>()
  for (const node of descendants(fresh)) {
    node.id = keyOf('layer')
    if (node.instance) {
      const module = byType.get(node.type)?.module.id
      if (!module) continue
      if (!ids.has(node.instance)) ids.set(node.instance, keyOf('view'))
      node.instance = ids.get(node.instance)
      if (node.instance) (doc.instances ??= {})[node.instance] = module
    }
  }
  return fresh
}

function linksFor(p: ThemePage): NavItem {
  return {id: keyOf('nav'), page: p.id, title: p.title, icon: p.icon}
}
function walkLinks(items: NavItem[], visit: (item: NavItem) => void) {
  for (const entry of items) {
    visit(entry)
    if (entry.children) walkLinks(entry.children, visit)
  }
}

export function createDocument() {
  const doc = ref<Theme>(blankTheme())
  const current = ref('home')
  const area = ref<Area>('page')
  const inspector = ref<Inspector>('properties')
  const titleSelection = ref<TitleSelection>('bar')
  const shelf = ref<Shelf>('controls')
  const selection = ref<string[]>([])
  const page = computed(() => doc.value.pages?.find(p => p.id === current.value) ?? homePage(doc.value))
  const root = computed<Surface>(() => area.value === 'navigation' ? doc.value.navigation ?? {} : page.value ?? {})
  const tree = computed(() => entries(root.value))
  const lookup = computed(() => new Map(tree.value.map(row => [row.node.id, row])))
  const selected = computed(() => selection.value.flatMap(id => {
    const item = lookup.value.get(id)
    return item ? [item] : []
  }))
  const primary = computed(() => selected.value.at(-1)?.node)
  const editable = computed(() => selected.value.filter(item => !item.locked))
  const json = computed(() => JSON.stringify(doc.value))
  const last = shallowRef('')
  const past = shallowRef<string[]>([])
  const future = shallowRef<string[]>([])
  let timer = 0
  let moving = false
  let grouping = false

  // 连续输入合并为一笔，拖动只在手势结束时入栈。历史记录有数量与体积两个上限。
  function flush() {
    window.clearTimeout(timer)
    const next = json.value
    if (!last.value || last.value === next) return
    const records = [...past.value.slice(-79), last.value]
    let size = 0
    for (let i = records.length - 1; i >= 0; i--) {
      size += records[i].length
      if (size > 8_000_000) { records.splice(0, i + 1); break }
    }
    past.value = records
    future.value = []
    last.value = next
  }
  function transaction<T>(fn: () => T): T {
    // 命令内可以复用添加、移动等其他命令。只把最外层操作作为一次撤销。
    if (moving || grouping) return fn()
    flush()
    grouping = true
    try { return fn() } finally { grouping = false; flush() }
  }
  function gesture(start: boolean) { moving = start; flush() }
  function hydrate(text: string) {
    const prior = selection.value
    doc.value = JSON.parse(text) as Theme
    last.value = text
    current.value = page.value?.id ?? ''
    if (area.value === 'navigation' && !doc.value.navigation) area.value = 'page'
    if (prior.length && !prior.some(id => lookup.value.has(id))) {
      const source = doc.value.pages?.find(p => entries(p).some(item => prior.includes(item.node.id)))
      if (source) { current.value = source.id; area.value = 'page' }
      else if (doc.value.navigation && entries(doc.value.navigation).some(item => prior.includes(item.node.id))) area.value = 'navigation'
    }
    selection.value = prior.filter(id => lookup.value.has(id))
  }
  function reset(theme: Theme) {
    window.clearTimeout(timer)
    last.value = JSON.stringify(theme)
    doc.value = theme
    current.value = homePage(theme)?.id ?? ''
    past.value = []
    future.value = []
    selection.value = []
    inspector.value = 'properties'
    titleSelection.value = 'bar'
    area.value = 'page'
    shelf.value = 'controls'
    moving = false
  }
  function undo() {
    if (moving) return
    flush()
    const text = past.value.at(-1)
    if (!text) return
    future.value = [...future.value, last.value]
    past.value = past.value.slice(0, -1)
    hydrate(text)
  }
  function redo() {
    if (moving) return
    flush()
    const text = future.value.at(-1)
    if (!text) return
    past.value = [...past.value, last.value]
    future.value = future.value.slice(0, -1)
    hydrate(text)
  }
  reset(doc.value)
  watch(json, text => {
    if (text === last.value || moving) return
    window.clearTimeout(timer)
    timer = window.setTimeout(flush, 360)
  })

  // =============== 页面、导航与业务实例 ===============
  function select(id?: string, toggle = false) {
    selection.value = !id ? [] : !toggle ? [id] : selection.value.includes(id)
      ? selection.value.filter(value => value !== id) : [...selection.value, id]
    inspector.value = !id && area.value === 'navigation' ? 'navigation' : 'properties'
  }
  function editArea(value: Area) {
    if (value === 'navigation') ensureNav()
    area.value = value
    select()
  }
  // 打开属性或切换选择不会给旧主题写入默认值，首次编辑时才显式创建。
  function openTitle(part: TitleSelection = 'bar') {
    editArea('page')
    titleSelection.value = part
    inspector.value = 'titleBar'
  }
  function ensureTitle(): TitleBar {
    if (!doc.value.titleBar) doc.value.titleBar = defaultTitleBar()
    return doc.value.titleBar
  }
  function repairTitle() {
    transaction(() => restoreThemeButton(ensureTitle()))
    openTitle('themes')
  }
  function moveTitle(kind: TitleBarKind | 'window', zone: TitleBarZone, before?: TitleBarKind) {
    transaction(() => {
      const bar = ensureTitle()
      if (kind === 'window') {
        if (zone !== 'center') bar.windowSide = zone
        return
      }
      const item = bar.items.find(i => i.type === kind)
      if (!item || item.hidden || kind === before) return
      const peers = bar.items.filter(i => !i.hidden && titleZone(i) === zone)
      if (titleZone(item) === zone && peers[peers.indexOf(item)+1]?.type === before) return
      bar.items.splice(bar.items.indexOf(item),1)
      item.align = zone
      const index = bar.items.findIndex(i => i.type === before && titleZone(i) === zone)
      bar.items.splice(index < 0 ? bar.items.length : index,0,item)
    })
    openTitle(kind)
  }
  function switchPage(id: string) {
    if (!doc.value.pages?.some(p => p.id === id)) return
    current.value = id
    editArea('page')
  }
  function ensureNav(): Navigation {
    if (!doc.value.navigation) {
      doc.value.navigation = {dock: 'left', width: 164, direction: 'vertical', items: doc.value.pages?.map(linksFor) ?? []}
    }
    return doc.value.navigation
  }
  function addPage(template?: OfficialModule, source?: ThemePage, whole = false) {
    return transaction(() => {
      const file = doc.value
      const pages = file.pages ??= []
      const key = keyOf('page')
      let p = blankPage(key, '页面 ' + (pages.length + 1))
      if (template) {
        const prefix = keyOf('view')
        p = whole ? modulePage(template, prefix) : officialPage(template, prefix)
        ;(file.instances ??= {})[prefix] = template.id
      } else if (source) {
        p = {...clone(source), id: key, title: source.title.slice(0, 56) + ' 副本', children: duplicateTree(file, source.children ?? [])}
        for (const node of descendants(p.children)) if (node.page === source.id) node.page = key
      }
      if (template || source) {
        const title = p.title
        let i = 2
        while (pages.some(other => other.title === p.title)) p.title = title.slice(0, 54) + ' ' + i++
      }
      pages.push(p)
      if (!file.home) file.home = p.id
      if (file.navigation) (file.navigation.items ??= []).push(linksFor(p))
      switchPage(p.id)
      return p
    })
  }
  function insertTemplate(module: OfficialModule) {
    transaction(() => {
      // 空白页原位生成可编辑图层，已有设计以新增页面保留。
      const p = page.value
      if (!p || p.children?.length || p.background || p.style) { addPage(module); return }
      const id = keyOf('view')
      const next = officialPage(module, id)
      const old = p.title
      Object.assign(p, next, {id: p.id})
      ;(doc.value.instances ??= {})[id] = module.id
      walkLinks(doc.value.navigation?.items ?? [], item => { if (item.page === p.id && item.title === old) item.title = p.title.slice(0,48) })
      editArea('page')
    })
    shelf.value = 'layers'
  }
  // 一次只移动同级页面，保留自定义分组、外部入口以及同页的其他快捷链接。
  function movePage(id: string, delta: number) {
    const pages = doc.value.pages ?? []
    const index = pages.findIndex(p => p.id === id)
    const next = index + delta
    if (index < 0 || !pages[next]) return
    const neighbour = pages[next].id
    transaction(() => {
      const move = (items: NavItem[]) => {
        const from = items.findIndex(item => item.page === id)
        const to = items.findIndex(item => item.page === neighbour)
        if (from !== -1 && to !== -1) items.splice(to, 0, ...items.splice(from, 1))
        for (const item of items) if (item.children) move(item.children)
      }
      move(doc.value.navigation?.items ?? [])
      pages.splice(next, 0, ...pages.splice(index, 1))
    })
  }
  function deletePage(id: string) {
    transaction(() => {
      const file = doc.value
      file.pages = file.pages?.filter(p => p.id !== id) ?? []
      if (file.home === id) file.home = file.pages[0]?.id
      if (!file.pages.length) {
        const p = blankPage(keyOf('page'), '首页')
        file.pages.push(p)
        file.home = p.id
      }
      function removeLinks(items: NavItem[]): NavItem[] {
        return items.filter(item => {
          if (item.page === id) return false
          if (item.children?.length) {
            item.children = removeLinks(item.children)
            return item.children.length > 0
          }
          return true
        })
      }
      if (file.navigation?.items) file.navigation.items = removeLinks(file.navigation.items)
      for (const node of allLayers(file)) if (node.page === id) delete node.page
      if (current.value === id) switchPage(file.home ?? file.pages[0].id)
      clearUnused(file)
    })
  }
  function renamePage(title: string) {
    const p = page.value
    if (!p) return
    walkLinks(doc.value.navigation?.items ?? [], link => { if (link.page === p.id && link.title === p.title.slice(0,48)) link.title = title.slice(0, 48) })
    p.title = title
  }
  // 自动关联只查找同屏的实例，优先使用选中的部件、同一容器，再考虑页面和导航。
  // 例如存档和蓝图各有搜索框，但属于不同的资源面板，默认不能把后放的一份藏进其他标签下。
  function assignInstance(node: Layer, id?: string, parent = root.value) {
    const control = byType.get(node.type)
    if (!control) return
    const file = doc.value
    const module = control.module.id
    const panel = control.part.panel
    let pick = id
    if (id === undefined) {
      const blocked = new Set<string>()
      for (const layer of allLayers(file)) {
        if (!layer.instance || layer.id === node.id) continue
        const other = byType.get(layer.type)?.part.panel
        if (layer.type === node.type || (panel && other && panel !== other)) blocked.add(layer.instance)
      }
      const otherArea = area.value === 'navigation' ? page.value : file.navigation
      const nearby = [primary.value, ...(parent.children ?? []), ...tree.value.map(row => row.node), ...descendants(otherArea?.children)]
      pick = nearby.find(item => item?.instance && !blocked.has(item.instance) && file.instances?.[item.instance] === module)?.instance
    }
    node.instance = pick || keyOf('view')
    ;(file.instances ??= {})[node.instance] = module
  }
  const containerOptions = computed(() => {
    const currentIds = new Set(selected.value.flatMap(row => descendants([row.node]).map(child => child.id)))
    return tree.value.filter(row => containers.has(row.node.type) && !currentIds.has(row.node.id) && !row.locked)
  })
  return reactive({
    doc, current, root, area, inspector, shelf, selection, page, tree, selected, primary, lookup, editable, json,
    canUndo: computed(() => past.value.length > 0 || last.value !== json.value),
    canRedo: computed(() => future.value.length > 0 && last.value === json.value), containerOptions,
    flush, transaction, gesture, undo, redo, reset, select, switchPage, addPage, deletePage, renamePage,
    ensureNav, editArea, titleSelection, openTitle, ensureTitle, repairTitle, moveTitle, insertTemplate, assignInstance, movePage,
  })
}
export type StudioDocument = ReturnType<typeof createDocument>
