import { NButton, useDialog, useMessage } from 'naive-ui'
import { computed, h, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch, type Ref } from 'vue'
import { useRouter } from 'vue-router'
import { GetRemotePackageList, RefreshRemotePackageList, ResolveThunderstorePackage } from '../../../wailsjs/go/modDependence/MarketplaceService'
import type { contract, modDependence } from '../../../wailsjs/go/models'
import { gameDirectory, getBepInExStatus, installBepInEx, isSameGameDirectory, loadGameDirectory } from '../../services/dysonSphere/game'
import { installedMods, isBackedUpPackage, modOperations } from '../../services/dysonSphere/mod/installed-mod-repository'
import { consumePendingForumModTarget, pendingForumModTarget } from '../../services/forum/forum'
import type { InstallConflictAction } from '../../types/mod'
import { formatErrorMessage } from '../../utils/format'
import { useModDescriptionTranslation } from './useModDescriptionTranslation'
import { classifyMod, marketActions, marketError, marketRepository, modKey } from '../../services/community/market'
import type { MarketTab, ModMetaItem, ModPack, ModSort } from '../../types/market'
import { modConflictActions, modConflictKey, modPackageKeyTitle, showsModFailure } from '../../services/dysonSphere/mod/mod-operation-progress'
import { modConflictPresentation } from '../../components/dysonSphere/mod/mod-conflict-details'
import { useModOperations } from './useModOperations'
import { useResourceMarket } from './useResourceMarket'

// =============== 模组页面状态组合 ===============
// 说明：集中维护模组市场页的远端列表、安装进度、冲突处理与前置框架状态。
// 使用：页面只负责模板渲染，所有 Wails 调用和 KeepAlive 生命周期都在这里收敛。
export const useModPageState = (loadMoreTarget: Readonly<Ref<HTMLElement | null>>) => {
  const pageSize = 20
  const sourceOptions = [
  {label: 'Thunderstore', value: 'thunderstore'},
  {label: '手动导入', value: 'manual'},
]

  const router = useRouter()

  const selectedPackKey = ref('')
  const resolvedForumPack = ref<modDependence.RemoteModPackageDTO | null>(null)
  const selectedSource = ref('thunderstore')
  const searchKeyword = ref('')
  const dialogVisible = ref(false)
  const isCheckingGamePath = ref(true)
  const isCheckingBepInEx = ref(false)
  const isInstallingBepInEx = ref(false)
  const canOpenModPage = ref(false)
  const isBepInExInstalled = ref(false)
  const bepInExVersion = ref('')
  const packageList = ref<modDependence.RemoteModPackageDTO[]>([])
  const currentPage = ref(0)
  const totalPackages = ref(0)
  const reachedPackageEnd = ref(false)
  const isLoadingPackages = ref(false)
  const packageLoadError = ref('')
  const installedQuery = installedMods.use(() => true)
  const installedPackageKeys = computed<Record<string, boolean>>(() =>
    Object.fromEntries((installedQuery.data.value ?? []).map(pack => [pack.packageKey, !isBackedUpPackage(pack)])),
  )
  const backedUpPackageKeys = computed(() =>
    new Set((installedQuery.data.value ?? []).filter(isBackedUpPackage).map(pack => pack.packageKey)),
  )
  // =============== 市场任务投影 ===============
  // 说明：按安装器目标 key 展示两页共用的操作，详情和卡片读取同一份进度。
  const tasks = modOperations.operations
  const installingPackageKeys = computed(() => Object.fromEntries(tasks.value.map(task =>
    [task.key, task.progress.state === 'running' || (task.kind === 'uninstall' && task.requesting)],
  )))
  const cancellablePackageKeys = computed(() => new Set(tasks.value
    .filter(task => task.kind !== 'uninstall' && task.progress.state === 'running' && !task.cancelling)
    .map(task => task.key)))
  const failedPackageKeys = computed(() => Object.fromEntries(tasks.value.map(({key, progress}) =>
    [key, showsModFailure(progress, Boolean(installedPackageKeys.value[key]))],
  )))
  const packageProgress = computed(() => Object.fromEntries(tasks.value.map(({key, progress}) =>
    [key, progress.percent],
  )))
  const packageProgressStatus = computed(() => Object.fromEntries(tasks.value.map((task) => {
    const {progress} = task
    const status = progress.state === 'conflict' ? '等待处理冲突'
      : task.cancelling && progress.stage !== 'cleanup' ? '正在取消安装'
      : progress.status || (progress.state === 'running' ? '处理中' : '')
    return [task.key, status]
  })))
  const packageDownloadSpeeds = computed(() => Object.fromEntries(tasks.value.map(({key, progress}) =>
    [key, progress.speed],
  )))
  const packageFailureMessages = computed(() => Object.fromEntries(tasks.value.map(({key, progress}) =>
    [key, progress.state === 'conflict' ? progress.conflict?.message || progress.failure
      : progress.failure],
  )))
  const packageConflicts = computed(() => Object.fromEntries(tasks.value.map(({key, progress}) =>
    [key, progress.state === 'conflict' ? progress.conflict : undefined],
  )))
  const conflictDialogs = new Map<string, {conflict: contract.InstallConflictDTO; close: () => void}>()
  const {active} = useModOperations(closeConflictDialogs)

  const dialog = useDialog()
  const message = useMessage()

  // =============== 模组分类、跨版本互动和社区模组 ===============
  // 说明：两页签共享搜索与中文分类。服务器不可用时保留原生 Thunderstore 检索与安装。
  const activeMarketTab = ref<MarketTab>('thunderstore')
  // 搜索、分页及来源切换可能把某个待决任务移出卡片列表。
  const hiddenPackageConflicts = computed(() => {
    const visible = new Set(activeMarketTab.value === 'thunderstore' ? packageList.value.map(pack => pack.key) : [])
    return tasks.value.filter(task => task.progress.state === 'conflict' && task.progress.conflict && !visible.has(task.key))
      .map(({key}) => {
        const pack = installedQuery.data.value?.find(item => item.packageKey === key)
        return {key, title: pack?.displayName || pack?.name || modPackageKeyTitle(key)}
      })
  })
  const community = useResourceMarket({
    mode: 'community',
    enabled: () => activeMarketTab.value === 'community',
    onOpen: () => { activeMarketTab.value = 'community'; dialogVisible.value = false },
  })
  const selectedModCategoryId = community.modCategoryId
  const sortBy = ref<ModSort>('latest')
  const modCategories = community.modCategories
  const meta = marketRepository.modMeta.use(() => true, () => active.value)
  const marketUnsupported = computed(() => community.marketUnsupported.value ||
    (meta.error.value != null && marketError(meta.error.value).reason === 'marketUnsupported'))
  const modMetaMap = computed<Record<string, ModMetaItem>>(() =>
    Object.fromEntries((meta.data.value?.items ?? []).map(item => [item.modKey, item])))
  const modVoteThreshold = computed(() => meta.data.value?.voteThreshold || community.modVoteThreshold.value || 3)
  const modActionKeys = ref(new Set<string>())
  const resolveModCategories = (pack: ModPack) =>
    classifyMod(pack, modCategories.value, modMetaMap.value[modKey(pack)], modVoteThreshold.value)
  const performModAction = async (pack: ModPack, action: () => Promise<unknown>): Promise<void> => {
    const key = modKey(pack)
    if (marketUnsupported.value) { message.info('当前服务器暂未开启资源市场服务'); return }
    if (modActionKeys.value.has(key) || !community.requireLogin()) return
    modActionKeys.value.add(key)
    try { await action() }
    catch (error) { message.error(marketError(error).message) }
    finally { modActionKeys.value.delete(key) }
  }
  const toggleModLike = (pack: ModPack) => performModAction(pack, () =>
    marketActions.setModLike(pack, !modMetaMap.value[modKey(pack)]?.likedByMe))
  const voteModCategories = (pack: ModPack, categoryIds: number[]) => performModAction(pack, async () => {
    if (categoryIds.length > 2 || new Set(categoryIds).size !== categoryIds.length ||
      categoryIds.some(id => !modCategories.value.some(c => c.id === id))) {
      message.warning('请选择最多两个已启用的不同分类')
      return
    }
    await marketActions.voteModCategories(pack, categoryIds)
    message.success(categoryIds.length ? '已提交分类建议' : '已撤回分类建议')
  })

  // 只有全局排序或筛选需要完整索引，默认最新排序继续使用原始分页。
  const needsCatalog = computed(() => sortBy.value !== 'latest' || selectedModCategoryId.value > 0)
  const rankedPage = async (keyword: string, page: number, force: boolean) => {
    const all = await marketRepository.thunderstore.load(keyword, force)
    const items = (all ?? []).filter(pack => !selectedModCategoryId.value ||
      resolveModCategories(pack).some(c => c.id === selectedModCategoryId.value))
    if (sortBy.value === 'downloads') items.sort((a, b) => b.downloadCount - a.downloadCount)
    if (sortBy.value === 'likes') {
      const counts = modMetaMap.value
      items.sort((a, b) => (counts[modKey(b)]?.likeCount ?? 0) - (counts[modKey(a)]?.likeCount ?? 0))
    }
    return {page, total: items.length, list: items.slice((page - 1) * pageSize, page * pageSize)}
  }

  let loadMoreObserver: IntersectionObserver | null = null
  let searchRefreshTimer: number | undefined
  let packageQuerySeq = 0

  const selectedPack = computed<modDependence.RemoteModPackageDTO | undefined>(() => {
  return packageList.value.find((pack) => pack.key === selectedPackKey.value)
    || (resolvedForumPack.value?.key === selectedPackKey.value ? resolvedForumPack.value : undefined)
})
  const descriptionTranslation = useModDescriptionTranslation({
    packages: packageList,
    selected: selectedPack,
    dialogVisible,
    available: computed(() => canOpenModPage.value && !isCheckingGamePath.value),
  })
  const hasLoadedAllPackages = computed(() => {
  return reachedPackageEnd.value || (
    totalPackages.value > 0 &&
    packageList.value.length >= totalPackages.value
  )
})
  const canLoadMorePackages = computed(() => {
  return activeMarketTab.value === 'thunderstore' && !isLoadingPackages.value && !hasLoadedAllPackages.value
})
  const canInstallPackages = computed(() => {
  return canOpenModPage.value && isBepInExInstalled.value
})
  const selectedSourceLabel = computed(() => {
  return sourceOptions.find((item) => item.value === selectedSource.value)?.label || '选择来源'
})
  const bepinExStatusTitle = computed(() => {
  if (isCheckingBepInEx.value) {
    return '正在检查 BepInEx'
  }
  if (isBepInExInstalled.value) {
    return 'BepInEx 已就绪'
  }

  return '需要优先安装 BepInEx'
})
  const bepinExStatusDescription = computed(() => {
  if (isCheckingBepInEx.value) {
    return '正在确认当前游戏目录下的前置框架状态。'
  }
  if (isBepInExInstalled.value) {
    return `已检测到 BepInEx ${bepInExVersion.value || '未知版本'}，现在可以安装模组。`
  }

  return '安装模组前需要先安装 BepInEx 前置框架。'
})

  // =============== 模组列表 ===============
// 说明：维护远端模组分页数据，滚动到底部时追加下一页；重置查询（搜索/切源/刷新）通过递增序列号抢占旧请求。
// 边界：仅触底分页在加载中防重复；响应与收尾均核对 packageQuerySeq，丢弃旧源或旧关键词的迟到结果。
  const loadPackagePage = async (page: number, replace = false, showFeedback = false): Promise<void> => {
  if (!replace && isLoadingPackages.value) {
    return
  }
  const requestSeq = ++packageQuerySeq
  const source = selectedSource.value
  const keyword = searchKeyword.value.trim()
  isLoadingPackages.value = true
  packageLoadError.value = ''
  try {
    const result = needsCatalog.value
      ? await rankedPage(keyword, page, showFeedback && replace)
      : showFeedback && replace
        ? await RefreshRemotePackageList(source, page, pageSize, keyword)
        : await GetRemotePackageList(source, page, pageSize, keyword)
    if (requestSeq !== packageQuerySeq) {
      return
    }
    const nextList = result.list ?? []

    if (replace) {
      packageList.value = nextList
    } else {
      const existingKeys = new Set(packageList.value.map((pack) => pack.key))
      packageList.value = [
        ...packageList.value,
        ...nextList.filter((pack) => !existingKeys.has(pack.key)),
      ]
    }

    currentPage.value = result.page || page
    totalPackages.value = result.total || 0
    reachedPackageEnd.value = (
      (result.total > 0 && packageList.value.length >= result.total) ||
      nextList.length < pageSize
    )
    if (showFeedback) {
      message.success(replace ? '模组列表已刷新' : '已加载下一页模组')
    }
    await syncInstalledPackageKeys()
  } catch (error) {
    if (requestSeq !== packageQuerySeq) {
      return
    }
    packageLoadError.value = formatErrorMessage(error)
    if (showFeedback) {
      message.error(`模组加载失败：${packageLoadError.value}`)
    }
  } finally {
    if (requestSeq === packageQuerySeq) {
      isLoadingPackages.value = false
    }
  }
}

  // 说明：快照由共享仓库合并，只有前台市场页提示恢复失败。
  const restoreInstallProgressSnapshots = async (): Promise<void> => {
    try {
      await modOperations.restore()
    } catch (error) {
      if (active.value) message.warning(`安装进度恢复失败：${formatErrorMessage(error)}`)
    }
  }

  const refreshPackages = async (showFeedback = true): Promise<void> => {
  if (searchRefreshTimer !== undefined) {
    window.clearTimeout(searchRefreshTimer)
    searchRefreshTimer = undefined
  }
  if (activeMarketTab.value === 'community') {
    await community.refresh()
    return
  }
  if (showFeedback) {
    void marketRepository.dictionary.refresh(true)
    void marketRepository.modMeta.refresh(true)
  }
  await loadPackagePage(1, true, showFeedback)
  await nextTick()
  observeLoadMoreTarget()
}

  // =============== 模组搜索 ===============
// 说明：搜索框只改变远端列表查询条件，实际匹配由后端按名称、作者、命名空间和描述过滤。
  const scheduleSearchRefresh = (): void => {
  if (searchRefreshTimer !== undefined) {
    window.clearTimeout(searchRefreshTimer)
  }
  searchRefreshTimer = window.setTimeout(() => {
    searchRefreshTimer = undefined
    if (activeMarketTab.value !== 'thunderstore' || !active.value) {
      return
    }
    void refreshPackages(false)
  }, 300)
}

  const loadNextPackagePage = async (): Promise<void> => {
  if (!canLoadMorePackages.value) {
    return
  }

  await loadPackagePage(currentPage.value + 1, false, Boolean(packageLoadError.value))
}

  // =============== 本地安装状态 ===============
// 说明：从本地 SQLite 读取已安装模组 ID，并映射到市场卡片状态。
// 边界：状态读取失败不阻止市场列表展示，只清空本地安装标记并给出轻提示。
  const syncInstalledPackageKeys = async (force = false): Promise<void> => {
    try {
      await installedMods.load(true, force)
    } catch (error) {
      message.warning(`本地安装状态读取失败：${formatErrorMessage(error)}`)
    }
  }

  // =============== 滚动加载 ===============
// 说明：用 IntersectionObserver 监听列表底部哨兵，进入可视区后请求下一页。
// 边界：页面被 KeepAlive 复用时会重复挂载观察器，因此每次绑定前先断开旧实例。
  const observeLoadMoreTarget = (): void => {
  loadMoreObserver?.disconnect()
  if (!loadMoreTarget.value) {
    return
  }

  loadMoreObserver = new IntersectionObserver((entries) => {
    if (entries.some((entry) => entry.isIntersecting)) {
      loadNextPackagePage()
    }
  }, {
    root: null,
    rootMargin: '220px 0px',
    threshold: 0.01,
  })
  loadMoreObserver.observe(loadMoreTarget.value)
}

  // =============== 模组交互 ===============
// 说明：安装与卸载均调用后端安装器，并在完成后同步本地 SQLite 安装状态。
  const openPack = (key: string): void => {
  selectedPackKey.value = key
  dialogVisible.value = true
}

  const executeUninstall = async (key: string): Promise<void> => {
    if (!active.value || !installedPackageKeys.value[key]) return
    const outcome = await modOperations.uninstall(key)
    if (!active.value) return
    if (outcome.type === 'success') message.success(outcome.result.message || '模组已卸载')
    if (outcome.type === 'failed' || outcome.type === 'conflict') message.error(`模组卸载失败：${outcome.error}`)
    if (outcome.type === 'blocked') message.warning('请等待当前模组操作完成。')
  }

  const handleUninstall = (key: string): void => {
  if (!active.value || !installedPackageKeys.value[key]) return
  if (modOperations.busy.value) {
    message.warning('请等待当前模组操作完成。')
    return
  }

  if (selectedPackKey.value === key) {
    dialogVisible.value = false
  }

  dialog.warning({
    title: '卸载模组',
    content: '将移除该模组独占的插件文件与安装记录。如有切换前的备份，会恢复原版本。已有配置始终保留。',
    positiveText: '卸载',
    negativeText: '取消',
    onPositiveClick: () => {
      void executeUninstall(key)
    },
  })
}

  // 说明：保持取消、已完成和清理失败各自原有的反馈。
  const cancelInstall = async (key: string): Promise<void> => {
    if (!active.value) return
    const outcome = await modOperations.cancel(key)
    if (!active.value) return
    switch (outcome.type) {
      case 'cancelled':
        message.warning('已取消安装。')
        break
      case 'finished':
        message.info('该模组安装已完成。')
        break
      case 'missing':
        await syncInstalledPackageKeys(true)
        if (!active.value) return
        if (installedPackageKeys.value[key]) message.info('该模组安装已完成。')
        else if (packageConflicts.value[key]) message.warning('安装存在文件冲突，请点击修复处理。')
        else message.info('未检测到正在运行的安装任务，已刷新最新状态。')
        break
      case 'cleanup-failed':
        message.error(`安装取消清理未完成：${outcome.error}`)
        break
      case 'failed':
        message.error(`取消安装失败：${outcome.error}`)
        break
    }
  }

  const resolveConflictAction = async (
    key: string, action: InstallConflictAction, conflict: contract.InstallConflictDTO,
  ): Promise<void> => {
    if (!active.value) return
    const outcome = await modOperations.continueInstall(key, action, conflict)
    if (!active.value) return
    if (outcome.type === 'success') message.success(outcome.result.message || '模组安装完成')
    if (outcome.type === 'source-cancelled') message.info('已保留原来的模组来源')
    if (outcome.type === 'cancelled') message.warning('已取消安装。')
    if (outcome.type === 'abandoned') message.info('已终止本次安装。')
    if (outcome.type === 'blocked' && modOperations.busy.value) {
      message.warning('请等待当前模组操作完成，再处理冲突。')
    }
    const next = outcome.type === 'conflict' ? packageConflicts.value[key] : undefined
    if (next && action !== 'fail' && modConflictKey(next) !== modConflictKey(conflict)) {
      openConflictDialog(key)
      message.warning('发现新的版本冲突，请继续选择处理方式。')
    }
    if (outcome.type === 'failed' || outcome.type === 'conflict') {
      message.error(`模组安装未完成：${outcome.error}`)
    }
  }

  // 对话框只属于当前页面，失活时销毁，过期按钮不会提交到新的任务。
  function closeConflictDialogs(): void {
    for (const {close} of conflictDialogs.values()) close()
  }

  const openConflictDialog = (key: string, force = false): void => {
  if (!active.value) return
  if (modOperations.busy.value) {
    if (force) message.warning('请等待当前模组操作完成，再处理冲突。')
    return
  }
  const conflict = packageConflicts.value[key]
  if (!conflict) {
    if (force) message.warning('未找到需要处理的安装冲突。')
    return
  }
  if (conflictDialogs.get(key)?.conflict === conflict) return
  conflictDialogs.get(key)?.close()
  const actions = modConflictActions(conflict)
  const actionLabels: Record<InstallConflictAction, string> = {overwrite: '覆盖', skip: '跳过', fail: '终止安装'}

  const clearActiveConflictDialog = (): void => {
    if (conflictDialogs.get(key)?.close === close) conflictDialogs.delete(key)
  }
  const handleConflictDecision = (action: InstallConflictAction): void => {
    if (!active.value || conflictDialogs.get(key)?.close !== close) return
    close()
    void resolveConflictAction(key, action, conflict)
  }
  const conflictDialog = dialog.warning({
    title: '处理模组版本冲突',
    ...modConflictPresentation(conflict),
    // 普通文件冲突先聚焦关闭按钮。用户需要主动移到覆盖按钮才能执行写入。
    closeFocusable: actions.includes('overwrite'),
    onClose: clearActiveConflictDialog,
    onAfterLeave: clearActiveConflictDialog,
    action: () => actions.map(action => h(NButton, {
      size: 'small',
      type: action === 'fail' ? 'error' : action === 'skip' ? 'primary' : 'default',
      secondary: action !== 'skip',
      onClick: () => handleConflictDecision(action),
    }, {default: () => actionLabels[action]})),
  })
  function close(): void {
    clearActiveConflictDialog()
    conflictDialog.destroy()
  }
  conflictDialogs.set(key, {conflict, close})
}

  watch(packageConflicts, (current) => {
    for (const [key, {conflict, close}] of conflictDialogs) {
      if (current[key] !== conflict) close()
    }
  })

  const handleInstall = async (key: string): Promise<void> => {
    if (!active.value) return
    if (packageConflicts.value[key]) return openConflictDialog(key, true)
    if (backedUpPackageKeys.value.has(key)) {
      message.warning('请先禁用接替它的本机模组。')
      return
    }
    if (modOperations.busy.value) {
      message.warning('请等待当前模组操作完成。')
      return
    }
    if (!canInstallPackages.value) {
      message.warning(canOpenModPage.value ? '需要优先安装 BepInEx 后才能安装模组。' : '请先在游戏设置中配置游戏目录。')
      return
    }
    const pack = packageList.value.find((item) => item.key === key)
      || (resolvedForumPack.value?.key === key ? resolvedForumPack.value : undefined)
    if (!pack) {
      message.error('未找到要安装的模组。')
      return
    }
    const outcome = await modOperations.install(pack)
    if (!active.value) return
    switch (outcome.type) {
      case 'success':
        isBepInExInstalled.value = outcome.result.bepInExStatus.installed
        bepInExVersion.value = outcome.result.bepInExStatus.installedVersion
        message.success(outcome.result.message || '模组安装完成')
        break
      case 'source-cancelled':
        message.info('已保留原来的模组来源')
        break
      case 'cancelled':
        message.warning('已取消安装。')
        break
      case 'conflict':
        openConflictDialog(key)
        message.warning('发现版本冲突，请选择处理方式。')
        break
      case 'failed':
        message.error(`模组安装失败：${outcome.error}`)
        break
    }
  }

  // =============== 来源切换 ===============
// 说明：切换来源时重置分页与选中状态，统一使用包 key 映射安装状态。
  const handleSourceChange = async (): Promise<void> => {
  if (searchRefreshTimer !== undefined) {
    window.clearTimeout(searchRefreshTimer)
    searchRefreshTimer = undefined
  }
  selectedPackKey.value = ''
  dialogVisible.value = false
  packageList.value = []
  closeConflictDialogs()
  currentPage.value = 0
  totalPackages.value = 0
  reachedPackageEnd.value = false
  await refreshPackages(false)
  await restoreInstallProgressSnapshots()
}

  // =============== BepInEx 前置安装 ===============
// 说明：在模组页直接触发前置框架安装，成功后刷新页面安装许可状态。
// 边界：安装失败时保留市场浏览能力，但继续阻止模组安装。
  let checkedBepInExGameDir = ''
  const installBepInExFromModPage = async (): Promise<void> => {
    if (!active.value || !canOpenModPage.value || isCheckingGamePath.value || isCheckingBepInEx.value
      || isInstallingBepInEx.value || isBepInExInstalled.value) return
    const targetDir = checkedBepInExGameDir
    const isCurrent = (): boolean => active.value && isSameGameDirectory(targetDir, gameDirectory.value)
    if (!isCurrent()) {
      message.warning('游戏目录或 BepInEx 状态未确认，请在游戏设置点击「检查」后重试。')
      return
    }

    isInstallingBepInEx.value = true
    try {
      const result = await installBepInEx(targetDir)
      if (!isCurrent()) return
      isBepInExInstalled.value = result.status.installed
      bepInExVersion.value = result.status.installedVersion

      if (result.status.installed) {
        message.success(result.message || 'BepInEx 已安装')
      } else {
        message.warning('BepInEx 安装未完成，请稍后重试。')
      }
    } catch (error) {
      if (isCurrent()) message.error(`BepInEx 安装失败：${formatErrorMessage(error)}`)
    } finally {
      isInstallingBepInEx.value = false
    }
  }

  // =============== 封面地址 ===============
// 说明：返回 Thunderstore API 提供的绝对封面地址。
// 边界：空值或相对地址返回空字符串，不再拼接本项目服务器地址。
  const resolveCoverUrl = (coverUrl?: string): string => {
  const trimmedCoverUrl = (coverUrl || '').trim()
  if (!trimmedCoverUrl) {
    return ''
  }
  if (/^https?:\/\//i.test(trimmedCoverUrl)) {
    return trimmedCoverUrl
  }

  return ''
}

  // =============== 游戏与前置框架检查 ===============
// 说明：沿用游戏设置页保存的游戏目录，目录有效时同步刷新 BepInEx 状态与本地安装标记。
// 边界：目录读取失败或已失效时按不可用处理，避免在错误目录下继续安装。
  const refreshGamePathAvailability = async (): Promise<void> => {
  isCheckingGamePath.value = true
  try {
    await loadGameDirectory()
    canOpenModPage.value = Boolean(gameDirectory.value)
    if (canOpenModPage.value) {
      await refreshBepInExAvailability()
      await syncInstalledPackageKeys()
    } else {
      isBepInExInstalled.value = false
      bepInExVersion.value = ''
    }
  } catch {
    canOpenModPage.value = false
    isBepInExInstalled.value = false
    bepInExVersion.value = ''
  } finally {
    isCheckingGamePath.value = false
    if (activeMarketTab.value === 'thunderstore' && packageList.value.length === 0 && !isLoadingPackages.value) {
      await refreshPackages(false)
    }
  }
}

  const refreshBepInExAvailability = async (): Promise<void> => {
  const dir = gameDirectory.value
  checkedBepInExGameDir = ''
  isCheckingBepInEx.value = true
  try {
    const status = await getBepInExStatus()
    if (!isSameGameDirectory(dir, gameDirectory.value) || !isSameGameDirectory(dir, status.gameDir)) {
      throw new Error('游戏目录已变化')
    }
    checkedBepInExGameDir = status.gameDir
    isBepInExInstalled.value = status.installed
    bepInExVersion.value = status.installedVersion
  } catch {
    isBepInExInstalled.value = false
    bepInExVersion.value = ''
  } finally {
    isCheckingBepInEx.value = false
  }
}

  // =============== 社区论坛模组定位 ===============
  // 说明：当用户从社区论坛模组卡跳转至模组市场时，按 namespace/packageName 和可选版本号解析并直接打开对应详情弹窗。
  const applyPendingForumModTarget = async (): Promise<void> => {
  const target = consumePendingForumModTarget()
  if (!target || !canOpenModPage.value) {
    return
  }
  activeMarketTab.value = 'thunderstore'
  if (selectedSource.value !== 'thunderstore') {
    selectedSource.value = 'thunderstore'
  }
  try {
    const resolved = await ResolveThunderstorePackage(target.namespace, target.packageName, target.version || '')
    if (resolved?.key) {
      resolvedForumPack.value = resolved
      if (!packageList.value.some((pack) => pack.key === resolved.key)) {
        packageList.value = [resolved, ...packageList.value]
      }
      await syncInstalledPackageKeys()
      selectedPackKey.value = resolved.key
      dialogVisible.value = true
      return
    }
  } catch (error) {
    message.warning(`未能直接定位该模组版本，已改为按包名搜索：${formatErrorMessage(error)}`)
  }
  searchKeyword.value = target.packageName || target.namespace
  await refreshPackages(false)
}

  // 首次挂载可能同时触发 KeepAlive 激活，两者复用正在执行的恢复。
  let activation: Promise<void> | undefined
  const refreshActiveMarket = (): Promise<void> => {
    return activation ??= (async () => {
      await restoreInstallProgressSnapshots()
      if (!active.value) return
      await refreshGamePathAvailability()
      if (!active.value) return
      await applyPendingForumModTarget()
      await nextTick()
      if (active.value) observeLoadMoreTarget()
    })().finally(() => { activation = undefined })
  }
  onMounted(refreshActiveMarket)
  onActivated(refreshActiveMarket)
  watch(pendingForumModTarget, (target) => {
  if (target && canOpenModPage.value) {
    void applyPendingForumModTarget()
  }
})
  onBeforeUnmount(() => {
  packageQuerySeq += 1
  loadMoreObserver?.disconnect()
  if (searchRefreshTimer !== undefined) {
    window.clearTimeout(searchRefreshTimer)
    searchRefreshTimer = undefined
  }
})

  onDeactivated(() => { loadMoreObserver?.disconnect() })
  watch(searchKeyword, value => { community.keyword.value = value; scheduleSearchRefresh() })
  watch(sortBy, value => { community.sortBy.value = value })
  watch([selectedModCategoryId, sortBy, activeMarketTab], () => {
    if (activeMarketTab.value === 'thunderstore') void refreshPackages(false)
  })
  watch([modMetaMap, modCategories], () => {
    if (active.value && activeMarketTab.value === 'thunderstore' &&
      (sortBy.value === 'likes' || selectedModCategoryId.value)) void refreshPackages(false)
  })
  watch(marketUnsupported, unavailable => {
    if (!unavailable) return
    selectedModCategoryId.value = 0
    if (sortBy.value === 'likes') sortBy.value = 'latest'
  })

  return {
    activeMarketTab, modCategories, selectedModCategoryId, sortBy, modMetaMap, modKey,
    modVoteThreshold, modActionKeys, resolveModCategories, toggleModLike, voteModCategories,
    marketUnsupported, modMetaLoading: meta.isFetching, modMetaError: meta.error,
    community, communityMods: community.resources, communityPage: community.page,
    communityPageSize: community.pageSize, communityTotal: community.total, communityLoading: community.loading,
    refreshCommunityMods: community.refresh, importCommunityMod: community.importResource,
    importingCommunityModIds: computed(() => Array.from(community.busy.value)
      .filter(name => name.startsWith('import:')).map(name => Number(name.slice(7)))),
    ...descriptionTranslation,
    router,
    sourceOptions,
    selectedSource,
    searchKeyword,
    dialogVisible,
    isCheckingGamePath,
    isCheckingBepInEx,
    isInstallingBepInEx,
    canOpenModPage,
    isBepInExInstalled,
    packageList,
    installedPackageKeys,
    backedUpPackageKeys,
    installingPackageKeys,
    cancellablePackageKeys,
    hasActiveModOperation: modOperations.busy,
    failedPackageKeys,
    packageProgress,
    packageProgressStatus,
    packageDownloadSpeeds,
    packageFailureMessages,
    packageConflicts,
    hiddenPackageConflicts,
    selectedPack,
    hasLoadedAllPackages,
    canInstallPackages,
    selectedSourceLabel,
    bepinExStatusTitle,
    bepinExStatusDescription,
    packageLoadError,
    isLoadingPackages,
    totalPackages,
    openPack,
    handleUninstall,
    openConflictDialog,
    cancelInstall,
    handleInstall,
    refreshPackages,
    handleSourceChange,
    installBepInExFromModPage,
    resolveCoverUrl,
  }
}
