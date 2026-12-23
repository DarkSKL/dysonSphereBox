<script setup lang="ts">
import {Icon} from '@iconify/vue'
import trophyIcon from '@iconify-icons/game-icons/trophy-cup'
import {BookOpen, Check, Search, X} from '@lucide/vue'
import {computed, nextTick, ref, watch} from 'vue'
import {useForumCodex, type ForumCodexHit} from '../../composables/forum/useForumCodex'
import type {ForumCodexKind, ForumCodexMode, ForumCodexRef} from '../../types/forum'
import EntryIcon from '../dysonSphere/encyclopedia/entry-icon.vue'
import {FORUM_CODEX_KIND_LABELS, FORUM_CODEX_TABS, getForumAchievementGroupLabel} from './forum-codex-meta'
import ForumResourcePickerShell, {type ResourcePickerTabItem} from './forum-resource-picker-shell.vue'

// =============== 游戏图鉴指令式选择器 ===============
// 说明：沿用蓝图/模组/存档统一无壳层指令面板（ForumResourcePickerShell）与 _forum-resource-picker 细线列表原语，
//       主帖与回复编辑器共用，支持 6 类离线游戏图鉴与成就实时检索、键盘导航及「图标 + 名称徽章 / 纯图标」插入模式切换。
// 交互：打开自动聚焦顶部无缝搜索条；支持 ↑/↓ 浏览、Enter 或双击插入、单击高亮并可在底条检视预览；勾选连续插入可批量插入。
// 边界：遵守当前场景 maxCodexRefs 上限；完全依赖本地离线分片与图标包，不发起外网请求。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly usedCount?: number
  readonly maxCount?: number
  readonly disabled?: boolean
}>(), {
  usedCount: 0,
  maxCount: 60,
  disabled: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'select', ref: ForumCodexRef): void
}>()

const {loading, ready, load, search} = useForumCodex()

const tabs: readonly ResourcePickerTabItem[] = FORUM_CODEX_TABS.map((item) => ({
  key: item.key,
  label: item.label,
}))

const skeletonRows = [
  {titleWidth: '34%', subWidth: '58%'},
  {titleWidth: '42%', subWidth: '46%'},
  {titleWidth: '28%', subWidth: '64%'},
  {titleWidth: '46%', subWidth: '52%'},
  {titleWidth: '36%', subWidth: '60%'},
  {titleWidth: '32%', subWidth: '48%'},
] as const

const keyword = ref('')
const activeTab = ref<'all' | ForumCodexKind>('all')
const insertMode = ref<ForumCodexMode>('badge')
const keepOpen = ref(false)
const selectedKey = ref('')
const recentInsertedKey = ref('')
const searchInputRef = ref<HTMLInputElement | null>(null)
const listViewportRef = ref<HTMLElement | null>(null)
let recentTimer: ReturnType<typeof setTimeout> | null = null

const isLimitReached = computed(() => props.maxCount > 0 && props.usedCount >= props.maxCount)

watch(() => props.show, (visible) => {
  if (!visible) return
  recentInsertedKey.value = ''
  void load()
  void nextTick(() => {
    searchInputRef.value?.focus({preventScroll: true})
  })
})

const hits = computed<ForumCodexHit[]>(() => {
  if (!ready.value) return []
  const kind = activeTab.value === 'all' ? undefined : activeTab.value
  return search(keyword.value, kind, 80)
})

function hitKey(hit: ForumCodexHit): string {
  return `${hit.kind}:${hit.id}`
}

watch(hits, (list) => {
  if (!list.length) {
    selectedKey.value = ''
    return
  }
  if (!list.some((item) => hitKey(item) === selectedKey.value)) {
    selectedKey.value = hitKey(list[0])
  }
}, {immediate: true})

const selectedHit = computed<ForumCodexHit | null>(() => (
  hits.value.find((item) => hitKey(item) === selectedKey.value) ?? hits.value[0] ?? null
))

function hitSubtitle(hit: ForumCodexHit): string {
  if (hit.kind === 'achievement') {
    const groupLabel = getForumAchievementGroupLabel(hit.achievement.group)
    return `${groupLabel} · ${hit.achievement.condition}`
  }
  const parts: string[] = [hit.entry.group]
  if (hit.entry.name.en) parts.push(hit.entry.name.en)
  return parts.join(' · ')
}

function scrollRowIntoView(key: string): void {
  void nextTick(() => {
    const host = listViewportRef.value
    if (!host) return
    const target = host.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(key)}"]`)
    target?.scrollIntoView({block: 'nearest'})
  })
}

function moveSelection(delta: 1 | -1): void {
  const list = hits.value
  if (!list.length) return
  const currentIdx = list.findIndex((item) => hitKey(item) === selectedKey.value)
  const nextIdx = currentIdx < 0
    ? (delta > 0 ? 0 : list.length - 1)
    : (currentIdx + delta + list.length) % list.length
  const next = list[nextIdx]
  if (!next) return
  const nextKey = hitKey(next)
  selectedKey.value = nextKey
  scrollRowIntoView(nextKey)
}

function handleSearchKeydown(event: KeyboardEvent): void {
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    moveSelection(1)
    return
  }
  if (event.key === 'ArrowUp') {
    event.preventDefault()
    moveSelection(-1)
    return
  }
  if (event.key === 'Enter') {
    event.preventDefault()
    if (selectedHit.value) {
      commitInsert(selectedHit.value)
    }
    return
  }
  if (event.key === 'Escape' && keyword.value) {
    event.preventDefault()
    event.stopPropagation()
    keyword.value = ''
  }
}

function handleRowClick(hit: ForumCodexHit): void {
  selectedKey.value = hitKey(hit)
  if (keepOpen.value) {
    commitInsert(hit)
  }
}

function handleRowDoubleClick(hit: ForumCodexHit): void {
  selectedKey.value = hitKey(hit)
  commitInsert(hit)
}

function commitInsert(hit: ForumCodexHit | null = selectedHit.value): void {
  if (!hit || props.disabled || isLimitReached.value) return
  emit('select', {
    kind: hit.kind,
    id: hit.id,
    mode: insertMode.value,
    label: hit.label,
  })
  recentInsertedKey.value = hitKey(hit)
  if (recentTimer) clearTimeout(recentTimer)
  recentTimer = setTimeout(() => {
    recentInsertedKey.value = ''
  }, 1200)
  if (!keepOpen.value) {
    emit('update:show', false)
  }
}
</script>

<template>
  <!-- ~ 选择游戏图鉴指令面板 -->
  <!-- * 说明：与蓝图/模组/存档选择器保持一致的无壳层细线面板，顶栏集成 7 类分类 Tab 与无缝检索条 -->
  <!-- * 交互：打开自动聚焦检索框；支持 ↑/↓ 导航、Enter/双击直接插入，底部检视条实时预览徽章或纯图标形态 -->
  <!-- * 依赖：ForumResourcePickerShell、useForumCodex 与 EntryIcon -->
  <!-- * 边界：达到引用配额上限时禁用插入；完全离线运行不请求外网 -->
  <ForumResourcePickerShell
    :show="show"
    title="插入游戏图鉴"
    size="wide"
    :tabs="tabs"
    :active-tab="activeTab"
    @update:show="emit('update:show', $event)"
    @update:active-tab="(key) => (activeTab = key as 'all' | ForumCodexKind)"
  >
    <template #icon>
      <BookOpen :size="15" :stroke-width="1.9" />
    </template>

    <template #command>
      <div class="rp-command-bar">
        <label class="rp-search-wrap">
          <Search :size="14" class="rp-search-icon" aria-hidden="true" />
          <input
            ref="searchInputRef"
            v-model="keyword"
            type="text"
            class="rp-search-input"
            placeholder="搜索中文名、英文名、别名、ID 或成就条件（如：戴森球、射线接收站、白糖）…"
            aria-label="搜索游戏图鉴"
            :disabled="disabled"
            @keydown="handleSearchKeydown"
          />
          <button
            v-if="keyword"
            type="button"
            class="rp-search-clear"
            aria-label="清空搜索"
            @mousedown.prevent
            @click="keyword = ''"
          >
            <X :size="12" />
          </button>
        </label>

        <span v-if="ready" class="rp-command-meta type-mono">
          {{ hits.length }} 项
        </span>
        <span
          v-if="maxCount > 0"
          class="rp-micro-tag type-mono"
          :class="{'is-error': isLimitReached}"
          :title="`已插入 ${usedCount} / ${maxCount} 个图鉴`"
        >
          {{ usedCount }}/{{ maxCount }}
        </span>
      </div>
    </template>

    <!-- 加载骨架 -->
    <div
      v-if="loading && !ready"
      class="rp-list-viewport codex-viewport"
      role="status"
      aria-label="正在加载离线图鉴"
      aria-busy="true"
    >
      <div v-for="(row, idx) in skeletonRows" :key="idx" class="rp-row codex-row is-skeleton" aria-hidden="true">
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 28px; height: 28px;" />
        <div class="rp-row-stack">
          <span class="ds-skel ds-skel-strong" :style="{width: row.titleWidth, height: '13px'}" />
          <span class="ds-skel ds-skel-soft" :style="{width: row.subWidth, height: '11px'}" />
        </div>
        <span class="ds-skel ds-skel-soft" style="width: 36px; height: 18px;" />
      </div>
    </div>

    <!-- 空结果 -->
    <div v-else-if="hits.length === 0" class="rp-empty">
      <p class="rp-empty-title">没有找到匹配的游戏图鉴</p>
      <p class="rp-empty-desc">可更换中文名、英文名、原版 ID，或切换顶部图鉴分类标签继续查找。</p>
      <n-button v-if="keyword.trim()" size="tiny" secondary @click="keyword = ''">清空搜索</n-button>
    </div>

    <!-- 高密度单列图鉴浏览列表 -->
    <div
      v-else
      ref="listViewportRef"
      class="rp-list-viewport codex-viewport"
      role="listbox"
      aria-label="游戏图鉴列表"
    >
      <button
        v-for="hit in hits"
        :key="hitKey(hit)"
        type="button"
        role="option"
        :data-row-id="hitKey(hit)"
        class="rp-row codex-row"
        :class="{
          'is-selected': selectedKey === hitKey(hit),
          'is-disabled': disabled || isLimitReached,
        }"
        :aria-selected="selectedKey === hitKey(hit)"
        :disabled="disabled || isLimitReached"
        @click="handleRowClick(hit)"
        @dblclick="handleRowDoubleClick(hit)"
      >
        <span class="codex-row-icon" :class="{'is-achievement': hit.kind === 'achievement'}" aria-hidden="true">
          <EntryIcon v-if="hit.kind !== 'achievement'" :entry="hit.entry" :size="26" />
          <Icon v-else :icon="trophyIcon" :width="18" :height="18" />
        </span>

        <div class="rp-row-stack">
          <span class="rp-row-name">{{ hit.label }}</span>
          <span class="rp-row-sub">{{ hitSubtitle(hit) }}</span>
        </div>

        <div class="rp-row-cols">
          <span class="rp-micro-tag" :class="{'is-ach-tag': hit.kind === 'achievement'}">
            {{ FORUM_CODEX_KIND_LABELS[hit.kind] }}
          </span>
          <span
            class="rp-row-trail"
            :class="{'is-brand': selectedKey === hitKey(hit) || recentInsertedKey === hitKey(hit)}"
            aria-hidden="true"
          >
            <Check v-if="selectedKey === hitKey(hit) || recentInsertedKey === hitKey(hit)" :size="14" :stroke-width="2.3" />
          </span>
        </div>
      </button>
    </div>

    <!-- 底部检视与插入样式切换条 -->
    <template #inspector>
      <div class="rp-inspector codex-inspector">
        <div class="rp-inspector-main">
          <template v-if="selectedHit">
            <span class="rp-inspector-muted">插入预览</span>
            <span
              class="codex-preview-pill"
              :class="[`is-mode-${insertMode}`, {'is-achievement': selectedHit.kind === 'achievement'}]"
              :title="selectedHit.label"
            >
              <EntryIcon v-if="selectedHit.kind !== 'achievement'" :entry="selectedHit.entry" :size="insertMode === 'icon' ? 18 : 15" />
              <Icon v-else :icon="trophyIcon" :width="insertMode === 'icon' ? 15 : 13" :height="insertMode === 'icon' ? 15 : 13" />
              <span v-if="insertMode === 'badge'">{{ selectedHit.label }}</span>
            </span>
          </template>
          <span v-else class="rp-inspector-muted">请选择图鉴条目后插入正文</span>
        </div>

        <n-radio-group v-model:value="insertMode" size="small" class="codex-mode-radio">
          <n-radio-button value="badge">图标 + 名称徽章</n-radio-button>
          <n-radio-button value="icon">纯图标</n-radio-button>
        </n-radio-group>
      </div>
    </template>

    <template #footer-left>
      <n-checkbox v-model:checked="keepOpen" size="small" class="codex-keep-check">
        连续插入（单击即插入）
      </n-checkbox>
    </template>

    <template #footer-hint>
      <span class="rp-kbd-hints">
        <span><kbd>↑</kbd><kbd>↓</kbd>选择</span>
        <span><kbd>Enter</kbd>插入</span>
      </span>
    </template>

    <template #footer-right>
      <n-button size="small" secondary @click="emit('update:show', false)">
        {{ keepOpen ? '完成' : '取消' }}
      </n-button>
      <n-button
        size="small"
        type="primary"
        :disabled="disabled || isLimitReached || !selectedHit"
        @click="commitInsert()"
      >
        插入到正文
      </n-button>
    </template>
  </ForumResourcePickerShell>
</template>

<style scoped lang="scss">
@use '../../styles/forum-resource-picker';

.codex-viewport {
  min-height: 260px;
  max-height: 360px;
}

.codex-row {
  min-height: 44px;
  padding-top: 6px;
  padding-bottom: 6px;
}

.codex-row-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 3px;
  background: var(--ds-bg-panel);
  flex-shrink: 0;

  &.is-achievement {
    color: var(--ds-warning);
    background: var(--ds-warning-bg);
  }
}

.is-ach-tag {
  border-color: var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
}

.codex-inspector {
  flex-wrap: wrap;
}

.codex-preview-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px 2px 5px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 500;
  line-height: 1.3;

  &.is-mode-icon {
    padding: 2px 4px;
  }

  &.is-achievement {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.codex-mode-radio {
  flex-shrink: 0;
}

.codex-keep-check {
  font-size: 12px;
}
</style>
