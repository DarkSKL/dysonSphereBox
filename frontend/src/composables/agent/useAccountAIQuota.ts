// =============== 账号 AI 多模型与额度共享状态 ===============
// 说明：集中维护服务端开放的官方模型清单、当前账号 Token 额度包余额与消费流水；
//       按登录会话作用域隔离，切号或登出时立即清空旧数据，避免跨账号串显。
// 使用：模型选择器、主控输入栏额度胶囊、设置页模型总览、会话完成刷新及站内信礼包领取共用此模块。
// 边界：不保存敏感凭据；未登录或桌面桥接不可用时不发起无效请求。

import {computed, reactive, watch} from 'vue'
import {
  agentBridgeAvailable,
  createAccountAIAPIKey,
  getAccountAIAPIKeys,
  getAccountAILedgers,
  getAccountAIModels,
  getAccountAIQuota,
  parseAgentError,
  revokeAccountAIAPIKey,
  type AccountAIAPIKeyItem,
  type AccountAILedgerItem,
  type AccountAIModelItem,
  type AccountAIQuotaResponse,
  type CreateAccountAIAPIKeyResponse,
} from '../../services/agent'
import {accountIsAuthenticated, accountSessionKey} from '../../services/system/account'
import {LOW_QUOTA_THRESHOLD} from './account-ai-format'

export type AccountAIQuotaTone = 'unauthenticated' | 'loading' | 'disabled' | 'exhausted' | 'low' | 'normal'

interface AccountModelsState {
  loaded: boolean
  loading: boolean
  error: string
  enabled: boolean
  defaultModel: string
  models: AccountAIModelItem[]
}

interface AccountQuotaState {
  loaded: boolean
  loading: boolean
  error: string
  data: AccountAIQuotaResponse | null
}

interface AccountLedgersState {
  loaded: boolean
  loading: boolean
  error: string
  page: number
  pageSize: number
  total: number
  list: AccountAILedgerItem[]
}

interface AccountAPIKeysState {
  loaded: boolean
  loading: boolean
  error: string
  apiKeysEnabled: boolean
  maxKeysPerUser: number
  baseUrl: string
  list: AccountAIAPIKeyItem[]
}

const accountModels = reactive<AccountModelsState>({
  loaded: false,
  loading: false,
  error: '',
  enabled: false,
  defaultModel: '',
  models: [],
})

const quota = reactive<AccountQuotaState>({
  loaded: false,
  loading: false,
  error: '',
  data: null,
})

const ledgers = reactive<AccountLedgersState>({
  loaded: false,
  loading: false,
  error: '',
  page: 1,
  pageSize: 15,
  total: 0,
  list: [],
})

const apiKeys = reactive<AccountAPIKeysState>({
  loaded: false,
  loading: false,
  error: '',
  apiKeysEnabled: false,
  maxKeysPerUser: 5,
  baseUrl: '',
  list: [],
})

let scopeEpoch = 0
let modelsSeq = 0
let quotaSeq = 0
let ledgersSeq = 0
let apiKeysSeq = 0
let inFlightModels: Promise<void> | null = null
let inFlightQuota: Promise<void> | null = null
let inFlightAPIKeys: Promise<void> | null = null

// =============== 作用域重置与会话监听 ===============
// 说明：退出登录或切换账号时递增代次并清空缓存，彻底丢弃在途旧响应。
export function resetAccountAIState(): void {
  scopeEpoch += 1
  modelsSeq += 1
  quotaSeq += 1
  ledgersSeq += 1
  apiKeysSeq += 1
  inFlightModels = null
  inFlightQuota = null
  inFlightAPIKeys = null
  accountModels.loaded = false
  accountModels.loading = false
  accountModels.error = ''
  accountModels.enabled = false
  accountModels.defaultModel = ''
  accountModels.models = []
  quota.loaded = false
  quota.loading = false
  quota.error = ''
  quota.data = null
  ledgers.loaded = false
  ledgers.loading = false
  ledgers.error = ''
  ledgers.page = 1
  ledgers.total = 0
  ledgers.list = []
  apiKeys.loaded = false
  apiKeys.loading = false
  apiKeys.error = ''
  apiKeys.apiKeysEnabled = false
  apiKeys.maxKeysPerUser = 5
  apiKeys.baseUrl = ''
  apiKeys.list = []
}

watch([accountIsAuthenticated, accountSessionKey], ([authed], [prevAuthed]) => {
  if (!authed) {
    resetAccountAIState()
    return
  }
  if (prevAuthed !== undefined) {
    resetAccountAIState()
  }
})

// =============== 远端加载动作 ===============
// 说明：内置并发合并与会话代次校验，防止面板反复开关产生冗余请求或脏写。
export async function refreshAccountModels(force = false): Promise<void> {
  if (!accountIsAuthenticated.value || !agentBridgeAvailable()) return
  if (!force && accountModels.loaded && !accountModels.error) return
  if (inFlightModels && !force) return inFlightModels

  const epoch = scopeEpoch
  const seq = ++modelsSeq
  accountModels.loading = true
  accountModels.error = ''

  let task: Promise<void> | null = null
  task = (async () => {
    try {
      const result = await getAccountAIModels()
      if (epoch !== scopeEpoch || seq !== modelsSeq) return
      accountModels.enabled = Boolean(result?.enabled)
      accountModels.defaultModel = typeof result?.defaultModel === 'string' ? result.defaultModel.trim() : ''
      accountModels.models = Array.isArray(result?.models) ? result.models : []
      accountModels.loaded = true
      accountModels.error = ''
    } catch (cause) {
      if (epoch !== scopeEpoch || seq !== modelsSeq) return
      accountModels.error = parseAgentError(cause)
    } finally {
      if (epoch === scopeEpoch && seq === modelsSeq) {
        accountModels.loading = false
      }
      if (inFlightModels === task) inFlightModels = null
    }
  })()

  inFlightModels = task
  return task
}

export async function refreshAccountQuota(force = false): Promise<void> {
  if (!accountIsAuthenticated.value || !agentBridgeAvailable()) return
  if (!force && quota.loaded && !quota.error) return
  if (inFlightQuota && !force) return inFlightQuota

  const epoch = scopeEpoch
  const seq = ++quotaSeq
  quota.loading = true
  quota.error = ''

  let task: Promise<void> | null = null
  task = (async () => {
    try {
      const result = await getAccountAIQuota()
      if (epoch !== scopeEpoch || seq !== quotaSeq) return
      const rawConcurrency = result?.rateLimit?.maxConcurrency
      const maxConcurrency = typeof rawConcurrency === 'number' && Number.isFinite(rawConcurrency) && rawConcurrency > 0
        ? Math.trunc(rawConcurrency)
        : undefined
      quota.data = {
        enabled: Boolean(result?.enabled),
        availableTokens: Number(result?.availableTokens ?? 0),
        reservedTokens: Number(result?.reservedTokens ?? 0),
        expiringSoonTokens: Number(result?.expiringSoonTokens ?? 0),
        nextExpireAt: result?.nextExpireAt ?? null,
        rateLimit: {
          rpm: Number(result?.rateLimit?.rpm ?? 0),
          rpd: Number(result?.rateLimit?.rpd ?? 0),
          usedToday: Number(result?.rateLimit?.usedToday ?? 0),
          ...(maxConcurrency !== undefined ? {maxConcurrency} : {}),
        },
        grants: Array.isArray(result?.grants) ? result.grants : [],
      }
      quota.loaded = true
      quota.error = ''
    } catch (cause) {
      if (epoch !== scopeEpoch || seq !== quotaSeq) return
      quota.error = parseAgentError(cause)
    } finally {
      if (epoch === scopeEpoch && seq === quotaSeq) {
        quota.loading = false
      }
      if (inFlightQuota === task) inFlightQuota = null
    }
  })()

  inFlightQuota = task
  return task
}

export async function refreshAccountLedgers(page = 1, pageSize = 15): Promise<void> {
  if (!accountIsAuthenticated.value || !agentBridgeAvailable()) return
  const epoch = scopeEpoch
  const seq = ++ledgersSeq
  ledgers.loading = true
  ledgers.error = ''

  try {
    const result = await getAccountAILedgers(page, pageSize)
    if (epoch !== scopeEpoch || seq !== ledgersSeq) return
    ledgers.page = Number(result?.page ?? page)
    ledgers.pageSize = Number(result?.pageSize ?? pageSize)
    ledgers.total = Number(result?.total ?? 0)
    ledgers.list = Array.isArray(result?.list) ? result.list : []
    ledgers.loaded = true
    ledgers.error = ''
  } catch (cause) {
    if (epoch !== scopeEpoch || seq !== ledgersSeq) return
    ledgers.error = parseAgentError(cause)
  } finally {
    if (epoch === scopeEpoch && seq === ledgersSeq) {
      ledgers.loading = false
    }
  }
}

// =============== 个人外部 OpenAI API 密钥管理 ===============
// 说明：共享脱敏密钥清单与开放策略；明文 secretKey 仅在创建返回值中一次性交付调用方，绝不写入共享状态。
export async function refreshAccountAPIKeys(force = false): Promise<void> {
  if (!accountIsAuthenticated.value || !agentBridgeAvailable()) return
  if (!force && apiKeys.loaded && !apiKeys.error) return
  if (inFlightAPIKeys && !force) return inFlightAPIKeys

  const epoch = scopeEpoch
  const seq = ++apiKeysSeq
  apiKeys.loading = true
  apiKeys.error = ''

  let task: Promise<void> | null = null
  task = (async () => {
    try {
      const result = await getAccountAIAPIKeys()
      if (epoch !== scopeEpoch || seq !== apiKeysSeq) return
      apiKeys.apiKeysEnabled = Boolean(result?.apiKeysEnabled)
      apiKeys.maxKeysPerUser = Number(result?.maxKeysPerUser ?? 5)
      apiKeys.baseUrl = typeof result?.baseUrl === 'string' ? result.baseUrl.trim() : ''
      apiKeys.list = Array.isArray(result?.list) ? result.list : []
      apiKeys.loaded = true
      apiKeys.error = ''
    } catch (cause) {
      if (epoch !== scopeEpoch || seq !== apiKeysSeq) return
      apiKeys.error = parseAgentError(cause)
    } finally {
      if (epoch === scopeEpoch && seq === apiKeysSeq) {
        apiKeys.loading = false
      }
      if (inFlightAPIKeys === task) inFlightAPIKeys = null
    }
  })()

  inFlightAPIKeys = task
  return task
}

export async function createPersonalAPIKey(name: string, validDays: number): Promise<CreateAccountAIAPIKeyResponse> {
  const epoch = scopeEpoch
  const result = await createAccountAIAPIKey(name.trim(), validDays)
  if (epoch === scopeEpoch && result?.key) {
    const existingIdx = apiKeys.list.findIndex((item) => String(item.id) === String(result.key.id))
    if (existingIdx >= 0) {
      apiKeys.list.splice(existingIdx, 1, result.key)
    } else {
      apiKeys.list = [result.key, ...apiKeys.list]
    }
    apiKeys.loaded = true
    apiKeys.error = ''
  }
  return result
}

export async function revokePersonalAPIKey(keyId: number | string): Promise<void> {
  const epoch = scopeEpoch
  const normalizedId = String(keyId)
  await revokeAccountAIAPIKey(normalizedId)
  if (epoch !== scopeEpoch) return
  apiKeys.list = apiKeys.list.map((item) => (
    String(item.id) === normalizedId ? {...item, status: 'revoked'} : item
  ))
  void refreshAccountAPIKeys(true)
}

// ensureAccountAIReady 按需并发预热官方模型列表与当前额度快照。
export async function ensureAccountAIReady(force = false): Promise<void> {
  if (!accountIsAuthenticated.value || !agentBridgeAvailable()) return
  await Promise.all([refreshAccountModels(force), refreshAccountQuota(force)])
}

// syncAvailableTokensFromGift 在站内信礼包领取成功后立即回填全局余额，并静默重拉完整额度包明细。
export function syncAvailableTokensFromGift(nextAvailableTokens?: number): void {
  if (typeof nextAvailableTokens === 'number' && Number.isFinite(nextAvailableTokens) && quota.data) {
    quota.data = {...quota.data, availableTokens: nextAvailableTokens}
  }
  void refreshAccountQuota(true)
  if (ledgers.loaded) {
    void refreshAccountLedgers(1, ledgers.pageSize)
  }
}

// =============== 派生状态与查询辅助 ===============
const accountAIEnabled = computed(() => {
  if (quota.loaded && quota.data) return quota.data.enabled
  if (accountModels.loaded) return accountModels.enabled
  return true
})

const availableTokens = computed(() => quota.data?.availableTokens ?? 0)
const reservedTokens = computed(() => quota.data?.reservedTokens ?? 0)
const maxConcurrency = computed(() => quota.data?.rateLimit?.maxConcurrency)
const isExhaustedQuota = computed(() => (
  accountIsAuthenticated.value
  && accountAIEnabled.value
  && quota.loaded
  && availableTokens.value <= 0
))
const isLowQuota = computed(() => (
  accountIsAuthenticated.value
  && accountAIEnabled.value
  && quota.loaded
  && availableTokens.value > 0
  && availableTokens.value < LOW_QUOTA_THRESHOLD
))

const quotaTone = computed<AccountAIQuotaTone>(() => {
  if (!accountIsAuthenticated.value) return 'unauthenticated'
  if (!quota.loaded && quota.loading) return 'loading'
  if (!accountAIEnabled.value) return 'disabled'
  if (isExhaustedQuota.value) return 'exhausted'
  if (isLowQuota.value) return 'low'
  return 'normal'
})

export function findAccountModel(code: string): AccountAIModelItem | undefined {
  const normalized = code.trim()
  if (!normalized) return undefined
  return accountModels.models.find(item => item.code === normalized)
}

export function useAccountAIQuota() {
  return {
    accountModels,
    quota,
    ledgers,
    apiKeys,
    accountAIEnabled,
    availableTokens,
    reservedTokens,
    maxConcurrency,
    isLowQuota,
    isExhaustedQuota,
    quotaTone,
    findAccountModel,
    refreshAccountModels,
    refreshAccountQuota,
    refreshAccountLedgers,
    refreshAccountAPIKeys,
    createPersonalAPIKey,
    revokePersonalAPIKey,
    ensureAccountAIReady,
    syncAvailableTokensFromGift,
    resetAccountAIState,
  }
}
