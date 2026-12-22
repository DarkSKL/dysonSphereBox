import {computed, ref, watch} from 'vue'
import {accountSessionKey, requestOpenAccountModal} from '../../pages/services/account'
import {serverEffectiveAddress} from '../../pages/services/server'
import {router} from '../../router'
import type {ResourceType} from '../../types/market'

// =============== 社区创作工作台多标签会话管理 ===============
// 说明：统一托管论坛帖子（文档）与 5 类社区资源的临时编辑标签，支持跨页打开、同目标去重聚焦、未保存红点状态、
//       提交成功回执与账号/服务器切换时的安全回收；与具体编辑器的 DOM 生命周期解耦。
// 边界：单会话最多同时打开 6 个临时编辑标签，超出时提示用户先关闭不需要的标签；切换账号或服务器时立即清空全部标签。

export const MAX_CREATOR_STUDIO_TABS = 6

export type CreatorStudioTabKind = 'post' | 'resource'

export interface CreatorStudioReceipt {
  readonly kind: CreatorStudioTabKind
  readonly targetId: number
  readonly title: string
  readonly state: 'published' | 'visible' | 'pending' | 'manual' | 'rejected'
  readonly isEdit: boolean
  readonly message: string
  readonly reviewReason?: string
  readonly resourceType?: ResourceType
}

export interface CreatorStudioTab {
  readonly id: string
  readonly dedupeKey?: string
  readonly kind: CreatorStudioTabKind
  readonly mode: 'create' | 'edit'
  title: string
  dirty: boolean
  submitting: boolean
  resourceType?: ResourceType
  readonly postId?: number
  localDraftId?: number
  readonly resourceId?: number
  readonly initialCategoryId?: number
  readonly restoreLocalDraft?: boolean
  readonly returnTo?: string
  readonly createdAt: number
  receipt?: CreatorStudioReceipt | null
}

const STUDIO_ROUTE_PATH = '/community/studio'

const tabs = ref<CreatorStudioTab[]>([])
const activeTabId = ref<string>('home')
let tabSequence = 0

const openTabsCount = computed(() => tabs.value.length)
const hasDirtyTabs = computed(() => tabs.value.some((tab) => tab.dirty))
const hasSubmittingTabs = computed(() => tabs.value.some((tab) => tab.submitting))
const activeTab = computed<CreatorStudioTab | null>(() => (
  tabs.value.find((tab) => tab.id === activeTabId.value) ?? null
))

function ensureAuthenticated(): boolean {
  if (accountSessionKey.value) return true
  requestOpenAccountModal()
  return false
}

async function navigateToStudio(): Promise<void> {
  if (router.currentRoute.value.path !== STUDIO_ROUTE_PATH) {
    await router.push(STUDIO_ROUTE_PATH)
  }
}

function findByDedupeKey(dedupeKey?: string): CreatorStudioTab | undefined {
  if (!dedupeKey) return undefined
  return tabs.value.find((item) => item.dedupeKey === dedupeKey)
}

function pushOrFocusTab(tab: CreatorStudioTab): {opened: boolean; limitReached?: boolean; tab?: CreatorStudioTab} {
  const existing = findByDedupeKey(tab.dedupeKey)
  if (existing) {
    activeTabId.value = existing.id
    void navigateToStudio()
    return {opened: true, tab: existing}
  }
  if (tabs.value.length >= MAX_CREATOR_STUDIO_TABS) {
    return {opened: false, limitReached: true}
  }
  tabs.value = [...tabs.value, tab]
  activeTabId.value = tab.id
  void navigateToStudio()
  return {opened: true, tab}
}

// 切号或切服时清空所有工作台临时标签，触发子编辑器卸载并释放全部本机预览令牌。
watch([accountSessionKey, serverEffectiveAddress], () => {
  tabs.value = []
  activeTabId.value = 'home'
}, {flush: 'sync'})

export function openStudioHome(): void {
  if (!ensureAuthenticated()) return
  activeTabId.value = 'home'
  void navigateToStudio()
}

export function openStudioNewPost(options?: {categoryId?: number; returnTo?: string}): {opened: boolean; limitReached?: boolean} {
  if (!ensureAuthenticated()) return {opened: false}
  const id = `post:new:${++tabSequence}`
  return pushOrFocusTab({
    id,
    kind: 'post',
    mode: 'create',
    title: '未命名帖子',
    dirty: false,
    submitting: false,
    initialCategoryId: options?.categoryId,
    returnTo: options?.returnTo,
    createdAt: Date.now(),
    receipt: null,
  })
}

export function openStudioEditPost(postId: number, returnTo?: string): {opened: boolean; limitReached?: boolean} {
  if (!ensureAuthenticated() || !Number.isSafeInteger(postId) || postId <= 0) return {opened: false}
  const dedupeKey = `post:edit:${postId}`
  return pushOrFocusTab({
    id: `${dedupeKey}:${++tabSequence}`,
    dedupeKey,
    kind: 'post',
    mode: 'edit',
    title: `编辑帖子 #${postId}`,
    dirty: false,
    submitting: false,
    postId,
    returnTo,
    createdAt: Date.now(),
    receipt: null,
  })
}

export function openStudioPostDraft(draftId: number, returnTo?: string): {opened: boolean; limitReached?: boolean} {
  if (!ensureAuthenticated() || !Number.isSafeInteger(draftId) || draftId <= 0) return {opened: false}
  const dedupeKey = `post:draft:${draftId}`
  return pushOrFocusTab({
    id: `${dedupeKey}:${++tabSequence}`,
    dedupeKey,
    kind: 'post',
    mode: 'create',
    title: '恢复草稿中…',
    dirty: false,
    submitting: false,
    localDraftId: draftId,
    returnTo,
    createdAt: Date.now(),
    receipt: null,
  })
}

const RESOURCE_SHORT_LABELS: Record<ResourceType, string> = {
  mod: '模组',
  blueprint: '蓝图',
  save: '存档',
  mecha: '机甲',
  shell: '球壳',
}

export function openStudioNewResource(
  resourceType: ResourceType = 'blueprint',
  options?: {returnTo?: string; restoreLocalDraft?: boolean},
): {opened: boolean; limitReached?: boolean} {
  if (!ensureAuthenticated()) return {opened: false}
  const id = `resource:new:${++tabSequence}`
  return pushOrFocusTab({
    id,
    kind: 'resource',
    mode: 'create',
    title: `未命名${RESOURCE_SHORT_LABELS[resourceType] ?? '资源'}`,
    dirty: false,
    submitting: false,
    resourceType,
    restoreLocalDraft: Boolean(options?.restoreLocalDraft),
    returnTo: options?.returnTo,
    createdAt: Date.now(),
    receipt: null,
  })
}

export function openStudioEditResource(resourceId: number, returnTo?: string): {opened: boolean; limitReached?: boolean} {
  if (!ensureAuthenticated() || !Number.isSafeInteger(resourceId) || resourceId <= 0) return {opened: false}
  const dedupeKey = `resource:edit:${resourceId}`
  return pushOrFocusTab({
    id: `${dedupeKey}:${++tabSequence}`,
    dedupeKey,
    kind: 'resource',
    mode: 'edit',
    title: `编辑资源 #${resourceId}`,
    dirty: false,
    submitting: false,
    resourceId,
    returnTo,
    createdAt: Date.now(),
    receipt: null,
  })
}

export function activateStudioTab(id: string): void {
  if (id === 'home') {
    activeTabId.value = 'home'
    return
  }
  if (tabs.value.some((tab) => tab.id === id)) {
    activeTabId.value = id
  }
}

export function updateStudioTab(
  id: string,
  patch: Partial<Pick<CreatorStudioTab, 'title' | 'dirty' | 'submitting' | 'resourceType' | 'localDraftId' | 'receipt'>>,
): void {
  const target = tabs.value.find((item) => item.id === id)
  if (!target) return
  if (patch.title !== undefined) target.title = patch.title
  if (patch.dirty !== undefined) target.dirty = patch.dirty
  if (patch.submitting !== undefined) target.submitting = patch.submitting
  if (patch.resourceType !== undefined) target.resourceType = patch.resourceType
  if (patch.localDraftId !== undefined) target.localDraftId = patch.localDraftId
  if (patch.receipt !== undefined) target.receipt = patch.receipt
}

export function closeStudioTab(id: string): void {
  const idx = tabs.value.findIndex((item) => item.id === id)
  if (idx < 0) return
  const next = tabs.value.filter((item) => item.id !== id)
  tabs.value = next
  if (activeTabId.value === id) {
    if (next.length === 0) {
      activeTabId.value = 'home'
    } else {
      activeTabId.value = next[Math.min(idx, next.length - 1)].id
    }
  }
}

export function useCreatorStudio() {
  return {
    tabs,
    activeTabId,
    activeTab,
    openTabsCount,
    hasDirtyTabs,
    hasSubmittingTabs,
    openStudioHome,
    openStudioNewPost,
    openStudioEditPost,
    openStudioPostDraft,
    openStudioNewResource,
    openStudioEditResource,
    activateStudioTab,
    updateStudioTab,
    closeStudioTab,
  }
}
