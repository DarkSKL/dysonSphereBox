<script setup lang="ts">
import {
  AlertCircle,
  Clock,
  Eye,
  EyeOff,
  MoreHorizontal,
  PackageOpen,
  Pencil,
  RotateCcw,
  ServerOff,
  Share2,
  ShieldAlert,
  Star,
  Trash2,
  Upload,
} from '@lucide/vue'
import type {DropdownOption, DropdownProps} from 'naive-ui'
import {computed, h, nextTick, onBeforeUnmount, onDeactivated, ref, watch, type Component, type VNode} from 'vue'
import {useResourceMarket} from '../../../composables/dysonSphere/useResourceMarket'
import {useThemeMode} from '../../../composables/useThemeMode'
import {isBlueprintPack} from '../../../services/community/market'
import type {ResourceState, ResourceSummary} from '../../../types/market'
import {formatFileSize} from '../../../utils/format'
import MarketCover from './market-cover.vue'
import MarketModalsHost from './market-modals-host.vue'
import {
  formatCompactCount,
  formatMarketDate,
  formatRating,
  resourceStateInfo,
  resourceTypeMeta,
} from './market-helpers'

// =============== 社区个人页「我的资源」创作与分享管理台 ===============
// 说明：嵌入本人主页左栏（与「我的帖子」「我的收藏」共用平铺底线风格），承接全部 5 类资源
//       （模组、蓝图/整合包、存档、机甲、球壳）的上传发布、版本更新、状态跟踪、关键词检索、下架与分享卡片导出。
// 交互：提供 6 态软筛选、顶栏关键词检索对齐、行内分享/编辑/更多菜单与二次确认下架弹窗；分享弹窗支持 Canvas PNG 导出。
// 边界：消费 useResourceMarket({ mode: 'creator' })，不消费公共市场深链，不破坏原帖子管理流程。

const props = withDefaults(defineProps<{
  readonly active: boolean
  readonly search?: string
}>(), {
  search: '',
})

const emit = defineEmits<{
  (event: 'clear-search'): void
}>()

const market = useResourceMarket({
  mode: 'creator',
  enabled: () => props.active,
})

const normalizedSearch = computed(() => props.search.trim())
watch(() => props.search, (value) => {
  market.mySearch.value = value
}, {immediate: true})

const {isDarkMode} = useThemeMode()
const modalsHostRef = ref<{openShareFor: (item: ResourceSummary) => void} | null>(null)
const shareCodeModalVisible = ref(false)
const withdrawTarget = ref<ResourceSummary | null>(null)
const deleteTarget = ref<ResourceSummary | null>(null)
const hoveredReasonResourceId = ref<number | null>(null)
const pinnedReasonResourceId = ref<number | null>(null)

const rowContextMenu = ref<{
  visible: boolean
  x: number
  y: number
  item: ResourceSummary | null
}>({
  visible: false,
  x: 0,
  y: 0,
  item: null,
})

const contextMenuThemeOverrides = computed<DropdownProps['themeOverrides']>(() => (
  isDarkMode.value
    ? {
      color: '#0f1624',
      optionTextColor: '#eceef8',
      optionTextColorHover: '#eceef8',
      optionTextColorActive: '#4cc2ff',
      optionColorHover: 'rgb(76 194 255 / 0.12)',
      optionColorActive: 'rgb(76 194 255 / 0.16)',
      dividerColor: 'rgb(140 170 230 / 0.12)',
      borderRadius: '6px',
      padding: '4px',
      fontSizeMedium: '12.5px',
      optionHeightMedium: '30px',
      boxShadow: '0 14px 32px rgba(0, 0, 0, 0.54), 0 0 0 1px rgba(140, 170, 230, 0.22)',
    }
    : {
      color: '#f8f8f8',
      optionTextColor: '#18181a',
      optionTextColorHover: '#18181a',
      optionTextColorActive: '#18181a',
      optionColorHover: 'rgb(0 0 0 / 0.055)',
      optionColorActive: 'rgb(0 0 0 / 0.08)',
      dividerColor: 'rgb(0 0 0 / 0.08)',
      borderRadius: '6px',
      padding: '4px',
      fontSizeMedium: '12.5px',
      optionHeightMedium: '30px',
      boxShadow: '0 10px 26px rgba(0, 0, 0, 0.12), 0 0 0 1px rgba(0, 0, 0, 0.12)',
    }
))

let rowContextMenuSeq = 0

function closeRowContextMenu(): void {
  rowContextMenuSeq += 1
  if (!rowContextMenu.value.visible && !rowContextMenu.value.item) return
  rowContextMenu.value.visible = false
  rowContextMenu.value.item = null
}

function openRowContextMenu(event: MouseEvent, item: ResourceSummary): void {
  event.preventDefault()
  event.stopPropagation()
  const seq = ++rowContextMenuSeq
  rowContextMenu.value.visible = false
  rowContextMenu.value.x = event.clientX
  rowContextMenu.value.y = event.clientY
  rowContextMenu.value.item = item
  void nextTick(() => {
    if (seq === rowContextMenuSeq) {
      rowContextMenu.value.visible = true
    }
  })
}

function handleContextMenuEsc(event: KeyboardEvent): void {
  if (event.key === 'Escape' && rowContextMenu.value.visible) {
    event.preventDefault()
    event.stopPropagation()
    closeRowContextMenu()
  }
}

function handleWindowScroll(): void {
  if (rowContextMenu.value.visible) closeRowContextMenu()
}

watch(
  () => rowContextMenu.value.visible,
  (open) => {
    if (open) {
      window.addEventListener('keydown', handleContextMenuEsc, true)
      window.addEventListener('scroll', handleWindowScroll, true)
    } else {
      window.removeEventListener('keydown', handleContextMenuEsc, true)
      window.removeEventListener('scroll', handleWindowScroll, true)
    }
  },
)

watch([() => props.active, market.myState, market.myPage], () => {
  closeRowContextMenu()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleContextMenuEsc, true)
  window.removeEventListener('scroll', handleWindowScroll, true)
  closeRowContextMenu()
})

onDeactivated(() => {
  closeRowContextMenu()
  withdrawTarget.value = null
  deleteTarget.value = null
  hoveredReasonResourceId.value = null
  pinnedReasonResourceId.value = null
})

const skeletonRows = [
  {titleWidth: '62%', hasStatus: false, metaWidth: '140px'},
  {titleWidth: '48%', hasStatus: true, metaWidth: '124px'},
  {titleWidth: '70%', hasStatus: false, metaWidth: '156px'},
] as const

const overview = computed(() => market.overview.value ?? null)
const totalCount = computed<number | null>(() => (
  overview.value ? overview.value.totalResources : null
))

const stateTabs = computed<Array<{key: ResourceState | ''; label: string; count?: number; alert?: boolean}>>(() => {
  const ov = overview.value
  return [
    {key: '', label: '全部', count: ov?.totalResources},
    {key: 'visible', label: '已上架', count: ov?.visibleCount},
    {key: 'pending', label: '审核中', count: ov?.pendingCount},
    {key: 'manual', label: '待人工'},
    {key: 'rejected', label: '已驳回', count: ov?.rejectedCount, alert: (ov?.rejectedCount ?? 0) > 0},
    {key: 'withdrawn', label: '已下架', count: ov?.withdrawnCount},
    {key: 'takenDown', label: '版务下架'},
  ]
})

function typeDisplayLabel(item: ResourceSummary): string {
  const label = resourceTypeMeta(item.resourceType).shortLabel
  return isBlueprintPack(item) ? `${label} · 整合包` : label
}

function categoryDisplayLabel(item: ResourceSummary): string {
  if (item.resourceType === 'mod' && item.modCategoryNames?.length) {
    return item.modCategoryNames.slice(0, 2).join(' / ')
  }
  return item.categoryName || ''
}

function stateBadgeMeta(state: ResourceState): {label: string; toneClass: string} | null {
  if (state === 'visible') return null
  const info = resourceStateInfo(state)
  const toneClassMap: Record<ResourceState, string> = {
    pending: 'is-pending',
    manual: 'is-manual',
    visible: '',
    rejected: 'is-rejected',
    withdrawn: 'is-withdrawn',
    takenDown: 'is-taken-down',
  }
  return {label: info.label, toneClass: toneClassMap[state]}
}

// =============== 审核/驳回说明角标元数据与交互 ===============
// 说明：为「已驳回」与「待人工复核」资源生成右上角徽标图标、语义色与浮层文案；支持悬停、键盘聚焦与点击查看。
// 边界：其余状态无需展示原因角标；点击外部、失焦或按 Esc 时自动收起固定浮层。
interface ReasonBadgeMeta {
  readonly title: string
  readonly content: string
  readonly toneClass: 'is-rejected' | 'is-manual'
  readonly icon: Component
  readonly ariaLabel: string
}

function reasonBadgeMeta(item: ResourceSummary): ReasonBadgeMeta | null {
  if (item.state === 'rejected') {
    return {
      title: '驳回原因',
      content: item.reviewReason || '未通过内容或封面审核，请修改后重新提交。',
      toneClass: 'is-rejected',
      icon: AlertCircle,
      ariaLabel: '查看驳回原因',
    }
  }
  if (item.state === 'manual') {
    return {
      title: '审核进度',
      content: '已进入人工复核队列，复核完成后将通过站内通知告知。',
      toneClass: 'is-manual',
      icon: Clock,
      ariaLabel: '查看审核进度',
    }
  }
  return null
}

function isReasonPopoverOpen(id: number): boolean {
  return pinnedReasonResourceId.value === id || hoveredReasonResourceId.value === id
}

function handleReasonHoverUpdate(id: number, show: boolean): void {
  if (show) {
    hoveredReasonResourceId.value = id
  } else if (hoveredReasonResourceId.value === id) {
    hoveredReasonResourceId.value = null
  }
}

function handleReasonBadgeFocus(event: FocusEvent, id: number): void {
  const target = event.target as HTMLElement | null
  if (target?.matches?.(':focus-visible')) {
    pinnedReasonResourceId.value = id
  }
}

function closeReasonPopover(id: number): void {
  if (pinnedReasonResourceId.value === id) {
    pinnedReasonResourceId.value = null
  }
  if (hoveredReasonResourceId.value === id) {
    hoveredReasonResourceId.value = null
  }
}

function toggleReasonPopover(id: number): void {
  if (pinnedReasonResourceId.value === id) {
    pinnedReasonResourceId.value = null
    if (hoveredReasonResourceId.value === id) {
      hoveredReasonResourceId.value = null
    }
    return
  }
  pinnedReasonResourceId.value = id
}

function renderMenuIcon(icon: Component, style?: Record<string, string>): () => VNode {
  return () => h(icon, {size: 14, strokeWidth: 1.85, style})
}

function isRowActionBusy(id: number): boolean {
  const pending = market.busy.value
  return pending.has(`withdraw:${id}`) || pending.has(`restore:${id}`) || pending.has(`delete:${id}`)
}

function buildRowMenuOptions(item: ResourceSummary): DropdownOption[] {
  const busy = isRowActionBusy(item.id)
  const primaryGroup: DropdownOption[] = [
    {label: '查看详情', key: 'view', icon: renderMenuIcon(Eye)},
  ]
  if (item.state === 'visible') {
    primaryGroup.push({label: '分享与生成卡片', key: 'share', icon: renderMenuIcon(Share2)})
  }
  if (item.state !== 'takenDown') {
    primaryGroup.push({
      label: item.state === 'rejected' ? '修改并重提' : '编辑 / 发新版本',
      key: 'edit',
      icon: renderMenuIcon(Pencil),
    })
  }

  const lifecycleGroup: DropdownOption[] = []
  const canWithdraw = item.canWithdraw ?? item.state === 'visible'
  const canRestore = item.canRestore ?? item.state === 'withdrawn'
  if (canWithdraw) {
    lifecycleGroup.push({
      label: '下架资源',
      key: 'withdraw',
      icon: renderMenuIcon(EyeOff),
      disabled: busy,
    })
  } else if (canRestore) {
    lifecycleGroup.push({
      label: '重新上架',
      key: 'restore',
      icon: renderMenuIcon(RotateCcw),
      disabled: busy,
    })
  } else if (item.state === 'takenDown') {
    lifecycleGroup.push({
      label: '版务下架 · 不可自行恢复',
      key: 'moderated-info',
      icon: renderMenuIcon(ShieldAlert),
      disabled: true,
    })
  }

  const options: DropdownOption[] = [...primaryGroup]
  if (lifecycleGroup.length > 0) {
    options.push({type: 'divider', key: 'divider-lifecycle'})
    options.push(...lifecycleGroup)
  }
  if (item.canDelete !== false) {
    options.push({type: 'divider', key: 'divider-delete'})
    options.push({
      label: '彻底删除',
      key: 'delete',
      icon: renderMenuIcon(Trash2, {color: 'var(--ds-error)'}),
      disabled: busy,
      props: {style: 'color: var(--ds-error);'},
    })
  }
  return options
}

const rowContextMenuOptions = computed<DropdownOption[]>(() => {
  const target = rowContextMenu.value.item
  if (!target) return []
  const latest = market.myResources.value.find((item) => item.id === target.id) ?? target
  return buildRowMenuOptions(latest)
})

function openShareFor(item: ResourceSummary): void {
  if (item.state !== 'visible') return
  modalsHostRef.value?.openShareFor(item)
}

function handleRowMenuSelect(key: string | number, item: ResourceSummary): void {
  if (key === 'view') {
    market.openDetail(item)
  } else if (key === 'share') {
    openShareFor(item)
  } else if (key === 'edit') {
    void market.beginEdit(item)
  } else if (key === 'withdraw') {
    withdrawTarget.value = item
  } else if (key === 'restore') {
    void market.restoreResource(item.id)
  } else if (key === 'delete') {
    deleteTarget.value = item
  }
}

function handleContextMenuSelect(key: string | number): void {
  const target = rowContextMenu.value.item
  closeRowContextMenu()
  if (!target) return
  const latest = market.myResources.value.find((item) => item.id === target.id) ?? target
  handleRowMenuSelect(key, latest)
}

function handleWithdrawModalShow(open: boolean): void {
  const target = withdrawTarget.value
  if (!open && !(target && market.busy.value.has(`withdraw:${target.id}`))) {
    withdrawTarget.value = null
  }
}

function handleDeleteModalShow(open: boolean): void {
  const target = deleteTarget.value
  if (!open && !(target && market.busy.value.has(`delete:${target.id}`))) {
    deleteTarget.value = null
  }
}

async function confirmWithdraw(): Promise<void> {
  const target = withdrawTarget.value
  if (!target) return
  const result = await market.withdrawResource(target.id)
  if (result) {
    withdrawTarget.value = null
  }
}

async function confirmDelete(): Promise<void> {
  const target = deleteTarget.value
  if (!target) return
  const result = await market.deleteResource(target.id)
  if (result) {
    deleteTarget.value = null
  }
}

function openPublish(): void {
  market.beginPublish('blueprint')
}

function openShareCode(): void {
  shareCodeModalVisible.value = true
}

function refresh(): void {
  void market.refresh()
}

defineExpose({
  openPublish,
  openShareCode,
  refresh,
  totalCount,
  loading: market.myLoading,
  marketUnsupported: market.marketUnsupported,
})
</script>

<template>
  <!-- ~ 社区个人页：我的资源创作管理台 -->
  <!-- * 说明：与「我的帖子」「我的收藏」共享左栏平铺线条语言，展示状态软筛选、我的发布列表与分享/编辑/下架控制 -->
  <!-- * 交互：支持上传 5 类资源、打开 8 位分享码直达、生成 2× Canvas 分享卡片 PNG、编辑发新版本与二次确认下架 -->
  <!-- * 依赖：依赖 useResourceMarket({ mode: 'creator' }) 与 MarketModalsHost(show-owner-actions) -->
  <!-- * 边界：仅已上架资源可生成公开分享卡；未开启市场服务的服务端不可用时展示清晰降级说明 -->
  <div class="creator-panel">
    <!-- 状态软筛选栏（对齐帖子状态栏） -->
    <div v-if="!market.marketUnsupported.value" class="status-bar" role="tablist" aria-label="资源审核状态筛选">
      <button
        v-for="tab in stateTabs"
        :key="tab.key || 'all'"
        type="button"
        role="tab"
        class="status-pill"
        :class="{'is-active': market.myState.value === tab.key}"
        :aria-selected="market.myState.value === tab.key"
        @click="market.myState.value = tab.key"
      >
        <span>{{ tab.label }}</span>
        <span
          v-if="tab.count !== undefined"
          class="pill-count type-display"
          :class="{'is-alert': tab.alert}"
        >
          {{ tab.count }}
        </span>
      </button>
    </div>

    <!-- 服务端未开启降级态 -->
    <div v-if="market.marketUnsupported.value" class="feed-state" role="status">
      <ServerOff :size="24" :stroke-width="1.6" class="state-icon" aria-hidden="true" />
      <p class="state-title">当前服务器暂未开启资源市场服务</p>
      <p class="state-desc">你连接的服务器版本暂不支持资源托管与发布，论坛帖子不受影响。</p>
      <n-button size="small" secondary @click="refresh">重新检测</n-button>
    </div>

    <!-- 错误重试态 -->
    <div v-else-if="market.myError.value && market.myResources.value.length === 0 && !market.myLoading.value" class="feed-state" role="alert">
      <p class="state-desc">{{ market.errorMessage.value || '资源列表加载失败，请稍后重试。' }}</p>
      <n-button size="small" secondary @click="refresh">重新加载</n-button>
    </div>

    <!-- 加载骨架屏 -->
    <ul v-else-if="market.myLoading.value && market.myResources.value.length === 0" class="manage-list" role="status" aria-label="正在加载我的资源">
      <li v-for="(row, idx) in skeletonRows" :key="idx" class="manage-row is-skeleton" aria-hidden="true">
        <div class="manage-row-main">
          <div class="row-thumb is-static">
            <span class="skel-fill ds-skel ds-skel-soft" />
          </div>
          <div class="row-body">
            <div class="row-title-line">
              <span class="ds-skel ds-skel-strong" :style="{width: row.titleWidth, height: '16px'}" />
              <span v-if="row.hasStatus" class="ds-skel ds-skel-soft" style="width: 48px; height: 20px;" />
            </div>
            <div class="row-meta">
              <span class="ds-skel ds-skel-soft" :style="{width: row.metaWidth, height: '12px'}" />
            </div>
          </div>
          <div class="row-actions">
            <span class="skel-more-btn ds-skel ds-skel-soft ds-skel-round" />
          </div>
        </div>
      </li>
    </ul>

    <!-- 空态 -->
    <div v-else-if="market.myResources.value.length === 0" class="feed-state">
      <template v-if="normalizedSearch">
        <p class="state-title">没有找到与「{{ normalizedSearch }}」相关的资源</p>
        <p class="state-desc">尝试缩短关键词，或切换回「全部」状态查看。</p>
        <n-button size="small" secondary @click="emit('clear-search')">清空搜索</n-button>
      </template>
      <template v-else-if="market.myState.value !== ''">
        <p class="state-title">当前状态下没有资源</p>
        <n-button size="small" secondary @click="market.myState.value = ''">查看全部资源</n-button>
      </template>
      <template v-else>
        <PackageOpen :size="26" :stroke-width="1.6" class="state-icon" aria-hidden="true" />
        <p class="state-title">你还没有发布过资源</p>
        <p class="state-desc">支持发布模组、蓝图（含 .zip 整合包）、存档、机甲与戴森球壳，分享短码可直达客户端一键导入。</p>
        <n-button size="small" type="primary" @click="openPublish">
          <template #icon><Upload :size="13.5" :stroke-width="1.85" /></template>
          上传第一个资源
        </n-button>
      </template>
    </div>

    <!-- 我的发布列表 -->
    <template v-else>
      <ul class="manage-list" :class="{'is-refreshing': market.myLoading.value}">
        <li
          v-for="item in market.myResources.value"
          :key="item.id"
          class="manage-row"
          :class="{'is-context-active': rowContextMenu.visible && rowContextMenu.item?.id === item.id}"
          @contextmenu.prevent="openRowContextMenu($event, item)"
        >
          <div class="manage-row-main">
            <div class="row-thumb" @click="market.openDetail(item)">
              <MarketCover
                :resource="item"
                :get-cover-url="market.getCoverURL"
                compact
              />
            </div>

            <div class="row-body">
              <div class="row-title-line">
                <span class="row-type-text">{{ typeDisplayLabel(item) }}</span>
                <button type="button" class="row-title-btn" @click="market.openDetail(item)">
                  {{ item.title }}
                </button>
                <span v-if="item.versionLabel" class="row-version type-mono">{{ item.versionLabel }}</span>
                <span
                  v-if="stateBadgeMeta(item.state)"
                  class="row-status-tag"
                  :class="stateBadgeMeta(item.state)!.toneClass"
                >
                  {{ stateBadgeMeta(item.state)!.label }}
                </span>
              </div>

              <div class="row-meta">
                <span v-if="categoryDisplayLabel(item)" class="meta-item">{{ categoryDisplayLabel(item) }}</span>
                <span v-if="item.fileSize > 0" class="meta-item type-display">{{ formatFileSize(item.fileSize) }}</span>
                <span class="meta-item">更新于 {{ formatMarketDate(item.updatedAt || item.createdAt) }}</span>
                <template v-if="item.state === 'visible'">
                  <span v-if="item.ratingCount > 0" class="meta-item is-rating type-display">
                    <Star :size="11.5" :stroke-width="2" class="rating-star" aria-hidden="true" />
                    {{ formatRating(item.ratingAvg, item.ratingCount) }} ({{ item.ratingCount }})
                  </span>
                  <span class="meta-item type-display">{{ formatCompactCount(item.downloadCount) }} 次下载</span>
                  <span class="meta-item type-display">{{ formatCompactCount(item.likeCount) }} 赞</span>
                </template>
              </div>
            </div>

            <div class="row-actions">
              <n-tooltip>
                <template #trigger>
                  <button
                    type="button"
                    class="row-icon-btn"
                    :disabled="item.state !== 'visible'"
                    aria-label="分享与导出卡片"
                    @click="openShareFor(item)"
                  >
                    <Share2 :size="14.5" :stroke-width="1.8" />
                  </button>
                </template>
                {{ item.state === 'visible' ? '分享短链与导出卡片' : '仅已上架资源可分享' }}
              </n-tooltip>

              <n-tooltip>
                <template #trigger>
                  <button
                    type="button"
                    class="row-icon-btn"
                    :disabled="item.state === 'takenDown'"
                    aria-label="编辑或发新版本"
                    @click="market.beginEdit(item)"
                  >
                    <Pencil :size="14.5" :stroke-width="1.8" />
                  </button>
                </template>
                {{ item.state === 'takenDown' ? '版务下架的资源无法编辑' : item.state === 'rejected' ? '修改并重提' : '编辑 / 发新版本' }}
              </n-tooltip>

              <n-dropdown
                trigger="click"
                placement="bottom-end"
                :options="buildRowMenuOptions(item)"
                :theme-overrides="contextMenuThemeOverrides"
                @select="(key: string | number) => handleRowMenuSelect(key, item)"
              >
                <button
                  type="button"
                  class="row-icon-btn"
                  :disabled="isRowActionBusy(item.id)"
                  title="更多操作"
                  aria-label="更多操作"
                >
                  <MoreHorizontal :size="16" />
                </button>
              </n-dropdown>
            </div>
          </div>

          <!-- ~ 审核/驳回说明右上角徽标 -->
          <!-- * 说明：紧贴列表行右上角渲染语义徽标，替代原底部横条以保持各行高度整齐 -->
          <!-- * 交互：悬停、键盘聚焦或点击打开左侧浮层，展示完整驳回原因或人工复核进度 -->
          <!-- * 依赖：reasonBadgeMeta 与 hoveredReasonResourceId / pinnedReasonResourceId 状态 -->
          <!-- * 边界：仅 rejected / manual 状态渲染，与垂直居中的右侧操作按钮区互不重叠 -->
          <n-popover
            v-if="reasonBadgeMeta(item)"
            trigger="hover"
            placement="left-start"
            :show="isReasonPopoverOpen(item.id)"
            :style="{maxWidth: '300px'}"
            @update:show="(show: boolean) => handleReasonHoverUpdate(item.id, show)"
            @clickoutside="closeReasonPopover(item.id)"
          >
            <template #trigger>
              <button
                type="button"
                class="row-reason-badge"
                :class="[reasonBadgeMeta(item)!.toneClass, {'is-open': isReasonPopoverOpen(item.id)}]"
                :aria-label="reasonBadgeMeta(item)!.ariaLabel"
                :aria-expanded="isReasonPopoverOpen(item.id)"
                @click.stop="toggleReasonPopover(item.id)"
                @focus="handleReasonBadgeFocus($event, item.id)"
                @blur="closeReasonPopover(item.id)"
                @keydown.esc.stop="closeReasonPopover(item.id)"
              >
                <component :is="reasonBadgeMeta(item)!.icon" :size="13" :stroke-width="2" aria-hidden="true" />
              </button>
            </template>
            <div class="reason-popover">
              <div class="reason-popover-head" :class="reasonBadgeMeta(item)!.toneClass">
                <component :is="reasonBadgeMeta(item)!.icon" :size="13.5" :stroke-width="2" aria-hidden="true" />
                <span>{{ reasonBadgeMeta(item)!.title }}</span>
              </div>
              <p class="reason-popover-text">{{ reasonBadgeMeta(item)!.content }}</p>
            </div>
          </n-popover>
        </li>
      </ul>

      <footer v-if="market.myTotal.value > market.myPageSize.value" class="feed-pager">
        <n-pagination
          :page="market.myPage.value"
          :page-size="market.myPageSize.value"
          :item-count="market.myTotal.value"
          size="small"
          @update:page="market.myPage.value = $event"
        />
      </footer>
    </template>

    <!-- ~ 资源行右键扩展选择栏 -->
    <!-- * 说明：与行末「···」菜单共用选项构建函数，右击资源行即可快速查看、分享、编辑、下架/重新上架或彻底删除 -->
    <!-- * 交互：展开期间高亮目标行；滚动、切筛选、翻页或按 Esc 自动关闭 -->
    <!-- * 依赖：rowContextMenu、rowContextMenuOptions 与 contextMenuThemeOverrides -->
    <!-- * 边界：版务下架项展示禁用提示项，仅允许查看详情或彻底删除 -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="rowContextMenu.visible"
      :x="rowContextMenu.x"
      :y="rowContextMenu.y"
      :options="rowContextMenuOptions"
      :theme-overrides="contextMenuThemeOverrides"
      @clickoutside="closeRowContextMenu"
      @select="handleContextMenuSelect"
    />

    <!-- 下架确认弹窗 -->
    <n-modal
      :show="Boolean(withdrawTarget)"
      preset="card"
      title="确认下架资源"
      style="width: min(92vw, 430px);"
      @update:show="handleWithdrawModalShow"
    >
      <div v-if="withdrawTarget" class="confirm-body">
        <p>确定下架资源<strong>「{{ withdrawTarget.title }}」</strong>吗？</p>
        <p class="confirm-note">下架后该资源将从公开市场隐藏，已有分享短链也会同步失效；云端空间暂不释放，你可以随时重新上架或编辑提交。</p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button
            secondary
            :disabled="withdrawTarget ? market.busy.value.has(`withdraw:${withdrawTarget.id}`) : false"
            @click="handleWithdrawModalShow(false)"
          >
            取消
          </n-button>
          <n-button
            type="warning"
            :loading="withdrawTarget ? market.busy.value.has(`withdraw:${withdrawTarget.id}`) : false"
            @click="confirmWithdraw"
          >
            确认下架
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 彻底删除确认弹窗 -->
    <n-modal
      :show="Boolean(deleteTarget)"
      preset="card"
      title="彻底删除资源"
      style="width: min(92vw, 430px);"
      @update:show="handleDeleteModalShow"
    >
      <div v-if="deleteTarget" class="confirm-body">
        <p>确定要彻底删除资源<strong>「{{ deleteTarget.title }}」</strong>吗？</p>
        <p class="confirm-note">彻底删除后不可恢复，该资源将从列表永久移除，并立即释放其占用的云端存储配额。</p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button
            secondary
            :disabled="deleteTarget ? market.busy.value.has(`delete:${deleteTarget.id}`) : false"
            @click="handleDeleteModalShow(false)"
          >
            取消
          </n-button>
          <n-button
            type="error"
            :loading="deleteTarget ? market.busy.value.has(`delete:${deleteTarget.id}`) : false"
            @click="confirmDelete"
          >
            彻底删除
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 完整创作弹窗宿主（全部 5 类上传、本机库快选、分享卡片导出、分享码直达、详情与举报） -->
    <MarketModalsHost
      ref="modalsHostRef"
      v-model:share-code-modal-visible="shareCodeModalVisible"
      :market="market"
      show-owner-actions
    />
  </div>
</template>

<style scoped lang="scss">
.creator-panel {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

// =============== 状态软筛选栏（对齐 ForumSelfStudioFeed） ===============
.status-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 6px;
  padding: 10px 20px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.pill-count {
  display: inline-flex;
  align-items: center;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  color: var(--ds-text-muted);

  &.is-alert {
    color: var(--ds-error);
    font-weight: 700;
  }
}

// =============== 资源管理行 ===============
.manage-list {
  list-style: none;
  margin: 0;
  padding: 0;
  transition: opacity 150ms ease;

  &.is-refreshing {
    opacity: 0.72;
  }
}

.manage-row {
  position: relative;
  display: flex;
  flex-direction: column;
  padding: 15px 20px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: background-color 140ms ease;

  &:last-child {
    border-bottom: none;
  }

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.is-context-active {
    background: var(--ds-active-bg);
    box-shadow: inset 2px 0 0 var(--ds-brand);
  }

  &.is-skeleton:hover {
    background: transparent;
  }
}

.manage-row-main {
  display: flex;
  align-items: center;
  gap: 16px;
  min-width: 0;
}

.row-thumb {
  position: relative;
  width: 108px;
  aspect-ratio: 16 / 9;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-bg-panel);
  flex-shrink: 0;
  cursor: pointer;

  &.is-static {
    cursor: default;
  }
}

.skel-fill {
  width: 100%;
  height: 100%;
  border-radius: 0;
}

.skel-more-btn {
  width: 30px;
  height: 30px;
}

.row-body {
  flex: 1;
  min-width: 0;
}

.row-title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  min-width: 0;
}

.row-type-text {
  color: var(--ds-text-muted);
  font-size: 11.5px;
  font-weight: 600;
  letter-spacing: 0.02em;
  flex-shrink: 0;

  &::after {
    content: '·';
    margin-left: 7px;
    opacity: 0.55;
  }
}

.row-title-btn {
  min-width: 0;
  border: none;
  padding: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.4;
  text-align: left;
  word-break: break-word;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
  }
}

.row-version {
  color: var(--ds-text-muted);
  font-size: 11px;
  flex-shrink: 0;
}

.row-status-tag {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: 3px;
  font-size: 11.5px;
  font-weight: 500;
  flex-shrink: 0;

  &.is-pending {
    background: var(--ds-info-bg);
    color: var(--ds-info);
  }

  &.is-manual {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-rejected {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-withdrawn {
    background: color-mix(in srgb, var(--ds-text-muted) 11%, transparent);
    border: 1px solid var(--ds-border-default);
    color: var(--ds-text-secondary);
  }

  &.is-taken-down {
    background: color-mix(in srgb, var(--ds-error) 10%, transparent);
    border: 1px solid var(--ds-error-border);
    color: var(--ds-error);
  }
}

.row-meta {
  margin-top: 6px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 3px 5px;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;

  & + &::before {
    content: '·';
    opacity: 0.55;
    margin-right: 1px;
  }

  &.is-rating {
    color: var(--ds-text-secondary);
  }
}

.rating-star {
  color: var(--ds-warning);
  fill: currentColor;
}

.row-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.row-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover:enabled {
    border-color: var(--ds-border-subtle);
    background: var(--ds-bg-panel);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.35;
    cursor: not-allowed;
  }
}

// =============== 行右上角审核/驳回说明徽标与浮层 ===============
.row-reason-badge {
  position: absolute;
  top: 0;
  right: 0;
  z-index: 3;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border-top: none;
  border-right: none;
  border-left: 1px solid var(--ds-border-subtle);
  border-bottom: 1px solid var(--ds-border-subtle);
  border-bottom-left-radius: 6px;
  background: var(--ds-active-bg);
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: -2px;
  }

  &.is-rejected {
    color: var(--ds-error);
    background: var(--ds-error-bg);
    border-left-color: var(--ds-error-border);
    border-bottom-color: var(--ds-error-border);

    &:hover,
    &.is-open {
      background: color-mix(in srgb, var(--ds-error) 18%, transparent);
      border-left-color: var(--ds-error);
      border-bottom-color: var(--ds-error);
    }
  }

  &.is-manual {
    color: var(--ds-warning);
    background: var(--ds-warning-bg);
    border-left-color: var(--ds-warning-border);
    border-bottom-color: var(--ds-warning-border);

    &:hover,
    &.is-open {
      background: color-mix(in srgb, var(--ds-warning) 18%, transparent);
      border-left-color: var(--ds-warning);
      border-bottom-color: var(--ds-warning);
    }
  }
}

.reason-popover {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.reason-popover-head {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--ds-text-primary);

  &.is-rejected {
    color: var(--ds-error);
  }

  &.is-manual {
    color: var(--ds-warning);
  }
}

.reason-popover-text {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ds-text-secondary);
  word-break: break-word;
  white-space: pre-wrap;
}

.feed-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 46px 24px;
  text-align: center;
}

.state-icon {
  color: var(--ds-text-muted);
}

.state-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.state-desc {
  max-width: 28rem;
  margin: 0 0 6px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ds-text-muted);
}

.feed-pager {
  display: flex;
  justify-content: center;
  padding: 16px 20px;
  border-top: 1px solid var(--ds-border-subtle);
}

.confirm-body {
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-primary);

  p {
    margin: 0;
  }
}

.confirm-note {
  margin-top: 8px !important;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.confirm-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

@container studio-feed (max-width: 540px) {
  .status-bar {
    padding: 9px 16px;
  }

  .manage-row {
    padding: 14px 16px;
  }

  .manage-row-main {
    gap: 12px;
  }

  .row-thumb {
    width: 92px;
  }
}

@container studio-feed (max-width: 400px) {
  .status-bar {
    padding: 8px 12px;
  }

  .manage-row {
    padding: 12px;
  }

  .manage-row-main {
    gap: 10px;
    min-height: 48px;
  }

  .row-thumb {
    width: 80px;
  }

  .row-reason-badge {
    width: 20px;
    height: 20px;
  }
}
</style>
