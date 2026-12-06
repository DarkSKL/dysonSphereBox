import {computed, ref, shallowRef, watch} from 'vue'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import {accountSessionKey, syncNotificationSession} from '../pages/services/account'
import {
  fetchNotificationInbox,
  fetchNotificationUnread,
  markAllNotificationsRead,
  markNotificationRead,
  type InboxEntry,
  type InboxPage,
  type UnreadCount,
} from '../services/notifications'
import {useAnnouncements} from './useAnnouncements'

// =============== 应用级消息状态 ===============
// 说明：切换账号时整体作废同步队列；连续 SSE 事件合并为当前一轮和至多一轮补查。
interface RefreshScope {
  key: string
  unread: boolean
  list: boolean
  more: boolean
  running: boolean
}

const announcements = useAnnouncements()
const panelOpen = ref(false)
const announcementTab = ref(false)
const unread = shallowRef<UnreadCount | null>(null)
const inbox = shallowRef<Pick<InboxPage, 'page' | 'list'> | null>(null)
const listRevision = ref(0)
const hasMore = ref(false)
const moreError = ref('')
const listLoading = ref(false)
const listError = ref('')
const actionError = ref('')
const markingAllRead = ref(false)
const unreadCount = computed(() => unread.value?.total ?? 0)
const hasUnread = computed(() => unreadCount.value > 0 || announcements.hasUnread.value)
const optimisticReadAt = new Map<string, string>()
let scope: RefreshScope | undefined
let syncAnnouncement = false

function isCurrent(current: RefreshScope): boolean {
  return scope === current && current.key === accountSessionKey.value
}

// 本地同步站内信条目的已读时间，避免点击展开或一键已读后等待重拉整页列表造成闪烁。
function patchInboxEntriesReadAt(ids: ReadonlySet<string>, readAt: string): void {
  const currentInbox = inbox.value
  if (!currentInbox || !ids.size) return
  let changed = false
  const list = currentInbox.list.map((item) => {
    if (!ids.has(item.ID) || item.readAt === readAt) return item
    changed = true
    return {...item, readAt} as InboxEntry
  })
  if (changed) inbox.value = {page: currentInbox.page, list}
}

// 后端查询没有前端副作用，只有请求归属与当前页面匹配且未处于一键已读提交期间时才更新未读数。
async function loadCount(current: RefreshScope): Promise<void> {
  try {
    const count = await fetchNotificationUnread(current.key)
    if (isCurrent(current) && !markingAllRead.value) unread.value = count
  } catch {
    if (isCurrent(current)) void syncNotificationSession(current.key)
  }
}

// 续载只读取下一批；刷新重读已经展示的范围，使新增、撤回及已读状态同步生效。
async function loadInbox(current: RefreshScope, append: boolean): Promise<void> {
  const previous = inbox.value
  const last = previous?.page ?? 1
  const first = append ? last + 1 : 1
  const end = append ? first : last
  const entries = new Map<string, InboxEntry>()
  if (append) {
    for (const entry of previous?.list ?? []) entries.set(entry.ID, entry)
  }
  listLoading.value = true
  listError.value = ''
  moreError.value = ''
  try {
    for (let page = first; page <= end; page++) {
      const result = await fetchNotificationInbox(current.key, page)
      if (!isCurrent(current)) return
      for (const entry of result.list) {
        const pendingReadAt = !entry.readAt && !entry.recalledAt ? optimisticReadAt.get(entry.ID) : undefined
        entries.set(entry.ID, pendingReadAt ? ({...entry, readAt: pendingReadAt} as InboxEntry) : entry)
      }
      const remaining = result.list.length > 0 && page * result.pageSize < result.total
      if (!remaining || page === end) {
        inbox.value = {page, list: [...entries.values()]}
        hasMore.value = remaining
        if (!append) listRevision.value += 1
        break
      }
    }
  } catch (error) {
    if (isCurrent(current)) {
      const target = append ? moreError : listError
      target.value = error instanceof Error ? error.message : String(error)
      void syncNotificationSession(current.key)
    }
  } finally {
    if (isCurrent(current)) listLoading.value = false
  }
}

// 先消费本轮刷新标志，执行中到达的信号会在本轮完成后补查。
async function drain(current: RefreshScope): Promise<void> {
  current.running = true
  try {
    while (isCurrent(current) && (current.unread || current.list || current.more)) {
      const count = current.unread
      const list = current.list && panelOpen.value
      const append = current.more && panelOpen.value && !announcementTab.value
      current.more = false
      current.unread = false
      current.list = false
      await Promise.all([
        count ? loadCount(current) : undefined,
        list || append ? loadInbox(current, !list) : undefined,
      ])
    }
  } finally {
    current.running = false
  }
}

function refresh(count = true, list = panelOpen.value): void {
  if (!scope) return
  scope.unread ||= count
  scope.list ||= list
  if (!scope.running) void drain(scope)
}

// =============== 旧公告同步 ===============
// 说明：连接成功后重查公告；等待正在展示的历史详情和用户确认完成，以保留其版本绑定。
function flushAnnouncements(): void {
  if (!scope || !syncAnnouncement || announcements.checking.value || announcements.pending.value || announcements.historyDetailOpen.value || announcements.historyDetailPending.value) return
  syncAnnouncement = false
  void announcements.check(false, true)
}

// =============== 应用监听 ===============
// 说明：在账号引导前接收 Wails 事件；账号首次可用时补查，即使连接或事件先于界面初始化。
export function installNotificationSync(): () => void {
  const disposeScope = watch(accountSessionKey, (key) => {
    scope = key ? {key, unread: false, list: false, more: false, running: false} : undefined
    unread.value = null
    inbox.value = null
    listRevision.value = 0
    optimisticReadAt.clear()
    panelOpen.value = false
    announcementTab.value = false
    hasMore.value = false
    moreError.value = ''
    listLoading.value = false
    listError.value = ''
    actionError.value = ''
    markingAllRead.value = false
    syncAnnouncement = false
    announcements.resetSession()
    if (key) {
      refresh()
      void announcements.check()
    }
  }, {immediate: true, flush: 'sync'})
  const disposeAnnouncement = watch([
    announcements.checking, announcements.pending, announcements.historyDetailOpen, announcements.historyDetailPending,
  ], flushAnnouncements)
  const runtime = window as Window & {runtime?: {EventsOnMultiple?: unknown}}
  const disposeEvents = typeof runtime.runtime?.EventsOnMultiple === 'function'
    ? EventsOn('system:notifications', (key: string, event: string) => {
        if (scope?.key !== key) return
        if (event === 'invalidated') {
          void syncNotificationSession(key)
          return
        }
        if (event === 'connected') {
          syncAnnouncement = true
          flushAnnouncements()
          if (panelOpen.value && announcementTab.value) void announcements.loadHistory()
        }
        if (event === 'connected' || event === 'notify:message' || event === 'notify:recall') refresh()
      })
    : undefined
  const retry = (): void => { if (scope) void announcements.check() }
  window.addEventListener('focus', retry)
  window.addEventListener('online', retry)
  return () => {
    window.removeEventListener('focus', retry)
    window.removeEventListener('online', retry)
    disposeEvents?.()
    disposeScope()
    disposeAnnouncement()
    scope = undefined
  }
}

// =============== 面板操作 ===============
// 说明：面板打开和翻页只查询；标读有独立的提交反馈，切号后丢弃任何旧结果。
export function useNotifications() {
  function setPanelOpen(open: boolean): void {
    panelOpen.value = open && !!scope
    if (panelOpen.value) refresh()
  }

  function setAnnouncementTab(active: boolean): void {
    announcementTab.value = active
  }

  function loadMore(): void {
    if (!scope || !panelOpen.value || announcementTab.value || listLoading.value || !hasMore.value) return
    scope.more = true
    if (!scope.running) void drain(scope)
  }

  // =============== 自动标读 ===============
  // 说明：点击未读站内信即乐观标为已读并按条目去重提交，支持连续点选多条；失败时回滚本地状态并同步未读数。
  async function markRead(entry: InboxEntry): Promise<void> {
    const current = scope
    if (!current || entry.readAt || entry.recalledAt || optimisticReadAt.has(entry.ID)) return
    const readAt = new Date().toISOString()
    const target = new Set([entry.ID])
    optimisticReadAt.set(entry.ID, readAt)
    actionError.value = ''
    patchInboxEntriesReadAt(target, readAt)
    if (unread.value && unread.value.total > 0) {
      unread.value = {...unread.value, total: Math.max(0, unread.value.total - 1)}
    }
    try {
      await markNotificationRead(current.key, entry.ID)
      if (isCurrent(current)) {
        optimisticReadAt.delete(entry.ID)
        refresh(true, false)
      }
    } catch (error) {
      if (isCurrent(current)) {
        optimisticReadAt.delete(entry.ID)
        patchInboxEntriesReadAt(target, '')
        actionError.value = error instanceof Error ? error.message : String(error)
        refresh(true, false)
        void syncNotificationSession(current.key)
      }
    }
  }

  // =============== 一键已读 ===============
  // 说明：批量确认当前账号全部桌面可见未读站内信；先乐观清空本地未读态，完成后以服务端未读数为准，失败时回滚并同步列表。
  async function markAllRead(): Promise<boolean> {
    const current = scope
    if (!current || markingAllRead.value) return false
    const pendingIDs = (inbox.value?.list ?? [])
      .filter((entry) => !entry.readAt && !entry.recalledAt && !optimisticReadAt.has(entry.ID))
      .map((entry) => entry.ID)
    if (unreadCount.value <= 0 && pendingIDs.length === 0) return false
    const readAt = new Date().toISOString()
    const pendingSet = new Set(pendingIDs)
    const previousUnread = unread.value
    markingAllRead.value = true
    actionError.value = ''
    for (const id of pendingIDs) optimisticReadAt.set(id, readAt)
    patchInboxEntriesReadAt(pendingSet, readAt)
    if (unread.value) {
      unread.value = {...unread.value, total: 0, categories: {}}
    }
    try {
      await markAllNotificationsRead(current.key)
      if (isCurrent(current)) {
        for (const id of pendingIDs) optimisticReadAt.delete(id)
        markingAllRead.value = false
        refresh(true, false)
      }
      return true
    } catch (error) {
      if (isCurrent(current)) {
        for (const id of pendingIDs) optimisticReadAt.delete(id)
        markingAllRead.value = false
        patchInboxEntriesReadAt(pendingSet, '')
        unread.value = previousUnread
        actionError.value = error instanceof Error ? error.message : String(error)
        refresh(true, panelOpen.value)
        void syncNotificationSession(current.key)
      }
      return false
    }
  }

  return {
    unreadCount, hasUnread, inbox, listRevision, hasMore, moreError, listLoading, listError, actionError, markingAllRead,
    setPanelOpen, setAnnouncementTab, loadMore, markRead, markAllRead, refresh,
  }
}
