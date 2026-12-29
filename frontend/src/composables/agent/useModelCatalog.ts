// =============== 模型列表与当前连接共享状态 ===============
// 说明：在设置页、主控首页和会话输入框之间共享当前激活模型、厂商与模型列表缓存。
// 使用：页面通过 useModelCatalog 获取状态和操作；模型列表按厂商 + Base URL 缓存到本机 localStorage。
// 边界：不缓存 API Key；模型列表属于非敏感展示数据，获取失败保留当前模型与已有缓存。
import {reactive, ref} from 'vue'
import {
  getAgentSettings,
  listAgentModels,
  parseAgentError,
  selectAgentModel,
  type AgentProviderProfile,
  type AgentListModelsRequest,
  type AgentSettings,
  type AgentStatus,
} from '../../services/agent'
import {accountProviderId, customProviderId, normalizeProviderId} from '../../services/agent-providers'

export interface ModelCatalogEntry {
  models: string[]
  loading: boolean
  error: string
}

interface ActiveModelConnection {
  provider: string
  baseUrl: string
  model: string
  accountEffort: string
  configured: boolean
  loaded: boolean
}

const storagePrefix = 'dsbox:agent:models:v1:'
const active = reactive<ActiveModelConnection>({
  provider: customProviderId,
  baseUrl: '',
  model: '',
  accountEffort: '',
  configured: false,
  loaded: false,
})
const profiles = ref<AgentProviderProfile[]>([])
const switching = ref(false)
let revision = 0
const catalogs = reactive<Record<string, ModelCatalogEntry>>({})

// =============== 缓存键与本地缓存 ===============
// 说明：按厂商标识与去除末尾斜杠的 Base URL 隔离模型列表，避免不同服务地址混用。
function normalizeBaseUrl(value: string): string {
  return value.trim().replace(/\/+$/, '')
}

export function modelCatalogKey(provider: string, baseUrl: string): string {
  return normalizeProviderId(provider) + '|' + normalizeBaseUrl(baseUrl)
}

function cacheStorageKey(key: string): string {
  return storagePrefix + key
}

function readCachedModels(key: string): string[] {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(cacheStorageKey(key)) ?? '[]')
    return Array.isArray(parsed) ? parsed.filter((item): item is string => typeof item === 'string') : []
  } catch {
    return []
  }
}

function writeCachedModels(key: string, models: string[]): void {
  try {
    localStorage.setItem(cacheStorageKey(key), JSON.stringify(models))
  } catch {
    // 本机缓存失败不影响当前会话使用已获取的模型列表。
  }
}

// =============== 模型目录状态 ===============
// 说明：按需初始化目录条目并优先恢复本地缓存，后续网络刷新再覆盖。
function ensureCatalog(provider: string, baseUrl: string): ModelCatalogEntry {
  const key = modelCatalogKey(provider, baseUrl)
  if (!catalogs[key]) {
    catalogs[key] = {models: readCachedModels(key), loading: false, error: ''}
  }
  return catalogs[key]
}

function modelsFor(provider: string, baseUrl: string): string[] {
  const entry = ensureCatalog(provider, baseUrl)
  return entry.models
}

// =============== 当前连接同步 ===============
// 说明：状态接口返回后同步当前厂商、地址与模型；不主动联网拉取模型列表。
export function syncActiveConnection(status: AgentStatus): void {
  active.provider = normalizeProviderId(status.provider)
  active.baseUrl = normalizeBaseUrl(status.baseUrl)
  active.model = status.model.trim()
  active.configured = status.configured
  active.loaded = true
  ensureCatalog(active.provider, active.baseUrl)
}

export function syncActiveSettings(settings: AgentSettings): void {
  revision++
  profiles.value = settings.profiles ?? []
  active.provider = normalizeProviderId(settings.provider)
  active.baseUrl = normalizeBaseUrl(settings.baseUrl)
  active.model = settings.model.trim()
  active.accountEffort = settings.accountEffort?.trim() ?? ''
  active.configured = active.provider === accountProviderId
    ? Boolean(active.model)
    : Boolean(active.baseUrl && active.model)
  active.loaded = true
  ensureCatalog(active.provider, active.baseUrl)
}

// refreshActiveConnection 从后端读取当前模型连接状态。
// 使用：主控首页输入框挂载时保证模型下拉与后端配置一致；边界：读取失败时保留上一次缓存状态。
export async function refreshActiveConnection(): Promise<void> {
  try {
    const version = ++revision
    const saved = await getAgentSettings()
    if (version === revision && !switching.value) syncActiveSettings(saved)
  } catch {
    // 桌面桥接未就绪或临时失败时保持现有显示，发送时仍由后端校验配置。
  }
}

// =============== 模型列表获取 ===============
// fetchModelsFor 请求后端拉取指定厂商与地址的模型列表。
// 使用：设置页“获取模型列表”按钮；边界：APIKey 为空时由后端按同厂商同地址规则复用已保存密钥，失败写入目录错误并不清空旧缓存。
export async function fetchModelsFor(input: AgentListModelsRequest): Promise<string[]> {
  const provider = normalizeProviderId(input.provider)
  const baseUrl = normalizeBaseUrl(input.baseUrl)
  const key = modelCatalogKey(provider, baseUrl)
  const entry = ensureCatalog(provider, baseUrl)
  entry.loading = true
  entry.error = ''
  try {
    const result = await listAgentModels({provider, baseUrl, apiKey: input.apiKey})
    const models = Array.isArray(result.models)
      ? Array.from(new Set(result.models.map(item => item.trim()).filter(Boolean)))
      : []
    entry.models = models
    writeCachedModels(key, models)
    if (models.length === 0) entry.error = '未获取到可用模型，可手动填写模型名称'
    return models
  } catch (error) {
    entry.error = parseAgentError(error)
    throw new Error(entry.error)
  } finally {
    entry.loading = false
  }
}

// =============== 输入框模型切换 ===============
// 切换已保存连接，空等级保留该模型的设置。仅在后端写入成功后更新展示。
export async function selectActiveModel(profile: AgentProviderProfile, model: string, effort = ''): Promise<void> {
  if (switching.value) return
  switching.value = true
  try {
    syncActiveSettings(await selectAgentModel(profile.provider, profile.baseUrl, model, effort))
  } finally {
    switching.value = false
  }
}

export function useModelCatalog() {
  return {
    active,
    profiles,
    switching,
    catalogs,
    ensureCatalog,
    modelsFor,
    fetchModelsFor,
    selectActiveModel,
    refreshActiveConnection,
  }
}
