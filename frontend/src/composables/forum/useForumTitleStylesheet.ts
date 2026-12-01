import {watch} from 'vue'
import {accountSessionKey} from '../../pages/services/account'
import {fetchForumTitleStylesheet} from '../../services/forum'

// =============== 社区头衔动态样式表控制器 ===============
// 说明：按当前已验证账号会话向客户端 Go 层拉取服务端受控编译后的头衔自定义 CSS，并以单一 <style> 节点热注入页面。
// 边界：前端绝不直连应用服务器；切号/注销或连接旧版服务端时静默清空样式节点，不阻塞论坛与社区首页正常渲染。

const STYLE_ELEMENT_ID = 'ds-forum-custom-title-styles'

let currentVersion = ''
let currentSessionKey = ''
let loadSequence = 0
let watcherInitialized = false

function applyStylesheetToDocument(css: string): void {
  if (typeof document === 'undefined') return
  const trimmed = css.trim()
  let el = document.getElementById(STYLE_ELEMENT_ID) as HTMLStyleElement | null
  if (!trimmed) {
    if (el) el.remove()
    return
  }
  if (!el) {
    el = document.createElement('style')
    el.id = STYLE_ELEMENT_ID
    el.setAttribute('data-source', 'dsbox-forum-titles')
    document.head.appendChild(el)
  }
  if (el.textContent !== trimmed) {
    el.textContent = trimmed
  }
}

/** 清空已注入的自定义头衔样式，供注销或切换服务器时隔离状态。 */
export function clearForumTitleStylesheet(): void {
  loadSequence += 1
  currentVersion = ''
  currentSessionKey = ''
  applyStylesheetToDocument('')
}

/** 从服务端拉取并热更新头衔自定义 CSS；版本号一致时跳过重复 DOM 写入。 */
export async function syncForumTitleStylesheet(force = false): Promise<void> {
  const sessionKey = accountSessionKey.value
  if (!sessionKey) {
    clearForumTitleStylesheet()
    return
  }
  if (!force && currentSessionKey === sessionKey && currentVersion !== '') {
    return
  }
  const sequence = ++loadSequence
  try {
    const result = await fetchForumTitleStylesheet(force)
    if (sequence !== loadSequence || sessionKey !== accountSessionKey.value) return
    const nextVersion = (result.version || '').trim()
    const nextCSS = result.css || ''
    if (currentSessionKey === sessionKey && nextVersion && nextVersion === currentVersion) {
      return
    }
    currentSessionKey = sessionKey
    currentVersion = nextVersion || 'empty'
    applyStylesheetToDocument(nextCSS)
  } catch {
    // 旧版服务端或瞬时网络异常时静默保留内置预设头衔样式，不弹出干扰报错
    if (sequence === loadSequence && sessionKey !== currentSessionKey) {
      applyStylesheetToDocument('')
    }
  }
}

/** 注册全局会话监听并触发一次头衔自定义样式表同步，可在社区首页与论坛工作区安全重复调用。 */
export function useForumTitleStylesheet() {
  if (!watcherInitialized) {
    watcherInitialized = true
    watch(
      accountSessionKey,
      (nextKey, prevKey) => {
        if (nextKey !== prevKey) {
          clearForumTitleStylesheet()
        }
        if (nextKey) {
          void syncForumTitleStylesheet(false)
        }
      },
      {immediate: true},
    )
  } else if (accountSessionKey.value) {
    void syncForumTitleStylesheet(false)
  }

  return {
    syncForumTitleStylesheet,
    clearForumTitleStylesheet,
  }
}
