import {useDialog, useMessage} from 'naive-ui'
import {computed, h, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {isModSourceSwitchCancelled} from './useModSourceSwitch'
import {environment} from '../../../wailsjs/go/models'
import {
  DeleteMecha, DeleteShell, GetMechaPreview, GetShellCode, GetShellPreview,
  ImportMechas, ImportShellFiles, OpenMechaDirectory, OpenShellDirectory,
  QuickImportShell, SelectMechaImportFiles, SelectMechaRootDirectory, SelectShellImportFiles,
} from '../../../wailsjs/go/environment/EnvironmentManagerService'
import {ClipboardSetText, EventsOn} from '../../../wailsjs/runtime/runtime'
import {useAppEvent} from '../useAppEvent'
import {isBackedUpPackage, localBackupHint, refreshModResources} from '../../services/installed-mod-repository'
import {marketRepository} from '../../services/market'
import {
  batchDeleteEnvironmentBlueprints,
  batchDeleteEnvironmentMods,
  batchDeleteEnvironmentSaves,
  confirmEnvironmentBlueprintMigration,
  createEnvironmentBlueprintFolder,
  deleteEnvironmentBlueprintItem,
  deleteEnvironmentMod,
  deleteEnvironmentSave,
  disableEnvironmentBlueprint,
  disableEnvironmentMod,
  enableEnvironmentBlueprint,
  enableEnvironmentMod,
  exportEnvironmentBlueprint,
  exportEnvironmentSave,
  getEnvironmentBlueprintDetail,
  getEnvironmentModDetail,
  getEnvironmentOverview,
  inspectModPackage,
  checkModDependencies,
  importEnvironmentBlueprintFiles,
  importEnvironmentMod,
  importEnvironmentSaves,
  listEnvironmentBlueprints,
  listEnvironmentMods,
  listEnvironmentSaves,
  modDependencyLabel,
  moveEnvironmentBlueprintItem,
  openEnvironmentBlueprintLibraryDir,
  openEnvironmentBlueprintRealDir,
  openEnvironmentModLibraryDir,
  openEnvironmentModRealDir,
  openEnvironmentSaveLibraryDir,
  openEnvironmentSaveRealDir,
  previewEnvironmentInitialSync,
  quickImportEnvironmentBlueprint,
  recoverEnvironmentInterruptedOperations,
  refreshEnvironmentManagedState,
  refreshEnvironmentSaves,
  renameEnvironmentBlueprintItem,
  renameEnvironmentSave,
  restoreEnvironmentGameFromClientMirror,
  runEnvironmentInitialSync,
  selectEnvironmentBlueprintImportFiles,
  selectEnvironmentBlueprintRootDirectory,
  selectEnvironmentExportDirectory,
  selectEnvironmentModImportDirectory,
  selectEnvironmentModImportPaths,
  selectEnvironmentSaveImportFiles,
  selectEnvironmentSaveRootDirectory,
  setEnvironmentRootDirectory,
  unlinkEnvironmentSyncRecord,
  updateEnvironmentClientMirrorFromGame,
} from '../../pages/services/dysonSphere/environment'

export type EnvironmentTabId = 'mods' | 'blueprints' | 'saves' | 'mechas' | 'shells'

// =============== 环境页状态 ===============
// 说明：集中维护环境页三标签、搜索词、目录导航、加载态和 Wails 查询结果。
// 边界：写入操作只在后端真实成功后刷新状态；失败会保留当前列表并向调用弹窗抛出错误。
export function useEnvironmentState() {
  const message = useMessage()
  const dialog = useDialog()
  const activeTab = ref<EnvironmentTabId>('mods')
  const overview = ref<environment.EnvironmentOverview | null>(null)
  const mods = ref<environment.EnvironmentModItem[]>([])
  const selectedModDetail = ref<environment.EnvironmentModDetail | null>(null)

  // =============== 模组包校验桥接 ===============
  // 说明：供视觉层在选择包或查看依赖时复用后端只读检查。
  const inspectSelectedModPackage = inspectModPackage
  const checkSelectedModDependencies = checkModDependencies
  const selectedBlueprintDetail = ref<environment.EnvironmentBlueprintDetail | null>(null)
  const loadingBlueprintItem = ref<environment.EnvironmentBlueprintItem | null>(null)
  // 关闭/失活后使晚到的详情请求失效，避免后台缓存页误弹或覆盖已关闭的详情窗口。
  let blueprintDetailVersion = 0
  const blueprintPage = ref<environment.EnvironmentBlueprintPage | null>(null)
  const saves = ref<environment.EnvironmentSaveItem[]>([])
  const modSearch = ref('')
  const blueprintSearch = ref('')
  const saveSearch = ref('')
  const mechaSearch = ref('')
  const shellSearch = ref('')
  // 机甲与球壳使用设备查询，登录切换不清除本地条目，市场导入会同步失效。
  const mechaList = marketRepository.mechas.use(() => mechaSearch.value.trim(), () => activeTab.value === 'mechas')
  const shellList = marketRepository.shells.use(() => shellSearch.value.trim(), () => activeTab.value === 'shells')
  const mechas = computed(() => mechaList.data.value ?? [])
  const shells = computed(() => shellList.data.value ?? [])
  const isLoadingMechas = mechaList.isFetching
  const isLoadingShells = shellList.isFetching
  watch(mechaList.error, error => { if (error) message.error(`读取机甲目录失败：${formatEnvironmentError(error)}`) })
  watch(shellList.error, error => { if (error) message.error(`读取球壳库失败：${formatEnvironmentError(error)}`) })
  const currentBlueprintParentId = ref('')
  const isLoadingOverview = ref(false)
  const isLoadingMods = ref(false)
  const isLoadingModDetail = ref(false)
  const isLoadingBlueprintDetail = ref(false)
  const isLoadingBlueprints = ref(false)
  const isLoadingSaves = ref(false)
  const initialSyncPreview = ref<environment.EnvironmentInitialSyncPreview | null>(null)
  const operatingEnvResourceIds = ref<string[]>([])
  const isBatchDeleting = ref(false)
  const isRunningInitialSync = ref(false)
  const isRefreshingManagedState = ref(false)
  const managedStateSummary = ref<environment.EnvironmentManagedStateSummary | null>(null)
  const recoverySummary = ref<environment.EnvironmentRecoverySummary | null>(null)
  const isSelectingEnvironmentRoot = ref(false)

  const localBackupIds = computed(() => new Set(mods.value.filter(isBackedUpPackage).map(mod => mod.id)))
  const enabledModCount = computed(() => mods.value.filter(item => item.state === 'enabled' && !isBackedUpPackage(item)).length)
  const disabledModCount = computed(() => mods.value.filter(item => item.state === 'disabled' && !isBackedUpPackage(item)).length)
  // 说明：取后端整库统计，与 totalBlueprints 同口径；不能按当前目录 items 计数，否则分子只含当前文件夹
  const enabledBlueprintCount = computed(() => blueprintPage.value?.enabledBlueprints ?? 0)
  const saveCount = computed(() => saves.value.length)
  const hasInitialSyncCandidates = computed(() => {
    const preview = initialSyncPreview.value ?? overview.value?.initialSync
    return Boolean(preview && (preview.mods > 0 || preview.blueprints > 0 || preview.saves > 0))
  })

  // =============== 数据加载 ===============
  // 说明：按页面标签拆分加载流程，刷新概览不会强制覆盖当前蓝图目录位置。
  // 边界：单个标签加载失败只提示错误，不清空其它标签已经可用的数据。
  const loadOverview = async (): Promise<void> => {
    isLoadingOverview.value = true
    try {
      overview.value = await getEnvironmentOverview()
      initialSyncPreview.value = overview.value.initialSync
    } catch (error) {
      message.error(`读取环境概览失败：${formatEnvironmentError(error)}`)
    } finally {
      isLoadingOverview.value = false
    }
  }

  // 同一页面激活期间共用恢复请求，只由仍有效的调用处理结果和提示。
  let recoveryRead: ReturnType<typeof recoverEnvironmentInterruptedOperations> | undefined
  let handledRecovery: typeof recoveryRead
  const recoverInterruptedOperations = async (isCurrent: () => boolean = () => true): Promise<void> => {
    const read = recoveryRead ??= recoverEnvironmentInterruptedOperations().finally(() => { recoveryRead = undefined })
    const shouldHandle = (): boolean => {
      if (!isCurrent() || handledRecovery === read) return false
      handledRecovery = read
      return true
    }
    try {
      const summary = await read
      if (!shouldHandle()) return
      recoverySummary.value = summary
      if (summary.recoveredOperations > 0) {
        message.success(`已恢复 ${summary.recoveredOperations} 个未完成的环境操作。`)
      }
      if (summary.failedOperations > 0) {
        message.warning(`有 ${summary.failedOperations} 个环境操作恢复失败，请复核状态。`)
      }
      if (summary.managedState) {
        managedStateSummary.value = summary.managedState
      }
    } catch (error) {
      if (shouldHandle()) message.error(`恢复环境操作失败：${formatEnvironmentError(error)}`)
    }
  }

  // 来源切换可能与搜索、页面激活并发，只接受最新一次读取。
  let modRead = 0
  const loadMods = async (silent = false): Promise<void> => {
    const current = ++modRead
    const query = modSearch.value.trim()
    isLoadingMods.value = !silent
    try {
      const items = (await listEnvironmentMods(query)) ?? []
      if (current === modRead && query === modSearch.value.trim()) mods.value = items
    } catch (error) {
      if (current === modRead && query === modSearch.value.trim() && !silent) {
        message.error(`读取模组资源库失败：${formatEnvironmentError(error)}`)
      }
    } finally {
      if (current === modRead) isLoadingMods.value = false
    }
  }

  useAppEvent('mod:resources:after', async source => {
    if (source !== 'library') await loadMods(true)
  })

  let modDetailVersion = 0
  const loadModDetail = async (itemId: string): Promise<void> => {
    const version = ++modDetailVersion
    isLoadingModDetail.value = true
    try {
      const detail = await getEnvironmentModDetail(itemId)
      if (version === modDetailVersion) selectedModDetail.value = detail
    } catch (error) {
      if (version === modDetailVersion) message.error(`读取模组详情失败：${formatEnvironmentError(error)}`)
    } finally {
      if (version === modDetailVersion) isLoadingModDetail.value = false
    }
  }

  const closeModDetail = (): void => {
    modDetailVersion++
    isLoadingModDetail.value = false
    selectedModDetail.value = null
  }

  const loadBlueprintDetail = async (itemId: string, item?: environment.EnvironmentBlueprintItem): Promise<void> => {
    const version = ++blueprintDetailVersion
    selectedBlueprintDetail.value = null
    loadingBlueprintItem.value = item ?? null
    isLoadingBlueprintDetail.value = true
    try {
      const detail = await getEnvironmentBlueprintDetail(itemId)
      if (version === blueprintDetailVersion) selectedBlueprintDetail.value = detail
    } catch (error) {
      if (version === blueprintDetailVersion) message.error(`读取蓝图详情失败：${formatEnvironmentError(error)}`)
    } finally {
      if (version === blueprintDetailVersion) {
        isLoadingBlueprintDetail.value = false
        loadingBlueprintItem.value = null
      }
    }
  }

  const closeBlueprintDetail = (): void => {
    blueprintDetailVersion++
    isLoadingBlueprintDetail.value = false
    loadingBlueprintItem.value = null
    selectedBlueprintDetail.value = null
  }

  const loadBlueprints = async (): Promise<void> => {
    isLoadingBlueprints.value = true
    try {
      blueprintPage.value = await listEnvironmentBlueprints(
        currentBlueprintParentId.value,
        blueprintSearch.value.trim(),
      )
    } catch (error) {
      message.error(`读取蓝图资源库失败：${formatEnvironmentError(error)}`)
    } finally {
      isLoadingBlueprints.value = false
    }
  }

  const loadSaves = async (): Promise<void> => {
    isLoadingSaves.value = true
    try {
      saves.value = await listEnvironmentSaves(saveSearch.value.trim())
    } catch (error) {
      message.error(`读取存档目录失败：${formatEnvironmentError(error)}`)
    } finally {
      isLoadingSaves.value = false
    }
  }

  const loadMechas = async (): Promise<void> => { await mechaList.refetch() }
  const loadShells = async (): Promise<void> => { await shellList.refetch() }

  const refreshActiveTab = async (): Promise<void> => {
    await loadOverview()
    if (activeTab.value === 'mods') {
      await loadMods()
      return
    }
    if (activeTab.value === 'blueprints') {
      await loadBlueprints()
      return
    }
    if (activeTab.value === 'mechas') return loadMechas()
    if (activeTab.value === 'shells') return loadShells()
    await loadSaves()
  }

  // 同步已经返回结果，列表回读异常只提示刷新问题，保留本次纳管和复核结果。
  const refreshActiveTabAfterSync = async (): Promise<void> => {
    try {
      await refreshActiveTab()
    } catch (error) {
      if (error instanceof Error && error.name === 'AbortError') return
      message.error(`刷新环境资源列表失败：${formatEnvironmentError(error).trim() || '未知错误'}`)
    }
  }

  // =============== 蓝图目录导航 ===============
  // 说明：按后端节点 ID 进入文件夹或面包屑目录，保持搜索条件不变。
  // 边界：文件夹不存在时后端会返回空列表，前端不自行猜路径。
  const enterBlueprintFolder = async (folderId: string): Promise<void> => {
    currentBlueprintParentId.value = folderId
    await loadBlueprints()
  }

  const backToBlueprintRoot = async (): Promise<void> => {
    currentBlueprintParentId.value = ''
    await loadBlueprints()
  }

  // =============== 目录与预览操作 ===============
  // 说明：暴露打开目录、同步预览和根目录手动兜底等环境级操作。
  // 边界：打开目录失败时保留当前页面状态，并提示用户配置路径。
  const refreshInitialSyncPreview = async (kind: string = 'all'): Promise<void> => {
    try {
      initialSyncPreview.value = await previewEnvironmentInitialSync(kind)
    } catch (error) {
      message.error(`同步预览失败：${formatEnvironmentError(error)}`)
    }
  }

  const openModLibraryDir = async (): Promise<void> => {
    try {
      await openEnvironmentModLibraryDir()
    } catch (error) {
      message.error(`打开模组资源库目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const openModRealDir = async (): Promise<void> => {
    try {
      await openEnvironmentModRealDir()
    } catch (error) {
      message.error(`打开模组真实资源目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const openBlueprintLibraryDir = async (): Promise<void> => {
    try {
      await openEnvironmentBlueprintLibraryDir()
    } catch (error) {
      message.error(`打开蓝图资源库目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const openBlueprintRealDir = async (): Promise<void> => {
    try {
      await openEnvironmentBlueprintRealDir()
    } catch (error) {
      message.error(`打开蓝图真实资源目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const openSaveLibraryDir = async (): Promise<void> => {
    try {
      await openEnvironmentSaveLibraryDir()
    } catch (error) {
      message.error(`打开存档资源库目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const openSaveDir = async (): Promise<void> => {
    try {
      await openEnvironmentSaveRealDir()
    } catch (error) {
      message.error(`打开存档真实资源目录失败：${formatEnvironmentError(error)}`)
    }
  }

  const refreshSaveList = async (): Promise<void> => {
    isLoadingSaves.value = true
    try {
      saves.value = saveSearch.value.trim()
        ? await listEnvironmentSaves(saveSearch.value.trim())
        : await refreshEnvironmentSaves()
    } catch (error) {
      message.error(`同步存档失败：${formatEnvironmentError(error)}`)
    } finally {
      isLoadingSaves.value = false
    }
  }

  const refreshManagedState = async (
    kind: string = 'all',
    showToast = true,
    reportError: (reason: string) => void = reason => { message.error(`同步状态失败：${reason}`) },
  ): Promise<environment.EnvironmentManagedStateSummary | null> => {
    if (isRefreshingManagedState.value) {
      return null
    }
    isRefreshingManagedState.value = true
    try {
      const summary = await refreshEnvironmentManagedState(kind)
      managedStateSummary.value = summary
      if (showToast) {
        if (summary.changedItems > 0) {
          message.warning(`同步完成：${summary.changedItems} 个资源状态变化，${summary.conflictItems} 个冲突。`)
        } else {
          message.success(`同步完成：${summary.checkedItems} 个资源状态一致。`)
        }
      }
      await refreshActiveTabAfterSync()
      return summary
    } catch (error) {
      reportError(formatEnvironmentError(error).trim() || '未知错误')
      return null
    } finally {
      isRefreshingManagedState.value = false
    }
  }

  const syncEnvironmentResources = async (kind: 'mod' | 'blueprint' | 'save' | 'mecha' | 'shell'): Promise<void> => {
    if (kind === 'mecha' || kind === 'shell') {
      await Promise.all([kind === 'mecha' ? loadMechas() : loadShells(), loadOverview()])
      return
    }
    if (kind === 'save') {
      await refreshSaveList()
      return
    }
    if (isRunningInitialSync.value || isRefreshingManagedState.value) {
      return
    }
    const initialResult = await runInitialSyncInternal(kind)
    if (!initialResult) {
      return
    }
    const failures = initialResult.failures ?? []
    let stateError: string | undefined
    const captureStateError = failures.length ? (reason: string) => { stateError = reason } : undefined
    const stateSummary = await refreshManagedState(kind, false, captureStateError)
    if (!stateSummary) await refreshActiveTabAfterSync()
    const syncedCount = kind === 'mod'
      ? initialResult.syncedMods
      : initialResult.syncedBlueprints
    if (failures.length) {
      showSyncIssues(failures, syncedCount, stateError)
      return
    }
    if (!stateSummary) {
      return
    }
    if (kind === 'mod' && syncedCount === 0 && stateSummary.checkedItems === 0 &&
      stateSummary.changedItems === 0 && stateSummary.conflictItems === 0) {
      const modRoot = initialResult.overview.modRoot
      if (modRoot?.exists && modRoot.path?.trim() && !modRoot.needConfirm) {
        message.info('未发现可纳管的本机模组。仅有残留配置的目录会保留原样。')
      } else {
        message.info('未找到可用的本机模组目录。')
      }
      return
    }
    if (stateSummary.changedItems > 0) {
      message.warning(`同步完成：已纳管 ${syncedCount} 个资源，${stateSummary.changedItems} 个状态变化，${stateSummary.conflictItems} 个冲突。`)
      return
    }
    message.success(`同步完成：已纳管 ${syncedCount} 个资源，${stateSummary.checkedItems} 个资源状态一致。`)
  }

  const selectAndSetEnvironmentRootDirectory = async (kind: 'blueprint' | 'save' | 'mecha'): Promise<void> => {
    if (isSelectingEnvironmentRoot.value) {
      return
    }
    isSelectingEnvironmentRoot.value = true
    try {
      const selection = await ({blueprint: selectEnvironmentBlueprintRootDirectory,
        save: selectEnvironmentSaveRootDirectory, mecha: SelectMechaRootDirectory})[kind]()
      if (selection.canceled || selection.paths.length === 0) {
        return
      }
      const result = await setEnvironmentRootDirectory(kind, selection.paths[0])
      overview.value = result.overview
      initialSyncPreview.value = result.overview.initialSync
      message.success(`${{blueprint: '蓝图', save: '存档', mecha: '机甲'}[kind]}目录已保存。`)
      if (kind === 'blueprint') {
        await loadBlueprints()
      } else if (kind === 'mecha') {
        await Promise.all([marketRepository.mechas.refresh(), marketRepository.candidates.refresh('mecha')])
      } else {
        await loadSaves()
      }
    } catch (error) {
      message.error(`保存环境目录失败：${formatEnvironmentError(error)}`)
    } finally {
      isSelectingEnvironmentRoot.value = false
    }
  }

  // =============== 写入类资源操作 ===============
  // 说明：调用后端真实同步、禁用、重命名和首次纳管接口，并在成功后刷新对应视图。
  // 边界：不做前端伪成功；后端报错时保留原列表状态并显示错误。
  const reportAndThrowEnvironmentError = (messagePrefix: string, error: unknown): never => {
    message.error(`${messagePrefix}：${formatEnvironmentError(error)}`)
    throw markEnvironmentErrorReported(error)
  }

  const withEnvResourceOperation = async (resourceId: string, action: () => Promise<void>): Promise<void> => {
    if (operatingEnvResourceIds.value.includes(resourceId)) {
      return
    }
    operatingEnvResourceIds.value = [...operatingEnvResourceIds.value, resourceId]
    try {
      await action()
    } finally {
      operatingEnvResourceIds.value = operatingEnvResourceIds.value.filter((id) => id !== resourceId)
    }
  }

  // =============== 机甲皮肤与球壳 ===============
  // 说明：写入由环境服务登记，成功后同步当前搜索结果、概览和市场快选候选。
  async function changeAsset(kind: 'mecha' | 'shell', id: string,
    action: () => Promise<environment.EnvironmentOperationResult>): Promise<void> {
    await withEnvResourceOperation(id, async () => {
      try {
        const result = await action()
        const list = kind === 'mecha' ? marketRepository.mechas : marketRepository.shells
        await Promise.all([list.refresh(), marketRepository.candidates.refresh(kind), loadOverview()])
        if (kind === 'mecha' && activeTab.value !== 'mechas') await loadMechas()
        if (kind === 'shell' && activeTab.value !== 'shells') await loadShells()
        message.success(result.message)
      } catch (error) {
        reportAndThrowEnvironmentError(kind === 'mecha' ? '机甲操作失败' : '球壳操作失败', error)
      }
    })
  }
  const importMechas = (paths: string[]): Promise<void> =>
    changeAsset('mecha', 'import:mecha', () => ImportMechas(paths))
  const importShellFiles = (paths: string[]): Promise<void> =>
    changeAsset('shell', 'import:shell', () => ImportShellFiles(paths))
  const quickImportShell = (name: string, code: string): Promise<void> =>
    changeAsset('shell', 'import:shell', () => QuickImportShell(name, code))
  const deleteMecha = (id: string): Promise<void> => changeAsset('mecha', id, () => DeleteMecha(id))
  const deleteShell = (id: string): Promise<void> => changeAsset('shell', id, () => DeleteShell(id))

  async function selectAssetFiles(kind: 'mecha' | 'shell'): Promise<void> {
    try {
      const selection = await (kind === 'mecha' ? SelectMechaImportFiles() : SelectShellImportFiles())
      if (!selection.canceled && selection.paths.length) {
        await (kind === 'mecha' ? importMechas(selection.paths) : importShellFiles(selection.paths))
      }
    } catch (error) {
      if (!isEnvironmentErrorReported(error)) message.error(`选择资源文件失败：${formatEnvironmentError(error)}`)
    }
  }
  const selectAndImportMechas = (): Promise<void> => selectAssetFiles('mecha')
  const selectAndImportShellFiles = (): Promise<void> => selectAssetFiles('shell')
  const getShellCode = (id: string): Promise<string> => GetShellCode(id)
  // 详情按需读取，不缓存体素或整球结构。调用方传入列表编号，解析错误交给预览窗口展示。
  const getMechaPreview = (id: string): Promise<environment.MechaPreviewDetail> => GetMechaPreview(id)
  const getShellPreview = (id: string): Promise<environment.ShellPreviewDetail> => GetShellPreview(id)
  async function copyShellCode(id: string): Promise<void> {
    try {
      if (!await ClipboardSetText(await getShellCode(id))) throw new Error('无法写入剪贴板')
      message.success('球壳编码已复制')
    } catch (error) { message.error(`复制球壳编码失败：${formatEnvironmentError(error)}`) }
  }
  async function openMechaDirectory(): Promise<void> {
    try { await OpenMechaDirectory(); await loadOverview() }
    catch (error) { message.error(`打开机甲目录失败：${formatEnvironmentError(error)}`) }
  }
  async function openShellDirectory(): Promise<void> {
    try { await OpenShellDirectory() }
    catch (error) { message.error(`打开球壳目录失败：${formatEnvironmentError(error)}`) }
  }

  // =============== 同步结果反馈 ===============
  // 说明：工具栏和蓝图空态共用结果弹窗，逐项保留后端返回的名称与原因。
  // 边界：已纳管时，明细可能包含收尾问题；计数按提示条数展示。
  const showSyncIssues = (details: readonly string[], syncedCount?: number, stateError?: string): void => {
    const hasSyncedResources = syncedCount !== undefined && syncedCount > 0
    const showDialog = hasSyncedResources ? dialog.warning : dialog.error
    const title = hasSyncedResources ? '同步结果需注意' : '同步本机内容失败'
    showDialog({
      ...{'aria-label': title, 'aria-modal': 'true'},
      title,
      style: {width: 'min(460px, calc(100vw - 32px))'},
      content: () => h('div', {class: 'space-y-2'}, [
        syncedCount === undefined ? null : h('p', hasSyncedResources
          ? `已纳管 ${syncedCount} 个资源，有 ${details.length} 条提示。`
          : `已纳管 ${syncedCount} 个资源，${details.length} 个失败。`),
        h('div', {class: 'max-h-[40vh] space-y-2 overflow-y-auto whitespace-pre-wrap [overflow-wrap:anywhere]'}, [
          h('ul', {class: 'list-disc space-y-1 pl-5'}, details.map(detail =>
            h('li', detail?.trim() || '后端未返回详情。'),
          )),
          stateError ? h('p', `同步状态失败：${stateError}`) : null,
        ]),
      ]),
      positiveText: '知道了',
    })
  }

  // 说明：直接纳管的入口在这里回读列表，合并同步的入口在状态复核后统一回读。
  const runInitialSyncInternal = async (kind: string, refreshView = false): Promise<environment.EnvironmentInitialSyncResult | null> => {
    if (isRunningInitialSync.value) {
      return null
    }
    isRunningInitialSync.value = true
    try {
      const result = await runEnvironmentInitialSync(kind)
      overview.value = result.overview
      initialSyncPreview.value = result.overview.initialSync
      if (refreshView) await refreshActiveTabAfterSync()
      return result
    } catch (error) {
      if (error instanceof Error && error.name === 'AbortError') return null
      showSyncIssues([formatEnvironmentError(error)])
      return null
    } finally {
      isRunningInitialSync.value = false
    }
  }

  // 说明：蓝图空列表的一键同步只执行纳管，按返回结果择一提示。
  const runInitialSync = async (kind: string = 'all'): Promise<void> => {
    const result = await runInitialSyncInternal(kind, true)
    if (!result) return
    const {syncedMods, syncedBlueprints, indexedSaves, failures} = result
    if (failures?.length) {
      showSyncIssues(failures, syncedMods + syncedBlueprints + indexedSaves)
      return
    }
    message.success(`已纳管 ${syncedMods} 个模组、${syncedBlueprints} 个蓝图，索引 ${indexedSaves} 个存档。`)
  }

  // =============== 操作后列表同步 ===============
  // 说明：后端写入接口返回的列表均为无筛选全量数据；当搜索词非空时按当前搜索词回源重查，避免覆盖用户的筛选结果。
  // 边界：移动或迁移蓝图变更当前目录时，需先同步 currentBlueprintParentId 再按当前搜索词刷新。
  const applyModsAfterMutation = async (nextMods?: environment.EnvironmentModItem[]): Promise<void> => {
    if (modSearch.value.trim() || !nextMods) {
      await loadMods()
    } else {
      modRead++
      isLoadingMods.value = false
      mods.value = nextMods
    }
    await refreshModResources('library')
  }

  const applyBlueprintsAfterMutation = async (
    nextPage?: environment.EnvironmentBlueprintPage,
    syncParentId = false,
  ): Promise<void> => {
    if (syncParentId && nextPage) {
      currentBlueprintParentId.value = nextPage.parentId
    }
    if (blueprintSearch.value.trim()) {
      await loadBlueprints()
    } else if (nextPage) {
      blueprintPage.value = nextPage
    } else {
      await loadBlueprints()
    }
  }

  const applySavesAfterMutation = async (nextSaves?: environment.EnvironmentSaveItem[]): Promise<void> => {
    if (saveSearch.value.trim()) {
      await loadSaves()
    } else if (nextSaves) {
      saves.value = nextSaves
    } else {
      await loadSaves()
    }
  }

  // 说明：只在启用前检查声明过的依赖，逐项标明风险。检测不可用时允许用户自行决定，不自动下载。
  const confirmModDependencies = async (mod: environment.EnvironmentModItem): Promise<boolean> => {
    const required = mod.modPackage?.bepinexRequired?.trim() || ''
    const deps = (mod.modPackage?.dependencies ?? []).map(dep => dep.trim()).filter(Boolean)
    if (!required && !deps.length) return true
    const warnings = new Map<string, string[]>()
    try {
      const report = await checkModDependencies(required, deps)
      if (required && !report.bepinexInstalled) warnings.set('未检测到框架', [required])
      for (const item of report.items ?? []) {
        if (item.status === 'installed') continue
        const label = modDependencyLabel(item.status)
        const names = warnings.get(label) ?? []
        names.push(item.raw || item.name)
        warnings.set(label, names)
      }
    } catch {
      warnings.set('未能核实', deps.length ? deps : [required])
    }
    if (!warnings.size) return true
    return new Promise(resolve => {
      dialog.warning({
        ...{'aria-label': '检查模组前置依赖', 'aria-modal': 'true'},
        title: '检查模组前置依赖',
        style: {width: 'min(460px, calc(100vw - 32px))'},
        content: () => h('div', {class: 'space-y-3 [overflow-wrap:anywhere]'}, [
          h('p', `「${mod.name}」可能无法正常加载。`),
          h('dl', {class: 'grid max-h-[40vh] grid-cols-[auto_1fr] gap-x-4 gap-y-2 overflow-y-auto border-y border-[var(--ds-border-default)] py-3 text-xs'},
            [...warnings].flatMap(([label, names]) => [
              h('dt', {class: 'text-[var(--ds-warning)]'}, label),
              h('dd', {class: 'min-w-0 font-mono'}, names.map(name => h('div', name))),
            ])),
          h('p', '继续启用不会自动下载依赖。'),
        ]),
        positiveText: '继续启用',
        negativeText: '暂不启用',
        onPositiveClick: () => resolve(true),
        onAfterLeave: () => resolve(false),
      })
    })
  }

  const toggleMod = async (mod: environment.EnvironmentModItem, disable = false): Promise<void> => {
    await withEnvResourceOperation(mod.id, async () => {
      try {
        // 市场占用时应请求启用本机副本，是否需要切换和备份由后端根据实际文件确认。
        const disabling = disable || (mod.state === 'enabled' && !mod.installerManaged)
        if (!disabling && overview.value && !overview.value.modRoot.path) {
          message.warning('请先在游戏设置中配置游戏目录，再启用模组。')
          return
        }
        if (!disabling && !(await confirmModDependencies(mod))) return
        // 依赖确认期间安装器也可能切换来源，提交前核对最新列表。
        const current = mods.value.find(item => item.id === mod.id)
        if (isBackedUpPackage(mod) || isBackedUpPackage(current)) {
          message.info(localBackupHint)
          return
        }
        if (!current || current.state !== mod.state || current.installerManaged !== mod.installerManaged) {
          message.info('模组状态已刷新，请重新选择操作。')
          return
        }
        const result = disabling
          ? await disableEnvironmentMod(mod.id)
          : await enableEnvironmentMod(mod.id)
        message.success(result.message)
        await Promise.all([applyEnvironmentOperationResult(result, 'mod'), loadOverview()])
      } catch (error) {
        if (isModSourceSwitchCancelled(error)) {
          message.info('已保留原来的模组来源')
          return
        }
        message.error(`模组操作失败：${formatEnvironmentError(error)}`)
        throw error
      }
    })
  }

  const importMod = async (paths: string[]): Promise<void> => {
    try {
      const result = await importEnvironmentMod(paths)
      await applyModsAfterMutation(result.mods)
      message.success(result.message)
      await loadOverview()
    } catch (error) {
      reportAndThrowEnvironmentError('导入模组失败', error)
    }
  }

  const selectAndImportModFiles = async (): Promise<void> => {
    try {
      const selection = await selectEnvironmentModImportPaths()
      if (selection.canceled || selection.paths.length === 0) {
        return
      }
      await importMod(selection.paths)
    } catch (error) {
      if (!isEnvironmentErrorReported(error)) {
        message.error(`选择模组文件失败：${formatEnvironmentError(error)}`)
      }
    }
  }

  const selectAndImportModDirectory = async (): Promise<void> => {
    try {
      const selection = await selectEnvironmentModImportDirectory()
      if (selection.canceled || selection.paths.length === 0) {
        return
      }
      await importMod(selection.paths)
    } catch (error) {
      if (!isEnvironmentErrorReported(error)) {
        message.error(`选择模组目录失败：${formatEnvironmentError(error)}`)
      }
    }
  }

  const deleteMod = async (mod: environment.EnvironmentModItem): Promise<void> => {
    await withEnvResourceOperation(mod.id, async () => {
      try {
        if (isBackedUpPackage(mod) || localBackupIds.value.has(mod.id)) {
          message.info(localBackupHint)
          return
        }
        const result = await deleteEnvironmentMod(mod.id)
        // 删除已提交。列表回读暂不可用时也先移除已删除项，并使旧请求的结果失效。
        modRead++
        isLoadingMods.value = false
        mods.value = mods.value.filter(item => item.id !== mod.id)
        try {
          await applyModsAfterMutation(result.mods)
        } catch (error) {
          message.warning(`已删除模组，刷新资源列表失败：${formatEnvironmentError(error)}`)
        }
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('删除模组失败', error)
      }
    })
  }

  const toggleBlueprint = async (blueprint: environment.EnvironmentBlueprintItem): Promise<void> => {
    if (blueprint.type !== 'blueprint') {
      return
    }
    await withEnvResourceOperation(blueprint.id, async () => {
      try {
        const result = blueprint.state === 'enabled'
          ? await disableEnvironmentBlueprint(blueprint.id)
          : await enableEnvironmentBlueprint(blueprint.id)
        await applyBlueprintsAfterMutation(result.blueprintPage)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        message.error(`蓝图操作失败：${formatEnvironmentError(error)}`)
        throw error
      }
    })
  }

  const createBlueprintFolder = async (name = '新建文件夹'): Promise<void> => {
    try {
      const result = await createEnvironmentBlueprintFolder(currentBlueprintParentId.value, name)
      await applyBlueprintsAfterMutation(result.blueprintPage)
      message.success(result.message)
      await loadOverview()
    } catch (error) {
      reportAndThrowEnvironmentError('创建蓝图文件夹失败', error)
    }
  }

  const importBlueprintFiles = async (paths: string[]): Promise<void> => {
    try {
      const result = await importEnvironmentBlueprintFiles(currentBlueprintParentId.value, paths)
      await applyBlueprintsAfterMutation(result.blueprintPage)
      message.success(result.message)
      await loadOverview()
    } catch (error) {
      reportAndThrowEnvironmentError('导入蓝图失败', error)
    }
  }

  const selectAndImportBlueprintFiles = async (): Promise<void> => {
    try {
      const selection = await selectEnvironmentBlueprintImportFiles()
      if (selection.canceled || selection.paths.length === 0) {
        return
      }
      await importBlueprintFiles(selection.paths)
    } catch (error) {
      if (!isEnvironmentErrorReported(error)) {
        message.error(`选择蓝图文件失败：${formatEnvironmentError(error)}`)
      }
    }
  }

  const quickImportBlueprint = async (name: string, code: string): Promise<void> => {
    try {
      const result = await quickImportEnvironmentBlueprint(currentBlueprintParentId.value, name, code)
      await applyBlueprintsAfterMutation(result.blueprintPage)
      message.success(result.message)
      await loadOverview()
    } catch (error) {
      reportAndThrowEnvironmentError('快速导入蓝图失败', error)
    }
  }

  const renameBlueprint = async (itemId: string, name: string): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await renameEnvironmentBlueprintItem(itemId, name)
        await applyBlueprintsAfterMutation(result.blueprintPage)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('重命名蓝图失败', error)
      }
    })
  }

  const moveBlueprint = async (itemId: string, targetParentId: string): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await moveEnvironmentBlueprintItem(itemId, targetParentId)
        await applyBlueprintsAfterMutation(result.blueprintPage, true)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('移动蓝图失败', error)
      }
    })
  }

  const confirmBlueprintMigration = async (
    preview: environment.EnvironmentBlueprintMigrationPreview,
  ): Promise<void> => {
    await withEnvResourceOperation(preview.itemId, async () => {
      try {
        const result = await confirmEnvironmentBlueprintMigration(preview)
        await applyBlueprintsAfterMutation(result.blueprintPage, true)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('迁移蓝图失败', error)
      }
    })
  }

  const deleteBlueprint = async (itemId: string): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await deleteEnvironmentBlueprintItem(itemId)
        await applyBlueprintsAfterMutation(result.blueprintPage)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('删除蓝图失败', error)
      }
    })
  }

  const exportBlueprint = async (itemId: string, targetDir: string): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await exportEnvironmentBlueprint(itemId, targetDir)
        message.success(result.message)
      } catch (error) {
        reportAndThrowEnvironmentError('导出蓝图失败', error)
      }
    })
  }

  const selectAndExportBlueprint = async (itemId: string): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const selection = await selectEnvironmentExportDirectory()
        if (selection.canceled || selection.paths.length === 0) {
          return
        }
        const result = await exportEnvironmentBlueprint(itemId, selection.paths[0])
        message.success(result.message)
      } catch (error) {
        reportAndThrowEnvironmentError('导出蓝图失败', error)
      }
    })
  }

  const renameSave = async (saveId: string, name: string): Promise<void> => {
    await withEnvResourceOperation(saveId, async () => {
      try {
        const result = await renameEnvironmentSave(saveId, name)
        await applySavesAfterMutation(result.saves)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('重命名存档失败', error)
      }
    })
  }

  const importSaves = async (paths: string[]): Promise<void> => {
    try {
      const result = await importEnvironmentSaves(paths)
      await applySavesAfterMutation(result.saves)
      message.success(result.message)
      await loadOverview()
    } catch (error) {
      reportAndThrowEnvironmentError('导入存档失败', error)
    }
  }

  const selectAndImportSaves = async (): Promise<void> => {
    try {
      const selection = await selectEnvironmentSaveImportFiles()
      if (selection.canceled || selection.paths.length === 0) {
        return
      }
      await importSaves(selection.paths)
    } catch (error) {
      if (!isEnvironmentErrorReported(error)) {
        message.error(`选择存档文件失败：${formatEnvironmentError(error)}`)
      }
    }
  }

  const exportSave = async (saveId: string, targetDir: string): Promise<void> => {
    await withEnvResourceOperation(saveId, async () => {
      try {
        const result = await exportEnvironmentSave(saveId, targetDir)
        message.success(result.message)
      } catch (error) {
        reportAndThrowEnvironmentError('导出存档失败', error)
      }
    })
  }

  const selectAndExportSave = async (saveId: string): Promise<void> => {
    await withEnvResourceOperation(saveId, async () => {
      try {
        const selection = await selectEnvironmentExportDirectory()
        if (selection.canceled || selection.paths.length === 0) {
          return
        }
        const result = await exportEnvironmentSave(saveId, selection.paths[0])
        message.success(result.message)
      } catch (error) {
        reportAndThrowEnvironmentError('导出存档失败', error)
      }
    })
  }

  const deleteSave = async (saveId: string): Promise<void> => {
    await withEnvResourceOperation(saveId, async () => {
      try {
        const result = await deleteEnvironmentSave(saveId)
        await applySavesAfterMutation(result.saves)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('删除存档失败', error)
      }
    })
  }

  // =============== 批量删除操作 ===============
  // 说明：统一锁定本次涉及的卡片 ID、执行后端批量删除、按搜索态刷新列表并汇报成功/部分失败结果。
  // 边界：不抛出部分失败作为异常，由调用方依据返回的 failures 决定保留哪些失败选中项。
  const runBatchDelete = async (
    targetIds: string[],
    errorPrefix: string,
    executor: () => Promise<environment.EnvironmentBatchDeleteResult>,
    refreshList: (result: environment.EnvironmentBatchDeleteResult) => Promise<void>,
  ): Promise<environment.EnvironmentBatchDeleteResult | null> => {
    const uniqueIds = Array.from(new Set(targetIds.map((id) => id.trim()).filter(Boolean)))
    if (uniqueIds.length === 0 || isBatchDeleting.value) {
      return null
    }
    isBatchDeleting.value = true
    const addedIds = uniqueIds.filter((id) => !operatingEnvResourceIds.value.includes(id))
    if (addedIds.length > 0) {
      operatingEnvResourceIds.value = [...operatingEnvResourceIds.value, ...addedIds]
    }
    try {
      const result = await executor()
      await refreshList(result)
      await loadOverview()
      const firstFailure = result.failedItems?.[0]
      const failureDetail = firstFailure
        ? `（例如“${firstFailure.name || firstFailure.itemId}”：${firstFailure.reason}）`
        : ''
      if (result.failedCount === 0) {
        message.success(result.message)
      } else if (result.deletedCount > 0) {
        message.warning(`${result.message}${failureDetail}`)
      } else {
        message.error(`${result.message}${failureDetail}`)
      }
      return result
    } catch (error) {
      reportAndThrowEnvironmentError(errorPrefix, error)
      return null
    } finally {
      isBatchDeleting.value = false
      if (addedIds.length > 0) {
        const addedSet = new Set(addedIds)
        operatingEnvResourceIds.value = operatingEnvResourceIds.value.filter((id) => !addedSet.has(id))
      }
    }
  }

  const batchDeleteMods = async (
    itemIds: string[],
  ): Promise<environment.EnvironmentBatchDeleteResult | null> => {
    // 确认窗口打开后若有选中项进入备份状态，停止整批提交，避免静默改变已确认的删除范围。
    if (itemIds.some(id => localBackupIds.value.has(id))) {
      message.info(localBackupHint)
      return null
    }
    return runBatchDelete(
      itemIds,
      '批量删除模组失败',
      () => batchDeleteEnvironmentMods(itemIds),
      async (result) => {
        // 以后端返回的失败项保留对应卡片，已提交的删除不会因回读失败而留在列表里。
        const failed = new Set((result.failedItems ?? []).map(item => item.itemId))
        const deleted = new Set(itemIds.map(id => id.trim()).filter(id => id && !failed.has(id)))
        if (deleted.size === result.deletedCount && deleted.size > 0) {
          modRead++
          isLoadingMods.value = false
          mods.value = mods.value.filter(item => !deleted.has(item.id))
        }
        try {
          await applyModsAfterMutation(result.mods)
        } catch (error) {
          message.warning(`刷新模组列表失败：${formatEnvironmentError(error)}`)
        }
      },
    )
  }

  const batchDeleteBlueprints = async (
    itemIds: string[],
  ): Promise<environment.EnvironmentBatchDeleteResult | null> => {
    return runBatchDelete(
      itemIds,
      '批量删除蓝图失败',
      () => batchDeleteEnvironmentBlueprints(currentBlueprintParentId.value, itemIds),
      async (result) => {
        await applyBlueprintsAfterMutation(result.blueprintPage)
      },
    )
  }

  const batchDeleteSaves = async (
    saveIds: string[],
  ): Promise<environment.EnvironmentBatchDeleteResult | null> => {
    return runBatchDelete(
      saveIds,
      '批量删除存档失败',
      () => batchDeleteEnvironmentSaves(saveIds),
      async (result) => {
        await applySavesAfterMutation(result.saves)
      },
    )
  }

  const updateClientMirrorFromGame = async (itemId: string, kind: 'mod' | 'blueprint'): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await updateEnvironmentClientMirrorFromGame(itemId, kind)
        await applyEnvironmentOperationResult(result, kind)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('更新客户端镜像失败', error)
      }
    })
  }

  const restoreGameFromClientMirror = async (itemId: string, kind: 'mod' | 'blueprint'): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await restoreEnvironmentGameFromClientMirror(itemId, kind)
        await applyEnvironmentOperationResult(result, kind)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('恢复游戏侧文件失败', error)
      }
    })
  }

  const unlinkSyncRecord = async (itemId: string, kind: 'mod' | 'blueprint'): Promise<void> => {
    await withEnvResourceOperation(itemId, async () => {
      try {
        const result = await unlinkEnvironmentSyncRecord(itemId, kind)
        await applyEnvironmentOperationResult(result, kind)
        message.success(result.message)
        await loadOverview()
      } catch (error) {
        reportAndThrowEnvironmentError('解除同步记录失败', error)
      }
    })
  }

  const applyEnvironmentOperationResult = async (
    result: environment.EnvironmentOperationResult,
    kind: 'mod' | 'blueprint',
  ): Promise<void> => {
    if (kind === 'mod') {
      if (result.mod) {
        // 单项返回是已提交的状态。即使随后读取全表失败，卡片也能继续使用。
        const item = result.mod
        mods.value = mods.value.map(mod => mod.id === item.id ? item : mod)
      }
      await applyModsAfterMutation(result.mods)
      return
    }
    await applyBlueprintsAfterMutation(result.blueprintPage)
  }

  const notifyReadonlyStage = (action: string): void => {
    message.info(`${action} 将在环境管理后续阶段开放，当前版本先提供真实目录扫描。`)
  }

  const isBusy = computed(() => isLoadingOverview.value || isLoadingMods.value || isLoadingBlueprints.value ||
    isLoadingSaves.value || isLoadingMechas.value || isLoadingShells.value || isBatchDeleting.value ||
    isRunningInitialSync.value || isRefreshingManagedState.value || isSelectingEnvironmentRoot.value ||
    operatingEnvResourceIds.value.length > 0)

  const refreshAfterSilentSync = async (): Promise<void> => {
    if (!overview.value || isBusy.value) return
    try {
      overview.value = await getEnvironmentOverview()
      initialSyncPreview.value = overview.value.initialSync
      if (activeTab.value === 'mods') {
        await loadMods(true)
      } else if (activeTab.value === 'blueprints') {
        blueprintPage.value = await listEnvironmentBlueprints(currentBlueprintParentId.value, blueprintSearch.value.trim())
      } else if (activeTab.value === 'saves') {
        saves.value = await listEnvironmentSaves(saveSearch.value.trim())
      }
      await Promise.all([marketRepository.mechas.refresh(), marketRepository.shells.refresh()])
    } catch {
      // 静默对账失败交由下一次页面激活或手动刷新重试，不打扰用户当前操作。
    }
  }

  let stopSilentSync: (() => void) | undefined
  onMounted(() => {
    stopSilentSync = EventsOn('resource:silentSynced', () => { void refreshAfterSilentSync() })
  })
  onBeforeUnmount(() => { stopSilentSync?.() })

  watch(activeTab, async () => {
    if (activeTab.value === 'mods' && mods.value.length === 0) {
      await loadMods()
    } else if (activeTab.value === 'blueprints' && blueprintPage.value === null) {
      await loadBlueprints()
    } else if (activeTab.value === 'saves' && saves.value.length === 0) {
      await loadSaves()
    }
  })

  return {
    activeTab,
    mechas, shells, mechaSearch, shellSearch, isLoadingMechas, isLoadingShells, loadMechas, loadShells,
    importMechas, importShellFiles, selectAndImportMechas, selectAndImportShellFiles, quickImportShell,
    deleteMecha, deleteShell, getShellCode, copyShellCode, openMechaDirectory, openShellDirectory,
    getMechaPreview, getShellPreview,
    overview,
    mods,
    selectedModDetail,
    inspectSelectedModPackage,
    checkSelectedModDependencies,
    selectedBlueprintDetail,
    loadingBlueprintItem,
    blueprintPage,
    saves,
    modSearch,
    blueprintSearch,
    saveSearch,
    currentBlueprintParentId,
    isLoadingOverview,
    isLoadingMods,
    isLoadingModDetail,
    isLoadingBlueprintDetail,
    isLoadingBlueprints,
    isLoadingSaves,
    initialSyncPreview,
    operatingEnvResourceIds,
    isBatchDeleting,
    isRunningInitialSync,
    isRefreshingManagedState,
    isSelectingEnvironmentRoot,
    managedStateSummary,
    recoverySummary,
    localBackupIds,
    enabledModCount,
    disabledModCount,
    enabledBlueprintCount,
    saveCount,
    hasInitialSyncCandidates,
    loadOverview,
    recoverInterruptedOperations,
    loadMods,
    loadModDetail,
    closeModDetail,
    loadBlueprintDetail,
    closeBlueprintDetail,
    loadBlueprints,
    loadSaves,
    refreshActiveTab,
    enterBlueprintFolder,
    backToBlueprintRoot,
    refreshInitialSyncPreview,
    runInitialSync,
    toggleMod,
    importMod,
    selectAndImportModFiles,
    selectAndImportModDirectory,
    deleteMod,
    toggleBlueprint,
    createBlueprintFolder,
    importBlueprintFiles,
    selectAndImportBlueprintFiles,
    quickImportBlueprint,
    renameBlueprint,
    moveBlueprint,
    confirmBlueprintMigration,
    deleteBlueprint,
    exportBlueprint,
    selectAndExportBlueprint,
    renameSave,
    importSaves,
    selectAndImportSaves,
    exportSave,
    selectAndExportSave,
    deleteSave,
    batchDeleteMods,
    batchDeleteBlueprints,
    batchDeleteSaves,
    updateClientMirrorFromGame,
    restoreGameFromClientMirror,
    unlinkSyncRecord,
    openModLibraryDir,
    openModRealDir,
    openBlueprintLibraryDir,
    openBlueprintRealDir,
    openSaveLibraryDir,
    openSaveDir,
    refreshSaveList,
    refreshManagedState,
    syncEnvironmentResources,
    selectAndSetEnvironmentRootDirectory,
    notifyReadonlyStage,
  }
}

// =============== 错误格式化 ===============
// 说明：统一把 Wails/JS 错误转换为用户可读文本，并标记已经展示过的业务错误。
// 边界：不吞掉错误；选择器取消不进入错误流程，业务失败会继续向弹窗确认逻辑抛出。
const environmentErrorReportedKey = Symbol('environmentErrorReported')

type ReportedEnvironmentError = Error & {
  [environmentErrorReportedKey]?: boolean
}

// 说明：把已提示过的错误打上内部标记，避免选择器外层 catch 重复弹 toast。
const markEnvironmentErrorReported = (error: unknown): unknown => {
  if (error instanceof Error) {
    ;(error as ReportedEnvironmentError)[environmentErrorReportedKey] = true
    return error
  }

  const wrappedError = new Error(formatEnvironmentError(error)) as ReportedEnvironmentError
  wrappedError[environmentErrorReportedKey] = true
  return wrappedError
}

// 说明：判断错误是否已经由业务动作展示过，供选择器 catch 决定是否补充选择失败提示。
const isEnvironmentErrorReported = (error: unknown): boolean => {
  return error instanceof Error && Boolean((error as ReportedEnvironmentError)[environmentErrorReportedKey])
}

const formatEnvironmentError = (error: unknown): string => {
  if (error instanceof Error) {
    return error.message
  }

  return String(error || '未知错误')
}

