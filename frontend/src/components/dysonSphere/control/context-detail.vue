<script setup lang="ts">
import {computed, ref} from 'vue'
import type {ContextEntry} from '../../../services/agent-context'

// =============== 当前版本的可编辑正文 ===============
// 来源与验证信息只读。写操作只附带后端给出的版本，编辑不能修改证据。
const props = defineProps<{entry: ContextEntry; enabled: boolean; busy: boolean; status?: string}>()
const emit = defineEmits<{back: []; change: [operation: string, body: string]}>()
const draft = ref(props.entry.body)
const editing = ref(false)
const bytes = computed(() => new TextEncoder().encode(draft.value).length)
const actions = computed(() => {
  const {kind, status} = props.entry
  if (!props.enabled || kind !== 'experience') return []
  if (['disabled', 'archived', 'expired'].includes(status)) return [['restore', '恢复']]
  return [
    ...(['candidate', 'pending'].includes(status) ? [['confirm', '确认']] : []),
    ['deny', '否定'], ['disable', '禁用'], ['archive', '归档'],
  ]
})
const labels: Record<string, string> = {conditions: '适用条件', limitations: '限制', evidence: '证据摘要'}
</script>

<template>
  <!-- ~ 内容与证据 -->
  <!-- * 边界：仅渲染宿主返回的纯文本，禁止将知识正文挂载为 HTML。 -->
  <div class="row">
    <n-button size="small" :disabled="busy" @click="emit('back')">返回列表</n-button>
    <strong class="copy">{{ entry.summary }}</strong>
  </div>
  <p>{{ [status, entry.source, '版本 ' + entry.revision].filter(Boolean).join(' · ') }}</p>
  <template v-for="(label, field) in labels" :key="field">
    <div v-if="entry[field as keyof ContextEntry]" class="row">
      <strong>{{ label }}</strong>
      <p class="copy">{{ entry[field as keyof ContextEntry] }}</p>
    </div>
  </template>
  <!-- ~ 创建修订 -->
  <template v-if="editing">
    <n-input v-model:value="draft" type="textarea" aria-label="修订正文" :disabled="busy" :autosize="{minRows: 4, maxRows: 12}" />
    <p>正文 {{ bytes }} / 8192 字节。保存为新版本后需重新核实来源。</p>
    <div class="tools">
      <n-button size="small" :disabled="busy" @click="editing = false; draft = entry.body">取消</n-button>
      <n-button size="small" type="primary" :disabled="busy || !draft.trim() || draft === entry.body || bytes > 8192"
        @click="emit('change', 'edit', draft)">保存新版本</n-button>
    </div>
  </template>
  <template v-else>
    <pre>{{ entry.body || '正文不可用' }}</pre>
    <div class="tools">
      <n-button v-if="enabled && ['experience', 'knowledge'].includes(entry.kind) && entry.body"
        size="small" :disabled="busy" @click="editing = true">编辑</n-button>
      <n-popconfirm v-for="[operation, name] in actions" :key="operation" positive-text="确认" negative-text="取消"
        @positive-click="emit('change', operation, '')">
        <template #trigger><n-button size="small" :disabled="busy">{{ name }}</n-button></template>
        确认{{ name }}当前版本？
      </n-popconfirm>
      <n-popconfirm positive-text="删除" negative-text="取消" @positive-click="emit('change', 'delete', '')">
        <template #trigger><n-button size="small" type="error" secondary :disabled="busy">删除</n-button></template>
        删除后无法恢复，确认删除这条资料？
      </n-popconfirm>
    </div>
  </template>
</template>
