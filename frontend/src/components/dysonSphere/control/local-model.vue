<script setup lang="ts">
import {computed, ref} from 'vue'
import {Cpu} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {localModel, localProviderId, useLocalModelStatus} from '../../../services/local-model'
import {parseAgentError, selectAgentModel} from '../../../services/agent'
import {syncActiveSettings, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useControlChat} from '../../../composables/useControlChat'

// =============== 本地推理与资源安装草稿 ===============
// 说明：模型选择和预加载分离，切换主控时保留未提交的权限设置。
const {data: status, error, refetch} = useLocalModelStatus()
const {chat} = useControlChat()
const {active, profiles, switching, refreshActiveConnection} = useModelCatalog()
const message = useMessage()
const expanded = ref(false)
const pending = ref(false)
const open = ref('')
const selected = ref('')
const labels: Record<string, string> = {cpu:'CPU', vulkan:'Vulkan', cuda:'CUDA'}
const groups = ['engine', 'model'] as const
type Kind = typeof groups[number]
const options = computed(() => {
  const s = status.value
  if (!s) return {engine: [], model: []}
  const engine = ['auto', 'cpu', 'vulkan', 'cuda'].map(value => {
    const id = value === 'auto' ? s.recommended : value
    const label = value === 'auto' ? '自动选择 · ' + labels[id] : labels[id]
    return {value, id, label, installed: s.engines[id], size: s.sizes[id]}
  })
  const model = Object.keys(s.sizes).filter(id => id.toLowerCase().endsWith('.gguf'))
    .sort((a,b) => s.sizes[a] - s.sizes[b])
    .map(id => ({value:id, id, label:id.slice(0,-5), installed:s.models.includes(id), size:s.sizes[id]}))
  return {engine, model}
})
function size(bytes: number) {
  return bytes >= 1073741824 ? (bytes / 1073741824).toFixed(2) + ' GiB' : (bytes / 1048576).toFixed(1) + ' MiB'
}
const progress = computed(() => {
  const s = status.value
  if (!s?.transferId) return 0
  return Math.min(100, Math.floor(100 * s.bytes / s.sizes[s.transferId]))
})
const current = computed(() => active.provider === localProviderId ? active.model : '')
const models = computed(() => (status.value?.models ?? []).map(value => ({value, label:value})))
const model = computed(() => [selected.value, current.value, status.value?.loaded].find(name => name && status.value?.models.includes(name)) || models.value[0]?.value || '')
const busy = computed(() => pending.value || status.value?.busy || switching.value)
const state = computed(() => {
  const s = status.value
  if (!s) return error.value ? parseAgentError(error.value) : '正在读取'
  if (s.installing) return '安装中 · 已读取 ' + (s.bytes / 1048576).toFixed(1) + ' MB'
  if (s.busy) return '正在加载模型'
  if (s.loaded) return s.running.toUpperCase() + ' · ' + s.loaded
  return s.installed ? '引擎已安装 · 未加载' : '尚未安装引擎'
})

// 操作结束回读真实运行状态，取消选择文件不改变模型目录。
async function run(action: () => Promise<void>) {
  pending.value = true
  try { await action() } catch (e) { message.error(parseAgentError(e)) }
  finally { pending.value = false; await refetch() }
}
// 下载成功后提交选择，取消和失败保留原值。导入时使用系统文件选择器。
async function choose(kind: Kind, value: string) {
  if (busy.value) return
  await run(async () => {
    const option = options.value[kind].find(item => item.value === value)
    if (!option?.installed) {
      const request = localModel.install(kind, value)
      const timer = window.setTimeout(() => void refetch(), 200)
      try {
        if (!await request) return
      } finally { window.clearTimeout(timer) }
      await refreshActiveConnection()
    }
    if (value && kind === 'engine') await localModel.setBackend(value)
    if (value && kind === 'model') selected.value = value
    open.value = ''
  })
}
function selection(kind: Kind) {
  const id = kind === 'engine' ? status.value?.backend : model.value
  return options.value[kind].find(item => item.value === id)?.label || '选择模型'
}
async function activate() {
  const profile = profiles.value.find(p => p.provider === localProviderId)
  if (!profile) throw new Error('请重新打开设置刷新模型列表')
  const saved = await selectAgentModel(localProviderId, profile.baseUrl, model.value, '')
  syncActiveSettings(saved)
  chat.settings.value = saved
  Object.assign(chat.settingsForm.value, {provider:saved.provider, model:saved.model, baseUrl:saved.baseUrl, apiKey:''})
  message.success('已切换，首次对话时自动加载')
}
</script>

<template>
  <!-- ~ 本地模型：只展示资源与运行状态，不提供网络服务配置。 -->
  <section class="local">
    <div class="row">
      <Cpu :size="20" />
      <div class="flex-1 min-w-0">
        <strong>本地模型</strong><small> · 32K 上下文</small>
        <div v-if="current">当前使用 · {{ current }}</div>
        <small>{{ state }}</small>
      </div>
      <n-button size="small" @click="expanded = !expanded">{{ expanded ? '收起' : '管理' }}</n-button>
    </div>
    <div v-if="expanded && status" class="body">
      <!-- ~ 资源选择：下载期间保留列表，进度跟随实际资源，自动选择与推荐后端共享进度。 -->
      <div v-for="kind in groups" :key="kind" class="picker">
        <div class="row justify-between">
          <strong>{{ kind === 'engine' ? '推理后端' : '模型' }}</strong>
        </div>
        <button type="button" class="trigger" :aria-expanded="open === kind" @click="open = open === kind ? '' : kind">
          <span>{{ selection(kind) }}</span><span aria-hidden="true">{{ open === kind ? '▴' : '▾' }}</span>
        </button>
        <div v-if="open === kind" class="choices" @keydown.esc="open = ''">
          <button v-for="item in options[kind]" :key="item.value" type="button" class="choice"
            :class="{chosen: item.value === (kind === 'engine' ? status.backend : model)}"
            :disabled="busy"
            @click="choose(kind, item.value)">
            <span class="name">{{ item.label }}</span>
            <small>{{ size(item.size) }}</small>
            <small :class="{ready:item.installed}">{{ item.id === status.transferId ? (progress === 100 ? '安装中' : progress + '%') : item.installed ? '已安装' : '未下载' }}</small>
            <progress v-if="item.id === status.transferId" :value="progress" max="100" :aria-label="item.label" />
          </button>
        </div>
          <n-button text size="small" :disabled="busy || (kind === 'engine' && !!status.loaded)" @click="choose(kind, '')">
            {{ kind === 'engine' ? '导入 ZIP' : '导入 GGUF' }}
          </n-button>
      </div>
      <div class="row">
        <n-button size="small" type="primary" :disabled="busy || !model || !status.installed || current === model" @click="run(activate)">设为当前</n-button>
        <n-button size="small" :disabled="busy || !model || !status.installed" @click="run(() => localModel.load(model))">预加载</n-button>
        <n-button v-if="status.busy || status.loaded" size="small" @click="run(localModel.stop)">{{ status.busy ? '取消任务' : '卸载模型' }}</n-button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.local { border: 1px solid var(--ds-border-default); border-radius: 6px; margin-bottom: 12px; padding: 14px; overflow-wrap: anywhere; }
.row { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.body, .picker { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; margin-top: 12px; }
.body { border-top: 1px solid var(--ds-border-subtle); }
small { color: var(--ds-text-secondary); font-size: 12px; }
.trigger, .choice { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 10px; text-align: left; color: inherit; background: transparent; cursor: pointer; }
.trigger { justify-content: space-between; }
.trigger, .choices { border: 1px solid var(--ds-border-default); border-radius: 4px; }
.choices { max-height: 224px; overflow-y: auto; }
.choice { position: relative; flex-wrap: wrap; }
.choice:hover, .chosen { background: var(--ds-bg-panel-elevated); }
.choice:disabled { cursor: default; }
.name { flex: 1; min-width: 100px; }
.ready { color: var(--ds-success); }
progress { flex-basis: 100%; height: 5px; accent-color: var(--ds-brand); }
</style>
