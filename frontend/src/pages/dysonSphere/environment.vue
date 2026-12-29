<script setup lang="ts">
import {
  AlertCircle,
  Archive,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  ClipboardPaste,
  Copy,
  FolderOpen,
  Layers,
  ListChecks,
  Orbit,
  Package,
  RefreshCw,
  Search,
  Store,
  Upload,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {consumeLibraryRequest} from '../../services/dysonSphere/blueprint-navigation'
import {useInTheme, useOwnsThemeKeys, useThemeParts} from '../../services/theme/port'
import {byType} from '../../services/theme/catalog'
import type {environment, r2modman} from '../../../wailsjs/go/models'
import SpherePreviewPanel from '../../components/dysonSphere/blueprint/sphere-preview-panel.vue'
import CommunityEmojiText from '../../components/common/community-emoji-text.vue'
import OrbitalLoader from '../../components/common/orbital-loader.vue'
import BlueprintIconGroup from '../../components/dysonSphere/environment/blueprint-icon-group.vue'
import MechaCard from '../../components/dysonSphere/environment/mecha-card.vue'
import MechaPreviewModal from '../../components/dysonSphere/environment/mecha-preview-modal.vue'
import ResourceCard from '../../components/dysonSphere/environment/resource-card.vue'
import ResourceTabIcon from '../../components/dysonSphere/environment/resource-tab-icon.vue'
import MarketResourceCard from '../../components/dysonSphere/environment/market-resource-card.vue'
import R2ModmanPanel from '../../components/dysonSphere/environment/r2modman-panel.vue'
import SelectionBar from '../../components/dysonSphere/environment/selection-bar.vue'
import ShellPreviewDrawer from '../../components/dysonSphere/environment/shell-preview-drawer.vue'
import ModCompatSection from '../../components/dysonSphere/mod/mod-compat-section.vue'
import PageTransition from '../../components/layout/page-transition.vue'
import {
  formatCompactAssetDate, modCardBadges, modCardTitle, modStatus, modTone, packTitle, stateLabel, stateTone,
} from '../../components/dysonSphere/environment/resource-presentation'
import {backupHint, isBackedUpPackage, localBackupHint} from '../../services/dysonSphere/mod/installed-mod-repository'
import {eventBus} from '../../utils/event-bus'
import {useEnvironmentAssets} from '../../composables/dysonSphere/useEnvironmentAssets'
import {canRecoverMissingModMirror, useEnvironmentContextMenu} from '../../composables/dysonSphere/useEnvironmentContextMenu'
import {useEnvironmentDetails} from '../../composables/dysonSphere/useEnvironmentDetails'
import {useEnvironmentDialogs} from '../../composables/dysonSphere/useEnvironmentDialogs'
import {useEnvironmentDragDrop} from '../../composables/dysonSphere/useEnvironmentDragDrop'
import {useEnvironmentSelection} from '../../composables/dysonSphere/useEnvironmentSelection'
import {type EnvironmentTabId, useEnvironmentState} from '../../composables/dysonSphere/useEnvironmentState'
import {useInstalledModState} from '../../composables/dysonSphere/useInstalledModState'
import {getBepInExStatus} from '../../services/dysonSphere/game'
import {defineResilientAsyncComponent} from '../../utils/async-component'
import {formatDate, formatFileSize} from '../../utils/format'

definePage({ meta: { layout: 'main', title: '资源', keepAlive: true } })

const BlueprintReportModal = defineResilientAsyncComponent(() => import('../../components/dysonSphere/factory/blueprint-report-modal.vue'))

const router = useRouter()
const message = useMessage()
// 单独摆放蓝图、存档、机甲或球壳控件时，从对应标签页进入，切换只影响当前实例。
const embedded = useInTheme()
const ownsKeys = useOwnsThemeKeys()
const initialPanel = Array.from(useThemeParts()().keys()).map(type => byType.get(type)?.part.panel).find(Boolean)
const env = useEnvironmentState(initialPanel as EnvironmentTabId | undefined)
const installed = useInstalledModState(async () => {
  eventBus.emit('mod:resources:after', 'installer')
  await env.loadOverview()
})
const dialogs = useEnvironmentDialogs()
const isPageActive = ref(false)

// =============== 外部 Profile 托管入口 ===============
// 说明：Profile 面板读取盒子持久快照，显式同步才扫描 R2；工具栏直接下拉切换，摘要单列 R2 数量。
const r2Panel = ref<{refresh: () => Promise<void>, syncProfiles: () => Promise<void>, selectProfile: (path: string) => Promise<void>, selectDirectory: () => Promise<void>} | null>(null)
const r2Busy = ref(false)
const r2Profiles = ref<r2modman.Profile[]>([])
const r2ProfilePath = ref('')
// 说明：未发现 Profile 且没有持久快照时不渲染 R2 控件；面板仍负责静默加载和显式同步发现。
const hasR2Profiles = computed(() => r2Profiles.value.length > 0 || Boolean(r2ProfilePath.value))
const r2Summary = ref({total: 0, enabled: 0, disabled: 0})
const r2ProfileOptions = computed(() => [
  ...r2Profiles.value.map((profile) => ({label: profile.name, value: profile.path})),
  {label: '手动定位 Profile 目录…', value: '__manual_profile__'},
])
// 说明：下拉选择直接切换持久快照，手动定位仅弹系统目录选择器。
const selectR2Profile = async (path: string): Promise<void> => {
  if (path === '__manual_profile__') await r2Panel.value?.selectDirectory()
  else await r2Panel.value?.selectProfile(path)
}

const {
  activeTab,
  overview,
  mods,
  selectedBlueprintDetail,
  blueprintPage,
  saves,
  mechas,
  shells,
  modSearch,
  blueprintSearch,
  saveSearch,
  mechaSearch,
  shellSearch,
  currentBlueprintParentId,
  isLoadingMods,
  isLoadingModDetail,
  isLoadingBlueprintDetail,
  isLoadingBlueprints,
  isLoadingSaves,
  isLoadingMechas,
  isLoadingShells,
  isRunningInitialSync,
  isRefreshingManagedState,
  operatingEnvResourceIds,
  isBatchDeleting,
  localBackupIds,
  enabledModCount,
  disabledModCount,
  enabledBlueprintCount,
} = env
const {installedPackages, isLoadingInstalledPackages, uninstallingPackageKeys, selectedInstalledPackage} = installed
const {packageUpdates, updateTasks, isCheckingUpdates, hasActiveOperation} = installed
const {textDialog, confirmDialog, quickImportDialog} = dialogs

// =============== 资源页交互 ===============
// 各模块复用同一份资源、安装和确认状态。页面负责协调菜单互斥、前台快捷键和缓存生命周期。
const {
  renderedModDetail, detailModRawDeps, modDetailDepReport, modDetailDepLoading, modManifestExpanded, modManifestCopied,
  copyModManifest, clearManifestCopyTimer, modDetailVisible, handleModDetailAfterLeave,
  renderedInstalledPackage, renderedPackageUpdateTask, packDetailVisible, handlePackDetailAfterLeave,
  blueprintReportMounted, blueprintDetailVisible, isSphereBlueprintDetail, sphereBlueprintDetailVisible,
  factoryBlueprintReportVisible, factoryBlueprintReportCode, factoryBlueprintReportTitle, blueprintDetailSummary,
} = useEnvironmentDetails(env, installed)
const {
  blueprintItems, blueprintFolders, blueprintFiles, canSelectMod, isSelectionMode, activeSelectableIds,
  selectedCount, isCardSelected, selectionBarHint, selectionHooks, handleSelectionClick, applySelectionShortcut,
  resetSelectionState, exitSelectionMode, toggleSelectionMode, toggleSelectAll, invertSelection, confirmBatchDelete,
} = useEnvironmentSelection(env, dialogs)
const contextMenu = useEnvironmentContextMenu(env, dialogs, installed, openModSync, selectionHooks)
const {menu: envContextMenu, options: envContextMenuOptions} = contextMenu
const {
  assetContextMenu, assetContextMenuOptions, openAssetContextMenu, closeAssetContextMenu, handleAssetContextMenuSelect,
  mechaPreviewVisible, mechaPreviewAsset, openMechaPreview, handleMechaPreviewAfterLeave, confirmDeleteMecha,
  shellPreviewVisible, shellPreviewAsset, shellPreviewExpandCode, openShellPreview, handleShellPreviewAfterLeave,
  confirmDeleteShell, shellQuickImport, openShellQuickImport, submitShellQuickImport, resetAssetPreviews,
} = useEnvironmentAssets(env, dialogs, contextMenu.close)
const {
  isModDragActive, isImportingDroppedMod, handleModDragEnter, handleModDragOver, handleModDragLeave, handleModDrop,
  registerFileDrop, unregisterFileDrop, resetModDrag,
  draggedBlueprintId, startBlueprintDrag, clearBlueprintDrag, markBlueprintDropTarget, clearBlueprintDropTarget,
  isBlueprintDropTarget, dropBlueprint,
} = useEnvironmentDragDrop(env, isPageActive)

// =============== 标签与摘要 ===============
// 说明：本机资源严格 5 标签（模组 / 蓝图 / 存档 / 机甲 / 球壳）；模组摘要把市场安装的包计入启用与总计。
const tabs: ReadonlyArray<{readonly id: EnvironmentTabId; readonly label: string}> = [
  {id: 'mods', label: '模组'},
  {id: 'blueprints', label: '蓝图'},
  {id: 'saves', label: '存档'},
  {id: 'mechas', label: '机甲'},
  {id: 'shells', label: '球壳'},
]

const filteredInstalledPackages = computed(() => {
  const keyword = modSearch.value.trim().toLowerCase()
  if (!keyword) {
    return installedPackages.value
  }
  return installedPackages.value.filter((pack) => (
    [pack.displayName, pack.name, pack.namespace, pack.author].some((field) => (field || '').toLowerCase().includes(keyword))
  ))
})
// 备份仍可查看版本与组件信息，但不能计入正在启用的模组。
const activePackages = computed(() => installedPackages.value.filter(pack => !isBackedUpPackage(pack)))
const hasThunderstorePackages = computed(() => activePackages.value.some(pack => pack.source === 'thunderstore'))

const activeTabSummary = computed(() => {
  if (activeTab.value === 'mods') {
    const enabled = enabledModCount.value + activePackages.value.length
    const backups = localBackupIds.value.size + installedPackages.value.length - activePackages.value.length
    const total = mods.value.length + installedPackages.value.length
    return `${enabled} 启用 · ${disabledModCount.value} 禁用${backups ? ` · ${backups} 备份` : ''} · ${total} 本机${r2Summary.value.total ? ` · R2 ${r2Summary.value.enabled}/${r2Summary.value.total} 启用` : ''}`
  }
  if (activeTab.value === 'blueprints') {
    const totalFolders = blueprintPage.value?.totalFolders ?? 0
    const totalBlueprints = blueprintPage.value?.totalBlueprints ?? 0
    const enabled = enabledBlueprintCount.value
    return `${enabled} 启用 · ${totalBlueprints - enabled} 未启用 · ${totalBlueprints} 蓝图 · ${totalFolders} 文件夹`
  }
  if (activeTab.value === 'mechas') {
    return `${mechas.value.length} 个机甲`
  }
  if (activeTab.value === 'shells') {
    return `${shells.value.length} 个球壳`
  }
  return `${saves.value.length} 个存档`
})

// =============== 前置条件提示 ===============
// 说明：资源库模组启用会写入游戏 BepInEx/plugins，游戏目录或 BepInEx 缺失时在模组标签顶部提示。
// 边界：只提示不拦截浏览；后端启用接口仍会独立校验目录。
const isBepInExReady = ref(true)
const hasGameDirectory = computed(() => Boolean(overview.value?.modRoot.path))
const modNotice = computed(() => {
  if (!overview.value) {
    return ''
  }
  if (!hasGameDirectory.value) {
    return '未配置有效的游戏目录，资源库模组暂时无法启用。'
  }
  if (!isBepInExReady.value) {
    return '未检测到 BepInEx，启用的模组不会被游戏加载。'
  }
  return ''
})

const refreshBepInExReady = async (isCurrent: () => boolean): Promise<void> => {
  const ready = hasGameDirectory.value
    ? await getBepInExStatus().then(status => status.installed, () => false)
    : false
  if (isCurrent()) isBepInExReady.value = ready
}

// =============== 市场更新冲突恢复入口 ===============
// 说明：分区顶部和详情保留处理或放弃入口，暂缓单个模组更新不影响其它包。
const conflictedUpdateTasks = computed(() => (
  Object.values(updateTasks).filter(task => Boolean(task.conflict))
))
const conflictedUpdateTitle = (key: string): string => {
  const pack = installedPackages.value.find(item => item.packageKey === key)
  return pack ? packTitle(pack) : key
}

const uninstallSelectedPackage = (): void => {
  const pack = selectedInstalledPackage.value
  if (pack) {
    contextMenu.openMarketUninstall(pack)
  }
}

// =============== 卡片点击 ===============
// 说明：多选优先消费点击；普通模式按资源类型切换启用、进入目录、重命名或预览。
// 边界：业务错误已由组合函数提示，这里只吞掉重复的 Promise 拒绝。
const ignoreReported = (): void => undefined
const isOperating = (resourceId: string): boolean => operatingEnvResourceIds.value.includes(resourceId)
const canClickMod = (mod: environment.EnvironmentModItem): boolean => (
  (mod.supported || mod.state === 'missing' || mod.state === 'conflict') && !isBackedUpPackage(mod) && !isOperating(mod.id)
)

const handleModClick = (mod: environment.EnvironmentModItem, event: MouseEvent): void => {
  if (isBackedUpPackage(mod)) {
    message.info(localBackupHint)
    return
  }
  if (handleSelectionClick(mod.id, event, canSelectMod(mod))) return
  if (!canClickMod(mod) || contextMenu.openMissingModRepair(mod)) return
  if (mod.state === 'missing' || mod.state === 'conflict') {
    contextMenu.open(event, {kind: 'mod', mod})
    return
  }
  void env.toggleMod(mod).catch(ignoreReported)
}

const handleBlueprintFolderClick = (folder: environment.EnvironmentBlueprintItem, event: MouseEvent): void => {
  if (handleSelectionClick(folder.id, event)) return
  void env.enterBlueprintFolder(folder.id)
}

const handleBlueprintClick = (blueprint: environment.EnvironmentBlueprintItem, event: MouseEvent): void => {
  if (handleSelectionClick(blueprint.id, event)) return
  if (isOperating(blueprint.id)) {
    return
  }
  void env.toggleBlueprint(blueprint).catch(ignoreReported)
}

const handleSaveClick = (save: environment.EnvironmentSaveItem, event: MouseEvent): void => {
  if (handleSelectionClick(save.id, event)) return
  if (!isOperating(save.id)) {
    contextMenu.openSaveRename(save)
  }
}

const handleMechaClick = (mecha: environment.ManagedAsset): void => {
  if (isOperating(mecha.id)) return
  openMechaPreview(mecha)
}

const handleShellClick = (shell: environment.ManagedAsset): void => {
  if (isOperating(shell.id)) return
  openShellPreview(shell)
}

const handleContextMenuSelect = (key: string | number): void => {
  void contextMenu.handleSelect(key).catch(ignoreReported)
}

// =============== 搜索 ===============
// 说明：资源库与蓝图、存档搜索走后端过滤；机甲与球壳由 useEnvironmentState 的响应式查询自动触发。
let searchTimer: number | undefined
const scheduleSearch = (loader: () => Promise<void>): void => {
  if (searchTimer !== undefined) {
    window.clearTimeout(searchTimer)
  }
  searchTimer = window.setTimeout(() => {
    void loader()
  }, 180)
}

// =============== 工具栏同步 ===============
// 说明：模组同步纳管游戏目录并更新 R2 持久快照；蓝图纳管真实目录，存档/机甲/球壳重新扫描。
// 边界：Profile 与本机资源分别操作，不向游戏目录复制 R2 模组。
const syncKindByTab = {
  blueprints: 'blueprint',
  saves: 'save',
  mechas: 'mecha',
  shells: 'shell',
} as const
const syncLabelByTab: Record<EnvironmentTabId, string> = {
  mods: '同步模组 / r2modman Profile',
  blueprints: '同步本机蓝图',
  saves: '重新扫描存档',
  mechas: '重新扫描机甲',
  shells: '重新扫描球壳',
}
const isSyncingModSources = ref(false)
const modSyncBusy = computed(() => isSyncingModSources.value || isRunningInitialSync.value ||
  isRefreshingManagedState.value || r2Busy.value || hasActiveOperation.value)

const isSyncingActiveTab = computed(() => {
  if (activeTab.value === 'saves') return isLoadingSaves.value
  if (activeTab.value === 'mechas') return isLoadingMechas.value
  if (activeTab.value === 'shells') return isLoadingShells.value
  if (activeTab.value === 'mods') return modSyncBusy.value
  return isRunningInitialSync.value || isRefreshingManagedState.value
})
const syncButtonLabel = computed(() => syncLabelByTab[activeTab.value])

const syncActiveTab = async (): Promise<void> => {
  if (isSyncingActiveTab.value) {
    return
  }
  const tab = activeTab.value
  if (tab === 'mods') {
    await openModSync()
    return
  }
  await env.syncEnvironmentResources(syncKindByTab[tab])
}

// 说明：同一同步入口并行更新本机资源与 R2 快照，不把 Profile 作为游戏目录复制目标。
async function openModSync(): Promise<void> {
  if (modSyncBusy.value) return
  isSyncingModSources.value = true
  try {
    await Promise.all([env.syncEnvironmentResources('mod'), r2Panel.value?.syncProfiles()])
    await installed.loadInstalledPackages()
  } finally { isSyncingModSources.value = false }
}

watch(modSearch, () => activeTab.value === 'mods' && scheduleSearch(env.loadMods))
watch(blueprintSearch, () => activeTab.value === 'blueprints' && scheduleSearch(env.loadBlueprints))
watch(saveSearch, () => activeTab.value === 'saves' && scheduleSearch(env.loadSaves))

// =============== 页面级快捷键 ===============
// 资源详情和输入弹窗优先使用按键。缓存页保留监听，失活时不响应选择和删除。
const handleSelectionKeydown = (event: KeyboardEvent): void => {
  if (!isPageActive.value || !isSelectionMode.value || !ownsKeys()) {
    return
  }
  if (
    textDialog.value.visible ||
    confirmDialog.value.visible ||
    quickImportDialog.value.visible ||
    shellQuickImport.value.visible ||
    shellPreviewVisible.value ||
    mechaPreviewVisible.value ||
    modDetailVisible.value ||
    packDetailVisible.value ||
    blueprintDetailVisible.value
  ) {
    return
  }
  applySelectionShortcut(event)
}

// =============== 生命周期 ===============
// 说明：进入资源页先重试恢复，再读当前视图；离开期间完成的恢复只影响设备数据。
let viewRevision = 0
let recoveringRevision: number | undefined

const refreshCurrentView = async (initial: boolean): Promise<void> => {
  const revision = ++viewRevision
  const isCurrent = (): boolean => isPageActive.value && revision === viewRevision
  recoveringRevision = revision
  await env.recoverInterruptedOperations(isCurrent)
  if (!isCurrent()) return
  recoveringRevision = undefined

  if (initial) {
    const installedReady = installed.loadInstalledPackages(activeTab.value === 'mods')
    await env.loadOverview()
    if (!isCurrent()) return
    await Promise.all([env.loadMods(), installedReady])
  } else {
    const modsTasks = activeTab.value === 'mods'
      ? [installed.loadInstalledPackages(), r2Panel.value?.refresh()]
      : []
    await Promise.all([env.refreshActiveTab(), ...modsTasks])
  }
  if (!isCurrent()) return
  await refreshBepInExReady(isCurrent)
  if (initial && isCurrent() && activeTab.value !== 'mods') await env.refreshActiveTab()
}

const searchDependencyInModPage = (query: string): void => {
  const trimmed = query.trim()
  if (!trimmed) return
  env.closeModDetail()
  void router.push({path: '/dysonSphere/mod', query: {q: trimmed}})
}

const openBlueprintInGenerator = (): void => {
  const itemId = selectedBlueprintDetail.value?.item.id
  if (!itemId) return
  env.closeBlueprintDetail()
  void router.push({path: '/dysonSphere/blueprint-generator', query: {itemId}})
}

const acceptLibraryNavigation = (): void => {
  if (embedded) return
  const tab = consumeLibraryRequest()
  if (!tab) return
  activeTab.value = tab
  if (tab === 'blueprints') currentBlueprintParentId.value = ''
  else modSearch.value = ''
}

onMounted(() => {
  acceptLibraryNavigation()
  isPageActive.value = true
  window.addEventListener('keydown', handleSelectionKeydown)
  registerFileDrop()
  void refreshCurrentView(true)
})

onActivated(() => {
  if (isPageActive.value) return
  acceptLibraryNavigation()
  isPageActive.value = true
  registerFileDrop()
  void refreshCurrentView(false)
})

onDeactivated(() => {
  unregisterFileDrop()
  env.closeBlueprintDetail()
  resetAssetPreviews()
  resetSelectionState()
  isPageActive.value = false
  viewRevision += 1
  resetModDrag()
})

onBeforeUnmount(() => {
  isPageActive.value = false
  viewRevision += 1
  window.removeEventListener('keydown', handleSelectionKeydown)
  unregisterFileDrop()
  if (searchTimer !== undefined) {
    window.clearTimeout(searchTimer)
  }
  clearManifestCopyTimer()
})

watch(activeTab, (tab) => {
  closeAssetContextMenu()
  resetSelectionState()
  if (tab === 'mods' && isPageActive.value && recoveringRevision !== viewRevision) {
    void installed.loadInstalledPackages()
  }
})
</script>

<template>
  <!-- ~ 资源页面 -->
  <!-- * 说明：专注本机 5 类原生资源托管与管理（模组、蓝图、存档、机甲、球壳），统一单行 42px 底线顶栏 -->
  <!-- * 交互：本机卡片左键执行主操作或打开内置预览器（蓝图解析/机甲高清鉴赏/球壳 3D 预览），右键展开管理菜单 -->
  <!-- * 依赖：依赖 EnvironmentManagerService、InstallerService 与 R2ModmanService -->
  <!-- * 边界：仅负责本机资源管理与同步，社区资源市场浏览与发布收口于「社区 → 资源市场 / 个人 → 我的资源」 -->
  <section class="environment-page" aria-label="资源">
    <!-- ~ 唯一单行顶栏：本机 5 类定制实心剪影底线页签 + 摘要 -->
    <div class="environment-tabs" role="tablist" aria-label="本机资源类型">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        class="environment-tab"
        :class="{'is-active': activeTab === tab.id}"
        :aria-selected="activeTab === tab.id"
        @click="activeTab = tab.id"
      >
        <ResourceTabIcon class="environment-tab-icon" :kind="tab.id" :size="16" />
        <span>{{ tab.label }}</span>
      </button>
      <span class="environment-summary">{{ activeTabSummary }}</span>
    </div>

    <!-- ~ 资源视图过渡 -->
    <PageTransition>
      <!-- ~ 本机：模组标签 -->
      <section v-if="activeTab === 'mods'" key="mods" class="environment-panel">
        <div class="environment-toolbar">
          <n-input
            v-model:value="modSearch"
            class="environment-search"
            size="small"
            clearable
            placeholder="搜索模组"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索模组'}"
          >
            <template #prefix>
              <Search :size="14" :stroke-width="1.8" />
            </template>
          </n-input>

          <div class="environment-toolbar-actions">
            <button
              type="button"
              class="env-ghost-trigger"
              :disabled="isImportingDroppedMod || isSyncingActiveTab"
              title="选择 .zip 压缩包或 .dll 模组文件导入本机库"
              @click="env.selectAndImportModFiles()"
            >
              <Upload :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>导入 Mod (.zip / .dll)</span>
            </button>
            <n-select
              v-if="hasR2Profiles"
              size="small"
              class="w-48 max-w-full"
              :value="r2ProfilePath || null"
              :options="r2ProfileOptions"
              :disabled="isSyncingActiveTab"
              placeholder="选择 Profile"
              aria-label="切换 r2modman Profile"
              @update:value="selectR2Profile"
            />
            <button
              type="button"
              class="environment-toolbar-button"
              :class="{'is-active': isSelectionMode}"
              :disabled="isBatchDeleting || (!isSelectionMode && activeSelectableIds.length === 0)"
              :title="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-label="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-pressed="isSelectionMode"
              @click="toggleSelectionMode"
            >
              <ListChecks :size="15" :stroke-width="1.8" />
            </button>
            <button
              type="button"
              class="environment-sync-button"
              :disabled="isSyncingActiveTab"
              :title="syncButtonLabel"
              :aria-label="syncButtonLabel"
              :aria-busy="isSyncingActiveTab"
              @click="syncActiveTab"
            >
              <RefreshCw :size="15" :stroke-width="1.8" :class="{'is-spinning': isSyncingActiveTab}" />
            </button>
          </div>
        </div>

        <SelectionBar
          v-if="isSelectionMode"
          :selected-count="selectedCount"
          :total-count="activeSelectableIds.length"
          :hint="selectionBarHint"
          :deleting="isBatchDeleting"
          @toggle-all="toggleSelectAll"
          @invert="invertSelection"
          @exit="exitSelectionMode"
          @delete="confirmBatchDelete"
        />

        <div
          class="environment-scroll is-drop-zone"
          @dragenter="handleModDragEnter"
          @dragover="handleModDragOver"
          @dragleave="handleModDragLeave"
          @drop="handleModDrop"
          @contextmenu="contextMenu.open($event, {kind: 'mod-space'})"
        >
          <div v-if="isModDragActive" class="environment-drop-mask" aria-hidden="true">
            <Package :size="32" :stroke-width="1.7" />
            <strong>导入模组</strong>
            <span>松开后解析 .zip / .dll 模组</span>
          </div>

          <div v-if="modNotice" class="environment-notice" role="status">
            <AlertCircle :size="15" :stroke-width="1.8" />
            <span>{{ modNotice }}</span>
            <n-button size="tiny" secondary @click="router.push('/dysonSphere/settings')">前往游戏设置</n-button>
          </div>

          <h2 class="environment-section-title">
            <span>资源库</span>
            <em>{{ mods.length }}</em>
          </h2>
          <div v-if="!isLoadingMods && mods.length === 0" class="environment-empty">
            <Package :size="26" :stroke-width="1.7" />
            <p v-if="modSearch.trim()">没有匹配的资源库模组。</p>
            <p v-else>
              资源库里还没有模组，可以
              <button type="button" @click="env.selectAndImportModFiles()">导入 .zip / .dll</button>
              或拖入文件，也可以点击
              <button type="button" :disabled="isSyncingActiveTab" @click="openModSync">一键同步</button>
              纳管游戏目录或管理 r2modman Profile。
            </p>
          </div>
          <div v-else class="environment-grid">
            <ResourceCard
              v-for="mod in mods"
              :key="mod.id"
              :name="mod.name"
              :meta="mod.version || '未知版本'"
              :status="modStatus(mod)"
              :tone="modTone(mod)"
              :class="{'is-backed-up': isBackedUpPackage(mod)}"
              :badges="modCardBadges(mod)"
              :operating="isOperating(mod.id)"
              :selectable="isSelectionMode && canSelectMod(mod)"
              :selected="isCardSelected(mod.id)"
              :title="modCardTitle(mod)"
              :aria-label="isBackedUpPackage(mod) || (!isSelectionMode && (canRecoverMissingModMirror(mod) || mod.installerManaged && mod.supported)) ? mod.name + '，' + modCardTitle(mod) : undefined"
              :aria-disabled="isSelectionMode ? !canSelectMod(mod) || isOperating(mod.id) : !canClickMod(mod)"
              @click="handleModClick(mod, $event)"
              @contextmenu="contextMenu.open($event, {kind: 'mod', mod})"
            >
              <Package :size="24" :stroke-width="1.7" />
            </ResourceCard>
          </div>

          <h2 class="environment-section-title">
            <span>模组市场</span>
            <em>{{ installedPackages.length }}</em>
            <span class="ml-auto flex items-center gap-3">
              <n-button
                v-if="hasThunderstorePackages"
                text size="tiny" :loading="isCheckingUpdates" :disabled="hasActiveOperation || isCheckingUpdates"
                title="检查已安装模组的可用更新" @click="installed.checkUpdates(true)"
              >
                <template #icon><RefreshCw :size="12" :stroke-width="1.8" /></template>
                {{ isCheckingUpdates ? '检查中…' : '检查更新' }}
              </n-button>
              <button type="button" class="environment-section-link" @click="router.push('/dysonSphere/mod')">浏览市场</button>
            </span>
          </h2>
          <div v-for="task in conflictedUpdateTasks" :key="task.targetKey" class="environment-notice" role="status">
            <AlertCircle :size="15" :stroke-width="1.8" />
            <span>模组「{{ conflictedUpdateTitle(task.packageKey) }}」有待处理的文件冲突，可稍后处理。</span>
            <n-button
              size="tiny"
              type="primary"
              secondary
              :disabled="hasActiveOperation"
              @click="installed.repairPackageUpdate(task.packageKey)"
            >
              处理冲突
            </n-button>
            <n-button
              size="tiny"
              type="error"
              secondary
              :disabled="hasActiveOperation"
              @click="installed.abandonPackageUpdate(task.packageKey)"
            >
              放弃本次操作
            </n-button>
          </div>
          <div v-if="!isLoadingInstalledPackages && filteredInstalledPackages.length === 0" class="environment-empty is-compact">
            <Store :size="22" :stroke-width="1.7" />
            <p>{{ modSearch.trim() ? '没有匹配的市场模组。' : '还没有从模组市场安装的模组。' }}</p>
          </div>
          <div v-else class="environment-grid">
            <MarketResourceCard
              v-for="pack in filteredInstalledPackages"
              :key="pack.packageKey"
              :package-key="pack.packageKey"
              :title="packTitle(pack)"
              :backed-up="isBackedUpPackage(pack)"
              :version="pack.version || '未知版本'"
              :description="pack.description || ''"
              :update-version="packageUpdates[pack.packageKey]?.latestVersion || ''"
              :update-disabled="hasActiveOperation || isBackedUpPackage(pack)"
              :updating="Boolean(updateTasks[pack.packageKey]?.running || updateTasks[pack.packageKey]?.requesting)"
              :cancelling="Boolean(updateTasks[pack.packageKey]?.cancelRequested)"
              :uninstalling="uninstallingPackageKeys[pack.packageKey] || false"
              :progress="updateTasks[pack.packageKey]?.percent || 0"
              :progress-status="updateTasks[pack.packageKey]?.status || ''"
              :download-speed="updateTasks[pack.packageKey]?.downloadSpeed || ''"
              :failure-message="updateTasks[pack.packageKey]?.failureMessage || ''"
              :conflicted="Boolean(updateTasks[pack.packageKey]?.conflict)"
              @open="installed.openInstalledPackage"
              @update="installed.updateInstalledPackage"
              @cancel="installed.cancelPackageUpdate"
              @repair="installed.repairPackageUpdate"
              @contextmenu="contextMenu.open($event, {kind: 'market', pack})"
            />
          </div>

          <R2ModmanPanel
            ref="r2Panel"
            :query="modSearch"
            @summary="r2Summary = $event"
            @busy="r2Busy = $event"
            @profiles="r2Profiles = $event"
            @profile-path="r2ProfilePath = $event"
          />
        </div>
      </section>

      <!-- ~ 本机：蓝图标签 -->
      <section v-else-if="activeTab === 'blueprints'" key="blueprints" class="environment-panel">
        <div class="environment-toolbar">
          <n-input
            v-model:value="blueprintSearch"
            class="environment-search"
            size="small"
            clearable
            placeholder="搜索蓝图"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索蓝图'}"
          >
            <template #prefix>
              <Search :size="14" :stroke-width="1.8" />
            </template>
          </n-input>

          <div class="environment-toolbar-actions">
            <nav class="environment-breadcrumb" aria-label="蓝图目录">
              <button
                type="button"
                :class="{'is-drop-target': isBlueprintDropTarget('')}"
                @dragover="markBlueprintDropTarget($event, '')"
                @dragleave="clearBlueprintDropTarget"
                @drop="dropBlueprint($event, '')"
                @click="env.backToBlueprintRoot()"
              >
                蓝图根目录
              </button>
              <template v-for="crumb in blueprintPage?.breadcrumbs || []" :key="crumb.id">
                <ChevronRight :size="13" :stroke-width="1.8" />
                <button
                  type="button"
                  :class="{'is-drop-target': isBlueprintDropTarget(crumb.id)}"
                  @dragover="markBlueprintDropTarget($event, crumb.id)"
                  @dragleave="clearBlueprintDropTarget"
                  @drop="dropBlueprint($event, crumb.id)"
                  @click="env.enterBlueprintFolder(crumb.id)"
                >
                  {{ crumb.name }}
                </button>
              </template>
            </nav>

            <span class="environment-toolbar-divider" aria-hidden="true"></span>
            <button
              type="button"
              class="environment-toolbar-button"
              :class="{'is-active': isSelectionMode}"
              :disabled="isBatchDeleting || (!isSelectionMode && activeSelectableIds.length === 0)"
              :title="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-label="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-pressed="isSelectionMode"
              @click="toggleSelectionMode"
            >
              <ListChecks :size="15" :stroke-width="1.8" />
            </button>
            <button
              type="button"
              class="environment-sync-button"
              :disabled="isSyncingActiveTab"
              :title="syncButtonLabel"
              :aria-label="syncButtonLabel"
              :aria-busy="isSyncingActiveTab"
              @click="syncActiveTab"
            >
              <RefreshCw :size="15" :stroke-width="1.8" :class="{'is-spinning': isSyncingActiveTab}" />
            </button>
          </div>
        </div>

        <SelectionBar
          v-if="isSelectionMode"
          :selected-count="selectedCount"
          :total-count="activeSelectableIds.length"
          :hint="selectionBarHint"
          :deleting="isBatchDeleting"
          @toggle-all="toggleSelectAll"
          @invert="invertSelection"
          @exit="exitSelectionMode"
          @delete="confirmBatchDelete"
        />

        <div class="environment-scroll" @contextmenu="contextMenu.open($event, {kind: 'blueprint-space'})">
          <div v-if="!isLoadingBlueprints && blueprintItems.length === 0" class="environment-empty">
            <Layers :size="26" :stroke-width="1.7" />
            <p v-if="blueprintSearch.trim()">没有匹配的蓝图。</p>
            <p v-else>
              这个文件夹是空的，点击
              <button type="button" :disabled="isRunningInitialSync" @click="env.runInitialSync('blueprint')">一键同步</button>
              纳管本机蓝图，或右键导入。
            </p>
          </div>
          <div v-else class="environment-grid">
            <ResourceCard
              v-for="folder in blueprintFolders"
              :key="folder.id"
              :name="folder.name"
              :meta="`${folder.childCount} 个项目`"
              tone="folder"
              :operating="isOperating(folder.id)"
              :selectable="isSelectionMode"
              :selected="isCardSelected(folder.id)"
              :class="{'is-dragging': draggedBlueprintId === folder.id, 'is-drop-target': isBlueprintDropTarget(folder.id)}"
              :draggable="!isSelectionMode"
              @dragstart="startBlueprintDrag($event, folder)"
              @dragend="clearBlueprintDrag"
              @dragover="markBlueprintDropTarget($event, folder.id)"
              @dragleave="clearBlueprintDropTarget"
              @drop="dropBlueprint($event, folder.id)"
              @click="handleBlueprintFolderClick(folder, $event)"
              @contextmenu="contextMenu.open($event, {kind: 'blueprint-folder', blueprint: folder})"
            >
              <FolderOpen :size="24" :stroke-width="1.7" />
            </ResourceCard>
            <ResourceCard
              v-for="blueprint in blueprintFiles"
              :key="blueprint.id"
              :name="blueprint.name"
              :meta="formatFileSize(blueprint.sizeBytes)"
              :status="stateLabel(blueprint.state)"
              :tone="stateTone(blueprint.state)"
              :operating="isOperating(blueprint.id)"
              :selectable="isSelectionMode"
              :selected="isCardSelected(blueprint.id)"
              :class="{'is-dragging': draggedBlueprintId === blueprint.id}"
              :aria-disabled="isOperating(blueprint.id)"
              :draggable="!isSelectionMode"
              @dragstart="startBlueprintDrag($event, blueprint)"
              @dragend="clearBlueprintDrag"
              @click="handleBlueprintClick(blueprint, $event)"
              @contextmenu="contextMenu.open($event, {kind: 'blueprint-file', blueprint})"
            >
              <BlueprintIconGroup
                :icons="blueprint.icons"
                :layout="blueprint.iconLayout"
                :blueprint-kind="blueprint.blueprintKind"
              />
            </ResourceCard>
          </div>
        </div>
      </section>

      <!-- ~ 本机：存档标签 -->
      <section v-else-if="activeTab === 'saves'" key="saves" class="environment-panel">
        <div class="environment-toolbar">
          <n-input
            v-model:value="saveSearch"
            class="environment-search"
            size="small"
            clearable
            placeholder="搜索存档"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索存档'}"
          >
            <template #prefix>
              <Search :size="14" :stroke-width="1.8" />
            </template>
          </n-input>

          <div class="environment-toolbar-actions">
            <button
              type="button"
              class="environment-toolbar-button"
              :class="{'is-active': isSelectionMode}"
              :disabled="isBatchDeleting || (!isSelectionMode && activeSelectableIds.length === 0)"
              :title="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-label="isSelectionMode ? '退出多选' : '批量多选'"
              :aria-pressed="isSelectionMode"
              @click="toggleSelectionMode"
            >
              <ListChecks :size="15" :stroke-width="1.8" />
            </button>
            <button
              type="button"
              class="environment-sync-button"
              :disabled="isSyncingActiveTab"
              :title="syncButtonLabel"
              :aria-label="syncButtonLabel"
              :aria-busy="isSyncingActiveTab"
              @click="syncActiveTab"
            >
              <RefreshCw :size="15" :stroke-width="1.8" :class="{'is-spinning': isSyncingActiveTab}" />
            </button>
          </div>
        </div>

        <SelectionBar
          v-if="isSelectionMode"
          :selected-count="selectedCount"
          :total-count="activeSelectableIds.length"
          :hint="selectionBarHint"
          :deleting="isBatchDeleting"
          @toggle-all="toggleSelectAll"
          @invert="invertSelection"
          @exit="exitSelectionMode"
          @delete="confirmBatchDelete"
        />

        <div class="environment-scroll" @contextmenu="contextMenu.open($event, {kind: 'save-space'})">
          <div v-if="!isLoadingSaves && saves.length === 0" class="environment-empty">
            <Archive :size="26" :stroke-width="1.7" />
            <p v-if="saveSearch.trim()">没有匹配的存档。</p>
            <p v-else-if="overview && !overview.saveRoot.exists">
              {{ overview.saveRoot.message || '未发现存档目录' }}，可以
              <button type="button" @click="env.selectAndSetEnvironmentRootDirectory('save')">手动选择存档目录</button>。
            </p>
            <p v-else>没有找到存档文件。</p>
          </div>
          <div v-else class="environment-grid">
            <ResourceCard
              v-for="save in saves"
              :key="save.id"
              :name="save.name"
              :meta="formatFileSize(save.sizeBytes)"
              :status="formatDate(save.lastModifiedAt)"
              tone="save"
              :operating="isOperating(save.id)"
              :selectable="isSelectionMode"
              :selected="isCardSelected(save.id)"
              :title="save.fileName"
              :aria-disabled="isOperating(save.id)"
              @click="handleSaveClick(save, $event)"
              @contextmenu="contextMenu.open($event, {kind: 'save', save})"
            >
              <Archive :size="24" :stroke-width="1.7" />
            </ResourceCard>
          </div>
        </div>
      </section>

      <!-- ~ 本机：机甲标签（托管 .mecha 涂装与外骨骼目录） -->
      <section v-else-if="activeTab === 'mechas'" key="mechas" class="environment-panel">
        <div class="environment-toolbar">
          <n-input
            v-model:value="mechaSearch"
            class="environment-search"
            size="small"
            clearable
            placeholder="搜索机甲"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索机甲'}"
          >
            <template #prefix>
              <Search :size="14" :stroke-width="1.8" />
            </template>
          </n-input>

          <div class="environment-toolbar-actions">
            <button
              type="button"
              class="env-ghost-trigger"
              :disabled="isOperating('import:mecha')"
              @click="env.selectAndImportMechas()"
            >
              <Upload :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>导入机甲</span>
            </button>
            <button
              type="button"
              class="env-ghost-trigger"
              @click="env.selectAndSetEnvironmentRootDirectory('mecha')"
            >
              <span>选择目录</span>
            </button>
            <button
              type="button"
              class="env-ghost-trigger"
              @click="env.openMechaDirectory()"
            >
              <FolderOpen :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>打开目录</span>
            </button>
            <span class="environment-toolbar-divider" aria-hidden="true"></span>
            <button
              type="button"
              class="environment-sync-button"
              :disabled="isSyncingActiveTab"
              :title="syncButtonLabel"
              :aria-label="syncButtonLabel"
              :aria-busy="isSyncingActiveTab"
              @click="syncActiveTab"
            >
              <RefreshCw :size="15" :stroke-width="1.8" :class="{'is-spinning': isSyncingActiveTab}" />
            </button>
          </div>
        </div>

        <div class="environment-scroll" @contextmenu="openAssetContextMenu($event, {kind: 'mecha-space'})">
          <div v-if="!isLoadingMechas && mechas.length === 0" class="environment-empty">
            <Bot :size="26" :stroke-width="1.7" />
            <p v-if="mechaSearch.trim()">没有匹配的机甲文件。</p>
            <p v-else-if="overview?.mechaRoot && !overview.mechaRoot.exists">
              {{ overview.mechaRoot.message || '未发现游戏机甲目录' }}，可以
              <button type="button" @click="env.selectAndSetEnvironmentRootDirectory('mecha')">手动选择机甲目录</button>。
            </p>
            <p v-else>
              机甲目录里还没有 <code class="type-mono">.mecha</code> 文件，点击
              <button type="button" @click="env.selectAndImportMechas()">导入机甲</button>
              或前往资源市场一键导入。
            </p>
          </div>
          <div v-else class="environment-grid is-mecha">
            <MechaCard
              v-for="mecha in mechas"
              :key="mecha.id"
              :mecha="mecha"
              :date-text="formatCompactAssetDate(mecha.lastModifiedAt)"
              :operating="isOperating(mecha.id)"
              :title="`${mecha.relativePath || mecha.fileName}（左键预览机甲，右键查看更多操作）`"
              :aria-disabled="isOperating(mecha.id)"
              @click="handleMechaClick(mecha)"
              @contextmenu="openAssetContextMenu($event, {kind: 'mecha', item: mecha})"
            />
          </div>
        </div>
      </section>

      <!-- ~ 本机：球壳标签（便携库托管 DYBP: 戴森球壳，左键 3D 预览） -->
      <section v-else key="shells" class="environment-panel">
        <div class="environment-toolbar">
          <n-input
            v-model:value="shellSearch"
            class="environment-search"
            size="small"
            clearable
            placeholder="搜索戴森球壳"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索戴森球壳'}"
          >
            <template #prefix>
              <Search :size="14" :stroke-width="1.8" />
            </template>
          </n-input>

          <div class="environment-toolbar-actions">
            <button
              type="button"
              class="env-ghost-trigger"
              :disabled="isOperating('import:shell')"
              @click="env.selectAndImportShellFiles()"
            >
              <Upload :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>导入文件</span>
            </button>
            <button
              type="button"
              class="env-ghost-trigger"
              :disabled="isOperating('import:shell')"
              @click="openShellQuickImport"
            >
              <ClipboardPaste :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>粘贴球壳码</span>
            </button>
            <button
              type="button"
              class="env-ghost-trigger"
              @click="env.openShellDirectory()"
            >
              <FolderOpen :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>打开目录</span>
            </button>
            <span class="environment-toolbar-divider" aria-hidden="true"></span>
            <button
              type="button"
              class="environment-sync-button"
              :disabled="isSyncingActiveTab"
              :title="syncButtonLabel"
              :aria-label="syncButtonLabel"
              :aria-busy="isSyncingActiveTab"
              @click="syncActiveTab"
            >
              <RefreshCw :size="15" :stroke-width="1.8" :class="{'is-spinning': isSyncingActiveTab}" />
            </button>
          </div>
        </div>

        <div class="environment-scroll" @contextmenu="openAssetContextMenu($event, {kind: 'shell-space'})">
          <div v-if="!isLoadingShells && shells.length === 0" class="environment-empty">
            <Orbit :size="26" :stroke-width="1.7" />
            <p v-if="shellSearch.trim()">没有匹配的戴森球壳。</p>
            <p v-else>
              本机球壳库里还没有内容，可以
              <button type="button" @click="env.selectAndImportShellFiles()">导入文件</button>
              或
              <button type="button" @click="openShellQuickImport">粘贴 DYBP: 球壳码</button>
              保存，左键卡片即可 3D 预览并随时复制编码。
            </p>
          </div>
          <div v-else class="environment-grid">
            <ResourceCard
              v-for="shell in shells"
              :key="shell.id"
              :name="shell.name"
              :meta="formatFileSize(shell.sizeBytes)"
              :status="formatCompactAssetDate(shell.lastModifiedAt)"
              tone="default"
              :operating="isOperating(shell.id)"
              :title="`${shell.fileName}（左键 3D 预览球壳，右键复制编码或查看更多操作）`"
              :aria-disabled="isOperating(shell.id)"
              @click="handleShellClick(shell)"
              @contextmenu="openAssetContextMenu($event, {kind: 'shell', item: shell})"
            >
              <Orbit :size="24" :stroke-width="1.7" />
            </ResourceCard>
          </div>
        </div>
      </section>
    </PageTransition>

    <!-- ~ 原有右键菜单（模组 / 蓝图 / 存档） -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="envContextMenu.visible"
      :x="envContextMenu.x"
      :y="envContextMenu.y"
      :options="envContextMenuOptions"
      @clickoutside="contextMenu.close"
      @select="handleContextMenuSelect"
    />

    <!-- ~ 机甲 / 球壳右键菜单 -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="assetContextMenu.visible"
      :x="assetContextMenu.x"
      :y="assetContextMenu.y"
      :options="assetContextMenuOptions"
      @clickoutside="closeAssetContextMenu"
      @select="handleAssetContextMenuSelect"
    />

    <!-- ~ 单字段输入弹窗 -->
    <n-modal
      v-model:show="textDialog.visible"
      preset="dialog"
      :title="textDialog.title"
      :positive-text="textDialog.positiveText"
      negative-text="取消"
      :positive-button-props="{type: 'primary', loading: textDialog.isSubmitting, disabled: textDialog.isSubmitting}"
      :negative-button-props="{disabled: textDialog.isSubmitting}"
      :mask-closable="!textDialog.isSubmitting"
      @positive-click="dialogs.submitTextDialog"
    >
      <label class="environment-field">
        <span>{{ textDialog.label }}</span>
        <n-input
          v-model:value="textDialog.value"
          :placeholder="textDialog.placeholder"
          clearable
          @keyup.enter="dialogs.submitTextDialog"
        />
      </label>
    </n-modal>

    <!-- ~ 蓝图快速导入弹窗 -->
    <n-modal
      v-model:show="quickImportDialog.visible"
      preset="dialog"
      title="快速导入"
      positive-text="导入"
      negative-text="取消"
      :positive-button-props="{type: 'primary', loading: quickImportDialog.isSubmitting, disabled: quickImportDialog.isSubmitting}"
      :negative-button-props="{disabled: quickImportDialog.isSubmitting}"
      :mask-closable="!quickImportDialog.isSubmitting"
      @positive-click="dialogs.submitQuickImportDialog"
    >
      <div class="environment-field-group">
        <label class="environment-field">
          <span>蓝图名称</span>
          <n-input v-model:value="quickImportDialog.name" placeholder="输入蓝图名称" clearable />
        </label>
        <label class="environment-field">
          <span>蓝图编码</span>
          <n-input
            v-model:value="quickImportDialog.code"
            class="type-mono"
            type="textarea"
            placeholder="粘贴蓝图编码"
            :autosize="{minRows: 5, maxRows: 9}"
          />
        </label>
      </div>
    </n-modal>

    <!-- ~ 球壳快速粘贴导入弹窗 -->
    <n-modal
      v-model:show="shellQuickImport.visible"
      preset="dialog"
      title="粘贴戴森球壳码"
      positive-text="导入球壳"
      negative-text="取消"
      :positive-button-props="{type: 'primary', loading: shellQuickImport.isSubmitting, disabled: shellQuickImport.isSubmitting}"
      :negative-button-props="{disabled: shellQuickImport.isSubmitting}"
      :mask-closable="!shellQuickImport.isSubmitting"
      @positive-click="submitShellQuickImport"
    >
      <div class="environment-field-group">
        <label class="environment-field">
          <span>球壳名称</span>
          <n-input v-model:value="shellQuickImport.name" placeholder="例如：高密六边形满壳模板" clearable />
        </label>
        <label class="environment-field">
          <span>球壳编码（DYBP:）</span>
          <n-input
            v-model:value="shellQuickImport.code"
            class="type-mono"
            type="textarea"
            placeholder="粘贴以 DYBP: 开头的戴森球壳编码…"
            :autosize="{minRows: 5, maxRows: 9}"
          />
        </label>
      </div>
    </n-modal>

    <!-- ~ 确认弹窗 -->
    <n-modal
      v-model:show="confirmDialog.visible"
      preset="dialog"
      :title="confirmDialog.title"
      :positive-text="confirmDialog.positiveText"
      negative-text="取消"
      :positive-button-props="{
        type: confirmDialog.isDanger ? 'error' : 'primary',
        loading: confirmDialog.isSubmitting,
        disabled: confirmDialog.isSubmitting,
      }"
      :negative-button-props="{disabled: confirmDialog.isSubmitting}"
      :mask-closable="!confirmDialog.isSubmitting"
      @positive-click="dialogs.submitConfirmDialog"
    >
      <p class="environment-confirm-text">{{ confirmDialog.content }}</p>
    </n-modal>

    <!-- ~ 内置机甲高清预览弹窗 -->
    <MechaPreviewModal
      v-model:show="mechaPreviewVisible"
      :asset="mechaPreviewAsset"
      :load-preview="env.getMechaPreview"
      @after-leave="handleMechaPreviewAfterLeave"
      @open-directory="env.openMechaDirectory()"
      @delete="confirmDeleteMecha($event)"
    />

    <!-- ~ 内置 3D 球壳预览抽屉 -->
    <ShellPreviewDrawer
      v-model:show="shellPreviewVisible"
      :active="isPageActive"
      :asset="shellPreviewAsset"
      :initial-expand-code="shellPreviewExpandCode"
      :load-preview="env.getShellPreview"
      @after-leave="handleShellPreviewAfterLeave"
      @copy-code="env.copyShellCode($event)"
      @open-directory="env.openShellDirectory()"
      @delete="confirmDeleteShell($event)"
    />

    <!-- ~ 资源库模组详情 -->
    <!-- * 说明：展示本机资源库模组元信息、BepInEx 5 落位与前置状态、以及按需展开的原始 Manifest -->
    <!-- * 交互：弹窗内容区独立滚动，标题栏固定；路径映射与原始 Manifest 均支持折叠收放；关闭退场保持快照直至 @after-leave -->
    <!-- * 依赖：依赖 renderedModDetail、modDetailDepReport、CommunityEmojiText 与 ModCompatSection -->
    <!-- * 边界：warning 存在时仍以纯文本展示；说明含 [[emoji:<pack>:<id>]] 时以行内表情渲染；内容超出视口高度时限制在弹窗卡片内滚动 -->
    <n-modal
      v-model:show="modDetailVisible"
      preset="card"
      title="模组详情"
      class="environment-detail-modal is-library-mod"
      content-class="environment-detail-modal-body"
      @after-leave="handleModDetailAfterLeave"
    >
      <n-spin :show="isLoadingModDetail" :size="38" :rotate="false">
        <template #icon><OrbitalLoader size="md" /></template>
        <div v-if="renderedModDetail" class="environment-detail">
          <dl class="environment-detail-grid">
            <dt>名称</dt>
            <dd>{{ renderedModDetail.name }}</dd>
            <template v-if="localBackupIds.has(renderedModDetail.id)">
              <dt>状态</dt>
              <dd>{{ localBackupHint }}</dd>
            </template>
            <dt>版本</dt>
            <dd class="type-mono">{{ renderedModDetail.version || '未知版本' }}</dd>
            <dt>作者</dt>
            <dd>{{ renderedModDetail.author || '未知作者' }}</dd>
            <dt>官网</dt>
            <dd class="type-mono">{{ renderedModDetail.websiteUrl || '未提供' }}</dd>
            <dt>路径</dt>
            <dd class="type-mono">{{ renderedModDetail.libraryPath || '未记录' }}</dd>
            <dt>说明</dt>
            <dd class="environment-detail-description">
              <template v-if="renderedModDetail.warning?.trim()">{{ renderedModDetail.warning }}</template>
              <CommunityEmojiText
                v-else-if="renderedModDetail.description?.trim()"
                :text="renderedModDetail.description"
                :allow-large="false"
              />
              <template v-else>暂无说明</template>
            </dd>
          </dl>

          <ModCompatSection
            :mod-package="renderedModDetail.modPackage"
            :raw-dependencies="detailModRawDeps"
            :report="modDetailDepReport"
            :loading="modDetailDepLoading"
            variant="compact"
            empty-text="未声明前置依赖"
            @search-dependency="searchDependencyInModPage"
          />

          <div class="environment-manifest">
            <div class="environment-manifest__bar">
              <button
                type="button"
                class="environment-manifest__toggle"
                :aria-expanded="modManifestExpanded"
                @click="modManifestExpanded = !modManifestExpanded"
              >
                <span>原始 Manifest</span>
                <ChevronDown
                  :size="13"
                  :stroke-width="1.9"
                  class="environment-manifest__chevron"
                  :class="{'is-open': modManifestExpanded}"
                  aria-hidden="true"
                />
              </button>
              <button
                v-if="modManifestExpanded"
                type="button"
                class="environment-manifest__copy"
                @click="copyModManifest"
              >
                <Check v-if="modManifestCopied" :size="12" :stroke-width="2" aria-hidden="true" />
                <Copy v-else :size="12" :stroke-width="1.9" aria-hidden="true" />
                <span>{{ modManifestCopied ? '已复制' : '复制' }}</span>
              </button>
            </div>
            <pre v-if="modManifestExpanded" class="environment-code type-mono">{{ renderedModDetail.rawManifest || '{}' }}</pre>
          </div>
        </div>
      </n-spin>
    </n-modal>

    <!-- ~ 市场模组详情 -->
    <!-- * 说明：展示已安装市场模组的版本、目录与包含组件信息，关闭退场期间保持快照直至 @after-leave 防弹窗缩扁变形 -->
    <!-- * 交互：支持处理冲突、放弃更新与卸载模组；退场动画期间忽略过期操作 -->
    <!-- * 依赖：依赖 renderedInstalledPackage、renderedPackageUpdateTask 与 installed -->
    <!-- * 边界：卸载完成自动关闭时保留内容快照至退场结束，避免高度瞬间塌陷 -->
    <n-modal
      v-model:show="packDetailVisible"
      preset="card"
      title="市场模组详情"
      class="environment-detail-modal"
      content-class="environment-detail-modal-body"
      @after-leave="handlePackDetailAfterLeave"
    >
      <div v-if="renderedInstalledPackage" class="environment-detail">
        <dl class="environment-detail-grid">
          <dt>名称</dt>
          <dd>{{ packTitle(renderedInstalledPackage) }}</dd>
          <template v-if="isBackedUpPackage(renderedInstalledPackage)">
            <dt>状态</dt>
            <dd>已备份。{{ backupHint }}</dd>
          </template>
          <dt>版本</dt>
          <dd class="type-mono">{{ renderedInstalledPackage.version || '未知版本' }}</dd>
          <dt>作者</dt>
          <dd>{{ renderedInstalledPackage.author || renderedInstalledPackage.namespace || '未知作者' }}</dd>
          <dt>来源</dt>
          <dd>{{ renderedInstalledPackage.source === 'manual' ? '手动导入' : 'Thunderstore' }}</dd>
          <dt>安装时间</dt>
          <dd>{{ formatDate(renderedInstalledPackage.installedAt) }}</dd>
          <dt>文件</dt>
          <dd class="type-display">{{ renderedInstalledPackage.fileCount }} 个 · {{ formatFileSize(renderedInstalledPackage.sizeBytes) }}</dd>
          <dt>说明</dt>
          <dd>{{ renderedInstalledPackage.description || '暂无说明' }}</dd>
        </dl>
        <div class="environment-detail-section is-separated">
          <span>插件目录</span>
          <ul v-if="renderedInstalledPackage.pluginDirs.length > 0" class="environment-plain-list">
            <li v-for="dir in renderedInstalledPackage.pluginDirs" :key="dir" class="type-mono">{{ dir }}</li>
          </ul>
          <p v-else>没有写入 plugins 目录的文件</p>
        </div>
        <div class="environment-detail-section is-separated">
          <span>包含组件</span>
          <ul v-if="renderedInstalledPackage.components.length > 0" class="environment-plain-list">
            <li v-for="component in renderedInstalledPackage.components" :key="component.componentKey">
              <span>{{ component.displayName || component.name || component.componentKey }}</span>
              <em v-if="component.version" class="type-mono">{{ component.version }}</em>
            </li>
          </ul>
          <p v-else>没有组件记录</p>
        </div>
      </div>
      <template #footer>
        <div class="environment-detail-actions">
          <template v-if="renderedInstalledPackage && renderedPackageUpdateTask?.conflict">
            <n-button
              type="primary"
              secondary
              :disabled="hasActiveOperation"
              @click="selectedInstalledPackage && installed.repairPackageUpdate(selectedInstalledPackage.packageKey)"
            >
              处理冲突
            </n-button>
            <n-button
              type="error"
              secondary
              :disabled="hasActiveOperation"
              @click="selectedInstalledPackage && installed.abandonPackageUpdate(selectedInstalledPackage.packageKey)"
            >
              放弃本次操作
            </n-button>
          </template>
          <n-button
            type="error"
            secondary
            :disabled="hasActiveOperation || isBackedUpPackage(renderedInstalledPackage)"
            :title="isBackedUpPackage(renderedInstalledPackage) ? backupHint : undefined"
            :loading="renderedInstalledPackage ? uninstallingPackageKeys[renderedInstalledPackage.packageKey] : false"
            @click="uninstallSelectedPackage"
          >
            卸载模组
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- ~ 工厂蓝图详情（基于蓝图工程报告视图） -->
    <BlueprintReportModal
      v-if="blueprintReportMounted"
      v-model:show="factoryBlueprintReportVisible"
      :code="factoryBlueprintReportCode"
      :title="factoryBlueprintReportTitle"
      :loading="isLoadingBlueprintDetail"
      :active="isPageActive"
      heading="蓝图详情"
    >
      <template #header-actions>
        <n-button
          v-if="selectedBlueprintDetail && !isSphereBlueprintDetail"
          size="tiny"
          secondary
          @click="openBlueprintInGenerator"
        >
          在生成器中打开
        </n-button>
      </template>
    </BlueprintReportModal>

    <!-- ~ 戴森球蓝图详情抽屉 -->
    <n-drawer v-if="isPageActive" v-model:show="sphereBlueprintDetailVisible" width="50vw" placement="right" :trap-focus="false">
      <n-drawer-content closable body-content-style="padding: 0; height: 100%; overflow: hidden;">
        <template #header>
          <div class="blueprint-detail-header">
            <strong>蓝图详情</strong>
            <span v-if="selectedBlueprintDetail" class="blueprint-detail-meta">
              {{ blueprintDetailSummary }}
            </span>
          </div>
        </template>
        <n-spin :show="isLoadingBlueprintDetail" :size="38" :rotate="false" class="blueprint-detail-spin" content-style="height: 100%;">
          <template #icon><OrbitalLoader size="md" /></template>
          <div v-if="selectedBlueprintDetail?.sphere" class="blueprint-detail-body">
            <SpherePreviewPanel :blueprint="selectedBlueprintDetail.sphere" />
          </div>
        </n-spin>
      </n-drawer-content>
    </n-drawer>
  </section>
</template>

<style scoped lang="scss">
@use '../../components/dysonSphere/environment/environment-page';
</style>
