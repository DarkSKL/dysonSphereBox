<script setup lang="ts">
import {Check, ChevronDown, ChevronLeft, ChevronRight, Copy, Download} from '@lucide/vue'
import {computed, onBeforeUnmount, ref} from 'vue'
import type {SearchHit, SearchPlan, ProfileDTO} from '../../../types/seed'
import {formatSeed} from '../../../services/dysonSphere/seed-presentation'

// =============== 实时命中种子流条 ===============
// 说明：浮驻在三维星图视口底部中央，顶部嵌有 1.5px 扫描进度细线；支持边扫描边切入星图预览与平滑折叠。
// 边界：不持有搜索任务或翻页状态，全部通过 props/emit 与 useSeedScanner 联动。
const props = withDefaults(defineProps<{
  profile: ProfileDTO | undefined
  pageSize: number
  rows: readonly SearchHit[]
  page: number
  running: boolean
  done: boolean
  isLegacy: boolean
  activeSeed: number | null
  viewerBusy: boolean
  exporting: boolean
  galaxyMode: boolean
  progress?: number
}>(), {
  progress: 0,
})

const emit = defineEmits<{
  (event: 'open', hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void
  (event: 'copy', seed: number): void
  (event: 'update:page', page: number): void
  (event: 'export'): void
}>()

const collapsed = ref(false)
const copiedSeed = ref<number | null>(null)
let copyTimer: number | null = null

const totalHits = computed(() => props.profile?.totalHits ?? 0)
const totalPages = computed(() => Math.max(1, Math.ceil(totalHits.value / props.pageSize)))
const clampedProgress = computed(() => Math.min(1, Math.max(0, props.progress)))
const statusLabel = computed(() => {
  if (!props.profile) return '未开始'
  if (props.running) return '扫描中'
  if (props.done) return '已完成'
  if (props.profile.cancelled) return '已取消'
  return '已暂停'
})

function handleCopy(seed: number): void {
  emit('copy', seed)
  copiedSeed.value = seed
  if (copyTimer !== null) window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copiedSeed.value = null
    copyTimer = null
  }, 1100)
}

onBeforeUnmount(() => {
  if (copyTimer !== null) window.clearTimeout(copyTimer)
})
</script>

<template>
  <!-- ~ 命中种子浮带 -->
  <!-- * 说明：展示当前档案的扫描状态、命中数、翻页和种子快选列表；顶边带硬件加速扫描进度细线 -->
  <!-- * 交互：点击任意种子立即切入三维星图；支持一键复制回执、批量导出与平滑折叠 -->
  <!-- * 依赖：SeedProfile、分页命中 rows、扫描进度与导出状态 -->
  <!-- * 边界：无档案时自动隐藏，不占用星图视口 -->
  <section v-if="props.profile" class="hit-ribbon" :class="{'is-collapsed': collapsed}" aria-label="命中种子结果">
    <!-- 顶部 1.5px 扫描进度细线（transform: scaleX 硬件加速） -->
    <div v-if="props.running || clampedProgress > 0" class="ribbon-progress-rail" aria-hidden="true">
      <span
        class="ribbon-progress-fill"
        :class="{'is-done': props.done, 'is-running': props.running}"
        :style="{transform: `scaleX(${clampedProgress})`}"
      />
    </div>

    <header class="ribbon-head">
      <div class="ribbon-status">
        <span class="status-badge" :class="{'is-running': props.running, 'is-done': props.done}">
          <span v-if="props.running" class="status-pulse" aria-hidden="true" />
          {{ statusLabel }}
        </span>
        <strong class="profile-name" :title="props.profile.name">{{ props.profile.name }}</strong>
        <span class="hit-count type-mono">{{ totalHits.toLocaleString() }} 命中</span>
      </div>

      <div class="ribbon-controls">
        <div v-if="totalPages > 1 && !collapsed" class="pager">
          <button
            type="button"
            class="mini-btn"
            :disabled="props.page <= 1"
            aria-label="上一页命中"
            @click="emit('update:page', props.page - 1)"
          >
            <ChevronLeft :size="13" />
          </button>
          <span class="type-mono">{{ props.page }} / {{ totalPages }}</span>
          <button
            type="button"
            class="mini-btn"
            :disabled="props.page >= totalPages"
            aria-label="下一页命中"
            @click="emit('update:page', props.page + 1)"
          >
            <ChevronRight :size="13" />
          </button>
        </div>

        <button
          v-if="totalHits > 0"
          type="button"
          class="text-btn"
          :disabled="props.exporting"
          @click="emit('export')"
        >
          <Download :size="12" />
          <span>{{ props.exporting ? '导出中…' : '导出' }}</span>
        </button>

        <button
          type="button"
          class="mini-btn"
          :aria-label="collapsed ? '展开命中列表' : '折叠命中列表'"
          :title="collapsed ? '展开命中列表' : '折叠命中列表'"
          @click="collapsed = !collapsed"
        >
          <ChevronDown :size="13" class="collapse-chevron" :class="{'is-flipped': collapsed}" />
        </button>
      </div>
    </header>

    <div class="ribbon-collapse-wrap" :class="{'is-collapsed': collapsed}">
      <div class="ribbon-body">
        <div v-if="props.rows.length" class="seed-strip">
          <div
            v-for="hit in props.rows"
            :key="hit.seed"
            class="seed-cell"
            :class="{'is-current': props.activeSeed === hit.seed}"
          >
            <button
              type="button"
              class="seed-open-btn"
              :disabled="props.viewerBusy"
              :aria-label="`在三维星图查看种子 ${formatSeed(hit.seed)}`"
              @click="emit('open', hit, props.profile.plan, !props.isLegacy)"
            >
              <strong class="type-mono">{{ formatSeed(hit.seed) }}</strong>
              <span v-if="!props.galaxyMode" :title="`命中恒星 #${hit.indexes.map((i) => i + 1).join('、#')}`">
                {{ hit.indexes.length }} 星
              </span>
            </button>
            <button
              type="button"
              class="seed-copy-btn"
              :class="{'is-copied': copiedSeed === hit.seed}"
              :aria-label="`复制种子 ${formatSeed(hit.seed)}`"
              :title="copiedSeed === hit.seed ? '已复制' : '复制种子'"
              @click="handleCopy(hit.seed)"
            >
              <Check v-if="copiedSeed === hit.seed" :size="11" />
              <Copy v-else :size="11" />
            </button>
          </div>
        </div>
        <p v-else class="empty-strip">
          {{ props.done ? '当前扫描区间没有符合条件的种子，可调整规则后重新搜索。' : props.running ? '正在本地并发检索，命中结果将实时出现在这里…' : '暂无命中记录。' }}
        </p>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.hit-ribbon {
  --seed-ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  position: relative;
  width: 100%;
  max-width: 660px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-bg-panel) 95%, transparent);
  backdrop-filter: blur(6px);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.04);
  color: var(--ds-text-primary);
  overflow: hidden;
  opacity: 1;
  transform: translateY(0);
  transition:
    opacity 200ms var(--seed-ease-out),
    transform 200ms var(--seed-ease-out);

  @starting-style {
    opacity: 0;
    transform: translateY(8px);
  }
}

.ribbon-progress-rail {
  position: absolute;
  top: 0;
  right: 0;
  left: 0;
  height: 2px;
  background: color-mix(in srgb, var(--ds-border-subtle) 65%, transparent);
  overflow: hidden;
  pointer-events: none;
}

.ribbon-progress-fill {
  display: block;
  width: 100%;
  height: 100%;
  background: var(--ds-brand);
  transform-origin: left center;
  transition: transform 240ms linear;

  &.is-done {
    background: var(--ds-success);
  }
}

.ribbon-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: border-color 140ms ease;

  .is-collapsed & {
    border-bottom-color: transparent;
  }
}

.ribbon-status {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
  font-size: 11.5px;
}

.status-badge {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 5px;
  padding: 1px 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  color: var(--ds-text-secondary);
  font-size: 10px;

  &.is-running {
    border-color: color-mix(in srgb, var(--ds-brand) 45%, transparent);
    background: color-mix(in srgb, var(--ds-brand) 12%, transparent);
    color: var(--ds-brand);
  }

  &.is-done {
    border-color: var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }
}

.status-pulse {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  animation: ribbon-dot-pulse 1.2s ease-in-out infinite alternate;
}

@keyframes ribbon-dot-pulse {
  from { opacity: 0.35; }
  to { opacity: 1; }
}

.profile-name {
  min-width: 0;
  overflow: hidden;
  font-size: 11.5px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hit-count {
  flex: 0 0 auto;
  color: var(--ds-text-muted);
  font-size: 11px;
}

.ribbon-controls {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 6px;
}

.pager {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ds-text-secondary);
  font-size: 10.5px;
}

.mini-btn,
.text-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 22px;
  padding: 0 5px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11px;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease;

  &:active:not(:disabled) {
    transform: scale(0.94);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

.collapse-chevron {
  transition: transform 180ms var(--seed-ease-out);

  &.is-flipped {
    transform: rotate(180deg);
  }
}

.ribbon-collapse-wrap {
  display: grid;
  grid-template-rows: 1fr;
  opacity: 1;
  transition:
    grid-template-rows 190ms var(--seed-ease-out),
    opacity 150ms ease;

  &.is-collapsed {
    grid-template-rows: 0fr;
    opacity: 0;
  }
}

.ribbon-body {
  min-height: 0;
  overflow: hidden;
}

.seed-strip {
  display: flex;
  gap: 6px;
  overflow-x: auto;
  padding: 7px 10px 8px;
}

.seed-cell {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    background-color 140ms ease;

  &:active {
    transform: scale(0.97);
  }

  &.is-current {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
  }
}

.seed-open-btn {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  padding: 4px 6px 4px 8px;
  border: 0;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;

  strong {
    font-size: 11.5px;
    font-weight: 600;
  }

  span {
    color: var(--ds-text-muted);
    font-size: 10px;
  }

  &:disabled {
    cursor: wait;
  }
}

.seed-copy-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 24px;
  border: 0;
  border-left: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease;

  &.is-copied {
    color: var(--ds-success);
  }
}

.empty-strip {
  margin: 0;
  padding: 7px 10px 8px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.5;
}

@media (hover: hover) and (pointer: fine) {
  .mini-btn:hover:not(:disabled),
  .text-btn:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
  .seed-cell:hover {
    border-color: var(--ds-border-default);
  }
  .seed-copy-btn:hover {
    color: var(--ds-brand);
  }
}

.ds-page-animations-off {
  .hit-ribbon,
  .ribbon-progress-fill,
  .ribbon-collapse-wrap,
  .collapse-chevron,
  .mini-btn,
  .text-btn,
  .seed-cell {
    transition: none;
  }
  .status-pulse {
    animation: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .hit-ribbon {
    transition: opacity 150ms ease;
    @starting-style {
      opacity: 0;
      transform: none;
    }
  }
  .status-pulse {
    animation: none;
  }
  .mini-btn:active:not(:disabled),
  .text-btn:active:not(:disabled),
  .seed-cell:active {
    transform: none;
  }
}
</style>
