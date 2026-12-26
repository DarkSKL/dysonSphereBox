// 两类搜索分别维护表单和档案，页面共享活动任务标识；星系查看使用原有独立查询实例。
import {computed, onBeforeUnmount, onDeactivated, ref, shallowRef, watch, type Ref} from 'vue'
import {useMessage} from 'naive-ui'
import {
  compileSearch, DEFAULT_SEED_PARAMS, ENGINE_VERSION, formatSeed, maxConcurrency, MAX_SEED_VALUE,
  parseSeedText, RULE_VERSION, scanBounds, searchGroupRows, startPool, upgradeSearchGroup, type SearchGroup, type SearchHit, type SearchPlan,
} from '../../packages/DSP-Seed-Finder/index'
import {listProfiles, pageSize, readHits, replaceProfile, writeProfile, type SeedProfile} from '../../services/seed-profiles'

export type Mode = SearchPlan['mode']
const version = `${ENGINE_VERSION}:${RULE_VERSION}:1`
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

export function useSeedSearch(mode: Mode, active: Ref<Mode | null>) {
  const message = useMessage()
  const name = ref('')
  const start = ref('00000000')
  const end = ref(formatSeed(MAX_SEED_VALUE))
  const seeds = shallowRef<readonly number[]>()
  const concurrency = ref(Math.min(12, maxConcurrency))
  const params = ref({...DEFAULT_SEED_PARAMS})
  const conditionGroups = ref(example(mode))
  const profiles = shallowRef<SeedProfile[]>([])
  const current = shallowRef<SeedProfile>()
  const page = ref(1)
  const rows = shallowRef<SearchHit[]>([])
  const error = ref('')
  const runError = ref('')
  const ready = ref(false)
  const saving = ref(false)
  const running = computed(() => active.value === mode)
  const done = computed(() => current.value && current.value.next > scanBounds(current.value.plan).end)
  const isLegacyProfile = computed(() => !!current.value && current.value.version !== version)
  const canResume = computed(() => !!current.value && !isLegacyProfile.value && !done.value && !current.value.cancelled)
  let stop: ((cancel?: boolean) => void) | undefined
  let timer: number | undefined
  let closing = false

  // =============== 档案恢复与分页 ===============
  // 切换档案时恢复其不可变参数副本；切换标签不会卸载当前搜索。
  function select(profile?: SeedProfile): void {
    current.value = profile
    page.value = 1
    error.value = ''
    runError.value = ''
    if (!profile) return
    const plan = structuredClone(profile.plan)
    start.value = formatSeed(plan.start)
    end.value = formatSeed(plan.end)
    seeds.value = plan.seeds
    conditionGroups.value = searchGroupRows(plan).map((row) => row.map(upgradeSearchGroup))
    params.value = {...plan.params}
    concurrency.value = Math.min(maxConcurrency, profile.concurrency)
    name.value = profile.name
  }

  void listProfiles().then(list => {
    profiles.value = list.filter(p => p.plan.mode === mode).sort((a, b) => b.updated - a.updated)
    select(profiles.value[0])
    ready.value = true
  }).catch(reason => { error.value = `无法打开本地档案：${reason}` })

  watch([page, () => current.value?.id, () => Math.min(current.value?.totalHits ?? 0, page.value * pageSize)],
    async (_, previous, cleanup) => {
      let stale = false
      cleanup(() => { stale = true })
      if (!current.value || previous[0] !== page.value || previous[1] !== current.value.id) rows.value = []
      if (!current.value) return
      try {
        const results = await readHits(current.value.id, page.value)
        if (!stale) rows.value = results
      } catch (reason) {
        if (!stale) error.value = `读取结果失败：${reason}`
      }
    })

  async function remove(): Promise<void> {
    if (running.value || !current.value) return
    ready.value = false
    try {
      await writeProfile(current.value, [], true)
      profiles.value = profiles.value.filter(p => p.id !== current.value?.id)
      select(profiles.value[0])
    } catch (reason) {
      error.value = `删除失败：${reason}`
    } finally {
      ready.value = true
    }
  }

  // =============== 当前档案保存 ===============
  // 说明：把面板中的名称、范围、并发、参数与条件写回当前档案；条件或范围变化时清空旧命中并重置进度，未变化时保留现有结果。
  // 边界：活动搜索、列表未就绪或正在保存时拒绝写入，避免与连续进度提交交错；校验失败时保持原档案与草稿不变。
  function draftPlan(): SearchPlan {
    const list = seeds.value
    const plan: SearchPlan = {
      mode, start: list?.[0] ?? parseSeedText(start.value), end: list?.at(-1) ?? parseSeedText(end.value),
      ...(list ? {seeds: list} : {}),
      conditionGroups: conditionGroups.value, params: params.value,
    }
    return JSON.parse(JSON.stringify(plan)) as SearchPlan
  }

  async function save(): Promise<void> {
    if (running.value || !ready.value || !current.value || saving.value) return
    error.value = ''
    const target = current.value
    let plan: SearchPlan
    try {
      plan = draftPlan()
      compileSearch(plan)
    } catch (reason) {
      error.value = `档案保存失败：${reason instanceof Error ? reason.message : String(reason)}`
      message.error(error.value)
      return
    }
    const {combine: _combine, groups: _groups, ...savedPlan} = target.plan
    const previous = {...savedPlan, conditionGroups: searchGroupRows(target.plan).map((row) => row.map(upgradeSearchGroup))}
    const restart = target.version !== version || !samePlan(plan, previous)
    const saved: SeedProfile = {
      ...target,
      name: name.value.trim() || target.name,
      plan,
      concurrency: Math.min(maxConcurrency, Math.max(1, Math.trunc(concurrency.value) || 1)),
      updated: Date.now(),
      ...(restart ? {version, next: scanBounds(plan).start, totalHits: 0, cancelled: false} : {}),
    }
    saving.value = true
    try {
      if (restart) await replaceProfile(saved)
      else await writeProfile(saved, [])
      profiles.value = [saved, ...profiles.value.filter(p => p.id !== saved.id)]
      current.value = saved
      name.value = saved.name
      start.value = formatSeed(plan.start)
      end.value = formatSeed(plan.end)
      if (restart) {
        page.value = 1
        rows.value = []
      }
      message.success(restart ? '档案已保存，搜索进度已重置' : '档案已保存')
    } catch (reason) {
      error.value = `档案保存失败：${reason instanceof Error ? reason.message : String(reason)}`
      message.error(error.value)
    } finally {
      saving.value = false
    }
  }

  // =============== 连续进度与写入 ===============
  // 串行提交，写入失败时停在最后成功的事务。关闭窗口最多丢弃尚未提交的连续区间。
  function run(resume = false): void {
    if (active.value || !ready.value || saving.value) return
    error.value = ''
    runError.value = ''
    closing = false
    try {
      let profile: SeedProfile
      if (resume && current.value) {
        if (current.value.version !== version) throw Error('引擎或规则版本已变更，请新建搜索')
        const threads = concurrency.value
        select(current.value)
        concurrency.value = threads
        profile = {...current.value, concurrency: threads, cancelled: false}
      } else {
        const plan = draftPlan()
        compileSearch(plan)
        profile = {id: crypto.randomUUID(), name: name.value.trim() || `${mode === 'star' ? '恒星' : '星系'} ${new Date().toLocaleString()}`,
          plan, version, concurrency: concurrency.value, next: scanBounds(plan).start, totalHits: 0, updated: Date.now(), cancelled: false}
      }
      const endPosition = scanBounds(profile.plan).end
      let next = profile.next
      let pending: SearchHit[] = []
      let writing = false
      let cancelled = false
      let initial = true
      const finish = () => {
        window.clearInterval(timer)
        terminate()
        stop = undefined
        active.value = null
      }
      async function flush(): Promise<void> {
        if (writing) return
        if (!initial && next === profile.next && !cancelled) {
          if (closing) finish()
          return
        }
        writing = true
        const added = pending
        pending = []
        const saved = {...profile, next, totalHits: profile.totalHits + added.length, updated: Date.now(), cancelled}
        try {
          await writeProfile(saved, added, false, initial && !resume)
          profile = saved
          current.value = saved
          profiles.value = [saved, ...profiles.value.filter(item => item.id !== saved.id)]
          initial = false
        } catch (reason) {
          runError.value = `档案保存失败，搜索已停止：${reason}`
          finish()
          return
        } finally {
          writing = false
        }
        if (closing) {
          if (next !== saved.next || cancelled !== saved.cancelled) void flush()
          else finish()
        }
      }
      const terminate = startPool(profile.plan, next, profile.concurrency, (position, hits) => {
        next = position
        pending.push(...hits)
        if (next > endPosition) stop?.()
      }, reason => {
        runError.value = reason.message
        stop?.()
      })
      active.value = mode
      page.value = 1
      current.value = profile
      stop = (cancel = false) => {
        if (closing) return
        closing = true
        cancelled = cancel
        terminate()
        void flush()
      }
      timer = window.setInterval(flush, 500)
      void flush()
    } catch (reason) {
      error.value = reason instanceof Error ? reason.message : String(reason)
    }
  }
  onDeactivated(() => stop?.())
  onBeforeUnmount(() => stop?.())
  return {name, start, end, seeds, concurrency, params, conditionGroups, profiles, current, rows, page, ready, running,
    saving, done, canResume, isLegacyProfile, error, runError, select, remove, save, run, pause: () => stop?.(), cancel: () => stop?.(true),
    reset: (preset: boolean) => { conditionGroups.value = preset ? example(mode) : [[newGroup()]] }}
}

// 比较同一字段顺序的实际扫描配置，兼容旧档案与列表单独存储后的对象键顺序。
function samePlan(first: SearchPlan, second: SearchPlan): boolean {
  const snapshot = (plan: SearchPlan) => [plan.mode, plan.start, plan.end, plan.seeds, plan.params, searchGroupRows(plan)]
  return JSON.stringify(snapshot(first)) === JSON.stringify(snapshot(second))
}
