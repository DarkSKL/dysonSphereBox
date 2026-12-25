<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {AlertTriangle, Bell, CheckCheck, Gift, ListChecks, Loader2, Megaphone, RotateCw, Trash2, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {useAnnouncements} from '../../composables/useAnnouncements'
import {useNotifications} from '../../composables/useNotifications'
import {accountSessionKey} from '../../pages/services/account'
import type {HistoryRow} from '../../composables/useAnnouncements'
import {formatDate} from '../../utils/format'
import OrbitalLoader from '../common/orbital-loader.vue'
import NotificationFeed from './notification-feed.vue'
import NotificationInbox from './notification-inbox.vue'

const props = defineProps<{
  readonly disabled: boolean
  readonly mountTarget: HTMLElement | null
}>()
type NotificationTab = 'inbox' | 'announcement'
type ConfirmDialogState =
  | {
      readonly kind: 'batch'
      readonly ids: string[]
      readonly title: string
      readonly description: string
      readonly confirmLabel: string
    }
  | {
      readonly kind: 'clearRead'
      readonly title: string
      readonly description: string
      readonly confirmLabel: string
    }

// =============== 消息侧栏状态 ===============
// 说明：侧栏管理入口、分类、批量删除模式与抽屉内嵌确认层；列表查询和确认查阅使用应用级状态。
const show = ref(false)
const tab = ref<NotificationTab>('inbox')
const batchMode = ref(false)
const confirmDialog = ref<ConfirmDialogState | null>(null)
const confirmSubmitting = ref(false)
const trigger = ref<HTMLButtonElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const confirmCard = ref<HTMLElement | null>(null)
const inboxRef = ref<InstanceType<typeof NotificationInbox> | null>(null)
const message = useMessage()
const announcements = useAnnouncements()
const notifications = useNotifications()
let confirmSeq = 0

const triggerLabel = computed(() => {
  const unread = notifications.unreadCount.value
  const latest = announcements.hasUnread.value
  return ['消息中心', unread ? `${unread} 条未读站内信` : '', latest ? '有待查阅公告' : ''].filter(Boolean).join('，')
})
const counterLabel = computed(() => notifications.unreadCount.value > 99 ? '99+' : String(notifications.unreadCount.value))
const hasUnreadInbox = computed(() => (
  notifications.unreadCount.value > 0 ||
  Boolean(notifications.inbox.value?.list.some((item) => !item.readAt && !item.recalledAt))
))
const refreshing = computed(() => (
  tab.value === 'announcement'
    ? announcements.historyLoading.value
    : (notifications.listLoading.value || notifications.markingAllRead.value || notifications.removingRead.value || confirmSubmitting.value)
))
const markAllDisabled = computed(() => (
  notifications.markingAllRead.value ||
  notifications.listLoading.value ||
  notifications.removingRead.value ||
  confirmSubmitting.value ||
  !hasUnreadInbox.value
))
const markAllTitle = computed(() => {
  if (notifications.markingAllRead.value) return '正在全部标为已读…'
  return hasUnreadInbox.value ? '全部已读' : '暂无未读站内信'
})
const markAllAriaLabel = computed(() => {
  if (notifications.markingAllRead.value) return '正在将全部未读站内信标为已读'
  return hasUnreadInbox.value ? '将全部未读站内信标为已读' : '全部已读，当前暂无未读站内信'
})
const batchToggleDisabled = computed(() => {
  if (confirmSubmitting.value || notifications.removingRead.value) return true
  if (batchMode.value) return false
  return !notifications.hasReadLoaded.value || notifications.listLoading.value
})
const batchToggleTitle = computed(() => {
  if (batchMode.value) return '退出批量选择'
  if (!notifications.hasReadLoaded.value) return '暂无可删除的已读站内信'
  return '批量选择'
})
const batchToggleAriaLabel = computed(() => {
  if (batchMode.value) return '退出批量选择模式'
  if (!notifications.hasReadLoaded.value) return '批量选择，当前暂无可删除的已读站内信'
  return '开启站内信批量选择模式'
})
const clearReadDisabled = computed(() => (
  !notifications.hasDeletableRead.value ||
  notifications.removingRead.value ||
  notifications.listLoading.value ||
  confirmSubmitting.value
))
const clearReadTitle = computed(() => {
  if (notifications.removingRead.value) return '正在清理已读站内信…'
  if (!notifications.hasDeletableRead.value) return '暂无可清理的已读站内信'
  return '清理全部已读'
})
const clearReadAriaLabel = computed(() => {
  if (notifications.removingRead.value) return '正在清理全部已读站内信'
  if (!notifications.hasDeletableRead.value) return '清理全部已读，当前暂无可清理的已读站内信'
  return '清理当前账号全部已读站内信'
})

// =============== 批量选择与内嵌确认层 ===============
// 说明：统一协调站内信右键菜单、批量选择模式与抽屉内嵌二次确认，避免切页、关抽屉或切号后残留状态。
const resetInboxInteractions = (force = false): void => {
  inboxRef.value?.closeContextMenu()
  batchMode.value = false
  inboxRef.value?.clearSelection()
  if (force || !confirmSubmitting.value) {
    confirmSeq += 1
    confirmDialog.value = null
    confirmSubmitting.value = false
  }
}

const toggleBatchMode = (): void => {
  if (batchToggleDisabled.value) return
  inboxRef.value?.closeContextMenu()
  batchMode.value = !batchMode.value
}

const enterBatchMode = (): void => {
  if (confirmSubmitting.value || notifications.removingRead.value) return
  batchMode.value = true
}

const exitBatchMode = (): void => {
  if (confirmSubmitting.value || notifications.removingRead.value) return
  batchMode.value = false
}

const openBatchDeleteConfirm = (ids: string[]): void => {
  if (!ids.length || confirmSubmitting.value || notifications.removingRead.value) return
  inboxRef.value?.closeContextMenu()
  confirmDialog.value = {
    kind: 'batch',
    ids: [...ids],
    title: '删除选中的站内信',
    description: `将删除已选中的 ${ids.length} 条已读站内信，删除后不可恢复。`,
    confirmLabel: '确认删除',
  }
  void nextTick(() => {
    confirmCard.value?.focus({preventScroll: true})
  })
}

const openClearReadConfirm = (): void => {
  if (clearReadDisabled.value) return
  inboxRef.value?.closeContextMenu()
  confirmDialog.value = {
    kind: 'clearRead',
    title: '清理全部已读站内信',
    description: '将删除当前账号下所有已读站内信（含已撤回记录），未读消息会完整保留，删除后不可恢复。',
    confirmLabel: '清空已读',
  }
  void nextTick(() => {
    confirmCard.value?.focus({preventScroll: true})
  })
}

const closeConfirmDialog = (restorePanelFocus = true): void => {
  if (confirmSubmitting.value) return
  confirmDialog.value = null
  if (restorePanelFocus && show.value) {
    void nextTick(() => {
      panel.value?.focus({preventScroll: true})
    })
  }
}

const submitConfirmDialog = async (): Promise<void> => {
  const current = confirmDialog.value
  if (!current || confirmSubmitting.value) return
  const token = ++confirmSeq
  confirmSubmitting.value = true
  try {
    if (current.kind === 'batch') {
      const result = await notifications.removeEntries(current.ids)
      if (confirmSeq !== token) return
      confirmDialog.value = null
      if (result.ok) {
        batchMode.value = false
        inboxRef.value?.clearSelection()
        message.success(`已删除 ${result.affected} 条已读站内信`)
      } else if (result.error) {
        message.error(result.error)
      }
      return
    }
    const result = await notifications.removeAllRead()
    if (confirmSeq !== token) return
    confirmDialog.value = null
    if (result.ok) {
      if (batchMode.value) {
        batchMode.value = false
        inboxRef.value?.clearSelection()
      }
      message.success(result.affected > 0 ? `已清理 ${result.affected} 条已读站内信` : '暂无可清理的已读站内信')
    } else if (result.error) {
      message.error(result.error)
    }
  } finally {
    if (confirmSeq === token) {
      confirmSubmitting.value = false
      if (show.value && !confirmDialog.value) {
        void nextTick(() => {
          panel.value?.focus({preventScroll: true})
        })
      }
    }
  }
}

// =============== 侧栏操作与焦点 ===============
// 说明：点按或聚焦到外部时收起，同时显式豁免站内信右键菜单弹层防止误关；
//       Esc 键按「确认层 → 右键菜单 → 批量模式 → 抽屉」逐层收敛，关闭抽屉时将焦点还给铃铛。
const isInsideNotificationOverlay = (target: Node): boolean => {
  const element = target instanceof Element ? target : target.parentElement
  return Boolean(element?.closest('[data-notification-context-menu], .notification-inbox-context-menu, .n-message-container'))
}
const restoreTriggerFocus = (): void => {
  if (!show.value && !props.disabled) trigger.value?.focus({preventScroll: true})
}
const closePanel = (restoreFocus = true): void => {
  resetInboxInteractions()
  show.value = false
  if (restoreFocus) restoreTriggerFocus()
}
const togglePanel = (): void => {
  if (show.value) closePanel()
  else if (!props.disabled) show.value = true
}
const selectTab = (value: NotificationTab): void => {
  if (tab.value === value) return
  if (value === 'announcement') resetInboxInteractions()
  tab.value = value
  notifications.setAnnouncementTab(value === 'announcement')
  if (show.value && value === 'announcement') refreshCurrentTab()
}
const handleTabKeys = (event: KeyboardEvent): void => {
  let next: NotificationTab
  switch (event.key) {
    case 'Home': next = 'inbox'; break
    case 'End': next = 'announcement'; break
    case 'ArrowLeft':
    case 'ArrowRight': next = tab.value === 'inbox' ? 'announcement' : 'inbox'; break
    default: return
  }
  event.preventDefault()
  selectTab(next)
  panel.value?.querySelector<HTMLElement>(`#notification-tab-${next}`)?.focus()
}
const dismissFromOutside = (event: Event): void => {
  if (!show.value || !(event.target instanceof Node)) return
  if (isInsideNotificationOverlay(event.target)) return
  if (!trigger.value?.contains(event.target) && !panel.value?.contains(event.target)) closePanel(false)
}
const handleEscapeHierarchy = (event: KeyboardEvent): boolean => {
  if (!show.value || announcements.historyDetailOpen.value) return false
  if (confirmDialog.value) {
    event.preventDefault()
    event.stopPropagation()
    closeConfirmDialog()
    return true
  }
  if (inboxRef.value?.isContextMenuOpen()) {
    event.preventDefault()
    event.stopPropagation()
    inboxRef.value.closeContextMenu()
    panel.value?.focus({preventScroll: true})
    return true
  }
  if (batchMode.value) {
    event.preventDefault()
    event.stopPropagation()
    exitBatchMode()
    return true
  }
  return false
}
const handleWindowKeydown = (event: KeyboardEvent): void => {
  if (event.key !== 'Escape') return
  handleEscapeHierarchy(event)
}
const dismissFromKeyboard = (event: KeyboardEvent): void => {
  if (handleEscapeHierarchy(event)) return
  event.preventDefault()
  event.stopPropagation()
  closePanel()
}
const refreshCurrentTab = (): void => {
  if (tab.value === 'announcement') void announcements.loadHistory()
  else notifications.refresh()
}
const markAllInboxRead = (): void => {
  void notifications.markAllRead()
}

// =============== 公告列表与查阅 ===============
// 说明：详情沿用正文可见性和版本校验；刷新与分页重新查询历史公告。
const detailBody = ref<HTMLElement | null>(null)
const detailExpired = ref(false)
const kindLabel = (kind: string): string => kind === 'promotion' ? '推广' : kind === 'announcement' ? '公告' : '通知'
const formatTime = (value: string | null | undefined): string => {
  if (!value) return '时间未知'
  const time = new Date(value)
  return Number.isNaN(time.getTime()) ? '时间未知' : time.toLocaleString()
}
const openDetail = async (entry: HistoryRow): Promise<void> => {
  closePanel(false)
  await announcements.openHistoryDetail(entry)
  await nextTick()
  await verifyDetail()
}
const reopenAnnouncementList = (): void => {
  announcements.closeHistoryDetail()
  if (!props.disabled) show.value = true
}
const verifyDetail = async (): Promise<void> => {
  detailExpired.value = announcements.isHistoryExpired()
  await announcements.verifyHistoryVisible(props.disabled ? null : detailBody.value)
}
const acknowledgeDetail = async (): Promise<void> => {
  await verifyDetail()
  if (!props.disabled && announcements.historyDetailReady.value) await announcements.acknowledgeHistory()
}

// =============== 面板与账号生命周期 ===============
// 说明：打开时同步当前类别；关闭、切号、门禁关闭和卸载时撤销批量模式、右键菜单与确认层。
watch(show, async (opened) => {
  notifications.setPanelOpen(opened)
  if (!opened) {
    resetInboxInteractions()
    return
  }
  if (tab.value === 'announcement') refreshCurrentTab()
  await nextTick()
  if (show.value) panel.value?.focus({preventScroll: true})
}, {flush: 'sync'})
watch(() => props.disabled, (disabled) => {
  if (disabled) {
    closePanel(false)
    announcements.closeHistoryDetail()
  }
})
watch(accountSessionKey, () => {
  resetInboxInteractions(true)
  closePanel(false)
  selectTab('inbox')
})
let expiryTimer: ReturnType<typeof setInterval> | undefined
watch(announcements.historyDetailOpen, (opened) => {
  clearInterval(expiryTimer)
  if (opened) expiryTimer = setInterval(() => { void verifyDetail() }, 1000)
})
onMounted(() => {
  document.addEventListener('pointerdown', dismissFromOutside, true)
  document.addEventListener('focusin', dismissFromOutside)
  window.addEventListener('keydown', handleWindowKeydown, true)
  document.addEventListener('visibilitychange', verifyDetail)
})
onBeforeUnmount(() => {
  resetInboxInteractions(true)
  notifications.setPanelOpen(false)
  notifications.setAnnouncementTab(false)
  clearInterval(expiryTimer)
  document.removeEventListener('pointerdown', dismissFromOutside, true)
  document.removeEventListener('focusin', dismissFromOutside)
  window.removeEventListener('keydown', handleWindowKeydown, true)
  document.removeEventListener('visibilitychange', verifyDetail)
})
</script>

<template>
  <!-- ~ 全局消息入口 -->
  <!-- * 说明：站内信与公告共用标题栏铃铛，有未读站内信时在右上角显示数量徽标，仅剩待查阅公告时以圆点提示 -->
  <!-- * 交互：按下铃铛从右侧打开面板，再次按下收起 -->
  <!-- * 依赖：应用级通知未读数量与公告未读状态 -->
  <!-- * 边界：会话未验证或全局弹窗、教程占用时禁用；超过 99 显示为 99+，读屏从按钮 aria-label 获取准确数量 -->
  <button
    ref="trigger"
    type="button"
    class="window-control-button notification-trigger"
    :disabled="props.disabled"
    :title="triggerLabel"
    :aria-label="triggerLabel"
    :aria-expanded="show"
    aria-controls="notification-drawer"
    aria-haspopup="dialog"
    @click="togglePanel"
  >
    <Bell :size="16" :stroke-width="1.9" aria-hidden="true" />
    <span
      v-if="notifications.unreadCount.value > 0"
      class="notification-trigger-badge"
      aria-hidden="true"
    >{{ counterLabel }}</span>
    <span
      v-else-if="announcements.hasUnread.value"
      class="notification-trigger-dot"
      aria-hidden="true"
    />
  </button>

  <!-- ~ 右侧消息中心 -->
  <!-- * 说明：标题栏下方叠放消息列表，主页面保持可见 -->
  <!-- * 交互：切换类别、刷新当前列表或收起面板 -->
  <!-- * 依赖：MainLayout 提供工作区挂载层 -->
  <!-- * 边界：非模态侧栏；关闭不会写入查阅回执 -->
  <Teleport v-if="props.mountTarget" :to="props.mountTarget">
    <Transition name="notification-drawer">
      <section
        v-show="show"
        id="notification-drawer"
        ref="panel"
        class="notification-drawer"
        role="dialog"
        aria-labelledby="notification-drawer-title"
        :inert="!show"
        :aria-hidden="!show"
        tabindex="-1"
        @keydown.esc.capture="dismissFromKeyboard"
      >
        <!-- ~ 侧栏头部操作 -->
        <!-- * 说明：站内信分类下提供全部已读、批量选择与一键清理已读图标按钮，公告需逐条阅读确认故不展示 -->
        <!-- * 交互：点击批量选择切换多选模式；点击清理已读打开抽屉内嵌确认层；提交中以旋转图标防重入 -->
        <!-- * 依赖：应用级站内信未读计数、hasReadLoaded、hasDeletableRead 与 batchMode -->
        <!-- * 边界：仅操作当前账号的桌面可见站内信，无已读可删时保持禁用并给出悬浮原因 -->
        <header class="notification-drawer-header">
          <h2 id="notification-drawer-title">消息中心</h2>
          <div class="notification-drawer-actions">
            <button
              v-if="tab === 'inbox'"
              type="button"
              :title="markAllTitle"
              :aria-label="markAllAriaLabel"
              :disabled="markAllDisabled"
              @click="markAllInboxRead"
            >
              <Loader2 v-if="notifications.markingAllRead.value" :size="16" :stroke-width="1.8" class="notification-action-spin" aria-hidden="true" />
              <CheckCheck v-else :size="17" :stroke-width="1.8" aria-hidden="true" />
            </button>
            <button
              v-if="tab === 'inbox'"
              type="button"
              :class="{'is-active': batchMode}"
              :title="batchToggleTitle"
              :aria-label="batchToggleAriaLabel"
              :aria-pressed="batchMode"
              :disabled="batchToggleDisabled"
              @click="toggleBatchMode"
            >
              <ListChecks :size="16" :stroke-width="1.8" aria-hidden="true" />
            </button>
            <button
              v-if="tab === 'inbox'"
              type="button"
              :title="clearReadTitle"
              :aria-label="clearReadAriaLabel"
              :disabled="clearReadDisabled"
              @click="openClearReadConfirm"
            >
              <Loader2 v-if="notifications.removingRead.value" :size="16" :stroke-width="1.8" class="notification-action-spin" aria-hidden="true" />
              <Trash2 v-else :size="16" :stroke-width="1.8" aria-hidden="true" />
            </button>
            <button type="button" title="刷新" aria-label="刷新当前消息列表" :disabled="refreshing" @click="refreshCurrentTab">
              <RotateCw :size="16" :stroke-width="1.8" aria-hidden="true" />
            </button>
            <button type="button" title="关闭" aria-label="关闭消息中心" @click="closePanel()">
              <X :size="18" :stroke-width="1.8" aria-hidden="true" />
            </button>
          </div>
        </header>

        <!-- ~ 消息分类 -->
        <!-- * 说明：站内信显示未读数量，公告提示待查阅 -->
        <!-- * 交互：支持方向键或 Home、End 切换类别 -->
        <!-- * 依赖：当前类别及应用级未读状态 -->
        <!-- * 边界：计数徽标显示到 99+，读屏可获取准确数量 -->
        <div class="notification-tabs" role="tablist" aria-label="消息类别" @keydown="handleTabKeys">
          <button
            id="notification-tab-inbox"
            type="button"
            role="tab"
            class="notification-tab"
            aria-controls="notification-inbox"
            :aria-selected="tab === 'inbox'"
            :tabindex="tab === 'inbox' ? 0 : -1"
            @click="selectTab('inbox')"
          >
            站内信
            <span v-if="notifications.unreadCount.value" class="notification-tab-count" aria-hidden="true">{{ counterLabel }}</span>
            <span v-if="notifications.unreadCount.value" class="sr-only">，{{ notifications.unreadCount.value }} 条未读</span>
          </button>
          <button
            id="notification-tab-announcement"
            type="button"
            role="tab"
            class="notification-tab"
            aria-controls="notification-announcements"
            :aria-selected="tab === 'announcement'"
            :tabindex="tab === 'announcement' ? 0 : -1"
            @click="selectTab('announcement')"
          >
            公告
            <span v-if="announcements.hasUnread.value" class="notification-tab-dot" aria-hidden="true" />
            <span v-if="announcements.hasUnread.value" class="sr-only">，有待查阅公告</span>
          </button>
        </div>

        <NotificationInbox
          v-show="tab === 'inbox'"
          ref="inboxRef"
          id="notification-inbox"
          role="tabpanel"
          aria-labelledby="notification-tab-inbox"
          :batch-mode="batchMode"
          :batch-busy="confirmSubmitting"
          @navigate="closePanel(false)"
          @enter-batch="enterBatchMode"
          @exit-batch="exitBatchMode"
          @request-batch-delete="openBatchDeleteConfirm"
          @request-clear-read="openClearReadConfirm"
        />

        <!-- ~ 历史公告列表 -->
        <!-- * 说明：按条展示发布日期、公告类型和查阅状态 -->
        <!-- * 交互：点击条目查看详情；滚动至底部自动续载 -->
        <!-- * 依赖：已登录会话与 Go 提供的当前页版本 -->
        <!-- * 边界：打开或翻阅列表不会写回执 -->
        <NotificationFeed
          v-show="tab === 'announcement'"
          id="notification-announcements"
          role="tabpanel"
          aria-labelledby="notification-tab-announcement"
          :loading="announcements.historyLoading.value"
          :error="announcements.historyError.value"
          :empty="!announcements.history.value.length"
          empty-label="暂无历史公告"
          :has-more="announcements.historyHasMore.value"
          :more-error="announcements.historyMoreError.value"
          @more="announcements.loadHistory(true)"
          @retry="refreshCurrentTab"
        >
          <li v-for="entry in announcements.history.value" :key="`${entry.id}:${entry.revision}`">
            <button type="button" class="notification-row" :class="{'is-unread': !entry.read}" :disabled="announcements.historyLoading.value" @click="openDetail(entry)">
              <span class="notification-row-icon" aria-hidden="true">
                <component :is="entry.kind === 'promotion' ? Gift : Megaphone" :size="18" :stroke-width="1.7" />
                <span v-if="!entry.read" class="notification-row-dot" />
              </span>
              <span class="notification-row-content">
                <span class="notification-row-heading">
                  <span class="notification-row-title" :title="entry.title">{{ entry.title }}</span>
                  <time class="notification-row-time" :datetime="entry.publishedAt" :title="formatTime(entry.publishedAt)">{{ formatDate(entry.publishedAt) }}</time>
                </span>
                <span class="notification-row-meta">{{ kindLabel(entry.kind) }} · {{ entry.read ? '已查阅' : '未查阅' }}</span>
              </span>
            </button>
          </li>
        </NotificationFeed>

        <!-- ~ 抽屉内嵌二次确认层 -->
        <!-- * 说明：批量删除或一键清理全部已读时在抽屉内部居中展示轻确认卡片，保持上下文连贯 -->
        <!-- * 交互：支持点击遮罩、取消按钮或按 Esc 关闭；确认提交期间显示加载态并禁止重复提交 -->
        <!-- * 依赖：confirmDialog、confirmSubmitting 与 useNotifications 批量/全清删除方法 -->
        <!-- * 边界：节点位于 #notification-drawer 内部，点击或聚焦绝不触发 dismissFromOutside 误关抽屉 -->
        <Transition name="notification-confirm">
          <div
            v-if="confirmDialog"
            class="notification-confirm-backdrop"
            role="presentation"
            @click.self="closeConfirmDialog()"
          >
            <div
              ref="confirmCard"
              class="notification-confirm-card"
              role="alertdialog"
              aria-modal="true"
              aria-labelledby="notification-confirm-title"
              aria-describedby="notification-confirm-desc"
              tabindex="-1"
            >
              <div class="notification-confirm-head">
                <span class="notification-confirm-icon" aria-hidden="true">
                  <AlertTriangle :size="16" :stroke-width="1.9" />
                </span>
                <h3 id="notification-confirm-title" class="notification-confirm-title">
                  {{ confirmDialog.title }}
                </h3>
              </div>
              <p id="notification-confirm-desc" class="notification-confirm-desc">
                {{ confirmDialog.description }}
              </p>
              <div class="notification-confirm-actions">
                <n-button
                  size="small"
                  secondary
                  :disabled="confirmSubmitting"
                  @click="closeConfirmDialog()"
                >
                  取消
                </n-button>
                <n-button
                  size="small"
                  type="error"
                  :loading="confirmSubmitting"
                  :disabled="confirmSubmitting"
                  @click="submitConfirmDialog"
                >
                  {{ confirmDialog.confirmLabel }}
                </n-button>
              </div>
            </div>
          </div>
        </Transition>
      </section>
    </Transition>
  </Teleport>

  <!-- ~ 历史公告详情 -->
  <!-- * 说明：渲染已清洗正文及完整时间信息，明确区分未读、已读和已过期 -->
  <!-- * 交互：正文可见且未过期时允许手动确认，失败保留正文和重试操作 -->
  <!-- * 依赖：Go当前页版本绑定、受控链接处理及可见性检查 -->
  <!-- * 边界：过期正文仍可查看，不能首次标为已读；关闭无副作用 -->
  <n-modal
    :show="announcements.historyDetailOpen.value && !props.disabled"
    preset="card"
    style="width:min(720px, calc(100vw - 32px));"
    :title="announcements.historyDetail.value?.title || '公告详情'"
    @after-enter="verifyDetail"
    @after-leave="restoreTriggerFocus"
    @update:show="(value) => !value && announcements.closeHistoryDetail()"
  >
    <div v-if="announcements.historyDetailLoading.value" class="announcement-history-state">
      <OrbitalLoader size="sm" inline label="正在加载公告详情…" />
    </div>
    <div v-if="announcements.historyDetail.value" class="announcement-history-detail-meta">
      <span>{{ kindLabel(announcements.historyDetail.value.kind) }} · 发布于 {{ formatTime(announcements.historyDetail.value.publishedAt) }}</span>
      <span v-if="announcements.historyDetail.value.startsAt">生效于 {{ formatTime(announcements.historyDetail.value.startsAt) }}</span>
      <span v-if="announcements.historyDetail.value.endsAt">到期于 {{ formatTime(announcements.historyDetail.value.endsAt) }}</span>
      <span v-if="announcements.historyDetail.value.read">已查阅于 {{ formatTime(announcements.historyDetail.value.readAt) }}</span>
      <span v-else>未查阅</span>
    </div>
    <div v-if="announcements.historyDetail.value" ref="detailBody" class="announcement-body" v-html="announcements.historyDetailHtml.value" @click="announcements.openLink" @auxclick.prevent="announcements.openLink" @keydown.enter="announcements.openLink" />
    <p v-if="announcements.historyDetail.value && detailExpired" class="announcement-history-expired">此公告已过期，可查看历史内容。</p>
    <p v-if="announcements.historyDetailError.value" class="announcement-error" role="alert">{{ announcements.historyDetailError.value }}</p>
    <template #footer>
      <n-space justify="end">
        <n-button secondary @click="announcements.closeHistoryDetail">关闭</n-button>
        <n-button v-if="announcements.historyDetailError.value && !announcements.historyDetail.value" secondary @click="reopenAnnouncementList">重新加载列表</n-button>
        <n-button v-if="announcements.historyDetail.value && !announcements.historyDetail.value.read && !detailExpired" type="primary" :loading="announcements.historyDetailPending.value" :disabled="!announcements.historyDetailReady.value" @click="acknowledgeDetail">已查阅</n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
@use '../../styles/announcement-body';

.notification-trigger {
  --wails-draggable: no-drag;
  position: relative;
  display: grid;
  width: 30px;
  height: 30px;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
}

.notification-trigger:hover:not(:disabled),
.notification-trigger[aria-expanded='true'] {
  border-color: var(--ds-border-default);
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

.notification-trigger:disabled {
  color: var(--ds-text-disabled);
  cursor: default;
}

.notification-trigger:disabled .notification-trigger-badge,
.notification-trigger:disabled .notification-trigger-dot {
  opacity: 0.48;
}

.notification-trigger-badge {
  position: absolute;
  top: -2px;
  left: 13px;
  display: inline-flex;
  min-width: 14px;
  height: 14px;
  align-items: center;
  justify-content: center;
  padding: 0.5px 3px 0;
  border-radius: 999px;
  background: var(--ds-error);
  box-shadow: 0 0 0 1.5px var(--ds-bg-shell);
  color: var(--ds-brand-contrast-text);
  font-family: var(--ds-font-display);
  font-size: 9.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0;
  line-height: 1;
  white-space: nowrap;
  pointer-events: none;
}

.notification-trigger-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 7px;
  height: 7px;
  border: 1px solid var(--ds-bg-shell);
  border-radius: 50%;
  background: var(--ds-error);
  pointer-events: none;
}

@media (max-width: 640px) {
  .notification-trigger-badge {
    right: -1px;
    left: auto;
  }
}

.notification-drawer {
  position: absolute;
  inset: 8px 0 10px auto;
  display: flex;
  width: clamp(370px, 34vw, 416px);
  max-width: calc(100% - 12px);
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-right: 0;
  border-radius: 8px 0 0 8px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: -8px 3px 24px rgb(0 0 0 / 16%);
  color: var(--ds-text-primary);
  pointer-events: auto;
}

.notification-drawer:focus {
  outline: none;
}

.notification-drawer[inert] {
  pointer-events: none;
}

.notification-drawer-enter-active,
.notification-drawer-leave-active {
  transition:
    transform 240ms cubic-bezier(0.32, 0.72, 0, 1),
    opacity 180ms ease;
}

.notification-drawer-enter-from,
.notification-drawer-leave-to {
  transform: translateX(100%);
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .notification-drawer-enter-active,
  .notification-drawer-leave-active {
    transition: opacity 120ms ease;
  }

  .notification-drawer-enter-from,
  .notification-drawer-leave-to {
    transform: none;
  }
}

.notification-drawer-header {
  display: flex;
  min-height: 56px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 14px 0 20px;
}

.notification-drawer-header h2 {
  margin: 0;
  font-size: 18px;
  font-weight: 700;
  line-height: 1.35;
}

.notification-drawer-actions {
  display: flex;
  gap: 4px;
}

.notification-drawer-actions button {
  display: grid;
  width: 30px;
  height: 30px;
  place-items: center;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;
}

.notification-drawer-actions button:hover:not(:disabled) {
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

.notification-drawer-actions button:active:not(:disabled) {
  background: var(--ds-active-bg);
}

.notification-drawer-actions button.is-active {
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

.notification-drawer-actions button.is-active:hover:not(:disabled) {
  background: var(--ds-active-bg);
  color: var(--ds-brand);
}

.notification-drawer-actions button:disabled {
  color: var(--ds-text-disabled);
  cursor: default;
}

.notification-action-spin {
  animation: notification-action-spin 0.9s linear infinite;
}

@keyframes notification-action-spin {
  to {
    transform: rotate(360deg);
  }
}

.ds-page-animations-off .notification-action-spin {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .notification-action-spin {
    animation: none;
  }
}

// =============== 抽屉内嵌二次确认层 ===============
// 说明：覆盖消息中心抽屉主体，以柔和遮罩与轻边框卡片承载不可逆删除确认。
.notification-confirm-backdrop {
  position: absolute;
  inset: 0;
  z-index: 20;
  display: grid;
  place-items: center;
  padding: 20px;
  background: color-mix(in srgb, var(--ds-bg-app) 68%, transparent);
  backdrop-filter: blur(3px);
}

.notification-confirm-card {
  width: 100%;
  max-width: 336px;
  padding: 16px 18px 14px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 12px 32px rgb(0 0 0 / 24%);
  color: var(--ds-text-primary);
}

.notification-confirm-card:focus {
  outline: none;
}

.notification-confirm-head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.notification-confirm-icon {
  display: inline-grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border: 1px solid var(--ds-error-border);
  border-radius: 6px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

.notification-confirm-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 14px;
  font-weight: 700;
  line-height: 1.4;
}

.notification-confirm-desc {
  margin: 10px 0 16px;
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.65;
  overflow-wrap: anywhere;
  text-wrap: pretty;
}

.notification-confirm-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.notification-confirm-enter-active,
.notification-confirm-leave-active {
  transition: opacity 150ms ease;

  .notification-confirm-card {
    transition:
      transform 170ms cubic-bezier(0.23, 1, 0.32, 1),
      opacity 150ms ease;
  }
}

.notification-confirm-enter-from,
.notification-confirm-leave-to {
  opacity: 0;

  .notification-confirm-card {
    transform: translateY(6px) scale(0.98);
    opacity: 0;
  }
}

.ds-page-animations-off .notification-confirm-enter-active,
.ds-page-animations-off .notification-confirm-leave-active,
.ds-page-animations-off .notification-confirm-enter-active .notification-confirm-card,
.ds-page-animations-off .notification-confirm-leave-active .notification-confirm-card,
.ds-page-animations-off .notification-drawer-enter-active,
.ds-page-animations-off .notification-drawer-leave-active {
  transition-duration: 0.01ms !important;
}

@media (prefers-reduced-motion: reduce) {
  .notification-confirm-enter-active,
  .notification-confirm-leave-active,
  .notification-confirm-enter-active .notification-confirm-card,
  .notification-confirm-leave-active .notification-confirm-card {
    transition-duration: 0.01ms;
  }

  .notification-confirm-enter-from .notification-confirm-card,
  .notification-confirm-leave-to .notification-confirm-card {
    transform: none;
  }
}

.notification-tabs {
  display: flex;
  min-height: 42px;
  flex: 0 0 auto;
  gap: 23px;
  padding: 0 20px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.notification-tab {
  position: relative;
  display: flex;
  min-width: 42px;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 0 2px;
  border: 0;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 14px;
  cursor: pointer;
}

.notification-tab:hover,
.notification-tab[aria-selected='true'] {
  color: var(--ds-text-primary);
}

.notification-tab[aria-selected='true'] {
  font-weight: 700;
}

.notification-tab[aria-selected='true']::after {
  position: absolute;
  right: 2px;
  bottom: -1px;
  left: 2px;
  height: 2px;
  border-radius: 1px 1px 0 0;
  background: var(--ds-brand);
  content: '';
}

.notification-tab-count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 17px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  text-align: center;
}

.notification-tab-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-brand);
}

.notification-trigger:focus-visible,
.notification-drawer-actions button:focus-visible,
.notification-tab:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: -2px;
}

.announcement-history-detail-meta {
  display: grid;
  gap: 3px;
  margin-bottom: 12px;
  color: var(--ds-text-secondary);
  font-size: 12px;
  overflow-wrap: anywhere;
}

.announcement-history-state {
  display: grid;
  min-height: 130px;
  place-items: center;
  padding: 18px;
  color: var(--ds-text-secondary);
  font-size: 13px;
}

.announcement-history-expired {
  margin-top: 12px;
  color: var(--ds-text-secondary);
  font-size: 12px;
}
</style>
