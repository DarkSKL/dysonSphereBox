// 生成可独立使用的开放手册。仅取仓库内置页面、规范和示例，不读取本机账号、草稿或个人文件。
// 使用：frontend 下执行 npm run guide:themes。每次生成独立目录，防止带入之前拷贝的素材。
import {copyFileSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync} from 'node:fs'
import {dirname, join, resolve} from 'node:path'
import {fileURLToPath} from 'node:url'
import {createServer} from 'vite'
import MarkdownIt from 'markdown-it'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const project = dirname(root)
const cache = join(root, '.cache')
mkdirSync(cache, {recursive: true})
const output = mkdtempSync(join(cache, 'theme-guide-'))
const put = (file, body) => {
  const path = join(output, file)
  mkdirSync(dirname(path), {recursive: true})
  writeFileSync(path, body.trimEnd() + '\n', {flag: 'wx'})
}
const file = name => readFileSync(join(project, 'guide/themes', name), 'utf8')
const guide = file('主题编写手册.md')
const starts = [...guide.matchAll(/```json\s+([\s\S]*?)```/g)].map(hit => JSON.parse(hit[1]))
const md = new MarkdownIt({html: false, linkify: false})
const escape = md.utils.escapeHtml
const vite = await createServer({
  root, configFile: false, logLevel: 'error', appType: 'custom', optimizeDeps: {noDiscovery: true},
  server: {middlewareMode: true, hmr: false, watch: null, fs: {allow: [project]}}},
)
try {
  const {actionLabels, blankTheme, catalog, basic, officialTheme} = await vite.ssrLoadModule('/src/services/theme/catalog.ts')
  const {authoringSchema} = await vite.ssrLoadModule('/src/services/theme/authoring.ts')
  const {starterTheme} = await vite.ssrLoadModule('/src/services/theme/starter.ts')
  const {glyphs} = await vite.ssrLoadModule('/src/services/theme/icons.ts')
  const {itemTypes} = await vite.ssrLoadModule('/src/services/theme/items.ts')
  const info = new Map()
  function starter(dir, doc, name = doc.name) {
    const path = dir + '/' + name + '/theme.json'
    put(path, JSON.stringify({$schema: '../../theme.schema.json', ...doc}, null, 2))
    info.set(name, '[' + name + '](' + path + ')')
  }
  put('主题编写手册.md', guide)
  put('theme.schema.json', authoringSchema())
  starter('示例', blankTheme(), '空白画布')
  starter('示例', starterTheme(), '盒子原版布局')
  for (const doc of starts) starter('示例', doc)
  const scene = '示例/星空'
  const example = '环星观测站.json'
  const frame = JSON.parse(file(scene + '/' + example))
  const staticTheme = {version: 1, name: '静态星空', background: {source: 'assets/封面.jpg', fit: 'cover'}}
  for (const [filename, doc] of [[example, frame], ['静态星空.json', staticTheme]]) {
    put(scene + '/' + filename, JSON.stringify({$schema: '../../theme.schema.json', ...doc}, null, 2))
    info.set(doc.name, '[' + doc.name + '](' + scene + '/' + filename + ')')
  }
  mkdirSync(join(output, scene, 'assets'))
  for (const asset of ['星空.mp4', '封面.jpg']) {
    copyFileSync(join(project, 'guide/themes', scene, 'assets', asset), join(output, scene, 'assets', asset))
  }
  for (const m of catalog) starter('官方模板', officialTheme(m), m.label)
  const link = name => info.get(name) ?? name
  const code = s => '`' + s + '`'
  const inline = obj => Object.entries(obj).map(([k, v]) => v + ' ' + code(k)).join('、')
  const contents = ['# 主题控件目录', '', '## 起始配置', '',
    '将整个目录解压后，打开「我的主题 → 导入文件」，选中下列任意一个 `theme.json`。建议先在本地复制一份再编辑。', '',
    '从 ' + [link('盒子原版布局'), link('透明首页'), link('观测台'), link('模组工作台'), link('星空对照'), link('空白画布')].join('、') + ' 开始，或者在下表选一个官方页面。', '',
    link('环星观测站') + ' 包含动态首页、双图鉴和模组工作台。只换背景可选 ' + link('星空') + ' 或 ' + link('静态星空') + '。三个示例共用 `示例/星空/assets` 中的素材。', '',
    '使用 [格式规范](theme.schema.json) 可以补全模块和控件编号。业务控件出现的条件和访问权限与官方页面一致。', '',
    '| 官方起点 | 模块编号 `route` | 可用控件 |', '| --- | --- | --- |',
    ...catalog.map(m => '| ' + link(m.label) + ' | ' + code(m.id) + ' | ' + m.parts.length + ' |'),
    '', '## 基础图层和快捷入口', '', '**基础图层**　' + inline(basic), '',
    '**内置动作**　' + inline(actionLabels), '', '**图标**　' + Object.keys(glyphs).map(code).join('、'), '',
    '## 业务控件', '',
    '一个 `instance` 只能声明一个模块。独立副本使用不同的编号。下表列出各个 `type` 允许的 `items.parts` 部位。带「网格」字样的列表还可设置 `items.minWidth` 和 `items.gap`。', '']
  for (const m of catalog) {
    contents.push('### ' + m.label, '', '起始文件 ' + link(m.label) + '　模块 ' + code(m.id), '',
      '| 控件 | 配置中的 `type` | 使用条件与条目部位 |', '| --- | --- | --- |')
    for (const p of m.parts) {
      const id = m.id + '.' + p.key
      const list = itemTypes.get(id)
      const keys = list ? (list.grid ? '网格　' : '') +
        Object.entries(list.parts).map(([k, v]) => v.name + ' ' + code(k)).join('、') : ''
      contents.push('| ' + p.name + ' | ' + code(id) + ' | ' + [p.hint, keys].filter(Boolean).join(' ') + ' |')
    }
    contents.push('')
  }
  put('控件目录.md', contents.join('\n'))
  const chapters = []
  const sections = [guide, contents.join('\n')].map(source =>
    md.render(source).replace(/<h([12])>(.*?)<\/h\1>/g, (_, level, label) => {
      const key = 'part-' + (chapters.length + 1)
      chapters.push(`<a class="level-${level}" href="#${key}">${label}</a>`)
      return `<h${level} id="${key}">${label}</h${level}>`
    })).join('\n')
  const count = catalog.reduce((count, m) => count + m.parts.length, 0)
  const stats = escape(`${catalog.length} 份官方模板　/　${count} 个业务控件　/　${itemTypes.size} 种列表模板`)
  put('主题编写手册.html', `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>戴森球盒子 · 主题编写手册</title><style>${file('handbook.css')}</style></head>
<body><nav aria-label="手册目录"><div class="brand"><b>DSBOX</b>　主题格式 v1</div>${chapters.join('\n')}</nav>
<main><header><span>戴森球盒子　 / 　个人主题</span><strong>${stats}</strong></header>${sections}</main>
</body></html>`)
  console.log('已生成 ' + stats)
  console.log(output)
} finally {
  await vite.close()
}
