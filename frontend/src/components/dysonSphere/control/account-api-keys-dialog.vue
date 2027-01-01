<script setup lang="ts">
import {
  AlertTriangle,
  Check,
  Clock3,
  Copy,
  Heart,
  KeyRound,
  Plus,
  RotateCw,
  ShieldAlert,
  ShieldOff,
  Trash2,
  X,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {
  formatShortDate,
  formatShortDateTime,
} from '../../../composables/agent/account-ai-format'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {openSponsorModal, sponsorModalOpen} from '../../../composables/system/useSponsorModal'
import {
  parseAgentError,
  type AccountAIAPIKeyItem,
} from '../../../services/agent'
import {
  accountIsAuthenticated,
  accountSessionKey,
  verifiedAccountSession,
} from '../../../services/system/account'
import {
  loadServerAddress,
  serverAddressReady,
  serverEffectiveAddress,
} from '../../../services/system/server'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 个人外部 OpenAI API 密钥管理弹窗 ===============
// 说明：集中展示 OpenAI 兼容接入地址（Base URL）、开放状态提示、新建个人密钥表单、
//       一次性明文密钥安全提示区与脱敏密钥清单。
// 交互：打开时静默拉取最新密钥清单；创建后仅在本次会话弹窗内一次性展示明文 secretKey 并提供一键复制；
//       吊销需经二次确认，成功后立即同步列表状态。
// 边界：严禁持久化或向共享 store 写入 secretKey；关闭弹窗或切换账号时立即清空内存中的明文副本。

const props = defineProps<{
  readonly show: boolean
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
}>()

interface EphemeralSecretState {
  readonly name: string
  readonly keyPrefix: string
  readonly secretKey: string
}

const VALID_DAYS_OPTIONS = [
  {label: '永久有效', value: 0},
  {label: '30 天', value: 30},
  {label: '90 天', value: 90},
  {label: '365 天', value: 365},
]

const message = useMessage()
const {
  quota,
  accountAIEnabled,
  availableTokens,
  apiKeys,
  refreshAccountQuota,
  refreshAccountAPIKeys,
  createPersonalAPIKey,
  revokePersonalAPIKey,
} = useAccountAIQuota()

const isQuotaExhausted = computed(() => (
  accountIsAuthenticated.value
  && accountAIEnabled.value
  && quota.loaded
  && availableTokens.value <= 0
))

const keyName = ref('')
const validDays = ref<number>(90)
const creating = ref(false)
const revokingId = ref('')
const createdSecret = ref<EphemeralSecretState | null>(null)
const copiedBaseUrl = ref(false)
const copiedSecret = ref(false)

let baseUrlCopyTimer: ReturnType<typeof setTimeout> | null = null
let secretCopyTimer: ReturnType<typeof setTimeout> | null = null

// =============== 状态判定与派生 ===============
// 说明：区分生效中、已过期与已吊销三态，仅将未吊销且未过期的密钥计入当前占用配额。
function isKeyExpired(item: AccountAIAPIKeyItem): boolean {
  if (!item.expiresAt) return false
  const date = new Date(item.expiresAt)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return false
  return date.getTime() <= Date.now()
}

function resolveKeyStatus(item: AccountAIAPIKeyItem): 'active' | 'expired' | 'revoked' {
  if (item.status === 'revoked') return 'revoked'
  if (isKeyExpired(item)) return 'expired'
  return 'active'
}

function keyStatusLabel(item: AccountAIAPIKeyItem): string {
  const status = resolveKeyStatus(item)
  if (status === 'revoked') return '已吊销'
  if (status === 'expired') return '已过期'
  return '生效中'
}

const activeKeyCount = computed(() => (
  apiKeys.list.filter((item) => resolveKeyStatus(item) === 'active').length
))

const maxKeysLimit = computed(() => (
  apiKeys.maxKeysPerUser > 0 ? apiKeys.maxKeysPerUser : 5
))

const limitReached = computed(() => (
  apiKeys.loaded && apiKeys.apiKeysEnabled && activeKeyCount.value >= maxKeysLimit.value
))

const createDisabled = computed(() => (
  !accountIsAuthenticated.value
  || !apiKeys.apiKeysEnabled
  || limitReached.value
  || creating.value
))

const canSubmitCreate = computed(() => {
  const trimmed = keyName.value.trim()
  return !createDisabled.value && trimmed.length >= 1 && trimmed.length <= 64
})

// deriveOpenAIBaseUrl 根据有效账号服务器基址派生 OpenAI 兼容接口地址，规则与 Go 端 accountAIBaseURL 对齐。
function deriveOpenAIBaseUrl(rawServerBase: string): string {
  const trimmed = rawServerBase.trim().replace(/\/+$/, '')
  if (!trimmed) return ''
  try {
    const parsed = new URL(trimmed)
    const isHttps = parsed.protocol === 'https:'
    const isLoopbackHttp = parsed.protocol === 'http:'
      && (parsed.hostname === '127.0.0.1' || parsed.hostname.toLowerCase() === 'localhost')
    if (
      !parsed.hostname
      || parsed.username
      || parsed.password
      || parsed.search
      || parsed.hash
      || (!isHttps && !isLoopbackHttp)
    ) {
      return ''
    }
    const basePath = parsed.pathname.replace(/\/+$/, '')
    const apiPath = basePath.endsWith('/client/ai/v1') ? basePath : `${basePath}/client/ai/v1`
    return `${parsed.protocol}//${parsed.host}${apiPath}`
  } catch {
    return ''
  }
}

const resolvedBaseUrl = computed(() => {
  const remoteBase = apiKeys.baseUrl.trim()
  if (remoteBase) return remoteBase
  if (!accountIsAuthenticated.value) return ''
  const sessionServer = verifiedAccountSession.value?.serverKey?.trim() ?? ''
  const fallbackServer = sessionServer || (serverAddressReady.value ? serverEffectiveAddress.value : '')
  return deriveOpenAIBaseUrl(fallbackServer)
})

const displayBaseUrl = computed(() => {
  if (resolvedBaseUrl.value) return resolvedBaseUrl.value
  if (!accountIsAuthenticated.value) return '登录后显示本服 OpenAI 兼容地址'
  if (apiKeys.loading) return '正在读取本服 OpenAI 兼容地址…'
  return '暂未获取到本服 OpenAI 兼容地址'
})

// =============== 剪贴板复制辅助 ===============
// 说明：优先调用标准 Clipboard API，不可用时回退至临时只读文本框复制，兼容 WebView2 与桌面预览。
async function copyText(text: string): Promise<boolean> {
  if (!text) return false
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 降级到 execCommand 兜底
  }
  try {
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.setAttribute('readonly', '')
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    textarea.style.pointerEvents = 'none'
    document.body.appendChild(textarea)
    textarea.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(textarea)
    return ok
  } catch {
    return false
  }
}

async function handleCopyBaseUrl(): Promise<void> {
  const targetUrl = resolvedBaseUrl.value
  if (!targetUrl) return
  const ok = await copyText(targetUrl)
  if (!ok) {
    message.error('复制接入地址失败，请手动选中复制')
    return
  }
  copiedBaseUrl.value = true
  if (baseUrlCopyTimer) clearTimeout(baseUrlCopyTimer)
  baseUrlCopyTimer = setTimeout(() => {
    copiedBaseUrl.value = false
    baseUrlCopyTimer = null
  }, 1800)
  message.success('已复制 OpenAI 接入地址')
}

async function handleCopySecret(): Promise<void> {
  const secret = createdSecret.value?.secretKey
  if (!secret) return
  const ok = await copyText(secret)
  if (!ok) {
    message.error('复制密钥失败，请手动选中上方明文复制')
    return
  }
  copiedSecret.value = true
  if (secretCopyTimer) clearTimeout(secretCopyTimer)
  secretCopyTimer = setTimeout(() => {
    copiedSecret.value = false
    secretCopyTimer = null
  }, 2000)
  message.success('已复制个人 API 密钥，请妥善保存')
}

// =============== 密钥创建、吊销与刷新 ===============
function clearEphemeralSecret(): void {
  createdSecret.value = null
  copiedSecret.value = false
  if (secretCopyTimer) {
    clearTimeout(secretCopyTimer)
    secretCopyTimer = null
  }
}

async function handleRefresh(): Promise<void> {
  await refreshAccountAPIKeys(true)
}

async function handleCreate(): Promise<void> {
  const trimmed = keyName.value.trim()
  if (!trimmed) {
    message.warning('请输入 1~64 字的密钥名称')
    return
  }
  if (trimmed.length > 64) {
    message.warning('密钥名称不能超过 64 个字符')
    return
  }
  if (!canSubmitCreate.value) return

  creating.value = true
  try {
    const result = await createPersonalAPIKey(trimmed, validDays.value)
    keyName.value = ''
    if (result?.secretKey) {
      createdSecret.value = {
        name: result.key?.name || trimmed,
        keyPrefix: result.key?.keyPrefix || '',
        secretKey: result.secretKey,
      }
      copiedSecret.value = false
    }
    message.success('个人 API 密钥已创建，请立即复制保存明文')
  } catch (cause) {
    message.error(parseAgentError(cause))
  } finally {
    creating.value = false
  }
}

async function handleRevoke(item: AccountAIAPIKeyItem): Promise<void> {
  const id = String(item.id)
  if (!id || revokingId.value) return
  revokingId.value = id
  try {
    await revokePersonalAPIKey(id)
    if (createdSecret.value && item.keyPrefix && createdSecret.value.keyPrefix === item.keyPrefix) {
      clearEphemeralSecret()
    }
    message.success(`已吊销密钥「${item.name}」`)
  } catch (cause) {
    message.error(parseAgentError(cause))
  } finally {
    if (revokingId.value === id) revokingId.value = ''
  }
}

function handleClose(): void {
  emit('update:show', false)
}

function handleOpenSponsor(): void {
  emit('update:show', false)
  openSponsorModal()
}

// =============== 生命周期与安全清理 ===============
watch(sponsorModalOpen, (opened) => {
  if (opened && props.show) {
    emit('update:show', false)
  }
})

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      if (accountIsAuthenticated.value) {
        if (!serverAddressReady.value) {
          void loadServerAddress()
        }
        void refreshAccountQuota(false)
        void refreshAccountAPIKeys(true)
      }
      return
    }
    clearEphemeralSecret()
    copiedBaseUrl.value = false
    keyName.value = ''
  },
  {immediate: true},
)

watch(accountSessionKey, () => {
  clearEphemeralSecret()
  keyName.value = ''
  revokingId.value = ''
})

onBeforeUnmount(() => {
  clearEphemeralSecret()
  if (baseUrlCopyTimer) {
    clearTimeout(baseUrlCopyTimer)
    baseUrlCopyTimer = null
  }
})
</script>

<template>
  <!-- ~ 个人外部 OpenAI API 密钥管理弹窗 -->
  <!-- * 说明：向已登录账号提供标准 OpenAI Base URL、新建个人密钥、一次性明文展示与已有密钥吊销能力 -->
  <!-- * 交互：打开后自动同步密钥状态；支持复制 Base URL 与一次性明文密钥；吊销操作经二次确认防误触 -->
  <!-- * 依赖：useAccountAIQuota 密钥状态及 Wails AgentService 密钥绑定 -->
  <!-- * 边界：服务端关闭外部密钥时降级展示柔和提示；关闭弹窗或切换账号立即销毁明文密钥副本 -->
  <n-modal
    :show="props.show"
    preset="card"
    :mask-closable="!creating && !revokingId"
    :close-on-esc="!creating && !revokingId"
    style="width: min(640px, calc(100vw - 32px));"
    @update:show="emit('update:show', $event)"
  >
    <template #header>
      <div class="apikeys-modal-header">
        <KeyRound :size="16" class="apikeys-header-icon" aria-hidden="true" />
        <span class="apikeys-header-title">对外 OpenAI API 密钥</span>
        <span v-if="apiKeys.loaded && apiKeys.apiKeysEnabled" class="apikeys-quota-badge type-display">
          生效 {{ activeKeyCount }} / {{ maxKeysLimit }}
        </span>
      </div>
    </template>

    <template #header-extra>
      <button
        type="button"
        class="apikeys-refresh-btn"
        :disabled="apiKeys.loading || !accountIsAuthenticated"
        title="刷新密钥列表"
        aria-label="刷新密钥列表"
        @click="handleRefresh"
      >
        <RotateCw :size="14" :class="{'apikeys-spin': apiKeys.loading}" aria-hidden="true" />
      </button>
    </template>

    <div class="apikeys-body">
      <!-- ~ 本服 OpenAI 兼容地址区 -->
      <!-- * 说明：优先展示接口返回的 OpenAI v1 基址，未拉取成功时按当前账号服务器基址派生，未登录时显示明确引导文案 -->
      <!-- * 交互：点击复制按钮切换完成反馈并提示；无可用地址时禁用复制 -->
      <!-- * 依赖：apiKeys.baseUrl、verifiedAccountSession、serverEffectiveAddress -->
      <!-- * 边界：真实地址采用等宽字体并支持横向平滑滚动，引导文案保持中文界面字体，不挤压按钮或撑破弹窗宽度 -->
      <section class="apikeys-section" aria-label="本服 OpenAI 兼容地址">
        <div class="apikeys-section-head">
          <strong class="apikeys-section-title">本服 OpenAI 兼容地址（Base URL）</strong>
          <span class="apikeys-client-hint">供 Cherry Studio · Cursor · OpenAI SDK 调用本账号额度</span>
        </div>
        <div class="apikeys-url-bar">
          <code
            class="apikeys-url-value"
            :class="resolvedBaseUrl ? 'type-mono' : 'is-placeholder'"
            :title="displayBaseUrl"
          >{{ displayBaseUrl }}</code>
          <n-button
            size="small"
            secondary
            class="apikeys-copy-btn"
            :disabled="!resolvedBaseUrl"
            @click="handleCopyBaseUrl"
          >
            <template #icon>
              <Check v-if="copiedBaseUrl" :size="13" aria-hidden="true" />
              <Copy v-else :size="13" aria-hidden="true" />
            </template>
            {{ copiedBaseUrl ? '已复制' : '复制地址' }}
          </n-button>
        </div>
        <p class="apikeys-section-note">
          在第三方客户端（如 Cursor、Cherry Studio）中选择 OpenAI 兼容模式，填入上方地址与下方生成的个人密钥（Bearer Token），即可在外部客户端共享当前 DysonSphereBox 账号的开放模型与 Token 额度。
        </p>
      </section>

      <!-- ~ 账号可用额度为 0 提示条 -->
      <div v-if="isQuotaExhausted" class="apikeys-quota-banner" role="status">
        <div class="apikeys-quota-copy">
          <AlertTriangle :size="14" class="apikeys-quota-icon" aria-hidden="true" />
          <span>当前账号可用 AI 额度为 0，外部客户端使用密钥调用时会提示余额不足。</span>
        </div>
        <button type="button" class="apikeys-sponsor-btn" @click="handleOpenSponsor">
          <Heart :size="11.5" aria-hidden="true" />
          <span>前往赞助</span>
        </button>
      </div>

      <!-- ~ 首次加载与错误态 -->
      <div v-if="!accountIsAuthenticated" class="apikeys-state-box">
        <ShieldOff :size="16" aria-hidden="true" />
        <span>请先登录 DysonSphereBox 账号后再管理对外 API 密钥。</span>
      </div>

      <div v-else-if="apiKeys.loading && !apiKeys.loaded" class="apikeys-state-box">
        <OrbitalLoader size="xs" inline label="正在加载个人密钥配置…" />
      </div>

      <div v-else-if="apiKeys.error && !apiKeys.loaded" class="apikeys-state-box is-error" role="alert">
        <AlertTriangle :size="16" aria-hidden="true" />
        <span class="apikeys-state-text">{{ apiKeys.error }}</span>
        <n-button size="tiny" secondary @click="handleRefresh">重试</n-button>
      </div>

      <!-- ~ 服务端未开放对外 API 调用态 -->
      <div v-else-if="!apiKeys.apiKeysEnabled" class="apikeys-disabled-banner" role="status">
        <ShieldOff :size="16" class="apikeys-disabled-icon" aria-hidden="true" />
        <div class="apikeys-disabled-content">
          <strong>服务端暂未开放对外 API 调用</strong>
          <p>当前服务端仅允许在 DysonSphereBox 桌面端内使用账号 AI，不支持通过个人密钥在外部客户端调用；你仍可在下方自由添加自己的第三方模型提供商。</p>
        </div>
      </div>

      <!-- ~ 开放态：一次性明文展示 + 新建表单 + 脱敏密钥清单 -->
      <template v-else>
        <!-- ~ 一次性明文安全提示区 -->
        <!-- * 说明：新建密钥成功后仅此一次展示完整 secretKey，强调关闭后无法再次查看 -->
        <!-- * 交互：支持一键复制明文与手动确认收起 -->
        <!-- * 依赖：组件局部 createdSecret 状态 -->
        <!-- * 边界：关闭弹窗、切号或吊销对应密钥时自动销毁明文 -->
        <section v-if="createdSecret" class="apikeys-secret-banner" role="alert" aria-live="polite">
          <div class="apikeys-secret-head">
            <div class="apikeys-secret-title">
              <ShieldAlert :size="15" aria-hidden="true" />
              <strong>新密钥「{{ createdSecret.name }}」已生成 · 仅此一次展示明文</strong>
            </div>
            <button
              type="button"
              class="apikeys-secret-dismiss"
              title="我已保存，收起明文"
              aria-label="收起明文密钥提示"
              @click="clearEphemeralSecret"
            >
              <X :size="14" aria-hidden="true" />
            </button>
          </div>
          <p class="apikeys-secret-desc">
            请立即复制并妥善保存在安全位置。关闭弹窗或离开本页后，服务端与客户端均无法再次查看此完整密钥。
          </p>
          <div class="apikeys-secret-box">
            <code class="apikeys-secret-code type-mono">{{ createdSecret.secretKey }}</code>
            <n-button
              size="small"
              type="primary"
              class="apikeys-copy-btn"
              @click="handleCopySecret"
            >
              <template #icon>
                <Check v-if="copiedSecret" :size="13" aria-hidden="true" />
                <Copy v-else :size="13" aria-hidden="true" />
              </template>
              {{ copiedSecret ? '已复制密钥' : '一键复制' }}
            </n-button>
          </div>
        </section>

        <!-- ~ 新建密钥表单 -->
        <!-- * 说明：收集 1~64 字名称与有效期选项，提交后生成新密钥 -->
        <!-- * 交互：回车或点击按钮提交；达到数量上限时自动禁用并展示清晰说明 -->
        <!-- * 依赖：keyName、validDays、limitReached、creating -->
        <!-- * 边界：仅计算未吊销且未过期的生效密钥数量作为配额上限 -->
        <section class="apikeys-section" aria-label="新建个人 API 密钥">
          <div class="apikeys-section-head">
            <strong class="apikeys-section-title">创建新密钥</strong>
            <span class="apikeys-limit-hint type-display">上限 {{ maxKeysLimit }} 个生效密钥</span>
          </div>
          <form class="apikeys-create-form" @submit.prevent="handleCreate">
            <n-input
              v-model:value="keyName"
              size="small"
              maxlength="64"
              clearable
              :disabled="createDisabled"
              placeholder="密钥名称（1~64 字，如 Cherry Studio）"
              :input-props="{'aria-label': '密钥名称'}"
            />
            <n-select
              v-model:value="validDays"
              size="small"
              :options="VALID_DAYS_OPTIONS"
              :disabled="createDisabled"
              aria-label="密钥有效期"
            />
            <n-button
              size="small"
              type="primary"
              attr-type="submit"
              class="apikeys-create-submit"
              :loading="creating"
              :disabled="!canSubmitCreate"
            >
              <template #icon><Plus :size="14" aria-hidden="true" /></template>
              生成密钥
            </n-button>
          </form>
          <p v-if="limitReached" class="apikeys-limit-warning" role="status">
            已达到个人密钥数量上限（{{ maxKeysLimit }} 个），请先吊销不再使用的密钥后再新建。
          </p>
        </section>

        <!-- ~ 已有密钥脱敏清单 -->
        <!-- * 说明：展示所有已有密钥的名称、脱敏前缀、状态、过期时间、最近使用时间与二次确认吊销入口 -->
        <!-- * 交互：点击「吊销」弹出轻量二次确认气泡，确认后立即失效 -->
        <!-- * 依赖：apiKeys.list、revokingId -->
        <!-- * 边界：仅展示脱敏前缀，绝不展示完整明文；已吊销密钥只读保留审计留痕 -->
        <section class="apikeys-section apikeys-list-section" aria-label="已有个人 API 密钥清单">
          <div class="apikeys-section-head">
            <strong class="apikeys-section-title">已有密钥</strong>
            <span class="apikeys-limit-hint type-display">共 {{ apiKeys.list.length }} 条</span>
          </div>

          <div v-if="apiKeys.error" class="apikeys-inline-error" role="alert">
            <span>{{ apiKeys.error }}</span>
            <button type="button" class="apikeys-inline-retry" @click="handleRefresh">重试</button>
          </div>

          <div v-if="!apiKeys.list.length" class="apikeys-empty">
            尚未创建对外 API 密钥，填写上方名称后即可生成。
          </div>

          <ul v-else class="apikeys-list">
            <li
              v-for="item in apiKeys.list"
              :key="String(item.id)"
              class="apikeys-row"
              :class="`is-${resolveKeyStatus(item)}`"
            >
              <div class="apikeys-row-main">
                <div class="apikeys-row-top">
                  <span class="apikeys-row-name" :title="item.name">{{ item.name }}</span>
                  <span class="apikeys-status-pill" :class="`is-${resolveKeyStatus(item)}`">
                    {{ keyStatusLabel(item) }}
                  </span>
                </div>
                <div class="apikeys-row-meta">
                  <code class="apikeys-prefix type-mono">{{ item.keyPrefix }}</code>
                  <span class="apikeys-meta-sep" aria-hidden="true">·</span>
                  <span class="apikeys-meta-item">
                    <Clock3 :size="11" aria-hidden="true" />
                    {{ item.expiresAt ? `${formatShortDate(item.expiresAt)} 到期` : '永久有效' }}
                  </span>
                  <span class="apikeys-meta-sep" aria-hidden="true">·</span>
                  <span class="apikeys-meta-item">
                    {{ item.lastUsedAt ? `最近使用 ${formatShortDateTime(item.lastUsedAt)}` : '尚未使用' }}
                  </span>
                </div>
              </div>
              <div class="apikeys-row-action">
                <n-popconfirm
                  v-if="item.status !== 'revoked'"
                  positive-text="确认吊销"
                  negative-text="取消"
                  @positive-click="handleRevoke(item)"
                >
                  <template #trigger>
                    <n-button
                      size="tiny"
                      secondary
                      type="error"
                      :loading="revokingId === String(item.id)"
                      :disabled="Boolean(revokingId)"
                    >
                      <template #icon><Trash2 :size="12" aria-hidden="true" /></template>
                      吊销
                    </n-button>
                  </template>
                  确认吊销密钥「{{ item.name }}」？吊销后使用该密钥的外部客户端将立即失效，此操作不可恢复。
                </n-popconfirm>
                <span v-else class="apikeys-revoked-caption">已失效</span>
              </div>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <template #footer>
      <div class="apikeys-footer">
        <span class="apikeys-footer-tip">个人密钥仅用于外部客户端调用账号 AI 开放接口（/client/ai/v1/*），无法访问社区或账号资料。</span>
        <n-button size="small" secondary :disabled="creating || Boolean(revokingId)" @click="handleClose">
          关闭
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
.apikeys-modal-header {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.apikeys-header-icon {
  flex: none;
  color: var(--ds-brand);
}

.apikeys-header-title {
  font-size: 15px;
  font-weight: 700;
  color: var(--ds-text-primary);
}

.apikeys-quota-badge {
  flex: none;
  padding: 1px 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.4;
}

.apikeys-refresh-btn {
  display: inline-grid;
  place-items: center;
  width: 26px;
  height: 26px;
  margin-right: 4px;
  padding: 0;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease, border-color 140ms ease;

  &:hover:enabled {
    color: var(--ds-text-primary);
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &:disabled {
    opacity: 0.45;
    cursor: default;
  }
}

.apikeys-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  font-size: 12.5px;
  color: var(--ds-text-primary);
}

.apikeys-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 11px 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.apikeys-section-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 4px 10px;
}

.apikeys-section-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.apikeys-client-hint,
.apikeys-limit-hint {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.apikeys-url-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.apikeys-url-value {
  flex: 1 1 auto;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-size: 12px;
  line-height: 1.5;
  user-select: all;

  &.is-placeholder {
    font-family: var(--ds-font-ui);
    color: var(--ds-text-muted);
    user-select: none;
  }
}

.apikeys-copy-btn {
  flex: none;
}

.apikeys-section-note {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.55;
}

.apikeys-quota-banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  padding: 9px 11px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 11.5px;
  line-height: 1.45;
}

.apikeys-quota-copy {
  display: inline-flex;
  flex: 1 1 260px;
  align-items: flex-start;
  gap: 6px;
  min-width: 0;
}

.apikeys-quota-icon {
  flex: none;
  margin-top: 2px;
}

.apikeys-sponsor-btn {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  height: 24px;
  margin-left: auto;
  padding: 0 9px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 4px;
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, transform 110ms ease-out;

  &:hover {
    border-color: var(--ds-warning);
    background: color-mix(in srgb, var(--ds-warning-bg) 145%, var(--ds-bg-panel-elevated));
  }

  &:active {
    transform: scale(0.97);
  }
}

.apikeys-state-box {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 18px 14px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12.5px;

  &.is-error {
    justify-content: space-between;
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.apikeys-state-text {
  flex: 1 1 auto;
  min-width: 0;
  overflow-wrap: anywhere;
}

.apikeys-disabled-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.apikeys-disabled-icon {
  flex: none;
  margin-top: 2px;
  color: var(--ds-text-muted);
}

.apikeys-disabled-content {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;

  strong {
    font-size: 13px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  p {
    margin: 0;
    color: var(--ds-text-secondary);
    font-size: 12px;
    line-height: 1.55;
  }
}

.apikeys-secret-banner {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 11px 12px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-warning-bg) 72%, var(--ds-bg-panel));
}

.apikeys-secret-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.apikeys-secret-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--ds-warning);
  font-size: 12.5px;

  strong {
    font-weight: 700;
    overflow-wrap: anywhere;
  }
}

.apikeys-secret-dismiss {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.apikeys-secret-desc {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.5;
}

.apikeys-secret-box {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 7px 9px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.apikeys-secret-code {
  flex: 1 1 240px;
  min-width: 0;
  color: var(--ds-text-primary);
  font-size: 12px;
  font-weight: 600;
  line-height: 1.5;
  word-break: break-all;
  user-select: all;
}

.apikeys-create-form {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 124px auto;
  gap: 8px;
  align-items: center;
}

.apikeys-create-submit {
  flex: none;
  white-space: nowrap;
}

.apikeys-limit-warning {
  margin: 0;
  color: var(--ds-warning);
  font-size: 11.5px;
  line-height: 1.45;
}

.apikeys-list-section {
  gap: 6px;
}

.apikeys-inline-error {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border: 1px solid var(--ds-error-border);
  border-radius: 4px;
  background: var(--ds-error-bg);
  color: var(--ds-error);
  font-size: 11.5px;
}

.apikeys-inline-retry {
  flex: none;
  padding: 1px 7px;
  border: 1px solid currentColor;
  border-radius: 3px;
  background: transparent;
  color: inherit;
  font-size: 11px;
  cursor: pointer;

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.apikeys-empty {
  padding: 18px 8px;
  text-align: center;
  color: var(--ds-text-muted);
  font-size: 12px;
}

.apikeys-list {
  display: flex;
  flex-direction: column;
  max-height: 248px;
  margin: 0;
  padding: 0;
  list-style: none;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.apikeys-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 2px;
  border-top: 1px solid var(--ds-border-subtle);

  &:first-child {
    border-top: none;
    padding-top: 4px;
  }

  &:last-child {
    padding-bottom: 2px;
  }

  &.is-revoked {
    opacity: 0.66;
  }
}

.apikeys-row-main {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.apikeys-row-top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.apikeys-row-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-size: 13px;
  font-weight: 600;
}

.apikeys-status-pill {
  flex: none;
  padding: 0 6px;
  border-radius: 3px;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.6;
  white-space: nowrap;

  &.is-active {
    border: 1px solid var(--ds-success-border);
    background: var(--ds-success-bg);
    color: var(--ds-success);
  }

  &.is-expired {
    border: 1px solid var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.is-revoked {
    border: 1px solid var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
  }
}

.apikeys-row-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  color: var(--ds-text-muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.apikeys-prefix {
  padding: 0 5px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 1.55;
}

.apikeys-meta-sep {
  opacity: 0.45;
}

.apikeys-meta-item {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

.apikeys-row-action {
  flex: none;
}

.apikeys-revoked-caption {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.apikeys-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
}

.apikeys-footer-tip {
  flex: 1 1 240px;
  min-width: 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.45;
}

.apikeys-spin {
  animation: apikeys-spin 0.9s linear infinite;
}

@keyframes apikeys-spin {
  to {
    transform: rotate(1turn);
  }
}

@media (max-width: 540px) {
  .apikeys-create-form {
    grid-template-columns: minmax(0, 1fr);
  }
}

:global(.ds-page-animations-off) .apikeys-spin {
  animation: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .apikeys-spin {
    animation: none !important;
  }
}
</style>
