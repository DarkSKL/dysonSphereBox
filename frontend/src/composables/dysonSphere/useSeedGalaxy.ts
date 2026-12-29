// 文件职责：管理当前星图、局部筛选、选中星体与面积查询。
// 使用：观测台借用原生快照，仅在界面切换资源口径。边界：不模拟星系或编译规则。
import {computed, onMounted, reactive, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import {filterGalaxy, generateGalaxy, getMeta, getStarLandPercents} from '../../services/dysonSphere/seed'
import {formatSeed} from '../../services/dysonSphere/seed-presentation'
import type {GalaxyView, ResourceMode, RuleDraft, SearchHit, SearchPlan, SeedMeta, SeedParams, VeinType} from '../../types/seed'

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


export function useSeedGalaxy() {
  // =============== 输入草稿与原生快照 ===============
  const message = useMessage()
  const meta = shallowRef<SeedMeta>()
  const seedText = ref('00000001')
  const paramDraft = reactive<SeedParamDraft>({starCount: 64, resourceMultiplier: 1, hiveInitialColonize: 1, hiveMaxDensity: 1})
  const resourceMode = ref<ResourceMode>('actual')
  const galaxy = shallowRef<GalaxyView | null>(null)
  const singleLoading = ref(false)
  const singleError = ref('')
  const filterLoading = ref(false)
  const filterError = ref('')
  const filterSource = ref<FilterSource | null>(null)
  const filterIndexSet = shallowRef<ReadonlySet<number>>(new Set())
  const filterApplied = computed(() => filterSource.value !== null)
  const onlyMatched = ref(true)
  const highlightedVein = ref<VeinType | null>(null)
  const selectedStarIndex = ref(0)
  const selectedPlanetIndex = ref(0)
  const selectedStar = computed(() => galaxy.value?.stars[selectedStarIndex.value] ?? null)
  const visibleStars = computed(() => {
    const stars = galaxy.value?.stars ?? []
    return onlyMatched.value && filterApplied.value ? stars.filter(s => filterIndexSet.value.has(s.index)) : stars
  })
  const resourceHighlightSet = computed(() => {
    const vein = highlightedVein.value
    return new Set((galaxy.value?.stars ?? []).filter(s => vein && (resourceMode.value === 'actual'
      ? s.actualResources?.some(item => item.veinType === vein && item.amount > 0)
      : s.resources.some(item => item.veinType === vein && item.max > 0))).map(s => s.index))
  })
  const draftStale = computed(() => !!galaxy.value && (Number(seedText.value) !== galaxy.value.seed || !sameParams(paramDraft, galaxy.value.params)))
  const canSubmitSingle = computed(() => !singleLoading.value && !filterLoading.value)
  const canApplyRule = computed(() => !!galaxy.value && canSubmitSingle.value)
  const syncParamDraft = (params: SeedParams): void => { Object.assign(paramDraft, params) }
  const setParam = (key: keyof SeedParamDraft, value: number): void => { paramDraft[key] = value }
  const toggleHighlightedVein = (value: VeinType | null): void => { highlightedVein.value = highlightedVein.value === value ? null : value }
  function selectStar(index: number): void {
    if (!galaxy.value?.stars[index]) return
    selectedStarIndex.value = index
    selectedPlanetIndex.value = 0
  }
  function selectPlanet(index: number): void {
    if (selectedStar.value?.planets[index]) selectedPlanetIndex.value = index
  }

  // =============== 按需适建区域 ===============
  // 说明：切换星图时替换本次会话缓存，旧请求不会覆盖新星图或当前被检验的恒星。
  const areas = shallowRef<readonly number[]>()
  let areaCache = new Map<number, readonly number[]>()
  const selectedPlanet = computed(() => {
    const planet = selectedStar.value?.planets[selectedPlanetIndex.value]
    return planet ? {...planet, landPercent: areas.value?.[planet.index]} : null
  })
  watch([galaxy, selectedStarIndex], async ([g, index], _, cleanup) => {
    let stale = false
    cleanup(() => { stale = true })
    areas.value = areaCache.get(index)
    if (!g || areas.value || !g.stars[index]) return
    const cache = areaCache
    try {
      const result = await getStarLandPercents(g.seed, g.params, index)
      cache.set(index, result.landPercents)
      if (!stale) areas.value = result.landPercents
    } catch (reason) {
      if (!stale) message.warning('适建区域读取失败，' + String(reason))
    }
  })

  // =============== 生成、筛选与命中定位 ===============
  let filterSeq = 0
  function clearAppliedFilter(): void {
    filterSeq++
    filterLoading.value = false
    filterIndexSet.value = new Set()
    filterSource.value = null
    filterError.value = ''
    onlyMatched.value = true
  }
  async function load(hit?: SearchHit): Promise<void> {
    if (!canSubmitSingle.value) return
    singleLoading.value = true
    singleError.value = ''
    try {
      if (!meta.value) {
        meta.value = await getMeta()
        syncParamDraft(meta.value.defaultParams)
      }
      const input = seedText.value.trim()
      if (!/^\d{1,8}$/.test(input)) throw Error('请输入 1 至 8 位数字种子')
      const g = await generateGalaxy(Number(input), {...paramDraft}, 'actual')
      areaCache = new Map()
      clearAppliedFilter()
      galaxy.value = g
      seedText.value = formatSeed(g.seed)
      if (hit) {
        filterIndexSet.value = new Set(hit.indexes)
        filterSource.value = 'search'
      }
      selectStar(hit?.indexes[0] ?? 0)
    } catch (reason) {
      singleError.value = reason instanceof Error ? reason.message : String(reason)
    } finally { singleLoading.value = false }
  }
  const submitGalaxy = (): Promise<void> => load()
  function openHit(hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void {
    if (!canSubmitSingle.value) return
    seedText.value = formatSeed(hit.seed)
    syncParamDraft(plan.params)
    void load(plan.mode === 'star' && useSavedMatches ? hit : undefined)
  }
  async function applyRuleToCurrent(draft: RuleDraft): Promise<void> {
    const g = galaxy.value
    if (!g || !canApplyRule.value) return
    const seq = ++filterSeq
    filterLoading.value = true
    filterError.value = ''
    try {
      const result = await filterGalaxy(g.seed, g.params, draft)
      if (seq !== filterSeq || galaxy.value !== g) return
      filterSource.value = 'local'
      filterIndexSet.value = new Set(result.indexes)
      onlyMatched.value = true
      if (result.indexes.length) selectStar(result.indexes[0])
      message.success(`当前星系有 ${result.indexes.length} 颗恒星符合规则`)
    } catch (reason) {
      if (seq === filterSeq) filterError.value = reason instanceof Error ? reason.message : String(reason)
    } finally { if (seq === filterSeq) filterLoading.value = false }
  }
  function randomizesSeed(autoSubmit: boolean): void {
    if (!meta.value) return
    seedText.value = formatSeed(Math.floor(Math.random() * (meta.value.maxSeed + 1)))
    if (autoSubmit) void submitGalaxy()
  }
  async function copySeedValue(seed: number): Promise<void> {
    try { await copyText(formatSeed(seed)); message.success('已复制种子') }
    catch { message.error('复制失败，请手动复制') }
  }
  function copyCurrentSeed(): void {
    if (!/^\d{1,8}$/.test(seedText.value.trim())) { message.warning('请输入有效的种子'); return }
    void copySeedValue(Number(seedText.value))
  }
  onMounted(() => { void submitGalaxy() })
  return {
    meta, seedText, paramDraft, resourceMode, galaxy, singleError, filterError, singleLoading, filterLoading,
    filterIndexSet, filterSource, filterApplied, onlyMatched, highlightedVein, draftStale, resourceHighlightSet,
    canApplyRule, canSubmitSingle, visibleStars, selectedStar, selectedPlanet, selectStar, selectPlanet,
    clearAppliedFilter, toggleHighlightedVein, copyCurrentSeed, copySeedValue, syncParamDraft, setParam,
    randomizesSeed, submitGalaxy, openHit, applyRuleToCurrent,
  }
}
