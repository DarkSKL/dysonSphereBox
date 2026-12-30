<script setup lang="ts">
import {computed, ref} from 'vue'
import {ChevronDown, Cpu, FolderInput} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {localModel, localProviderId, useLocalModelStatus} from '../../../services/local-model'
import {parseAgentError, selectAgentModel} from '../../../services/agent'
import {syncActiveSettings, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useControlChat} from '../../../composables/useControlChat'

// =============== 本地推理与资源安装草稿 ===============
// 说明：模型选择和预加载分离，切换主控时保留未提交的权限设置；列表下拉采用悬浮弹层避免撑高页面。
// 使用：embedded=true 用于「添加模型提供商 -> 本地模型」统一表单；embedded=false 用于已运行时的顶部列表行。
// 边界：取消文件选择或下载失败均保留原配置并回读后端真实运行状态。
const props = withDefaults(defineProps<{
  readonly embedded?: boolean
}>(), {
  embedded: false,
})

const emit = defineEmits<{
  (event: 'activated'): void
  (event: 'cancel'): void
}>()

const {data: status, error, refetch} = useLocalModelStatus()
const {chat} = useControlChat()
const {active, profiles, switching, refreshActiveConnection} = useModelCatalog()
const message = useMessage()
const expanded = ref(false)
const pending = ref(false)
const open = ref('')
const selected = ref('')
const labels: Record<string, string> = {cpu: 'CPU', vulkan: 'Vulkan', cuda: 'CUDA'}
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
    .sort((a, b) => s.sizes[a] - s.sizes[b])
    .map(id => ({value: id, id, label: id.slice(0, -5), installed: s.models.includes(id), size: s.sizes[id]}))
  return {engine, model}
})

function size(bytes: number): string {
  return bytes >= 1073741824 ? (bytes / 1073741824).toFixed(2) + ' GiB' : (bytes / 1048576).toFixed(1) + ' MiB'
}

const progress = computed(() => {
  const s = status.value
  if (!s?.transferId) return 0
  return Math.min(100, Math.floor(100 * s.bytes / s.sizes[s.transferId]))
})

const current = computed(() => active.provider === localProviderId ? active.model : '')
const models = computed(() => (status.value?.models ?? []).map(value => ({value, label: value})))
const model = computed(() => (
  [selected.value, current.value, status.value?.loaded].find(name => name && status.value?.models.includes(name))
  || models.value[0]?.value
  || ''
))
const busy = computed(() => pending.value || status.value?.busy || switching.value)
const state = computed(() => {
  const s = status.value
  if (!s) return error.value ? parseAgentError(error.value) : '正在读取引擎状态…'
  if (s.installing) return '安装中 · 已读取 ' + (s.bytes / 1048576).toFixed(1) + ' MB'
  if (s.busy) return '正在加载模型'
  if (s.loaded) return s.running.toUpperCase() + ' · ' + s.loaded
  return s.installed ? '引擎已安装 · 未加载' : '尚未安装引擎'
})

const showBody = computed(() => (props.embedded || expanded.value) && Boolean(status.value))

// 操作结束回读真实运行状态，取消选择文件不改变模型目录。
async function run(action: () => Promise<void>): Promise<void> {
  pending.value = true
  try {
    await action()
  } catch (e) {
    message.error(parseAgentError(e))
  } finally {
    pending.value = false
    await refetch()
  }
}

// 下载成功后提交选择，取消和失败保留原值。导入时使用系统文件选择器。
async function choose(kind: Kind, value: string): Promise<void> {
  if (busy.value) return
  await run(async () => {
    const option = options.value[kind].find(item => item.value === value)
    if (!option?.installed) {
      const request = localModel.install(kind, value)
      const timer = window.setTimeout(() => void refetch(), 200)
      try {
        if (!await request) return
      } finally {
        window.clearTimeout(timer)
      }
      await refreshActiveConnection()
    }
    if (value && kind === 'engine') await localModel.setBackend(value)
    if (value && kind === 'model') selected.value = value
    open.value = ''
  })
}

function selection(kind: Kind): string {
  const id = kind === 'engine' ? status.value?.backend : model.value
  return options.value[kind].find(item => item.value === id)?.label || (kind === 'engine' ? '选择推理后端' : '选择本地模型')
}

function handlePopoverUpdate(kind: Kind, visible: boolean): void {
  if (visible) {
    open.value = kind
  } else if (open.value === kind) {
    open.value = ''
  }
}

async function activate(): Promise<void> {
  const profile = profiles.value.find(p => p.provider === localProviderId)
  if (!profile) throw new Error('请重新打开设置刷新模型列表')
  const saved = await selectAgentModel(localProviderId, profile.baseUrl, model.value, '')
  syncActiveSettings(saved)
  chat.settings.value = saved
  Object.assign(chat.settingsForm.value, {provider: saved.provider, model: saved.model, baseUrl: saved.baseUrl, apiKey: ''})
  message.success('已切换至本地模型，首次对话时自动加载')
  emit('activated')
}
</script>

<template>
  <!-- ~ 本地模型配置区：与 API/DeepSeek Harness 共用两栏精简表单骨架，下拉以浮层展开不撑开页面 -->
  <!-- * 说明：展示 32K 本地推理后端、GGUF 模型列表、下载进度与启停/切换动作 -->
  <!-- * 交互：点击后端或模型以悬浮菜单选择并按需下载安装，支持本地 ZIP / GGUF 导入、预加载与设为当前 -->
  <!-- * 依赖：useLocalModelStatus、localModel 命令与 useModelCatalog -->
  <!-- * 边界：模型加载中禁止导入新引擎；未安装引擎或未选择模型时禁用设为当前与预加载 -->
  <section class="local" :class="{'is-embedded': embedded}">
    <div v-if="!embedded" class="local-head">
      <span class="local-icon" aria-hidden="true"><Cpu :size="17" /></span>
      <div class="local-meta">
        <div class="local-title-row">
          <strong>本地模型</strong>
          <span v-if="current" class="local-active-pill">当前使用</span>
        </div>
        <div class="local-status-row">
          <span class="status-dot" :class="{'is-ready': Boolean(status?.loaded || status?.installed)}" />
          <span>32K 上下文 · {{ state }}</span>
        </div>
      </div>
      <n-button size="small" @click="expanded = !expanded">{{ expanded ? '收起' : '管理' }}</n-button>
    </div>

    <div v-if="showBody && status" class="body" :class="{'is-embedded': embedded}">
      <div class="body-fields">
        <!-- ~ 嵌入态首行：左侧承接统一「服务厂商」下拉，右侧对齐显示本地引擎运行状态 -->
        <div v-if="embedded" class="picker-grid">
          <div class="picker">
            <slot name="vendor" />
          </div>
          <div class="picker">
            <span class="picker-label">引擎状态</span>
            <div class="readonly-field">
              <span class="status-dot" :class="{'is-ready': Boolean(status.loaded || status.installed)}" />
              <span class="readonly-text">32K 上下文 · {{ state }}</span>
            </div>
          </div>
        </div>

        <!-- ~ 两栏悬浮资源选择器 -->
        <div class="picker-grid">
          <div v-for="kind in groups" :key="kind" class="picker">
            <div class="picker-head">
              <span class="picker-label">{{ kind === 'engine' ? '推理后端' : '本地模型' }}</span>
              <button
                type="button"
                class="import-btn"
                :disabled="busy || (kind === 'engine' && !!status.loaded)"
                @click="choose(kind, '')"
              >
                <FolderInput :size="11.5" aria-hidden="true" />
                <span>{{ kind === 'engine' ? '导入 ZIP' : '导入 GGUF' }}</span>
              </button>
            </div>

            <n-popover
              :show="open === kind"
              trigger="click"
              placement="bottom-start"
              width="trigger"
              :show-arrow="false"
              raw
              :style="{padding: 0, background: 'transparent', boxShadow: 'none', border: 'none'}"
              @update:show="visible => handlePopoverUpdate(kind, visible)"
            >
              <template #trigger>
                <button
                  type="button"
                  class="trigger"
                  :class="{'is-open': open === kind}"
                  :aria-expanded="open === kind"
                >
                  <span class="trigger-text">{{ selection(kind) }}</span>
                  <ChevronDown :size="13.5" class="trigger-chev" :class="{'is-open': open === kind}" aria-hidden="true" />
                </button>
              </template>

              <div class="choices" @keydown.esc="open = ''">
                <button
                  v-for="item in options[kind]"
                  :key="item.value"
                  type="button"
                  class="choice"
                  :class="{chosen: item.value === (kind === 'engine' ? status.backend : model)}"
                  :disabled="busy"
                  @click="choose(kind, item.value)"
                >
                  <span class="name">{{ item.label }}</span>
                  <small class="size-tag type-mono">{{ size(item.size) }}</small>
                  <small class="state-tag" :class="{ready: item.installed}">
                    {{ item.id === status.transferId ? (progress === 100 ? '安装中' : progress + '%') : item.installed ? '已安装' : '未下载' }}
                  </small>
                  <progress v-if="item.id === status.transferId" :value="progress" max="100" :aria-label="item.label" />
                </button>
              </div>
            </n-popover>
          </div>
        </div>
      </div>

      <!-- ~ 统一底部动作栏 -->
      <div class="local-footer">
        <div class="local-footer-left">
          <n-button
            size="small"
            quaternary
            :disabled="busy || !model || !status.installed"
            @click="run(() => localModel.load(model))"
          >
            预加载
          </n-button>
          <n-button
            v-if="status.busy || status.loaded"
            size="small"
            quaternary
            @click="run(localModel.stop)"
          >
            {{ status.busy ? '取消任务' : '卸载模型' }}
          </n-button>
        </div>

        <div class="local-footer-right">
          <n-button v-if="embedded" size="small" :disabled="busy" @click="emit('cancel')">取消</n-button>
          <n-button
            size="small"
            type="primary"
            :disabled="busy || !model || !status.installed || current === model"
            @click="run(activate)"
          >
            设为当前
          </n-button>
        </div>
      </div>
    </div>

    <div v-else-if="embedded" class="body is-embedded">
      <div class="picker-grid">
        <div class="picker">
          <slot name="vendor" />
        </div>
        <div class="picker">
          <span class="picker-label">引擎状态</span>
          <div class="readonly-field">
            <span class="status-dot" />
            <span class="readonly-text">{{ state }}</span>
          </div>
        </div>
      </div>
      <div class="local-footer">
        <div class="local-footer-right">
          <n-button size="small" @click="emit('cancel')">取消</n-button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.local {
  border: 1px solid var(--ds-border-default);
  border-radius: 8px;
  padding: 13px 14px;
  background: color-mix(in srgb, var(--ds-bg-panel) 55%, transparent);
  overflow-wrap: anywhere;

  &.is-embedded {
    display: flex;
    flex: 1;
    flex-direction: column;
    border: none;
    border-radius: 0;
    padding: 0;
    background: transparent;
  }
}

.local-head {
  display: flex;
  align-items: center;
  gap: 12px;
}

.local-icon {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 34px;
  height: 34px;
  border-radius: 7px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
}

.local-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.local-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;

  strong {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.local-status-row,
.inline-status,
.embedded-loading {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--ds-text-muted);
}

.local-status-row {
  color: var(--ds-text-secondary);
}

.status-dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ds-text-muted);

  &.is-ready {
    background: var(--ds-success);
  }
}

.local-active-pill {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
  font-size: 11px;
  font-weight: 500;
}

.body {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--ds-border-subtle);

  &.is-embedded {
    flex: 1;
    margin-top: 0;
    padding-top: 0;
    border-top: none;
  }
}

.body-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.picker-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 12px;
}

.picker {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.picker-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.picker-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ds-text-secondary);
}

.readonly-field {
  display: flex;
  align-items: center;
  gap: 7px;
  height: 28px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-size: 12.5px;
  min-width: 0;
}

.readonly-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.import-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 4px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  font-family: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:enabled {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.4;
    cursor: default;
  }
}

.trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  width: 100%;
  height: 28px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font-family: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover,
  &.is-open {
    border-color: var(--ds-border-strong);
  }
}

.trigger-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.trigger-chev {
  flex: none;
  color: var(--ds-text-muted);
  transition: transform 160ms ease;

  &.is-open {
    transform: rotate(180deg);
  }
}

// 悬浮下拉列表：通过 n-popover 脱离文档流，避免展开时撑高设置页
.choices {
  max-height: 220px;
  overflow-y: auto;
  padding: 4px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 12px 32px -12px rgb(0 0 0 / 0.42);
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.choice {
  position: relative;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  width: 100%;
  padding: 7px 8px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font-family: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  transition: background-color 120ms ease;

  &:hover:enabled,
  &.chosen {
    background: var(--ds-hover-bg);
  }

  &.chosen {
    font-weight: 500;
  }

  &:disabled {
    cursor: default;
  }
}

.name {
  flex: 1;
  min-width: 80px;
}

.size-tag,
.state-tag {
  font-size: 11px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.state-tag.ready {
  color: var(--ds-success);
}

progress {
  flex-basis: 100%;
  height: 4px;
  accent-color: var(--ds-brand);
}

.local-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.local-footer-left,
.local-footer-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.local-footer-right {
  margin-left: auto;
}

@media (max-width: 560px) {
  .picker-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
