import {computed, onBeforeUnmount, onMounted, ref, shallowRef, watch} from 'vue'
import {useRoute, useRouter} from 'vue-router'
import {useMessage} from 'naive-ui'
import {accountIsAuthenticated, accountSessionKey, accountSessionReady, accountSessionStatus,
  accountUser, requestOpenAccountModal} from '../../services/system/account'
import {requestBlueprintLibrary, requestModLibrary} from '../../services/dysonSphere/blueprint-navigation'
import {asTheme, failureText, forgetLibrary, readLibrary, type LibraryState} from '../../services/theme/theme-repository'
import {homePage, pagePath, routeActions} from '../../services/theme/catalog'
import type {Target, Theme} from '../../services/theme/types'
import {useSponsorAccess} from '../system/useSponsorAccess'

// =============== 主窗口的应用状态 ===============
// 说明：只读取上次明确应用的快照。设计器保存和预览均不能让当前界面热切换。
// 边界：换号同步清除旧介质地址和实例，重新联网核验与本机已有作品的读取分开。
export function usePersonalThemes(commands: {sponsor: () => void; notifications: () => void; toggleMode: () => void}) {
  const route = useRoute()
  const router = useRouter()
  const message = useMessage()
  const {sponsorVerification} = useSponsorAccess()
  const ready = ref(false)
  const open = ref(false)
  const state = shallowRef<LibraryState>()
  const theme = shallowRef<Theme>()
  const error = ref('')
  const busy = ref(false)
  const session = computed(() => state.value?.session ?? '')
  const custom = computed(() => Boolean(theme.value?.navigation || theme.value?.pages?.length))
  const pageId = computed(() => route.name === '/theme/[id]' ? String(route.params.id) : '')
  const activePage = computed(() => theme.value?.pages?.find(p => p.id === pageId.value))
  let fallback = ''
  let retryTimer = 0
  let timer = 0
  let request = 0
  let lastVerify = 0
  let previousAccount = ''
  let disposed = false
  let startupTimer = 0
  const revision = computed(() => session.value + '/' + state.value?.applied?.id + '/' + state.value?.applied?.revision)

  function clear() {
    request++
    forgetLibrary()
    state.value = undefined
    theme.value = undefined
    fallback = ''
    busy.value = false
    error.value = ''
    if (pageId.value) void router.replace('/dysonSphere')
  }

  function restore(reason: string) {
    if (!theme.value) return
    fallback = revision.value
    theme.value = undefined
    if (pageId.value) void router.replace('/dysonSphere')
    error.value = reason
    message.warning('已回到官方界面。' + reason)
  }

  async function reload(verify = false, apply = false, startup = false) {
    if (disposed || (!startup && (!ready.value || !accountSessionReady.value))) return
    const token = ++request
    busy.value = true
    error.value = ''
    try {
      const next = await readLibrary(verify)
      if (token !== request) return
      if (verify) lastVerify = Date.now()
      const previous = state.value?.applied
      const switched = next.session !== session.value || previous?.id !== next.applied?.id
      state.value = next
      if (apply) fallback = ''
      const update = apply || switched || previous?.content !== next.applied?.content
      if (update && fallback !== revision.value) theme.value = next.applied ? asTheme(next.applied) : undefined
      const home = theme.value && homePage(theme.value)
      if (home && (apply || (switched && ['/', '/dysonSphere', '/dysonSphere/'].includes(route.path)) || (pageId.value && !activePage.value))) {
        await router.replace({name: '/theme/[id]', params: {id: home.id}})
      } else if (pageId.value && !activePage.value) {
        await router.replace('/dysonSphere')
      }
    } catch (problem) {
      if (token !== request) return
      error.value = failureText(problem)
      if (!accountIsAuthenticated.value || /切换|登录已变化|权限已变化|资格已变化/.test(error.value)) clear()
      if (problem instanceof SyntaxError) restore('当前主题无法读取，请重新导入')
    } finally {
      if (token === request) busy.value = false
    }
  }

  // 首屏只读已核验过的本机快照，路由切到主题首页后再挂载界面。联网校验不阻塞启动。
  // 防止宿主或路由异常导致窗口无法使用。超时后仍可在账号就绪时刷新。
  function finishStartup() {
    if (disposed || ready.value) return
    window.clearTimeout(startupTimer)
    ready.value = true
    if (accountSessionReady.value) refreshSoon()
  }
  async function bootstrap() {
    startupTimer = window.setTimeout(finishStartup, 5000)
    try {
      await router.isReady()
      if (!ready.value && !disposed) await reload(false, false, true)
    } finally {
      finishStartup()
    }
  }

  function refreshSoon() {
    if (!ready.value) return
    window.clearTimeout(retryTimer)
    retryTimer = window.setTimeout(() => { void reload(true) }, 90)
  }
  function onFocus() {
    if (busy.value || !accountIsAuthenticated.value) return
    void reload(Date.now() - lastVerify > 90_000)
  }
  function openLibrary() {
    open.value = true
    void reload(!session.value || !state.value?.online || Date.now() - lastVerify > 60_000)
  }
  function navigate(to: Target) {
    if (to.page) {
      if (theme.value?.pages?.some(page => page.id === to.page)) {
        void router.push({name: '/theme/[id]', params: {id: to.page}})
      }
      return
    }
    if (to.action === 'themes') return openLibrary()
    if (to.action === 'account') return requestOpenAccountModal()
    if (to.action === 'sponsor') return commands.sponsor()
    if (to.action === 'notifications') return commands.notifications()
    if (to.action === 'toggleMode') return commands.toggleMode()
    const destination = pagePath(to.route ?? (to.action && routeActions[to.action]) ?? '', to.slug)
    if (!destination) return
    if (to.action === 'blueprints') requestBlueprintLibrary()
    if (to.action === 'mods') requestModLibrary()
    void router.push(destination)
  }

  watch([accountSessionReady, accountSessionKey, accountIsAuthenticated, accountSessionStatus,
    () => accountUser.value?.ID, () => sponsorVerification.value?.membership.level,
    () => sponsorVerification.value?.membership.isActive], () => {
    if (!accountSessionReady.value) return
    const next = accountSessionKey.value
    if (!accountIsAuthenticated.value || (next && previousAccount && next !== previousAccount)) clear()
    if (next || !accountIsAuthenticated.value) previousAccount = next
    refreshSoon()
  }, {immediate: true, flush: 'sync'})
  watch(pageId, id => {
    if (id && state.value && !activePage.value) void router.replace('/dysonSphere')
  })
  onMounted(() => {
    void bootstrap()
    window.addEventListener('online', refreshSoon)
    window.addEventListener('focus', onFocus)
    timer = window.setInterval(() => {
      if (busy.value || document.hidden || !accountIsAuthenticated.value) return
      const verify = Date.now() - lastVerify >= 120_000
      if (open.value || verify) void reload(verify)
    }, 4000)
  })
  onBeforeUnmount(() => {
    disposed = true
    window.clearTimeout(startupTimer)
    request++
    window.removeEventListener('online', refreshSoon)
    window.removeEventListener('focus', onFocus)
    window.clearInterval(timer)
    window.clearTimeout(retryTimer)
  })
  return {ready, open, openLibrary, state, session, busy, theme, revision, custom, activePage, error, navigate, reload, restore}
}
