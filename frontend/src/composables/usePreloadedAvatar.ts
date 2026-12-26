import {onBeforeUnmount, readonly, ref, watch, type Ref} from 'vue'
import {defaultAvatarUrl} from '../services/system/account'

// =============== 离屏预解码头像状态 ===============
// 说明：在远端头像真正下载并完成位图解码前保持当前已展示头像并暴露 loading 态，
//       首次加载未出图时由调用方展示圆形 loading 环避免先闪出兜底图，切换头像时平滑叠加加载提示。
// 使用：供快捷栏头像（MainLayout）与账号弹窗头像（account-modal）复用，返回 displayedUrl、loading、hasLoadedRemote 与 failed。
// 边界：切换账号身份时先复位远端已加载状态再预加载新头像，防止残留上一账号画面；组件卸载或源地址变化时立即作废在途预加载。

export interface PreloadedAvatarOptions {
  readonly fallbackUrl?: string
  readonly identity?: () => string | number | undefined
}

export function usePreloadedAvatar(
  source: Readonly<Ref<string>>,
  options: PreloadedAvatarOptions = {},
) {
  const fallback = options.fallbackUrl || defaultAvatarUrl
  const displayedUrl = ref(fallback)
  const loading = ref(false)
  const hasLoadedRemote = ref(false)
  const failed = ref(false)

  let loadToken = 0
  let activeLoader: HTMLImageElement | null = null

  const cancelPending = (): void => {
    loadToken += 1
    if (activeLoader) {
      activeLoader.onload = null
      activeLoader.onerror = null
      activeLoader = null
    }
  }

  const preload = (rawSource: string, switchedIdentity = false): void => {
    cancelPending()
    failed.value = false

    const trimmed = rawSource.trim()
    if (!trimmed) {
      loading.value = false
      hasLoadedRemote.value = false
      displayedUrl.value = fallback
      return
    }

    if (displayedUrl.value === trimmed) {
      loading.value = false
      hasLoadedRemote.value = true
      return
    }

    // 切换不同账号时先复位默认头像与已加载标记，避免在网络加载期间短暂停留上一账号头像。
    if (switchedIdentity) {
      displayedUrl.value = fallback
      hasLoadedRemote.value = false
    }

    loading.value = true
    const token = loadToken
    const loader = new Image()
    loader.referrerPolicy = 'no-referrer'
    activeLoader = loader
    let settled = false

    const commitLoaded = (): void => {
      if (settled || token !== loadToken) return
      settled = true
      loader.onload = null
      loader.onerror = null
      activeLoader = null
      loading.value = false
      if (loader.naturalWidth > 0) {
        failed.value = false
        hasLoadedRemote.value = true
        displayedUrl.value = trimmed
      } else {
        failed.value = true
        hasLoadedRemote.value = false
        displayedUrl.value = fallback
      }
    }

    const finishDecode = (): void => {
      if (settled || token !== loadToken) return
      if (typeof loader.decode === 'function') {
        void loader.decode().then(commitLoaded, commitLoaded)
      } else {
        commitLoaded()
      }
    }

    loader.onload = finishDecode
    loader.onerror = () => {
      if (settled || token !== loadToken) return
      settled = true
      loader.onload = null
      loader.onerror = null
      activeLoader = null
      loading.value = false
      failed.value = true
      hasLoadedRemote.value = false
      displayedUrl.value = fallback
    }

    loader.src = trimmed
    // 命中浏览器内存缓存时同步提交，避免出现 1 帧 loading 闪烁。
    if (loader.complete && loader.naturalWidth > 0) {
      commitLoaded()
    }
  }

  watch(
    [source, () => options.identity?.()],
    ([nextSource, nextIdentity], [, prevIdentity]) => {
      const switched = prevIdentity !== undefined && nextIdentity !== undefined && prevIdentity !== nextIdentity
      preload(nextSource, switched)
    },
    {immediate: true},
  )

  const handleRenderError = (): void => {
    if (displayedUrl.value === fallback) return
    loading.value = false
    hasLoadedRemote.value = false
    failed.value = true
    displayedUrl.value = fallback
  }

  const markFailed = (): void => {
    cancelPending()
    loading.value = false
    hasLoadedRemote.value = false
    failed.value = true
    displayedUrl.value = fallback
  }

  const retry = (): void => {
    preload(source.value, false)
  }

  onBeforeUnmount(() => {
    cancelPending()
    loading.value = false
  })

  return {
    displayedUrl: readonly(displayedUrl),
    loading: readonly(loading),
    hasLoadedRemote: readonly(hasLoadedRemote),
    failed: readonly(failed),
    handleRenderError,
    markFailed,
    retry,
  }
}
