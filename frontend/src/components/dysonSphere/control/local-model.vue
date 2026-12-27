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
const kind = ref<'engine' | 'model'>('engine')
const address = ref('')
const digest = ref('')
const filename = ref('')
const selected = ref('')
const backends = ['auto','cuda','vulkan','cpu'].map(value => ({value, label:value === 'auto' ? '自动选择' : value === 'vulkan' ? 'Vulkan' : value.toUpperCase()}))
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
async function install(download: boolean) {
  const ok = await localModel.install(kind.value, download ? address.value.trim() : '', download ? digest.value.trim() : '', filename.value.trim())
  if (!ok) return
  address.value = digest.value = filename.value = ''
  await refreshActiveConnection()
  message.success('资源已安装')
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
        <strong>本地 GGUF</strong><small> · 32K 上下文</small>
        <div v-if="current">当前使用 · {{ current }}</div>
        <small>{{ state }}</small>
      </div>
      <n-button size="small" @click="expanded = !expanded">{{ expanded ? '收起' : '管理' }}</n-button>
    </div>
    <div v-if="expanded && status" class="body">
      <label>推理后端（下次加载生效）
        <n-select :disabled="busy" :options="backends" :value="status.backend" @update:value="v => run(() => localModel.setBackend(v))" />
      </label>
      <label>模型
        <n-select :value="model || null" placeholder="请先安装 GGUF 模型" :options="models" :disabled="busy || !models.length" @update:value="v => selected = v" />
      </label>
      <div class="row">
        <n-button size="small" type="primary" :disabled="busy || !model || !status.installed || current === model" @click="run(activate)">设为当前</n-button>
        <n-button size="small" :disabled="busy || !model || !status.installed" @click="run(() => localModel.load(model))">预加载</n-button>
        <n-button v-if="status.busy || status.loaded" size="small" @click="run(localModel.stop)">{{ status.busy ? '取消任务' : '卸载模型' }}</n-button>
      </div>
      <!-- ~ 引擎和模型分别安装，网络下载必须验证摘要。 -->
      <strong>安装资源</strong>
      <n-radio-group v-model:value="kind" :disabled="busy" @update:value="address = digest = filename = ''">
        <n-radio-button value="engine">引擎</n-radio-button>
        <n-radio-button value="model">模型</n-radio-button>
      </n-radio-group>
      <small>{{ kind === 'engine' ? '仅安装可信来源的 CPU、Vulkan、CUDA 三合一 ZIP。安装会替换原引擎。' : '请选择支持 32K 上下文和工具调用的单文件 GGUF，导入会复制到本地资源库。' }}</small>
      <n-button block :disabled="busy || (kind === 'engine' && !!status.loaded)" @click="run(() => install(false))">从本地导入 {{ kind === 'engine' ? 'ZIP' : 'GGUF' }}</n-button>
      <details>
        <summary>通过下载链接安装</summary>
        <div class="inputs">
          <n-input v-model:value="address" placeholder="HTTPS 文件直链" />
          <n-input v-model:value="digest" placeholder="发布方提供的 SHA-256" />
          <n-input v-if="kind === 'model'" v-model:value="filename" placeholder="保存为，例如 model.gguf" />
          <n-button :disabled="busy || !address.trim() || !digest.trim() || (kind === 'model' ? !filename.trim() : !!status.loaded)" @click="run(() => install(true))">下载并安装</n-button>
        </div>
      </details>
    </div>
  </section>
</template>

<style scoped>
.local { border: 1px solid var(--ds-border-default); border-radius: 6px; margin-bottom: 12px; padding: 14px; overflow-wrap: anywhere; }
.row { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.body, .inputs, label { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; margin-top: 12px; }
.body { border-top: 1px solid var(--ds-border-subtle); }
small { color: var(--ds-text-secondary); font-size: 12px; }
summary { cursor: pointer; }
</style>
