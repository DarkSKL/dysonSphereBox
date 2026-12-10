<script setup lang="ts">
import {Activity, AlertCircle, KeyRound, LockKeyhole, Plus, RefreshCw, Search, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {LobbyQuery, MultiplayerState, RoomSummary} from '../../types/multiplayer'
import {portText} from '../../utils/multiplayer'
import MultiplayerAvatar from './avatar.vue'

// =============== 联机大厅命令轨与房间流 ===============
// 说明：沿用社区论坛的单行命令轨、编年史风格平铺列表行与右下角主操作按钮，
//       输入草稿回车提交搜索，排序、分页、每页条数与连接动作交由父页面协调。
export interface LobbyNotice {
  readonly tone: 'warning' | 'info'
  readonly text: string
}

const props = defineProps<{
  state: MultiplayerState | null
  query: LobbyQuery
  online: boolean
  admissionEnabled: boolean
  loading: boolean
  connecting: boolean
  ready: boolean
  error: string
  selected: string
  busy: boolean
  hasNetworkAlert: boolean
  notice: LobbyNotice | null
  connectionTitle: string
  connectionHint: string
}>()

const emit = defineEmits<{
  (event: 'search', value: string): void
  (event: 'sort', value: LobbyQuery['sort']): void
  (event: 'page' | 'pageSize', value: number): void
  (event: 'join', roomId: string): void
  (event: 'refresh' | 'create' | 'invite' | 'connect' | 'diagnostics'): void
}>()

const searchDraft = ref(props.query.keyword)
watch(() => props.query.keyword, (value) => {
  searchDraft.value = value
})

const sortTabs: ReadonlyArray<{readonly label: string; readonly value: LobbyQuery['sort']}> = [
  {label: '最新创建', value: 'createdAt'},
  {label: '人数最多', value: 'memberCount'},
]
const pageSizeOptions = [10, 20, 50].map((value) => ({label: `${value} 条/页`, value}))

const skeletonRows = [
  {statusTone: 'is-open', timeWidth: '46px', nameWidth: '48%', hostWidth: '72px', portWidth: '64px'},
  {statusTone: 'is-locked', timeWidth: '46px', nameWidth: '62%', hostWidth: '88px', portWidth: '78px'},
  {statusTone: 'is-open', timeWidth: '76px', nameWidth: '40%', hostWidth: '64px', portWidth: '64px'},
  {statusTone: 'is-open', timeWidth: '76px', nameWidth: '56%', hostWidth: '80px', portWidth: '72px'},
  {statusTone: 'is-locked', timeWidth: '76px', nameWidth: '44%', hostWidth: '70px', portWidth: '64px'},
] as const

const list = computed<RoomSummary[]>(() => {
  if (!props.online || !props.ready) return []
  // 增量事件会把新房间放在前面，按真实创建时间重新整理，保持默认排序稳定。
  return [...props.state?.lobby.list ?? []]
    .sort((a, b) => props.query.sort === 'createdAt'
      ? b.createdAtMs - a.createdAtMs
      : b.memberCount - a.memberCount || b.createdAtMs - a.createdAtMs)
    .slice(0, props.query.pageSize)
})

const total = computed(() => props.state?.lobby.total ?? 0)
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / props.query.pageSize)))

const emptyTitle = computed(() => {
  if (!props.online) return props.connectionTitle
  if (props.error) return '暂时无法读取大厅房间'
  if (props.query.keyword) return `没有找到与「${props.query.keyword}」匹配的房间`
  return '当前没有公开房间'
})
const emptyHint = computed(() => {
  if (!props.online) return props.connectionHint
  if (props.error) return props.error
  if (props.query.keyword) return '换个关键词试试，或清空搜索查看全部公开房间。'
  return '你可以创建一个新房间，或使用好友分享的邀请码加入私密房间。'
})

// 说明：控制链路状态直接融入命令轨左侧，仅离线且已登录时提供行内重连动作，避免常驻禁用方框按钮。
const connectionState = computed(() => props.state?.connection.state ?? 'offline')
const isConnecting = computed(() => props.connecting || connectionState.value === 'connecting' || connectionState.value === 'reconnecting')
const canConnect = computed(() => connectionState.value === 'offline' && Boolean(props.state?.account.loggedIn) && !props.connecting)
const connectionBadgeText = computed(() => {
  if (connectionState.value === 'online') return '大厅在线'
  if (connectionState.value === 'reconnecting') return '重连中'
  if (isConnecting.value) return '连接中'
  return '未连接'
})

// 说明：更新时间只在读取完成或列表内容真正变化时刷新，其他投影推送（链路、诊断）不影响。
const updatedAt = ref(0)
const listSignature = computed(() => props.ready ? `${total.value}|${list.value.map((item) => `${item.roomId}:${item.memberCount}`).join(',')}` : '')
watch(() => props.ready, (ready) => {
  if (ready) updatedAt.value = Date.now()
})
watch(listSignature, (signature) => {
  if (signature) updatedAt.value = Date.now()
})
const updatedText = computed(() => updatedAt.value ? new Date(updatedAt.value).toLocaleTimeString('zh-CN', {hour12: false}) : '')

function submitSearch(): void {
  if (!props.online) return
  emit('search', searchDraft.value.trim())
}
function clearSearch(): void {
  searchDraft.value = ''
  if (props.query.keyword) emit('search', '')
}
function handleSearchKeydown(event: KeyboardEvent): void {
  if (event.isComposing) return
  if (event.key === 'Enter') {
    event.preventDefault()
    submitSearch()
  } else if (event.key === 'Escape' && (searchDraft.value || props.query.keyword)) {
    event.preventDefault()
    clearSearch()
  }
}

function full(item: RoomSummary): boolean {
  return item.memberCount >= item.maxMembers
}
function roomStatusInfo(item: RoomSummary): {label: string; toneClass: string} {
  if (full(item)) return {label: '已满', toneClass: 'is-full'}
  if (item.hasPassword) return {label: '密码房', toneClass: 'is-locked'}
  return {label: '公开', toneClass: 'is-open'}
}
function handleRowActivate(item: RoomSummary): void {
  if (!props.admissionEnabled || props.busy || full(item)) return
  emit('join', item.roomId)
}

// 说明：当天创建只显示时分，跨天补充日期；不做相对时间，避免需要定时刷新。
function createdText(ms: number): string {
  if (!ms) return '—'
  const date = new Date(ms)
  const sameDay = date.toDateString() === new Date().toDateString()
  return sameDay
    ? date.toLocaleTimeString('zh-CN', {hour12: false, hour: '2-digit', minute: '2-digit'})
    : date.toLocaleString('zh-CN', {hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'})
}
</script>

<template>
  <!-- ~ 公开大厅舞台 -->
  <!-- * 说明：顶部 44px 社区命令轨 + 中间内滚动房间流 + 底部克制分页条与右下角主创建按钮 -->
  <!-- * 交互：整行或右侧按钮均可打开房间确认弹窗；排序切换与关键词搜索均通过命令轨完成 -->
  <!-- * 依赖：Go 大厅投影、排序/分页查询与连接准入状态 -->
  <!-- * 边界：离线或暂停准入时禁用相关动作并保留清晰原因说明；底部分页右侧预留安全区避让创建按钮 -->
  <section class="lobby-browser" aria-label="联机大厅" :aria-busy="loading">
    <!-- ~ 单行大厅命令轨 -->
    <header class="mp-command-rail">
      <div class="rail-filters">
        <nav class="sort-tabs" role="tablist" aria-label="房间排序">
          <button
            v-for="tab in sortTabs"
            :key="tab.value"
            type="button"
            role="tab"
            class="sort-tab"
            :class="{'is-active': query.sort === tab.value}"
            :aria-selected="query.sort === tab.value"
            :disabled="!online || loading"
            @click="emit('sort', tab.value)"
          >
            <span>{{ tab.label }}</span>
          </button>
        </nav>

        <span class="rail-divider" aria-hidden="true" />

        <div class="lobby-status-inline" aria-live="polite">
          <span class="conn-indicator" :class="`state-${connectionState}`">
            <i aria-hidden="true" />
            <span>{{ connectionBadgeText }}</span>
          </span>
          <span v-if="online && ready && total > 0" class="room-total-count">
            <strong class="type-display">{{ total }}</strong>
            <span>个房间</span>
          </span>
          <button
            v-if="canConnect"
            type="button"
            class="inline-reconnect-btn"
            @click="emit('connect')"
          >
            {{ state?.connection.lastErrorCode ? '重新连接' : '连接大厅' }}
          </button>
        </div>
      </div>

      <div class="rail-actions">
        <!-- ~ 大厅搜索框（复用论坛命令轨 30px 无双框搜索规格） -->
        <div class="mp-search-pill" :class="{'is-disabled': !online}">
          <Search :size="13" :stroke-width="1.9" class="mp-search-icon" aria-hidden="true" />
          <input
            v-model="searchDraft"
            type="text"
            maxlength="64"
            placeholder="搜索房间名，回车确认…"
            aria-label="搜索房间名"
            :disabled="!online"
            @keydown="handleSearchKeydown"
          />
          <button
            v-if="searchDraft || query.keyword"
            type="button"
            class="mp-search-clear"
            aria-label="清空搜索"
            :disabled="!online"
            @click="clearSearch"
          >
            <X :size="13" />
          </button>
        </div>

        <button
          type="button"
          class="rail-text-btn"
          :disabled="!admissionEnabled || busy"
          aria-haspopup="dialog"
          @click="emit('invite')"
        >
          <KeyRound :size="13" :stroke-width="1.9" aria-hidden="true" />
          <span>邀请码</span>
        </button>

        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="rail-icon-btn"
              :class="{'is-loading': loading}"
              :disabled="!online || loading"
              aria-label="刷新大厅"
              @click="emit('refresh')"
            >
              <RefreshCw :size="14" :stroke-width="1.85" aria-hidden="true" />
            </button>
          </template>
          刷新大厅
        </n-tooltip>

        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="rail-icon-btn"
              :class="{'has-alert': hasNetworkAlert}"
              aria-label="连接诊断"
              aria-haspopup="dialog"
              @click="emit('diagnostics')"
            >
              <Activity :size="14" :stroke-width="1.85" aria-hidden="true" />
            </button>
          </template>
          {{ hasNetworkAlert ? '连接诊断（有网络提醒）' : '连接诊断' }}
        </n-tooltip>
      </div>
    </header>

    <!-- ~ 页面级异常或服务策略提示（仅在异常时渲染，平时零占位） -->
    <div v-if="notice" class="lobby-notice" :class="`is-${notice.tone}`" role="status">
      <AlertCircle :size="14" aria-hidden="true" />
      <span>{{ notice.text }}</span>
    </div>

    <!-- ~ 房间编年史列表舞台 -->
    <div class="room-stage">
      <!-- 骨架加载态 -->
      <ul v-if="loading" class="room-list is-loading" role="status" aria-label="正在读取房间列表">
        <li v-for="(row, index) in skeletonRows" :key="index" class="room-row is-skeleton" aria-hidden="true">
          <div class="room-lead">
            <span class="room-status-tag">
              <i class="room-bar-mark" :class="row.statusTone" />
              <span class="ds-skel" style="width: 34px; height: 12px;" />
            </span>
            <span class="ds-skel ds-skel-soft" :style="{width: row.timeWidth, height: '11px'}" />
          </div>
          <div class="room-main">
            <span class="skel-title ds-skel ds-skel-strong" :style="{width: row.nameWidth}" />
            <div class="room-sub">
              <span class="room-host">
                <span class="host-avatar ds-skel ds-skel-round" />
                <span class="ds-skel" :style="{width: row.hostWidth, height: '12px'}" />
              </span>
              <span class="ds-skel ds-skel-soft" :style="{width: row.portWidth, height: '16px'}" />
            </div>
          </div>
          <div class="room-occupancy">
            <span class="ds-skel ds-skel-strong" style="width: 44px; height: 20px;" />
            <span class="ds-skel ds-skel-soft" style="width: 24px; height: 10px;" />
          </div>
          <div class="room-action">
            <span class="skel-join-btn ds-skel ds-skel-round" />
          </div>
        </li>
      </ul>

      <!-- 房间列表 -->
      <ul v-else-if="list.length && !error" class="room-list" aria-label="公开房间列表">
        <li
          v-for="item in list"
          :key="item.roomId"
          class="room-row"
          :class="{
            'ds-bracket-hover': admissionEnabled && !busy && !full(item),
            'is-selected': selected === item.roomId,
            'is-full': full(item),
            'is-disabled': !admissionEnabled || busy || full(item),
          }"
          :tabindex="admissionEnabled && !busy && !full(item) ? 0 : -1"
          :aria-label="`${item.name}，房主 ${item.hostNickname}，${item.memberCount} / ${item.maxMembers} 人`"
          @click="handleRowActivate(item)"
          @keydown.enter.prevent="handleRowActivate(item)"
          @keydown.space.prevent="handleRowActivate(item)"
        >
          <div class="room-lead">
            <span class="room-status-tag">
              <i class="room-bar-mark" :class="roomStatusInfo(item).toneClass" aria-hidden="true" />
              <span class="room-status-name">{{ roomStatusInfo(item).label }}</span>
            </span>
            <time class="room-time type-mono">{{ createdText(item.createdAtMs) }}</time>
          </div>

          <div class="room-main">
            <div class="room-title-line">
              <h2 class="room-title" :title="item.name">{{ item.name }}</h2>
              <LockKeyhole
                v-if="item.hasPassword"
                :size="13"
                class="room-lock-icon"
                aria-label="需要密码"
              />
            </div>
            <div class="room-sub">
              <span class="room-inline-status">
                <i class="room-bar-mark" :class="roomStatusInfo(item).toneClass" aria-hidden="true" />
                <span>{{ roomStatusInfo(item).label }}</span>
              </span>
              <span class="room-host" :title="`房主：${item.hostNickname}`">
                <span class="host-avatar">
                  <MultiplayerAvatar :source="item.hostHeaderImg" :identity="item.roomId" />
                </span>
                <span class="host-nickname">{{ item.hostNickname }}</span>
              </span>
              <span v-if="item.ports?.length" class="room-ports">
                <code v-for="(decl, idx) in item.ports" :key="idx" class="port-tag">{{ portText(decl) }}</code>
              </span>
              <span v-else class="room-port-empty">未声明端口</span>
              <time class="room-inline-time type-mono">{{ createdText(item.createdAtMs) }}</time>
            </div>
          </div>

          <div class="room-occupancy" :aria-label="`${item.memberCount} / ${item.maxMembers} 人`">
            <span class="occupancy-num type-display">
              <strong>{{ item.memberCount }}</strong>
              <span class="occupancy-cap">/{{ item.maxMembers }}</span>
            </span>
            <span class="occupancy-unit">{{ full(item) ? '已满' : '成员' }}</span>
          </div>

          <div class="room-action">
            <n-button
              size="small"
              :type="selected === item.roomId ? 'primary' : 'default'"
              :secondary="selected !== item.roomId"
              :disabled="!admissionEnabled || busy || full(item)"
              :aria-label="`加入房间 ${item.name}`"
              @click.stop="emit('join', item.roomId)"
            >
              {{ full(item) ? '已满' : '加入' }}
            </n-button>
          </div>
        </li>
      </ul>

      <!-- 空态 / 离线态 / 报错态 -->
      <div v-else class="lobby-state-box" :class="{'is-error': Boolean(online && error)}" role="status">
        <h3>{{ emptyTitle }}</h3>
        <p>{{ emptyHint }}</p>
        <div class="state-actions">
          <template v-if="online && !error && !query.keyword">
            <n-button
              size="small"
              type="primary"
              secondary
              :disabled="!admissionEnabled || busy"
              @click="emit('create')"
            >
              <template #icon><Plus :size="15" /></template>
              创建房间
            </n-button>
            <n-button
              size="small"
              secondary
              :disabled="!admissionEnabled || busy"
              @click="emit('invite')"
            >
              <template #icon><KeyRound :size="14" /></template>
              邀请码加入
            </n-button>
          </template>
          <n-button v-else-if="online && error" size="small" secondary @click="emit('refresh')">
            重新读取大厅
          </n-button>
          <n-button v-else-if="online && query.keyword" size="small" secondary @click="clearSearch">
            清空搜索
          </n-button>
          <n-button
            v-else-if="state?.connection.state === 'offline' && state.account.loggedIn"
            size="small"
            type="primary"
            secondary
            :loading="connecting"
            @click="emit('connect')"
          >
            {{ state.connection.lastErrorCode ? '重新连接' : '连接大厅' }}
          </n-button>
        </div>
      </div>

      <!-- ~ 底栏说明与分页（右侧预留创建按钮安全区） -->
      <footer class="lobby-footer-bar">
        <div class="footer-meta">
          <span>仅显示公开且未满员房间</span>
          <span v-if="updatedText" class="footer-updated type-mono">更新于 {{ updatedText }}</span>
        </div>
        <div v-if="online && ready && total > 0" class="footer-pager">
          <n-pagination
            :page="query.page"
            :page-count="pageCount"
            :page-slot="5"
            :disabled="loading"
            @update:page="emit('page', $event)"
          />
          <n-select
            :value="query.pageSize"
            size="small"
            :options="pageSizeOptions"
            :disabled="loading"
            aria-label="每页条数"
            class="size-select"
            @update:value="emit('pageSize', $event)"
          />
        </div>
      </footer>
    </div>

    <!-- ~ 大厅右下角悬浮主操作（与论坛广场「发布帖子」统一交互锚点与材质；仅在线浏览态显示） -->
    <button
      v-if="online"
      type="button"
      class="mp-create-fab"
      :disabled="!admissionEnabled || busy"
      aria-label="创建房间"
      @click="emit('create')"
    >
      <Plus :size="16" aria-hidden="true" />
      <span>创建房间</span>
    </button>
  </section>
</template>

<style scoped lang="scss">
.lobby-browser {
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  min-height: 0;
}

// =============== 单行大厅命令轨（对齐 forum-command-rail 44px 规格） ===============
.mp-command-rail {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 44px;
  border-bottom: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.rail-filters {
  display: flex;
  align-items: stretch;
  gap: 14px;
  min-width: 0;
  align-self: stretch;
}

.sort-tabs {
  display: flex;
  align-items: stretch;
  gap: 20px;
  min-width: 0;
}

.sort-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 13.5px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: color 140ms ease;

  @media (hover: hover) and (pointer: fine) {
    &:hover:not(:disabled) {
      color: var(--ds-text-primary);
    }
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: -4px;
    border-radius: 3px;
  }

  &:disabled {
    opacity: 0.48;
    cursor: default;
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;

    &::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: -1px;
      height: 2px;
      border-radius: 1px;
      background: var(--ds-brand);
    }
  }
}

.rail-divider {
  align-self: center;
  width: 1px;
  height: 14px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.lobby-status-inline {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  font-size: 12px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.conn-indicator {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 500;

  i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ds-text-muted);
    flex-shrink: 0;
  }

  &.state-online {
    color: var(--ds-success);
    i { background: var(--ds-success); }
  }

  &.state-connecting,
  &.state-reconnecting {
    color: var(--ds-warning);
    i {
      background: var(--ds-warning);
      animation: mp-dot-pulse 1.4s ease-in-out infinite;
    }
  }
}

.room-total-count {
  display: inline-flex;
  align-items: baseline;
  gap: 3px;
  color: var(--ds-text-muted);

  strong {
    color: var(--ds-text-secondary);
    font-size: 13px;
    font-weight: 600;
  }
}

.inline-reconnect-btn {
  padding: 2px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }
}

.rail-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  min-width: 0;
}

.mp-search-pill {
  position: relative;
  display: inline-flex;
  align-items: center;
  width: clamp(180px, 20vw, 244px);
  height: 30px;
  padding: 0 6px 0 9px;
  border-radius: 5px;
  border: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-text-primary) 3.5%, transparent);
  transition: border-color 140ms ease, background-color 140ms ease;

  @media (hover: hover) and (pointer: fine) {
    &:hover:not(.is-disabled) {
      border-color: var(--ds-border-default);
      background: color-mix(in srgb, var(--ds-text-primary) 5%, transparent);
    }
  }

  &:focus-within {
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel-elevated);
  }

  &.is-disabled {
    opacity: 0.52;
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
    line-height: 1.4;
    padding: 0 5px;

    &::placeholder {
      color: var(--ds-text-muted);
    }
  }
}

.mp-search-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.mp-search-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.rail-text-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 5px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition: color 140ms ease, border-color 140ms ease, background-color 140ms ease, transform 120ms cubic-bezier(0.23, 1, 0.32, 1);

  @media (hover: hover) and (pointer: fine) {
    &:hover:not(:disabled) {
      color: var(--ds-text-primary);
      border-color: var(--ds-border-default);
      background: var(--ds-hover-bg);
    }
  }

  &:active:not(:disabled) {
    transform: scale(0.97);
  }

  &:disabled {
    opacity: 0.45;
    cursor: default;
  }
}

.rail-icon-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: color 140ms ease, background-color 140ms ease, transform 120ms cubic-bezier(0.23, 1, 0.32, 1);

  @media (hover: hover) and (pointer: fine) {
    &:hover:not(:disabled) {
      color: var(--ds-text-primary);
      background: var(--ds-hover-bg);
    }
  }

  &:active:not(:disabled) {
    transform: scale(0.94);
  }

  &:disabled {
    opacity: 0.42;
    cursor: default;
  }

  &.is-loading svg {
    animation: mp-spin 0.85s linear infinite;
  }

  &.has-alert::after {
    content: '';
    position: absolute;
    top: 6px;
    right: 6px;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ds-warning);
  }
}

// =============== 单行提示条 ===============
.lobby-notice {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
  padding: 8px 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.5;
  flex-shrink: 0;

  svg {
    flex-shrink: 0;
  }

  &.is-warning {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

// =============== 房间流舞台（对齐 forum chronicle-stage） ===============
.room-stage {
  container: mp-lobby / inline-size;
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.room-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  list-style: none;
  margin: 0;
  padding: 0 0 24px;
  scrollbar-width: none;
  -ms-overflow-style: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.room-row {
  display: grid;
  grid-template-columns: 112px minmax(0, 1fr) 78px 68px;
  align-items: center;
  gap: 20px;
  padding: 16px 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  cursor: pointer;
  outline: none;
  transition: background-color 150ms ease;

  &:hover:not(.is-skeleton):not(.is-disabled),
  &:focus-visible:not(.is-skeleton):not(.is-disabled) {
    background: var(--ds-hover-bg);

    .room-title {
      color: var(--ds-brand);
    }
  }

  &.is-selected {
    background: var(--ds-active-bg);
  }

  &.is-disabled,
  &.is-skeleton {
    cursor: default;
  }

  &.is-full {
    .room-title,
    .occupancy-num {
      color: var(--ds-text-muted);
    }
  }
}

.room-lead {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-right: 16px;
  border-right: 1px solid var(--ds-border-subtle);
  min-width: 0;
}

.room-status-tag {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  min-width: 0;
}

.room-status-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.room-bar-mark {
  display: inline-block;
  width: 2px;
  height: 12px;
  border-radius: 1px;
  flex-shrink: 0;

  &.is-open { background: var(--ds-res-on); }
  &.is-locked { background: var(--ds-folder-accent); }
  &.is-full { background: var(--ds-text-muted); }
}

.room-time {
  font-size: 11.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.room-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.room-title-line {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.room-title {
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15.5px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ds-text-primary);
  transition: color 140ms ease;
}

.room-lock-icon {
  flex-shrink: 0;
  color: var(--ds-folder-accent);
}

.room-sub {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 12px;
  min-width: 0;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.room-inline-status,
.room-inline-time {
  display: none;
}

.room-host {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  max-width: 200px;
  color: var(--ds-text-secondary);
}

.host-avatar {
  width: 18px;
  height: 18px;
  flex: none;
  overflow: hidden;
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.host-nickname {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.room-ports {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  min-width: 0;
}

.port-tag {
  padding: 1px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-text-primary) 3%, transparent);
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.5;
}

.room-port-empty {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.room-occupancy {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
}

.occupancy-num {
  display: inline-flex;
  align-items: baseline;
  gap: 2px;
  line-height: 1.1;
  color: var(--ds-text-primary);

  strong {
    font-size: 20px;
    font-weight: 600;
  }
}

.occupancy-cap {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.occupancy-unit {
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

.room-action {
  display: flex;
  justify-content: flex-end;
}

.skel-title {
  height: 17px;
  margin-block: 2px;
}

.skel-join-btn {
  width: 54px;
  height: 28px;
}

// =============== 空态 / 异常态（对齐 forum-state-box） ===============
.lobby-state-box {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 56px 20px 72px;
  text-align: center;
  color: var(--ds-text-muted);
  font-size: 13px;

  h3 {
    margin: 0;
    font-size: 17px;
    font-weight: 700;
    color: var(--ds-text-primary);
  }

  p {
    margin: 0;
    max-width: 420px;
    line-height: 1.75;
  }

  .state-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 8px;
    margin-top: 6px;
  }

  &.is-error h3 {
    color: var(--ds-error);
  }
}

// =============== 底栏与分页（与右下角创建按钮共中轴对齐） ===============
.lobby-footer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 16px;
  min-height: 64px;
  padding: 12px 136px 12px 4px;
  border-top: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.footer-meta {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 14px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.footer-updated {
  font-size: 11px;
}

.footer-pager {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 10px;
  margin-left: auto;
}

.size-select {
  width: 102px;
}

// =============== 右下角主操作按钮（对齐 forum-compose-fab） ===============
.mp-create-fab {
  position: absolute;
  right: 0;
  bottom: 12px;
  z-index: 20;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  height: 40px;
  padding: 0 16px;
  border: 1px solid var(--ds-brand);
  border-radius: 4px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  box-shadow: 0 6px 18px rgb(0 0 0 / 0.16);
  transition: background-color 150ms ease, border-color 150ms ease, transform 150ms ease, box-shadow 150ms ease, opacity 150ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-brand-hover);
    border-color: var(--ds-brand-hover);
    transform: translateY(-1px);
    box-shadow: 0 10px 24px rgb(0 0 0 / 0.22);
  }

  &:active:not(:disabled) {
    background: var(--ds-brand-pressed, var(--ds-brand-hover));
    border-color: var(--ds-brand-pressed, var(--ds-brand-hover));
    transform: translateY(0);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: 2px;
  }

  &:disabled {
    opacity: 0.42;
    cursor: not-allowed;
    box-shadow: none;
  }
}

:root[data-theme='dark'] .mp-create-fab {
  box-shadow: 0 8px 24px rgb(0 0 0 / 0.42), 0 0 0 1px rgb(76 194 255 / 0.22);

  &:hover:not(:disabled) {
    box-shadow: 0 10px 28px rgb(0 0 0 / 0.52), 0 0 14px rgb(76 194 255 / 0.28);
  }
}

@keyframes mp-spin {
  to { transform: rotate(360deg); }
}

@keyframes mp-dot-pulse {
  50% { opacity: 0.32; }
}

// =============== 容器与窄窗响应式 ===============
@container mp-lobby (max-width: 680px) {
  .room-row {
    grid-template-columns: minmax(0, 1fr) 68px 64px;
    gap: 12px;
    padding: 14px 10px;
  }

  .room-lead {
    display: none;
  }

  .room-inline-status {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-weight: 500;
    color: var(--ds-text-secondary);
  }

  .room-inline-time {
    display: inline;
    font-size: 11px;
  }
}

@media (max-width: 900px) {
  .mp-command-rail {
    flex-wrap: wrap;
    padding-bottom: 8px;
    gap: 8px 14px;
  }

  .rail-actions {
    width: 100%;
  }

  .mp-search-pill {
    flex: 1;
    width: auto;
  }

  .lobby-footer-bar {
    padding-right: 4px;
    padding-bottom: 72px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .room-row,
  .room-title,
  .mp-create-fab,
  .rail-text-btn,
  .rail-icon-btn,
  .conn-indicator i {
    transition: none;
    animation: none;
  }
}

.ds-page-animations-off {
  .rail-icon-btn.is-loading svg,
  .conn-indicator i {
    animation: none;
  }
}
</style>
