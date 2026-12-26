<script setup lang="ts">
import {
  AlertCircle,
  CheckCircle2,
  Database,
  Languages,
  RefreshCw,
  Search,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onActivated, onMounted, ref, watch} from 'vue'
import {useRoute} from 'vue-router'
import {verifiedAccountSession} from '../../services/system/account'
import {requestModLibrary} from '../../services/dysonSphere/blueprint-navigation'
import OrbitalLoader from '../../components/common/orbital-loader.vue'
import MarketModalsHost from '../../components/dysonSphere/market/market-modals-host.vue'
import MarketResourceGrid from '../../components/dysonSphere/market/market-resource-grid.vue'
import ModPackCard from '../../components/dysonSphere/mod/pack-card.vue'
import ModPackDialog from '../../components/dysonSphere/mod/pack-dialog.vue'
import {backupHint} from '../../services/dysonSphere/mod/installed-mod-repository'
import {useModPageState} from '../../composables/dysonSphere/useModPageState'

definePage({ meta: { layout: 'main', title: '模组', keepAlive: true } })

const loadMoreTarget = ref<HTMLElement | null>(null)
const {
  activeMarketTab,
  modCategories,
  selectedModCategoryId,
  modMetaMap,
  modKey,
  modVoteThreshold,
  modActionKeys,
  resolveModCategories,
  toggleModLike,
  voteModCategories,
  marketUnsupported,
  community,
  communityMods,
  communityPage,
  communityPageSize,
  communityTotal,
  communityLoading,
  refreshCommunityMods,
  showChinese,
  titleText,
  descriptionText,
  translationStatus,
  retryTranslation,
  setDescriptionVisible,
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
  hasActiveModOperation,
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
  bepinExStatusTitle,
  bepinExStatusDescription,
  packageLoadError,
  isLoadingPackages,
  openPack,
  handleUninstall,
  openConflictDialog,
  cancelInstall,
  handleInstall,
  refreshPackages,
  handleSourceChange,
  installBepInExFromModPage,
  resolveCoverUrl,
} = useModPageState(loadMoreTarget)

const message = useMessage()
const route = useRoute()

// 说明：承接市场详情与本机环境模组详情「去模组页搜」携带的 ?q= 参数，切至 Thunderstore 搜索前置依赖。
async function applyDependencySearchQuery(): Promise<void> {
  const raw = route.query.q
  const keyword = (Array.isArray(raw) ? raw[0] : raw)?.trim() || ''
  if (!keyword) return
  const sourceChanged = selectedSource.value !== 'thunderstore'
  activeMarketTab.value = 'thunderstore'
  selectedSource.value = 'thunderstore'
  searchKeyword.value = keyword
  const nextQuery = {...route.query}
  delete nextQuery.q
  void router.replace({query: nextQuery})
  if (sourceChanged) {
    await handleSourceChange()
  }
}

watch(() => route.query.q, () => { void applyDependencySearchQuery() })
onMounted(() => { void applyDependencySearchQuery() })
onActivated(() => { void applyDependencySearchQuery() })

// =============== 统一来源下拉（Thunderstore / 社区模组 / 手动导入） ===============
// 说明：复用原版顶栏右侧来源下拉承接来源切换，不在左侧增加多余分段胶囊，也不放置创作上传按钮。
const combinedSourceValue = computed(() => (
  activeMarketTab.value === 'community' ? 'community' : selectedSource.value
))

const combinedSourceOptions = computed(() => [
  {label: 'Thunderstore', value: 'thunderstore'},
  {label: '社区模组', value: 'community'},
  ...sourceOptions.filter((opt) => opt.value !== 'thunderstore'),
])

const combinedSourceLabel = computed(() => (
  combinedSourceOptions.value.find((item) => item.value === combinedSourceValue.value)?.label || '选择来源'
))

async function handleCombinedSourceChange(value: string): Promise<void> {
  // 手动导入只是前往本机资源的入口，保留当前市场与搜索结果，等用户自己选择文件。
  if (value === 'manual') {
    requestModLibrary()
    await router.push('/dysonSphere/environment')
    return
  }
  if (value === 'community') {
    activeMarketTab.value = 'community'
    return
  }
  const switchingFromCommunity = activeMarketTab.value !== 'thunderstore'
  const sourceChanged = selectedSource.value !== value
  activeMarketTab.value = 'thunderstore'
  if (sourceChanged) {
    selectedSource.value = value
    await handleSourceChange()
  } else if (switchingFromCommunity && packageList.value.length === 0) {
    await refreshPackages(false)
  }
}

const selectedPackCategories = computed(() => (
  selectedPack.value ? resolveModCategories(selectedPack.value) : []
))

const selectedPackMeta = computed(() => (
  selectedPack.value ? modMetaMap.value[modKey(selectedPack.value)] : undefined
))

const selectedPackActionBusy = computed(() => (
  selectedPack.value ? modActionKeys.value.has(modKey(selectedPack.value)) : false
))

const selectedBackup = computed(() => Boolean(selectedPack.value && backedUpPackageKeys.value.has(selectedPack.value.key)))
const installDisabledHint = computed(() => (
  canOpenModPage.value
    ? '需要优先安装 BepInEx 后才能安装模组。'
    : '请先在游戏设置中配置《戴森球计划》目录后再安装模组。'
))

const hasCommunityFilters = computed(() => Boolean(searchKeyword.value.trim() || selectedModCategoryId.value > 0))

const translateTooltipText = computed(() => {
  if (activeMarketTab.value === 'community') return '社区模组默认以中文发布'
  if (showChinese.value) return '显示原文'
  return verifiedAccountSession.value ? '显示中文' : '登录账号后可显示中文'
})

function resetCommunityFilters(): void {
  searchKeyword.value = ''
  selectedModCategoryId.value = 0
  community.sortBy.value = 'latest'
}

// 说明：翻译依赖已验证的账号会话；未登录时给出提示而不是静默无反应，关闭翻译始终允许。
function toggleChinese(): void {
  if (!showChinese.value && !verifiedAccountSession.value) {
    message.warning('请先登录账号，再使用中文翻译')
    return
  }
  showChinese.value = !showChinese.value
}
</script>

<template>
  <!-- ~ 模组市场页面 -->
  <!-- * 说明：保持原版通透单行工具栏（BepInEx 状态条 + 翻译 + 搜索 + 来源下拉 + 刷新）； -->
  <!--         Thunderstore 沿用高密度方卡，社区模组采用无外框通透画廊卡，创作上传归口至社区个人页 -->
  <!-- * 交互：未配置游戏路径或未登录均可自由浏览模组，点击安装/导入/互动时再触发前置引导 -->
  <!-- * 依赖：依赖 useModPageState 收敛的 Marketplace / Installer / BepInEx 与社区模组查询状态 -->
  <!-- * 边界：模组页只做浏览、筛选、互动与安装/导入；旧版服务器连接时自动平滑降级 -->
  <section class="mod-page" aria-label="模组">
    <div class="mod-page-body">
      <!-- ~ 原版单行透明工具栏（34px 控件基线） -->
      <div class="mod-toolbar">
        <div v-if="isCheckingGamePath" class="mod-bepinex is-checking" role="status">
          <OrbitalLoader size="xs" tone="inherit" class="mod-bepinex-icon" />
          <span class="mod-bepinex-title">正在检测游戏路径</span>
          <span class="mod-bepinex-desc">正在确认 DSPGAME.exe 目录状态…</span>
        </div>
        <div v-else-if="!canOpenModPage" class="mod-bepinex is-missing" role="status">
          <AlertCircle :size="15" :stroke-width="1.9" class="mod-bepinex-icon" />
          <span class="mod-bepinex-title">未配置游戏路径</span>
          <span class="mod-bepinex-desc" title="未检测到 DSPGAME.exe，可浏览和导入本机资源，安装或启用前请配置游戏目录。">
            可浏览和导入本机资源，安装或启用前请配置游戏目录。
          </span>
          <n-button
            class="mod-bepinex-action"
            size="tiny"
            secondary
            @click="router.push('/dysonSphere/settings')"
          >
            前往设置
          </n-button>
        </div>
        <div v-else class="mod-bepinex" :class="isBepInExInstalled ? 'is-ready' : 'is-missing'" role="status">
          <OrbitalLoader v-if="isCheckingBepInEx" size="xs" tone="inherit" class="mod-bepinex-icon" />
          <CheckCircle2 v-else-if="isBepInExInstalled" :size="15" :stroke-width="1.9" class="mod-bepinex-icon" />
          <AlertCircle v-else :size="15" :stroke-width="1.9" class="mod-bepinex-icon" />
          <span class="mod-bepinex-title">{{ bepinExStatusTitle }}</span>
          <span class="mod-bepinex-desc" :title="bepinExStatusDescription">{{ bepinExStatusDescription }}</span>
          <n-button
            v-if="!isBepInExInstalled && !isCheckingBepInEx"
            class="mod-bepinex-action"
            size="tiny"
            type="primary"
            :loading="isInstallingBepInEx"
            @click="installBepInExFromModPage"
          >
            安装 BepInEx
          </n-button>
        </div>

        <div class="mod-toolbar-actions">
          <n-tooltip>
            <template #trigger>
              <n-button
                secondary
                class="mod-language-toggle"
                :class="{'is-active': showChinese && activeMarketTab === 'thunderstore'}"
                :disabled="activeMarketTab === 'community'"
                :aria-pressed="showChinese && activeMarketTab === 'thunderstore'"
                :aria-label="translateTooltipText"
                @click="toggleChinese"
              >
                <template #icon>
                  <Languages :size="16" :stroke-width="1.8" />
                </template>
              </n-button>
            </template>
            {{ translateTooltipText }}
          </n-tooltip>

          <n-input
            v-model:value="searchKeyword"
            class="mod-search"
            clearable
            :placeholder="activeMarketTab === 'community' ? '搜索社区模组' : '搜索模组'"
            :input-props="{spellcheck: false, autocomplete: 'off', 'aria-label': '搜索模组'}"
            @keyup.enter="activeMarketTab === 'community' && community.submitSearch()"
          >
            <template #prefix>
              <Search :size="15" :stroke-width="1.8" />
            </template>
          </n-input>

          <n-popselect
            :value="combinedSourceValue"
            :options="combinedSourceOptions"
            trigger="click"
            @update:value="handleCombinedSourceChange"
          >
            <n-button secondary aria-label="切换模组来源">
              <template #icon>
                <Database :size="15" :stroke-width="1.8" />
              </template>
              {{ combinedSourceLabel }}
            </n-button>
          </n-popselect>

          <n-button
            secondary
            :loading="activeMarketTab === 'community' ? communityLoading : isLoadingPackages"
            @click="activeMarketTab === 'community' ? refreshCommunityMods() : refreshPackages()"
          >
            <template #icon>
              <RefreshCw :size="15" :stroke-width="1.8" />
            </template>
            刷新
          </n-button>
        </div>
      </div>

      <!-- ~ 列表外的待决冲突 -->
      <!-- * 说明：搜索、分页或其他来源隐藏卡片时，仍可打开处理弹窗并终止本次安装。 -->
      <!-- * 依赖：任务 key 来自安装器快照，与市场列表是否加载成功无关。 -->
      <div v-for="task in hiddenPackageConflicts" :key="task.key" class="mod-list-error mb-3" role="status">
        <AlertCircle :size="16" :stroke-width="1.8" class="shrink-0" />
        <span class="mod-list-error-text break-all">模组「{{ task.title }}」有待处理的文件冲突。</span>
        <n-button size="tiny" secondary :disabled="hasActiveModOperation" @click="openConflictDialog(task.key, true)">
          处理冲突
        </n-button>
      </div>

      <!-- ~ Thunderstore 原生高密度方卡网格 -->
      <template v-if="activeMarketTab === 'thunderstore'">
        <div class="mod-grid">
          <ModPackCard
            v-for="pack in packageList"
            :key="pack.key"
            :package-key="pack.key"
            :title="titleText(pack)"
            :description="descriptionText(pack)"
            :translation-status="translationStatus(pack)"
            :image-url="resolveCoverUrl(pack.coverUrl)"
            :file-count="pack.dependencyCount || pack.dependencies?.length || 0"
            :download-count="pack.downloadCount || 0"
            :author="pack.author || pack.namespace || ''"
            :installed="installedPackageKeys[pack.key] || false"
            :backed-up="backedUpPackageKeys.has(pack.key)"
            :installing="installingPackageKeys[pack.key] || false"
            :cancellable="cancellablePackageKeys.has(pack.key)"
            :failed="failedPackageKeys[pack.key] || false"
            :conflicted="Boolean(packageConflicts[pack.key])"
            :progress="packageProgress[pack.key] || 0"
            :progress-status="packageProgressStatus[pack.key] || ''"
            :download-speed="packageDownloadSpeeds[pack.key] || ''"
            :failure-message="packageFailureMessages[pack.key] || ''"
            :categories="resolveModCategories(pack)"
            :like-count="modMetaMap[modKey(pack)]?.likeCount ?? 0"
            :liked="Boolean(modMetaMap[modKey(pack)]?.likedByMe)"
            :like-busy="modActionKeys.has(modKey(pack))"
            :show-community-meta="!marketUnsupported"
            @open="openPack"
            @uninstall="handleUninstall"
            @repair="(key) => openConflictDialog(key, true)"
            @cancel="cancelInstall"
            @description-visible="setDescriptionVisible"
            @retry-translation="retryTranslation(pack)"
            @toggle-like="toggleModLike(pack)"
          />

          <template v-if="isLoadingPackages && packageList.length === 0">
            <div v-for="index in 14" :key="`skeleton-${index}`" class="mod-skeleton" aria-hidden="true">
              <div class="mod-skeleton-head">
                <span class="mod-skeleton-line is-title"></span>
                <span class="mod-skeleton-line"></span>
                <span class="mod-skeleton-line is-short"></span>
              </div>
              <div class="mod-skeleton-media"></div>
            </div>
          </template>
        </div>

        <div class="mod-list-status">
          <div v-if="packageLoadError && packageList.length === 0" class="mod-list-error" role="alert">
            <AlertCircle :size="16" :stroke-width="1.8" class="shrink-0" />
            <span class="mod-list-error-text">{{ packageLoadError }}</span>
            <n-button size="small" type="error" secondary @click="() => refreshPackages()">重试</n-button>
          </div>
          <div v-else-if="!isLoadingPackages && packageList.length === 0" class="mod-list-empty">
            {{ searchKeyword.trim() || selectedModCategoryId > 0 ? '当前筛选条件下没有找到匹配的模组。' : '暂无可用模组。' }}
          </div>
          <p v-else class="mod-list-tip" aria-live="polite">
            <OrbitalLoader v-if="isLoadingPackages" size="xs" inline label="正在加载模组…" />
            <span v-else-if="packageLoadError">{{ packageLoadError }}</span>
            <span v-else-if="hasLoadedAllPackages">已经到底了。</span>
            <span v-else>继续向下滚动加载更多。</span>
          </p>
          <div ref="loadMoreTarget" class="mod-load-sentinel"></div>
        </div>
      </template>

      <!-- ~ 社区模组无外框画廊网格（只浏览、点赞、评价与一键导入，创作上传归口社区个人页） -->
      <div v-else class="mod-community-grid">
        <MarketResourceGrid
          :items="communityMods"
          :total="communityTotal"
          :page="communityPage"
          :page-size="communityPageSize"
          :loading="communityLoading"
          :market-unsupported="marketUnsupported"
          :error-message="community.errorMessage.value"
          :busy-keys="community.busy.value"
          :get-cover-url="community.getCoverURL"
          :get-import-status="community.getImportStatus"
          :show-type-badge="false"
          :has-filter="hasCommunityFilters"
          empty-title="暂无符合条件的社区模组"
          empty-desc="可以调整分类或关键词筛选，或前往「社区 → 个人 → 我的资源」发布自制模组。"
          @open="community.openDetail($event)"
          @toggle-like="community.toggleLike($event)"
          @update:page="community.page.value = $event"
          @refresh="refreshCommunityMods()"
          @reset-filters="resetCommunityFilters"
        />
      </div>
    </div>

    <!-- ~ Thunderstore 模组详情弹窗（平面分区：点赞 + 分类投票建议） -->
    <ModPackDialog
      v-model:show="dialogVisible"
      :pack="selectedPack"
      :translated-title="titleText(selectedPack)"
      :translated-description="descriptionText(selectedPack)"
      :translation-status="translationStatus(selectedPack)"
      :installed="selectedPack ? installedPackageKeys[selectedPack.key] || false : false"
      :installing="selectedPack ? installingPackageKeys[selectedPack.key] || false : false"
      :conflicted="selectedPack ? Boolean(packageConflicts[selectedPack.key]) : false"
      :operation-busy="hasActiveModOperation"
      :can-install="canInstallPackages && !selectedBackup"
      :install-disabled-text="selectedBackup ? '已备份。' + backupHint : installDisabledHint"
      :categories="selectedPackCategories"
      :all-mod-categories="modCategories"
      :meta="selectedPackMeta"
      :vote-threshold="modVoteThreshold"
      :action-busy="selectedPackActionBusy"
      :market-unsupported="marketUnsupported"
      :logged-in="community.loggedIn.value"
      @install="handleInstall"
      @uninstall="handleUninstall"
      @repair="openConflictDialog($event, true)"
      @retry-translation="retryTranslation(selectedPack)"
      @toggle-like="selectedPack && toggleModLike(selectedPack)"
      @vote-categories="selectedPack && voteModCategories(selectedPack, $event)"
    />

    <!-- ~ 社区模组详情/分享/举报弹窗宿主（常驻响应深链，不暴露上传与作者编辑按钮） -->
    <MarketModalsHost :market="community" />
  </section>
</template>

<style scoped lang="scss">
// 铺满主工作区并与论坛/资源市场/资源页左边缘齐平，统一沿用 --ds-page-* Token
.mod-page {
  position: relative;
  width: 100%;
  min-height: 100%;
  padding: var(--ds-page-padding-top) var(--ds-page-padding-x) var(--ds-page-padding-bottom);
  --mod-control-height: 34px;
}

.mod-page-body {
  container: mod-market / inline-size;
}

// =============== 原版单行透明工具栏 ===============
// 说明：保持原版通透吸顶与 34px 控件高度，不铺毛玻璃遮挡深空背景。
.mod-toolbar {
  position: sticky;
  top: 0;
  z-index: 3;
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 8px;
  margin: -12px calc(-1 * var(--ds-page-padding-x)) 4px;
  padding: 12px var(--ds-page-padding-x);
}

.mod-bepinex {
  display: flex;
  box-sizing: border-box;
  height: var(--mod-control-height);
  min-width: 0;
  flex: 1 1 0;
  overflow: hidden;
  align-items: center;
  gap: 8px;
  padding: 0 6px 0 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  font-size: 13px;

  &.is-checking {
    color: var(--ds-text-secondary);
  }

  &.is-ready {
    border-color: var(--ds-success-border);
    background: color-mix(in srgb, var(--ds-success) 10%, var(--ds-bg-panel));
    color: var(--ds-success);
  }

  &.is-missing {
    border-color: var(--ds-warning-border);
    background: color-mix(in srgb, var(--ds-warning) 10%, var(--ds-bg-panel));
    color: var(--ds-warning);
  }
}

.mod-bepinex-icon {
  flex-shrink: 0;
}

.mod-bepinex-title {
  flex-shrink: 0;
  font-weight: 700;
}

.mod-bepinex-desc {
  min-width: 0;
  flex: 1 1 auto;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mod-bepinex-action {
  flex-shrink: 0;
}

.mod-toolbar-actions {
  display: flex;
  min-width: 0;
  flex: 0 1 auto;
  align-items: center;
  flex-wrap: nowrap;
  gap: 8px;
  margin-left: auto;
}

.mod-toolbar-actions > * {
  flex-shrink: 0;
}

.mod-toolbar-actions > .mod-search {
  width: 240px;
  min-width: 150px;
  flex: 0 1 240px;
}

.mod-toolbar-actions :deep(.n-input),
.mod-toolbar-actions :deep(.n-button) {
  --n-height: var(--mod-control-height) !important;
  height: var(--mod-control-height);
}

.mod-toolbar-actions :deep(.n-button) {
  --n-color: var(--ds-bg-panel) !important;
  --n-color-hover: var(--ds-bg-panel-elevated) !important;
  --n-color-pressed: var(--ds-bg-shell) !important;
  --n-color-focus: var(--ds-bg-panel-elevated) !important;
}

.mod-toolbar-actions :deep(.mod-language-toggle) {
  width: var(--mod-control-height);
  padding: 0;
}

.mod-toolbar-actions :deep(.mod-language-toggle.is-active) {
  --n-color: var(--ds-brand) !important;
  --n-color-hover: var(--ds-brand-hover) !important;
  --n-color-pressed: var(--ds-brand-pressed) !important;
  --n-color-focus: var(--ds-brand-hover) !important;
  --n-text-color: var(--ds-brand-contrast-text) !important;
  --n-text-color-hover: var(--ds-brand-contrast-text) !important;
  --n-text-color-pressed: var(--ds-brand-contrast-text) !important;
  --n-text-color-focus: var(--ds-brand-contrast-text) !important;
  --n-border: 1px solid var(--ds-brand) !important;
  --n-border-hover: 1px solid var(--ds-brand-hover) !important;
  --n-border-pressed: 1px solid var(--ds-brand-pressed) !important;
  --n-border-focus: 1px solid var(--ds-brand-hover) !important;
}

// =============== 高密度模组网格（保留原 4～7 列紧凑结构） ===============
.mod-grid {
  --mod-grid-columns: 4;
  display: grid;
  grid-template-columns: repeat(var(--mod-grid-columns), minmax(0, 1fr));
  gap: 14px;
  transition: opacity 150ms ease;

  &.is-refreshing {
    opacity: 0.72;
  }
}

.mod-community-grid {
  padding-top: 4px;
}

@container mod-market (min-width: 956px) {
  .mod-grid {
    --mod-grid-columns: 5;
  }
}

@container mod-market (min-width: 1150px) {
  .mod-grid {
    --mod-grid-columns: 6;
  }
}

@container mod-market (min-width: 1344px) {
  .mod-grid {
    --mod-grid-columns: 7;
  }
}

.mod-skeleton {
  display: flex;
  aspect-ratio: 1;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  animation: mod-pulse 1.4s ease-in-out infinite;
}

.mod-skeleton-head {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
}

.mod-skeleton-line {
  width: 100%;
  height: 10px;
  border-radius: 2px;
  background: var(--ds-hover-bg);

  &.is-title {
    width: 60%;
    height: 14px;
  }

  &.is-short {
    width: 40%;
  }
}

.mod-skeleton-media {
  flex: 1;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}

// =============== 列表状态与加载提示 ===============
.mod-list-status {
  padding-top: 20px;
}

.mod-list-error {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 13px;
}

.mod-list-error-text {
  flex: 1;
  min-width: 0;
}

.mod-list-empty {
  padding: 36px 0;
  color: var(--ds-text-muted);
  font-size: 13px;
  text-align: center;
}

.mod-list-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 12px;
}

.mod-load-sentinel {
  height: 1px;
}

@media (max-width: 960px) {
  .mod-toolbar {
    flex-wrap: wrap;
  }

  .mod-bepinex {
    flex: 1 1 100%;
  }

  .mod-toolbar-actions {
    width: 100%;
    margin-left: 0;
    justify-content: flex-end;
  }

  .mod-toolbar-actions > .mod-search {
    width: auto;
    flex: 1 1 180px;
  }
}

@keyframes mod-pulse {
  0%,
  100% {
    opacity: 0.92;
  }

  50% {
    opacity: 0.52;
  }
}
</style>
