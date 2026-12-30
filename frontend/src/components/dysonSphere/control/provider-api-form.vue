<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {ChevronDown, Download, Plus} from '@lucide/vue'
import {agentProviderPresets, customProviderId, findAgentProvider} from '../../../services/agent-providers'
import {
  listAgentModels,
  manageProvider,
  parseAgentError,
  type AgentModelOption,
  type AgentProviderProfile,
} from '../../../services/agent'
import {useControlChat} from '../../../composables/useControlChat'
import {syncActiveSettings, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {effortOptions} from '../../../composables/agent/model-effort'
import ModelOption from './model-option.vue'

// =============== API 模型提供商表单 ===============
// 说明：承接第三方预设与自定义 OpenAI 兼容 API 的原地新建与编辑，保存后同步主控配置。
// 使用：由 model-manager.vue 在新增面板或列表项展开区原地挂载，不触发整页跳转。
// 边界：不持有密钥明文缓存；删除操作禁止移除当前正在使用的提供商。
const props = withDefaults(defineProps<{
  readonly creating?: boolean
  readonly preset?: string
  readonly profile?: AgentProviderProfile | null
}>(), {
  creating: false,
  preset: 'openai',
  profile: null,
})

const emit = defineEmits<{
  (event: 'cancel'): void
  (event: 'saved', result: {removed: boolean}): void
}>()

const {chat} = useControlChat()
const {profiles, active, modelsFor} = useModelCatalog()
const message = useMessage()
const saving = chat.settingsSaving

const draft = ref<AgentProviderProfile & {models: AgentModelOption[]}>({
  provider: '',
  preset: 'openai',
  label: '',
  baseUrl: '',
  model: '',
  hasApiKey: false,
  timeout: 120,
  models: [],
})
const key = ref('')
const expanded = ref(-1)
const showAdvanced = ref(false)
const deleteDisabled = computed(() => draft.value.provider === active.provider || saving.value)

const presetOptions = agentProviderPresets.map(p => ({
  value: p.id,
  label: p.id === customProviderId ? '自定义 OpenAI 兼容 API' : p.label,
}))

const activePresetMeta = computed(() => findAgentProvider(draft.value.preset || draft.value.provider))
const custom = computed(() => draft.value.preset === customProviderId)
const original = computed(() => !props.creating && profiles.value.find(p => p.provider === draft.value.provider))
const sameAddress = computed(() => (
  Boolean(original.value && original.value.baseUrl === draft.value.baseUrl.trim().replace(/\/+$/, ''))
))
const savedKey = computed(() => Boolean(original.value && sameAddress.value && original.value.hasApiKey))

const keyPlaceholder = computed(() => {
  if (savedKey.value) return '已保存，留空保持不变'
  if (original.value && sameAddress.value && original.value.environment) return '已通过环境变量认证'
  return custom.value ? '输入 API 密钥' : '输入 API 密钥（留空尝试环境变量）'
})

// =============== 草稿初始化与预设切换 ===============
// 说明：旧连接沿用原有目录与当前模型，首次编辑保存时补齐完整模型定义。
function createModelOption(id: string, provider: string): AgentModelOption {
  const levels = (effortOptions(provider, id) ?? []).filter(v => v !== 'default')
  return {id, label: '', levels: Object.fromEntries(levels.map(v => [v, v]))}
}

function resolveProfileModels(p: AgentProviderProfile): AgentModelOption[] {
  return p.models ?? [...new Set([p.model, ...modelsFor(p.provider, p.baseUrl)].filter(Boolean))]
    .map(id => createModelOption(id, p.provider))
}

function initNewDraft(presetId: string): void {
  const preset = findAgentProvider(presetId)
  let id = preset.id
  let seq = 1
  while (profiles.value.some(item => item.provider === id)) {
    seq += 1
    id = `${preset.id}-${seq}`
  }
  draft.value = {
    provider: id,
    preset: preset.id,
    baseUrl: preset.baseUrl,
    label: preset.id === customProviderId ? '' : preset.label + (seq > 1 ? ` ${seq}` : ''),
    model: '',
    models: [],
    hasApiKey: false,
    timeout: 120,
  }
  key.value = ''
  expanded.value = -1
  showList.value = false
  showAdvanced.value = false
}

function initEditDraft(p: AgentProviderProfile): void {
  const preset = findAgentProvider(p.preset || p.provider)
  draft.value = {
    ...p,
    preset: preset.id,
    label: p.label || preset.label,
    timeout: p.timeout || 120,
    models: resolveProfileModels(p).map(m => ({...m, levels: {...m.levels}})),
  }
  key.value = ''
  expanded.value = -1
  showList.value = false
  showAdvanced.value = false
}

// =============== 远端模型目录拉取 ===============
// 说明：远端目录只在临时勾选弹窗中展示，取消或拉取失败不会覆盖当前草稿。
const showList = ref(false)
const fetching = ref(false)
const remote = ref<string[]>([])
const selected = ref<string[]>([])
const query = ref('')
const matching = computed(() => (
  remote.value.filter(id => id.toLowerCase().includes(query.value.trim().toLowerCase()))
))

watch(
  () => [props.creating, props.preset, props.profile?.provider ?? ''] as const,
  ([isCreating, nextPreset]) => {
    if (isCreating || !props.profile) {
      initNewDraft(nextPreset || 'openai')
    } else {
      initEditDraft(props.profile)
    }
  },
  {immediate: true},
)

async function fetchList(): Promise<void> {
  const currentDraft = draft.value
  if (fetching.value) return
  fetching.value = true
  try {
    const result = await listAgentModels({
      provider: currentDraft.provider,
      preset: currentDraft.preset,
      baseUrl: currentDraft.baseUrl,
      apiKey: key.value,
    })
    if (draft.value !== currentDraft) return
    const existing = new Set(currentDraft.models.map(m => m.id))
    remote.value = [...new Set(result.models)].filter(id => !existing.has(id))
    if (!remote.value.length) {
      message.info('没有可添加的新模型')
      return
    }
    query.value = ''
    selected.value = []
    showList.value = true
  } catch (error) {
    message.error(parseAgentError(error))
  } finally {
    fetching.value = false
  }
}

function toggleAll(on: boolean): void {
  const ids = new Set(selected.value)
  for (const id of matching.value) {
    if (on) ids.add(id)
    else ids.delete(id)
  }
  selected.value = [...ids]
}

function addSelectedModels(): void {
  draft.value.models.push(...selected.value.map(id => createModelOption(id, draft.value.preset || customProviderId)))
  showList.value = false
}

function appendEmptyModel(): void {
  expanded.value = draft.value.models.push(createModelOption('', draft.value.preset || customProviderId)) - 1
}

// =============== 保存与删除提交 ===============
// 说明：成功后同步主控与设置页连接字段，保留用户尚未提交的权限草稿。
async function save(remove = false): Promise<void> {
  if (saving.value) return
  saving.value = true
  try {
    const action = remove ? 'delete' : props.creating ? 'create' : 'update'
    const result = await manageProvider(action, draft.value, key.value)
    syncActiveSettings(result)
    chat.settings.value = result
    Object.assign(chat.settingsForm.value, {
      provider: result.provider,
      model: result.model,
      baseUrl: result.baseUrl,
      apiKey: '',
    })
    key.value = ''
    showList.value = false
    message.success(remove ? '已删除提供商' : props.creating ? '已创建提供商' : '已保存提供商')
    emit('saved', {removed: remove})
  } catch (error) {
    message.error(parseAgentError(error))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <!-- ~ API 提供商原地精简表单 -->
  <!-- * 说明：与 DeepSeek Harness、本地模型共用同一两栏表单网格和底部动作栏，默认高度紧凑不触发滚动条 -->
  <!-- * 交互：切换预设自动回填地址与名称；点击「高级设置」按需展开地址、ID 与超时设置 -->
  <!-- * 依赖：manageProvider、listAgentModels、useModelCatalog 与 ModelOption -->
  <!-- * 边界：提交或拉取远端模型期间锁定表单；当前使用中的提供商禁止删除 -->
  <fieldset class="api-form" :disabled="saving || fetching" :inert="saving || fetching">
    <div class="api-body">
      <div class="field-grid">
        <div v-if="creating" class="field">
          <slot name="vendor">
            <span class="field-label">服务厂商</span>
            <n-select
              :options="presetOptions"
              :value="draft.preset"
              size="small"
              @update:value="value => initNewDraft(String(value))"
            />
          </slot>
        </div>

        <label class="field">
          <span class="field-label">显示名称</span>
          <n-input
            v-model:value="draft.label"
            size="small"
            :placeholder="custom ? '例如：我的兼容网关' : activePresetMeta.label"
          />
        </label>

        <label v-if="!creating" class="field">
          <span class="field-label">API 密钥</span>
          <n-input
            v-model:value="key"
            class="type-mono"
            size="small"
            type="password"
            show-password-on="click"
            :placeholder="keyPlaceholder"
          />
        </label>
      </div>

      <div v-if="creating" class="field-grid" :class="{'is-single': !custom}">
        <label v-if="custom" class="field">
          <span class="field-label">API 地址</span>
          <n-input
            v-model:value="draft.baseUrl"
            class="type-mono"
            size="small"
            placeholder="https://gateway.example/v1"
          />
        </label>

        <label class="field">
          <span class="field-label">API 密钥</span>
          <n-input
            v-model:value="key"
            class="type-mono"
            size="small"
            type="password"
            show-password-on="click"
            :placeholder="keyPlaceholder"
          />
        </label>
      </div>

      <!-- ~ 精简模型行：零空白占位，有模型时才展示紧凑列表 -->
      <div class="models-bar">
        <div class="models-meta">
          <span class="models-label">可用模型</span>
          <span class="models-count type-display">{{ draft.models.length }}</span>
          <span v-if="!draft.models.length" class="models-empty-inline">可自动拉取或手动添加</span>
        </div>
        <div class="models-tools">
          <n-button size="tiny" quaternary @click="appendEmptyModel">
            <template #icon><Plus :size="12.5" /></template>
            手动添加
          </n-button>
          <n-button
            size="tiny"
            secondary
            :loading="fetching"
            :disabled="!draft.baseUrl.trim()"
            @click="fetchList"
          >
            <template #icon><Download :size="12" /></template>
            获取模型
          </n-button>
        </div>
      </div>

      <div v-if="draft.models.length" class="models-list">
        <ModelOption
          v-for="(item, index) in draft.models"
          :key="index"
          :item="item"
          :expanded="expanded === index"
          @toggle="expanded = expanded === index ? -1 : index"
          @remove="draft.models.splice(index, 1); expanded = -1"
        />
      </div>

      <!-- ~ 按需展开的高级设置 -->
      <div v-if="showAdvanced" class="advanced-box">
        <div class="field-grid">
          <label v-if="!custom || !creating" class="field">
            <span class="field-label">API 地址</span>
            <n-input v-model:value="draft.baseUrl" class="type-mono" size="small" />
          </label>
          <label v-if="custom || !creating" class="field">
            <span class="field-label">提供商 ID</span>
            <n-input
              v-model:value="draft.provider"
              class="type-mono"
              size="small"
              maxlength="64"
              :disabled="!creating"
              placeholder="my-gateway"
            />
          </label>
          <label class="field">
            <span class="field-label">请求超时（秒）</span>
            <n-input-number v-model:value="draft.timeout" size="small" :min="1" :max="3600" :precision="0" />
          </label>
        </div>
      </div>
    </div>

    <!-- ~ 统一底部动作栏 -->
    <div class="form-footer">
      <div class="form-footer-left">
        <button
          type="button"
          class="advanced-toggle"
          :aria-expanded="showAdvanced"
          @click="showAdvanced = !showAdvanced"
        >
          <span>高级设置</span>
          <ChevronDown :size="13" class="toggle-chev" :class="{'is-open': showAdvanced}" aria-hidden="true" />
        </button>

        <n-popconfirm v-if="!creating" @positive-click="save(true)">
          <template #trigger>
            <n-button text size="small" type="error" :disabled="deleteDisabled">
              删除
            </n-button>
          </template>
          确认删除此提供商和已保存的连接配置？
        </n-popconfirm>
      </div>

      <div class="form-footer-right">
        <n-button size="small" :disabled="saving" @click="emit('cancel')">取消</n-button>
        <n-button size="small" type="primary" :loading="saving" :disabled="fetching" @click="save()">
          {{ creating ? '创建提供商' : '保存' }}
        </n-button>
      </div>
    </div>
  </fieldset>

  <!-- ~ 批量勾选远端模型：全选仅作用于当前搜索结果，已有模型不重复添加 -->
  <n-modal v-model:show="showList" preset="card" title="获取可用模型" style="width:min(480px,90vw)">
    <n-input v-model:value="query" size="small" placeholder="搜索模型 ID" clearable />
    <div class="remote-bar">
      <n-checkbox
        :checked="!!matching.length && matching.every(id => selected.includes(id))"
        @update:checked="toggleAll"
      >
        全选
      </n-checkbox>
      <small>共 {{ matching.length }} 个 · 已选 {{ selected.length }}</small>
    </div>
    <n-checkbox-group v-model:value="selected" class="remote-list">
      <n-checkbox v-for="id in matching" :key="id" :value="id" class="type-mono">{{ id }}</n-checkbox>
    </n-checkbox-group>
    <div class="remote-foot">
      <n-button size="small" @click="showList = false">取消</n-button>
      <n-button size="small" type="primary" :disabled="!selected.length" @click="addSelectedModels">
        添加已选模型（{{ selected.length }}）
      </n-button>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.api-form {
  display: flex;
  flex: 1;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
  margin: 0;
  padding: 0;
  border: none;
  min-width: 0;
}

.api-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.field-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 12px;

  &.is-single {
    grid-template-columns: minmax(0, 1fr);
  }
}

.field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.field-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ds-text-secondary);
}

.models-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding-top: 2px;
}

.models-meta {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}

.models-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ds-text-secondary);
}

.models-count {
  font-size: 11.5px;
  color: var(--ds-text-primary);
  font-variant-numeric: tabular-nums;
}

.models-empty-inline {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.models-tools {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.models-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 152px;
  overflow-y: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.advanced-box {
  padding-top: 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.form-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.form-footer-left,
.form-footer-right {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.form-footer-right {
  gap: 8px;
  margin-left: auto;
}

.advanced-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 4px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-family: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.toggle-chev {
  transition: transform 160ms ease;

  &.is-open {
    transform: rotate(180deg);
  }
}

.remote-bar,
.remote-foot {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 12px;
}

.remote-bar {
  justify-content: space-between;

  small {
    font-size: 12px;
    color: var(--ds-text-secondary);
  }
}

.remote-list {
  display: grid;
  gap: 8px;
  margin-top: 10px;
  max-height: 44vh;
  overflow-y: auto;
  overflow-wrap: anywhere;
}

.remote-foot {
  justify-content: flex-end;
}

@media (max-width: 560px) {
  .field-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
