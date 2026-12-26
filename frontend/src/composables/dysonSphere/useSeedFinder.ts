// 文件职责：协调星系查看的表单草稿、单查、筛选、命中定位与页面生命周期回收。
// 使用：pages/dysonSphere/seed.vue 通过本组合式函数驱动组件；所有计算与缓存都委托 seed-repository。
// 边界：组件只渲染返回状态与调用动作；本层不直接创建 Worker、访问 WASM 或持久化任何数据。

import {computed, onActivated, onBeforeUnmount, onDeactivated, reactive, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import {
  DEFAULT_SEED_PARAMS,
  SeedFinderError,
  compileRuleDraft,
  formatSeed,
  logSeedFinderFailure,
  parseSeedText,
  randomSeedValue,
  userMessageForError,
  validateSeedParams,
  type EngineRule,
  type GalaxyView,
  type RuleDraft,
  type SeedParams,
  type SeedQueryInput,
  type SearchHit,
  type SearchPlan,
  type StarFilterResult,
  type StarView,
} from '../../packages/DSP-Seed-Finder/index'
import {createEmptyRuleDraft, describeEngineRule} from '../../pages/services/dysonSphere/seed-presentation'
import {seedRepository} from '../../services/seed-repository'

export interface SeedParamDraft {
  starCount: number
  resourceMultiplier: number
  hiveInitialColonize: number
  hiveMaxDensity: number
}

type FilterSource = 'local' | 'search'

function sameParams(a: SeedParams, b: SeedParams): boolean {
  return a.starCount === b.starCount
    && a.resourceMultiplier === b.resourceMultiplier
    && a.hiveInitialColonize === b.hiveInitialColonize
    && a.hiveMaxDensity === b.hiveMaxDensity
}

async function copyText(text: string): Promise<void> {
  const runtime = (window as Window & {runtime?: {ClipboardSetText?: unknown}}).runtime
  if (typeof runtime?.ClipboardSetText === 'function') {
    await ClipboardSetText(text)
    return
  }
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text)
    return
  }
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.style.position = 'fixed'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  document.execCommand('copy')
  document.body.removeChild(textarea)
}

function describeCaught(error: unknown): string {
  if (error instanceof SeedFinderError) return error.message
  return userMessageForError(error)
}

export function useSeedFinder() {
  const message = useMessage()

  // =============== 表单草稿与已提交结果 ===============
  // 说明：草稿独立于结果保存；生成成功才替换星图与筛选结果，失败时保留上次成功快照并标记过期。
  const seedText = ref('00000001')
  const paramDraft = reactive<SeedParamDraft>({
    starCount: DEFAULT_SEED_PARAMS.starCount,
    resourceMultiplier: DEFAULT_SEED_PARAMS.resourceMultiplier,
    hiveInitialColonize: DEFAULT_SEED_PARAMS.hiveInitialColonize,
    hiveMaxDensity: DEFAULT_SEED_PARAMS.hiveMaxDensity,
  })
  const ruleDraft = ref<RuleDraft>(createEmptyRuleDraft())
  const galaxy = shallowRef<GalaxyView | null>(null)
  const filterResult = shallowRef<Omit<StarFilterResult, 'rule'> & {rule?: EngineRule} | null>(null)
  const filterSource = ref<FilterSource | null>(null)
  const onlyMatched = ref(true)
  const selectedStarIndex = ref(0)
  const selectedPlanetIndex = ref<number | null>(null)
  const singleLoading = ref(false)
  const singleError = ref<string | null>(null)
  const filterLoading = ref(false)
  const filterError = ref<string | null>(null)

  let singleSeq = 0
  let filterSeq = 0
  let pageActive = true

  const parsedDraftSeed = computed<number | null>(() => {
    try {
      return parseSeedText(seedText.value)
    } catch {
      return null
    }
  })

  const parsedDraftParams = computed<SeedParams | null>(() => {
    try {
      return validateSeedParams({...paramDraft})
    } catch {
      return null
    }
  })

  const draftStale = computed(() => {
    const current = galaxy.value
    if (!current) return false
    const seed = parsedDraftSeed.value
    const params = parsedDraftParams.value
    if (seed === null || !params) return true
    return seed !== current.seed || !sameParams(params, current.params)
  })

  const compiledDraftRule = computed<EngineRule | null>(() => {
    try {
      return compileRuleDraft(ruleDraft.value)
    } catch {
      return null
    }
  })

  const ruleDraftSummary = computed(() => {
    if (ruleDraft.value.conditions.length === 0) return '未添加规则'
    return compiledDraftRule.value ? describeEngineRule(compiledDraftRule.value) : '规则参数不完整或超出上限'
  })

  const filterApplied = computed(() => {
    const result = filterResult.value
    const current = galaxy.value
    return Boolean(result && current && result.seed === current.seed && sameParams(result.params, current.params))
  })

  const filterIndexSet = computed<ReadonlySet<number>>(() => new Set(filterApplied.value && filterResult.value ? filterResult.value.indexes : []))

  const filterRuleMatchesDraft = computed(() => {
    const result = filterResult.value
    const compiled = compiledDraftRule.value
    return Boolean(result && compiled && JSON.stringify(result.rule) === JSON.stringify(compiled))
  })

  const visibleStars = computed<readonly StarView[]>(() => {
    const current = galaxy.value
    if (!current) return []
    if (filterApplied.value && onlyMatched.value) {
      return current.stars.filter((star) => filterIndexSet.value.has(star.index))
    }
    return current.stars
  })

  const selectedStar = computed<StarView | null>(() => {
    const current = galaxy.value
    if (!current) return null
    const found = current.stars.find((star) => star.index === selectedStarIndex.value)
    if (filterApplied.value && onlyMatched.value) {
      if (found && filterIndexSet.value.has(found.index)) return found
      return visibleStars.value[0] ?? null
    }
    return found ?? current.stars[0] ?? null
  })

  const selectedPlanet = computed(() => {
    const star = selectedStar.value
    if (!star) return null
    return star.planets.find((planet) => planet.index === selectedPlanetIndex.value) ?? star.planets[0] ?? null
  })

  watch(() => selectedStar.value?.index, () => {
    const star = selectedStar.value
    if (!star) {
      selectedPlanetIndex.value = null
      return
    }
    if (!star.planets.some((planet) => planet.index === selectedPlanetIndex.value)) {
      selectedPlanetIndex.value = star.planets[0]?.index ?? null
    }
  }, {flush: 'sync'})

  const singleBusy = computed(() => singleLoading.value || filterLoading.value)
  const canSubmitSingle = computed(() => !singleBusy.value)
  const canApplyRule = canSubmitSingle

  // =============== 种子与表单动作 ===============
  function syncParamDraft(params: SeedParams): void {
    paramDraft.starCount = params.starCount
    paramDraft.resourceMultiplier = params.resourceMultiplier
    paramDraft.hiveInitialColonize = params.hiveInitialColonize
    paramDraft.hiveMaxDensity = params.hiveMaxDensity
  }

  function readParams(): SeedParams | null {
    try {
      return validateSeedParams({...paramDraft})
    } catch (error) {
      singleError.value = describeCaught(error)
      return null
    }
  }

  function setParam(key: keyof SeedParams, value: unknown): void {
    if (typeof value !== 'number' || !Number.isFinite(value)) return
    paramDraft[key] = value
  }

  function randomizesSeed(): void {
    seedText.value = formatSeed(randomSeedValue())
    singleError.value = null
  }

  async function copySeedValue(seed: number): Promise<void> {
    const text = formatSeed(seed)
    try {
      await copyText(text)
      message.success(`已复制种子 ${text}`)
    } catch {
      message.error('复制失败，请手动选择种子文本')
    }
  }

  async function copyCurrentSeed(): Promise<void> {
    let text: string
    try {
      text = formatSeed(parseSeedText(seedText.value))
    } catch {
      message.warning('请输入有效种子后再复制')
      return
    }
    try {
      await copyText(text)
      message.success(`已复制种子 ${text}`)
    } catch {
      message.error('复制失败，请手动选择种子文本')
    }
  }

  // =============== 单星系生成与规则筛选 ===============
  async function loadGalaxy(
    input: SeedQueryInput,
    options: {hit?: SearchHit} = {},
  ): Promise<GalaxyView | null> {
    const seq = ++singleSeq
    singleLoading.value = true
    singleError.value = null
    try {
      const result = await seedRepository.generate(input, true)
      if (!pageActive || seq !== singleSeq) return null
      galaxy.value = result
      const firstStar = result.stars[0] ?? null
      if (options.hit) {
        filterSeq += 1
        filterResult.value = {
          seed: result.seed,
          params: result.params,
          indexes: [...options.hit.indexes],
          engineVersion: result.engineVersion,
          ruleVersion: result.ruleVersion,
        }
        filterSource.value = 'search'
        onlyMatched.value = true
        filterError.value = null
        filterLoading.value = false
        selectedStarIndex.value = options.hit.indexes[0] ?? firstStar?.index ?? 0
      } else {
        filterSeq += 1
        filterResult.value = null
        filterSource.value = null
        onlyMatched.value = true
        filterError.value = null
        filterLoading.value = false
        selectedStarIndex.value = firstStar?.index ?? 0
      }
      const star = result.stars.find((item) => item.index === selectedStarIndex.value) ?? firstStar
      selectedPlanetIndex.value = star?.planets[0]?.index ?? null
      return result
    } catch (error) {
      if (!pageActive || seq !== singleSeq) return null
      singleError.value = describeCaught(error)
      logSeedFinderFailure('page.generate', error)
      return null
    } finally {
      if (pageActive && seq === singleSeq) singleLoading.value = false
    }
  }

  async function submitGalaxy(): Promise<void> {
    if (!canSubmitSingle.value) return
    let seed: number
    try {
      seed = parseSeedText(seedText.value)
    } catch (error) {
      singleError.value = describeCaught(error)
      return
    }
    const params = readParams()
    if (!params) return
    const result = await loadGalaxy({seed, ...params})
    if (!result) return
    seedText.value = formatSeed(result.seed)
    syncParamDraft(result.params)
  }

  async function applyRuleToCurrent(): Promise<void> {
    if (!canApplyRule.value) return
    const current = galaxy.value
    if (!current) {
      filterError.value = '请先生成或查看一个星系后再应用筛选规则'
      return
    }
    let rule: EngineRule
    try {
      rule = compileRuleDraft(ruleDraft.value)
    } catch (error) {
      filterError.value = describeCaught(error)
      return
    }
    const seq = ++filterSeq
    filterLoading.value = true
    filterError.value = null
    try {
      const result = await seedRepository.searchStar({seed: current.seed, ...current.params}, rule, true)
      if (!pageActive || seq !== filterSeq) return
      if (!galaxy.value || galaxy.value.seed !== result.seed || !sameParams(galaxy.value.params, result.params)) return
      filterResult.value = result
      filterSource.value = 'local'
      onlyMatched.value = true
      if (result.indexes.length > 0) selectedStarIndex.value = result.indexes[0]
      message.success(result.indexes.length > 0
        ? `当前星系有 ${result.indexes.length} 颗恒星符合规则`
        : '当前星系没有符合规则的恒星')
    } catch (error) {
      if (!pageActive || seq !== filterSeq) return
      filterError.value = describeCaught(error)
      logSeedFinderFailure('page.searchStar', error)
    } finally {
      if (pageActive && seq === filterSeq) filterLoading.value = false
    }
  }

  function clearAppliedFilter(): void {
    filterSeq += 1
    filterLoading.value = false
    filterResult.value = null
    filterSource.value = null
    filterError.value = null
    onlyMatched.value = true
  }

  function clearRuleDraft(): void {
    ruleDraft.value = createEmptyRuleDraft()
    filterError.value = null
  }

  function selectStar(index: number): void {
    const star = galaxy.value?.stars.find((item) => item.index === index)
    if (!star) return
    selectedStarIndex.value = star.index
    selectedPlanetIndex.value = star.planets[0]?.index ?? null
  }

  function selectPlanet(index: number): void {
    const star = selectedStar.value
    if (!star || !star.planets.some((planet) => planet.index === index)) return
    selectedPlanetIndex.value = index
  }

  // 按档案快照打开；旧引擎和星系统计结果不作为当前引擎的恒星筛选索引。
  function openHit(hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void {
    if (singleBusy.value) return
    seedText.value = formatSeed(hit.seed)
    syncParamDraft(plan.params)
    void loadGalaxy({seed: hit.seed, ...plan.params}, plan.mode === 'star' && useSavedMatches ? {hit} : {})
  }

  // =============== 页面生命周期 ===============
  // 说明：离开页面即取消活动任务并释放 Worker 与查询大对象，只保留输入草稿，避免缓存残留。
  function cleanupPage(): void {
    pageActive = false
    singleSeq += 1
    filterSeq += 1
    singleLoading.value = false
    filterLoading.value = false
    singleError.value = null
    filterError.value = null
    galaxy.value = null
    filterResult.value = null
    filterSource.value = null
    onlyMatched.value = true
    selectedStarIndex.value = 0
    selectedPlanetIndex.value = null
    seedRepository.disposeAll()
  }

  onActivated(() => {
    pageActive = true
  })
  onDeactivated(() => {
    cleanupPage()
  })
  onBeforeUnmount(() => {
    cleanupPage()
  })

  return {
    // 草稿与选择
    seedText,
    paramDraft,
    ruleDraft,
    selectedStarIndex,
    selectedPlanetIndex,
    onlyMatched,
    // 结果与错误
    galaxy,
    filterResult,
    filterSource,
    singleError,
    filterError,
    singleLoading,
    filterLoading,
    // 派生状态
    draftStale,
    filterApplied,
    filterIndexSet,
    filterRuleMatchesDraft,
    visibleStars,
    selectedStar,
    selectedPlanet,
    ruleDraftSummary,
    singleBusy,
    canSubmitSingle,
    canApplyRule,
    // 动作
    setParam,
    randomizesSeed,
    copyCurrentSeed,
    copySeedValue,
    submitGalaxy,
    applyRuleToCurrent,
    clearAppliedFilter,
    clearRuleDraft,
    selectStar,
    selectPlanet,
    openHit,
  }
}
