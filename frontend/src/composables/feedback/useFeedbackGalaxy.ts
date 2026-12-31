import {computed, nextTick, onActivated, onDeactivated, onMounted, onScopeDispose, ref, shallowRef, watch, type Ref} from 'vue'
import {useRoute, useRouter} from 'vue-router'

import {accountSessionKey} from '../../services/system/account'
import {FeedbackError, feedbackDeepLinkRevision} from '../../services/community/feedback'
import {commitFeedback, feedbackUpdateRevision} from '../../services/community/feedback-repository'
import {feedbackPreview, reviewLabels, type Coordinates, type DisplayStar, type GalaxyPosition, type MyStar} from '../../types/feedback'
import {parseFeedbackBizTarget} from '../../utils/system/notification-inbox'
import {HOME_CAMERA, includeStar, projectVisibleStars, usefulZoomLimit} from './galaxy-camera'
import {useFeedbackDetail} from './useFeedbackDetail'
import {useFeedbackEditor} from './useFeedbackEditor'
import {useFeedbackPersonal} from './useFeedbackPersonal'
import {useFeedbackPreview} from './useFeedbackPreview'
import {useGalaxyMap} from './useGalaxyMap'

type Panel = 'detail' | 'publish' | 'mine' | ''

// 判断服务端列表中的正文版本是否已追平或新于本地刚刚提交的版本（版本号为精确十进制字符串）。
function isVersionAtLeast(current: string, expected: string): boolean {
  if (!expected) return true
  if (!current) return false
  if (/^\d+$/.test(current) && /^\d+$/.test(expected)) {
    return current.length > expected.length || (current.length === expected.length && current >= expected)
  }
  return current === expected
}

// =============== 页面编排 ===============
// 说明：统一处理前台生命周期、选择和写入后校准。地图和详情分别维护相机与阅读状态。
export function useFeedbackGalaxy(panelHeading: Readonly<Ref<HTMLElement | undefined>>, restoreFocus?: () => void) {
  const route = useRoute()
  const router = useRouter()
  const active = ref(false)
  const visible = ref(!document.hidden)
  const foreground = computed(() => active.value && visible.value && !!accountSessionKey.value)
  const map = useGalaxyMap(foreground)
  const panel = ref<Panel>('')
  const browse = ref(false)
  const actionMenu = shallowRef<Coordinates | null>(null)
  const confirmWithdraw = ref(false)
  const writing = ref(false)
  const actionError = ref('')
  const status = ref('')
  const recentlySaved = shallowRef<MyStar | null>(null)
  const previewActive = computed(() => foreground.value && !map.error.value)
  const preview = useFeedbackPreview(previewActive, id => {
    if (recentlySaved.value?.starId === id) recentlySaved.value = null
    if (privateStars.value.has(id)) void personal.loadMine(undefined, true)
    map.removeStar(id)
  })
  const detail = useFeedbackDetail(foreground, onUnavailable)
  const personal = useFeedbackPersonal(foreground)
  const editor = useFeedbackEditor((mode, result, body) => {
    status.value = mode === 'publish' ? '已提交审核，可在「我的星星」查看进展。'
      : mode === 'edit' ? '改稿已提交审核。' : mode === 'supplement' ? '追评已提交审核。' : '留言已提交审核。'
    if (result) {
      recentlySaved.value = {
        ...result, preview: feedbackPreview(body.split('\n', 1)[0], 120), progress: detail.detail.value?.progress ?? 'feedback',
        newComment: false, createdAt: new Date().toISOString(),
      }
      if (result.reviewState !== 'approved') map.removeStar(result.starId)
    }
    if (mode === 'publish' && result) {
      locate(result)
      if (result.reviewState === 'approved') map.refreshNow()
      showPanel('mine')
      void personal.loadMine(1)
    } else {
      map.refreshNow()
    }
  }, (reason, starId) => {
    if (reason === 'unavailable') detail.clearUnavailable(starId)
    if (reason === 'editLocked' || reason === 'versionChanged' || reason === 'replyUnavailable') void detail.refresh(false, true)
  })

  const privateStars = computed(() => {
    const owned = new Map((personal.mine.value.page.list ?? []).map((star) => [star.starId, star]))
    const saved = recentlySaved.value
    // 最新本地写入快照优先覆盖 mine 里的旧记录，防止刚编辑送审的星在 mine 刷新前瞬间消失。
    if (saved) owned.set(saved.starId, saved)
    const publicIDs = new Set(map.points.value.map((star) => star.starId))
    return new Map([...owned].filter(([id, star]) => !publicIDs.has(id) && !star.withdrawn &&
      (star.reviewState === 'pending' || star.reviewState === 'manual')))
  })
  const points = computed<DisplayStar[]>(() => [
    ...map.points.value,
    ...[...privateStars.value.values()].map((star) => ({
      starId: star.starId, x: star.x, y: star.y, z: star.z ?? 0, progress: star.progress, brightness: 0,
      privateLabel: reviewLabels[star.reviewState],
    })),
  ])
  const visibleStars = computed(() => projectVisibleStars(points.value, map.camera.value, map.size.value))
  const zoomLimit = computed(() => usefulZoomLimit(points.value, map.size.value))
  const currentCollection = personal.mine
  let previousFocus: HTMLElement | null = null
  let deepLink = ''
  let handledDeepLinkRevision = feedbackDeepLinkRevision()
  let timer: number | undefined

  // 关闭详情时成对移除星与发言，保留无关查询参数。
  function clearDeepLinkQuery(): void {
    if (route.name !== '/community/feedback' || (route.query.star === undefined && route.query.entry === undefined)) return
    const query = {...route.query}
    delete query.star
    delete query.entry
    void router.replace({name: '/community/feedback', query}).catch(() => undefined)
  }

  function showPanel(mode: Panel): void {
    dismissActions()
    if (!panel.value && mode) previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (mode !== 'detail') {
      if (panel.value === 'detail') {
        deepLink = ''
        clearDeepLinkQuery()
      }
      detail.close()
    }
    if (mode !== 'detail' && mode !== 'publish') editor.close()
    panel.value = mode
    actionError.value = ''
    confirmWithdraw.value = false
    if (mode) {
      // 发布表单在挂载时聚焦输入框，其余面板聚焦标题。
      if (mode !== 'publish') void nextTick(() => panelHeading.value?.focus({preventScroll: true}))
    } else {
      const previous = previousFocus
      previousFocus = null
      void nextTick(() => {
        if (panel.value) return
        // 原入口仍挂载就回到原处；入口已被卸载（例如空态卡片在面板打开时消失）则交给页面选择当前存在的落点。
        if (previous?.isConnected) previous.focus({preventScroll: true})
        else restoreFocus?.()
      })
    }
  }

  function closePanel(): void {
    if (writing.value || editor.saving.value) return
    showPanel('')
  }

  function openActions(point: Coordinates): void {
    if (!foreground.value || writing.value || editor.saving.value) return
    preview.clear()
    browse.value = false
    actionMenu.value = point
  }

  function dismissActions(): void {
    actionMenu.value = null
  }

  function openPanel(mode: 'mine' | 'publish'): void {
    dismissActions()
    if (!foreground.value || writing.value || editor.saving.value) return
    if (panel.value === mode) {
      panelHeading.value?.focus({preventScroll: true})
      return
    }
    showPanel(mode)
    if (mode === 'mine') void personal.loadMine()
    else editor.open('publish')
  }

  function changePersonalPage(page?: number): void {
    if (panel.value === 'mine') void personal.loadMine(page)
  }

  function openDetail(id: string, contentId?: string): void {
    if (!foreground.value || writing.value || editor.saving.value) return
    editor.close()
    preview.clear()
    showPanel('detail')
    detail.open(id, contentId)
  }

  function locate(point: GalaxyPosition): void {
    map.stopZoom()
    const next = includeStar(map.camera.value, point, map.size.value)
    if (next !== map.camera.value) map.updateCamera(next, map.size.value)
  }

  function openMine(star: MyStar): void {
    if (!star.withdrawn && star.reviewState === 'approved') locate(star)
    openDetail(star.starId)
  }

  function onUnavailable(starId: string): void {
    if (recentlySaved.value?.starId === starId) recentlySaved.value = null
    if (preview.hovered.value === starId) preview.clear()
    editor.close()
    confirmWithdraw.value = false
    map.removeStar(starId)
    void personal.loadMine(undefined, true)
  }

  function hover(point: DisplayStar | null, anchor?: Coordinates): void {
    preview.select(point, anchor)
  }

  // 点赞等写入成功后以服务响应为准，重读避免较早的详情回执覆盖修改。
  async function changeStar(action: 'like' | 'withdraw'): Promise<void> {
    const star = detail.detail.value
    const scope = accountSessionKey.value
    if (!star || !scope || writing.value || editor.saving.value) return
    writing.value = true
    actionError.value = ''
    try {
      if (action === 'withdraw') {
        await commitFeedback('Withdraw', {starId: star.starId})
        if (scope !== accountSessionKey.value) return
        detail.clearUnavailable(star.starId)
        status.value = '已撤回这颗星。'
      } else {
        await commitFeedback('Like', {
          starId: star.starId, bodyVersion: star.original.bodyVersion, liked: !star.liked,
        })
        if (scope !== accountSessionKey.value) return
        map.refreshNow()
      }
    } catch (failure) {
      if (scope !== accountSessionKey.value) return
      actionError.value = failure instanceof Error ? failure.message : '操作失败，请重试。'
      if (failure instanceof FeedbackError) {
        if (failure.reason === 'unavailable') detail.clearUnavailable(star.starId)
        if (failure.reason === 'versionChanged') void detail.refresh(false, true)
      }
    } finally {
      if (scope === accountSessionKey.value) writing.value = false
    }
  }

  function resetCamera(): void {
    map.stopZoom()
    preview.clear()
    map.updateCamera(HOME_CAMERA, map.size.value)
  }

  function zoom(factor: number): void {
    if (map.zoomBy(factor, zoomLimit.value)) preview.clear()
  }

  function syncPersonal(): void {
    void personal.loadMine(undefined, true)
  }

  function sync(): void {
    if (!foreground.value) return
    map.refreshNow()
    if (panel.value === 'detail' && !writing.value && !editor.saving.value) void detail.refresh(true)
    syncPersonal()
  }

  function handleVisibility(): void {
    visible.value = !document.hidden
  }

  function enter(): void {
    active.value = true
  }

  function leave(): void {
    active.value = false
    deepLink = ''
    // 按完整路由缓存的页面可能长期不卸载。离开时释放编辑器预览，保留可恢复的文字草稿。
    if (!editor.saving.value) {
      editor.close()
      if (panel.value === 'publish') panel.value = ''
    }
  }

  watch([points, map.snapshotVersion, previewActive], ([current, version, enabled]) => {
    if (!enabled) return
    preview.reconcile(current, privateStars.value, version)
    preview.prewarm(visibleStars.value)
  }, {immediate: true})
  watch([map.camera, map.size], (_, __, cleanup) => {
    const timer = window.setTimeout(() => preview.prewarm(visibleStars.value), 100)
    cleanup(() => window.clearTimeout(timer))
  })
  watch(detail.detail, value => { if (value) preview.primeDetail(value) })
  watch(personal.mine, ({page}) => {
    const saved = recentlySaved.value
    if (!saved) return
    const matched = page.list?.find((star) => star.starId === saved.starId)
    if (matched && isVersionAtLeast(matched.bodyVersion, saved.bodyVersion)) recentlySaved.value = null
  })
  watch(foreground, (isForeground) => {
    window.clearInterval(timer)
    if (!isForeground) { dismissActions(); return }
    syncPersonal()
    if (panel.value === 'detail' && !writing.value && !editor.saving.value) void detail.refresh(true)
    timer = window.setInterval(sync, 30_000)
  }, {flush: 'post'})
  // 全局消息中心校验会话后推进代次。详情和我的星星由仓库刷新，版本化星图独立刷新。
  watch(feedbackUpdateRevision, () => {
    if (foreground.value) map.refreshNow()
  })
  const routeTarget = computed(() => {
    const {star, entry} = route.query
    if (route.name !== '/community/feedback' || typeof star !== 'string' || !/^\d+$/.test(star)) return ''
    return typeof entry === 'string' && entry ? star + ':' + entry : star
  })
  watch([foreground, routeTarget, feedbackDeepLinkRevision, writing, editor.saving], ([isForeground, id, revision]) => {
    if (!id) {
      deepLink = ''
      return
    }
    if (!isForeground || writing.value || editor.saving.value) return
    const target = parseFeedbackBizTarget(id)
    if (target && (id !== deepLink || revision !== handledDeepLinkRevision)) {
      deepLink = id
      handledDeepLinkRevision = revision
      openDetail(target.starId, target.entryId)
    }
  }, {flush: 'post'})
  watch(accountSessionKey, () => {
    dismissActions()
    deepLink = ''
    handledDeepLinkRevision = feedbackDeepLinkRevision()
    recentlySaved.value = null
    previousFocus = null
    panel.value = ''
    browse.value = false
    confirmWithdraw.value = false
    writing.value = false
    actionError.value = ''
    status.value = ''
  }, {flush: 'sync'})
  onMounted(() => {
    enter()
    document.addEventListener('visibilitychange', handleVisibility)
    window.addEventListener('focus', sync)
    window.addEventListener('blur', dismissActions)
    window.addEventListener('resize', dismissActions)
    window.addEventListener('online', sync)
  })
  onActivated(enter)
  onDeactivated(leave)
  onScopeDispose(() => {
    leave()
    document.removeEventListener('visibilitychange', handleVisibility)
    window.removeEventListener('focus', sync)
    window.removeEventListener('blur', dismissActions)
    window.removeEventListener('resize', dismissActions)
    window.removeEventListener('online', sync)
    window.clearInterval(timer)
  })

  return {
    foreground, map, preview, personal, editor, detail, panel, browse, points, visibleStars,
    confirmWithdraw, writing, actionError, status, currentCollection, showPanel, closePanel, openPanel,
    actionMenu, openActions, dismissActions,
    changePersonalPage, openDetail, openMine, hover, changeStar, resetCamera, zoom, zoomLimit, locate,
  }
}
