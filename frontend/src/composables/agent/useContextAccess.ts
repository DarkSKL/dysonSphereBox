import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {useControlChat} from '../useControlChat'
import {
  accountSessionKey, accountSessionStatus, accountIsSyncing, accountUser, accountIsAuthenticated, accountNeedsPasswordChange, getAccountSessionRevision,
} from '../../services/system/account'
import {control} from '../../services/agent-control'
import {contextCode, contextError, contextService, safePreferencePatch, type ContextPatch, type ContextSettings} from '../../services/agent-context'

// =============== 会话门禁 ===============
// 显示偏好的键对匿名和离线账户相同。这里还绑定身份验证阶段、服务器和同账号重新登录的代次。
const access = computed(() => {
  if (accountNeedsPasswordChange.value) return 'pending'
  if (accountSessionStatus.value === 'authenticated' && accountSessionKey.value) return 'verified'
  if (['anonymous', 'expired'].includes(accountSessionStatus.value) && !accountIsAuthenticated.value) return 'local'
  if (accountIsAuthenticated.value && (!accountSessionKey.value || ['offline', 'pending'].includes(accountSessionStatus.value))) return 'pending'
  return 'unavailable'
})

function identity() {
  return [access.value, accountSessionStatus.value, accountSessionKey.value, getAccountSessionRevision()].join('\n')
}

// useContextAccess 职责：分开读取主控目录和当前代次的配置。边界：拒绝错位响应，写入不会自动重放。
export function useContextAccess() {
  const {game, chat} = useControlChat()
  const message = useMessage()
  const settings = shallowRef<ContextSettings>()
  const busy = ref(false)
  const catalogError = ref('')
  const error = ref('')
  const available = ref(false)
  const generation = ref(0)
  let active = false
  let queued = false
  let observedRevision = getAccountSessionRevision()
  const catalog = computed(() => available.value ? game.harness.value : undefined)
  const verified = computed(() => access.value === 'verified' && settings.value?.accessMode === 'verified'
    && !settings.value.temporary && !settings.value.readOnly && !settings.value.issue)
  const state = accountSessionStatus
  const identityNotice = computed(() => {
    if (accountNeedsPasswordChange.value) return contextError('ACCOUNT_PASSWORD_REQUIRED')
    if (state.value === 'expired') return '登录已失效。重新登录后才能查看账号资料。'
    if (access.value === 'pending') return state.value === 'offline'
      ? '账号服务暂不可用，身份尚未核验。'
      : '正在核验账号身份。'
    if (access.value === 'unavailable') return '正在确认账号状态，暂不读取私有设置。'
    return ''
  })
  const readOnly = computed(() => {
    const value = settings.value
    if (!value || value.readOnly || !value.revision) return true
    if (value.accessMode === 'pending') return !value.temporary || !['ACCOUNT_PENDING', 'ACCOUNT_PASSWORD_REQUIRED'].includes(value.issue)
    return !!value.issue
  })

  // 只有宿主与本地验证状态同时匹配才能挂载对应视图。不可用快照只接受只读配置。
  function accept(value: ContextSettings) {
    if (!value?.features || typeof value.readOnly !== 'boolean' || typeof value.temporary !== 'boolean' || (!value.readOnly && !value.revision)) throw new Error('CONTEXT_INITIALIZING')
    if (value.accessMode === 'unavailable' && value.readOnly) return value
    // 宿主可能比会话广播更早确认离线。只接受无法写盘的安全投影，绝不把未核验状态提升为已验证。
    if (value.accessMode === 'pending' && value.temporary) {
      if (Object.values(value.features).some(item => item.effective)) throw new Error('CONTEXT_INITIALIZING')
      return value
    }
    if (value.accessMode !== access.value || access.value === 'unavailable') throw new Error('CONTEXT_INITIALIZING')
    if (value.accessMode === 'verified' && value.temporary) throw new Error('CONTEXT_INITIALIZING')
    if (value.accessMode === 'pending') throw new Error('ACCOUNT_PENDING')
    return value
  }

  function current(token: number, key: string) {
    return active && token === generation.value && key === identity()
  }

  // =============== 先取目录，再取依赖快照 ===============
  // 目录刷新本身可能变更插件代次。只允许瞬态冲突、初始化或旧宿主未核验再确认一次。
  async function load() {
    if (!active) return
    const token = ++generation.value
    const key = identity()
    settings.value = undefined
    error.value = catalogError.value = ''
    busy.value = true
    available.value = false
    try {
      try {
        const harness = await control.GetHarnessState()
        if (!current(token, key)) return
        if (harness.error) throw new Error('PLUGIN_UNAVAILABLE')
        game.acceptHarness(harness)
        available.value = true
      } catch {
        if (!current(token, key)) return
        catalogError.value = '插件目录读取失败，暂时无法确认总开关状态。'
      }
      if (!current(token, key)) return
      for (let attempt = 0; attempt < 2; attempt++) {
        const version = game.harness.value?.registryVersion
        try {
          const next = await contextService.GetContextSettings()
          if (!current(token, key)) return
          const snapshot = accept(next)
          if (version !== game.harness.value?.registryVersion) throw new Error('REVISION_CONFLICT')
          if (snapshot.issue && ['CONTEXT_INITIALIZING', 'BUSY', 'REVISION_CONFLICT'].includes(snapshot.issue) && !attempt) continue
          settings.value = snapshot
          return
        } catch (e) {
          if (!current(token, key)) return
          const code = contextCode(e)
          if (!attempt && code && ['BUSY', 'CONTEXT_INITIALIZING', 'REVISION_CONFLICT', 'NOT_AVAILABLE'].includes(code)) continue
          if (code === 'ACCOUNT_PENDING' || code === 'ACCOUNT_PASSWORD_REQUIRED') {
            error.value = contextError(e)
            return
          }
          error.value = code === 'NOT_AVAILABLE' ? '当前身份无法读取上下文设置，请重新核验权限。' : contextError(e)
        }
      }
    } finally {
      if (current(token, key)) busy.value = false
    }
  }

  // =============== 弹窗、缓存页和账号切换 ===============
  // 同步撤回旧快照，下一微任务合并同一身份切换过程中连续发布的状态。
  function clear() {
    generation.value++
    settings.value = undefined
    busy.value = false
    available.value = false
    error.value = catalogError.value = ''
  }
  function schedule() {
    observedRevision = getAccountSessionRevision()
    clear()
    if (!active || queued) return
    queued = true
    void Promise.resolve().then(() => {
      queued = false
      if (active) void load()
    })
  }
  function enter() {
    if (active) return
    active = true
    schedule()
  }
  function leave() {
    active = false
    clear()
  }
  onMounted(enter)
  onActivated(enter)
  onDeactivated(leave)
  onBeforeUnmount(leave)
  watch(identity, schedule, {flush: 'sync'})
  // 两个待核验账号的公开作用域都为空。复用账号库的代次，常规静默同步不重复读配置。
  watch([accountIsSyncing, accountUser], () => {
    if (observedRevision !== getAccountSessionRevision()) schedule()
  }, {flush: 'sync'})
  watch(() => game.harness.value?.registryVersion, () => {
    if (active && !busy.value && !queued) schedule()
  }, {flush: 'sync'})

  // =============== 显式修改 ===============
  // 主开关单独写入宿主；配置使用读取时的版本，身份变化即停止所有后续步骤。
  async function commit(action: (valid: () => boolean) => Promise<void>) {
    if (!active || busy.value || observedRevision !== getAccountSessionRevision()) return
    const token = generation.value
    const key = identity()
    const valid = () => current(token, key)
    busy.value = true
    try {
      await action(valid)
    } catch (e) {
      if (valid()) message.error(contextError(e))
    } finally {
      if (valid()) await load()
    }
  }
  async function switchPlugin(id: string, value: boolean, valid: () => boolean) {
    const result = await control.SetPluginEnabled(id, value)
    if (!valid()) return
    if (result.error) throw new Error('PLUGIN_UNAVAILABLE')
    game.acceptHarness(result)
    await chat.refreshTools()
  }
  function toggle(id: string, value: boolean) {
    if (!available.value || !['contextengine', 'learner'].includes(id)) return
    return commit(valid => switchPlugin(id, value, valid))
  }
  function save(patch: ContextPatch, temporary = false) {
    const saved = settings.value
    if (!saved || observedRevision !== getAccountSessionRevision() || readOnly.value || (!available.value && saved.accessMode !== 'pending')) return
    if (saved.accessMode === 'pending' && (temporary || !safePreferencePatch(patch))) return
    return commit(async valid => {
      if (!valid()) return
      if (temporary && catalog.value?.plugins?.some(p => p.id === 'learner' && p.enabled)) {
        await switchPlugin('learner', false, valid)
        if (!valid()) return
        if (catalog.value?.plugins?.some(p => p.id === 'learner' && p.enabled)) throw new Error('BUSY')
      }
      const next = await contextService.UpdateContextSettings({expectedRevision: saved.revision, patch})
      if (!valid()) return
      const value = accept(next)
      if (value.issue && (!['ACCOUNT_PENDING', 'ACCOUNT_PASSWORD_REQUIRED'].includes(value.issue) || value.accessMode !== 'pending')) throw new Error(value.issue)
      message.success(value.temporary ? '已更新本次临时偏好' : '已保存')
    })
  }
  return {settings, busy, error, catalogError, catalog, readOnly, verified, identityNotice, generation, load, save, toggle}
}
