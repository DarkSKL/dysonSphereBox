<script setup lang="ts">
import {Check, ChevronRight, Search, Star} from '@lucide/vue'
import {computed, onMounted, ref} from 'vue'
import type {InputInst} from 'naive-ui'
import {useModelPicker} from '../../../composables/agent/useModelPicker'
import {effortLabel} from '../../../composables/agent/model-effort'

// =============== 模型选择面板 ===============
// 说明：搜索和折叠状态仅在面板内有效，选择和置顶交给共享仓库；思考等级采用滑动游标微动效。
const emit = defineEmits<{close: []}>()
const search = ref<InputInst>()
const {query, groups, pinned, current, effort, levels, switching, toggle, pin, choose} = useModelPicker()
const activeLevelIndex = computed(() => {
  const idx = levels.value.indexOf(effort.value)
  return idx >= 0 ? idx : 0
})
onMounted(() => search.value?.focus())
</script>

<template>
  <section class="picker" role="dialog" aria-label="选择模型" @keydown.esc.stop="emit('close')">
    <n-input ref="search" v-model:value="query" size="small" placeholder="搜索模型或厂商" clearable>
      <template #prefix><Search :size="14" /></template>
    </n-input>

    <!-- ~ 模型目录 -->
    <!-- * 说明：置顶和最近使用跨厂商展示，同名模型通过厂商区分。 -->
    <!-- * 交互：独立星标按钮触发轻弹跳反馈，分组箭头平滑旋转。 -->
    <div class="catalog">
      <p v-if="!groups.length" class="empty">{{ query.trim() ? '没有匹配的模型' : '请在 AI 设置中配置服务并获取模型列表' }}</p>
      <div v-for="group in groups" :key="group.key" class="group">
        <button class="heading" type="button" :aria-expanded="group.expanded" :disabled="!!query.trim()" @click="toggle(group.key)">
          <ChevronRight class="group-chev" :size="13" :class="{'is-expanded': group.expanded}" />{{ group.label }}
        </button>
        <template v-if="group.expanded">
          <div v-for="item in group.items" :key="item.id" class="row" :class="{selected: item.id === current?.id}">
            <button
              type="button"
              class="choice"
              :disabled="switching || item.disabled"
              :aria-pressed="item.id === current?.id"
              :title="item.disabled ? '请先登录 DysonSphereBox 账号' : item.label + ' / ' + item.name"
              @click="choose(item)"
            >
              <Check :size="14" :class="{invisible: item.id !== current?.id}" />
              <span class="truncate">{{ item.display }}</span>
              <small v-if="item.disabled">请先登录</small>
              <small v-if="item.builtin">Auto</small>
              <small v-if="item.profile.efforts?.[item.name]">{{ effortLabel(item.profile.efforts[item.name]) }}</small>
              <small v-if="group.key === 'recent' || group.key === 'pinned'">· {{ item.label }}</small>
            </button>
            <button
              type="button"
              class="pin"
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
    <!-- * 说明：固定展示当前模型的可选等级，账号模型由服务端自动选择。 -->
    <footer v-if="current">
      <div class="caption">
        <span>思考等级</span>
        <span v-if="current.builtin" class="mono">Auto</span>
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
          :disabled="switching"
          :aria-pressed="effort === level"
          @click="choose(current, level)"
        >
          {{ effortLabel(level) }}
        </button>
      </div>
    </footer>
  </section>
</template>

<style scoped lang="scss">
.picker {
  width: min(440px, calc(100vw - 32px));
  max-height: min(500px, 60vh);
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

.heading,
.choice,
.pin,
.row,
.caption {
  display: flex;
  align-items: center;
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
  width: 100%;
  padding: 5px 6px;
  gap: 4px;
  border: none;
  background: transparent;
  cursor: pointer;

  &:disabled {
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

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.selected {
    background: var(--ds-active-bg);
  }
}

.choice {
  flex: 1;
  min-width: 0;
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
    opacity: 0.6;
    cursor: not-allowed;
  }

  svg {
    color: var(--ds-brand);
  }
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

  &:active {
    transform: scale(0.9);
  }

  &:hover,
  &[aria-pressed='true'] {
    color: var(--ds-warning);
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

  &:hover,
  &[aria-pressed='true'] {
    color: var(--ds-brand);
    font-weight: 600;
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
