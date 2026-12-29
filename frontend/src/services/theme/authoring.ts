import format from '../../../../helper/theme/spec/theme.schema.json'
import {actionLabels, basic, catalog} from './catalog'
import {glyphs} from './icons'
import {titleLabels, titleZoneLabels} from './title-bar'

// =============== 主题文件编写辅助 ===============
// 说明：从实际发布的模板和内置规范生成带中文补全的副本，供盒内手册与离线文档同时使用。
// 边界：不改变后端格式定义，不加载外部资源或读取个人作品。跨引用和动态条件仍由盒子校验。
export function authoringSchema() {
  const doc = structuredClone(format)
  const {node, page, entry, route, action, background, list} = doc.$defs
  const fields = node.properties
  const controls = [
    ...Object.entries(basic),
    ...catalog.flatMap(m => m.parts.map(p => [m.id + '.' + p.key, [m.label + ' · ' + p.name, p.hint].filter(Boolean).join('。')])),
  ]
  const values = (pairs: string[][]) => ({
    type: 'string',
    enum: pairs.map(pair => pair[0]),
    enumDescriptions: pairs.map(pair => pair[1]),
  })
  // 原始规范中 type 和 route 只有同一条命名规则，实际可选项目不同。
  Object.assign(fields, {type: values(controls)})
  Object.assign(route, values(catalog.map(m => [m.id, m.label])))
  Object.assign(action, values(Object.entries(actionLabels)))
  const top = doc.$defs.titleBarItem.properties
  Object.assign(top.type, values(Object.entries(titleLabels)))
  Object.assign(top.align, values(Object.entries(titleZoneLabels)))
  Object.assign(top.display, values([['icon','仅图标'],['text','仅文字'],['both','图标和文字']]))
  Object.assign(top.hidden, {description:'隐藏该项。我的主题（themes）必须可见。'})
  Object.assign(doc.$defs.titleBar.properties.backgroundOpacity, {description:'0 透出整窗背景，1 使用不透明底色。省略底色和不透明度时自动跟随壁纸。'})
  for (const icon of [fields.props.properties.icon, page.properties.icon, entry.properties.icon]) {
    Object.assign(icon, {examples: Object.keys(glyphs), description: '内置图标。可在控件目录查阅完整列表。'})
  }
  Object.assign(doc.properties.instances, {description: '实例编号到模块的映射，如 {"left":"encyclopedia","right":"encyclopedia"}。'})
  Object.assign(doc.properties.home, {description: '默认打开的自建页面 id。省略时使用第一页。'})
  Object.assign(fields.instance, {description: '同一功能的搜索框、筛选和结果区填写相同实例编号。独立副本使用不同编号。'})
  Object.assign(fields.props.properties.placeholder, {description: '替换控件的输入提示，不改变原有操作。'})
  Object.assign(fields.passThrough, {description: '让鼠标穿过装饰，操作下方图层。'})
  Object.assign(fields.locked, {description: '设计器中锁定位置，正式使用时仍然可以交互。'})
  Object.assign(fields.page, {description: '跳到自建页。page、route、action 只选一项。'})
  Object.assign(doc.$defs.frame.properties.unit, {description: '自由定位时可填 %，横向相对父层宽度，纵向相对父层高度。省略则使用像素。'})
  Object.assign(page.properties.adapt, {description: 'reflow 重新排列，scale 保持整个设计画布的长宽比。'})
  Object.assign(background.properties.source, {description: '相对 theme.json 的本地图片、动图或 MP4，例如 assets/星空.mp4。'})
  Object.assign(list.properties.parts, {description: '条目模板。请按控件目录选择该类列表支持的部位。'})
  return JSON.stringify(doc, null, 2)
}
