import {computed, ref} from 'vue'
import {useMessage} from 'naive-ui'
import {accountIsAuthenticated} from '../../services/system/account'
import {accountProviderId, accountModel, findAgentProvider} from '../../services/agent-providers'
import {parseAgentError, type AgentProviderProfile} from '../../services/agent'
import {modelCatalogKey, useModelCatalog} from './useModelCatalog'
import {effortOptions} from './model-effort'

// =============== 本机选择记录 ===============
// 说明：只保存模型身份，不缓存密钥。缓存失效时仍可使用已保存的当前模型。
interface Choice {
  display: string
  builtin: boolean
  disabled: boolean
  id: string
  name: string
  label: string
  profile: AgentProviderProfile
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

// =============== 分组搜索和全局模型切换 ===============
// 说明：按厂商档案读取已缓存目录，过滤失效记录；仅成功切换后更新最近使用。
export function useModelPicker() {
  const {active, profiles, modelsFor, switching, selectActiveModel} = useModelCatalog()
  const message = useMessage()
  const query = ref('')
  const collapsed = ref(new Set<string>())
  const account: AgentProviderProfile = {provider: accountProviderId, label: 'DysonSphereBox', baseUrl: '', model: accountModel, hasApiKey: false}
  const providers = computed(() => [account, ...profiles.value.filter(p => p.baseUrl)].map(profile => {
    const {provider, baseUrl, model} = profile
    const builtin = provider === accountProviderId
    const key = modelCatalogKey(provider, baseUrl)
    const label = profile.label || findAgentProvider(provider).label
    const names = builtin ? [accountModel] : profile.models?.map(m => m.id)
      ?? [...new Set([model, ...modelsFor(provider, baseUrl)].filter(Boolean))]
    return {key, label, items: names.map(name => ({
      profile, name, label, id: JSON.stringify([key, name]), builtin, disabled: builtin && !accountIsAuthenticated.value,
      display: profile.models?.find(m => m.id === name)?.label || name,
    }))}
  }))
  const choices = computed(() => new Map(providers.value.flatMap(group => group.items.map(item => [item.id, item] as const))))
  const current = computed(() => choices.value.get(JSON.stringify([modelCatalogKey(active.provider, active.provider === accountProviderId ? '' : active.baseUrl), active.model])))
  const pinned = pins.values
  const groups = computed(() => {
    const keyword = query.value.trim().toLowerCase()
    const resolve = (ids: string[]) => ids.map(id => choices.value.get(id)).filter((v): v is Choice => !!v)
    return [
      {key: 'pinned', label: '置顶', items: resolve(pinned.value)},
      {key: 'recent', label: '最近使用', items: resolve(recent.values.value.filter(id => !pinned.value.includes(id)))},
      ...providers.value,
    ].map(group => ({
      ...group,
      expanded: !!keyword || !collapsed.value.has(group.key),
      items: group.items.filter(item => [item.display, item.name, item.label, item.profile.provider].some(s => s.toLowerCase().includes(keyword))),
    })).filter(group => group.items.length)
  })
  const effort = computed(() => current.value?.profile.efforts?.[active.model] || 'default')
  const levels = computed(() => {
    const profile = current.value?.profile
    if (!profile || current.value?.builtin) return []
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

  // 空等级表示仅切换模型；手动选回默认时清除请求参数。
  async function choose(item: Choice, level = '') {
    if (item.disabled || switching.value || (item.id === current.value?.id && (!level || level === effort.value))) return
    try {
      const old = current.value?.id
      await selectActiveModel(item.profile, item.name, level)
      const ids = [item.id, ...(old ? [old] : []), ...recent.values.value]
      recent.save([...new Set(ids)].slice(0, 5))
    } catch (error) {
      message.error(parseAgentError(error))
    }
  }
  return {query, groups, pinned, current, effort, levels, switching, toggle, pin, choose}
}
