<script setup lang="ts">
import {computed} from 'vue'
import {ChevronDown, Trash2} from '@lucide/vue'
import type {AgentModelOption} from '../../../services/agent'
import {effortLabel} from '../../../composables/agent/model-effort'

// =============== 单个模型与思考档位 ===============
// 说明：只修改提供商草稿，关闭思考开关后不发送任何等级。
const props = defineProps<{item: AgentModelOption; expanded: boolean}>()
const emit = defineEmits<{toggle: []; remove: []}>()
const keys = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const available = computed(() => keys.filter(k => !Object.hasOwn(props.item.levels, k)))
function rename(from: string, to: string) {
  props.item.levels = Object.fromEntries(Object.entries(props.item.levels).map(([k, v]) =>
    k === from ? [to, v === from ? to : v] : [k, v]))
}
function add() {
  const key = available.value[0]
  if (key) props.item.levels[key] = key
}
</script>

<template>
  <div class="option">
    <div class="line">
      <button v-if="!expanded" type="button" class="summary" @click="emit('toggle')">
        <span>{{ item.id || '新模型' }}</span><small>{{ item.label }}</small>
      </button>
      <template v-else>
        <n-input v-model:value="item.id" placeholder="模型 ID" />
        <n-input v-model:value="item.label" placeholder="显示名称（选填）" />
      </template>
      <button type="button" :aria-expanded="expanded" aria-label="展开或收起模型" @click="emit('toggle')"><ChevronDown :size="16" :class="{'rotate-180': expanded}" /></button>
      <button type="button" aria-label="移除模型" @click="emit('remove')"><Trash2 :size="15" /></button>
    </div>
    <!-- ~ 档位映射：仅启用的档位进入主控，至少保留一档。 -->
    <template v-if="expanded">
      <div class="line justify-between">思考等级
        <n-switch :value="!!Object.keys(item.levels).length" @update:value="on => item.levels = on ? {low: 'low', medium: 'medium', high: 'high'} : {}" />
      </div>
      <template v-if="Object.keys(item.levels).length">
        <div class="line"><small class="flex-1">档位</small><small class="flex-1">API 参数值</small></div>
        <div v-for="(_, key) in item.levels" :key="key" class="line">
          <n-select :value="key" :options="keys.map(k => ({value:k, label:effortLabel(k), disabled:k !== key && !available.includes(k)}))"
            @update:value="value => rename(String(key), value)" />
          <n-input v-model:value="item.levels[key]" placeholder="API 参数值" />
          <button type="button" aria-label="删除档位" :disabled="Object.keys(item.levels).length === 1" @click="delete item.levels[key]"><Trash2 :size="15" /></button>
        </div>
        <n-button v-if="available.length" text @click="add">＋ 添加档位</n-button>
      </template>
    </template>
  </div>
</template>

<style scoped>
.option { border: 1px solid var(--ds-border-default); border-radius: 6px; padding: 10px 12px; margin: 8px 0; }
.line, .summary { display: flex; align-items: center; gap: 10px; }
.line + * { margin-top: 10px; }
.summary { flex: 1; min-width: 0; text-align: left; flex-wrap: wrap; overflow-wrap: anywhere; }
small { color: var(--ds-text-secondary); font-size: 12px; }
button:disabled { opacity: .35; }
button:hover:enabled { color: var(--ds-brand); }
</style>
