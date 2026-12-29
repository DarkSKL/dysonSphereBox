// 主题业务控件只在虚拟页面副本上拆分。原路由走原组件，不增加 DOM、订阅或额外的模板分支。
// 编译时按发布目录定位节点，运行时只传入 HTMLElement，主题配置无法指定 CSS 选择器或组件路径。
import {readFileSync} from 'node:fs'
import {dirname, resolve, relative} from 'node:path'
import {parse} from 'vue/compiler-sfc'

const entry = 'virtual:dsbox-official'
const virtual = '\0' + entry
const normalize = path => path.replaceAll('\\', '/')
const variant = path => path.replace(/\.vue$/, '.theme-host.vue')

function walk(root, list = [], ancestry = []) {
  for (const node of root.children ?? []) {
    if (node.type !== 1) continue
    list.push({node, ancestry})
    walk(node, list, [...ancestry, node])
  }
  return list
}

// 控件若是浮层触发器，必须保留触发器的直接父子关系。
function findPort(nodes, target) {
  const [selector, index] = target.split(':')
  const hit = nodes.filter(({node}) => {
    const attr = name => node.props.find(p => p.type === 6 && p.name === name)?.value?.content
    if (selector.startsWith('.')) return attr('class')?.split(/\s+/).includes(selector.slice(1))
    if (selector.startsWith('@')) return attr('aria-label') === selector.slice(1)
    return node.tag === selector
  })[Number(index || 1) - 1]
  if (!hit) return
  const {node, ancestry} = hit
  const trigger = ancestry.findIndex(parent => parent.tag === 'template' &&
    parent.props.some(p => p.name === 'slot' && p.arg?.content === 'trigger'))
  if (trigger > 0) return ancestry[trigger - 1]
  if (['n-dropdown', 'n-popselect'].includes(ancestry.at(-1)?.tag)) return ancestry.at(-1)
  return node
}

// 保留 n-input 或原生输入框的默认动态文案。自定义配置只覆盖 placeholder，不替换 v-model 和事件。
function inputHint(node, parts, insert) {
  const inputTags = ['input', 'textarea', 'n-input', 'n-auto-complete', 'n-select']
  const input = inputTags.includes(node.tag) ? node : walk(node).find(n => inputTags.includes(n.node.tag))?.node
  if (!input) return
  const attr = input.props.find(p => p.name === 'placeholder' || p.name === 'bind' && p.arg?.content === 'placeholder')
  const original = attr?.type === 7 ? attr.exp.content : JSON.stringify(attr?.value?.content ?? '')
  const expr = parts.map(p => `__dsParts().get('${p.owner}.${p.key}')?.props?.placeholder`).join(' ?? ')
  const binding = ` :placeholder="${expr} ?? (${original.replaceAll('&', '&amp;').replaceAll('"', '&quot;')})"`
  if (attr) insert(attr.loc.start.offset, binding, attr.loc.end.offset)
  else insert(input.loc.start.offset + input.tag.length + 1, binding)
}

// 只允许模板内部的位移。v-if 链置于 Teleport 外面，避免分隔相邻的 v-else。
function splitParts(file, source, ports, sources, injectPath) {
  const {descriptor, errors} = parse(source, {filename: file})
  if (errors.length) throw errors[0]
  const setup = descriptor.scriptSetup
  if (!setup || !descriptor.template?.ast) throw new Error(`主题模板缺少 script setup 或 template：${file}`)
  const positions = []
  const nodes = walk(descriptor.template.ast)
  const bindings = new Map()
  const insert = (pos, html, end = pos) => positions.push([pos, html, end])
  const unavailable = []
  for (const part of ports) {
    const {key, owner} = part
    if (!part.target) continue
    // 同一控件可能按加载、成功、失败态切换模板分支。每个分支必须落到同一个位置。
    for (const target of [part.target, ...part.alternatives ?? []]) {
      const node = findPort(nodes, target)
      if (!node) {
        unavailable.push(`${owner}.${key} → ${target}`)
        continue
      }
      const group = bindings.get(node) ?? []
      if (group.some(p => p.owner === owner)) throw new Error(`控件重复：${file}:${node.loc.start.line} ${target}`)
      group.push(part)
      bindings.set(node, group)
    }
  }
  const popovers = new Map()
  for (const [node, parts] of bindings) {
    const {start, end} = node.loc
    const repeated = node.props.some(p => p.name === 'for')
    const move = node.props.filter(p => p.type === 7 && (['if', 'else-if', 'else', 'for'].includes(p.name) ||
      (repeated && p.name === 'bind' && p.arg?.content === 'key')))
    const directives = move.map(p => p.loc.source).join(' ')
    const port = '(' + parts.map(p => `__dsPort('${p.owner}.${p.key}')`).join(' || ') + ')'
    // 高级筛选和开服配置默认只在弹出时挂载。拆到画布后，即使原浮层收起，其输入状态也需要存在。
    for (const parent of nodes.find(entry => entry.node === node)?.ancestry ?? []) {
      if (parent.tag !== 'n-popover') continue
      const destinations = popovers.get(parent) ?? []
      destinations.push(port)
      popovers.set(parent, destinations)
    }
    if (parts.some(p => p.kind === 'search' || p.kind === 'input')) inputHint(node, parts, insert)
    insert(start.offset, `<Teleport ${directives} :to="${port} || 'body'" :disabled="!${port}">`)
    for (const prop of move) insert(prop.loc.start.offset, '', prop.loc.end.offset)
    insert(end.offset, '</Teleport>')
  }
  for (const [node, destinations] of popovers) {
    const start = node.loc.start.offset + 1
    const end = node.loc.end.offset - 1
    insert(start, `ThemePortPopover :detached="!!(${destinations.join(' || ')})"`, start + node.tag.length)
    insert(end - node.tag.length, 'ThemePortPopover', end)
  }
  if (popovers.size) {
    const popover = resolve(dirname(injectPath), '../../components/theme/PortPopover.vue')
    insert(setup.loc.start.offset, `\nimport ThemePortPopover from '${normalize(relative(dirname(file), popover))}'\n`)
  }
  if (unavailable.length) throw new Error(`官方控件定位失效，请更新 catalog.json：${unavailable.join('，')} （${file}）`)
  // 桌宠尚未进入本次可定制范围。原始设置页面保持原样，虚拟副本不注册该分区。
  if (ports.some(p => p.owner === 'game.settings')) {
    const pet = nodes.find(n => n.node.tag === 'PetOverlaySection')?.node
    if (pet) insert(pet.loc.start.offset, '', pet.loc.end.offset)
  }
  if (bindings.size) {
    const url = normalize(relative(dirname(file), injectPath))
    insert(setup.loc.start.offset, `\nimport {useThemePort as __dsUsePort, useThemeParts as __dsUseParts} from '${url}'\nconst __dsPort = __dsUsePort(), __dsParts = __dsUseParts()\n`)
  }
  // 逆序插入时相邻兄弟控件共享一个字符边界，先写开标签，最后插入前一控件的闭标签。
  const close = pos => Number(pos[1] === '</Teleport>')
  for (const [from, replacement, end] of positions.sort((a, b) => b[0] - a[0] || close(a) - close(b))) {
    source = source.slice(0, from) + replacement + source.slice(end)
  }
  // 虚拟文件不属于路由表，路由元数据仅由原文件注册。
  return source.replace(/^\s*definePage\(\{[\s\S]*?\}\)\s*;?\s*$/m, '\n').replace(/(['"])(\.[^'"\n]+\.vue)\1/g, (whole, quote, path) => {
    const dep = normalize(resolve(dirname(file), path))
    return sources.has(dep) ? quote + variant(path) + quote : whole
  })
}

export function themePartsPlugin(root) {
  const manifest = resolve(root, '../helper/theme/spec/catalog.json')
  const data = JSON.parse(readFileSync(manifest, 'utf8'))
  const sources = new Map()
  const variants = new Map()
  const page = path => normalize(resolve(root, 'src/pages', path + '.vue'))
  const component = path => normalize(resolve(root, 'src/components', path + '.vue'))
  function register(file) {
    if (!sources.has(file)) {
      sources.set(file, [])
      variants.set(variant(file), file)
    }
    return sources.get(file)
  }
  const index = []
  for (const module of data) {
    const file = page(module.path)
    register(file)
    for (const part of module.parts) {
      const parent = part.from ?? module.from
      register(parent ? component(parent) : file).push({...part, owner: module.id})
    }
    index.push(`'${module.id}': () => import('/src/pages/${module.path}.theme-host.vue')`)
  }
  return {
    name: 'dsbox-theme-parts', enforce: 'pre',
    handleHotUpdate(ctx) {
      if (normalize(ctx.file) !== normalize(manifest)) return
      void ctx.server.restart()
      return []
    },
    resolveId(id, importer) {
      if (id === entry) return virtual
      if (!id.endsWith('.theme-host.vue')) return
      const full = id.startsWith('/src/') ? resolve(root, id.slice(1)) : resolve(importer ? dirname(importer) : root, id)
      if (variants.has(normalize(full))) return normalize(full)
    },
    load(id) {
      if (id === virtual) return `export default {${index.join(',\n')}}`
      const original = variants.get(normalize(id))
      if (!original) return
      this.addWatchFile(original)
      this.addWatchFile(manifest)
      return splitParts(original, readFileSync(original, 'utf8'), sources.get(original), sources,
        resolve(root, 'src/services/theme/port'))
    },
  }
}
