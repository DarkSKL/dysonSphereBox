<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {KeyRound, Plus, RefreshCw, Server, X} from '@lucide/vue'
import icon from '../../../assets/images/appicon.png'
import {accountIsAuthenticated} from '../../../services/system/account'
import {accountProviderId, agentProviderPresets, customProviderId, dshProviderId, findAgentProvider} from '../../../services/agent-providers'
import {parseAgentError, selectAgentModel, type AgentProviderProfile} from '../../../services/agent'
import {useControlChat} from '../../../composables/useControlChat'
import {syncActiveSettings, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {modelEffortLabel} from '../../../composables/agent/model-effort'
import {localProviderId, useLocalModelStatus} from '../../../services/local-model'
import {
  dshError, dshModels, dshModelsError, dshModelsLoaded, dshModelsLoading,
  dshPending, dshSnapshot, manageDSH, refreshDSHModels,
} from '../../../services/dsh-account-repository'
import AccountQuotaPopover from './account-quota-popover.vue'
import LocalModel from './local-model.vue'
import ProviderApiForm from './provider-api-form.vue'

// =============== 模型提供商管理总览与统一原地表单 ===============
// 说明：顶部精简展示官方账号及已接入/运行中的提供商；点击「添加模型提供商」原地展开单一表单，
//       在统一的「服务厂商」下拉内汇总 API 提供商、DeepSeek Harness 与本地模型，按选择动态切换专属表单。
// 使用：由 chat-settings.vue 在「模型管理」标签页挂载。
// 边界：官方账号连接只读；新增面板与行内编辑互斥展开。
const DSH_VENDOR = '__dsh__'
const LOCAL_VENDOR = '__local__'

const {chat} = useControlChat()
const {profiles, active, modelsFor, refreshActiveConnection} = useModelCatalog()
const {accountModels, accountAIEnabled, ensureAccountAIReady} = useAccountAIQuota()
const {data: localStatus} = useLocalModelStatus()
const message = useMessage()

onMounted(() => {
  void manageDSH('status')
  if (accountIsAuthenticated.value) void ensureAccountAIReady(false)
})

const accountConnectionMeta = computed(() => {
  if (!accountIsAuthenticated.value) return ''
  if (accountModels.loaded && !accountAIEnabled.value) return ' · 暂未开放'
  if (accountModels.loaded && accountModels.models.length > 0) return ` · ${accountModels.models.length} 个官方模型`
  return ''
})

// 已绑定的 DeepSeek Harness 会在上方列表展示，未绑定态收敛到新增下拉内。
const dshBoundOrBusy = computed(() => (
  dshPending.value === 'login'
  || Boolean(dshSnapshot.value && dshSnapshot.value.status !== 'signed-out')
))

// 已激活、已加载或安装/加载中的本地模型在上方列表展示；未加载态收敛到新增下拉内。
const localActiveOrRunning = computed(() => (
  active.provider === localProviderId
  || Boolean(localStatus.value?.loaded || localStatus.value?.busy || localStatus.value?.installing)
))

// 本地模型与 DeepSeek Harness 各有专属卡片，不参与第三方提供商的通用行与编辑表单。
const orderedProviders = computed(() => (
  profiles.value
    .filter(p => p.provider !== localProviderId && p.provider !== dshProviderId)
    .sort((a, b) => Number(b.provider === active.provider) - Number(a.provider === active.provider))
))

function modelCount(p: AgentProviderProfile): number {
  if (p.models) return p.models.length
  return new Set([p.model, ...modelsFor(p.provider, p.baseUrl)].filter(Boolean)).size
}

const dshStatusText = computed(() => {
  if (dshPending.value === 'login') return '浏览器授权中…'
  if (dshSnapshot.value?.status === 'connected') return `已绑定 · ${dshSnapshot.value.name || 'DeepSeek'}`
  if (dshSnapshot.value?.status === 'unverified') return '凭证已保存，待验证'
  return '未绑定官方账号'
})

const dshBalanceText = computed(() => {
  if (dshSnapshot.value?.status !== 'connected') return '—'
  const balance = dshSnapshot.value.balance || '暂不可用'
  return dshSnapshot.value.bonus ? `${balance}（赠金 ${dshSnapshot.value.bonus}）` : balance
})

// =============== DeepSeek Harness 模型获取与切换 ===============
// 说明：绑定后读取官方模型目录，选择模型与思考档位后显式切换主控。
// 使用：由已绑定卡片在账号连接时展示；边界：未连接或未取到模型时不提供切换入口。
const dshProfile = computed(() => profiles.value.find(p => p.provider === dshProviderId))
const dshModelChoice = ref('')
const dshEffortChoice = ref('default')
const dshSaving = ref(false)
const dshModelOptions = computed(() => dshModels.value.map(item => ({
  value: item.id, label: item.name || item.id,
})))
const dshSelectedModel = computed(() => dshModels.value.find(item => item.id === dshModelChoice.value))
const dshEffortOptions = computed(() => {
  const model = dshSelectedModel.value
  if (!model?.supportedEfforts?.length) return []
  return ['default', ...model.supportedEfforts].map(value => ({
    value, label: modelEffortLabel(value, model.defaultEffort),
  }))
})
const dshModelActive = computed(() => (
  active.provider === dshProviderId
  && active.model === dshModelChoice.value
  && (dshProfile.value?.efforts?.[dshModelChoice.value] ?? '') === (dshEffortChoice.value === 'default' ? '' : dshEffortChoice.value)
))

watch([dshSnapshot, dshModels, dshProfile], () => {
  if (dshSnapshot.value?.status !== 'connected' || !dshModels.value.length) {
    dshModelChoice.value = ''
    dshEffortChoice.value = 'default'
    return
  }
  const ids = new Set(dshModels.value.map(item => item.id))
  if (!ids.has(dshModelChoice.value)) {
    const preferred = (active.provider === dshProviderId ? active.model : '')
      || dshProfile.value?.model
      || dshModels.value[0].id
    dshModelChoice.value = ids.has(preferred) ? preferred : dshModels.value[0].id
  }
}, {immediate: true})

watch([dshSelectedModel, dshProfile], ([model, profile]) => {
  const saved = model ? profile?.efforts?.[model.id] : undefined
  dshEffortChoice.value = saved && model?.supportedEfforts?.includes(saved) ? saved : 'default'
}, {immediate: true})

watch(dshModels, () => { void refreshActiveConnection() })

async function fetchDSHList(): Promise<void> {
  await refreshDSHModels(true)
  await refreshActiveConnection()
}

async function activateDSH(): Promise<void> {
  if (!dshModelChoice.value || dshSaving.value) return
  dshSaving.value = true
  try {
    const saved = await selectAgentModel(dshProviderId, '', dshModelChoice.value, dshEffortChoice.value)
    syncActiveSettings(saved)
    chat.settings.value = saved
    Object.assign(chat.settingsForm.value, {
      provider: saved.provider,
      model: saved.model,
      baseUrl: saved.baseUrl,
      apiKey: '',
    })
    message.success('已切换 DeepSeek 模型')
  } catch (error) {
    message.error(parseAgentError(error))
  } finally {
    dshSaving.value = false
  }
}

// =============== 原地展开状态与统一服务厂商下拉 ===============
const addOpen = ref(false)
const selectedVendor = ref<string>('openai')
const editingProviderId = ref('')

const vendorOptions = computed(() => [
  {
    type: 'group' as const,
    label: 'API 提供商',
    key: 'api-providers',
    children: agentProviderPresets.map(p => ({
      value: p.id,
      label: p.id === customProviderId ? '自定义 OpenAI 兼容 API' : p.label,
    })),
  },
  {
    type: 'group' as const,
    label: '官方账号与本地推理',
    key: 'special-providers',
    children: [
      {
        value: DSH_VENDOR,
        label: dshSnapshot.value?.status === 'connected' ? 'DeepSeek Harness（已绑定）' : 'DeepSeek Harness',
      },
      {
        value: LOCAL_VENDOR,
        label: localStatus.value?.loaded
          ? '本地模型（已加载）'
          : localStatus.value?.installed
            ? '本地模型（引擎已安装）'
            : '本地模型',
      },
    ],
  },
])

function openAddPanel(): void {
  editingProviderId.value = ''
  selectedVendor.value = 'openai'
  addOpen.value = true
}

function closeAddPanel(): void {
  addOpen.value = false
}

function toggleEditProvider(providerId: string): void {
  if (editingProviderId.value === providerId) {
    editingProviderId.value = ''
    return
  }
  addOpen.value = false
  editingProviderId.value = providerId
}

function handleApiCreated(): void {
  addOpen.value = false
}

function handleApiUpdated(): void {
  editingProviderId.value = ''
}

function startDSHLogin(): void {
  addOpen.value = false
  void manageDSH('login')
}
</script>

<template>
  <!-- ~ 模型提供商管理 -->
  <!-- * 说明：上方展示官方账号与已接入/运行中的提供商；下方单一「添加模型提供商」原地展开统一表单 -->
  <!-- * 交互：所有提供商类型汇总至「服务厂商」下拉，选择 DeepSeek Harness 或本地模型时原地切换专属表单 -->
  <!-- * 依赖：useModelCatalog、useAccountAIQuota、useLocalModelStatus、dsh-account-repository 与 ProviderApiForm -->
  <!-- * 边界：新增面板与行内编辑互斥；单屏容纳无滚动条抖动 -->
  <div class="manager">
    <!-- ~ 已接入提供商列表 -->
    <div class="provider-list">
      <!-- 官方内置账号 -->
      <div class="provider-card is-account">
        <div class="provider-row">
          <span class="provider-icon is-brand">
            <img :src="icon" width="22" height="22" alt="" />
          </span>
          <div class="provider-meta">
            <div class="provider-title">
              <strong>DysonSphereBox 账号</strong>
              <span v-if="active.provider === accountProviderId" class="active-pill">当前使用</span>
            </div>
            <div class="provider-sub">
              <span class="status" :class="{ready: accountIsAuthenticated && accountAIEnabled}">
                {{ accountIsAuthenticated ? '已登录' : '未登录' }}
              </span>
              <span v-if="accountConnectionMeta">{{ accountConnectionMeta }}</span>
            </div>
          </div>
          <AccountQuotaPopover v-if="accountIsAuthenticated" placement="bottom-end" trigger="hover" />
        </div>
      </div>

      <!-- 已绑定的 DeepSeek Harness -->
      <div v-if="dshBoundOrBusy" class="provider-card">
        <div class="provider-row">
          <span class="provider-icon" aria-hidden="true"><KeyRound :size="17" /></span>
          <div class="provider-meta">
            <div class="provider-title">
              <strong>DeepSeek Harness</strong>
              <span v-if="active.provider === dshProviderId" class="active-pill">当前使用</span>
            </div>
            <div v-if="dshPending === 'login'" class="provider-sub">正在准备官方组件，请在浏览器中完成授权…</div>
            <template v-else-if="dshSnapshot?.status === 'connected'">
              <div class="provider-sub">
                <span class="status ready">已绑定 {{ dshSnapshot.name }}</span>
                <span> · 充值余额 {{ dshSnapshot.balance || '暂不可用' }}<template v-if="dshSnapshot.bonus"> · 赠金 {{ dshSnapshot.bonus }}</template></span>
              </div>
            </template>
            <div v-else class="provider-sub">凭证已保存，账号待验证</div>
            <div v-if="dshError" class="provider-error" role="alert">{{ dshError }}</div>
          </div>
          <div class="provider-actions">
            <n-button v-if="dshPending === 'login'" size="small" @click="manageDSH('cancel')">取消</n-button>
            <template v-else>
              <n-button size="small" :loading="dshPending === 'status'" :disabled="!!dshPending" @click="manageDSH('status')">
                刷新
              </n-button>
              <n-popconfirm @positive-click="manageDSH('logout')">
                <template #trigger>
                  <n-button size="small" :disabled="!!dshPending" :loading="dshPending === 'logout'">解绑</n-button>
                </template>
                确认退出盒子绑定的 DeepSeek 账号？
              </n-popconfirm>
            </template>
          </div>
        </div>

        <!-- ~ DeepSeek 模型选择：绑定后读取官方模型目录，选定后显式切换主控 -->
        <div v-if="dshSnapshot?.status === 'connected'" class="dsh-models">
          <div class="dsh-models-head">
            <span class="field-label">模型（{{ dshModels.length }}）</span>
            <n-button
              size="tiny"
              quaternary
              :loading="dshModelsLoading"
              :disabled="!!dshPending"
              @click="fetchDSHList"
            >
              <template #icon><RefreshCw :size="12" /></template>
              {{ dshModels.length ? '刷新模型列表' : '获取模型列表' }}
            </n-button>
          </div>
          <div v-if="dshModelsError" class="provider-error" role="alert">{{ dshModelsError }}</div>
          <div v-else-if="dshModels.length" class="dsh-picker">
            <n-select
              v-model:value="dshModelChoice"
              size="small"
              filterable
              :options="dshModelOptions"
              placeholder="选择模型"
            />
            <n-select
              v-model:value="dshEffortChoice"
              size="small"
              :options="dshEffortOptions"
              :disabled="!dshEffortOptions.length"
              placeholder="思考等级"
            />
            <n-button
              size="small"
              type="primary"
              :loading="dshSaving"
              :disabled="!dshModelChoice || dshSaving || dshModelActive"
              @click="activateDSH"
            >
              设为当前
            </n-button>
          </div>
          <div v-else class="provider-sub">
            {{ dshModelsLoading ? '正在获取模型列表…' : dshModelsLoaded ? '暂无可用模型，请稍后刷新或重新绑定账号。' : '点击「获取模型列表」加载当前账号可用模型。' }}
          </div>
          <div v-if="active.provider === dshProviderId" class="provider-sub">当前使用 · {{ active.model }}</div>
        </div>
      </div>

      <!-- 已激活或运行中的本地模型 -->
      <LocalModel v-if="localActiveOrRunning" />

      <!-- 已配置的第三方 / 自定义 API 提供商（点击编辑原地展开） -->
      <div
        v-for="p in orderedProviders"
        :key="p.provider"
        class="provider-card"
        :class="{'is-editing': editingProviderId === p.provider}"
      >
        <div class="provider-row">
          <span class="provider-icon" aria-hidden="true"><Server :size="17" /></span>
          <div class="provider-meta">
            <div class="provider-title">
              <strong>{{ p.label || findAgentProvider(p.provider).label }}</strong>
              <span v-if="p.provider === active.provider" class="active-pill">当前使用</span>
            </div>
            <div class="provider-sub">
              <span class="status" :class="{ready: p.hasApiKey || p.environment}">
                {{ p.hasApiKey ? '已配置' : p.environment ? '环境变量认证' : '未配置密钥' }}
              </span>
              <span> · {{ modelCount(p) }} 个模型</span>
            </div>
          </div>
          <n-button size="small" @click="toggleEditProvider(p.provider)">
            {{ editingProviderId === p.provider ? '收起' : '编辑' }}
          </n-button>
        </div>

        <div v-if="editingProviderId === p.provider" class="inline-edit-body">
          <ProviderApiForm
            :profile="p"
            @cancel="editingProviderId = ''"
            @saved="handleApiUpdated"
          />
        </div>
      </div>
    </div>

    <!-- ~ 统一新增区：收起时为触发条，展开后通过「服务厂商」单一下拉统一切换所有类型 -->
    <button
      v-if="!addOpen"
      type="button"
      class="add-trigger"
      @click="openAddPanel"
    >
      <Plus :size="15" aria-hidden="true" />
      <span>添加模型提供商</span>
    </button>

    <section
      v-else
      class="add-panel"
      aria-label="添加模型提供商"
    >
      <header class="add-panel-head">
        <strong class="add-panel-title">添加模型提供商</strong>
        <button
          type="button"
          class="panel-close"
          title="收起"
          aria-label="收起添加模型提供商表单"
          @click="closeAddPanel"
        >
          <X :size="15" aria-hidden="true" />
        </button>
      </header>

      <div class="add-panel-body">
        <!-- DeepSeek Harness 专属表单 -->
        <div v-if="selectedVendor === DSH_VENDOR" class="dsh-form">
          <div class="dsh-fields">
            <div class="field-grid">
              <div class="field">
                <span class="field-label">服务厂商</span>
                <n-select
                  v-model:value="selectedVendor"
                  :options="vendorOptions"
                  size="small"
                />
              </div>

              <div class="field">
                <span class="field-label">账号状态</span>
                <div class="readonly-field">
                  <span
                    class="status-dot"
                    :class="{'is-ready': dshSnapshot?.status === 'connected'}"
                  />
                  <span class="readonly-text">{{ dshStatusText }}</span>
                </div>
              </div>
            </div>

            <div class="field">
              <span class="field-label">账户余额</span>
              <div class="readonly-field type-display">
                <span class="readonly-text">{{ dshBalanceText }}</span>
              </div>
            </div>

            <div v-if="dshError" class="provider-error" role="alert">{{ dshError }}</div>
            <p v-else class="inline-note">
              使用官方账号浏览器授权，无需 API Key；绑定后在列表卡片内选择模型即可切换主控。
            </p>
          </div>

          <div class="panel-footer">
            <div class="panel-footer-left">
              <n-button
                v-if="dshPending !== 'login'"
                size="small"
                quaternary
                :loading="dshPending === 'status'"
                :disabled="!!dshPending"
                @click="manageDSH('status')"
              >
                <template #icon><RefreshCw :size="12" /></template>
                刷新状态
              </n-button>
            </div>

            <div class="panel-footer-right">
              <n-button size="small" @click="closeAddPanel">取消</n-button>
              <n-button v-if="dshPending === 'login'" size="small" @click="manageDSH('cancel')">取消授权</n-button>
              <n-popconfirm
                v-else-if="dshSnapshot && dshSnapshot.status !== 'signed-out'"
                @positive-click="manageDSH('logout')"
              >
                <template #trigger>
                  <n-button size="small" type="error" secondary :disabled="!!dshPending" :loading="dshPending === 'logout'">
                    解绑账号
                  </n-button>
                </template>
                确认退出盒子绑定的 DeepSeek 账号？
              </n-popconfirm>
              <n-popconfirm v-else @positive-click="startDSHLogin">
                <template #trigger>
                  <n-button size="small" type="primary" :disabled="!!dshPending">绑定账号</n-button>
                </template>
                <div class="max-w-xs">
                  首次绑定将通过本机 npm 下载官方 DSH 账号组件和独立 Node 运行环境（Windows x64），凭证由官方组件保存在当前 Windows 用户目录。继续打开浏览器授权？
                </div>
              </n-popconfirm>
            </div>
          </div>
        </div>

        <!-- 本地模型专属表单 -->
        <LocalModel
          v-else-if="selectedVendor === LOCAL_VENDOR"
          embedded
          @activated="closeAddPanel"
          @cancel="closeAddPanel"
        >
          <template #vendor>
            <span class="field-label">服务厂商</span>
            <n-select
              v-model:value="selectedVendor"
              :options="vendorOptions"
              size="small"
            />
          </template>
        </LocalModel>

        <!-- API 提供商表单（内置预设与自定义 OpenAI 兼容 API） -->
        <ProviderApiForm
          v-else
          creating
          :preset="selectedVendor"
          @cancel="closeAddPanel"
          @saved="handleApiCreated"
        >
          <template #vendor>
            <span class="field-label">服务厂商</span>
            <n-select
              v-model:value="selectedVendor"
              :options="vendorOptions"
              size="small"
            />
          </template>
        </ProviderApiForm>
      </div>
    </section>
  </div>
</template>

<style scoped lang="scss">
.manager {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 16px;
  font-size: 13.5px;
}

.provider-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.provider-card {
  border: 1px solid var(--ds-border-default);
  border-radius: 8px;
  padding: 12px 14px;
  background: color-mix(in srgb, var(--ds-bg-panel) 55%, transparent);
  transition: border-color 150ms ease, background-color 150ms ease;

  &.is-account {
    background: color-mix(in srgb, var(--ds-bg-panel-elevated) 72%, transparent);
  }

  &.is-editing {
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel);
  }
}

.provider-row {
  display: flex;
  align-items: center;
  gap: 12px;
}

.provider-icon {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 34px;
  height: 34px;
  border-radius: 7px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);

  &.is-brand {
    padding: 4px;
  }
}

.provider-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.provider-title {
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

.active-pill {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
  font-size: 11px;
  font-weight: 500;
}

.provider-sub {
  font-size: 12px;
  color: var(--ds-text-secondary);
  overflow-wrap: anywhere;
}

.provider-actions {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 6px;
}

.provider-error {
  font-size: 12px;
  color: var(--ds-error);
  overflow-wrap: anywhere;
}

.status::before {
  content: '';
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ds-text-muted);
  margin-right: 6px;
  vertical-align: 0.5px;
}

.status.ready::before {
  background: var(--ds-success);
}

.inline-edit-body {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--ds-border-subtle);
}

// =============== DeepSeek 模型选择区 ===============
.dsh-models {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.dsh-models-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.dsh-picker {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 116px auto;
  gap: 8px;
}

@media (max-width: 560px) {
  .dsh-picker {
    grid-template-columns: minmax(0, 1fr);
  }
}

// =============== 统一添加触发条 ===============
.add-trigger {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  height: 38px;
  padding: 0 14px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 8px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 150ms ease, background-color 150ms ease, color 150ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

// =============== 原地展开的统一新增面板 ===============
.add-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px 14px;
  border: 1px solid var(--ds-border-default);
  border-radius: 8px;
  background: var(--ds-bg-panel);
  animation: panel-enter 160ms cubic-bezier(0.22, 1, 0.36, 1);
}

.add-panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.add-panel-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.panel-close {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }
}

.add-panel-body {
  display: flex;
  flex-direction: column;
  min-height: 186px;
}

// =============== DeepSeek Harness 专属表单 ===============
.dsh-form {
  display: flex;
  flex: 1;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
}

.dsh-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.field-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 12px;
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
  font-variant-numeric: tabular-nums;
  min-width: 0;
}

.readonly-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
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

.inline-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--ds-text-muted);
}

.panel-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--ds-border-subtle);
}

.panel-footer-left,
.panel-footer-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.panel-footer-right {
  margin-left: auto;
}

@keyframes panel-enter {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@media (max-width: 600px) {
  .field-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

:global(.ds-page-animations-off) .add-panel {
  animation: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .add-panel {
    animation: none !important;
  }
}
</style>
