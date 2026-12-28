<script setup lang="ts">
import {computed, h, nextTick, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {useMessage, type DropdownOption} from 'naive-ui'
import {
  Copy, MessageSquare, PanelLeftClose, Pencil, Pin, PinOff, Search, SquarePen, Trash2, X,
} from '@lucide/vue'
import {useControlChat, type Session} from '../../../composables/useControlChat'

const {current, sessions, storageFailed, conversation, removeChat, updateLabel} = useControlChat()
const message = useMessage()

// =============== 历史会话侧栏（快删 / 双击命名 / 右键菜单） ===============
// 说明：顶部与主工作区 46px 顶栏对齐，移除底部冗余 AI 设置入口；
//       支持普通会话一键快删、置顶会话行内防误删确认、双击原位重命名及右键快捷菜单。
const props = defineProps<{busy: boolean; drawer?: boolean}>()
const emit = defineEmits<{select: [id: string]; close: []; create: []}>()

// =============== 搜索与分组筛选 ===============
const query = ref('')
const hits = ref(new Set<string>())
watch([query, sessions], ([value, items], _, onCleanup) => {
  const term = value.trim().toLowerCase()
  hits.value = new Set()
  if (!term) return
  let canceled = false
  const timer = window.setTimeout(async () => {
    for (const item of items) {
      if (canceled) return
      if (item.title.toLowerCase().includes(term)) continue
      try {
        const text = await conversation(item.id)
        if (!canceled && text.toLowerCase().includes(term)) hits.value.add(item.id)
      } catch { /* 列表刷新前会话可能已被删除。 */ }
    }
  }, 250)
  onCleanup(() => { canceled = true; window.clearTimeout(timer) })
})

const groups = computed(() => {
  const term = query.value.trim().toLowerCase()
  const matches = sessions.value.filter(item => !term || item.title.toLowerCase().includes(term)
    || hits.value.has(item.id))
  return [
    {label: '置顶', items: matches.filter(item => item.pinned)},
    {label: '最近会话', items: matches.filter(item => !item.pinned)},
  ].filter(group => group.items.length)
})

// =============== 双击行内原位重命名 ===============
const editingId = ref<string | null>(null)
const editingTitle = ref('')
const renameInputRef = ref<HTMLInputElement | null>(null)
let cancelRenameFlag = false

function bindRenameInput(el: unknown): void {
  renameInputRef.value = el instanceof HTMLInputElement ? el : null
}

async function startRename(item: Session): Promise<void> {
  closeContextMenu()
  clearArmedDelete()
  cancelRenameFlag = false
  editingId.value = item.id
  editingTitle.value = item.title
  await nextTick()
  const input = renameInputRef.value
  if (input) {
    input.focus({preventScroll: true})
    input.select()
  }
}

function commitRename(item: Session): void {
  if (editingId.value !== item.id) return
  if (cancelRenameFlag) {
    cancelRenameFlag = false
    editingId.value = null
    return
  }
  const nextTitle = editingTitle.value.trim()
  editingId.value = null
  if (nextTitle && nextTitle !== item.title) {
    updateLabel(item.id, {title: nextTitle})
  }
}

function cancelRename(): void {
  cancelRenameFlag = true
  editingId.value = null
}

function handleRenameKeydown(event: KeyboardEvent, item: Session): void {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    cancelRename()
    return
  }
  if (event.key === 'Enter' && !event.isComposing) {
    event.preventDefault()
    event.stopPropagation()
    commitRename(item)
  }
}

// =============== 悬停快删（普通一键删除，置顶行内二次确认） ===============
const armedDeleteId = ref<string | null>(null)
let armedTimer: number | undefined

function clearArmedDelete(): void {
  window.clearTimeout(armedTimer)
  armedTimer = undefined
  armedDeleteId.value = null
}

async function executeDelete(item: Session): Promise<void> {
  if (item.running) return
  clearArmedDelete()
  if (editingId.value === item.id) editingId.value = null
  await removeChat(item.id)
}

function handleQuickDelete(item: Session): void {
  if (item.running) return
  // 置顶会话通过行内轻确认防误删，2.5 秒后自动复位；普通会话直接一键快删。
  if (item.pinned && armedDeleteId.value !== item.id) {
    clearArmedDelete()
    armedDeleteId.value = item.id
    armedTimer = window.setTimeout(() => {
      armedDeleteId.value = null
      armedTimer = undefined
    }, 2500)
    return
  }
  void executeDelete(item)
}

// =============== 右键上下文操作栏 ===============
const menuOpen = ref(false)
const menuX = ref(0)
const menuY = ref(0)
const menuTargetId = ref<string | null>(null)

const menuTarget = computed<Session | undefined>(() => (
  menuTargetId.value ? sessions.value.find(item => item.id === menuTargetId.value) : undefined
))

const menuOptions = computed<DropdownOption[]>(() => {
  const item = menuTarget.value
  if (!item) return []
  const copyDisabled = (props.busy && item.id === current.value?.id) || !item.messageCount || item.running
  return [
    {key: 'rename', label: '重命名', icon: () => h(Pencil, {size: 15})},
    {key: 'pin', label: item.pinned ? '取消置顶' : '置顶会话', icon: () => h(item.pinned ? PinOff : Pin, {size: 15})},
    {key: 'copy', label: '复制完整对话', disabled: copyDisabled, icon: () => h(Copy, {size: 15})},
    {key: 'divider', type: 'divider'},
    {
      key: 'delete',
      label: '删除会话',
      disabled: item.running,
      icon: () => h(Trash2, {size: 15, style: item.running ? undefined : {color: 'var(--ds-error)'}}),
      props: item.running ? undefined : {style: {color: 'var(--ds-error)'}},
    },
  ]
})

function closeContextMenu(): void {
  menuOpen.value = false
  menuTargetId.value = null
}

function handleGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && menuOpen.value) {
    event.preventDefault()
    closeContextMenu()
  }
}

watch(menuOpen, open => {
  if (open) window.addEventListener('keydown', handleGlobalKeydown)
  else window.removeEventListener('keydown', handleGlobalKeydown)
})

async function openContextMenu(event: MouseEvent, item: Session): Promise<void> {
  if (editingId.value === item.id) return
  clearArmedDelete()
  menuOpen.value = false
  menuTargetId.value = item.id
  await nextTick()
  menuX.value = event.clientX
  menuY.value = event.clientY
  menuOpen.value = true
}

async function handleMenuSelect(key: string): Promise<void> {
  const item = menuTarget.value
  closeContextMenu()
  if (!item) return
  if (key === 'rename') {
    await startRename(item)
  } else if (key === 'pin') {
    updateLabel(item.id, {pinned: !item.pinned})
    message.success(!item.pinned ? '会话已置顶' : '已取消置顶')
  } else if (key === 'copy') {
    try {
      await navigator.clipboard.writeText(await conversation(item.id))
      message.success('已复制完整对话')
    } catch {
      message.error('读取会话或写入剪贴板失败')
    }
  } else if (key === 'delete') {
    await executeDelete(item)
  }
}

function handleRowClick(event: MouseEvent, item: Session): void {
  if (editingId.value === item.id) return
  if (armedDeleteId.value && armedDeleteId.value !== item.id) clearArmedDelete()
  // 忽略双击的第二次点击，避免切换闪烁；双击事件由 @dblclick 独立接管。
  if (event.detail > 1) return
  emit('select', item.id)
}

function cleanupTransientState(): void {
  closeContextMenu()
  clearArmedDelete()
  editingId.value = null
  window.removeEventListener('keydown', handleGlobalKeydown)
}

onDeactivated(cleanupTransientState)
onBeforeUnmount(cleanupTransientState)
</script>

<template>
  <!-- ~ 历史会话侧栏 -->
  <!-- * 说明：顶栏与对话工作区 46px 高度对齐；下方合并搜索框与新对话按钮为齐高单行工具条，底部直通列表 -->
  <!-- * 交互：单击切换会话、双击原位重命名、悬停右侧快删（置顶项行内二次确认）、右键呼出完整操作栏 -->
  <!-- * 依赖：useControlChat 会话状态与本地别名/置顶仓库 -->
  <!-- * 边界：运行中的会话禁止删除与复制，本地存储异常时仅底部轻提示 -->
  <aside class="history" aria-label="历史会话">
    <header class="history-head">
      <div class="head-title">
        <strong>历史会话</strong>
        <span v-if="sessions.length" class="head-count">{{ sessions.length }}</span>
      </div>
      <button v-if="drawer" type="button" class="icon-btn" title="收起历史会话" aria-label="收起历史会话" @click="emit('close')">
        <PanelLeftClose :size="15" />
      </button>
    </header>

    <div class="search-row">
      <div class="search-box">
        <Search class="search-ico" :size="13" aria-hidden="true" />
        <input
          v-model="query"
          type="text"
          class="search-input"
          placeholder="搜索会话…"
          aria-label="搜索会话"
        />
        <button v-if="query" type="button" class="search-clear" aria-label="清空搜索" @click="query = ''">
          <X :size="12" />
        </button>
      </div>
      <button type="button" class="new-btn" title="新对话" aria-label="新对话" @click="emit('create')">
        <SquarePen :size="13" />
        <span>新对话</span>
      </button>
    </div>

    <nav class="history-list" @scroll.passive="closeContextMenu">
      <section v-for="group in groups" :key="group.label" class="group-block">
        <h3>{{ group.label }}</h3>
        <TransitionGroup name="hist-row" tag="div" class="group-items">
          <div
            v-for="item in group.items"
            :key="item.id"
            class="row"
            :class="{
              'is-current': item.id === current?.id,
              'is-editing': editingId === item.id,
              'is-menu-target': menuOpen && menuTargetId === item.id,
              'is-armed': armedDeleteId === item.id,
            }"
            :title="editingId === item.id ? undefined : `${item.title}（双击重命名，右键更多操作）`"
            @click="handleRowClick($event, item)"
            @dblclick.stop="startRename(item)"
            @contextmenu.prevent.stop="openContextMenu($event, item)"
          >
            <span v-if="item.running" class="run-dot" aria-label="执行中" />
            <component
              :is="item.pinned ? Pin : MessageSquare"
              v-else
              class="row-icon"
              :class="{'is-pinned': item.pinned}"
              :size="13"
              aria-hidden="true"
            />

            <input
              v-if="editingId === item.id"
              :ref="bindRenameInput"
              v-model="editingTitle"
              type="text"
              class="rename-input"
              maxlength="60"
              aria-label="重命名会话"
              @click.stop
              @dblclick.stop
              @blur="commitRename(item)"
              @keydown="handleRenameKeydown($event, item)"
            />
            <span v-else class="row-title" :aria-current="item.id === current?.id ? 'page' : undefined">
              {{ item.title }}
            </span>

            <button
              v-if="editingId !== item.id"
              type="button"
              class="quick-del"
              :class="{'is-confirm': armedDeleteId === item.id}"
              :disabled="item.running"
              :title="item.running ? '会话执行中，暂不可删除' : (armedDeleteId === item.id ? '再次点击确认删除置顶会话' : (item.pinned ? '删除置顶会话' : '快速删除'))"
              :aria-label="armedDeleteId === item.id ? '确认删除会话' : '快速删除会话'"
              @click.stop="handleQuickDelete(item)"
              @dblclick.stop
            >
              <span v-if="armedDeleteId === item.id" class="confirm-text">确认</span>
              <Trash2 v-else :size="13" />
            </button>
          </div>
        </TransitionGroup>
      </section>

      <p v-if="!groups.length" class="empty-tip">{{ query.trim() ? '没有匹配的会话' : '暂无历史会话' }}</p>
    </nav>

    <p v-if="storageFailed" class="storage-alert" role="alert">本机保存失败，当前更改仅在本次运行中有效。</p>

    <!-- ~ 会话右键操作栏 -->
    <n-dropdown
      placement="bottom-start"
      trigger="manual"
      :x="menuX"
      :y="menuY"
      :show="menuOpen"
      :options="menuOptions"
      @clickoutside="closeContextMenu"
      @select="handleMenuSelect"
    />
  </aside>
</template>

<style scoped lang="scss">
.history {
  width: var(--history-width, 226px);
  min-width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  color: var(--ds-text-primary);
  background: var(--ds-bg-sidebar);
  border-right: 1px solid var(--ds-border-subtle);
  user-select: none;
}

// =============== 46px 齐平顶栏 ===============
.history-head {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  height: 46px;
  padding: 0 10px 0 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.head-title {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 13px;

  strong {
    font-weight: 600;
    color: var(--ds-text-primary);
    white-space: nowrap;
  }
}

.head-count {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--ds-text-muted);
  padding: 1px 5px;
  border-radius: 999px;
  background: var(--ds-hover-bg);
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease-out, border-color 140ms ease-out, color 140ms ease-out, transform 100ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:active {
    transform: scale(0.95);
  }
}

// =============== 搜索与新建单行工具条 ===============
.search-row {
  flex: none;
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 10px 10px 4px;
}

.search-box {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-input);
  transition: border-color 140ms ease-out, background-color 140ms ease-out;

  &:focus-within {
    border-color: var(--ds-brand);
  }
}

.new-btn {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 140ms ease-out, border-color 140ms ease-out, color 140ms ease-out, transform 100ms ease-out;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
  }

  &:active {
    transform: scale(0.95);
  }
}

.search-ico {
  flex: none;
  color: var(--ds-text-muted);
}

.search-input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 12.5px;

  &::placeholder {
    color: var(--ds-text-muted);
  }
}

.search-clear {
  flex: none;
  display: grid;
  place-items: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 120ms ease-out, color 120ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

// =============== 会话列表与行交互 ===============
.history-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 2px 8px 12px;
}

.group-block {
  margin-top: 6px;
}

h3 {
  margin: 4px 8px 4px;
  font-size: 11px;
  font-weight: 500;
  color: var(--ds-text-muted);
  letter-spacing: 0.02em;
}

.group-items {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 4px 0 9px;
  border-radius: 4px;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 130ms ease-out, color 130ms ease-out, box-shadow 130ms ease-out;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-current {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);

    &::before {
      content: '';
      position: absolute;
      left: 0;
      top: 7px;
      bottom: 7px;
      width: 2px;
      border-radius: 1px;
      background: var(--ds-brand);
    }

    .row-title {
      font-weight: 600;
    }
  }

  &.is-menu-target {
    background: var(--ds-hover-bg);
    box-shadow: inset 0 0 0 1px var(--ds-border-strong);
  }

  &.is-editing {
    background: var(--ds-bg-panel-elevated);
    box-shadow: inset 0 0 0 1px var(--ds-brand);
    cursor: text;
  }
}

.row-icon {
  flex: none;
  color: var(--ds-text-muted);
  transition: color 130ms ease-out;

  &.is-pinned {
    color: var(--ds-brand);
  }
}

.row.is-current .row-icon,
.row:hover .row-icon {
  color: var(--ds-text-primary);

  &.is-pinned {
    color: var(--ds-brand);
  }
}

.run-dot {
  flex: none;
  width: 7px;
  height: 7px;
  margin: 0 3px;
  border-radius: 50%;
  background: var(--ds-brand);
  animation: hist-pulse 1.2s ease-in-out infinite;
}

@keyframes hist-pulse {
  50% {
    opacity: 0.35;
    transform: scale(0.8);
  }
}

.row-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  line-height: 1.3;
}

.rename-input {
  flex: 1;
  min-width: 0;
  height: 24px;
  padding: 0 4px;
  border: none;
  outline: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 13px;
  font-weight: 500;
  user-select: text;
}

// 悬停右侧显露轻量快删键，置顶项点一次原地变“确认”轻胶囊防误删。
.quick-del {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 24px;
  padding: 0 4px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  opacity: 0;
  pointer-events: none;
  cursor: pointer;
  transition:
    opacity 130ms ease-out,
    background-color 130ms ease-out,
    border-color 130ms ease-out,
    color 130ms ease-out,
    transform 100ms ease-out;

  &:hover:enabled {
    color: var(--ds-error);
    background: color-mix(in srgb, var(--ds-error) 12%, transparent);
  }

  &:active:enabled {
    transform: scale(0.92);
  }

  &:disabled {
    opacity: 0.28;
    cursor: not-allowed;
  }

  &.is-confirm {
    padding: 0 6px;
    border-color: color-mix(in srgb, var(--ds-error) 45%, transparent);
    background: color-mix(in srgb, var(--ds-error) 14%, transparent);
    color: var(--ds-error);
    font-size: 11px;
    font-weight: 600;
    opacity: 1;
    pointer-events: auto;
  }
}

.row:hover .quick-del,
.row:focus-within .quick-del,
.row.is-armed .quick-del {
  opacity: 1;
  pointer-events: auto;
}

.confirm-text {
  line-height: 1;
  white-space: nowrap;
}

// 列表删除与置顶切换平滑位移动画
.hist-row-move,
.hist-row-enter-active,
.hist-row-leave-active {
  transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1), opacity 170ms ease-out;
}

.hist-row-leave-active {
  position: absolute;
  left: 0;
  right: 0;
  pointer-events: none;
}

.hist-row-enter-from {
  opacity: 0;
  transform: translateX(-10px);
}

.hist-row-leave-to {
  opacity: 0;
  transform: translateX(-16px);
}

.empty-tip {
  margin: 28px 0 0;
  text-align: center;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.storage-alert {
  flex: none;
  margin: 0;
  padding: 8px 10px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--ds-error);
}

:global(.ds-page-animations-off) .history * {
  animation: none !important;
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .history * {
    animation: none !important;
    transition: none !important;
  }
}
</style>
