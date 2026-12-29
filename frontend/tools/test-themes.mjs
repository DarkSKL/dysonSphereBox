// 主题契约回归。仅使用本地组件、手册与临时配置，在 frontend 运行 npm run test:themes。
// 边界：不启动 Wails 主程序、不读取正式账号或素材，也不连接服务器。
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {mkdtempSync, readFileSync, rmdirSync, unlinkSync, writeFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {dirname, join, resolve} from 'node:path'
import {fileURLToPath} from 'node:url'
import {compileTemplate, parse} from 'vue/compiler-sfc'
import {createServer} from 'vite'
import {themePartsPlugin} from './theme-parts.mjs'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const project = dirname(root)
const read = name => readFileSync(join(project, name), 'utf8')
const catalog = JSON.parse(read('helper/theme/spec/catalog.json'))
const lists = JSON.parse(read('helper/theme/spec/lists.json'))
const guide = read('guide/themes/主题编写手册.md')
const handbook = [...guide.matchAll(/```json\s+([\s\S]*?)```/g)].map(m => JSON.parse(m[1]))
const docs = {}
function keep(name, doc) { docs[name] = JSON.parse(JSON.stringify(doc)) }

// =============== 所有业务控件的编译与定位 ===============
const plugin = themePartsPlugin(root)
const paths = new Set()
const types = new Set()
// 投放点只能包住自己的一个原始节点。相邻闭开标签被插反也能编译通过，但后一个按钮会跟错同组控件。
function checkPorts(node, path) {
  for (const child of node.children ?? []) {
    if (child.type !== 1) continue
    if (child.tag === 'Teleport' && child.props.some(p => p.exp?.content.includes('__dsPort('))) {
      const elements = child.children.filter(item => item.type === 1)
      assert.equal(elements.length, 1, path + ':' + child.loc.start.line + ' 投放位置缺少唯一的原始节点')
      assert.notEqual(elements[0].tag, 'Teleport', path + ':' + child.loc.start.line + ' 相邻控件被嵌套')
    }
    checkPorts(child, path)
  }
}
for (const module of catalog) {
  const parts = new Set(module.parts.map(p => p.key))
  assert.equal(parts.size, module.parts.length, module.id + ' 部件编号重复')
  assert.ok(parts.has('results'))
  const template = module.template.flat()
  assert.equal(new Set(template).size, template.length)
  for (const part of template) assert.ok(parts.has(part), module.id + ' 的模板引用了缺失部件 ' + part)
  paths.add('pages/' + module.path)
  for (const part of module.parts) {
    const parent = part.from ?? module.from
    if (parent) paths.add('components/' + parent)
    const type = module.id + '.' + part.key
    assert.ok(!types.has(type), type)
    types.add(type)
    if (part.kind !== 'results') assert.ok(part.target, type + ' 的定位缺失')
  }
}
for (const path of paths) {
  const id = plugin.resolveId('/src/' + path + '.theme-host.vue')
  assert.ok(id, path)
  const src = plugin.load.call({addWatchFile() {}}, id)
  const {descriptor, errors} = parse(src, {filename: id})
  assert.deepEqual(errors, [], path)
  assert.doesNotMatch(src, /definePage\(/, path)
  checkPorts(descriptor.template.ast, path)
  const result = compileTemplate({id: 'test', filename: id, source: descriptor.template.content})
  assert.deepEqual(result.errors, [], path)
}
const repeat = new Set()
for (const list of lists) {
  assert.ok(list.parts.card)
  for (const key of list.types) {
    assert.ok(types.has(key) && !repeat.has(key), key)
    repeat.add(key)
  }
  for (const part of Object.values(list.parts)) {
    assert.ok(part.name.trim())
    assert.match(part.selector, /^[.a-z][a-zA-Z0-9_. ,\-]*$/)
  }
}
console.log(`官方页面 ${catalog.length}，控件 ${types.size}，编译模板 ${paths.size}，列表条目模板 ${repeat.size}`)

// =============== 载入设计器实际使用的模块，验证编辑命令和两种起点 ===============
const vite = await createServer({
  root, configFile: false, logLevel: 'error', appType: 'custom', optimizeDeps: {noDiscovery: true},
  server: {middlewareMode: true, hmr: false, watch: null, fs: {allow: [project]}},
})
try {
  const c = await vite.ssrLoadModule('/src/services/theme/catalog.ts')
  const {authoringSchema} = await vite.ssrLoadModule('/src/services/theme/authoring.ts')
  const guideSchema = JSON.parse(authoringSchema()).$defs
  assert.deepEqual(guideSchema.route.enum, catalog.map(m => m.id))
  assert.deepEqual(guideSchema.node.properties.type.enum, [...Object.keys(c.basic), ...types])
  assert.deepEqual(new Set(guideSchema.action.enum), new Set(JSON.parse(read('helper/theme/spec/theme.schema.json')).$defs.action.enum))
  assert.equal(guideSchema.node.properties.type.enumDescriptions.length, guideSchema.node.properties.type.enum.length)
  const {createDocument} = await vite.ssrLoadModule('/src/studio/document.ts')
  const {createCommands} = await vite.ssrLoadModule('/src/studio/commands.ts')
  const {frameStyle, layoutStyles, navTrack} = await vite.ssrLoadModule('/src/services/theme/layout.ts')
  globalThis.window = {setTimeout, clearTimeout}
  assert.deepEqual(c.comparisonTheme(), handbook.find(doc => doc.name === '星空对照'))
  assert.equal(c.byType.size, types.size)
  assert.equal(c.blankTheme().pages[0].children.length, 0)
  const model = createDocument()
  const commands = createCommands(model, warning => assert.fail(warning))
  // 简易调整与进阶编辑必须只维护一份作品。检查菜单、模块、背景和独立副本在撤销时是否一起恢复。
  const {starterTheme, modulePage, previewDocument, previewModule, visibleParts} = await vite.ssrLoadModule('/src/services/theme/starter.ts')
  const {createQuick, pageLinks} = await vite.ssrLoadModule('/src/studio/quick.ts')
  const {innerLevel, homeScene, readingSurface, windowPainted} = await vite.ssrLoadModule('/src/services/theme/background.ts')
  const {defaultTitleBar, titleKinds, titleIssue, titleOpacity, titleZone} = await vite.ssrLoadModule('/src/services/theme/title-bar.ts')
  const {contentPaint} = await vite.ssrLoadModule('/src/services/theme/layout.ts')
  const {wallpaperTone} = await vite.ssrLoadModule('/src/services/theme/wallpaper-color.ts')
  assert.equal(wallpaperTone(),undefined)
  assert.equal(wallpaperTone('#19191C'),'light')
  assert.equal(wallpaperTone('#FFFFFF'),'dark')
  assert.deepEqual(guideSchema.titleBarItem.properties.type.enum,titleKinds)
  assert.equal(titleIssue({version:1}),'')
  assert.equal(titleIssue(starterTheme()),'')
  assert.ok(titleIssue({titleBar:{items:[{type:'brand',text:'我的主题'}]}}))
  assert.ok(titleIssue({titleBar:{items:[{type:'themes'},{type:'themes'}]}}))
  assert.equal(titleZone({type:'themes'}),'right')
  assert.equal(titleZone({type:'brand'}),'left')
  assert.equal(titleOpacity(undefined,true),0)
  assert.equal(titleOpacity(defaultTitleBar(),false),1)
  assert.equal(titleOpacity({backgroundColor:'#fff'},true),1)
  assert.equal(titleOpacity({backgroundOpacity:.36},true),.36)
  assert.equal(windowPainted({}, {background:{source:'assets/page.mp4'}}),true)
  assert.equal(windowPainted({background:{source:'assets/a.png'}},{style:{backgroundOpacity:0}}),true)
  assert.equal(windowPainted({background:{source:'assets/a.png'},style:{backgroundOpacity:0}}),false)
  assert.deepEqual(contentPaint({backgroundColor:'#111',gradientTo:'#123',padding:8}),{padding:'8px'})
  const beforeTitle = model.json
  model.openTitle('brand')
  assert.equal(model.json,beforeTitle)
  model.transaction(() => { model.ensureTitle().items = [{type:'themes',hidden:true,align:'left',display:'both'}] })
  assert.match(titleIssue(model.doc),/我的主题/)
  model.repairTitle()
  assert.equal(titleIssue(model.doc),'')
  assert.deepEqual(model.doc.titleBar.items,[{type:'themes',align:'left',display:'both'}])
  keep('修复顶部入口',model.doc)
  model.undo()
  assert.ok(titleIssue(model.doc))
  model.undo()
  assert.equal(model.json,beforeTitle)
  model.transaction(() => { model.ensureTitle().items = [] })
  model.repairTitle()
  assert.equal(titleIssue(model.doc),'')
  assert.equal(model.doc.titleBar.items.length,1)
  model.reset(c.blankTheme())
  model.moveTitle('themes','left','brand')
  assert.equal(model.doc.titleBar.items[0].type,'themes')
  assert.equal(model.doc.titleBar.items[0].align,'left')
  model.moveTitle('window','left')
  assert.equal(model.doc.titleBar.windowSide,'left')
  model.moveTitle('brand','center')
  assert.equal(model.doc.titleBar.items.find(i=>i.type==='brand').align,'center')
  assert.equal(titleIssue(model.doc),'')
  keep('跨区域拖动顶部栏',model.doc)
  model.undo()
  model.undo()
  model.undo()
  assert.equal(model.doc.titleBar,undefined)
  const {contrastingColor} = await vite.ssrLoadModule('/src/services/theme/wallpaper-color.ts')
  assert.equal(contrastingColor('#fff'),'#000000')
  assert.equal(contrastingColor('#0A1428'),'#FFFFFF')
  console.log('顶部栏、恢复入口、整窗壁纸与旧作品兼容检查通过')
  const photo = innerLevel({background:{source:'assets/photo.png'}})
  assert.equal(readingSurface({style:{backgroundOpacity:.78}},photo).backgroundColor, 'color-mix(in srgb, var(--theme-base-app) 78%, transparent)')
  assert.deepEqual(readingSurface({style:{backgroundColor:'#121212',backgroundOpacity:1}},photo),{})
  assert.deepEqual(readingSurface({},photo),{})
  const quick = createQuick(model, commands)
  const box = starterTheme()
  assert.ok(quick.simple)
  model.reset(box)
  const clean = model.json
  keep('盒子原版布局', box)
  assert.equal(box.pages.length,19)
  assert.equal(quick.sole.type,'game.home.results')
  assert.equal(c.allLayers(box).length,box.pages.length)
  assert.deepEqual(pageLinks(box.navigation.items).map(l=>l.item.page),box.pages.map(p=>p.id))
  for (const {item} of pageLinks(box.navigation.items)) {
    quick.showPage(item.page)
    assert.equal(model.page.id,item.page)
    assert.equal(quick.modules.length,1)
    assert.ok(visibleParts(box,model.page).get(quick.sole.instance).has(quick.sole.type))
    quick.changeMode(false)
    quick.changeMode(true)
  }
  assert.equal(model.json,clean)
  assert.equal(model.canUndo,false)
  quick.showPage(box.home)
  model.movePage(box.home,1)
  assert.equal(box.navigation.items[1].page, box.home)
  model.undo()
  assert.equal(model.json,clean)
  quick.dock('bottom')
  assert.equal(model.doc.navigation.direction,'horizontal')
  assert.equal(model.doc.navigation.width,undefined)
  quick.dock('right')
  assert.equal(model.doc.navigation.height,undefined)
  model.renamePage('自己的起点')
  assert.equal(quick.links[0].item.title,'自己的起点')
  quick.setPageIcon('star')
  assert.equal(quick.links[0].item.icon,'star')
  quick.togglePage(model.page)
  assert.equal(quick.links[0].item.hidden,true)
  model.undo()
  assert.ok(!quick.links[0].item.hidden)
  const home = quick.home
  assert.deepEqual(homeScene(home),{opacity:1,overWallpaper:false})
  // 只换壁纸不删除原版球体。正式首页、设计器和导入预览使用同一份计算结果。
  for (const source of ['assets/photo.png','assets/sky.jpg','assets/stars.mp4']) {
    const wallpaper = innerLevel({background:{source}})
    assert.deepEqual(homeScene(undefined,wallpaper),{opacity:1,overWallpaper:true})
    assert.deepEqual(homeScene(home,wallpaper),{opacity:1,overWallpaper:true})
    assert.deepEqual(homeScene({...home, background:{source}}),{opacity:1,overWallpaper:true})
    assert.deepEqual(homeScene({type:'game.home.scene'},wallpaper),{opacity:1,overWallpaper:true})
    assert.equal(homeScene({...home,props:{sceneOpacity:0}},wallpaper).opacity,0)
    assert.equal(homeScene({...home,props:{sceneOpacity:.6}},innerLevel({style:{backgroundOpacity:0}},wallpaper)).opacity,.6)
  }
  home.props = {text:'大家好', hideProgress:true, hideBrand:true, textPosition:'bottom-right', titleSize:36}
  model.page.style = {backgroundOpacity:0}
  assert.equal(homeScene(home,innerLevel(model.page)).opacity,0)
  model.page.style = {backgroundOpacity:.45}
  assert.equal(homeScene(home,innerLevel(model.page)).opacity,.45)
  model.page.background = {source:'assets/photo.png'}
  assert.deepEqual(homeScene(home,innerLevel(model.page)),{opacity:1,overWallpaper:true})
  home.props.sceneOpacity = .25
  assert.equal(homeScene(home,innerLevel(model.page)).opacity,.25)
  model.page.style.backgroundOpacity = 0
  assert.equal(homeScene(home,innerLevel(model.page)).opacity,.25)
  delete model.page.style.backgroundOpacity
  assert.equal(homeScene(home,innerLevel(model.page)).opacity,.25)
  keep('自定义首页背景',model.doc)
  const before = model.json
  quick.addModule('game.home')
  assert.equal(quick.home,undefined,'存在两个首页时需要用户明确选择其中一个')
  assert.notEqual(model.primary.instance,home.instance)
  assert.equal(quick.label(home),'游戏首页')
  assert.equal(quick.label(model.primary),'游戏首页 2')
  assert.equal(model.page.children.length,2)
  assert.equal(model.doc.pages.length,19)
  quick.arrange('row')
  assert.equal(model.page.layout.type,'row')
  assert.equal(frameStyle(home,model.page.layout).flexBasis,'0px')
  model.undo()
  model.undo()
  assert.equal(model.json,before)
  assert.equal(previewModule({action:'home'}).id,'game.home')
  assert.equal(previewModule({action:'account'}),undefined)
  for (const m of catalog) {
    const preview = previewDocument(box,m)
    assert.equal(preview.pages[0].children[0].type,m.id+'.results')
    model.reset(c.blankTheme())
    quick.addModule(m.id)
    assert.equal(model.doc.pages.length,1)
    assert.equal(model.primary.type,m.id+'.results')
    assert.equal(model.page.layout.type,'column')
    const p = modulePage(m)
    assert.equal(p.children[0].type,model.primary.type)
    quick.addPage(m.id)
    assert.equal(model.doc.pages.length,2)
    assert.equal(model.page.title,m.label)
    keep('完整模块和整页 '+m.id,model.doc)
    model.undo()
    assert.equal(model.doc.pages.length,1)
  }
  model.reset(c.blankTheme())
  assert.equal(model.doc.navigation,undefined)
  quick.changeMode(false)
  quick.changeMode(true)
  assert.equal(model.doc.navigation,undefined)
  console.log('简易调整、原版布局、首页背景、完整模块与模式切换回归通过')
  keep('空白', c.blankTheme())
  keep('星空对照', c.comparisonTheme())
  const station = JSON.parse(read('guide/themes/示例/星空/环星观测站.json'))
  keep('环星观测站', station)
  assert.ok(['source', 'poster'].every(key => readFileSync(join(project, 'guide/themes/示例/星空', station.pages[0].background[key])).length))
  for (const m of c.catalog) {
    const original = c.officialTheme(m)
    keep(m.id, original)
    model.reset(c.blankTheme())
    model.insertTemplate(m)
    assert.deepEqual(c.allLayers(model.doc).map(n => n.type), c.allLayers(original).map(n => n.type))
    assert.ok(c.allLayers(model.doc).filter(n => c.byType.has(n.type)).every(n => model.doc.instances[n.instance] === m.id))
    keep(m.id + ' 模板', model.doc)
    model.addPage(m)
    assert.equal(Object.keys(model.doc.instances).length, 2)
    assert.equal(model.doc.pages.length, 2)
    keep(m.id + ' 双页', model.doc)
    // 每个单件独立拖入时都是可通过后端校验的配置，模板可选择只预置其中一部分。
    for (const part of m.parts) {
      model.reset(c.blankTheme())
      const type = m.id + '.' + part.key
      commands.add(type)
      assert.equal(model.primary.type, type)
      keep('独立控件 ' + type, model.doc)
    }
  }
  model.reset(c.officialTheme(c.byModule.get('game.mods')))
  const original = model.json
  const query = c.allLayers(model.doc).find(n => n.type === 'game.mods.search')
  model.select(query.id)
  commands.transfer('navigation')
  assert.equal(model.doc.navigation.children[0].instance, query.instance)
  assert.equal(model.doc.navigation.children[0].id, query.id)
  const moved = model.json
  model.undo()
  assert.equal(model.json, original)
  model.redo()
  assert.equal(model.json, moved)
  keep('模组搜索移到导航', model.doc)
  assert.equal(JSON.stringify(c.officialTheme(c.byModule.get('game.mods'))), original)
  model.reset(c.comparisonTheme())
  model.select('left')
  commands.duplicate()
  const [search, results] = model.primary.children
  assert.equal(search.instance, results.instance)
  assert.ok(search.instance !== 'left' && search.instance !== 'right')
  assert.equal(model.doc.instances[search.instance], 'encyclopedia')
  assert.notEqual(c.businessKey(search), c.businessKey(model.page.children[0].children[0]))
  keep('三份独立图鉴', model.doc)
  commands.remove()
  assert.deepEqual(Object.keys(model.doc.instances).sort(), ['left','right'])
  model.reset(c.blankTheme())
  for (const type of ['encyclopedia.search','encyclopedia.results','encyclopedia.search','encyclopedia.results']) commands.add(type)
  const [a,b,d,e] = model.page.children
  assert.equal(a.instance, b.instance)
  assert.equal(d.instance, e.instance)
  assert.notEqual(a.instance, d.instance)
  model.select(a.id)
  model.select(b.id, true)
  commands.group()
  assert.equal(model.primary.children.length, 2)
  commands.toggle('locked')
  assert.equal(model.editable.length, 0)
  commands.toggle('locked')
  commands.ungroup()
  assert.equal(model.page.children.length, 4)
  commands.order('front')
  commands.align('left')
  assert.equal(model.page.children[2].frame.x,model.page.children[3].frame.x)
  commands.toggle('hidden')
  keep('解组与层级', model.doc)
  assert.equal(layoutStyles({type:'grid',columns:3,gap:8,minColumnWidth:240}).display,'grid')
  const end = {type:'button',frame:{width:120,height:36,anchorX:'end',anchorY:'center',x:-24}}
  const nav = {style:{padding:5},items:[{id:'home',page:'home'}],children:[end]}
  assert.deepEqual(navTrack(nav,false,512,64),{marginLeft:'0px',width:'calc(100% - 139px)'})
  assert.deepEqual(navTrack({...nav,children:[{...end,passThrough:true}]},false,512,64),{})
  assert.deepEqual(navTrack({...nav,children:[{...end,hidden:true}]},false,512,64),{})
  const top = {type:'button',frame:{width:110,height:50,y:14}}
  assert.deepEqual(navTrack({...nav,children:[top]},true,128,400),{marginTop:'59px',height:'calc(100% - 59px)'})
  assert.equal(frameStyle(model.page.children[0], {type:'free'}).position, 'absolute')
  // 只有同屏、同一功能面板的控件自动关联，手写配置未声明实例时可在设计器里补齐。
  model.reset(c.blankTheme())
  commands.add('game.mods.search')
  const pageOneSearch = model.primary.instance
  model.addPage()
  commands.add('game.mods.results')
  assert.notEqual(model.primary.instance, pageOneSearch)
  const pageTwoList = model.primary.instance
  model.editArea('navigation')
  commands.add('game.mods.search')
  assert.equal(model.primary.instance, pageTwoList)
  model.editArea('page')
  commands.add('game.resources.saveSearch')
  const saveSearch = model.primary.instance
  commands.add('game.resources.blueprintSearch')
  assert.notEqual(model.primary.instance, saveSearch)
  commands.add('game.resources.saveSync')
  assert.equal(model.primary.instance, saveSearch)
  keep('同屏联动和不同面板', model.doc)
  model.reset(c.blankTheme())
  const single = c.makeLayer('game.mods.search')
  model.page.children.push(single)
  model.select(single.id)
  commands.add('game.mods.results', {companion: model.primary})
  assert.ok(model.primary.instance)
  assert.equal(model.primary.instance, single.instance)
  keep('单个输入框配对结果', model.doc)
  model.undo()
  assert.equal(model.page.children.length, 1)
  assert.equal(model.page.children[0].instance, undefined)
  model.flush()
  console.log('设计器起点、复制、分组、移动、层级与撤销回归通过')
} finally {
  delete globalThis.window
  await vite.close()
}

// =============== 让 Go 端按真实文件导入规则再次核验 ===============
const dir = mkdtempSync(join(tmpdir(), 'dsbox-theme-tests-'))
const fixture = join(dir, 'documents.json')
try {
  writeFileSync(fixture, JSON.stringify(docs), {flag: 'wx'})
  execFileSync('go', ['test','-count=1','./helper/theme/spec'], {
    cwd: project, env: {...process.env, DSBOX_THEME_TEST_DOCUMENTS: fixture}, stdio: 'inherit',
  })
  console.log(`Go 端已验证 ${Object.keys(docs).length} 份设计器文档和 ${handbook.length} 份手册样例`)
} finally {
  unlinkSync(fixture)
  rmdirSync(dir)
}
