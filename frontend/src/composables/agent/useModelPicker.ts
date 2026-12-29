import {computed, ref} from 'vue'
import {useMessage} from 'naive-ui'
import {accountIsAuthenticated} from '../../services/system/account'
import {accountProviderId, accountModel, findAgentProvider} from '../../services/agent-providers'
import {parseAgentError, type AccountAIModelItem, type AgentModelOption, type AgentProviderProfile} from '../../services/agent'
import {modelCatalogKey, useModelCatalog} from './useModelCatalog'
import {effortOptions} from './model-effort'
import {useAccountAIQuota} from './useAccountAIQuota'

// =============== 模型选择条目定义 ===============
// 说明：只保存模型身份与展示元数据，不缓存密钥；账号多模型优先采用服务端开放清单，兼容旧版单模型回退。
export interface ModelPickerChoice {
  display: string
  description?: string
  badge?: string
  inputMultiplier?: number
  outputMultiplier?: number
  supportsThinking?: boolean
  thinkingProtocol?: string
  allowedEfforts?: Record<string, string>
  isDefault?: boolean
  builtin: boolean
  legacyAccountFallback?: boolean
  disabled: boolean
  disabledReason?: string
  id: string
  name: string
  label: string
  profile: AgentProviderProfile
}

export interface ModelPickerGroup {
  key: string
  label: string
  builtin?: boolean
  expanded: boolean
  items: ModelPickerChoice[]
}

function historyList(key: string) {
  const values = ref<string[]>([])
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    if (Array.isArray(raw)) values.value = raw.filter(item => typeof item === 'string')
  } catch { /* 忽略已损坏的本地记录。 */ }
  function save(next: string[]) {
    values.value = next
    try { localStorage.setItem(key, JSON.stringify(next)) } catch { /* 存储不可用时保留本次选择。 */ }
  }
  return {values, save}
}

const pins = historyList('dsbox:agent:pinned:v1')
const recent = historyList('dsbox:agent:recent:v1')
// 记录账号模型在本次运行期间选择的思考等级（当后端 profiles 未单独回传 dsbox-account efforts 时作为兜底）。
const accountEffortOverrides = ref<Record<string, string>>({})
// 当服务端开放模型启用思考且 thinkingProtocol 为 auto、allowedEfforts 为空时提供的标准档位兜底。
const AUTO_THINKING_FALLBACK_EFFORTS: Record<string, string> = {
  low: 'low',
  medium: 'medium',
  high: 'high',
}

function resolveAccountAllowedEfforts(item: {
  supportsThinking?: boolean
  thinkingProtocol?: string
  allowedEfforts?: Record<string, string>
}): Record<string, string> {
  if (!item.supportsThinking) return {}
  const raw = item.allowedEfforts ?? {}
  if (Object.keys(raw).length > 0) return raw
  if ((item.thinkingProtocol ?? '').trim().toLowerCase() === 'auto') {
    return AUTO_THINKING_FALLBACK_EFFORTS
  }
  return {}
}

// =============== 分组搜索和全局模型切换 ===============
// 说明：DysonSphereBox 分组动态展示服务端开放模型、标签、倍率与思考档位；三方与本地模型沿用已缓存目录。
export function useModelPicker() {
  const {active, profiles, modelsFor, switching, selectActiveModel} = useModelCatalog()
  const {accountModels, accountAIEnabled, ensureAccountAIReady} = useAccountAIQuota()
  const message = useMessage()
  const query = ref('')
  const collapsed = ref(new Set<string>())

  // 合并服务端回显的 SettingsDTO.accountEffort、已保存的 dsbox-account efforts 与本次会话兜底记录。
  const accountSavedProfile = computed(() => profiles.value.find(p => p.provider === accountProviderId))
  const accountEfforts = computed<Record<string, string>>(() => {
    const merged: Record<string, string> = {
      ...accountEffortOverrides.value,
      ...(accountSavedProfile.value?.efforts ?? {}),
    }
    if (active.provider === accountProviderId && active.model) {
      if (active.accountEffort) merged[active.model] = active.accountEffort
      else delete merged[active.model]
    }
    return merged
  })

  // 根据服务端账号模型清单构建 DysonSphereBox 档案，兼容旧版单模型回退。
  const accountGroup = computed<{key: string; label: string; builtin: boolean; items: ModelPickerChoice[]}>(() => {
    const key = modelCatalogKey(accountProviderId, '')
    const label = 'DysonSphereBox'
    const authed = accountIsAuthenticated.value
    const serverModels = accountModels.models
    const hasServerList = accountModels.loaded && serverModels.length > 0

    if (hasServerList) {
      const modelOptions: AgentModelOption[] = serverModels.map((item: AccountAIModelItem) => ({
        id: item.code,
        label: item.name || item.code,
        levels: resolveAccountAllowedEfforts(item),
      }))
      const accountProfile: AgentProviderProfile = {
        provider: accountProviderId,
        label,
        baseUrl: '',
        model: accountModels.defaultModel || serverModels[0].code,
        hasApiKey: false,
        models: modelOptions,
        efforts: accountEfforts.value,
      }
      const disabled = !authed || !accountAIEnabled.value
      const disabledReason = !authed ? '请先登录' : !accountAIEnabled.value ? '暂未开放' : undefined
      return {
        key,
        label,
        builtin: true,
        items: serverModels.map((item: AccountAIModelItem): ModelPickerChoice => ({
          profile: accountProfile,
          name: item.code,
          label,
          id: JSON.stringify([key, item.code]),
          builtin: true,
          legacyAccountFallback: false,
          disabled,
          disabledReason,
          display: item.name || item.code,
          description: item.description?.trim() || undefined,
          badge: item.badge?.trim() || undefined,
          inputMultiplier: item.inputMultiplier,
          outputMultiplier: item.outputMultiplier,
          supportsThinking: item.supportsThinking,
          thinkingProtocol: item.thinkingProtocol,
          allowedEfforts: item.allowedEfforts,
          isDefault: item.isDefault,
        })),
      }
    }

    // 兼容旧版单模型回退：未登录、总开关关闭、列表为空或尚未返回开放清单时保留占位入口。
    const fallbackModelName = (active.provider === accountProviderId && active.model) ? active.model : accountModel
    const accountProfile: AgentProviderProfile = {
      provider: accountProviderId,
      label,
      baseUrl: '',
      model: fallbackModelName,
      hasApiKey: false,
      efforts: accountEfforts.value,
    }
    const serverExplicitlyEmpty = accountModels.loaded && (!accountAIEnabled.value || serverModels.length === 0)
    const disabled = !authed || serverExplicitlyEmpty
    const disabledReason = !authed
      ? '请先登录'
      : !accountAIEnabled.value
        ? '暂未开放'
        : serverExplicitlyEmpty
          ? '暂无可用模型'
          : undefined
    return {
      key,
      label,
      builtin: true,
      items: [{
        profile: accountProfile,
        name: fallbackModelName,
        label,
        id: JSON.stringify([key, fallbackModelName]),
        builtin: true,
        legacyAccountFallback: true,
        disabled,
        disabledReason,
        display: fallbackModelName,
      }],
    }
  })

  const providers = computed(() => {
    const thirdPartyGroups = profiles.value
      .filter(p => p.baseUrl && p.provider !== accountProviderId)
      .map(profile => {
        const {provider, baseUrl, model} = profile
        const key = modelCatalogKey(provider, baseUrl)
        const label = profile.label || findAgentProvider(provider).label
        const names = profile.models?.map(m => m.id)
          ?? [...new Set([model, ...modelsFor(provider, baseUrl)].filter(Boolean))]
        return {
          key,
          label,
          builtin: false,
          items: names.map((name): ModelPickerChoice => ({
            profile,
            name,
            label,
            id: JSON.stringify([key, name]),
            builtin: false,
            disabled: false,
            display: profile.models?.find(m => m.id === name)?.label || name,
          })),
        }
      })
    return [accountGroup.value, ...thirdPartyGroups]
  })

  const choices = computed(() => new Map(providers.value.flatMap(group => group.items.map(item => [item.id, item] as const))))
  const current = computed(() => choices.value.get(JSON.stringify([modelCatalogKey(active.provider, active.provider === accountProviderId ? '' : active.baseUrl), active.model])))
  const pinned = pins.values

  const groups = computed<ModelPickerGroup[]>(() => {
    const keyword = query.value.trim().toLowerCase()
    const resolve = (ids: string[]) => ids.map(id => choices.value.get(id)).filter((v): v is ModelPickerChoice => !!v)
    return [
      {key: 'pinned', label: '置顶', builtin: false, items: resolve(pinned.value)},
      {key: 'recent', label: '最近使用', builtin: false, items: resolve(recent.values.value.filter(id => !pinned.value.includes(id)))},
      ...providers.value,
    ].map(group => ({
      ...group,
      expanded: !!keyword || !collapsed.value.has(group.key),
      items: group.items.filter(item =>
        [item.display, item.name, item.label, item.profile.provider, item.badge ?? '', item.description ?? '']
          .some(s => s.toLowerCase().includes(keyword)),
      ),
    })).filter(group => group.items.length)
  })

  const effort = computed(() => {
    const cur = current.value
    if (!cur) return 'default'
    if (cur.builtin) return active.accountEffort || accountEfforts.value[active.model] || 'default'
    return cur.profile.efforts?.[active.model] || 'default'
  })

  const levels = computed(() => {
    const cur = current.value
    const profile = cur?.profile
    if (!cur || !profile) return []
    if (cur.builtin) {
      if (cur.legacyAccountFallback || !cur.supportsThinking) return []
      const keys = Object.keys(resolveAccountAllowedEfforts(cur))
      return keys.length ? ['default', ...keys] : []
    }
    const model = profile.models?.find(m => m.id === active.model)
    if (!model) return effortOptions(profile.preset || active.provider, active.model) ?? []
    const keys = Object.keys(model.levels ?? {})
    return keys.length ? ['default', ...keys] : []
  })

  // 星标按钮独立于选择按钮，不触发连接切换。
  function pin(id: string) {
    pins.save(pinned.value.includes(id) ? pinned.value.filter(v => v !== id) : [id, ...pinned.value])
  }

  // 搜索时自动展开所有命中项，清空关键词后恢复原来的分组状态。
  function toggle(key: string) {
    if (collapsed.value.has(key)) collapsed.value.delete(key)
    else collapsed.value.add(key)
  }

  // 空等级表示仅切换模型；手动选回默认时清除请求参数；账号模型固定调用 SelectModel('dsbox-account', '', model.code, effort)。
  async function choose(item: ModelPickerChoice, level = '') {
    if (item.disabled || switching.value || (item.id === current.value?.id && (!level || level === effort.value))) return
    try {
      const old = current.value?.id
      await selectActiveModel(item.profile, item.name, level)
      if (item.builtin && level) {
        accountEffortOverrides.value = {
          ...accountEffortOverrides.value,
          [item.name]: level === 'default' ? '' : level,
        }
      }
      const ids = [item.id, ...(old ? [old] : []), ...recent.values.value]
      recent.save([...new Set(ids)].slice(0, 5))
    } catch (error) {
      message.error(parseAgentError(error))
    }
  }

  // 面板打开或初始化时按需加载官方开放模型与余额快照。
  function refreshAccountCatalog(force = false): Promise<void> {
    return ensureAccountAIReady(force)
  }

  return {query, groups, pinned, current, effort, levels, switching, toggle, pin, choose, refreshAccountCatalog}
}
