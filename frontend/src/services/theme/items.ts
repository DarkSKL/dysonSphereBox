import {inject, onBeforeUnmount, watchPostEffect, type CSSProperties, type InjectionKey} from 'vue'
import lists from '../../../../helper/theme/spec/lists.json'
import {byType} from './catalog'
import {paint} from './layout'
import type {ItemPart, Layer} from './types'

// =============== 重复条目的可编辑区域 ===============
// 说明：选择器只来自内置目录。同一层的所有条目共用一组规则，分页更新无需扫描或改写业务 DOM。
// 边界：每个实例的规则由独立编号隔离，不插入原始 CSS，不改动条目动作、权限或指向的数据。
interface Definition {
  grid?: string
  parts: Record<string, {name: string; selector: string}>
}
export const itemTypes = new Map<string, Definition>()
for (const group of lists) {
  const parts: Definition['parts'] = {}
  for (const [key, entry] of Object.entries(group.parts)) if (entry) parts[key] = entry
  for (const type of group.types) itemTypes.set(type, {grid: group.grid, parts})
}
interface Editor {id: string; part: string}
export const itemEditorKey: InjectionKey<Editor> = Symbol('item-editor')
export const useItemEditor = () => inject(itemEditorKey, undefined)

function partStyle(part: ItemPart, editing: boolean): CSSProperties {
  const result = paint(part.style)
  if (part.hidden) result.display = 'none'
  if (part.passThrough && !editing) result.pointerEvents = 'none'
  if (part.width != null) {
    result.width = part.width + 'px'
    result.minWidth = result.maxWidth = result.width
  }
  if (part.height != null) {
    result.height = part.height + 'px'
    result.minHeight = result.maxHeight = result.height
  }
  if (part.x || part.y) result.translate = (part.x ?? 0) + 'px ' + (part.y ?? 0) + 'px'
  if (part.rotation) result.rotate = part.rotation + 'deg'
  if (part.opacity != null) result.opacity = part.opacity
  if (part.z != null) {
    result.zIndex = part.z
    // 保持原有绝对定位、浮动和网格关系，建立独立层叠上下文。
    result.isolation = 'isolate'
  }
  return result
}

let counter = 0
export function useControlStyle(get: () => Layer, design: boolean) {
  const id = String(++counter)
  const editor = useItemEditor()
  let element: HTMLStyleElement | undefined
  function discard() {
    element?.remove()
    element = undefined
  }
  watchPostEffect(() => {
    const node = get()
    const definition = itemTypes.get(node.type)
    const kind = byType.get(node.type)?.part.kind
    const items = definition && node.items
    const appearance = kind && node.style
    const editing = design && editor?.id === node.id
    if (!items && !appearance && !editing) { discard(); return }
    if (!element) {
      element = document.createElement('style')
      document.head.appendChild(element)
    }
    const sheet = element.sheet!
    while (sheet.cssRules.length) sheet.deleteRule(sheet.cssRules.length - 1)
    // 左侧选择器、属性名均来自本程序。逐项赋值让浏览器按属性解析，用户文本不能新增规则。
    function write(selector: string, styles: CSSProperties) {
      const index = sheet.insertRule(`[data-control-scope="${id}"] :is(${selector}) {}`, sheet.cssRules.length)
      const rule = sheet.cssRules.item(index) as CSSStyleRule
      for (const [key, value] of Object.entries(styles)) {
        if (value == null) continue
        const name = key.replace(/[A-Z]/g, v => '-' + v.toLowerCase())
        rule.style.setProperty(name, String(value), 'important')
      }
    }
    if (appearance && ['button', 'search', 'input', 'text'].includes(kind!)) {
      const {color, fontFamily, fontSize, fontWeight, textAlign, lineHeight, backgroundColor, gradientTo, angle, radius} = appearance
      const text = paint({color, fontFamily, fontSize, fontWeight, textAlign, lineHeight})
      write('.theme-port > :not(style), .sample-action, .sample-search, .sample-title',
        {...text, ...paint({backgroundColor, gradientTo, angle, radius, backgroundOpacity: appearance.backgroundOpacity})})
      write('.theme-port input, .theme-port .n-button__content, .theme-port .n-input__input-el, .theme-port h1, .theme-port h2', text)
    }
    if (!definition) return
    if (definition.grid && items) {
      const style: CSSProperties = {}
      if (items.gap != null) style.gap = items.gap + 'px'
      if (items.minWidth != null) {
        style.gridTemplateColumns = `repeat(auto-fill, minmax(min(${items.minWidth}px, 100%), 1fr))`
      }
      write(definition.grid + ', .sample-list', style)
    }
    for (const [key, part] of Object.entries(definition.parts)) {
      const values = items?.parts?.[key]
      const sample = `[data-sample-part="${key}"]`
      if (values) write(part.selector + ', ' + sample, partStyle(values, editing))
      if (editing && editor?.part === key) {
        write(sample, {outline: '1px dashed var(--studio-guide, #398aff)', outlineOffset: '1px'})
      }
    }
  })
  onBeforeUnmount(discard)
  return {id, editor}
}
