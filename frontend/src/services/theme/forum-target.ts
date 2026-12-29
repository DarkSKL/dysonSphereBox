import {inject, onBeforeUnmount, provide, type InjectionKey} from 'vue'
import {useThemePort} from './port'

// =============== 单次帖子定位 ===============
// 主窗口的站内通知与社区首页可复用唯一可见的论坛结果区。没有匹配、存在歧义或正在编辑时仍走官方路由。
// 只登记函数，不缓存帖子、账号或跳转请求。预览、隐藏、后台和失去登录的实例不能接收消息。
interface ForumReceiver {
  locate: (session: string) => HTMLElement | undefined
  open: (postId: number, replyId: number) => Promise<void>
}
const registry: InjectionKey<Set<ForumReceiver>> = Symbol('theme-post-target')
export function providePostTargets() { provide(registry, new Set()) }

export function registerPostTarget(eligible: (session: string) => boolean, open: ForumReceiver['open']) {
  const list = inject(registry, undefined)
  if (!list) return
  const port = useThemePort()
  const receiver: ForumReceiver = {
    open,
    locate(session) {
      if (!eligible(session)) return
      const result = port('community.forum.results')
      if (!result?.isConnected || result.dataset.port !== 'results' || result.closest('.is-pass') ||
        !result.clientWidth || !result.clientHeight || !result.getClientRects().length) return
      if (getComputedStyle(result).visibility !== 'visible') return
      for (let parent: HTMLElement | null = result; parent; parent = parent.parentElement) {
        if (getComputedStyle(parent).opacity === '0') return
        if (parent.classList.contains('theme-stage')) return result
      }
    },
  }
  list.add(receiver)
  onBeforeUnmount(() => list.delete(receiver))
}

export function usePostTarget() {
  const list = inject(registry, undefined)
  return (session: string, postId: number, replyId = 0) => {
    if (!list || !session || !Number.isSafeInteger(postId) || postId <= 0) return false
    let chosen: {receiver: ForumReceiver; el: HTMLElement} | undefined
    for (const receiver of list) {
      const el = receiver.locate(session)
      if (!el) continue
      if (chosen) return false
      chosen = {receiver, el}
    }
    if (!chosen) return false
    chosen.el.scrollIntoView({block: 'nearest', inline: 'nearest'})
    void chosen.receiver.open(postId, replyId)
    return true
  }
}
