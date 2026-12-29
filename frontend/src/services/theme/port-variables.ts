import {watch, type Ref} from 'vue'
import type {ThemeParts, ThemePort} from './port'

// =============== 独立部件的页面变量 ===============
// 说明：Teleport 改变了 CSS 继承路径。把模块在根节点上定义的私有色板、控件尺寸同步给这份副本的各个部件。
// 边界：绝不把一个实例的全局主题、Naive UI 内部变量或用户颜色注入其他实例。只观察根元素与日夜切换。
const palette = /^(?:--(?:about|wall|control|mod|headless|community|galaxy)-)/
const styledModules = new Set(['game.control', 'game.chat', 'game.mods', 'game.headless',
  'community.feedback', 'community.home', 'system.about', 'system.credits'])

export function usePortVariables(root: Ref<HTMLElement | undefined>, props: {module: string; parts: ThemeParts; port: ThemePort}) {
  if (!styledModules.has(props.module)) return
  watch([root, () => props.parts], ([host, parts], _, cleanup) => {
    if (!host) return
    const targets: HTMLElement[] = []
    for (const key of parts.keys()) {
      if (key.endsWith('.results')) continue
      const el = props.port(key)
      if (el) targets.push(el)
    }
    if (!targets.length) return
    const names = new Set<string>()
    function update() {
      if (!host?.firstElementChild) return
      const style = getComputedStyle(host.firstElementChild)
      for (let i = 0; i < style.length; i++) {
        if (palette.test(style[i])) names.add(style[i])
      }
      for (const name of names) {
        const value = style.getPropertyValue(name)
        for (const target of targets) target.style.setProperty(name, value)
      }
    }
    const observer = new MutationObserver(attach)
    function attach() {
      if (!host) return
      observer.disconnect()
      observer.observe(host, {childList: true})
      if (host.firstElementChild) observer.observe(host.firstElementChild, {attributes: true, attributeFilter: ['class', 'style']})
      observer.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme']})
      update()
    }
    attach()
    cleanup(() => {
      observer.disconnect()
      for (const target of targets) for (const name of names) target.style.removeProperty(name)
    })
  }, {flush: 'post'})
}
