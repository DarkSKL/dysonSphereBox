<script setup lang="ts">
import {Search, Smile, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {
  FORUM_EMOJI_PACKS,
  filterForumEmojis,
  loadRecentForumEmojis,
  recordRecentForumEmoji,
  type ForumEmojiGroupKey,
  type ForumEmojiItem,
  type ForumEmojiPackKey,
} from '../../utils/forum-emojis'

// =============== 社区论坛表情包选择器浮层 ===============
// 说明：复用 Naive UI Popover 承载「伊卡洛斯」与「黑雾」两套本地表情包，供发帖工具栏与评论/回复框共用。
// 布局：采用紧凑无遮挡结构——顶部无缝检索条 + 极简下划线分组 + 6 列纯图标密集网格 + 底部套系与悬停名合一停靠栏。
// 交互：单击插入并收起，按住 Shift 可连续插入；Escape 优先清空检索词，否则关闭浮层。
// 边界：不发起任何网络请求；disabled 态禁止弹出；超出文档表情上限由父级拦截提示。

const props = withDefaults(defineProps<{
  readonly disabled?: boolean
  readonly compact?: boolean
  readonly emojiCount?: number
  readonly maxEmojis?: number
  readonly placement?: 'bottom-start' | 'bottom' | 'bottom-end' | 'top-start' | 'top' | 'top-end'
}>(), {
  disabled: false,
  compact: false,
  emojiCount: 0,
  maxEmojis: 0,
  placement: 'bottom-start',
})

const emit = defineEmits<{
  (event: 'select', emoji: ForumEmojiItem): void
}>()

// =============== 面板内部交互状态 ===============
const popoverOpen = ref(false)
const activePack = ref<ForumEmojiPackKey>('icarus')
const activeGroup = ref<'all' | ForumEmojiGroupKey>('all')
const searchQuery = ref('')
const hoveredEmoji = ref<ForumEmojiItem | null>(null)
const recentEmojis = ref<ForumEmojiItem[]>([])

const activePackMeta = computed(() => (
  FORUM_EMOJI_PACKS.find((pack) => pack.key === activePack.value) ?? FORUM_EMOJI_PACKS[0]
))
const isSearching = computed(() => searchQuery.value.trim().length > 0)
const filteredEmojis = computed(() => filterForumEmojis(searchQuery.value, activePack.value, activeGroup.value))
const visibleRecentEmojis = computed(() => recentEmojis.value.slice(0, props.compact ? 6 : 7))
const showRecentStrip = computed(() => (
  !isSearching.value
  && activeGroup.value === 'all'
  && visibleRecentEmojis.value.length > 0
))
const isAtLimit = computed(() => props.maxEmojis > 0 && props.emojiCount >= props.maxEmojis)

watch(popoverOpen, (open) => {
  if (open) {
    recentEmojis.value = loadRecentForumEmojis()
    hoveredEmoji.value = null
  } else {
    searchQuery.value = ''
    hoveredEmoji.value = null
  }
})

watch(() => props.disabled, (disabled) => {
  if (disabled && popoverOpen.value) {
    popoverOpen.value = false
  }
})

// =============== 套系切换、搜索快捷键与选中处理 ===============
function handleSelectPack(packKey: ForumEmojiPackKey): void {
  searchQuery.value = ''
  if (activePack.value === packKey) return
  activePack.value = packKey
  activeGroup.value = 'all'
  hoveredEmoji.value = null
}

function handlePick(emoji: ForumEmojiItem, event: MouseEvent): void {
  if (props.disabled) return
  recentEmojis.value = recordRecentForumEmoji(emoji.key)
  emit('select', emoji)
  // 按住 Shift 点击可连续插入多张表情，普通点击插入后即刻收起面板。
  if (!event.shiftKey) {
    popoverOpen.value = false
  }
}

function handleSearchKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape') return
  event.stopPropagation()
  if (searchQuery.value) {
    searchQuery.value = ''
  } else {
    popoverOpen.value = false
  }
}

function handleUpdateShow(next: boolean): void {
  if (props.disabled && next) return
  popoverOpen.value = next
}
</script>

<template>
  <!-- ~ 社区论坛紧凑表情选择浮层 -->
  <!-- * 说明：采用顶部无缝搜索条 + 下划线分组 + 6 列纯图标网格 + 底部套系与悬停名合一停靠栏，压低面积减少遮挡 -->
  <!-- * 交互：点击触发按钮开关浮层；悬停图标在底栏右侧实时显示中文名；单击插入，Shift+单击连选 -->
  <!-- * 边界：禁用态不展开；compact 态进一步收紧宽度与视口高度以适配行内评论框；无结果时展示紧凑空态 -->
  <n-popover
    :show="popoverOpen"
    trigger="click"
    :placement="placement"
    :disabled="disabled"
    :show-arrow="false"
    :raw="true"
    :z-index="2100"
    @update:show="handleUpdateShow"
  >
    <template #trigger>
      <button
        type="button"
        class="emoji-trigger-btn"
        :class="{'is-active': popoverOpen, 'is-compact': compact}"
        :disabled="disabled"
        title="插入社区表情"
        aria-label="插入社区表情"
        @mousedown.prevent
      >
        <Smile :size="15" :stroke-width="1.9" />
      </button>
    </template>

    <div
      class="forum-emoji-popover"
      :class="{'is-compact': compact}"
      role="dialog"
      aria-label="社区表情包"
    >
      <!-- ~ 顶部无缝检索与配额条 -->
      <!-- * 说明：去除嵌套输入框外框，聚焦时仅点亮底部 1.5px 品牌细线，同时展示当前表情计数配额 -->
      <div class="emoji-command-bar">
        <label class="emoji-search-wrap">
          <Search :size="12" class="emoji-search-icon" aria-hidden="true" />
          <input
            v-model="searchQuery"
            type="text"
            class="emoji-search-input"
            placeholder="搜表情（嘲讽 / 强袭者 / 缺电）…"
            aria-label="搜索表情"
            @keydown="handleSearchKeydown"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="emoji-search-clear"
            aria-label="清空搜索"
            @mousedown.prevent
            @click="searchQuery = ''"
          >
            <X :size="11" />
          </button>
        </label>
        <span
          v-if="maxEmojis > 0"
          class="emoji-quota type-mono"
          :class="{'is-over': isAtLimit}"
          :title="`当前已插 ${emojiCount} 个表情，上限 ${maxEmojis} 个`"
        >
          {{ emojiCount }}/{{ maxEmojis }}
        </span>
      </div>

      <!-- ~ 极简下划线分组条 / 搜索命中状态条 -->
      <!-- * 说明：常规态展示套系内下划线分组；输入关键词时切换为跨套系命中计数 -->
      <div v-if="!isSearching" class="emoji-group-strip" role="tablist" aria-label="表情分组">
        <button
          v-for="tab in activePackMeta.groups"
          :key="`${activePack}-${tab.key}`"
          type="button"
          role="tab"
          class="emoji-group-tab"
          :class="{'is-active': activeGroup === tab.key}"
          :aria-selected="activeGroup === tab.key"
          @mousedown.prevent
          @click="activeGroup = tab.key"
        >
          {{ tab.label }}
        </button>
      </div>
      <div v-else class="emoji-search-meta">
        <span>跨套系匹配 {{ filteredEmojis.length }} 项</span>
      </div>

      <!-- ~ 单行最近常用条 -->
      <!-- * 说明：仅在「全部」视图且有使用记录时出现，同行排布标签与 22px 微缩图标避免占用纵向空间 -->
      <div v-if="showRecentStrip" class="emoji-recent-bar">
        <span class="emoji-recent-tag">最近</span>
        <div class="emoji-recent-list">
          <button
            v-for="item in visibleRecentEmojis"
            :key="`recent-${item.key}`"
            type="button"
            class="emoji-recent-btn"
            :title="item.label"
            :aria-label="`插入最近表情 ${item.label}`"
            @mouseenter="hoveredEmoji = item"
            @focus="hoveredEmoji = item"
            @mouseleave="hoveredEmoji = null"
            @mousedown.prevent
            @click="handlePick(item, $event)"
          >
            <img :src="item.src" :alt="item.label" class="emoji-recent-img" loading="lazy" decoding="async" draggable="false" />
          </button>
        </div>
      </div>

      <!-- ~ 6 列纯图标密集滚动网格 -->
      <!-- * 说明：去除每格下方冗余截断文字，每行 6 枚 32px 表情，自定义 4px 细滚动条降低视觉干扰 -->
      <div class="emoji-grid-viewport">
        <div v-if="filteredEmojis.length > 0" class="emoji-grid">
          <button
            v-for="item in filteredEmojis"
            :key="item.key"
            type="button"
            class="emoji-tile"
            :title="item.label"
            :aria-label="`插入表情 ${item.label}`"
            @mouseenter="hoveredEmoji = item"
            @focus="hoveredEmoji = item"
            @mouseleave="hoveredEmoji = null"
            @mousedown.prevent
            @click="handlePick(item, $event)"
          >
            <img :src="item.src" :alt="item.label" class="emoji-tile-img" loading="lazy" decoding="async" draggable="false" />
          </button>
        </div>
        <div v-else class="emoji-empty">未找到匹配的社区表情</div>
      </div>

      <!-- ~ 底部套系切换与悬停反馈合一停靠栏 -->
      <!-- * 说明：左侧切换「伊卡洛斯 / 黑雾」套系，右侧实时展示悬停表情名称，空闲态静默提示 Shift 连选 -->
      <div class="emoji-dock">
        <div class="emoji-pack-tabs" role="tablist" aria-label="表情套系">
          <button
            v-for="pack in FORUM_EMOJI_PACKS"
            :key="pack.key"
            type="button"
            role="tab"
            class="emoji-pack-btn"
            :class="{'is-active': !isSearching && activePack === pack.key}"
            :aria-selected="!isSearching && activePack === pack.key"
            @mousedown.prevent
            @click="handleSelectPack(pack.key)"
          >
            <img :src="pack.iconSrc" :alt="pack.name" class="pack-btn-icon" draggable="false" />
            <span>{{ pack.name }}</span>
          </button>
        </div>

        <div class="emoji-dock-status">
          <span v-if="hoveredEmoji" class="dock-hover-name">{{ hoveredEmoji.label }}</span>
          <span v-else class="dock-hint">Shift 连选</span>
        </div>
      </div>
    </div>
  </n-popover>
</template>

<style scoped lang="scss">
.emoji-trigger-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, transform 120ms cubic-bezier(0.23, 1, 0.32, 1);

  &.is-compact {
    width: 26px;
    height: 26px;
  }

  &:hover:not(:disabled),
  &.is-active:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-brand);
  }

  &:active:not(:disabled) {
    transform: scale(0.94);
  }

  &:disabled {
    opacity: 0.42;
    cursor: not-allowed;
  }
}

.forum-emoji-popover {
  width: 284px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: 0 8px 24px rgb(0 0 0 / 0.14), 0 1px 3px rgb(0 0 0 / 0.06);
  overflow: hidden;
  display: flex;
  flex-direction: column;
  user-select: none;

  &.is-compact {
    width: 264px;
  }
}

// =============== 顶部无缝检索与配额条 ===============
.emoji-command-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 9px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  transition: box-shadow 150ms ease;

  &:focus-within {
    box-shadow: inset 0 -1.5px 0 var(--ds-brand);
  }
}

.emoji-search-wrap {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: text;
}

.emoji-search-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.emoji-search-input {
  flex: 1;
  min-width: 0;
  height: 100%;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 11.5px;
  font-family: inherit;
  padding: 0;

  &::placeholder {
    color: var(--ds-text-muted);
    opacity: 0.85;
  }
}

.emoji-search-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.emoji-quota {
  flex-shrink: 0;
  font-size: 10.5px;
  line-height: 1;
  padding: 2px 5px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;

  &.is-over {
    background: var(--ds-error-bg);
    color: var(--ds-error);
    font-weight: 600;
  }
}

// =============== 极简下划线分组条 ===============
.emoji-group-strip {
  display: flex;
  align-items: stretch;
  gap: 2px;
  height: 26px;
  padding: 0 8px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.emoji-group-tab {
  position: relative;
  flex: 1;
  min-width: 0;
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: color 130ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-brand);
    font-weight: 600;

    &::after {
      content: '';
      position: absolute;
      left: 20%;
      right: 20%;
      bottom: 0;
      height: 1.5px;
      border-radius: 1px;
      background: var(--ds-brand);
    }
  }
}

.emoji-search-meta {
  display: flex;
  align-items: center;
  height: 24px;
  padding: 0 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 10.5px;
  color: var(--ds-text-muted);
}

// =============== 单行最近常用条 ===============
.emoji-recent-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border-bottom: 1px dashed var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
}

.emoji-recent-tag {
  flex-shrink: 0;
  font-size: 10px;
  color: var(--ds-text-muted);
  padding-left: 2px;
}

.emoji-recent-list {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
}

.emoji-recent-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  cursor: pointer;
  transition: background-color 120ms ease;

  &:hover,
  &:focus-visible {
    outline: none;
    background: var(--ds-hover-bg);

    .emoji-recent-img {
      transform: scale(1.16);
    }
  }

  &:active .emoji-recent-img {
    transform: scale(0.9);
  }
}

.emoji-recent-img {
  width: 22px;
  height: 22px;
  object-fit: contain;
  display: block;
  transition: transform 140ms cubic-bezier(0.23, 1, 0.32, 1);
}

// =============== 6 列纯图标密集滚动网格 ===============
.emoji-grid-viewport {
  max-height: 174px;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 6px 6px 6px 8px;
  scrollbar-width: thin;
  scrollbar-color: var(--ds-border-default) transparent;

  &::-webkit-scrollbar {
    width: 4px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    background: var(--ds-border-default);
    border-radius: 999px;
  }

  .forum-emoji-popover.is-compact & {
    max-height: 132px;
    padding: 5px 5px 5px 7px;
  }
}

.emoji-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 3px;
}

.emoji-tile {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 1;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  cursor: pointer;
  transition: background-color 120ms ease, border-color 120ms ease;

  &:hover,
  &:focus-visible {
    outline: none;
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);

    .emoji-tile-img {
      transform: scale(1.16);
    }
  }

  &:active .emoji-tile-img {
    transform: scale(0.9);
  }
}

.emoji-tile-img {
  width: 31px;
  height: 31px;
  object-fit: contain;
  display: block;
  transition: transform 140ms cubic-bezier(0.23, 1, 0.32, 1);

  .forum-emoji-popover.is-compact & {
    width: 28px;
    height: 28px;
  }
}

.emoji-empty {
  padding: 22px 10px;
  text-align: center;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

// =============== 底部套系切换与悬停反馈停靠栏 ===============
.emoji-dock {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 6px;
  height: 32px;
  padding: 0 8px 0 4px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.emoji-pack-tabs {
  display: flex;
  align-items: stretch;
  gap: 2px;
  min-width: 0;
}

.emoji-pack-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0 7px;
  border: none;
  border-radius: 0;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 130ms ease, color 130ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-brand);
    font-weight: 600;

    &::before {
      content: '';
      position: absolute;
      top: -1px;
      left: 0;
      right: 0;
      height: 1.5px;
      background: var(--ds-brand);
    }
  }
}

.pack-btn-icon {
  width: 16px;
  height: 16px;
  object-fit: contain;
  display: block;
  flex-shrink: 0;
}

.emoji-dock-status {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  min-width: 0;
  padding-right: 2px;
}

.dock-hover-name {
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dock-hint {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
  opacity: 0.85;
}

@media (prefers-reduced-motion: reduce) {
  .emoji-trigger-btn,
  .emoji-tile-img,
  .emoji-recent-img {
    transition: none;
  }
}

:global(.ds-page-animations-off) {
  .emoji-trigger-btn,
  .emoji-tile-img,
  .emoji-recent-img {
    transition: none;
  }
}
</style>
