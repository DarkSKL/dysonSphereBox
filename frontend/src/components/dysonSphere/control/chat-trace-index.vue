<script setup lang="ts">
import {computed, nextTick, ref, watch} from 'vue'
import {Search, X} from '@lucide/vue'

// =============== 聊天内溯源摘要类型 ===============
// 说明：由对话页从当前会话轮次派生，只携带定位与轻量筛选所需文本，避免在索引组件内重复解析消息。
export interface TraceTurnSummary {
  id: string
  index: number
  title: string
  deliverableLabel: string
  hasDeliverable: boolean
  hasError: boolean
  searchText: string
}

const props = defineProps<{
  items: TraceTurnSummary[]
  selectedId: string
  open: boolean
  narrow: boolean
}>()

const emit = defineEmits<{
  select: [id: string]
  close: []
}>()

// =============== 会话内轻量筛选 ===============
// 说明：右侧按需展开时共用同一处搜索框与“全部 / 关键产物”二段切换，零额外顶栏堆叠。
const query = ref('')
const filter = ref<'all' | 'key'>('all')
const searchEl = ref<HTMLInputElement>()

const hasAnyKey = computed(() => props.items.some(item => item.hasDeliverable || item.hasError))

const filtered = computed(() => {
  const term = query.value.trim().toLowerCase()
  return props.items.filter(item => {
    if (filter.value === 'key' && !item.hasDeliverable && !item.hasError) return false
    if (!term) return true
    return item.searchText.includes(term)
  })
})

watch(() => props.open, async visible => {
  if (!visible) {
    query.value = ''
    filter.value = 'all'
    return
  }
  await nextTick()
  searchEl.value?.focus({preventScroll: true})
})
</script>

<template>
  <!-- ~ 右缘零占宽轨道刻度尺 -->
  <!-- * 说明：溯源栏收起且轮次 >= 2 时静默贴靠右缘；含关键产物或报错的轮次以微色线标识 -->
  <!-- * 交互：悬停相邻刻度轻柔舒展并弹出单行标题浮标，点击平滑滚动定位并移动唯一悬浮球 -->
  <!-- * 边界：窄屏且宽度不足时自动隐藏，避免挤压正文滚动条 -->
  <nav v-if="!open && items.length >= 2" class="edge-ticks" aria-label="对话进度刻度">
    <button
      v-for="item in items"
      :key="item.id"
      type="button"
      class="tick-item"
      :class="{
        'is-key': item.hasDeliverable,
        'is-err': item.hasError,
        'is-cur': item.id === selectedId,
      }"
      :aria-label="`跳至第 ${item.index + 1} 轮：${item.title}`"
      :aria-current="item.id === selectedId ? 'true' : undefined"
      @click="emit('select', item.id)"
    >
      <span class="tick-bar" aria-hidden="true" />
      <span class="tick-tip" aria-hidden="true">
        {{ item.deliverableLabel ? `${item.deliverableLabel} · ${item.title}` : item.title }}
      </span>
    </button>
  </nav>

  <!-- ~ 极简右侧溯源索引（宽屏平滑展开） -->
  <!-- * 说明：每轮仅占单行标题 + 微点，不堆叠时间戳与多层边框；顶部内置搜索与全部/关键产物切换 -->
  <aside v-if="!narrow" class="trace-panel" :class="{'is-open': open}" :aria-hidden="!open" aria-label="聊天内溯源">
    <div class="trace-inner">
      <div class="trace-head">
        <strong>本对话溯源</strong>
        <button type="button" class="close-btn" title="收起溯源" aria-label="收起溯源" @click="emit('close')">
          <X :size="15" />
        </button>
      </div>

      <div class="trace-search">
        <Search class="search-ico" :size="13" aria-hidden="true" />
        <input
          ref="searchEl"
          v-model="query"
          type="text"
          placeholder="检索本对话…"
          aria-label="检索本对话"
          @keydown.esc.stop="emit('close')"
        />
        <button v-if="query" type="button" class="clear-btn" aria-label="清空检索" @click="query = ''">
          <X :size="12" />
        </button>
      </div>

      <div v-if="hasAnyKey" class="trace-seg" role="tablist" aria-label="溯源筛选">
        <span class="seg-thumb" :class="{'is-right': filter === 'key'}" aria-hidden="true" />
        <button type="button" role="tab" :aria-selected="filter === 'all'" :class="{'is-on': filter === 'all'}" @click="filter = 'all'">全部</button>
        <button type="button" role="tab" :aria-selected="filter === 'key'" :class="{'is-on': filter === 'key'}" @click="filter = 'key'">关键产物</button>
      </div>

      <div class="trace-list">
        <button
          v-for="item in filtered"
          :key="item.id"
          type="button"
          class="trace-row"
          :class="{
            'is-key': item.hasDeliverable,
            'is-err': item.hasError,
            'is-cur': item.id === selectedId,
          }"
          :title="item.title"
          @click="emit('select', item.id)"
        >
          <span class="row-dot" aria-hidden="true" />
          <span class="row-text">{{ filter === 'key' && item.deliverableLabel ? item.deliverableLabel : item.title }}</span>
        </button>
        <p v-if="!filtered.length" class="trace-empty">没有匹配的对话轮次</p>
      </div>
    </div>
  </aside>

  <!-- ~ 窄屏溯源抽屉 -->
  <n-drawer v-else :show="open" placement="right" :width="236" :auto-focus="false" :block-scroll="false" @update:show="value => !value && emit('close')">
    <div class="trace-inner is-drawer">
      <div class="trace-head">
        <strong>本对话溯源</strong>
        <button type="button" class="close-btn" title="收起溯源" aria-label="收起溯源" @click="emit('close')">
          <X :size="15" />
        </button>
      </div>
      <div class="trace-search">
        <Search class="search-ico" :size="13" aria-hidden="true" />
        <input v-model="query" type="text" placeholder="检索本对话…" aria-label="检索本对话" />
      </div>
      <div v-if="hasAnyKey" class="trace-seg" role="tablist" aria-label="溯源筛选">
        <span class="seg-thumb" :class="{'is-right': filter === 'key'}" aria-hidden="true" />
        <button type="button" role="tab" :aria-selected="filter === 'all'" :class="{'is-on': filter === 'all'}" @click="filter = 'all'">全部</button>
        <button type="button" role="tab" :aria-selected="filter === 'key'" :class="{'is-on': filter === 'key'}" @click="filter = 'key'">关键产物</button>
      </div>
      <div class="trace-list">
        <button
          v-for="item in filtered"
          :key="item.id"
          type="button"
          class="trace-row"
          :class="{
            'is-key': item.hasDeliverable,
            'is-err': item.hasError,
            'is-cur': item.id === selectedId,
          }"
          @click="emit('select', item.id); emit('close')"
        >
          <span class="row-dot" aria-hidden="true" />
          <span class="row-text">{{ filter === 'key' && item.deliverableLabel ? item.deliverableLabel : item.title }}</span>
        </button>
        <p v-if="!filtered.length" class="trace-empty">没有匹配的对话轮次</p>
      </div>
    </div>
  </n-drawer>
</template>

<style scoped lang="scss">
// =============== 右缘零占宽刻度尺 ===============
.edge-ticks {
  position: absolute;
  top: 16px;
  right: 12px;
  bottom: 16px;
  z-index: 6;
  width: 22px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: flex-end;
  gap: 8px;
  pointer-events: none;
}

.tick-item {
  position: relative;
  width: 22px;
  height: 16px;
  padding: 0;
  border: none;
  background: transparent;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  cursor: pointer;
  pointer-events: auto;
}

.tick-bar {
  width: 6px;
  height: 2px;
  border-radius: 1px;
  background: var(--ds-text-muted);
  opacity: 0.42;
  transition: width 160ms cubic-bezier(0.22, 1, 0.36, 1), height 160ms ease-out, opacity 140ms ease-out, background-color 140ms ease-out;
}

.tick-item.is-key .tick-bar {
  width: 9px;
  opacity: 0.85;
  background: var(--ds-warning);
}

.tick-item.is-err .tick-bar {
  width: 9px;
  opacity: 0.9;
  background: var(--ds-error);
}

.tick-item.is-cur .tick-bar {
  width: 15px;
  height: 2px;
  opacity: 1;
  background: var(--ds-brand);
}

.tick-item:hover .tick-bar,
.tick-item:focus-visible .tick-bar {
  width: 18px;
  height: 2.5px;
  opacity: 1;
  background: var(--ds-brand);
}

// 邻近刻度微舒展，强化轨道指向感
.tick-item:hover + .tick-item .tick-bar,
.tick-item:has(+ .tick-item:hover) .tick-bar {
  width: 11px;
  opacity: 0.78;
}

.tick-tip {
  position: absolute;
  right: 26px;
  top: 50%;
  max-width: 220px;
  padding: 5px 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  box-shadow: 0 8px 20px -12px rgb(0 0 0 / 0.28);
  opacity: 0;
  pointer-events: none;
  transform: translate3d(5px, -50%, 0) scale(0.96);
  transform-origin: right center;
  transition: opacity 140ms ease-out, transform 160ms cubic-bezier(0.22, 1, 0.36, 1);
}

.tick-item:hover .tick-tip,
.tick-item:focus-visible .tick-tip {
  opacity: 1;
  transform: translate3d(0, -50%, 0) scale(1);
}

@container (max-width: 640px) {
  .edge-ticks {
    display: none;
  }
}

// =============== 右侧按需溯源索引栏 ===============
.trace-panel {
  --trace-width: 206px;
  flex: 0 0 auto;
  width: 0;
  opacity: 0;
  overflow: hidden;
  border-left: 0 solid var(--ds-border-subtle);
  background: var(--ds-bg-sidebar);
  transition: width 240ms cubic-bezier(0.22, 1, 0.36, 1), border-left-width 240ms ease-out, opacity 180ms ease-out;
}

.trace-panel.is-open {
  width: var(--trace-width);
  border-left-width: 1px;
  opacity: 1;
}

.trace-inner {
  width: var(--trace-width);
  height: 100%;
  padding: 12px 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  color: var(--ds-text-primary);
}

@container (min-width: 1200px) {
  .trace-panel {
    --trace-width: 248px;
  }
}

.trace-inner.is-drawer {
  width: 100%;
  background: var(--ds-bg-panel);
}

.trace-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 2px 4px;
  font-size: 12.5px;
}

.close-btn {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease-out, color 140ms ease-out, transform 110ms ease-out;

  &:hover {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
  }

  &:active {
    transform: scale(0.94);
  }
}

.trace-search {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  transition: border-color 150ms ease-out;

  &:focus-within {
    border-color: var(--ds-border-strong);
  }

  input {
    flex: 1;
    min-width: 0;
    border: none;
    outline: none;
    background: transparent;
    color: var(--ds-text-primary);
    font-size: 12px;
    font-family: inherit;
  }

  input::placeholder {
    color: var(--ds-text-muted);
  }
}

.search-ico {
  flex: none;
  color: var(--ds-text-muted);
}

.clear-btn {
  display: grid;
  place-items: center;
  width: 18px;
  height: 18px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.trace-seg {
  position: relative;
  display: grid;
  grid-template-columns: 1fr 1fr;
  padding: 2px;
  border-radius: 4px;
  background: var(--ds-hover-bg);
}

.seg-thumb {
  position: absolute;
  top: 2px;
  bottom: 2px;
  left: 2px;
  width: calc(50% - 2px);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  border: 1px solid var(--ds-border-subtle);
  transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1);
  pointer-events: none;
}

.seg-thumb.is-right {
  transform: translateX(100%);
}

.trace-seg button {
  position: relative;
  z-index: 1;
  border: none;
  background: transparent;
  padding: 4px 0;
  font-size: 11.5px;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: color 140ms ease-out;

  &.is-on {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.trace-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.trace-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 8px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  transition: background-color 130ms ease-out, color 130ms ease-out, transform 100ms ease-out;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:active {
    transform: scale(0.98);
  }

  &.is-cur {
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.row-dot {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ds-border-strong);
}

.trace-row.is-key .row-dot {
  background: var(--ds-warning);
}

.trace-row.is-err .row-dot {
  background: var(--ds-error);
}

.trace-row.is-cur .row-dot {
  background: var(--ds-brand);
}

.row-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.trace-empty {
  margin: 22px 0 0;
  text-align: center;
  font-size: 12px;
  color: var(--ds-text-muted);
}

:global(.ds-page-animations-off) .trace-panel,
:global(.ds-page-animations-off) .seg-thumb,
:global(.ds-page-animations-off) .tick-bar,
:global(.ds-page-animations-off) .tick-tip {
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .trace-panel,
  .seg-thumb,
  .tick-bar,
  .tick-tip {
    transition: none !important;
  }
}
</style>
