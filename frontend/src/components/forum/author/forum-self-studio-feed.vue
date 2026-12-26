<script setup lang="ts">
import {
  AlertCircle,
  Bookmark,
  BookmarkX,
  Eye,
  EyeOff,
  FileText,
  MessageSquare,
  MoreHorizontal,
  Package,
  Pencil,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  ThumbsUp,
  Trash2,
  X,
} from '@lucide/vue'
import type {DropdownOption, DropdownProps} from 'naive-ui'
import {computed, h, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch, type Component, type VNode} from 'vue'
import {useRoute, useRouter} from 'vue-router'
import MarketCreatorPanel from '../../dysonSphere/market/market-creator-panel.vue'
import ForumFeaturedBadge from '../feed/forum-featured-badge.vue'
import ForumPostCoverThumb from '../feed/forum-post-cover-thumb.vue'
import ForumQuietPostList from '../feed/forum-quiet-post-list.vue'
import {
  formatFavoriteUnavailableText,
  formatForumCount,
  formatForumExactCount,
} from '../../../utils/forum/forum-interaction-meta'
import {useThemeMode} from '../../../composables/useThemeMode'
import {accountSessionKey} from '../../../services/system/account'
import {serverEffectiveAddress} from '../../../services/system/server'
import {forumInteractionPending} from '../../../services/forum/forum-repository'
import type {
  ForumCategory,
  ForumFavoritePostItem,
  ForumMyOverview,
  ForumMyPostFilterStatus,
  ForumMyPostSummary,
  ForumMySection,
  ForumPostStatus,
} from '../../../types/forum'
import {formatFileSize} from '../../../utils/format'

// =============== 我的主页创作管理主列表（我的帖子 + 我的收藏 + 我的资源） ===============
// 说明：嵌入本人主页左栏，整合「我的帖子」「我的收藏」「我的资源」三项分区（本机草稿统一收口至创作工作台）：
//       支持状态筛选、关键词搜索、分类胶囊筛选、审核/下架说明、编辑重提、预览、删帖与失效收藏移除。
// 交互：三栏顶栏统一提供关键词搜索与刷新；正常收藏行点击封面或标题打开帖子详情，右侧一键取消/移除收藏；帖子编辑/查看/删除收进「···」菜单。
// 边界：已下架（hidden）帖子不提供编辑入口；失效收藏（已删除/已隐藏）呈现柔和灰色占位并提供移除入口。

const props = withDefaults(defineProps<{
  readonly section: ForumMySection
  readonly sectionResetTick?: number
  readonly status: ForumMyPostFilterStatus
  readonly search: string
  readonly categories: ForumCategory[]
  readonly posts: ForumMyPostSummary[]
  readonly postsTotal: number
  readonly postsPage: number
  readonly postsPageSize: number
  readonly postsLoading: boolean
  readonly animatePosts: boolean
  readonly postsError: string
  readonly overview: ForumMyOverview | null
  readonly withdrawingPostId?: number
  readonly restoringPostId?: number
  readonly deletingPostId: number
  readonly favorites: ForumFavoritePostItem[]
  readonly favoritesTotal: number
  readonly favoritesPage: number
  readonly favoritesPageSize: number
  readonly favoritesLoading: boolean
  readonly favoritesError: string
  readonly favoritesSearch: string
  readonly favoritesCategoryId: number
}>(), {
  withdrawingPostId: 0,
  restoringPostId: 0,
})

const emit = defineEmits<{
  (event: 'update:section', section: ForumMySection): void
  (event: 'update:status', status: ForumMyPostFilterStatus): void
  (event: 'update:search', keyword: string): void
  (event: 'change-page', page: number): void
  (event: 'refresh'): void
  (event: 'open-compose'): void
  (event: 'open-post', item: ForumMyPostSummary): void
  (event: 'open-favorite-post', postId: number): void
  (event: 'open-author', authorId: number): void
  (event: 'edit-post', postId: number): void
  (event: 'withdraw-post', postId: number): void
  (event: 'restore-post', postId: number): void
  (event: 'delete-post', postId: number): void
  (event: 'update:favorites-search', keyword: string): void
  (event: 'update:favorites-category', categoryId: number): void
  (event: 'change-favorites-page', page: number): void
  (event: 'refresh-favorites'): void
  (event: 'remove-favorite', postId: number): void
}>()

// =============== 本人创作分区切换（我的帖子 / 我的收藏 / 我的资源） ===============
// 说明：沿用父级 ForumMySection 管理帖子与我的收藏，本地扩展「我的资源」页签。
type StudioTabKey = ForumMySection | 'resources'
const route = useRoute()
const router = useRouter()
const activeTab = ref<StudioTabKey>(props.section)
const creatorPanelRef = ref<InstanceType<typeof MarketCreatorPanel> | null>(null)

function applyRouteTabQuery(): void {
  if (route.path !== '/community/profile') return
  const rawTab = route.query.tab
  const target = Array.isArray(rawTab) ? rawTab[0] : rawTab
  if (target !== 'resources' && target !== 'favorites') return
  activeTab.value = target
  if (target === 'favorites') {
    emit('update:section', 'favorites')
  }
  const nextQuery = {...route.query}
  delete nextQuery.tab
  void router.replace({path: route.path, query: nextQuery})
}

watch(() => route.query.tab, applyRouteTabQuery, {immediate: true})
onActivated(applyRouteTabQuery)

watch(() => [props.section, props.sectionResetTick] as const, ([nextSection]) => {
  activeTab.value = nextSection
})

function selectTab(tab: StudioTabKey): void {
  activeTab.value = tab
  if (tab === 'posts' || tab === 'favorites') {
    emit('update:section', tab)
  }
}

const isResourceMarketUnsupported = computed(() => Boolean(creatorPanelRef.value?.marketUnsupported))

const isHeaderRefreshing = computed(() => {
  if (activeTab.value === 'favorites') return props.favoritesLoading
  if (activeTab.value === 'resources') return Boolean(creatorPanelRef.value?.loading)
  return props.postsLoading
})

function handleHeaderRefresh(): void {
  if (activeTab.value === 'favorites') {
    emit('refresh-favorites')
    return
  }
  if (activeTab.value === 'resources') {
    creatorPanelRef.value?.refresh()
    return
  }
  emit('refresh')
}

// =============== 我的资源顶栏防抖搜索（与「我的帖子」交互一致） ===============
// 说明：本地维护资源搜索输入值并做 260ms 防抖同步至 MarketCreatorPanel，支持回车立即检索与 Esc/清空还原。
const localResourceSearch = ref('')
const resourceSearch = ref('')
let resourceSearchTimer: ReturnType<typeof setTimeout> | null = null

function clearResourceSearchTimer(): void {
  if (resourceSearchTimer) {
    clearTimeout(resourceSearchTimer)
    resourceSearchTimer = null
  }
}

function onResourceSearchInput(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  localResourceSearch.value = value
  clearResourceSearchTimer()
  if (value.trim() === '') {
    resourceSearch.value = ''
    return
  }
  resourceSearchTimer = setTimeout(() => {
    resourceSearchTimer = null
    resourceSearch.value = localResourceSearch.value
  }, 260)
}

function submitResourceSearch(event: KeyboardEvent): void {
  if (event.isComposing) return
  event.preventDefault()
  clearResourceSearchTimer()
  resourceSearch.value = localResourceSearch.value
}

function clearResourceSearch(): void {
  clearResourceSearchTimer()
  localResourceSearch.value = ''
  resourceSearch.value = ''
}

watch([accountSessionKey, serverEffectiveAddress], () => {
  clearResourceSearch()
})

// =============== 我的收藏筛选与防抖搜索 ===============
// 说明：本地维护收藏搜索输入框草稿并做 260ms 防抖同步至父级查询键，避免每次按键重复触发远端分页请求。
const localFavoritesSearch = ref(props.favoritesSearch)
let favoritesSearchTimer: ReturnType<typeof setTimeout> | null = null

function clearFavoritesSearchTimer(): void {
  if (favoritesSearchTimer) {
    clearTimeout(favoritesSearchTimer)
    favoritesSearchTimer = null
  }
}

watch(() => props.favoritesSearch, (next) => {
  if (next !== localFavoritesSearch.value) {
    localFavoritesSearch.value = next
  }
})

function onFavoritesSearchInput(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  localFavoritesSearch.value = value
  clearFavoritesSearchTimer()
  if (value.trim() === '') {
    if (props.favoritesSearch.trim() !== '') {
      emit('update:favorites-search', '')
    }
    return
  }
  favoritesSearchTimer = setTimeout(() => {
    favoritesSearchTimer = null
    emit('update:favorites-search', localFavoritesSearch.value)
  }, 260)
}

function submitFavoritesSearch(event: KeyboardEvent): void {
  if (event.isComposing) return
  event.preventDefault()
  clearFavoritesSearchTimer()
  emit('update:favorites-search', localFavoritesSearch.value)
}

function clearFavoritesSearch(): void {
  clearFavoritesSearchTimer()
  localFavoritesSearch.value = ''
  emit('update:favorites-search', '')
}

function resetFavoritesFilters(): void {
  clearFavoritesSearchTimer()
  localFavoritesSearch.value = ''
  if (props.favoritesSearch) emit('update:favorites-search', '')
  if (props.favoritesCategoryId !== 0) emit('update:favorites-category', 0)
}

const hasActiveFavoritesFilter = computed(() => (
  Boolean(localFavoritesSearch.value.trim() || props.favoritesSearch.trim()) || props.favoritesCategoryId > 0
))

const favoriteCategoryTabs = computed<Array<{id: number; label: string}>>(() => [
  {id: 0, label: '全部分类'},
  ...props.categories.map((cat) => ({
    id: cat.id,
    label: cat.enabled ? cat.name : `${cat.name}（已停用）`,
  })),
])

function selectFavoriteCategory(categoryId: number): void {
  if (props.favoritesCategoryId === categoryId) return
  emit('update:favorites-category', categoryId)
}

function isFavoriteRemoving(postId: number): boolean {
  return forumInteractionPending('favorite', postId)
}

const {isDarkMode} = useThemeMode()
const withdrawTarget = ref<ForumMyPostSummary | null>(null)
const deleteTarget = ref<ForumMyPostSummary | null>(null)
const hoveredReasonPostId = ref<number | null>(null)
const pinnedReasonPostId = ref<number | null>(null)

const postContextMenu = ref<{
  visible: boolean
  x: number
  y: number
  item: ForumMyPostSummary | null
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

const postSkeletonRows = [
  {titleWidth: '64%', hasStatus: false, catWidth: '52px', hasReplies: true, hasStorage: true},
  {titleWidth: '52%', hasStatus: true, catWidth: '60px', hasReplies: false, hasStorage: false},
  {titleWidth: '72%', hasStatus: false, catWidth: '48px', hasReplies: true, hasStorage: true},
  {titleWidth: '58%', hasStatus: false, catWidth: '56px', hasReplies: true, hasStorage: false},
] as const

let postContextMenuSeq = 0

function closePostContextMenu(): void {
  postContextMenuSeq += 1
  if (!postContextMenu.value.visible && !postContextMenu.value.item) return
  postContextMenu.value.visible = false
  postContextMenu.value.item = null
}

function openPostContextMenu(event: MouseEvent, item: ForumMyPostSummary): void {
  event.preventDefault()
  event.stopPropagation()
  const seq = ++postContextMenuSeq
  postContextMenu.value.visible = false
  postContextMenu.value.x = event.clientX
  postContextMenu.value.y = event.clientY
  postContextMenu.value.item = item
  void nextTick(() => {
    if (seq === postContextMenuSeq) {
      postContextMenu.value.visible = true
    }
  })
}

function handleContextMenuKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && postContextMenu.value.visible) {
    event.preventDefault()
    event.stopPropagation()
    closePostContextMenu()
  }
}

function handleWindowScroll(): void {
  if (postContextMenu.value.visible) closePostContextMenu()
}

watch(
  () => postContextMenu.value.visible,
  (open) => {
    if (open) {
      window.addEventListener('keydown', handleContextMenuKeydown, true)
      window.addEventListener('scroll', handleWindowScroll, true)
    } else {
      window.removeEventListener('keydown', handleContextMenuKeydown, true)
      window.removeEventListener('scroll', handleWindowScroll, true)
    }
  },
)

watch([activeTab, () => props.status, () => props.postsPage, accountSessionKey], closePostContextMenu)

// 下架/删除动作结束后自动关闭确认弹窗，确保按钮 loading 状态真实呈现。
watch(() => props.withdrawingPostId, (next, prev) => {
  if (prev && !next) withdrawTarget.value = null
})

watch(() => props.deletingPostId, (next, prev) => {
  if (prev && !next) deleteTarget.value = null
})

onBeforeUnmount(() => {
  clearFavoritesSearchTimer()
  clearResourceSearchTimer()
  window.removeEventListener('keydown', handleContextMenuKeydown, true)
  window.removeEventListener('scroll', handleWindowScroll, true)
  closePostContextMenu()
})

onDeactivated(() => {
  clearFavoritesSearchTimer()
  clearResourceSearchTimer()
  closePostContextMenu()
  withdrawTarget.value = null
  deleteTarget.value = null
  hoveredReasonPostId.value = null
  pinnedReasonPostId.value = null
})

const statusTabs = computed<Array<{key: ForumMyPostFilterStatus; label: string; count: number; alert?: boolean}>>(() => {
  const counts = props.overview?.postCounts
  return [
    {key: 'all', label: '全部', count: counts?.all ?? 0},
    {key: 'published', label: '已发布', count: counts?.published ?? 0},
    {key: 'pending', label: '审核中', count: counts?.pending ?? 0},
    {key: 'rejected', label: '未通过', count: counts?.rejected ?? 0, alert: (counts?.rejected ?? 0) > 0},
    {key: 'withdrawn', label: '已下架', count: counts?.withdrawn ?? 0},
    {key: 'hidden', label: '版务隐藏', count: counts?.hidden ?? 0},
  ]
})

function statusBadgeMeta(status: ForumPostStatus | string): {label: string; toneClass: string} | null {
  switch (status) {
    case 'pending':
      return {label: '审核中', toneClass: 'is-pending'}
    case 'rejected':
      return {label: '未通过', toneClass: 'is-rejected'}
    case 'withdrawn':
      return {label: '已下架', toneClass: 'is-withdrawn'}
    case 'hidden':
      return {label: '版务隐藏', toneClass: 'is-moderated'}
    default:
      return null
  }
}

// =============== 行内更多菜单与右键扩展选择栏共享构建 ===============
// 说明：整行右击与行末「···」按钮共用同一菜单项列表，按后端能力字段动态切换查看、编辑、下架/重新上架与删除入口。
function renderMenuIcon(icon: Component, style?: Record<string, string>): () => VNode {
  return () => h(icon, {size: 14, strokeWidth: 1.85, style})
}

function isPostActionBusy(postId: number): boolean {
  return props.withdrawingPostId === postId || props.restoringPostId === postId || props.deletingPostId === postId
}

function buildRowMenuOptions(item: ForumMyPostSummary): DropdownOption[] {
  const busy = isPostActionBusy(item.id)
  const primaryGroup: DropdownOption[] = [
    {
      label: item.status === 'published' ? '查看帖子' : item.status === 'hidden' ? '查看原内容' : '预览内容',
      key: 'view',
      icon: renderMenuIcon(Eye),
    },
  ]
  if (item.status !== 'hidden' && item.canEdit) {
    const editLabel = item.status === 'rejected'
      ? '修改并重提'
      : item.status === 'pending'
        ? '修改重提'
        : '编辑帖子'
    primaryGroup.push({
      label: editLabel,
      key: 'edit',
      icon: renderMenuIcon(Pencil),
    })
  }

  const lifecycleGroup: DropdownOption[] = []
  const canWithdraw = item.canWithdraw ?? item.status === 'published'
  const canRestore = item.canRestore ?? item.status === 'withdrawn'
  if (canWithdraw) {
    lifecycleGroup.push({
      label: '下架帖子',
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
  } else if (item.status === 'hidden') {
    lifecycleGroup.push({
      label: '版务隐藏 · 不可自行恢复',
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
  if (item.canDelete) {
    options.push({type: 'divider', key: 'divider-delete'})
    options.push({
      label: '删除帖子',
      key: 'delete',
      icon: renderMenuIcon(Trash2, {color: 'var(--ds-error)'}),
      disabled: busy,
      props: {style: 'color: var(--ds-error);'},
    })
  }
  return options
}

const postContextMenuOptions = computed<DropdownOption[]>(() => {
  const target = postContextMenu.value.item
  if (!target) return []
  const latest = props.posts.find((item) => item.id === target.id) ?? target
  return buildRowMenuOptions(latest)
})

function handleRowMenuSelect(key: string | number, item: ForumMyPostSummary): void {
  if (key === 'edit') {
    emit('edit-post', item.id)
  } else if (key === 'view') {
    emit('open-post', item)
  } else if (key === 'withdraw') {
    withdrawTarget.value = item
  } else if (key === 'restore') {
    emit('restore-post', item.id)
  } else if (key === 'delete') {
    deleteTarget.value = item
  }
}

function handlePostContextMenuSelect(key: string | number): void {
  const target = postContextMenu.value.item
  closePostContextMenu()
  if (!target) return
  const latest = props.posts.find((item) => item.id === target.id) ?? target
  handleRowMenuSelect(key, latest)
}

function handleWithdrawModalShow(visible: boolean): void {
  if (!visible && !props.withdrawingPostId) withdrawTarget.value = null
}

function confirmWithdrawPost(): void {
  const target = withdrawTarget.value
  if (!target || props.withdrawingPostId || props.restoringPostId || props.deletingPostId) return
  emit('withdraw-post', target.id)
}

function handleDeleteModalShow(visible: boolean): void {
  if (!visible && !props.deletingPostId) deleteTarget.value = null
}

function confirmDeletePost(): void {
  const target = deleteTarget.value
  if (!target || props.withdrawingPostId || props.restoringPostId || props.deletingPostId) return
  emit('delete-post', target.id)
}

function formatDateTime(raw?: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  const hm = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (date.toDateString() === now.toDateString()) return `今天 ${hm}`
  if (date.getFullYear() === now.getFullYear()) return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${hm}`
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

function reasonText(item: ForumMyPostSummary): string {
  if (item.status === 'rejected') {
    return item.reviewReason || item.review?.reason || '审核未通过，请修改内容后重新提交。'
  }
  if (item.status === 'hidden') {
    return item.moderationReason || '该帖子已被版务隐藏，目前仅你本人可见，不可继续编辑。'
  }
  return ''
}

// =============== 未通过/下架说明角标元数据与交互 ===============
// 说明：为「未通过」与「已下架」帖子生成右上角徽标图标、语义色与浮层文案；与「我的资源」保持完全一致的视觉与交互。
// 边界：其余状态无需展示原因角标；点击外部、失焦或按 Esc 时自动收起固定浮层。
interface PostReasonBadgeMeta {
  readonly title: string
  readonly content: string
  readonly toneClass: 'is-rejected' | 'is-hidden'
  readonly icon: Component
  readonly ariaLabel: string
}

function reasonBadgeMeta(item: ForumMyPostSummary): PostReasonBadgeMeta | null {
  const content = reasonText(item)
  if (!content) return null
  if (item.status === 'rejected') {
    return {
      title: '未通过原因',
      content,
      toneClass: 'is-rejected',
      icon: AlertCircle,
      ariaLabel: '查看未通过原因',
    }
  }
  return {
    title: '版务隐藏说明',
    content,
    toneClass: 'is-hidden',
    icon: ShieldAlert,
    ariaLabel: '查看版务隐藏说明',
  }
}

function isReasonPopoverOpen(id: number): boolean {
  return pinnedReasonPostId.value === id || hoveredReasonPostId.value === id
}

function handleReasonHoverUpdate(id: number, show: boolean): void {
  if (show) {
    hoveredReasonPostId.value = id
  } else if (hoveredReasonPostId.value === id) {
    hoveredReasonPostId.value = null
  }
}

function handleReasonBadgeFocus(event: FocusEvent, id: number): void {
  const target = event.target as HTMLElement | null
  if (target?.matches?.(':focus-visible')) {
    pinnedReasonPostId.value = id
  }
}

function closeReasonPopover(id: number): void {
  if (pinnedReasonPostId.value === id) {
    pinnedReasonPostId.value = null
  }
  if (hoveredReasonPostId.value === id) {
    hoveredReasonPostId.value = null
  }
}

function toggleReasonPopover(id: number): void {
  if (pinnedReasonPostId.value === id) {
    pinnedReasonPostId.value = null
    if (hoveredReasonPostId.value === id) {
      hoveredReasonPostId.value = null
    }
    return
  }
  pinnedReasonPostId.value = id
}

function onSearchInput(event: Event): void {
  const target = event.target as HTMLInputElement
  emit('update:search', target.value)
}
</script>

<template>
  <!-- ~ 本人主页左栏：我的帖子、我的收藏与我的资源 -->
  <!-- * 说明：在「我的主页」左栏直接承接全部帖子（含已发布/审核中/未通过/已下架）、收藏与托管资源管理 -->
  <!-- * 交互：顶部切换「我的帖子 / 我的收藏 / 我的资源」，三栏顶栏统一提供关键词搜索与刷新，下方次级栏承接状态或分类筛选 -->
  <!-- * 边界：本机草稿箱统一收口至创作工作台；已下架帖不提供编辑入口；资源市场未开启时隐藏资源搜索框 -->
  <section class="studio-feed" aria-label="我的帖子、收藏与资源">
    <header class="studio-feed-head">
      <div class="section-tabs" role="tablist" aria-label="创作分区">
        <button
          type="button"
          role="tab"
          class="section-tab"
          :class="{'is-active': activeTab === 'posts'}"
          :aria-selected="activeTab === 'posts'"
          @click="selectTab('posts')"
        >
          <FileText :size="15" aria-hidden="true" />
          <span>我的帖子</span>
        </button>

        <button
          type="button"
          role="tab"
          class="section-tab"
          :class="{'is-active': activeTab === 'favorites'}"
          :aria-selected="activeTab === 'favorites'"
          @click="selectTab('favorites')"
        >
          <Bookmark :size="15" aria-hidden="true" />
          <span>我的收藏</span>
        </button>

        <button
          type="button"
          role="tab"
          class="section-tab"
          :class="{'is-active': activeTab === 'resources'}"
          :aria-selected="activeTab === 'resources'"
          @click="selectTab('resources')"
        >
          <Package :size="15" aria-hidden="true" />
          <span>我的资源</span>
        </button>
      </div>

      <div class="studio-head-controls">
        <div v-if="activeTab === 'posts'" class="search-pill">
          <Search :size="14" class="search-icon" aria-hidden="true" />
          <input
            :value="search"
            type="text"
            maxlength="120"
            placeholder="搜索标题或正文…"
            aria-label="搜索我的帖子"
            @input="onSearchInput"
            @keydown.esc.prevent="search && emit('update:search', '')"
          />
          <button
            v-if="search"
            type="button"
            class="search-clear"
            aria-label="清空搜索"
            @click="emit('update:search', '')"
          >
            <X :size="13" />
          </button>
        </div>
        <div v-else-if="activeTab === 'favorites'" class="search-pill">
          <Search :size="14" class="search-icon" aria-hidden="true" />
          <input
            :value="localFavoritesSearch"
            type="text"
            maxlength="120"
            placeholder="搜索收藏的帖子标题或正文…"
            aria-label="搜索我的收藏"
            @input="onFavoritesSearchInput"
            @keydown.enter="submitFavoritesSearch"
            @keydown.esc.prevent="localFavoritesSearch && clearFavoritesSearch()"
          />
          <button
            v-if="localFavoritesSearch"
            type="button"
            class="search-clear"
            aria-label="清空搜索"
            @click="clearFavoritesSearch"
          >
            <X :size="13" />
          </button>
        </div>
        <div v-else-if="activeTab === 'resources' && !isResourceMarketUnsupported" class="search-pill">
          <Search :size="14" class="search-icon" aria-hidden="true" />
          <input
            :value="localResourceSearch"
            type="text"
            maxlength="80"
            placeholder="搜索标题、简介或标签…"
            aria-label="搜索我的资源"
            @input="onResourceSearchInput"
            @keydown.enter="submitResourceSearch"
            @keydown.esc.prevent="localResourceSearch && clearResourceSearch()"
          />
          <button
            v-if="localResourceSearch"
            type="button"
            class="search-clear"
            aria-label="清空搜索"
            @click="clearResourceSearch"
          >
            <X :size="13" />
          </button>
        </div>

        <n-tooltip>
          <template #trigger>
            <n-button
              class="refresh-icon-btn"
              quaternary
              size="small"
              :loading="isHeaderRefreshing"
              aria-label="刷新列表"
              @click="handleHeaderRefresh"
            >
              <template #icon><RefreshCw :size="14" /></template>
            </n-button>
          </template>
          刷新
        </n-tooltip>
      </div>
    </header>

    <!-- 分区一：全生命周期帖子管理 -->
    <template v-if="activeTab === 'posts'">
      <div class="status-bar" role="tablist" aria-label="帖子状态筛选">
        <button
          v-for="tab in statusTabs"
          :key="tab.key"
          type="button"
          role="tab"
          class="status-pill"
          :class="{'is-active': status === tab.key}"
          :aria-selected="status === tab.key"
          @click="emit('update:status', tab.key)"
        >
          <span>{{ tab.label }}</span>
          <span class="pill-count type-display" :class="{'is-alert': tab.alert}">{{ tab.count }}</span>
        </button>
      </div>

      <div v-if="postsError && posts.length === 0 && !postsLoading" class="feed-state">
        <p class="state-desc">{{ postsError }}</p>
        <n-button size="small" secondary @click="emit('refresh')">重新加载</n-button>
      </div>

      <ul v-else-if="postsLoading && posts.length === 0" class="manage-list" role="status" aria-label="正在加载我的帖子">
        <li v-for="(row, idx) in postSkeletonRows" :key="idx" class="manage-row is-skeleton" aria-hidden="true">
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
                <span class="ds-skel ds-skel-soft" :style="{width: row.catWidth, height: '12px'}" />
                <span class="dot">·</span>
                <span class="ds-skel ds-skel-soft" style="width: 96px; height: 12px;" />
                <template v-if="row.hasReplies">
                  <span class="dot">·</span>
                  <span class="ds-skel ds-skel-soft" style="width: 52px; height: 12px;" />
                </template>
                <template v-if="row.hasStorage">
                  <span class="dot">·</span>
                  <span class="ds-skel ds-skel-soft" style="width: 68px; height: 12px;" />
                </template>
              </div>
            </div>
            <div class="row-actions">
              <span class="skel-more-btn ds-skel ds-skel-soft ds-skel-round" />
            </div>
          </div>
        </li>
      </ul>

      <ForumQuietPostList
        v-else
        class="manage-list"
        :class="{'is-refreshing': postsLoading && posts.length > 0}"
        :animate="animatePosts"
      >
        <li v-if="posts.length === 0" key="empty" class="feed-state">
          <template v-if="search.trim()">
            <p class="state-title">没有找到与「{{ search.trim() }}」相关的帖子</p>
            <p class="state-desc">尝试缩短关键词，或切换回「全部」状态查看。</p>
            <n-button size="small" secondary @click="emit('update:search', '')">清空搜索</n-button>
          </template>
          <template v-else-if="status !== 'all'">
            <p class="state-title">当前状态下没有帖子</p>
            <n-button size="small" secondary @click="emit('update:status', 'all')">查看全部帖子</n-button>
          </template>
          <template v-else>
            <p class="state-title">你还没有发布过帖子</p>
            <p class="state-desc">分享你的戴森球蓝图、产线设计或实用模组给社区伙伴。</p>
            <n-button size="small" type="primary" @click="emit('open-compose')">发布第一篇帖子</n-button>
          </template>
        </li>
        <li
          v-for="item in posts"
          :key="item.id"
          class="manage-row"
          :class="{
            'is-featured': Boolean(item.isFeatured),
            'ds-bracket-hover': Boolean(item.isFeatured),
            'is-context-active': postContextMenu.visible && postContextMenu.item?.id === item.id,
          }"
          @contextmenu.prevent="openPostContextMenu($event, item)"
        >
          <div class="manage-row-main">
            <div
              class="row-thumb"
              @click="emit('open-post', item)"
            >
              <ForumPostCoverThumb :resource-id="item.coverResourceId" :cover-preset="item.coverPreset" />
            </div>

            <div class="row-body">
              <div class="row-title-line">
                <ForumFeaturedBadge
                  v-if="item.isFeatured"
                  size="xs"
                  :featured-at="item.featuredAt"
                />
                <button type="button" class="row-title-btn" @click="emit('open-post', item)">
                  {{ item.title }}
                </button>
                <span
                  v-if="statusBadgeMeta(item.status)"
                  class="row-status-tag"
                  :class="statusBadgeMeta(item.status)!.toneClass"
                >
                  {{ statusBadgeMeta(item.status)!.label }}
                </span>
              </div>

              <div class="row-meta">
                <span class="meta-item">{{ item.category?.name || '未分类' }}</span>
                <span class="meta-item">更新于 {{ formatDateTime(item.updatedAt || item.createdAt) }}</span>
                <span v-if="item.storageBytes > 0" class="meta-item">占用 {{ formatFileSize(item.storageBytes) }}</span>
                <span
                  v-if="item.status === 'published' || item.viewCount > 0 || item.likeCount > 0 || item.favoriteCount > 0 || item.replyCount > 0"
                  class="meta-item is-metrics"
                  aria-label="帖子互动数据"
                >
                  <span class="row-metric" :title="`浏览 ${formatForumExactCount(item.viewCount)}`">
                    <Eye :size="12" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.viewCount) }}</span>
                  </span>
                  <span
                    class="row-metric"
                    :class="{'is-liked': Boolean(item.liked)}"
                    :title="`点赞 ${formatForumExactCount(item.likeCount)}`"
                  >
                    <ThumbsUp :size="11.5" :fill="item.liked ? 'currentColor' : 'none'" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.likeCount) }}</span>
                  </span>
                  <span
                    class="row-metric"
                    :class="{'is-favorited': Boolean(item.favorited)}"
                    :title="`收藏 ${formatForumExactCount(item.favoriteCount)}`"
                  >
                    <Bookmark :size="11.5" :fill="item.favorited ? 'currentColor' : 'none'" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.favoriteCount) }}</span>
                  </span>
                  <span class="row-metric" :title="`回复 ${formatForumExactCount(item.replyCount)}`">
                    <MessageSquare :size="11.5" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.replyCount) }}</span>
                  </span>
                </span>
              </div>
            </div>

            <div class="row-actions">
              <n-dropdown
                trigger="click"
                placement="bottom-end"
                :options="buildRowMenuOptions(item)"
                :theme-overrides="contextMenuThemeOverrides"
                @select="(key: string | number) => handleRowMenuSelect(key, item)"
              >
                <button
                  type="button"
                  class="row-more-btn"
                  :disabled="isPostActionBusy(item.id)"
                  title="更多操作"
                  aria-label="更多操作"
                >
                  <MoreHorizontal :size="16" />
                </button>
              </n-dropdown>
            </div>
          </div>

          <!-- ~ 未通过/下架说明右上角徽标 -->
          <!-- * 说明：紧贴帖子行右上角渲染语义徽标，替代原底部横条以保持各行高度整齐 -->
          <!-- * 交互：悬停、键盘聚焦或点击打开左侧浮层，展示完整未通过原因或下架说明 -->
          <!-- * 依赖：reasonBadgeMeta 与 hoveredReasonPostId / pinnedReasonPostId 状态 -->
          <!-- * 边界：仅 rejected / hidden 状态渲染，层级高于精华帖括角装饰且与操作区互不重叠 -->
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
      </ForumQuietPostList>

      <footer v-if="postsTotal > postsPageSize" class="feed-pager">
        <n-pagination
          :page="postsPage"
          :page-size="postsPageSize"
          :item-count="postsTotal"
          size="small"
          @update:page="emit('change-page', $event)"
        />
      </footer>
    </template>

    <!-- 分区二：我的收藏（含分类胶囊筛选、条数提示、正常收藏项与失效占位移除） -->
    <template v-else-if="activeTab === 'favorites'">
      <div class="status-bar favorites-category-bar">
        <div class="favorites-category-pills" role="tablist" aria-label="按分类筛选收藏">
          <button
            v-for="cat in favoriteCategoryTabs"
            :key="cat.id"
            type="button"
            role="tab"
            class="status-pill"
            :class="{'is-active': favoritesCategoryId === cat.id}"
            :aria-selected="favoritesCategoryId === cat.id"
            @click="selectFavoriteCategory(cat.id)"
          >
            <span>{{ cat.label }}</span>
          </button>
        </div>

        <div class="favorites-filter-summary">
          <span class="favorites-count-hint">
            {{ hasActiveFavoritesFilter ? `匹配 ${favoritesTotal} 条公开收藏` : `共 ${favoritesTotal} 条收藏` }}
          </span>
          <button
            v-if="hasActiveFavoritesFilter"
            type="button"
            class="favorites-reset-btn"
            @click="resetFavoritesFilters"
          >
            清空筛选
          </button>
        </div>
      </div>

      <div v-if="favoritesError && favorites.length === 0 && !favoritesLoading" class="feed-state">
        <p class="state-desc">{{ favoritesError }}</p>
        <n-button size="small" secondary @click="emit('refresh-favorites')">重新加载</n-button>
      </div>

      <ul v-else-if="favoritesLoading && favorites.length === 0" class="manage-list" role="status" aria-label="正在加载我的收藏">
        <li v-for="(row, idx) in postSkeletonRows" :key="`fav-skel-${idx}`" class="manage-row is-skeleton" aria-hidden="true">
          <div class="manage-row-main">
            <div class="row-thumb is-static">
              <span class="skel-fill ds-skel ds-skel-soft" />
            </div>
            <div class="row-body">
              <div class="row-title-line">
                <span class="ds-skel ds-skel-strong" :style="{width: row.titleWidth, height: '16px'}" />
              </div>
              <div class="row-meta">
                <span class="ds-skel ds-skel-soft" :style="{width: row.catWidth, height: '12px'}" />
                <span class="dot">·</span>
                <span class="ds-skel ds-skel-soft" style="width: 72px; height: 12px;" />
                <span class="dot">·</span>
                <span class="ds-skel ds-skel-soft" style="width: 108px; height: 12px;" />
              </div>
            </div>
            <div class="row-actions">
              <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 76px; height: 28px;" />
            </div>
          </div>
        </li>
      </ul>

      <div v-else-if="favorites.length === 0" class="feed-state">
        <template v-if="hasActiveFavoritesFilter">
          <p class="state-title">没有找到符合条件的收藏帖子</p>
          <p class="state-desc">筛选仅匹配当前公开可见的帖子，可尝试调整关键词或切换回「全部分类」。</p>
          <n-button size="small" secondary @click="resetFavoritesFilters">清空筛选</n-button>
        </template>
        <template v-else>
          <p class="state-title">还没有收藏任何帖子</p>
          <p class="state-desc">在论坛浏览帖子详情时点击「收藏」，方便日后快速查阅蓝图与攻略。</p>
        </template>
      </div>

      <ul v-else class="manage-list" :class="{'is-refreshing': favoritesLoading}" aria-label="我的收藏列表">
        <li
          v-for="item in favorites"
          :key="`fav-${item.postId}`"
          class="manage-row"
          :class="{
            'is-featured': Boolean(item.available && item.post?.isFeatured),
            'ds-bracket-hover': Boolean(item.available && item.post?.isFeatured),
            'is-unavailable': !item.available || !item.post,
          }"
        >
          <!-- 正常公开收藏项 -->
          <div v-if="item.available && item.post" class="manage-row-main">
            <div
              class="row-thumb"
              @click="emit('open-favorite-post', item.post.id)"
            >
              <ForumPostCoverThumb :resource-id="item.post.coverResourceId" :cover-preset="item.post.coverPreset" />
            </div>

            <div class="row-body">
              <div class="row-title-line">
                <ForumFeaturedBadge
                  v-if="item.post.isFeatured"
                  size="xs"
                  :featured-at="item.post.featuredAt"
                />
                <button
                  type="button"
                  class="row-title-btn"
                  @click="emit('open-favorite-post', item.post.id)"
                >
                  {{ item.post.title }}
                </button>
              </div>

              <div class="row-meta">
                <span class="meta-item">{{ item.post.category?.name || '未分类' }}</span>
                <span class="meta-item">
                  <button
                    type="button"
                    class="meta-author-link"
                    @click.stop="emit('open-author', item.post.authorId)"
                  >
                    {{ item.post.authorName }}
                  </button>
                </span>
                <span class="meta-item">收藏于 {{ formatDateTime(item.favoritedAt) }}</span>
                <span class="meta-item is-metrics" aria-label="帖子互动数据">
                  <span class="row-metric" :title="`浏览 ${formatForumExactCount(item.post.viewCount)}`">
                    <Eye :size="12" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.post.viewCount) }}</span>
                  </span>
                  <span
                    class="row-metric"
                    :class="{'is-liked': Boolean(item.post.liked)}"
                    :title="`点赞 ${formatForumExactCount(item.post.likeCount)}`"
                  >
                    <ThumbsUp :size="11.5" :fill="item.post.liked ? 'currentColor' : 'none'" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.post.likeCount) }}</span>
                  </span>
                  <span
                    class="row-metric is-favorited"
                    :title="`收藏 ${formatForumExactCount(item.post.favoriteCount)}`"
                  >
                    <Bookmark :size="11.5" fill="currentColor" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.post.favoriteCount) }}</span>
                  </span>
                  <span class="row-metric" :title="`回复 ${formatForumExactCount(item.post.replyCount)}`">
                    <MessageSquare :size="11.5" aria-hidden="true" />
                    <span class="type-display">{{ formatForumCount(item.post.replyCount) }}</span>
                  </span>
                </span>
              </div>
            </div>

            <div class="row-actions">
              <button
                type="button"
                class="favorite-remove-btn"
                :disabled="isFavoriteRemoving(item.postId)"
                :aria-busy="isFavoriteRemoving(item.postId)"
                @click="emit('remove-favorite', item.postId)"
              >
                <BookmarkX :size="13.5" aria-hidden="true" />
                <span>{{ isFavoriteRemoving(item.postId) ? '处理中…' : '取消收藏' }}</span>
              </button>
            </div>
          </div>

          <!-- 失效收藏占位项（原帖已删除或已隐藏/下架） -->
          <div v-else class="manage-row-main">
            <div class="row-thumb is-static is-unavailable-thumb" aria-hidden="true">
              <Trash2 v-if="item.unavailableReason === 'deleted'" :size="18" class="unavailable-thumb-icon" />
              <EyeOff v-else :size="18" class="unavailable-thumb-icon" />
            </div>

            <div class="row-body">
              <div class="row-title-line">
                <span class="row-unavailable-title">{{ formatFavoriteUnavailableText(item.unavailableReason) }}</span>
                <span class="row-status-tag is-hidden">已失效</span>
              </div>

              <div class="row-meta">
                <span class="meta-item">收藏于 {{ formatDateTime(item.favoritedAt) }}</span>
                <span class="meta-item">原帖暂不可访问，可直接移除此收藏记录</span>
              </div>
            </div>

            <div class="row-actions">
              <button
                type="button"
                class="favorite-remove-btn is-remove"
                :disabled="isFavoriteRemoving(item.postId)"
                :aria-busy="isFavoriteRemoving(item.postId)"
                @click="emit('remove-favorite', item.postId)"
              >
                <Trash2 :size="13" aria-hidden="true" />
                <span>{{ isFavoriteRemoving(item.postId) ? '移除中…' : '移除收藏' }}</span>
              </button>
            </div>
          </div>
        </li>
      </ul>

      <footer v-if="favoritesTotal > favoritesPageSize" class="feed-pager">
        <n-pagination
          :page="favoritesPage"
          :page-size="favoritesPageSize"
          :item-count="favoritesTotal"
          size="small"
          @update:page="emit('change-favorites-page', $event)"
        />
      </footer>
    </template>

    <!-- 分区三：我的资源创作与分享管理台 -->
    <MarketCreatorPanel
      v-show="activeTab === 'resources'"
      ref="creatorPanelRef"
      :active="activeTab === 'resources'"
      :search="resourceSearch"
      @clear-search="clearResourceSearch"
    />

    <!-- ~ 帖子行右键扩展选择栏 -->
    <!-- * 说明：与行末「···」菜单共用菜单项构建函数，右击整行即可快速查看、编辑、下架、重新上架或删除 -->
    <!-- * 交互：展开期间高亮目标行；滚动、切页签、筛选变化或按 Esc 自动收起 -->
    <!-- * 依赖：postContextMenu、postContextMenuOptions 与 contextMenuThemeOverrides -->
    <!-- * 边界：版务隐藏帖展示禁用提示项，禁止绕过版务自行恢复 -->
    <n-dropdown
      trigger="manual"
      placement="bottom-start"
      :show="postContextMenu.visible"
      :x="postContextMenu.x"
      :y="postContextMenu.y"
      :options="postContextMenuOptions"
      :theme-overrides="contextMenuThemeOverrides"
      @clickoutside="closePostContextMenu"
      @select="handlePostContextMenuSelect"
    />

    <!-- 下架帖子确认弹窗 -->
    <n-modal
      :show="Boolean(withdrawTarget)"
      preset="card"
      title="确认下架帖子"
      style="width: min(92vw, 430px);"
      @update:show="handleWithdrawModalShow"
    >
      <div v-if="withdrawTarget" class="confirm-body">
        <p>确定要下架帖子<strong>「{{ withdrawTarget.title }}」</strong>吗？</p>
        <p class="confirm-note">
          下架后将从公开列表隐藏，已有分享短链也会同步失效；云端空间暂不释放，你可以随时在创作台或个人页重新上架或编辑。
        </p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button secondary :disabled="Boolean(withdrawingPostId)" @click="handleWithdrawModalShow(false)">取消</n-button>
          <n-button
            type="warning"
            :loading="Boolean(withdrawTarget && withdrawingPostId === withdrawTarget.id)"
            @click="confirmWithdrawPost"
          >
            确认下架
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 删帖确认弹窗 -->
    <n-modal
      :show="Boolean(deleteTarget)"
      preset="card"
      title="确认删除帖子"
      style="width: min(92vw, 430px);"
      @update:show="handleDeleteModalShow"
    >
      <div v-if="deleteTarget" class="confirm-body">
        <p>确定要永久删除帖子<strong>「{{ deleteTarget.title }}」</strong>吗？</p>
        <p class="confirm-note">
          删除后内容无法恢复
          <template v-if="deleteTarget.replyCount > 0">，该帖下的 {{ deleteTarget.replyCount }} 条回复也会一并移除</template>
          <template v-if="deleteTarget.storageBytes > 0">，并立即释放 {{ formatFileSize(deleteTarget.storageBytes) }} 托管空间</template>
          。
        </p>
      </div>
      <template #footer>
        <div class="confirm-footer">
          <n-button secondary :disabled="Boolean(deletingPostId)" @click="handleDeleteModalShow(false)">取消</n-button>
          <n-button
            type="error"
            :loading="Boolean(deleteTarget && deletingPostId === deleteTarget.id)"
            @click="confirmDeletePost"
          >
            确认删除
          </n-button>
        </div>
      </template>
    </n-modal>
  </section>
</template>

<style scoped lang="scss">
// =============== 容器尺寸自适应声明 ===============
// 说明：按左栏实际可用宽度响应（兼顾侧边栏展开/收起与窗口缩放），避免视口断点失准。
.studio-feed {
  container-type: inline-size;
  container-name: studio-feed;
  min-width: 0;
}

.studio-feed-head {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 16px;
  padding: 0 20px;
  min-height: 52px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.section-tabs {
  display: inline-flex;
  align-items: stretch;
  gap: 4px;
  flex-shrink: 0;
  min-width: 0;
}

.section-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 52px;
  padding: 0 10px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 14px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 700;

    &::after {
      content: '';
      position: absolute;
      left: 8px;
      right: 8px;
      bottom: -1px;
      height: 2px;
      background: var(--ds-brand);
      border-radius: 1px;
    }
  }
}

.studio-head-controls {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex: 1;
  min-width: 0;
  padding: 10px 0;
}

.search-pill {
  display: inline-flex;
  align-items: center;
  width: clamp(168px, 34cqi, 240px);
  max-width: 100%;
  height: 30px;
  padding: 0 8px 0 9px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  transition: border-color 140ms ease;

  &:focus-within {
    border-color: var(--ds-brand);

    .search-icon {
      color: var(--ds-brand);
    }
  }

  input {
    flex: 1;
    min-width: 0;
    border: none;
    outline: none;
    background: transparent;
    color: var(--ds-text-primary);
    font: inherit;
    font-size: 12.5px;
    padding: 0 6px;

    &::placeholder {
      color: var(--ds-text-muted);
    }
  }
}

.search-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
  transition: color 140ms ease;
}

.search-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  flex-shrink: 0;
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.refresh-icon-btn {
  width: 30px;
  height: 30px;
  padding: 0;
  flex-shrink: 0;
}

// =============== 我的收藏分类胶囊栏、条数提示、失效占位与行内互动计数 ===============
.favorites-category-bar {
  justify-content: space-between;
  gap: 6px 12px;
}

.favorites-category-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 6px;
  flex: 1 1 auto;
  min-width: 0;
}

.favorites-filter-summary {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
  flex-shrink: 0;
}

.favorites-count-hint {
  font-size: 12px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.favorites-reset-btn {
  display: inline-flex;
  align-items: center;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.manage-row.is-unavailable {
  background: color-mix(in srgb, var(--ds-text-muted) 4.5%, transparent);

  &:hover {
    background: color-mix(in srgb, var(--ds-text-muted) 7%, transparent);
  }
}

.row-thumb.is-unavailable-thumb {
  display: flex;
  align-items: center;
  justify-content: center;
  border-style: dashed;
  border-color: var(--ds-border-default);
  background: color-mix(in srgb, var(--ds-text-muted) 8%, var(--ds-bg-panel));
  color: var(--ds-text-muted);
}

.unavailable-thumb-icon {
  opacity: 0.7;
}

.row-unavailable-title {
  font-size: 14.5px;
  font-weight: 600;
  line-height: 1.45;
  color: var(--ds-text-muted);
}

.meta-author-link {
  border: none;
  padding: 0;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
  }
}

.meta-item.is-metrics {
  gap: 8px;
}

.row-metric {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;

  &.is-liked {
    color: var(--ds-brand);
    font-weight: 600;
  }

  &.is-favorited {
    color: var(--ds-warning);
    font-weight: 600;
  }
}

.favorite-remove-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-remove {
    border-color: var(--ds-border-default);
    background: var(--ds-bg-panel);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

// =============== 状态软筛选栏 ===============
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

// =============== 帖子管理行 ===============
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

  // 精华帖行（方案 A · 星环铭牌）：克制星金底晕 + 复用全局圆角流光括角，与状态标签清晰共存且摒弃左侧竖线。
  &.is-featured {
    --bracket-color: var(--ds-featured-accent);
    --bracket-size: 18px;
    background: var(--ds-featured-surface-bg);

    &::after {
      --bracket-len: 9px;
      z-index: 2;
    }

    &:hover,
    &:focus-within,
    &.is-context-active {
      background: var(--ds-featured-surface-hover-bg);

      &::after {
        --bracket-len: var(--bracket-size);
      }
    }

    &.is-context-active {
      box-shadow: inset 2px 0 0 var(--ds-featured-accent);
    }

    .row-thumb {
      border-color: var(--ds-featured-border);
      box-shadow: var(--ds-featured-glow);
    }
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
  gap: 8px;
  min-width: 0;
}

.row-title-btn {
  min-width: 0;
  border: none;
  padding: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 15.5px;
  font-weight: 600;
  line-height: 1.45;
  text-align: left;
  word-break: break-word;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
  }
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

  &.is-moderated {
    background: color-mix(in srgb, var(--ds-error) 10%, transparent);
    border: 1px solid var(--ds-error-border);
    color: var(--ds-error);
  }

  &.is-hidden {
    background: var(--ds-active-bg);
    color: var(--ds-text-muted);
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
  gap: 5px;
  white-space: nowrap;

  & + &::before {
    content: '·';
    opacity: 0.6;
  }
}

.dot {
  opacity: 0.6;
}

// =============== 行右上角未通过/下架说明徽标与浮层 ===============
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

  &.is-hidden {
    color: var(--ds-text-muted);
    background: var(--ds-active-bg);
    border-left-color: var(--ds-border-subtle);
    border-bottom-color: var(--ds-border-subtle);

    &:hover,
    &.is-open {
      color: var(--ds-text-primary);
      background: var(--ds-hover-bg);
      border-left-color: var(--ds-border-default);
      border-bottom-color: var(--ds-border-default);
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

  &.is-hidden {
    color: var(--ds-text-muted);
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

.row-actions {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}

.row-more-btn {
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
    opacity: 0.45;
    cursor: default;
  }
}

.feed-state {
  padding: 48px 24px;
  text-align: center;
}

.state-title {
  margin: 0 0 6px;
  font-size: 15px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.state-desc {
  margin: 0 0 14px;
  font-size: 13px;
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

// =============== 不同容器宽度下的头部与列表排版 ===============
// 说明：中窄宽度切换为两层平铺头部（上层分区标签带底边线、下层无框同底搜索行），去除多余背景层次与套框。
@container studio-feed (max-width: 640px) {
  .studio-feed-head {
    flex-direction: column;
    align-items: stretch;
    justify-content: flex-start;
    gap: 0;
    min-height: 0;
    padding: 0;
  }

  .section-tabs {
    width: 100%;
    padding: 0 16px;
    border-bottom: 1px solid var(--ds-border-subtle);

    &:last-child {
      border-bottom: none;
    }
  }

  .section-tab {
    height: 46px;
    padding: 0 10px;
  }

  .studio-head-controls {
    width: 100%;
    justify-content: space-between;
    padding: 7px 16px;
    background: transparent;
    transition: box-shadow 140ms ease;

    &:focus-within {
      box-shadow: inset 0 -1px 0 var(--ds-brand);
    }
  }

  .search-pill {
    flex: 1;
    width: auto;
    height: 32px;
    padding: 0;
    border: none;
    border-radius: 0;
    background: transparent;
  }

  .status-bar {
    padding: 9px 16px;
    gap: 6px;
  }

  .favorites-category-bar {
    gap: 6px 10px;
  }

  .status-pill {
    height: 27px;
    padding: 0 9px;
  }

  .manage-row {
    padding: 14px 16px;
  }

  .manage-row-main {
    gap: 12px;
  }

  .row-thumb {
    width: 96px;
  }

  .feed-pager {
    padding-left: 16px;
    padding-right: 16px;
  }
}

@container studio-feed (max-width: 400px) {
  .section-tabs {
    padding: 0 12px;
    gap: 2px;
    overflow-x: auto;
    scrollbar-width: none;

    &::-webkit-scrollbar {
      display: none;
    }
  }

  .section-tab {
    height: 44px;
    padding: 0 8px;
    gap: 5px;
    font-size: 13.5px;
  }

  .studio-head-controls {
    padding: 6px 12px;
  }

  .status-bar {
    padding: 8px 12px;
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;

    &::-webkit-scrollbar {
      display: none;
    }
  }

  .favorites-category-bar {
    flex-direction: column;
    align-items: stretch;
    overflow-x: visible;
    gap: 6px;
  }

  .favorites-category-pills {
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;

    &::-webkit-scrollbar {
      display: none;
    }
  }

  .favorites-filter-summary {
    justify-content: flex-end;
    width: 100%;
    margin-left: 0;
  }

  .status-pill {
    flex-shrink: 0;
    padding: 0 8px;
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

  .feed-pager {
    padding-left: 12px;
    padding-right: 12px;
  }
}
</style>
