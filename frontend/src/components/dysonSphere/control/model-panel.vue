<script setup lang="ts">
import {Check, ChevronRight, RotateCw, Search, Star} from '@lucide/vue'
import {computed, onMounted, ref} from 'vue'
import type {InputInst} from 'naive-ui'
import {accountIsAuthenticated} from '../../../services/system/account'
import {useModelPicker} from '../../../composables/agent/useModelPicker'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {modelEffortLabel} from '../../../composables/agent/model-effort'
import {formatTokenCompact} from '../../../composables/agent/account-ai-format'
import ModelMultiplierBadge from './model-multiplier-badge.vue'

// =============== 模型选择面板 ===============
// 说明：搜索和折叠状态仅在面板内有效，选择和置顶交给共享仓库；DysonSphereBox 分组动态展示服务端开放模型、标签、倍率与余额摘要。
const emit = defineEmits<{close: []}>()
const search = ref<InputInst>()
const {query, groups, pinned, current, effort, levels, switching, toggle, pin, choose, refreshAccountCatalog} = useModelPicker()
const {accountModels, quota, accountAIEnabled, availableTokens, isExhaustedQuota, isLowQuota} = useAccountAIQuota()
const defaultEffort = computed(() => current.value?.profile.models?.find(model => model.id === current.value?.name)?.defaultEffort)

const activeLevelIndex = computed(() => {
  const idx = levels.value.indexOf(effort.value)
  return idx >= 0 ? idx : 0
})

const accountGroupSummary = computed(() => {
  if (!accountIsAuthenticated.value) return '未登录'
  if (accountModels.loading && !accountModels.loaded) return '同步中…'
  if (!accountAIEnabled.value) return '暂未开放'
  if (quota.loaded) {
    if (availableTokens.value <= 0) return '额度不足'
    return `余 ${formatTokenCompact(availableTokens.value)}`
  }
  return ''
})

const accountSummaryTone = computed(() => {
  if (!accountIsAuthenticated.value || !accountAIEnabled.value) return 'is-muted'
  if (isExhaustedQuota.value) return 'is-error'
  if (isLowQuota.value) return 'is-warning'
  return 'is-normal'
})

onMounted(() => {
  search.value?.focus()
  if (accountIsAuthenticated.value) {
    void refreshAccountCatalog(false)
  }
})
</script>

<template>
  <section class="picker" role="dialog" aria-label="选择模型" @keydown.esc.stop="emit('close')">
    <n-input ref="search" v-model:value="query" size="small" placeholder="搜索模型、标签或厂商" clearable>
      <template #prefix><Search :size="14" /></template>
    </n-input>

    <!-- ~ 模型目录 -->
    <!-- * 说明：置顶跨厂商展示；DysonSphereBox 分组呈现服务端开放多模型、短标签、非 1x 倍率及余额摘要。 -->
    <!-- * 交互：独立星标按钮触发轻弹跳反馈，分组箭头平滑旋转，支持手动刷新账号模型与余额；额度耗尽时官方模型置灰不可选。 -->
    <div class="catalog">
      <p v-if="!groups.length" class="empty">{{ query.trim() ? '没有匹配的模型' : '请在 AI 设置中配置服务并获取模型列表' }}</p>
      <div v-for="group in groups" :key="group.key" class="group">
        <div class="heading-bar">
          <button class="heading" type="button" :aria-expanded="group.expanded" :disabled="!!query.trim()" @click="toggle(group.key)">
            <ChevronRight class="group-chev" :size="13" :class="{'is-expanded': group.expanded}" />
            <span>{{ group.label }}</span>
          </button>
          <div v-if="group.builtin" class="heading-meta">
            <span v-if="accountGroupSummary" class="heading-quota type-display" :class="accountSummaryTone">
              {{ accountGroupSummary }}
            </span>
            <button
              v-if="accountIsAuthenticated"
              type="button"
              class="heading-refresh"
              :disabled="accountModels.loading || quota.loading"
              title="刷新账号模型与余额"
              aria-label="刷新账号模型与余额"
              @click.stop="refreshAccountCatalog(true)"
            >
              <RotateCw :size="12" :class="{'is-spinning': accountModels.loading || quota.loading}" />
            </button>
          </div>
        </div>

        <template v-if="group.expanded">
          <div
            v-for="item in group.items"
            :key="item.id"
            class="row"
            :class="{selected: item.id === current?.id, 'is-disabled': item.disabled}"
          >
            <button
              type="button"
              class="choice"
              :disabled="switching || item.disabled"
              :aria-pressed="item.id === current?.id"
              :title="item.disabled ? (item.disabledReason || '当前不可用') : [item.label, item.name, item.description].filter(Boolean).join(' / ')"
              @click="choose(item)"
            >
              <Check :size="14" class="choice-check" :class="{invisible: item.id !== current?.id}" />
              <span class="choice-body">
                <span class="choice-line">
                  <span class="choice-name truncate">{{ item.display }}</span>
                  <ModelMultiplierBadge
                    v-if="item.builtin"
                    :badge="item.badge"
                    :input-multiplier="item.inputMultiplier"
                    :output-multiplier="item.outputMultiplier"
                  />
                  <small v-if="item.disabled && item.disabledReason && (!group.builtin || item.legacyAccountFallback)">{{ item.disabledReason }}</small>
                  <small v-else-if="item.builtin && item.legacyAccountFallback">Auto</small>
                  <small v-if="item.profile.efforts?.[item.name]">{{ modelEffortLabel(item.profile.efforts[item.name]) }}</small>
                  <small v-if="group.key === 'recent' || group.key === 'pinned'">· {{ item.label }}</small>
                </span>
                <span v-if="item.description" class="choice-desc truncate">{{ item.description }}</span>
              </span>
            </button>
            <button
              type="button"
              class="pin"
              :disabled="item.disabled"
              :aria-pressed="pinned.includes(item.id)"
              :aria-label="(pinned.includes(item.id) ? '取消置顶 ' : '置顶 ') + item.name"
              @click="pin(item.id)"
            >
              <Star class="pin-star" :size="14" :fill="pinned.includes(item.id) ? 'currentColor' : 'none'" />
            </button>
          </div>
        </template>
      </div>
    </div>

    <!-- ~ 思考等级（物理滑动游标） -->
    <!-- * 说明：账号开放模型与第三方模型共用同一思考档位滑块；不支持思考时给出明确静态说明。 -->
    <footer v-if="current">
      <div class="caption">
        <span>思考等级</span>
        <span v-if="current.builtin && current.legacyAccountFallback" class="mono">Auto</span>
        <span v-else-if="!levels.length">当前模型不支持思考等级</span>
      </div>
      <div
        v-if="levels.length"
        class="levels"
        role="group"
        aria-label="思考等级"
        :style="{'--level-count': levels.length, '--level-index': activeLevelIndex}"
      >
        <span class="level-thumb" aria-hidden="true" />
        <button
          v-for="level in levels"
          :key="level"
          type="button"
          :disabled="switching || current.disabled"
          :aria-pressed="effort === level"
          @click="choose(current, level)"
        >
          {{ modelEffortLabel(level, defaultEffort) }}
        </button>
      </div>
    </footer>
  </section>
</template>

<style scoped lang="scss">
.picker {
  width: min(448px, calc(100vw - 32px));
  max-height: min(520px, 64vh);
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  font-size: 13px;
  color: var(--ds-text-primary);
  transform-origin: bottom left;
  animation: picker-in 160ms cubic-bezier(0.22, 1, 0.36, 1);
}

@keyframes picker-in {
  from {
    opacity: 0;
    transform: translateY(4px) scale(0.96);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

.picker > :deep(.n-input),
footer,
svg,
small {
  flex: none;
}

.catalog {
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.group + .group {
  margin-top: 6px;
}

.heading-bar,
.heading,
.heading-meta,
.choice,
.choice-line,
.pin,
.row,
.caption {
  display: flex;
  align-items: center;
}

.heading-bar {
  justify-content: space-between;
  gap: 6px;
}

.heading,
small,
.pin,
.caption,
.empty {
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.heading {
  flex: 1;
  min-width: 0;
  padding: 5px 6px;
  gap: 4px;
  border: none;
  background: transparent;
  cursor: pointer;

  &:disabled {
    cursor: default;
  }
}

.heading-meta {
  flex: none;
  gap: 5px;
  padding-right: 4px;
}

.heading-quota {
  padding: 1px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  font-size: 11px;
  font-weight: 600;
  color: var(--ds-text-secondary);

  &.is-warning {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-error {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-muted {
    color: var(--ds-text-muted);
  }
}

.heading-refresh {
  display: inline-grid;
  place-items: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:enabled {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.45;
    cursor: default;
  }
}

.group-chev {
  transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-expanded {
    transform: rotate(90deg);
  }
}

.empty {
  padding: 24px 8px;
  text-align: center;
}

.row {
  border-radius: 4px;
  transition: background-color 120ms ease-out;

  &:not(.is-disabled):hover {
    background: var(--ds-hover-bg);
  }

  &.selected {
    background: var(--ds-active-bg);
  }

  &.is-disabled {
    color: var(--ds-text-disabled);

    &.selected {
      background: transparent;
    }
  }
}

.choice {
  flex: 1;
  min-width: 0;
  align-items: flex-start;
  gap: 7px;
  padding: 7px 8px;
  border: none;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
  transition: transform 100ms ease-out;

  &:active:enabled {
    transform: scale(0.985);
  }

  &:disabled {
    opacity: 0.45;
    filter: grayscale(1);
    cursor: not-allowed;
  }

  .choice-check {
    margin-top: 2px;
    color: var(--ds-brand);
  }
}

.choice-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.choice-line {
  min-width: 0;
  gap: 6px;
}

.choice-name {
  min-width: 0;
  font-weight: 500;
}

.choice-desc {
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.35;
}

.pin {
  justify-content: center;
  width: 32px;
  height: 32px;
  border: none;
  border-radius: 4px;
  background: transparent;
  cursor: pointer;
  transition: color 130ms ease-out, transform 100ms ease-out;

  &:active:enabled {
    transform: scale(0.9);
  }

  &:hover:enabled,
  &[aria-pressed='true']:enabled {
    color: var(--ds-warning);
  }

  &:disabled {
    opacity: 0.4;
    filter: grayscale(1);
    cursor: not-allowed;
  }

  &[aria-pressed='true'] .pin-star {
    animation: star-pop 240ms cubic-bezier(0.18, 0.92, 0.24, 1);
  }
}

@keyframes star-pop {
  0% {
    transform: scale(0.72) rotate(-20deg);
  }
  58% {
    transform: scale(1.22) rotate(8deg);
  }
  100% {
    transform: scale(1) rotate(0);
  }
}

.is-spinning {
  animation: spin 0.9s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(1turn);
  }
}

footer {
  padding-top: 9px;
  border-top: 1px solid var(--ds-border-subtle);
}

.caption {
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}

.mono {
  font-family: var(--ds-font-mono);
}

.levels {
  position: relative;
  display: grid;
  grid-template-columns: repeat(var(--level-count, 4), minmax(0, 1fr));
  padding: 3px;
  margin-top: 7px;
  border-radius: 4px;
  background: var(--ds-hover-bg);
}

.level-thumb {
  position: absolute;
  top: 3px;
  bottom: 3px;
  left: 3px;
  width: calc((100% - 6px) / var(--level-count, 4));
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  border: 1px solid var(--ds-border-default);
  transform: translateX(calc(var(--level-index, 0) * 100%));
  transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1);
  pointer-events: none;
}

.levels button {
  position: relative;
  z-index: 1;
  border: none;
  border-radius: 3px;
  background: transparent;
  padding: 5px 0;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: color 140ms ease-out;

  &:hover:enabled,
  &[aria-pressed='true']:enabled {
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

:global(.ds-page-animations-off) .picker,
:global(.ds-page-animations-off) .picker * {
  animation: none !important;
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .picker,
  .picker * {
    animation: none !important;
    transition: none !important;
  }
}
</style>
