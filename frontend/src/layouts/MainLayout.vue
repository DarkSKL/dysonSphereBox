<script setup lang="ts">
import {
  Heart,
  List,
  Minus,
  Moon,
  Palette,
  PanelLeftClose,
  PanelLeftOpen,
  Square,
  Sun,
  X,
} from '@lucide/vue'
import {type MessageReactive, useMessage} from 'naive-ui'
import {computed, defineAsyncComponent, onBeforeUnmount, onMounted, provide, ref, watch} from 'vue'
import {useRoute} from 'vue-router'
import {Quit, WindowMinimise, WindowToggleMaximise} from '../../wailsjs/runtime/runtime'
import AppUpdateDialog from '../components/system/app-update-dialog.vue'
import {useModSourceSwitch} from '../composables/dysonSphere/useModSourceSwitch'
import {useAppUpdateState} from '../composables/system/useAppUpdateState'
import {useSponsorAccess} from '../composables/system/useSponsorAccess'
import {useSponsorModal} from '../composables/system/useSponsorModal'
import {provideIndustrySession} from '../composables/dysonSphere/industry-session'
import {providePetDock} from '../composables/layout/usePetDock'
import {useAppVersion} from '../composables/useAppVersion'
import {useCreatorStudio} from '../composables/community/useCreatorStudio'
import {
  DISPLAY_SCALE_MODE_AUTO,
  installDisplayScaleShortcuts,
  useDisplayScale,
  type DisplayScaleFeedback,
} from '../composables/useDisplayScale'
import {setTutorialOverlayBlocked, usePageTutorial} from '../composables/usePageTutorial'
import {usePreloadedAvatar} from '../composables/usePreloadedAvatar'
import {useThemeMode} from '../composables/useThemeMode'
import {usePersonalThemes} from '../composables/theme/usePersonalThemes'
import {providePostTargets} from '../services/theme/forum-target'
import ThemeWallpaper from '../components/theme/ThemeWallpaper.vue'
import ThemeTitleBar from '../components/theme/ThemeTitleBar.vue'
import {titleHeight} from '../services/theme/title-bar'
import type {TitleCommand} from '../services/theme/types'
import {contentPaint} from '../services/theme/layout'
import {homeScene, innerLevel, windowPainted} from '../services/theme/background'
import {wallpaperText, wallpaperTone, wallpaperToneKey} from '../services/theme/wallpaper-color'
import {homeSceneKey} from '../services/theme/port'
import {modOperations} from '../services/dysonSphere/mod/installed-mod-repository'
import {formatErrorMessage} from '../utils/format'
import RailPet from '../components/layout/rail-pet.vue'
import AccountModal from '../components/system/account/account-modal.vue'
import AnnouncementDetailModal from '../components/system/notifications/announcement-detail-modal.vue'
import AnnouncementModal from '../components/system/notifications/announcement-modal.vue'
import CosmicBackdrop from '../components/layout/cosmic-backdrop.vue'
import OrbitalLoader from '../components/common/orbital-loader.vue'
import NotificationCenter from '../components/system/notifications/notification-center.vue'
import SponsorModal from '../components/system/sponsor/sponsor-modal.vue'
import TutorialLauncher from '../components/tutorial/launcher.vue'
import {findWorkspace, findWorkspaceNavIndex, globalNavigationEntries, workspaceNavigationRegistry} from '../navigation/registry'
import {
  accountAutoLoginInProgress,
  accountIsAuthenticated,
  accountIsSyncing,
  accountLastError,
  accountModalRequestCount,
  accountNeedsPasswordChange,
  accountSessionKey,
  accountSessionReady,
  accountSessionStatus,
  accountUser,
  bootstrapAccountSession,
  nudgeAccountRecovery,
  notifyAccountModalClosed,
  resolveAvatarUrl,
  verifiedAccountSession,
} from '../services/system/account'
import {useAnnouncements} from '../composables/useAnnouncements'
import {CONTROL_CHAT_PATH, CONTROL_HOME_PATH, controlSessionOpen} from '../services/control-navigation'
import {serverAddressReady, serverEffectiveAddress} from '../services/system/server'

const route = useRoute()
providePetDock()
const message = useMessage()
useModSourceSwitch()
const {
  openTabsCount: studioOpenTabsCount,
  hasDirtyTabs: studioHasDirtyTabs,
  hasSubmittingTabs: studioHasSubmittingTabs,
} = useCreatorStudio()
const isGlobalMenuOpen = ref(false)
const isAccountModalOpen = ref(false)
const isAccountAuthenticated = accountIsAuthenticated
const {sponsorModalOpen, toggleSponsorModal} = useSponsorModal()
const {isActiveSponsor} = useSponsorAccess()

// =============== 左侧常驻赞助入口 ===============
// 说明：被动感知当前账号赞助身份（零额外网络请求），点击时与全局菜单互斥并切换全局居中赞助弹窗。
const sponsorEntryTitle = computed(() => {
  if (sponsorModalOpen.value) return '收起赞助弹窗'
  return isActiveSponsor.value ? '赞助支持（感谢赞助）' : '赞助支持'
})

const handleSponsorEntry = (): void => {
  if (!sponsorModalOpen.value) {
    closeGlobalMenu()
  }
  toggleSponsorModal()
}

// =============== 头像自动登录与会话视觉状态 ===============
// 说明：把账号同步阶段归一为左上角头像的清晰视觉态，消除“未验证却显示已登录”的表意割裂，
//       并在自动登录/登录核验完成瞬间播放一次克制的星环锁定反馈。
type AvatarVisualState =
  | 'anonymous'
  | 'verifying'
  | 'reconnecting'
  | 'offline'
  | 'verified'
  | 'passwordRequired'
  | 'expired'
  | 'error'

const avatarVisualState = computed<AvatarVisualState>(() => {
  const status = accountSessionStatus.value
  if (verifiedAccountSession.value) return 'verified'
  if (accountNeedsPasswordChange.value || status === 'passwordRequired') return 'passwordRequired'
  if (status === 'offline') return accountIsSyncing.value ? 'reconnecting' : 'offline'
  if (accountAutoLoginInProgress.value) return 'verifying'
  if (status === 'expired') return 'expired'
  if (status === 'error') return 'error'
  return 'anonymous'
})

const isAvatarOrbitActive = computed(() => (
  avatarVisualState.value === 'verifying' || avatarVisualState.value === 'reconnecting'
))

const avatarBadgeTone = computed<'warning' | 'error' | null>(() => {
  switch (avatarVisualState.value) {
    case 'offline':
    case 'reconnecting':
    case 'passwordRequired':
      return 'warning'
    case 'expired':
    case 'error':
      return 'error'
    default:
      return null
  }
})

// 自动登录或手动登录完成核验时触发一次性星环锁定脉冲（420ms），随后自动复位。
const avatarLockInPulse = ref(false)
let avatarLockInTimer: ReturnType<typeof setTimeout> | null = null
let avatarLockInFrame: number | null = null
const triggerAvatarLockIn = (): void => {
  if (avatarLockInTimer !== null) clearTimeout(avatarLockInTimer)
  if (avatarLockInFrame !== null) cancelAnimationFrame(avatarLockInFrame)
  avatarLockInPulse.value = false
  avatarLockInFrame = requestAnimationFrame(() => {
    avatarLockInFrame = null
    avatarLockInPulse.value = true
    avatarLockInTimer = setTimeout(() => {
      avatarLockInPulse.value = false
      avatarLockInTimer = null
    }, 480)
  })
}

watch(accountSessionKey, (nextKey, prevKey) => {
  if (nextKey && nextKey !== prevKey) {
    triggerAvatarLockIn()
  }
})

const accountDisplayName = computed(() => accountUser.value?.nickName || accountUser.value?.userName || '账号信息')
const accountEntryTitle = computed(() => {
  switch (avatarVisualState.value) {
    case 'verifying':
      return '正在自动登录…'
    case 'reconnecting':
      return '正在重新连接账号…'
    case 'offline':
      return '账号离线待验证（点击重试）'
    case 'passwordRequired':
      return '需要先修改账号密码'
    case 'expired':
      return '登录已过期，点击重新登录'
    case 'error':
      return '账号服务初始化异常，点击重试'
    case 'verified':
      return accountDisplayName.value
    default:
      return '登录或注册账号'
  }
})
// 快捷栏复用账号头像解析规则；先离屏预加载并解码远端头像后再叠加淡入，避免登录加载期空白闪烁。
const accountAvatarSource = computed(() => isAccountAuthenticated.value && accountUser.value?.headerImg
  ? resolveAvatarUrl(accountUser.value.headerImg, serverEffectiveAddress.value, serverAddressReady.value)
  : '')
const {
  displayedUrl: renderedAccountAvatar,
  loading: isAccountAvatarLoading,
  hasLoadedRemote: hasLoadedAccountAvatar,
  handleRenderError: handleAccountAvatarError,
} = usePreloadedAvatar(accountAvatarSource, {
  identity: () => accountUser.value?.ID,
})
const isRailAvatarInitialLoading = computed(() => isAccountAvatarLoading.value && !hasLoadedAccountAvatar.value)
const isRailAvatarSwitching = computed(() => isAccountAvatarLoading.value && hasLoadedAccountAvatar.value)
const globalMenuTrigger = ref<HTMLButtonElement | null>(null)
const globalMenuRoot = ref<HTMLDivElement | null>(null)
const notificationLayer = ref<HTMLDivElement | null>(null)
const isUpdateDialogOpen = ref(false)
const {appVersion, loadAppVersion} = useAppVersion()
const {
  hasAvailableAppUpdate,
  canAutoPromptAppUpdate,
  checkAppUpdate,
  retryAppUpdateCheckIfNeeded,
  consumeAppUpdateAutoPrompt,
} = useAppUpdateState()
provideIndustrySession()
const {isDarkMode, isSavingThemeMode, loadThemeMode, toggleThemeMode} = useThemeMode()
// 个人主题的视口在工作区内，窗口控制、我的主题和账号门禁始终属于主程序。
const ThemeLibrary = defineAsyncComponent(() => import('../components/theme/ThemeLibrary.vue'))
const ThemeStage = defineAsyncComponent(() => import('../components/theme/ThemeStage.vue'))
const notificationCenter = ref<InstanceType<typeof NotificationCenter>>()
providePostTargets()
const personal = usePersonalThemes({
  sponsor: handleSponsorEntry,
  notifications: () => notificationCenter.value?.togglePanel(),
  toggleMode: () => { void toggleThemeMode().catch(e => message.error(formatErrorMessage(e))) },
})
const {open: themesOpen, theme: personalTheme, session: themeSession, custom: customLayout, activePage} = personal
const wallpaper = computed(() => windowPainted(personalTheme.value ?? undefined, activePage.value))
const autoInk = ref<string>()
const wallTone = computed(() => wallpaper.value ? wallpaperTone(autoInk.value) : undefined)
provide(wallpaperToneKey, () => wallTone.value)
provide(homeSceneKey, () => homeScene(undefined, innerLevel(personalTheme.value ?? undefined)))
// 壁纸独立铺在整窗底层，原生页面和自定义页面都只设置内容外观。
const nativePageStyle = computed(() => {
  const theme = personalTheme.value
  if (customLayout.value || !theme) return
  return contentPaint(theme.style)
})
// 安装任务属于设备。即使新主题没有模组列表，也能从固定标题栏回到原有冲突处理流程。
const installerHint = computed(() => {
  const tasks = modOperations.operations.value
  const conflicts = tasks.filter(task => task.progress.state === 'conflict').length
  if (conflicts) return conflicts + ' 项模组冲突'
  const running = tasks.find(task => task.requesting || task.progress.state === 'running')
  return running ? '模组处理中 ' + Math.round(running.progress.percent || 0) + '%' : ''
})
const {syncAutoDisplayScale} = useDisplayScale()
let disposeDisplayScaleShortcuts: (() => void) | null = null
let activeScaleToast: MessageReactive | null = null

// =============== 快捷键界面缩放反馈 ===============
// 说明：通过单一可替换提示条反馈 Ctrl + / - / 0 的即时缩放结果，连按不堆叠多条消息。
const showDisplayScaleShortcutFeedback = (feedback: DisplayScaleFeedback): void => {
  activeScaleToast?.destroy()
  let text = feedback.mode === DISPLAY_SCALE_MODE_AUTO
    ? `界面缩放：自动（${feedback.effectivePercent}%）`
    : `界面缩放：${feedback.effectivePercent}%`
  if (feedback.boundary === 'max') {
    text = `界面缩放已达最大 ${feedback.effectivePercent}%`
  } else if (feedback.boundary === 'min') {
    text = `界面缩放已达最小 ${feedback.effectivePercent}%`
  }
  activeScaleToast = message.info(text, {duration: 1400})
}
const {
  isTutorialRunning,
  tryAutoStartTutorial: tryAutoStartGlobalTutorial,
  destroyTutorial: destroyGlobalTutorial,
} = usePageTutorial('global')
const announcements = useAnnouncements()
const isRetryingAccountBootstrap = ref(false)
let pendingAutoGlobalTutorial = false
const autoGlobalTutorialInFlight = ref(false)

// =============== 当前工作区上下文 ===============
// 说明：根据当前路由解析游戏或社区工作区，第二层菜单读取对应注册数据；全局页面不挂载子菜单。
const currentWorkspace = computed(() => findWorkspace(route))
const currentWorkspaceNavigation = computed(() => currentWorkspace.value?.navigation ?? [])
// 工作区的授权同时管控直达、历史导航和当前页面。会话失效时立即卸载业务视图。
const requiresWorkspaceSession = computed(() => Boolean(currentWorkspace.value?.requiresAuth))
const workspaceAllowed = computed(() => !requiresWorkspaceSession.value || !!accountSessionKey.value)
const isWorkspaceGateError = computed(() => (
  accountSessionStatus.value === 'error' && !isRetryingAccountBootstrap.value
))
const workspaceGateText = computed(() => {
  if (isRetryingAccountBootstrap.value) return '正在重新初始化账号服务…'
  if (avatarVisualState.value === 'verifying' || avatarVisualState.value === 'reconnecting') return '正在自动验证账号…'
  if (accountSessionStatus.value === 'error') {
    return accountLastError.value || '账号服务初始化失败，请重试或打开账号窗口检查连接。'
  }
  if (accountSessionStatus.value === 'passwordRequired') return '请先修改账号密码，再进入社区。'
  if (accountSessionStatus.value === 'offline') return '当前暂无法连接账号服务器，正在后台重试，也可在账号窗口手动重试。'
  if (accountSessionStatus.value === 'expired') return '登录状态已过期，请重新登录后访问社区。'
  return accountSessionReady.value ? '登录并验证账号后，即可访问社区。' : '正在验证账号…'
})
const handleRetryAccountBootstrap = async (): Promise<void> => {
  if (isRetryingAccountBootstrap.value) return
  isRetryingAccountBootstrap.value = true
  try {
    await bootstrapAccountSession()
  } finally {
    isRetryingAccountBootstrap.value = false
  }
}
const scheduleAutoGlobalTutorial = (): void => {
  if (isAccountModalOpen.value || isUpdateDialogOpen.value || sponsorModalOpen.value || themesOpen.value || customLayout.value) {
    pendingAutoGlobalTutorial = true
    return
  }
  pendingAutoGlobalTutorial = false
  autoGlobalTutorialInFlight.value = true
  void tryAutoStartGlobalTutorial().finally(() => {
    autoGlobalTutorialInFlight.value = false
  })
}
watch(
  [
    isAccountModalOpen,
    isUpdateDialogOpen,
    sponsorModalOpen,
    announcements.open,
    announcements.pending,
    announcements.directDetailOpen,
    announcements.historyDetailOpen,
    themesOpen,
    customLayout,
  ],
  ([accountOpen, updateOpen, sponsorOpen, annOpen, annPending, annDirect, annHistory, libraryOpen, layoutChanged]) => {
    setTutorialOverlayBlocked(Boolean(
      accountOpen || updateOpen || sponsorOpen || annOpen || annPending || annDirect || annHistory || libraryOpen || layoutChanged,
    ))
  },
  {immediate: true},
)

watch([isAccountModalOpen, isUpdateDialogOpen, sponsorModalOpen, themesOpen, customLayout], ([accountOpen, updateOpen, sponsorOpen, libraryOpen, layoutChanged]) => {
  if (accountOpen || updateOpen || sponsorOpen || libraryOpen || layoutChanged) {
    if (autoGlobalTutorialInFlight.value) {
      pendingAutoGlobalTutorial = true
    }
    destroyGlobalTutorial()
  } else if (pendingAutoGlobalTutorial) {
    scheduleAutoGlobalTutorial()
  }
})

// =============== 应用更新首次自动弹窗协调 ===============
// 说明：正式版本（排除 0.0.0/dev 开发版）在本次运行周期内首次检测到可用更新时自动弹出更新弹窗；
//       与账号弹窗、赞助弹窗、引导教程、启动及详情公告互斥排队，不叠层打断当前浮层。
// 边界：用户已在全局设置页看到更新、或手动打开过更新弹窗后，本周期内不再自动弹出。
const isOnGlobalSettingsPage = computed(() => route.path === '/system/settings')
const isUpdateAutoPromptBlocked = computed(() => (
  isAccountModalOpen.value
  || themesOpen.value
  || sponsorModalOpen.value
  || isTutorialRunning.value
  || autoGlobalTutorialInFlight.value
  || announcements.open.value
  || announcements.pending.value
  || announcements.directDetailOpen.value
  || announcements.historyDetailOpen.value
))

const openUpdateDialog = (): void => {
  consumeAppUpdateAutoPrompt()
  isUpdateDialogOpen.value = true
}

const syncAutoUpdatePrompt = (): void => {
  if (!canAutoPromptAppUpdate.value) return
  if (isUpdateDialogOpen.value) {
    consumeAppUpdateAutoPrompt()
    return
  }
  if (isUpdateAutoPromptBlocked.value) return
  if (isOnGlobalSettingsPage.value) {
    consumeAppUpdateAutoPrompt()
    return
  }
  consumeAppUpdateAutoPrompt()
  isUpdateDialogOpen.value = true
}

watch(
  [canAutoPromptAppUpdate, isUpdateAutoPromptBlocked, isOnGlobalSettingsPage, isUpdateDialogOpen],
  () => {
    syncAutoUpdatePrompt()
  },
)
watch([workspaceAllowed, accountSessionReady], ([allowed, ready]) => {
  if (!allowed && ready) isAccountModalOpen.value = true
}, {immediate: true})
watch(accountModalRequestCount, (count) => {
  if (count > 0) isAccountModalOpen.value = true
})
const activeNavIndex = computed(() => {
  const workspace = currentWorkspace.value
  return workspace ? findWorkspaceNavIndex(workspace, route.path) : -1
})

// =============== 工作区导航目标 ===============
// 说明：主控入口按会话打开状态返回会话或首页。
const workspaceNavigationTarget = (item: {readonly to: string}): string => {
  if (item.to !== CONTROL_HOME_PATH) return item.to
  return controlSessionOpen.value ? CONTROL_CHAT_PATH : CONTROL_HOME_PATH
}

// =============== 工作区选项收起状态 ===============
// 说明：收起后只保留图标，状态保存在本地存储中，重启应用后沿用上次选择。
const sidebarCollapsedStorageKey = 'dsbox:sidebar-collapsed'
const readSidebarCollapsed = (): boolean => {
  try {
    return localStorage.getItem(sidebarCollapsedStorageKey) === '1'
  } catch {
    return false
  }
}
const isSidebarCollapsed = ref(readSidebarCollapsed())
const sidebarToggleTitle = computed(() => (isSidebarCollapsed.value ? '展开侧边栏' : '收起侧边栏'))

const toggleSidebarCollapsed = (): void => {
  isSidebarCollapsed.value = !isSidebarCollapsed.value
  try {
    localStorage.setItem(sidebarCollapsedStorageKey, isSidebarCollapsed.value ? '1' : '0')
  } catch {
    // 本地存储不可用时仅保留本次会话状态。
  }
}

// =============== 全局菜单交互 ===============
// 说明：全局入口由底部列表按钮向上展开为一列快捷按钮；点击外部、切换路由或按 Escape 时收起，Escape 将焦点还给触发按钮。
const isGlobalRouteActive = computed(() => globalNavigationEntries.some((item) => route.path === item.to))

const toggleGlobalMenu = (): void => {
  isGlobalMenuOpen.value = !isGlobalMenuOpen.value
}

const closeGlobalMenu = (restoreFocus = false): void => {
  isGlobalMenuOpen.value = false
  if (restoreFocus) {
    globalMenuTrigger.value?.focus()
  }
}

const handleGlobalMenuEscape = (event: KeyboardEvent): void => {
  if (!isGlobalMenuOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  closeGlobalMenu(true)
}

const handleDocumentPointerDown = (event: PointerEvent): void => {
  if (isGlobalMenuOpen.value && !globalMenuRoot.value?.contains(event.target as Node)) {
    closeGlobalMenu()
  }
}

watch(() => route.fullPath, () => closeGlobalMenu())

onMounted(() => {
  document.addEventListener('pointerdown', handleDocumentPointerDown)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', handleDocumentPointerDown)
})

// =============== 用户入口 ===============
// 说明：打开账号弹窗；账号状态与提交逻辑由独立组件管理。
const handleUserEntry = (): void => {
  isAccountModalOpen.value = true
}

// =============== 登录限制入口 ===============
// 说明：requiresAuth 入口在未验证时保持可见；点击时复用同一账号弹窗。
const isEntryLocked = (entry: {readonly requiresAuth?: boolean}): boolean => (
  Boolean(entry.requiresAuth) && !accountSessionKey.value
)

const guardLockedEntry = (event: MouseEvent, entry: {readonly requiresAuth?: boolean, readonly label: string}): void => {
  if (!isEntryLocked(entry)) return
  event.preventDefault()
  if (avatarVisualState.value === 'verifying' || avatarVisualState.value === 'reconnecting') {
    message.info(`正在自动登录验证，完成后即可进入${entry.label}`)
    return
  }
  if (avatarVisualState.value === 'offline') {
    message.warning(`当前暂无法连接账号服务器，请稍候或在账号窗口重试后再使用${entry.label}`)
    isAccountModalOpen.value = true
    return
  }
  if (avatarVisualState.value === 'passwordRequired') {
    message.warning(`请先修改账号密码，再使用${entry.label}`)
    isAccountModalOpen.value = true
    return
  }
  if (avatarVisualState.value === 'expired') {
    message.warning(`登录状态已过期，请重新登录后使用${entry.label}`)
    isAccountModalOpen.value = true
    return
  }
  if (avatarVisualState.value === 'error') {
    message.error(`账号服务初始化失败，请重试后再使用${entry.label}`)
    isAccountModalOpen.value = true
    return
  }
  message.warning(`请先登录账号，再使用${entry.label}`)
  isAccountModalOpen.value = true
}

const title = computed(() => activePage.value?.title || route.meta.title || '戴森球盒子')
const themeToggleTitle = computed(() => (isDarkMode.value ? '切换到日间模式' : '切换到夜间模式'))

// 说明：启动超时、网络短暂不可达或离线待验证时，窗口聚焦或网络恢复触发账号自愈，并按退避策略补检此前失败的应用更新检查；
//       聚焦时同步刷新自动界面缩放，兼容用户调整 Windows 显示比例或跨显示器切换。
const handleWindowFocus = (): void => {
  nudgeAccountRecovery('focus-retry')
  void retryAppUpdateCheckIfNeeded('focus').catch(() => undefined)
  void syncAutoDisplayScale().catch(() => undefined)
}
const handleWindowOnline = (): void => {
  nudgeAccountRecovery('focus-retry')
  void retryAppUpdateCheckIfNeeded('online').catch(() => undefined)
}

onMounted(() => {
  void loadAppVersion()
  // 启动时检查一次；设置页复用本次结果，网络失败时在联网/聚焦时按退避补检，也可在设置页手动重试。
  void checkAppUpdate().catch(() => undefined)
  window.addEventListener('focus', handleWindowFocus)
  window.addEventListener('online', handleWindowOnline)
  disposeDisplayScaleShortcuts = installDisplayScaleShortcuts({
    onFeedback: showDisplayScaleShortcutFeedback,
    onError: (error) => {
      message.error(`界面缩放调整失败：${formatErrorMessage(error)}`)
    },
  })
  void loadThemeMode()
  scheduleAutoGlobalTutorial()
  syncAutoUpdatePrompt()
})
onBeforeUnmount(() => {
  if (avatarLockInTimer !== null) {
    clearTimeout(avatarLockInTimer)
    avatarLockInTimer = null
  }
  if (avatarLockInFrame !== null) {
    cancelAnimationFrame(avatarLockInFrame)
    avatarLockInFrame = null
  }
  window.removeEventListener('focus', handleWindowFocus)
  window.removeEventListener('online', handleWindowOnline)
  disposeDisplayScaleShortcuts?.()
  disposeDisplayScaleShortcuts = null
  activeScaleToast?.destroy()
  activeScaleToast = null
})

// =============== 主题切换交互 ===============
// 说明：从主题按钮中心触发圆形扩散切换，主题值由 useThemeMode 负责持久化。
const handleThemeToggle = async (event: MouseEvent): Promise<void> => {
  if (isSavingThemeMode.value) {
    return
  }

  const target = event.currentTarget as HTMLElement | null
  const rect = target?.getBoundingClientRect()
  try {
    await toggleThemeMode(
      rect
        ? {
            x: rect.left + rect.width / 2,
            y: rect.top + rect.height / 2,
          }
        : undefined,
    )
  } catch (error) {
    message.error('主题保存失败：' + (error instanceof Error ? error.message : String(error || '未知错误')))
  }
}

// =============== 窗口控制交互 ===============
// 说明：无边框窗口隐藏系统标题栏后，由右上角按钮代理最小化、最大化和关闭操作。
const minimizeWindow = (): void => {
  WindowMinimise()
}

const toggleMaximizeWindow = (): void => {
  WindowToggleMaximise()
}

const closeWindow = (): void => {
  if (studioHasSubmittingTabs.value) {
    message.warning('正在上传资源文件，请勿关闭盒子')
    return
  }
  Quit()
}

// 顶部栏只提供已注册的操作，沿用原生入口的过渡动画、任务提示及退出确认。
function runTitleCommand(type: TitleCommand, event: MouseEvent) {
  switch (type) {
    case 'themes': return personal.openLibrary()
    case 'toggleMode': return handleThemeToggle(event)
    case 'version': return openUpdateDialog()
    case 'minimize': return minimizeWindow()
    case 'maximize': return toggleMaximizeWindow()
    case 'close': return closeWindow()
    case 'task': return personal.navigate({route:'game.mods'})
    case 'settings': case 'account': case 'sponsor': case 'notifications': return personal.navigate({action:type})
  }
}
</script>

<template>
  <!-- ~ 首屏在本地主题和目标路由确定后一次挂载，避免短暂显示原版导航并启动错误的页面。 -->
  <div v-if="!personal.ready.value" class="app-opening" role="status">
    <OrbitalLoader size="sm" inline label="正在打开盒子…" />
  </div>
  <div v-else class="app-shell" :class="{'is-global-context': !currentWorkspace, 'is-sidebar-collapsed': isSidebarCollapsed,
    'has-custom-layout': customLayout, 'has-custom-wallpaper': wallpaper,
    'opposite-wallpaper': wallTone && (wallTone === 'dark') !== isDarkMode}" :style="wallpaper ? wallpaperText(autoInk) : undefined">
    <!-- ~ 动态宇宙背景 -->
    <!-- * 说明：铺满整窗的简洁深空场景：双层柔光星云、三层视差星点与偶发流星，配色与首页戴森球场景同源 -->
    <!-- * 交互：纯装饰层；快捷栏、侧边栏、标题栏以半透明底色叠在其上 -->
    <!-- * 依赖：CosmicBackdrop 组件与 useCosmicBackdrop 渲染循环 -->
    <!-- * 边界：首页场景为不透明画布，会覆盖内容区内的这一层；窗口隐藏时暂停绘制 -->
    <CosmicBackdrop v-if="!wallpaper && !customLayout" />
    <ThemeWallpaper v-else-if="personalTheme" :theme="personalTheme" :page="activePage" @ink="autoInk = $event"
      :media="{session: themeSession, work: personal.state.value?.applied?.id}" @error="message.warning($event)" />

    <!-- ~ 快捷入口栏 -->
    <!-- * 说明：快捷栏承载用户、游戏切换、全局页面和全局设置入口 -->
    <!-- * 交互：点击游戏标签切换到对应首页；全局页面不占用游戏第二层菜单 -->
    <!-- * 依赖：依赖游戏注册表、全局导航入口、Vue Router 与本地图标组件 -->
    <!-- * 边界：会话信息不可用时头像仍可打开登录弹窗；当前仅支持戴森球计划 -->
    <aside v-show="!customLayout" class="app-quick-rail" aria-label="快捷入口">
      <!-- ~ 账号头像入口与自动登录星环 -->
      <!-- * 说明：圆形头像承载账号入口，外圈星环与角标直观呈现自动登录验证、离线重连、核验锁定与异常提醒 -->
      <!-- * 交互：点击打开账号弹窗；悬停提示随真实会话阶段变化；自动登录完成后播放一次性星环锁定确认 -->
      <!-- * 依赖：依赖 avatarVisualState、isAvatarOrbitActive、avatarLockInPulse 与 accountAvatarSource -->
      <!-- * 边界：仅使用 transform/opacity 驱动动效，无 token 游客态静默不闪烁，低动态模式退化为柔和透明度指示 -->
      <button
        type="button"
        class="app-rail-avatar"
        :class="[`is-${avatarVisualState}`, {'is-lockin': avatarLockInPulse}]"
        :title="accountEntryTitle"
        :aria-label="accountEntryTitle"
        :aria-busy="isAvatarOrbitActive || undefined"
        @click="handleUserEntry"
      >
        <span class="app-rail-avatar-orbit-wrap" :class="{'is-visible': isAvatarOrbitActive}" aria-hidden="true">
          <svg class="app-rail-avatar-orbit" viewBox="0 0 52 52" fill="none">
            <defs>
              <linearGradient id="ds-rail-avatar-orbit-tail" x1="2.82" y1="32.21" x2="26" y2="2" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="currentColor" stop-opacity="0" />
                <stop offset="55%" stop-color="currentColor" stop-opacity="0.48" />
                <stop offset="100%" stop-color="currentColor" stop-opacity="1" />
              </linearGradient>
            </defs>
            <circle class="app-rail-avatar-track" cx="26" cy="26" r="24" />
            <path class="app-rail-avatar-arc" d="M 2.82 32.21 A 24 24 0 0 1 26 2" stroke="url(#ds-rail-avatar-orbit-tail)" />
            <circle class="app-rail-avatar-node" cx="26" cy="2" r="1.9" />
          </svg>
        </span>

        <span class="app-rail-avatar-lockin" aria-hidden="true" />

        <span class="app-rail-avatar-core">
          <Transition name="app-rail-avatar-swap">
            <img
              v-if="!isRailAvatarInitialLoading"
              :key="renderedAccountAvatar"
              :src="renderedAccountAvatar"
              :class="{'is-switching': isRailAvatarSwitching}"
              alt=""
              referrerpolicy="no-referrer"
              @error="handleAccountAvatarError"
            />
          </Transition>
          <span
            v-if="isAccountAvatarLoading"
            class="app-rail-avatar-loader"
            :class="{'is-overlay': isRailAvatarSwitching}"
            aria-hidden="true"
          >
            <svg class="app-rail-avatar-spinner" viewBox="0 0 24 24" fill="none">
              <circle class="app-rail-avatar-spinner-track" cx="12" cy="12" r="9.5" />
              <path class="app-rail-avatar-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
            </svg>
          </span>
        </span>

        <span
          class="app-rail-avatar-badge"
          :class="[avatarBadgeTone ? `is-${avatarBadgeTone}` : '', {'is-visible': Boolean(avatarBadgeTone)}]"
          aria-hidden="true"
        />
      </button>

      <div class="app-rail-divider" />

      <nav class="app-rail-games" role="tablist" aria-label="工作区切换" data-tour="main-brand">
        <RouterLink
          v-for="workspace in workspaceNavigationRegistry"
          :key="workspace.key"
          :to="workspace.to"
          class="app-rail-button app-rail-game"
          role="tab"
          :class="{'is-selected': workspace.key === currentWorkspace?.key, 'is-locked': isEntryLocked(workspace)}"
          :title="isEntryLocked(workspace) ? `${workspace.label}（登录后可用）` : workspace.label"
          :aria-label="workspace.label"
          :aria-selected="workspace.key === currentWorkspace?.key"
          :aria-disabled="isEntryLocked(workspace) || undefined"
          @click.capture="guardLockedEntry($event, workspace)"
        >
          <component :is="workspace.icon" :size="20" aria-hidden="true" />
          <span class="app-rail-game-label">{{ workspace.shortLabel }}</span>
        </RouterLink>
      </nav>

      <div class="app-rail-spacer" />
      <!-- ~ 快捷栏底部操作（宠物、全局菜单、常驻赞助入口与教程重看） -->
      <!-- * 说明：底部列表按钮向上展开星纪、致谢、日志与全局设置，其下为常驻赞助入口，最底端固定应用框架教程重看问号按钮 -->
      <!-- * 交互：点击切换全局菜单；打开赞助弹窗时先收起全局菜单；问号按钮随时重看应用教程 -->
      <!-- * 依赖：依赖 globalNavigationEntries、useSponsorModal、useSponsorAccess 与 TutorialLauncher -->
      <!-- * 边界：菜单展开时宠物让出位置，保留实例及当前表情，避免从菜单间隙透出或误触 -->
      <div class="app-rail-footer">
        <RailPet v-show="!isGlobalMenuOpen" />
        <div ref="globalMenuRoot" class="app-rail-global" @keydown.esc="handleGlobalMenuEscape">
          <button
            ref="globalMenuTrigger"
            type="button"
            class="app-rail-button app-rail-menu-button"
            :class="{'is-selected': isGlobalRouteActive}"
            :title="isGlobalMenuOpen ? '收起全局菜单' : '打开全局菜单'"
            :aria-label="isGlobalMenuOpen ? '收起全局菜单' : '打开全局菜单'"
            aria-controls="app-global-menu"
            :aria-expanded="isGlobalMenuOpen"
            :data-tour="currentWorkspace ? undefined : 'main-nav'"
            @click="toggleGlobalMenu"
          >
            <List :size="19" :stroke-width="1.8" class="app-rail-menu-icon" />
          </button>

          <!-- 动画作用在子按钮上，Transition 无法从根节点推断时长，需显式声明（含最长错峰延迟）。 -->
          <Transition name="app-rail-global-menu" :duration="{enter: 360, leave: 150}">
            <nav
              v-if="isGlobalMenuOpen"
              id="app-global-menu"
              class="app-rail-global-menu"
              aria-label="全局入口"
            >
              <RouterLink
                v-for="(item, index) in globalNavigationEntries"
                :key="item.key"
                :to="item.to"
                class="app-rail-button app-rail-global-link"
                :style="{'--item-order': globalNavigationEntries.length - 1 - index}"
                :aria-label="item.label"
                :aria-current="route.path === item.to ? 'page' : undefined"
                @click="closeGlobalMenu()"
              >
                <component :is="item.icon" :size="19" :stroke="1.8" aria-hidden="true" />
                <span class="app-rail-tip" aria-hidden="true">{{ item.label }}</span>
              </RouterLink>
            </nav>
          </Transition>
        </div>

        <!-- ~ 左侧常驻赞助入口 -->
        <!-- * 说明：常驻于全局菜单与教程问号按钮之间，以克制暖金爱心标识提供全端一键直达赞助弹窗 -->
        <!-- * 交互：点击先收起全局菜单再切换全局居中赞助弹窗，悬停/聚焦展示动态语义气泡 -->
        <!-- * 依赖：sponsorModalOpen、isActiveSponsor、sponsorEntryTitle 与 handleSponsorEntry -->
        <!-- * 边界：被动订阅赞助权益状态，不触发额外网络请求；窄屏同步随 .app-rail-button 缩至 38px -->
        <button
          type="button"
          class="app-rail-button app-rail-sponsor-button"
          :class="{'is-selected': sponsorModalOpen, 'is-active-sponsor': isActiveSponsor}"
          :title="sponsorEntryTitle"
          :aria-label="sponsorEntryTitle"
          :aria-expanded="sponsorModalOpen"
          aria-haspopup="dialog"
          @click="handleSponsorEntry"
        >
          <Heart :size="19" :stroke-width="1.85" class="app-rail-sponsor-icon" aria-hidden="true" />
          <span class="app-rail-tip" aria-hidden="true">{{ sponsorEntryTitle }}</span>
        </button>

        <TutorialLauncher />
      </div>
    </aside>

    <AccountModal :open="isAccountModalOpen" @close="isAccountModalOpen = false; notifyAccountModalClosed()" />
    <SponsorModal />
    <ThemeLibrary v-if="themesOpen" :key="themeSession" :state="personal.state.value" :loading="personal.busy.value" :current-page="activePage?.id"
      :error="personal.error.value" :authenticated="isAccountAuthenticated" @close="themesOpen = false"
      @refresh="personal.reload" @login="themesOpen = false; handleUserEntry()"
      @sponsor="themesOpen = false; handleSponsorEntry()" @navigate="personal.navigate" />
    <AnnouncementModal :open="!isAccountModalOpen && !isTutorialRunning && !isUpdateDialogOpen && !sponsorModalOpen" @close="announcements.close" />
    <AnnouncementDetailModal :open="!isAccountModalOpen && !isTutorialRunning && !isUpdateDialogOpen && !sponsorModalOpen && !announcements.open.value" />
    <AppUpdateDialog v-model:show="isUpdateDialogOpen" />

    <section class="app-workspace" :style="personalTheme ? {'--app-header-height': titleHeight(personalTheme.titleBar) + 'px'} : undefined">
      <!-- ~ 消息中心挂载层 -->
      <!-- * 说明：右侧面板与页面内容叠放，顶部对齐标题栏下沿 -->
      <!-- * 交互：面板范围外的页面仍接收鼠标操作 -->
      <!-- * 依赖：NotificationCenter 将面板挂载到此处 -->
      <!-- * 边界：挂载层裁切滑出动画，窗口标题栏保持可操作 -->
      <div ref="notificationLayer" class="app-notification-layer" />

      <!-- ~ 无边框窗口标题栏 -->
      <!-- * 说明：跨越工作区选项与页面内容，统一承载当前标题、版本、主题和窗口控制 -->
      <!-- * 交互：标题空白区可拖动窗口；右侧按钮调用主题与 Wails 窗口 API -->
      <!-- * 依赖：依赖 route.meta.title、useThemeMode 与 runtime 控制方法 -->
      <!-- * 边界：所有可点击控件均禁止窗口拖动，保留既有教程选择器 -->
      <ThemeTitleBar v-if="personalTheme" mode="live" :bar="personalTheme.titleBar" :wallpaper="wallpaper" :ink="wallpaper ? autoInk : undefined"
        :title="title" :version="appVersion" :task="installerHint" :update="hasAvailableAppUpdate"
        :expanded="themesOpen" :dark="isDarkMode" :busy="isSavingThemeMode" @run="runTitleCommand">
        <template #notifications="{label}">
          <NotificationCenter ref="notificationCenter" :mount-target="notificationLayer" :trigger-label-visible="label"
            :disabled="!verifiedAccountSession || isAccountModalOpen || isTutorialRunning || isUpdateDialogOpen || sponsorModalOpen || announcements.open.value || announcements.pending.value || announcements.directDetailOpen.value" />
        </template>
      </ThemeTitleBar>
      <header v-else class="app-header">
        <div class="app-drag-region">
          <span class="app-header-root">DSBOX</span>
          <span class="app-header-divider" aria-hidden="true">/</span>
          <span class="app-header-title" data-tour="main-header-title">{{ title }}</span>
        </div>
        <div class="app-window-controls">
          <button v-if="installerHint" type="button" class="theme-task-button" title="前往模组页查看任务和待处理冲突"
            @click="personal.navigate({route: 'game.mods'})">{{ installerHint }}</button>
          <button
            type="button"
            v-if="hasAvailableAppUpdate"
            class="app-version-pill is-update-available"
            title="发现新版本，点击查看更新内容"
            aria-label="发现新版本，查看更新内容"
            aria-haspopup="dialog"
            @click="openUpdateDialog"
          >
            <span>{{ appVersion }}</span>
            <span class="app-version-update-label">更新</span>
          </button>
          <span v-else class="app-version-pill">{{ appVersion }}</span>
          <NotificationCenter
            ref="notificationCenter"
            :mount-target="notificationLayer"
            :disabled="!verifiedAccountSession || isAccountModalOpen || isTutorialRunning || isUpdateDialogOpen || sponsorModalOpen || announcements.open.value || announcements.pending.value || announcements.directDetailOpen.value"
          />
          <!-- ~ 独立于用户画布的恢复入口，不注册快捷键 -->
          <button class="theme-toggle-button personal-theme-button" type="button" title="我的主题" aria-label="我的主题"
            aria-haspopup="dialog" :aria-expanded="themesOpen" @click="personal.openLibrary">
            <Palette :size="17" :stroke-width="1.85" />
          </button>
          <!-- ~ 日夜模式切换 -->
          <!-- * 说明：在窗口工具栏中提供主题切换入口 -->
          <!-- * 交互：点击后从按钮中心揭示新主题，并将选择保存到系统配置 -->
          <!-- * 依赖：依赖 useThemeMode 与 View Transitions API -->
          <!-- * 边界：动画不可用或减少动态时直接切换；保存中禁用按钮防止重复写入 -->
          <button
            type="button"
            class="theme-toggle-button"
            :title="themeToggleTitle"
            :aria-label="themeToggleTitle"
            :disabled="isSavingThemeMode"
            data-tour="main-theme-toggle"
            @click="handleThemeToggle"
          >
            <Sun v-if="isDarkMode" :size="16" :stroke-width="1.9" />
            <Moon v-else :size="16" :stroke-width="1.9" />
          </button>
          <!-- ~ 自定义窗口控制 -->
          <!-- * 说明：替代系统标题栏按钮控制无边框桌面窗口 -->
          <!-- * 交互：调用 Wails runtime 最小化、最大化和退出方法 -->
          <!-- * 依赖：依赖 WindowMinimise、WindowToggleMaximise 与 Quit -->
          <!-- * 边界：按钮区域禁止窗口拖拽，避免点击时触发移动窗口 -->
          <div class="window-control-group" data-tour="main-window-controls">
            <button class="window-control-button" type="button" title="最小化" aria-label="最小化" @click="minimizeWindow">
              <Minus :size="15" :stroke-width="1.9" />
            </button>
            <button class="window-control-button" type="button" title="最大化" aria-label="最大化" @click="toggleMaximizeWindow">
              <Square :size="13" :stroke-width="1.9" />
            </button>
            <button class="window-control-button is-close" type="button" title="关闭" aria-label="关闭" @click="closeWindow">
              <X :size="15" :stroke-width="1.9" />
            </button>
          </div>
        </div>
      </header>

      <div class="app-workspace-body">
        <aside v-if="currentWorkspace && !customLayout" class="app-sidebar">
          <!-- ~ 工作区选项 -->
          <!-- * 说明：只渲染当前工作区注册的数据，将游戏与社区的路由选项分开维护 -->
          <!-- * 交互：选择工作区选项后跳转页面，高亮容器移动至当前路由入口 -->
          <!-- * 依赖：依赖 currentWorkspaceNavigation、activeNavIndex、Vue Router 与图标组件 -->
          <!-- * 边界：全局页面隐藏此层；收起或窄窗口下只保留图标和可访问名称 -->
          <nav id="app-workspace-nav" class="app-nav" data-tour="main-nav" :aria-label="`${currentWorkspace.label}选项`">
            <span
              v-if="activeNavIndex >= 0"
              class="app-nav-active-highlight ds-bracket"
              :style="{transform: `translateY(${activeNavIndex * 45}px)`}"
              aria-hidden="true"
            />
            <RouterLink
              v-for="item in currentWorkspaceNavigation"
              :key="item.key"
              :to="workspaceNavigationTarget(item)"
              class="app-nav-link"
              :class="{'is-locked': isEntryLocked(item)}"
              exact-active-class="app-nav-link-active"
              :aria-label="item.label"
              :aria-disabled="isEntryLocked(item) || undefined"
              :title="isEntryLocked(item) ? `${item.label}（登录后可用）` : isSidebarCollapsed ? (item.key === 'studio' && studioOpenTabsCount > 0 ? `${item.label}（${studioOpenTabsCount} 个标签进行中）` : item.label) : undefined"
              @click.capture="guardLockedEntry($event, item)"
            >
              <component :is="item.icon" :size="20" class="app-nav-icon" aria-hidden="true" />
              <span class="app-nav-label">{{ item.label }}</span>
              <span
                v-if="item.key === 'studio' && studioOpenTabsCount > 0 && !isEntryLocked(item)"
                class="app-nav-badge"
                :class="{'is-dirty': studioHasDirtyTabs}"
                :title="studioHasDirtyTabs ? `${studioOpenTabsCount} 个创作标签（含未保存改动）` : `${studioOpenTabsCount} 个创作标签进行中`"
              >
                {{ studioOpenTabsCount }}
              </span>
            </RouterLink>
          </nav>

          <!-- ~ 收起/展开切换 -->
          <!-- * 说明：在侧边栏底部切换图标模式与图标加文本模式 -->
          <!-- * 交互：点击切换宽度，状态由 toggleSidebarCollapsed 持久化 -->
          <!-- * 边界：窄窗口下侧边栏固定为图标模式，隐藏此按钮 -->
          <button
            type="button"
            class="app-sidebar-toggle"
            :title="sidebarToggleTitle"
            :aria-label="sidebarToggleTitle"
            aria-controls="app-workspace-nav"
            :aria-expanded="!isSidebarCollapsed"
            @click="toggleSidebarCollapsed"
          >
            <PanelLeftOpen v-if="isSidebarCollapsed" :size="17" :stroke-width="1.8" class="app-nav-icon" />
            <PanelLeftClose v-else :size="17" :stroke-width="1.8" class="app-nav-icon" />
            <span class="app-nav-label">收起</span>
          </button>
        </aside>

        <section class="app-main-column">
          <main class="app-page-host" :style="nativePageStyle">
            <!-- ~ 工作区登录门禁 -->
            <!-- * 说明：账号验证通过后才挂载社区内容。 -->
            <!-- * 交互：直接访问或失去会话时使用统一账号窗口。 -->
            <!-- * 依赖：导航注册表和已验证的会话键。 -->
            <!-- * 边界：门禁关闭时不会保留受限内容。 -->
            <ThemeStage v-if="workspaceAllowed && customLayout && personalTheme" :key="personal.revision.value"
              :theme="personalTheme" mode="live" :page-id="activePage?.id" :media="{session: themeSession, work: personal.state.value?.applied?.id}"
              @target="personal.navigate" @notice="message.warning($event)" @failed="personal.restore"><slot /></ThemeStage>
            <slot v-else-if="workspaceAllowed" />
            <section v-else class="workspace-auth-gate" aria-labelledby="workspace-auth-title">
              <h1 id="workspace-auth-title">{{ currentWorkspace?.label || '社区' }}</h1>
              <p v-if="isRetryingAccountBootstrap || (!accountSessionReady && !isWorkspaceGateError)">
                <OrbitalLoader size="sm" inline :label="workspaceGateText" />
              </p>
              <p v-else :role="isWorkspaceGateError ? 'alert' : 'status'" :class="{'is-error': isWorkspaceGateError}">
                {{ workspaceGateText }}
              </p>
              <div class="workspace-auth-actions">
                <n-button
                  v-if="accountSessionStatus === 'error'"
                  size="small"
                  type="primary"
                  :loading="isRetryingAccountBootstrap"
                  @click="handleRetryAccountBootstrap"
                >
                  重试
                </n-button>
                <n-button size="small" @click="handleUserEntry">打开账号窗口</n-button>
              </div>
            </section>
          </main>
        </section>
      </div>
    </section>
  </div>
</template>

<style scoped lang="scss">
.app-opening {
  --wails-draggable: drag;
  display: grid;
  place-items: center;
  height: 100vh;
  background: var(--ds-bg-shell);
  color: var(--ds-text-secondary);

  > * { animation: opening-appear .15s .25s backwards; }
}

@keyframes opening-appear {
  from { opacity: 0; }
}

.app-shell {
  --app-rail-width: 88px;
  --app-sidebar-width: 232px;
  position: relative;
  display: flex;
  min-width: 0;
  width: 100%;
  height: 100vh;
  overflow: hidden;
  background: var(--ds-bg-shell);
  color: var(--ds-text-primary);
}

.app-shell.is-global-context {
  --app-sidebar-width: 0px;
}

.app-shell.has-custom-layout .app-workspace { left: 0; }
.app-shell.has-custom-layout { --app-sidebar-width: 0px; }
.app-shell.has-custom-layout, .app-shell.has-custom-wallpaper { isolation: isolate; background: var(--ds-bg-app); }
// 壁纸明暗与界面模式相反时，避免当前导航项和球体一起融入壁纸。
.app-shell.opposite-wallpaper :is(.app-quick-rail, .app-sidebar) { --ds-brand: var(--wallpaper-ink); }
.app-shell.has-custom-wallpaper .app-quick-rail, .app-shell.has-custom-wallpaper .app-sidebar {
  --ds-nav-text: var(--wallpaper-ink, var(--ds-text-primary));
  --ds-text-muted: color-mix(in srgb, var(--wallpaper-ink, var(--ds-text-primary)) 82%, transparent);
  background: color-mix(in srgb, var(--wallpaper-edge, var(--ds-bg-app)) 24%, transparent);
  backdrop-filter: none;
}
.theme-task-button {
  --wails-draggable: no-drag;
  color: var(--ds-brand); font-size: 12px; border-radius: 3px; padding: 5px 9px; white-space: nowrap; cursor: pointer;
  background: color-mix(in srgb,var(--ds-brand) 9%,transparent);
  &:hover { background: var(--ds-hover-bg); }
}

.app-workspace {
  --app-header-height: 54px;
  position: absolute;
  inset: 0 0 0 var(--app-rail-width);
  display: flex;
  min-width: 0;
  flex-direction: column;
}

.app-notification-layer {
  position: absolute;
  z-index: 20;
  inset: var(--app-header-height) 0 0;
  overflow: hidden;
  pointer-events: none;
}

// 工作区主体创建独立层叠上下文并固定在 z-index: 0，确保内部页面的粘性头或画布浮层绝不压过标题栏与右侧消息抽屉。
.app-workspace-body {
  position: relative;
  z-index: 0;
  isolation: isolate;
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1 1 auto;
}

// =============== 主快捷栏（亚克力玻璃） ===============
// 说明：最左侧主标签栏采用更沉稳的亚克力磨砂层，通过背景模糊、微粒噪点与右切边微光区分于子菜单与深空画布。
// 边界：不在外层添加 overflow: hidden，保留全局入口悬停提示向右伸出的空间；伪元素置于 z-index: -1 位于自身层叠上下文内。
.app-quick-rail {
  position: fixed;
  z-index: 30;
  inset: 0 auto 0 0;
  display: flex;
  width: var(--app-rail-width);
  flex-direction: column;
  align-items: center;
  padding: 20px 0 16px;
  border-right: 1px solid var(--ds-acrylic-border);
  background: var(--ds-acrylic-rail-sheen), var(--ds-bg-rail);
  box-shadow: inset -1px 0 0 var(--ds-acrylic-edge);
  -webkit-backdrop-filter: var(--ds-acrylic-rail-filter);
  backdrop-filter: var(--ds-acrylic-rail-filter);
}

.app-quick-rail::before {
  position: absolute;
  z-index: -1;
  inset: 0;
  background-image: var(--ds-acrylic-noise);
  background-size: 128px 128px;
  mix-blend-mode: overlay;
  opacity: var(--ds-acrylic-noise-opacity);
  pointer-events: none;
  content: '';
}

.app-rail-button {
  display: grid;
  width: 46px;
  height: 46px;
  flex: 0 0 auto;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 4px;
  color: var(--ds-nav-text);
  text-decoration: none;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.app-rail-button:hover,
.app-rail-button.router-link-active,
.app-rail-button.is-selected {
  border-color: var(--ds-border-strong);
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

// =============== 用户头像与自动登录星环 ===============
// 说明：圆形入口与方形游戏标签区分；自动登录验证期间外圈旋转星环运行于合成层（仅 transform/opacity），
//       核验完成瞬间释放一次性成功锁定脉冲，离线/过期/改密以克制角标呈现，日间严守中性石墨灰阶不溢蓝。
.app-rail-avatar {
  --avatar-ease-out: cubic-bezier(0.23, 1, 0.32, 1);

  position: relative;
  display: grid;
  width: 42px;
  height: 42px;
  flex: 0 0 auto;
  place-items: center;
  padding: 0;
  border: 1px solid var(--ds-border-default);
  border-radius: 50%;
  background: var(--ds-bg-panel);
  color: var(--ds-text-muted);
  cursor: pointer;
  overflow: visible;
  transition:
    border-color 160ms ease,
    color 160ms ease,
    transform 140ms var(--avatar-ease-out);
}

.app-rail-avatar.is-verified {
  border-color: var(--ds-border-strong);
}

.app-rail-avatar.is-verifying {
  border-color: transparent;
  color: var(--ds-brand);
}

.app-rail-avatar.is-reconnecting {
  border-color: transparent;
  color: var(--ds-warning);
}

.app-rail-avatar.is-offline,
.app-rail-avatar.is-passwordRequired {
  border-color: var(--ds-warning-border);
}

.app-rail-avatar.is-expired,
.app-rail-avatar.is-error {
  border-color: var(--ds-error-border);
}

.app-rail-avatar:active {
  transform: scale(0.95);
}

@media (hover: hover) and (pointer: fine) {
  .app-rail-avatar:hover {
    border-color: var(--ds-border-strong);
    color: var(--ds-brand);
  }

  .app-rail-avatar.is-verifying:hover,
  .app-rail-avatar.is-reconnecting:hover {
    border-color: transparent;
  }
}

.app-rail-avatar-core {
  position: relative;
  z-index: 1;
  display: block;
  width: 100%;
  height: 100%;
  overflow: hidden;
  border-radius: inherit;
  // 真透明底官方默认头像日间哑光圆盘衬底：去重内阴影，清晰分离白衣与深色线稿
  background: radial-gradient(circle at 50% 36%, #f6f7f9 0%, #e5e7ec 100%);
  transition: opacity 180ms ease;
}

:root[data-theme='dark'] .app-rail-avatar-core {
  // 真透明底官方默认头像夜间哑光圆盘衬底：温润深空蓝灰微光衬底，确保人物边缘通透不沉底
  background: radial-gradient(circle at 50% 34%, #223250 0%, #131d31 100%);
}

.app-rail-avatar-core img {
  position: absolute;
  inset: 0;
  display: block;
  width: 100%;
  height: 100%;
  min-height: 0;
  border-radius: inherit;
  object-fit: cover;
  transition: opacity 160ms ease;
}

.app-rail-avatar-core img.is-switching {
  opacity: 0.45;
}

.app-rail-avatar-loader {
  position: absolute;
  inset: 0;
  z-index: 3;
  display: grid;
  place-items: center;
  border-radius: inherit;
  color: rgb(28 28 30 / 0.56);
  pointer-events: none;
}

.app-rail-avatar-loader.is-overlay {
  background: rgb(246 247 249 / 0.52);
}

:root[data-theme='dark'] .app-rail-avatar-loader {
  color: var(--ds-brand);
}

:root[data-theme='dark'] .app-rail-avatar-loader.is-overlay {
  background: rgb(10 15 26 / 0.46);
}

.app-rail-avatar-spinner {
  display: block;
  width: 18px;
  height: 18px;
  transform-origin: center;
  animation: app-rail-avatar-spin 880ms linear infinite;
}

:root[data-theme='dark'] .app-rail-avatar-spinner {
  filter: drop-shadow(0 0 3px rgb(76 194 255 / 0.36));
}

.app-rail-avatar-spinner-track {
  stroke: currentColor;
  stroke-width: 1.55;
  stroke-opacity: 0.2;
}

.app-rail-avatar-spinner-arc {
  stroke: currentColor;
  stroke-width: 1.85;
  stroke-linecap: round;
}

.app-rail-avatar.is-verifying .app-rail-avatar-core,
.app-rail-avatar.is-reconnecting .app-rail-avatar-core {
  animation: app-rail-avatar-breathe 1800ms ease-in-out infinite;
}

.app-rail-avatar-orbit-wrap {
  position: absolute;
  z-index: 2;
  inset: -5px;
  display: block;
  opacity: 0;
  transform: scale(0.94);
  pointer-events: none;
  transition:
    opacity 180ms var(--avatar-ease-out),
    transform 220ms var(--avatar-ease-out);
}

.app-rail-avatar-orbit-wrap.is-visible {
  opacity: 1;
  transform: scale(1);
}

.app-rail-avatar-orbit {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
  transform-origin: center;
  animation: app-rail-avatar-spin 1050ms linear infinite;
  animation-play-state: paused;
}

.app-rail-avatar-orbit-wrap.is-visible .app-rail-avatar-orbit {
  animation-play-state: running;
  will-change: transform;
}

.app-rail-avatar-track {
  stroke: currentColor;
  stroke-width: 1.2;
  opacity: 0.16;
}

.app-rail-avatar-arc {
  stroke-width: 1.75;
  stroke-linecap: round;
}

.app-rail-avatar-node {
  fill: currentColor;
}

:root[data-theme='dark'] .app-rail-avatar.is-verifying .app-rail-avatar-orbit-wrap {
  filter: drop-shadow(0 0 3px var(--ds-brand-glow));
}

.app-rail-avatar-lockin {
  position: absolute;
  z-index: 2;
  inset: -3px;
  border: 1.5px solid var(--ds-success);
  border-radius: 50%;
  opacity: 0;
  transform: scale(0.95);
  pointer-events: none;
}

.app-rail-avatar.is-lockin .app-rail-avatar-lockin {
  animation: app-rail-avatar-lockin 420ms var(--avatar-ease-out) forwards;
}

.app-rail-avatar-badge {
  position: absolute;
  z-index: 3;
  right: -1px;
  bottom: -1px;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  box-shadow: 0 0 0 2px var(--ds-bg-shell);
  opacity: 0;
  transform: scale(0.82);
  pointer-events: none;
  transition:
    opacity 160ms var(--avatar-ease-out),
    transform 180ms var(--avatar-ease-out),
    background-color 160ms ease;
}

.app-rail-avatar-badge.is-visible {
  opacity: 1;
  transform: scale(1);
}

.app-rail-avatar-badge.is-warning {
  background-color: var(--ds-warning);
}

.app-rail-avatar-badge.is-error {
  background-color: var(--ds-error);
}

// 新头像预解码完成后叠在旧头像上方平滑淡入，旧图全程保持不透明垫底，避免任何露底空白帧。
.app-rail-avatar-swap-enter-active {
  z-index: 2;
  transition: opacity 220ms var(--avatar-ease-out);
}

.app-rail-avatar-swap-leave-active {
  z-index: 1;
  transition: opacity 220ms var(--avatar-ease-out);
}

.app-rail-avatar-swap-enter-from {
  opacity: 0;
}

.app-rail-avatar-swap-leave-to {
  opacity: 1;
}

@keyframes app-rail-avatar-spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

@keyframes app-rail-avatar-breathe {
  0%,
  100% {
    opacity: 0.82;
  }
  50% {
    opacity: 1;
  }
}

@keyframes app-rail-avatar-lockin {
  0% {
    opacity: 0.68;
    transform: scale(0.96);
  }
  100% {
    opacity: 0;
    transform: scale(1.22);
  }
}

@media (prefers-reduced-motion: reduce) {
  .app-rail-avatar-orbit,
  .app-rail-avatar-spinner {
    animation: none;
  }

  .app-rail-avatar.is-verifying .app-rail-avatar-core,
  .app-rail-avatar.is-reconnecting .app-rail-avatar-core {
    animation: none;
    opacity: 0.84;
  }

  .app-rail-avatar.is-lockin .app-rail-avatar-lockin {
    animation: none;
  }

  .app-rail-avatar-swap-enter-active,
  .app-rail-avatar-swap-leave-active {
    transition: none;
  }
}

:global(.ds-page-animations-off) .app-rail-avatar-spinner {
  animation: none;
}

.ds-page-animations-off .app-rail-avatar-orbit,
.ds-page-animations-off .app-rail-avatar.is-verifying .app-rail-avatar-core,
.ds-page-animations-off .app-rail-avatar.is-reconnecting .app-rail-avatar-core,
.ds-page-animations-off .app-rail-avatar.is-lockin .app-rail-avatar-lockin {
  animation: none;
}

.ds-page-animations-off .app-rail-avatar-swap-enter-active,
.ds-page-animations-off .app-rail-avatar-swap-leave-active {
  transition: none;
}

.app-rail-divider {
  width: 40px;
  height: 1px;
  flex: 0 0 auto;
  margin: 18px 0;
  background: var(--ds-border-subtle);
}

.app-rail-games {
  display: grid;
  justify-items: center;
  gap: 8px;
}

.app-rail-footer {
  display: grid;
  flex: 0 0 auto;
  justify-items: center;
  gap: 8px;
}

.app-rail-global {
  position: relative;
  display: grid;
  flex: 0 0 auto;
  justify-items: center;
}

// 游戏切换标签：图标加短名称，选中项左侧显示品牌色指示条。
.app-rail-game {
  position: relative;
  width: 60px;
  height: 58px;
  align-content: center;
  gap: 4px;
}


.app-rail-game.is-selected::before {
  position: absolute;
  inset: 12px auto 12px -1px;
  width: 2px;
  border-radius: 0 2px 2px 0;
  background: var(--ds-brand-gradient);
  box-shadow: 0 0 8px var(--ds-brand-glow);
  content: '';
}

.app-rail-game-label {
  font-size: 10px;
  font-weight: 650;
  line-height: 1;
  white-space: nowrap;
}

.app-rail-spacer {
  flex: 1;
}

.app-rail-menu-button {
  flex: 0 0 auto;
}

.app-rail-menu-button:focus-visible,
.app-rail-global-link:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: 2px;
}

.app-rail-menu-button[aria-expanded='true'] {
  border-color: var(--ds-border-strong);
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

// =============== 左侧常驻赞助入口按钮 ===============
// 说明：复用 .app-rail-button 尺寸体系，日间采用璀璨金 #d49408、夜间采用恒星金 #ffc93a 克制暖金点缀。
.app-rail-sponsor-button {
  --rail-sponsor-gold: #d49408;

  position: relative;
  flex: 0 0 auto;
  background: transparent;
  color: var(--rail-sponsor-gold);
  cursor: pointer;
  --wails-draggable: no-drag;
}

:root[data-theme='dark'] .app-rail-sponsor-button {
  --rail-sponsor-gold: #ffc93a;
}

.app-rail-sponsor-icon {
  fill: transparent;
  transition:
    fill 160ms ease,
    transform 150ms cubic-bezier(0.23, 1, 0.32, 1);
}

.app-rail-sponsor-button:hover {
  border-color: color-mix(in srgb, var(--rail-sponsor-gold) 54%, transparent);
  background: color-mix(in srgb, var(--rail-sponsor-gold) 12%, transparent);
  color: var(--rail-sponsor-gold);
}

.app-rail-sponsor-button:hover .app-rail-sponsor-icon {
  fill: color-mix(in srgb, var(--rail-sponsor-gold) 24%, transparent);
}

.app-rail-sponsor-button.is-selected,
.app-rail-sponsor-button.is-selected:hover {
  border-color: color-mix(in srgb, var(--rail-sponsor-gold) 78%, transparent);
  background: color-mix(in srgb, var(--rail-sponsor-gold) 16%, transparent);
  color: var(--rail-sponsor-gold);
}

.app-rail-sponsor-button.is-selected .app-rail-sponsor-icon {
  fill: color-mix(in srgb, var(--rail-sponsor-gold) 34%, transparent);
}

.app-rail-sponsor-button:active .app-rail-sponsor-icon {
  transform: scale(0.92);
}

.app-rail-sponsor-button:focus-visible {
  outline: 2px solid var(--rail-sponsor-gold);
  outline-offset: 2px;
}

.app-rail-sponsor-button:hover .app-rail-tip,
.app-rail-sponsor-button:focus-visible .app-rail-tip {
  opacity: 1;
  transform: translate(0, -50%);
}

// =============== 工作区子菜单（通透亚克力玻璃） ===============
// 说明：比左侧主标签栏更通透一层，透出深空星云与柔和虚化星光，同时用切边高光与细阴影稳住内容区边界。
.app-sidebar {
  position: relative;
  z-index: 5;
  display: flex;
  width: var(--app-sidebar-width);
  height: 100%;
  flex: 0 0 var(--app-sidebar-width);
  flex-direction: column;
  overflow: hidden;
  padding: 16px 14px 18px;
  border-right: 1px solid var(--ds-acrylic-border);
  background: var(--ds-acrylic-sidebar-sheen), var(--ds-bg-sidebar);
  box-shadow: inset -1px 0 0 var(--ds-acrylic-edge);
  -webkit-backdrop-filter: var(--ds-acrylic-sidebar-filter);
  backdrop-filter: var(--ds-acrylic-sidebar-filter);
  transition:
    width 240ms cubic-bezier(0.22, 1, 0.36, 1),
    flex-basis 240ms cubic-bezier(0.22, 1, 0.36, 1);
}

.app-sidebar::before {
  position: absolute;
  z-index: -1;
  inset: 0;
  background-image: var(--ds-acrylic-noise);
  background-size: 128px 128px;
  mix-blend-mode: overlay;
  opacity: var(--ds-acrylic-noise-opacity);
  pointer-events: none;
  content: '';
}

// 收起状态：宽度让图标中心与展开时保持一致，切换过程中图标不发生位移，只裁切并淡出文本。
.app-shell.is-sidebar-collapsed {
  --app-sidebar-width: 68px;
}

.app-sidebar .app-nav-label {
  transition: opacity 160ms ease;
}

.app-shell.is-sidebar-collapsed .app-sidebar .app-nav-label {
  opacity: 0;
}

.app-sidebar-toggle {
  display: flex;
  min-width: 0;
  height: 40px;
  flex: 0 0 auto;
  align-items: center;
  gap: 12px;
  margin-top: auto;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.app-sidebar-toggle:hover {
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

.app-sidebar-toggle:active {
  background: var(--ds-pressed-bg);
}

.app-sidebar-toggle:focus-visible,
.app-nav-link:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: -2px;
}

.app-nav {
  position: relative;
  display: grid;
  align-content: start;
  gap: 5px;
}

.app-nav-active-highlight {
  --bracket-color: var(--ds-brand);
  position: absolute;
  z-index: 0;
  top: 0;
  left: 0;
  width: 100%;
  height: 40px;
  border-radius: 2px;
  background: var(--ds-active-bg);
  pointer-events: none;
  transition: transform 260ms cubic-bezier(0.22, 1, 0.36, 1);
}


.app-nav-link {
  position: relative;
  z-index: 1;
  display: flex;
  min-width: 0;
  height: 40px;
  align-items: center;
  gap: 12px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: 4px;
  color: var(--ds-nav-text);
  font-size: 13px;
  font-weight: 600;
  text-decoration: none;
  transition: color 140ms ease;
}

.app-nav-icon {
  flex: 0 0 auto;
}

.app-nav-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

// =============== 导航项计数徽标（创作台标签数） ===============
// 说明：展开态以紧凑胶囊靠右对齐；收起态与窄窗图标模式下转为不透明右上角角标，
//       配合底色隔离环彻底避开图标笔划与左上/右下括角流光。
.app-nav-badge {
  --nav-badge-bg: var(--ds-brand);
  --nav-badge-fg: var(--ds-brand-contrast-text);
  --nav-badge-shadow: 0 2px 6px rgb(0 0 0 / 0.16);
  --nav-badge-dirty-bg: linear-gradient(135deg, #f5ca48 0%, #e4a310 100%);
  --nav-badge-dirty-fg: #261600;
  --nav-badge-dirty-shadow: 0 2px 6px rgb(216 150 8 / 0.3);

  display: inline-flex;
  min-width: 18px;
  height: 18px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  margin-left: auto;
  padding: 0 5px;
  border: 1px solid color-mix(in srgb, var(--ds-brand) 26%, transparent);
  border-radius: 999px;
  background: color-mix(in srgb, var(--ds-brand) 10%, var(--ds-bg-panel-elevated));
  color: var(--ds-brand);
  font-family: var(--ds-font-display);
  font-size: 10.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  pointer-events: none;

  &.is-dirty {
    border-color: rgb(224 166 28 / 0.56);
    background: linear-gradient(135deg, #fff8de 0%, #fcedb8 100%);
    color: #a86c00;
  }
}

:root[data-theme='dark'] .app-nav-badge {
  --nav-badge-shadow: 0 2px 8px rgb(76 194 255 / 0.34);
  --nav-badge-dirty-bg: #ffc15a;
  --nav-badge-dirty-fg: #181002;
  --nav-badge-dirty-shadow: 0 2px 8px rgb(255 193 90 / 0.34);

  &.is-dirty {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.app-shell.is-sidebar-collapsed .app-nav-badge {
  position: absolute;
  top: -3px;
  right: -3px;
  z-index: 2;
  min-width: 16px;
  height: 16px;
  margin-left: 0;
  padding: 0 4px;
  border: 0;
  border-radius: 999px;
  background: var(--nav-badge-bg);
  color: var(--nav-badge-fg);
  box-shadow:
    0 0 0 2px var(--ds-bg-shell),
    var(--nav-badge-shadow);
  font-size: 10px;
  font-weight: 700;
  line-height: 1;

  &.is-dirty {
    border: 0;
    background: var(--nav-badge-dirty-bg);
    color: var(--nav-badge-dirty-fg);
    box-shadow:
      0 0 0 2px var(--ds-bg-shell),
      var(--nav-badge-dirty-shadow);
  }
}

.app-nav-link:hover:not(.app-nav-link-active) {
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

.app-nav-link-active {
  border-color: transparent;
  background: transparent;
  color: var(--ds-brand);
}

// 未登录时的受限入口：降低亮度提示不可用，点击仍可触发登录提示。
.app-rail-game.is-locked,
.app-nav-link.is-locked {
  opacity: 0.45;
}

// 全局入口列表：悬浮在触发按钮正上方，按钮尺寸与样式和快捷栏按钮一致，不使用抽屉面板。
.app-rail-global-menu {
  position: absolute;
  bottom: calc(100% + 8px);
  left: 50%;
  display: grid;
  justify-items: center;
  gap: 8px;
  transform: translateX(-50%);
}

// 快捷栏底色为半透明，悬浮在其上的全局入口始终使用不透明实色底叠加状态层，避免 hover 或激活态透出下方快捷栏按钮。
.app-rail-global-link {
  position: relative;
  background: var(--ds-bg-panel);
}

.app-rail-global-link:hover:not(.router-link-active) {
  border-color: var(--ds-border-default);
  background: linear-gradient(var(--ds-hover-bg), var(--ds-hover-bg)), var(--ds-bg-panel);
  color: var(--ds-text-primary);
}

.app-rail-global-link.router-link-active,
.app-rail-global-link.router-link-active:hover {
  border-color: var(--ds-border-strong);
  background: linear-gradient(var(--ds-active-bg), var(--ds-active-bg)), var(--ds-bg-panel);
  color: var(--ds-brand);
}

// 名称提示：悬停或键盘聚焦时在按钮右侧出现，不占用快捷栏宽度。
.app-rail-tip {
  position: absolute;
  top: 50%;
  left: calc(100% + 10px);
  padding: 5px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  box-shadow: 0 4px 12px rgb(5 20 50 / 0.14);
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;
  opacity: 0;
  pointer-events: none;
  transform: translate(-4px, -50%);
  transition:
    opacity 140ms ease,
    transform 160ms cubic-bezier(0.22, 1, 0.36, 1);
}

.app-rail-global-link:hover .app-rail-tip,
.app-rail-global-link:focus-visible .app-rail-tip {
  opacity: 1;
  transform: translate(0, -50%);
}

// 展开动画：按钮自下而上依次升起，离触发按钮最近的最先出现；收起时统一快速淡出。
.app-rail-global-menu-enter-active .app-rail-global-link {
  transition:
    opacity 180ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 240ms cubic-bezier(0.22, 1, 0.36, 1);
  transition-delay: calc(var(--item-order) * 35ms);
}

.app-rail-global-menu-leave-active .app-rail-global-link {
  transition:
    opacity 140ms ease-in,
    transform 140ms ease-in;
}

.app-rail-global-menu-enter-from .app-rail-global-link,
.app-rail-global-menu-leave-to .app-rail-global-link {
  opacity: 0;
  transform: translateY(10px) scale(0.92);
}

.app-rail-menu-icon {
  transition: transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
}

.app-rail-menu-button[aria-expanded='true'] .app-rail-menu-icon {
  transform: rotate(-90deg);
}

@media (prefers-reduced-motion: reduce) {
  .app-rail-global-menu-enter-from .app-rail-global-link,
  .app-rail-global-menu-leave-to .app-rail-global-link {
    transform: none;
  }

  .app-rail-global-menu-enter-active .app-rail-global-link,
  .app-rail-global-menu-leave-active .app-rail-global-link {
    transition: opacity 140ms ease-out;
    transition-delay: 0ms;
  }

  .app-rail-menu-icon,
  .app-rail-sponsor-icon,
  .app-rail-tip {
    transition: none;
  }

  .app-rail-menu-button[aria-expanded='true'] .app-rail-menu-icon {
    transform: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .app-nav-active-highlight,
  .app-sidebar,
  .app-sidebar .app-nav-label {
    transition: none;
  }
}

.app-main-column {
  position: relative;
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1 1 auto;
  flex-direction: column;
  overflow: hidden;
}

.app-header {
  position: relative;
  z-index: 10;
  display: flex;
  height: var(--app-header-height);
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 0 18px 0 34px;
  border-bottom: 1px solid var(--ds-acrylic-border);
  background: var(--ds-acrylic-header-sheen), var(--ds-acrylic-header-bg);
  box-shadow: inset 0 -1px 0 var(--ds-acrylic-edge-soft);
  -webkit-backdrop-filter: var(--ds-acrylic-header-filter);
  backdrop-filter: var(--ds-acrylic-header-filter);
}

// 标题栏底部左侧的品牌渐变光线，自左向右淡出，营造舰载终端的扫描线感。
.app-header::after {
  position: absolute;
  bottom: -1px;
  left: 0;
  width: min(42%, 420px);
  height: 1px;
  background: linear-gradient(90deg, var(--ds-brand), transparent);
  opacity: 0.7;
  pointer-events: none;
  content: '';
}

.app-drag-region {
  display: flex;
  min-width: 0;
  height: 100%;
  flex: 1 1 auto;
  align-items: center;
  gap: 10px;
  color: var(--ds-text-muted);
  font-size: 11px;
  --wails-draggable: drag;
}

.app-header-root,
.app-header-divider,
.app-header-title {
  --wails-draggable: drag;
}

.app-header-root {
  color: var(--ds-text-muted);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.12em;
}

.app-header-divider {
  opacity: 0.6;
}

.app-header-title {
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.app-window-controls,
.window-control-group {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
}

.app-window-controls {
  gap: 8px;
  --wails-draggable: no-drag;
}

.window-control-group {
  gap: 4px;
  margin-left: 5px;
  padding-left: 10px;
  border-left: 1px solid var(--ds-border-subtle);
  --wails-draggable: no-drag;
}

// 页面宿主：保持透明，露出外壳的宇宙背景；首页场景以绝对定位铺满此区域。
.app-page-host {
  position: relative;
  min-width: 0;
  min-height: 0;
  flex: 1 1 auto;
  overflow: hidden;
}

.workspace-auth-gate {
  margin: 24px;
  color: var(--ds-text-primary);

  h1 { margin: 0; font-size: 20px; font-weight: 650; }
  p { margin: 8px 0 14px; color: var(--ds-text-secondary); }
  p.is-error { color: var(--ds-error); }
}

.workspace-auth-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.app-version-pill,
.theme-toggle-button,
.window-control-button {
  --wails-draggable: no-drag;
}

.app-version-pill {
  display: inline-flex;
  height: 28px;
  align-items: center;
  padding: 0 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font-family: var(--ds-font-mono);
  font-size: 10px;
  font-variant-numeric: tabular-nums;
}

.app-version-pill.is-update-available {
  appearance: none;
  gap: 7px;
  border-color: var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  cursor: pointer;
  line-height: normal;
  transition: border-color 160ms ease, background-color 160ms ease;
}

.app-version-pill.is-update-available:hover {
  border-color: var(--ds-warning);
}

.app-version-update-label {
  padding-left: 7px;
  border-left: 1px solid currentColor;
  font-family: var(--ds-font-ui);
  font-weight: 600;
}

.theme-toggle-button,
.window-control-button {
  display: grid;
  width: 30px;
  height: 30px;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.theme-toggle-button:hover,
.window-control-button:hover {
  border-color: var(--ds-border-default);
  background: var(--ds-hover-bg);
  color: var(--ds-brand);
}

.theme-toggle-button:active,
.window-control-button:active {
  background: var(--ds-pressed-bg);
}

.theme-toggle-button:disabled {
  cursor: not-allowed;
  color: var(--ds-text-disabled);
}

.window-control-button.is-close:hover {
  border-color: var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

@media (max-width: 1200px) {
  .app-shell {
    --app-rail-width: 72px;
    --app-sidebar-width: 204px;
  }

  .app-shell.is-sidebar-collapsed {
    --app-sidebar-width: 64px;
  }

  .app-sidebar {
    padding-right: 12px;
    padding-left: 12px;
  }

  .app-header {
    padding-left: 26px;
  }
}

@media (max-width: 900px) {
  .app-shell {
    --app-rail-width: 64px;
    --app-sidebar-width: 72px;
  }

  // 窄窗口固定为图标模式，收起开关不再生效。
  .app-shell.is-sidebar-collapsed {
    --app-sidebar-width: 72px;
  }

  .app-sidebar {
    align-items: center;
    padding: 16px 8px 14px;
  }

  .app-sidebar-toggle {
    display: none;
  }

  .app-nav-label {
    display: none;
  }

  .app-nav {
    width: 100%;
    gap: 5px;
  }

  .app-nav-link {
    justify-content: center;
    padding: 0;
  }

  .app-nav-badge {
    position: absolute;
    top: -3px;
    right: -3px;
    z-index: 2;
    min-width: 16px;
    height: 16px;
    margin-left: 0;
    padding: 0 4px;
    border: 0;
    border-radius: 999px;
    background: var(--nav-badge-bg);
    color: var(--nav-badge-fg);
    box-shadow:
      0 0 0 2px var(--ds-bg-shell),
      var(--nav-badge-shadow);
    font-size: 10px;
    font-weight: 700;
    line-height: 1;

    &.is-dirty {
      border: 0;
      background: var(--nav-badge-dirty-bg);
      color: var(--nav-badge-dirty-fg);
      box-shadow:
        0 0 0 2px var(--ds-bg-shell),
        var(--nav-badge-dirty-shadow);
    }
  }

  .app-header {
    padding-left: 18px;
  }
}

@media (max-width: 640px) {
  .app-shell {
    min-width: 0;
    --app-rail-width: 52px;
    --app-sidebar-width: 56px;
  }

  .app-workspace {
    --app-header-height: 48px;
  }

  .app-shell.is-sidebar-collapsed {
    --app-sidebar-width: 56px;
  }

  .app-quick-rail {
    padding-top: 12px;
  }

  .app-rail-button,
  .app-rail-avatar {
    width: 38px;
    height: 38px;
  }

  .app-rail-divider {
    width: 30px;
    margin: 12px 0;
  }

  .app-rail-game-label {
    display: none;
  }

  .app-header {
    height: var(--app-header-height);
    gap: 8px;
    padding: 0 8px;
  }

  .app-header-root,
  .app-header-divider,
  .app-version-pill {
    display: none;
  }

  .app-window-controls {
    gap: 2px;
  }

  .window-control-group {
    gap: 0;
    margin-left: 1px;
    padding-left: 3px;
  }
}
</style>
