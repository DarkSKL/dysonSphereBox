<script setup lang="ts">
import {computed, onMounted, ref} from 'vue'
import {useMessage} from 'naive-ui'
import {ArrowLeft, Plus, Server} from '@lucide/vue'
import icon from '../../../assets/images/appicon.png'
import {accountIsAuthenticated} from '../../../services/system/account'
import {agentProviderPresets, findAgentProvider, accountProviderId} from '../../../services/agent-providers'
import {manageProvider, listAgentModels, parseAgentError, type AgentProviderProfile, type AgentModelOption} from '../../../services/agent'
import {useControlChat} from '../../../composables/useControlChat'
import {syncActiveSettings, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {effortOptions} from '../../../composables/agent/model-effort'
import ModelOption from './model-option.vue'
import LocalModel from './local-model.vue'
import AccountQuotaPopover from './account-quota-popover.vue'
import {localProviderId} from '../../../services/local-model'

import {dshSnapshot as snapshot, dshPending as pending, dshError, manageDSH} from '../../../services/dsh-account-repository'

// =============== DSH 账号状态 ===============
// 进入模型管理时检查已有凭证，未绑定时不会安装依赖。
onMounted(() => { void manageDSH('status') })

// =============== 连接总览和编辑草稿 ===============
// 说明：账号连接固定只读，第三方连接按唯一 ID 管理，编辑和获取模型均不切换主控。
const {chat} = useControlChat()
const {profiles, active, modelsFor} = useModelCatalog()
const {accountModels, accountAIEnabled, ensureAccountAIReady} = useAccountAIQuota()
const accountConnectionMeta = computed(() => {
  if (!accountIsAuthenticated.value) return ''
  if (accountModels.loaded && !accountAIEnabled.value) return ' · 暂未开放'
  if (accountModels.loaded && accountModels.models.length > 0) return ` · ${accountModels.models.length} 个官方模型`
  return ''
})
onMounted(() => {
  if (accountIsAuthenticated.value) void ensureAccountAIReady(false)
})
const message = useMessage()
const saving = chat.settingsSaving
const editing = ref(false)
const draft = ref<AgentProviderProfile & {models: AgentModelOption[]}>({
  provider: '', baseUrl: '', model: '', hasApiKey: false, models: [],
})
const creating = ref(false)
const key = ref('')
const expanded = ref(-1)
const presets = agentProviderPresets.filter(p => p.id !== 'custom').map(p => ({value:p.id, label:p.label}))
const ordered = computed(() => profiles.value.filter(p => p.provider !== localProviderId).sort((a,b) => Number(b.provider === active.provider) - Number(a.provider === active.provider)))
const original = computed(() => !creating.value && profiles.value.find(p => p.provider === draft.value.provider))
const sameAddress = computed(() => original.value && original.value.baseUrl === draft.value.baseUrl.trim().replace(/\/+$/, ''))
const custom = computed(() => draft.value.preset === 'custom')
const savedKey = computed(() => original.value && sameAddress.value && original.value.hasApiKey)

// 旧连接沿用原有目录与当前模型，首次编辑保存时写入完整模型定义。
function initial(id: string, provider: string): AgentModelOption {
  const levels = (effortOptions(provider, id) ?? []).filter(v => v !== 'default')
  return {id, label:'', levels:Object.fromEntries(levels.map(v => [v, v]))}
}
function entries(p: AgentProviderProfile) {
  return p.models ?? [...new Set([p.model, ...modelsFor(p.provider, p.baseUrl)].filter(Boolean))].map(id => initial(id, p.provider))
}
function create(preset: string) {
  editing.value = true
  creating.value = true
  const p = findAgentProvider(preset)
  let id = p.id
  let n = 1
  while (profiles.value.some(item => item.provider === id)) id = p.id + '-' + (++n)
  draft.value = {provider:id, preset:p.id, baseUrl:p.baseUrl, label:p.id === 'custom' ? '' : p.label + (n > 1 ? ' ' + n : ''),
    model:'', models:[], hasApiKey:false, timeout:120}
  key.value = ''
  expanded.value = -1
}
function edit(p: AgentProviderProfile) {
  editing.value = true
  creating.value = false
  const preset = findAgentProvider(p.preset || p.provider)
  draft.value = {...p, preset:preset.id, label:p.label || preset.label, timeout:p.timeout || 120,
    models:entries(p).map(m => ({...m, levels:{...m.levels}}))}
  expanded.value = -1
  key.value = ''
}
function cancel() {
  editing.value = false
  key.value = ''
  showList.value = false
}

// =============== 可用模型勾选 ===============
// 说明：远端目录只在临时列表展示，取消或获取失败不会覆盖已配置的模型。
const showList = ref(false)
const fetching = ref(false)
const remote = ref<string[]>([])
const selected = ref<string[]>([])
const query = ref('')
const matching = computed(() => remote.value.filter(id => id.toLowerCase().includes(query.value.trim().toLowerCase())))
async function fetchList() {
  const p = draft.value
  if (!editing.value || fetching.value) return
  fetching.value = true
  try {
    const result = await listAgentModels({provider:p.provider, preset:p.preset, baseUrl:p.baseUrl, apiKey:key.value})
    if (!editing.value || draft.value !== p) return
    const existing = new Set(p.models.map(m => m.id))
    remote.value = [...new Set(result.models)].filter(id => !existing.has(id))
    if (!remote.value.length) return message.info('没有可添加的新模型')
    query.value = ''
    selected.value = []
    showList.value = true
  } catch (e) { message.error(parseAgentError(e)) } finally { fetching.value = false }
}
function toggleAll(on: boolean) {
  const ids = new Set(selected.value)
  for (const id of matching.value) on ? ids.add(id) : ids.delete(id)
  selected.value = [...ids]
}
function addModels() {
  const p = draft.value
  if (editing.value) p.models.push(...selected.value.map(id => initial(id, p.preset || 'custom')))
  showList.value = false
}

// 保存成功后同步主控和权限页连接字段，不覆盖用户尚未提交的权限。
async function save(remove = false) {
  const p = draft.value
  if (!editing.value || saving.value) return
  saving.value = true
  try {
    const result = await manageProvider(remove ? 'delete' : creating.value ? 'create' : 'update', p, key.value)
    syncActiveSettings(result)
    chat.settings.value = result
    Object.assign(chat.settingsForm.value, {provider:result.provider, model:result.model, baseUrl:result.baseUrl, apiKey:''})
    cancel()
    message.success(remove ? '已删除提供商' : '已保存提供商')
  } catch (e) { message.error(parseAgentError(e)) } finally { saving.value = false }
}
</script>

<template>
  <div class="manager">
    <!-- ~ 提供商总览：登录状态由应用账号管理，账号连接无编辑和删除操作。 -->
    <template v-if="!editing">
      <div class="connection is-account">
        <img :src="icon" width="26" height="26" alt="" />
        <div class="flex-1 min-w-0">
          <strong>DysonSphereBox 账号</strong>
          <small v-if="active.provider === accountProviderId" class="ml-2">当前使用</small>
          <div>
            <span class="status" :class="{ready: accountIsAuthenticated && accountAIEnabled}">
              {{ accountIsAuthenticated ? '已登录' : '未登录' }}
            </span>
            <small v-if="accountConnectionMeta">{{ accountConnectionMeta }}</small>
          </div>
        </div>
        <AccountQuotaPopover v-if="accountIsAuthenticated" placement="bottom-end" trigger="hover" />
      </div>
      <!-- ~ DeepSeek 账号授权 -->
      <!-- * 说明：展示官方组件验证的账号和独立钱包，不切换聊天模型。 -->
      <!-- * 交互：首次绑定下载组件并在浏览器授权，可取消、刷新或解绑。 -->
      <!-- * 依赖：共享账号快照以及 DSHAccount 绑定。 -->
      <!-- * 边界：凭证尚未通过资料校验时不展示已连接。 -->
      <div class="connection">
        <Server :size="20" />
        <div class="flex-1 min-w-0 break-words">
          <strong>DeepSeek Harness</strong>
          <div v-if="pending === 'login'"><small>正在准备官方组件，请在浏览器中完成授权…</small></div>
          <template v-else-if="snapshot?.status === 'connected'">
            <div><span class="status ready">已绑定 {{ snapshot.name }}</span></div>
            <small>充值余额 {{ snapshot.balance || '暂不可用' }}<template v-if="snapshot.bonus"> · 赠金 {{ snapshot.bonus }}</template></small>
          </template>
          <div v-else><small>{{ snapshot?.status === 'unverified' ? '凭证已保存，账号待验证' : '使用官方账号登录，无需 API Key' }}</small></div>
          <div><small>仅管理账号和余额，聊天仍使用当前模型。</small></div>
          <div v-if="dshError" role="alert"><n-text type="error">{{ dshError }}</n-text></div>
        </div>
        <n-button v-if="pending === 'login'" size="small" @click="manageDSH('cancel')">取消</n-button>
        <template v-else>
          <n-button size="small" :loading="pending === 'status'" :disabled="!!pending" @click="manageDSH('status')">刷新</n-button>
          <n-popconfirm v-if="snapshot && snapshot.status !== 'signed-out'" @positive-click="manageDSH('logout')">
            <template #trigger><n-button size="small" :disabled="!!pending" :loading="pending === 'logout'">解绑</n-button></template>
            确认退出盒子绑定的 DeepSeek 账号？
          </n-popconfirm>
          <n-popconfirm v-else @positive-click="manageDSH('login')">
            <template #trigger><n-button size="small" :disabled="!!pending">绑定账号</n-button></template>
            <div class="max-w-xs">首次绑定将通过本机 npm 下载官方 DSH 账号组件和独立 Node 运行环境（Windows x64），凭证由官方组件保存在当前 Windows 用户目录。继续打开浏览器授权？</div>
          </n-popconfirm>
        </template>
      </div>
      <LocalModel />
      <div v-for="p in ordered" :key="p.provider" class="connection">
        <Server :size="20" />
        <div class="flex-1 min-w-0">
          <strong>{{ p.label || findAgentProvider(p.provider).label }}</strong>
          <small v-if="p.provider === active.provider" class="ml-2">当前使用</small>
          <div><span class="status" :class="{ready:p.hasApiKey || p.environment}">{{ p.hasApiKey ? '已配置' : p.environment ? '环境变量认证' : '未配置密钥' }}</span>
            <small> · {{ entries(p).length }} 个模型</small></div>
        </div>
        <n-button size="small" @click="edit(p)">编辑</n-button>
      </div>
      <n-button block dashed size="large" @click="create('openai')"><template #icon><Plus :size="16" /></template>添加模型提供商</n-button>
    </template>

    <!-- ~ 连接编辑：内置预设填充地址，自定义服务固定使用 OpenAI 兼容协议。 -->
    <fieldset v-else :disabled="saving || fetching" :inert="saving || fetching">
      <div class="line">
        <n-button text :disabled="saving" @click="cancel"><ArrowLeft :size="17" /> 返回</n-button>
        <strong>{{ creating ? '添加模型提供商' : draft.label }}</strong>
        <small v-if="!creating">{{ draft.provider }}</small>
      </div>
      <n-radio-group v-if="creating" :value="custom ? 'custom' : 'preset'" @update:value="v => create(v === 'custom' ? 'custom' : 'openai')">
        <n-radio-button value="preset">第三方模型提供商</n-radio-button>
        <n-radio-button value="custom">自定义模型 API</n-radio-button>
      </n-radio-group>
      <label v-if="!custom && creating">提供商<n-select :options="presets" :value="draft.preset" @update:value="create" /></label>
      <div class="pair">
        <label>提供商 ID<n-input v-model:value="draft.provider" :disabled="!creating || !custom" maxlength="64" placeholder="my-gateway" /></label>
        <label>显示名称<n-input v-model:value="draft.label" placeholder="提供商名称" /></label>
      </div>
      <label v-if="custom">API 地址<n-input v-model:value="draft.baseUrl" placeholder="https://gateway.example/v1" /></label>
      <label>API 密钥<n-input v-model:value="key" type="password" show-password-on="click" :placeholder="savedKey ? '已保存，留空保持不变' : '输入 API 密钥'" /></label>
      <small v-if="!key && !savedKey">{{ custom ? '使用 OpenAI Chat Completions 兼容协议。' : original && sameAddress && original.environment ? '已通过环境变量配置' : '留空时仅在官方地址使用对应环境变量。' }}</small>
      <div class="line justify-between">
        <strong>模型（{{ draft.models.length }}）</strong>
        <n-button size="small" :loading="fetching" :disabled="!draft.baseUrl.trim()" @click="fetchList">获取可用模型</n-button>
      </div>
      <div v-if="!draft.models.length" class="empty">暂无模型，请获取或手动添加</div>
      <ModelOption v-for="(item, i) in draft.models" :key="i" :item="item" :expanded="expanded === i"
        @toggle="expanded = expanded === i ? -1 : i" @remove="draft.models.splice(i, 1); expanded = -1" />
      <n-button size="small" @click="expanded = draft.models.push(initial('', draft.preset || 'custom')) - 1">＋ 添加模型</n-button>
      <details>
        <summary>高级设置</summary>
        <label v-if="!custom">API 地址<n-input v-model:value="draft.baseUrl" /></label>
        <label>请求超时（秒）<n-input-number v-model:value="draft.timeout" :min="1" :max="3600" :precision="0" /></label>
      </details>
      <div class="line actions">
        <n-popconfirm v-if="!creating" @positive-click="save(true)">
          <template #trigger><n-button text type="error" :disabled="draft.provider === active.provider || saving">删除提供商</n-button></template>
          确认删除此提供商和已保存的连接配置？
        </n-popconfirm>
        <n-button class="ml-auto" :disabled="saving" @click="cancel">取消</n-button>
        <n-button type="primary" :loading="saving" :disabled="fetching" @click="save()">{{ creating ? '创建提供商' : '保存' }}</n-button>
      </div>
    </fieldset>

    <!-- ~ 批量添加模型：全选仅作用于搜索结果，已有模型不重复添加。 -->
    <n-modal v-model:show="showList" preset="card" title="获取可用模型" style="width:min(480px,90vw)">
      <n-input v-model:value="query" placeholder="搜索模型" clearable />
      <div class="line justify-between">
        <n-checkbox :checked="!!matching.length && matching.every(id => selected.includes(id))" @update:checked="toggleAll">全选</n-checkbox>
        <small>共 {{ matching.length }} 个 · 已选 {{ selected.length }}</small>
      </div>
      <n-checkbox-group v-model:value="selected" class="remote">
        <n-checkbox v-for="id in matching" :key="id" :value="id">{{ id }}</n-checkbox>
      </n-checkbox-group>
      <div class="line justify-end">
        <n-button @click="showList = false">取消</n-button>
        <n-button type="primary" :disabled="!selected.length" @click="addModels">添加已选模型（{{ selected.length }}）</n-button>
      </div>
    </n-modal>
  </div>
</template>

<style scoped>
.manager { margin-top: 20px; font-size: 14px; }
.connection, .line { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.connection { border: 1px solid var(--ds-border-default); border-radius: 8px; padding: 14px; margin-bottom: 12px; }
.connection.is-account { background: color-mix(in srgb, var(--ds-bg-panel-elevated) 55%, transparent); }
.connection strong { font-weight: 600; }
.status, small, .empty { color: var(--ds-text-secondary); font-size: 12px; }
.status::before { content: ''; display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: currentColor; margin-right: 6px; }
.status.ready::before { background: var(--ds-success); }
.line { margin: 16px 0 12px; }
.pair { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr)); }
label { display: grid; gap: 6px; margin-top: 14px; min-width: 0; }
.empty { padding: 18px; text-align: center; border: 1px dashed var(--ds-border-default); margin-bottom: 10px; }
details { margin: 18px 0; }
summary { cursor: pointer; }
.actions { padding-top: 14px; border-top: 1px solid var(--ds-border-subtle); }
.remote { display: grid; gap: 8px; overflow-y: auto; max-height: 44vh; overflow-wrap: anywhere; }
</style>
