// 文件职责：协调两种扫描模式的档案、分页、原生控制和遥测。
// 使用：页面按模式各创建一个实例，共享活动标记。边界：只保存种子表凭据，任务归后端所有。
import {computed, onActivated, onBeforeUnmount, ref, shallowRef, watch, type Ref} from 'vue'
import {useMessage} from 'naive-ui'
import * as api from '../../services/dysonSphere/seed'
import {observeSeedSearch} from '../../services/dysonSphere/seed-progress'
import {migrateLegacyProfiles} from '../../services/dysonSphere/seed-legacy-migration'
import {formatSeed} from '../../services/dysonSphere/seed-presentation'
import type {Mode, ProfileDTO, SaveProfileRequest, SearchGroup, SearchHit, SearchProgressEvent, SeedMeta} from '../../types/seed'

export type {Mode} from '../../types/seed'
let migration: Promise<void> | undefined

// =============== 编辑器初始草稿 ===============
export function newGroup(): SearchGroup {
  return {draft: {combine: 'And', conditions: []}, count: 1, compare: 'Gte'}
}

function example(mode: Mode): SearchGroup[][] {
  const first = newGroup()
  const tidal = newGroup()
  tidal.draft.conditions.push({kind: 'TidalLockCount', condition: {type: 'Gte', value: 1}})
  if (mode === 'star') {
    tidal.draft.conditions.unshift({kind: 'Luminosity', condition: {type: 'Gte', value: 1.5}})
    return [[tidal]]
  }
  first.count = 2
  first.draft.conditions.push({kind: 'Spectr', spectrs: ['O']})
  return [[first], [tidal]]
}

export function useSeedScanner(mode: Mode, active: Ref<Mode | null>, meta: Ref<SeedMeta | undefined>) {
  const message = useMessage()
  const name = ref('')
  const start = ref('00000000')
  const end = ref('')
  const list = shallowRef<{token?: string; profileId?: string; count: number; start: number; end: number}>()
  const concurrency = ref(1)
  const maxConcurrency = computed(() => meta.value?.maxConcurrency ?? 1)
  const params = ref({starCount: 64, resourceMultiplier: 1, hiveInitialColonize: 1, hiveMaxDensity: 1})
  const conditionGroups = ref(example(mode))
  const profiles = shallowRef<ProfileDTO[]>([])
  const current = shallowRef<ProfileDTO>()
  const page = ref(1)
  const rows = shallowRef<SearchHit[]>([])
  const error = ref('')
  const runError = ref('')
  const ready = ref(false)
  const saving = ref(false)
  const scanRate = ref(0)
  const rateHistory = ref<number[]>([])
  const etaSeconds = ref<number | null>(null)
  const running = computed(() => active.value === mode)
  const done = computed(() => !!current.value && current.value.nextPosition >= current.value.totalCount)
  const isLegacyProfile = computed(() => !!current.value && (current.value.engineVersion !== meta.value?.engineVersion || current.value.ruleVersion !== meta.value?.ruleVersion))
  const canResume = computed(() => current.value && !isLegacyProfile.value && !done.value && !current.value.cancelled)
  const describe = (reason: unknown): string => reason instanceof Error ? reason.message : String(reason)

  // =============== 快照与分页 ===============
  function select(profile?: ProfileDTO): void {
    current.value = profile
    page.value = 1
    error.value = ''
    runError.value = profile?.lastError ?? ''
    if (!profile) return
    const plan = structuredClone(profile.plan)
    start.value = formatSeed(plan.start)
    end.value = formatSeed(plan.end)
    list.value = plan.hasSeedList ? {profileId: profile.id, count: plan.seedCount, start: plan.start, end: plan.end} : undefined
    conditionGroups.value = plan.conditionGroups
    params.value = {...plan.params}
    concurrency.value = Math.min(maxConcurrency.value, profile.concurrency)
    name.value = profile.name
  }
  function accept(e: SearchProgressEvent): void {
    if (e.mode !== mode || !e.profileId) return
    const target = profiles.value.find(p => p.id === e.profileId)
    if (!target || current.value?.id !== target.id) return
    const updated = {...target, nextPosition: e.nextPosition, totalHits: e.totalHits,
      status: e.status, cancelled: e.status === 'cancelled', lastError: e.error}
    current.value = updated
    profiles.value = [updated, ...profiles.value.filter(v => v.id !== updated.id)]
    if (e.done) {
      if (active.value === mode) active.value = null
    } else active.value = mode
    runError.value = e.error
    scanRate.value = e.scanRate
    rateHistory.value = e.rateHistory ?? []
    etaSeconds.value = e.etaSeconds
  }
  async function reload(id?: string): Promise<void> {
    profiles.value = await api.listProfiles(mode)
    const state = await api.getSearchState()
    const target = state.mode === mode && !state.done ? state.profileId : id
    select(profiles.value.find(p => p.id === target) ?? profiles.value[0])
    if (state.mode === mode && !state.done) accept(state)
    else if (active.value === mode) active.value = null
  }
  const unsubscribe = observeSeedSearch(accept)
  onBeforeUnmount(unsubscribe)
  watch(meta, async (data) => {
    if (!data) return
    params.value = {...data.defaultParams}
    end.value = formatSeed(data.maxSeed)
    concurrency.value = data.defaultConcurrency
    try {
      migration ??= migrateLegacyProfiles().catch(reason => {
        message.warning('旧档案迁移未完成，原记录已保留。' + describe(reason))
      })
      await migration
      await reload()
      ready.value = true
    } catch (reason) { error.value = describe(reason) }
  }, {immediate: true})
  onActivated(async () => {
    if (!ready.value) return
    try {
      const snapshot = await api.getSearchState()
      if (snapshot.mode === mode && (!snapshot.done || running.value)) accept(snapshot)
    } catch (reason) { error.value = describe(reason) }
  })
  watch([page, () => current.value?.id, () => Math.min(current.value?.totalHits ?? 0, page.value * (meta.value?.pageSize ?? 0))],
    async (_, previous, cleanup) => {
      let stale = false
      cleanup(() => { stale = true })
      if (!current.value || previous[0] !== page.value || previous[1] !== current.value.id) rows.value = []
      if (!current.value) return
      try {
        const response = await api.getHitsPage(current.value.id, page.value)
        if (!stale) rows.value = response.items
      } catch (reason) { if (!stale) error.value = describe(reason) }
    })

  // =============== 原生任务与对话框 ===============
  function draft(): SaveProfileRequest {
    const source = list.value
    if (!source && (![start.value, end.value].every(v => /^\d{1,8}$/.test(v.trim())))) throw Error('请输入 1 至 8 位数字种子')
    return {
      name: name.value.trim(), concurrency: concurrency.value, seedListToken: source?.token, sourceProfileId: source?.profileId,
      plan: {mode, params: params.value, start: source?.start ?? Number(start.value), end: source?.end ?? Number(end.value),
        seedCount: source?.count ?? 0, hasSeedList: !!source, conditionGroups: conditionGroups.value},
    }
  }
  async function perform(action: () => Promise<void>): Promise<void> {
    if (saving.value || !ready.value) return
    error.value = runError.value = ''
    saving.value = true
    try { await action() }
    catch (reason) { error.value = describe(reason); message.error(error.value) }
    finally { saving.value = false }
  }
  const save = () => perform(async () => {
    const saved = await api.saveProfile({...draft(), profileId: current.value?.id})
    profiles.value = [saved, ...profiles.value.filter(v => v.id !== saved.id)]
    select(saved)
    message.success('档案已保存')
  })
  const remove = () => perform(async () => {
    if (!current.value) return
    await api.deleteProfile(current.value.id)
    list.value = undefined
    await reload()
  })
  const run = (resume: boolean) => perform(async () => {
    if (active.value) return
    const req = resume ? {profileId: current.value?.id, name: name.value, concurrency: concurrency.value} : draft()
    active.value = mode
    rateHistory.value = []
    scanRate.value = 0
    etaSeconds.value = null
    try {
      const state = await api.startSearch({...req, resume})
      await reload(state.profileId)
      accept(await api.getSearchState())
    } catch (reason) { active.value = null; throw reason }
  })
  const stop = async (cancel: boolean): Promise<void> => {
    if (!running.value) return
    try { accept(await (cancel ? api.cancelSearch() : api.pauseSearch())) }
    catch (reason) { runError.value = describe(reason) }
  }
  const importList = () => perform(async () => {
    const result = await api.importSeedList()
    if (!result.canceled) list.value = result
  })
  const importRule = () => perform(async () => {
    const result = await api.importRules(mode)
    if (!result.canceled) conditionGroups.value = result.conditionGroups
  })
  async function exported(request: Promise<Awaited<ReturnType<typeof api.exportHits>>>): Promise<void> {
    const file = await request
    if (!file.canceled) message.success(`已导出至 ${file.path}`)
  }
  return {name, start, end, list, concurrency, maxConcurrency, params, conditionGroups, profiles, current, rows, page, ready, running,
    saving, done, canResume, isLegacyProfile, error, runError, scanRate, rateHistory, etaSeconds, select, remove, save, run,
    pause: () => stop(false), cancel: () => stop(true), importList, importRule,
    exportRule: () => perform(() => exported(api.exportRules(mode, conditionGroups.value))),
    exportList: () => perform(() => exported(api.exportSeedList(list.value?.profileId, list.value?.token))),
    exportHits: () => perform(async () => { if (current.value) await exported(api.exportHits(current.value.id)) }),
    reset: (preset: boolean) => { conditionGroups.value = preset ? example(mode) : [[newGroup()]] }}
}
