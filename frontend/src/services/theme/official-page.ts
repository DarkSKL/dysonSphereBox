import type {Component} from 'vue'
import pages from 'virtual:dsbox-official'
import {defineResilientAsyncComponent} from '../../utils/async-component'

// =============== 官方部件的惰性载入 ===============
// 只缓存组件定义。每个宿主各自挂载，路由、筛选、表单和账号上下文均不进入缓存。
const definitions = new Map<string, Component>()

// 超时仅覆盖加载过程。Vue 的异步组件 timeout 会到期才释放组件引用，快速换主题时会一并留下多组列表与媒体节点。
async function loadPage(module: string) {
  let timer: number | undefined
  try {
    const deadline = new Promise<never>((_, reject) => {
      timer = window.setTimeout(() => reject(new Error('主题控件加载超时')), 30_000)
    })
    return await Promise.race([pages[module](), deadline])
  } finally {
    window.clearTimeout(timer)
  }
}

export function officialPage(module: string): Component {
  const known = definitions.get(module)
  if (known) return known
  const view = defineResilientAsyncComponent<Component>(() => loadPage(module))
  definitions.set(module, view)
  return view
}
