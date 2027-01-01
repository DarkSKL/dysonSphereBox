// =============== 联机页面状态 ===============
// 说明：共享 Go 投影，编排页面激活、连接恢复与大厅请求；不在前端重建房间或持有账号 token。
// 逻辑流：恢复投影 => 仅离线时自动连接 => 在线后同步大厅 => 停用时取消订阅，保留房间连接。
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, shallowRef, watch} from 'vue'
import {accountIsAuthenticated} from '../../services/system/account'
import * as api from '../../services/community/multiplayer'
import {parseModerationFeedback, type ModerationFeedback} from '../../utils/moderation-feedback'
import {codeText, type GamePortPreset, type LobbyQuery, type MultiplayerActionResult, type MultiplayerState, type RoomCreateForm, type RoomResolveResult, type RoomSummary} from '../../types/multiplayer'

const state = ref<MultiplayerState | null>(null)
// 改变真实房间的操作跨副本互斥，反馈只交给发起操作的那一份面板。
const writing = ref(new Set<string>())
let listenerCount = 0
let disposeListener: (() => void) | null = null

// =============== 一个真实连接，多份独立大厅 ===============
// 只有默认排序的第一页接收实时推送。每个可见的默认列表持有一份订阅意向，最后一份离开后才退订。
const viewers = new Map<symbol, number>()
let watchQueue = Promise.resolve()
let connecting: Promise<void> | undefined
let frontPage: {size: number; promise: Promise<MultiplayerActionResult>} | undefined
function syncSubscription(force = false) {
  const request = watchQueue.then(async () => {
    const wanted = viewers.size > 0
    if (!wanted || force) frontPage = undefined
    if (state.value?.connection.state !== 'online') return
    if (force || wanted !== Boolean(state.value.lobby?.watching)) {
      const result = await api.watchLobby(wanted)
      if (result.code === 0) await restore()
      return result
    }
  })
  watchQueue = request.then(() => undefined, () => undefined)
  return request
}

// 共享第一页按当前最大页长读取一次。各控件保留自己的页长，筛选和后续页另取独立回复。
async function loadFrontPage(): Promise<MultiplayerActionResult> {
  const size = Math.max(...viewers.values(), 1)
  while (frontPage) {
    if (frontPage.size >= size) return frontPage.promise
    const previous = frontPage
    await previous.promise
    if (frontPage === previous) frontPage = undefined
  }
  const promise = api.refreshLobby({page: 1, pageSize: size, keyword: '', sort: 'createdAt'})
  frontPage = {size, promise}
  const result = await promise
  // 实时推送持续更新 Go 投影。后挂载的另一个控件无需重复请求同一份第一页。
  if (frontPage?.promise === promise && (result.code !== 0 || !state.value?.lobby.watching)) frontPage = undefined
  return result
}

function applyState(next: MultiplayerState | null): void {
  if (!next || (state.value && next.stateRevision <= state.value.stateRevision)) return
  if (!next.lobby?.watching || next.connection.state !== 'online' || next.room) frontPage = undefined
  state.value = next
}

async function restore(): Promise<void> {
  applyState(await api.getMultiplayerState())
}

// =============== 共享房间投影 ===============
// 主控只旁听房间变化，不触发大厅订阅或主动连接。首读与事件按版本合并。
export function useRoomProjection() {
  onMounted(() => {
    if (listenerCount++ === 0) disposeListener = api.onMultiplayerState(applyState)
  })
  onBeforeUnmount(() => {
    if (--listenerCount === 0 && disposeListener) {
      disposeListener()
      disposeListener = null
    }
  })
  return {state, restore}
}

export function useMultiplayerState() {
  useRoomProjection()
  const lastAction = ref<{ok: boolean; text: string; moderation?: ModerationFeedback} | null>(null)
  // 说明：用户操作反馈使用统一码表，自动恢复不重复弹出错误。
  function report(result: MultiplayerActionResult, successText = ''): boolean {
    const ok = result.code === 0
    if (!ok) {
      const moderation = result.code === 20212 ? parseModerationFeedback(result.data, 'MODERATION_KEYWORD_BLOCKED') : null
      lastAction.value = {ok, text: moderation?.reason || codeText(result.code, result.msg), moderation: moderation ?? undefined}
    }
    else if (successText) lastAction.value = {ok, text: successText}
    return ok
  }

  const resolved = ref<RoomResolveResult | null>(null)
  const active = ref(false)
  const localPending = ref(new Set<string>())
  const query = reactive<LobbyQuery>({keyword: '', page: 1, pageSize: 20, sort: 'createdAt'})
  const lobbyReady = ref(false)
  const lobbyError = ref('')
  const lobbyLoading = ref(false)
  const viewer = Symbol('lobby')
  const lobbyPage = shallowRef<{list: RoomSummary[]; total: number}>()
  let resolveRevision = 0
  let resolveInFlight = false
  const queuedResolve = ref<{target: string; revision: number} | null>(null)
  let syncRevision = 0
  let lobbyQueue: Promise<void> = Promise.resolve()

  const online = computed(() => state.value?.connection.state === 'online')
  const admissionEnabled = computed(() => {
    const policy = state.value?.session?.policy
    return online.value && (!policy || (policy.admissionEnabled && !policy.maintenance))
  })
  const room = computed(() => state.value?.room ?? null)
  const isHost = computed(() => room.value?.role === 'host')
  const pending = computed(() => {
    const next = new Set([...state.value?.pending ?? [], ...writing.value, ...localPending.value])
    if (queuedResolve.value) next.add('resolveRoom')
    return next
  })
  const roomBusy = computed(() => ['createRoom', 'joinRoom', 'leave', 'close'].some((key) => pending.value.has(key)))
  // 说明：lobby.change 不携带搜索分页上下文，仅默认第一页接收实时增量，避免混入其他房间。
  const liveLobby = computed(() => !query.keyword && query.page === 1 && query.sort === 'createdAt')

  // =============== 游戏端口自动识别 ===============
  // 说明：创建房间弹窗打开时读取后端登记的游戏 provider 结果；不可用游戏也会返回，供下拉框展示禁用态。
  // 使用：页面在 openCreate 时调用 refreshGamePortPresets，结果传给创建弹窗；不影响手动端口输入。
  // 边界：本地只读探测，不依赖控制链路；并发请求只保留最后一次结果，失败时保留空列表。
  const gamePortPresets = ref<GamePortPreset[]>([])
  const gamePortPresetsLoading = ref(false)
  let gamePortPresetRevision = 0
  async function refreshGamePortPresets(): Promise<void> {
    if (gamePortPresetsLoading.value) return
    const revision = ++gamePortPresetRevision
    gamePortPresetsLoading.value = true
    try {
      const presets = await api.detectGamePortPresets()
      if (revision === gamePortPresetRevision) gamePortPresets.value = presets
    } finally {
      if (revision === gamePortPresetRevision) gamePortPresetsLoading.value = false
    }
  }

  // =============== 意图执行与预览失效 ===============
  // 说明：控制链路未在线时阻止业务意图，仅允许连接；立即锁住重复点击，补足后端 pending 推送前的空隙。
  async function run(name: string, action: () => Promise<MultiplayerActionResult>, successText = '', silent = false): Promise<MultiplayerActionResult | null> {
    if (!online.value && name !== 'connect') return null
    if (pending.value.has(name)) return null
    writing.value = new Set(writing.value).add(name)
    try {
      const result = await action()
      if (!silent) report(result, successText)
      return result
    } finally {
      writing.value.delete(name)
    }
  }

  function clearResolved(): void {
    resolveRevision++
    resolved.value = null
    queuedResolve.value = null
  }

  async function connect(silent = false): Promise<void> {
    if (connecting) return connecting
    if (state.value?.connection.state !== 'offline' && state.value) return
    connecting = run('connect', api.connectMultiplayer, '', silent).then(restore)
    try { await connecting } finally { connecting = undefined }
  }

  async function create(form: RoomCreateForm): Promise<boolean> {
    if (!admissionEnabled.value || room.value || roomBusy.value) return false
    const result = await run('createRoom', () => api.createRoom(form), '房间已创建')
    return result?.code === 0
  }

  // 说明：快速切换大厅房间时保留最后一次目标，等前序在途查询结束后串行补发，避免新房间查询被直接吞掉。
  async function drainResolve(initial: {target: string; revision: number}): Promise<void> {
    resolveInFlight = true
    let current: {target: string; revision: number} | null = initial
    try {
      while (current) {
        const {target, revision} = current
        current = null
        if (revision !== resolveRevision || !online.value || room.value) break
        const invite = !target.startsWith('r_')
        localPending.value = new Set(localPending.value).add('resolveRoom')
        let result: MultiplayerActionResult | null = null
        try {
          result = await api.resolveRoom(invite ? '' : target, invite ? target : '')
        } finally {
          const nextPending = new Set(localPending.value)
          nextPending.delete('resolveRoom')
          localPending.value = nextPending
        }
        if (queuedResolve.value) {
          current = queuedResolve.value
          queuedResolve.value = null
          continue
        }
        if (revision !== resolveRevision || !online.value || room.value || !result) break
        if (report(result)) resolved.value = result.data as RoomResolveResult
      }
    } finally {
      resolveInFlight = false
      const trailing = queuedResolve.value
      if (trailing && trailing.revision === resolveRevision && online.value && !room.value) {
        queuedResolve.value = null
        void drainResolve(trailing)
      } else {
        queuedResolve.value = null
      }
    }
  }

  async function resolve(target: string): Promise<void> {
    const normalized = target.trim()
    if (!online.value || room.value || !normalized) return
    clearResolved()
    const revision = resolveRevision
    if (resolveInFlight || pending.value.has('resolveRoom')) {
      queuedResolve.value = {target: normalized, revision}
      return
    }
    await drainResolve({target: normalized, revision})
  }

  watch(() => state.value?.pending?.includes('resolveRoom') ?? false, (serverResolving) => {
    if (serverResolving || resolveInFlight) return
    const next = queuedResolve.value
    if (!next || next.revision !== resolveRevision || !online.value || room.value) return
    queuedResolve.value = null
    void drainResolve(next)
  })

  async function join(target: string, password: string): Promise<boolean> {
    if (!admissionEnabled.value || room.value || roomBusy.value || !resolved.value) return false
    const invite = !target.startsWith('r_')
    const result = await run('joinRoom', () => api.joinRoom(invite ? '' : target, invite ? target : '', password), '已加入房间')
    if (result?.code === 0) clearResolved()
    else if (result && [20201, 20202, 20203, 20210].includes(result.code)) clearResolved()
    return result?.code === 0
  }

  const invite = () => run('invite', api.inviteRoom, '已生成邀请码')
  const leave = () => roomBusy.value ? Promise.resolve(null) : run('leave', api.leaveRoom)
  const close = () => roomBusy.value ? Promise.resolve(null) : run('close', api.closeRoom)
  const kick = (userId: number) => run('kick', () => api.kickMember(userId))
  const retry = () => run('retry', api.retryLink)

  // =============== 大厅同步 ===============
  // 说明：订阅切换和列表请求串行；换页、筛选、重连后重新读取，不让旧搜索覆盖新搜索。
  // 使用：force 只给“刷新大厅”等人工入口，允许在订阅意图未变时显式重发一次 1102；边界：force 只在浏览态生效。
  function refreshLobby(force = false): Promise<void> {
    const revision = ++syncRevision
    lobbyReady.value = false
    lobbyPage.value = undefined
    if (online.value && active.value && !room.value && liveLobby.value) viewers.set(viewer, query.pageSize)
    else viewers.delete(viewer)
    lobbyLoading.value = online.value && active.value && !room.value
    lobbyError.value = ''
    lobbyQueue = lobbyQueue.then(async () => {
      if (revision !== syncRevision || !online.value) return
      const browsing = active.value && !room.value
      const watchResult = await syncSubscription(force && browsing)
      if (revision !== syncRevision || !online.value) return
      if (watchResult && watchResult.code !== 0) {
        lobbyError.value = codeText(watchResult.code, watchResult.msg)
        return
      }
      if (!browsing) return
      const live = liveLobby.value
      const result = live ? await loadFrontPage() : await api.readLobbyPage({...query})
      if (revision !== syncRevision) return
      if (result.code !== 0) lobbyError.value = codeText(result.code, result.msg)
      else if (!live) {
        const data = result.data as {list?: RoomSummary[]; total?: number} | null
        lobbyPage.value = {list: data?.list ?? [], total: data?.total ?? 0}
      }
      lobbyReady.value = result.code === 0
    }).finally(() => {
      if (revision === syncRevision) lobbyLoading.value = false
    })
    return lobbyQueue
  }

  // 说明：多源 getter 逐个比较值，不能写成返回数组的 getter——房间对象每次投影都是新引用，会放大成订阅循环。
  // 边界：不把 state.lobby.watching 作为触发源，否则成功确认后会再刷一次列表。
  watch([
    () => active.value,
    () => online.value,
    () => room.value?.snapshot.roomId,
    () => query.keyword,
    () => query.page,
    () => query.pageSize,
    () => query.sort,
  ], () => {
    if (!online.value || room.value) clearResolved()
    void refreshLobby()
  })

  // =============== 缓存页面生命周期 ===============
  // 说明：登录只更新账号共享状态，不会推送联机投影；停留本页时重新读取后端，交给下方投影监听触发连接。
  // 边界：退出登录也恢复投影；缓存页停用时不发请求，重新激活后统一恢复，不在前端伪造登录态。
  watch(accountIsAuthenticated, () => {
    if (active.value) void restore()
  })

  // 说明：首次 mounted/activated 共用激活锁；请求恢复期间切走页面，不再自动连接。
  async function activate(): Promise<void> {
    if (active.value) return
    active.value = true
    await restore()
    if (!active.value) return
    if (state.value?.connection.state === 'offline' && state.value.account.loggedIn && !state.value.connection.lastErrorCode) await connect(true)
  }

  // 说明：控制链路强制保持；页面停留期间登录成功也立即自动连接，不可重连原因导致的离线仍等用户手动重连。
  watch(() => state.value?.account.loggedIn, (loggedIn, wasLoggedIn) => {
    if (active.value && loggedIn && !wasLoggedIn && state.value?.connection.state === 'offline' && !state.value.connection.lastErrorCode) void connect(true)
  })

  onMounted(() => {
    void activate()
  })
  onActivated(() => { void activate() })
  onDeactivated(() => { active.value = false })
  onBeforeUnmount(() => {
    active.value = false
    syncRevision++
    if (viewers.delete(viewer) && viewers.size === 0) void syncSubscription()
    clearResolved()
  })

  return {
    state, lastAction, resolved, online, admissionEnabled, room, isHost, pending, roomBusy,
    query, liveLobby, lobbyReady, lobbyPage, lobbyLoading, lobbyError, gamePortPresets, gamePortPresetsLoading,
    connect, refreshLobby, clearResolved, create, resolve, join, invite, leave, close, kick, retry, refreshGamePortPresets,
  }
}
