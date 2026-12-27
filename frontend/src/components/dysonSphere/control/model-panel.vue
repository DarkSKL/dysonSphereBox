<script setup lang="ts">
import {Check, ChevronRight, Search, Star} from '@lucide/vue'
import {onMounted, ref} from 'vue'
import type {InputInst} from 'naive-ui'
import {useModelPicker} from '../../../composables/agent/useModelPicker'
import {effortLabel} from '../../../composables/agent/model-effort'

// =============== 模型选择面板 ===============
// 说明：搜索和折叠状态仅在面板内有效，选择和置顶交给共享仓库。
const emit = defineEmits<{close: []}>()
const search = ref<InputInst>()
const {query, groups, pinned, current, effort, levels, switching, toggle, pin, choose} = useModelPicker()
onMounted(() => search.value?.focus())
</script>

<template>
  <section class="picker" role="dialog" aria-label="选择模型" @keydown.esc.stop="emit('close')">
    <n-input ref="search" v-model:value="query" placeholder="搜索模型或厂商" clearable>
      <template #prefix><Search :size="15" /></template>
    </n-input>

    <!-- ~ 模型目录 -->
    <!-- * 说明：置顶和最近使用跨厂商展示，同名模型通过厂商区分。 -->
    <!-- * 交互：独立星标按钮不会切换模型，搜索时展开命中分组。 -->
    <!-- * 依赖：已保存厂商与本地模型目录；没有目录时提示前往设置。 -->
    <div class="catalog">
      <p v-if="!groups.length" class="empty">{{ query.trim() ? '没有匹配的模型' : '请在 AI 设置中配置服务并获取模型列表' }}</p>
      <div v-for="group in groups" :key="group.key" class="group">
        <button class="heading" type="button" :aria-expanded="group.expanded" :disabled="!!query.trim()" @click="toggle(group.key)">
          <ChevronRight :size="13" :class="{'rotate-90': group.expanded}" />{{ group.label }}
        </button>
        <template v-if="group.expanded">
          <div v-for="item in group.items" :key="item.id" class="row" :class="{selected: item.id === current?.id}">
            <button type="button" class="choice" :disabled="switching || item.disabled" :aria-pressed="item.id === current?.id"
              :title="item.disabled ? '请先登录 DysonSphereBox 账号' : item.label + ' / ' + item.name" @click="choose(item)">
              <Check :size="15" :class="{invisible: item.id !== current?.id}" />
              <span class="truncate">{{ item.display }}</span>
              <small v-if="item.disabled">请先登录</small>
              <small v-if="item.builtin">Auto</small>
              <small v-if="item.profile.efforts?.[item.name]">{{ effortLabel(item.profile.efforts[item.name]) }}</small>
              <small v-if="group.key === 'recent' || group.key === 'pinned'">· {{ item.label }}</small>
            </button>
            <button type="button" class="pin" :aria-pressed="pinned.includes(item.id)"
              :aria-label="(pinned.includes(item.id) ? '取消置顶 ' : '置顶 ') + item.name" @click="pin(item.id)">
              <Star :size="15" :fill="pinned.includes(item.id) ? 'currentColor' : 'none'" />
            </button>
          </div>
        </template>
      </div>
    </div>

    <!-- ~ 思考等级 -->
    <!-- * 说明：固定展示当前模型的可选等级，账号模型由服务端自动选择。 -->
    <!-- * 边界：默认不添加请求字段，切换期间禁止重复提交。 -->
    <footer v-if="current">
      <div class="caption">
        <span>思考等级</span>
        <span v-if="current.builtin">Auto</span>
        <span v-else-if="!levels.length">当前模型不支持思考等级</span>
      </div>
      <div v-if="levels.length" class="levels" role="group" aria-label="思考等级">
        <button v-for="level in levels" :key="level" type="button" :disabled="switching"
          :aria-pressed="effort === level" @click="choose(current, level)">{{ effortLabel(level) }}</button>
      </div>
    </footer>
  </section>
</template>

<style scoped lang="scss">
.picker {
  width: min(460px, calc(100vw - 32px));
  max-height: min(520px, 60vh);
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  font-size: 13px;
  color: var(--ds-text-primary);
}
.picker > :deep(.n-input), footer, svg, small { flex: none; }
.catalog { min-height: 0; overflow-y: auto; overscroll-behavior: contain; }
.group + .group { margin-top: 6px; }
.heading, .choice, .pin, .row, .caption, .levels { display: flex; align-items: center; }
.heading, small, .pin, .caption, .empty { font-size: 12px; color: var(--ds-text-secondary); }
.heading { width: 100%; padding: 6px; gap: 4px; }
.heading:disabled { cursor: default; }
.empty { padding: 24px 8px; text-align: center; }
.row, .levels, .levels button { border-radius: 5px; }
.row:hover, .levels { background: var(--ds-hover-bg); }
.row.selected, .levels button[aria-pressed=true] { background: var(--ds-active-bg); }
.choice:disabled { opacity: .6; cursor: not-allowed; }
.choice { flex: 1; min-width: 0; gap: 7px; padding: 8px; text-align: left; }
.pin { justify-content: center; width: 34px; height: 34px; }
.pin[aria-pressed=true], .pin:hover, .caption button, .choice svg { color: var(--ds-brand); }
footer { padding-top: 9px; border-top: 1px solid var(--ds-border-subtle); }
.caption { justify-content: space-between; gap: 6px; flex-wrap: wrap; }
.levels { padding: 3px; margin-top: 7px; flex-wrap: wrap; }
.levels button { flex: 1 0 38px; padding: 5px 0; }
.levels button:hover, .levels button[aria-pressed=true] { color: var(--ds-brand); font-weight: 600; }
</style>
