import {computed, onScopeDispose, reactive, ref, shallowRef, watch} from 'vue'
import {industryworkspace, type environment, type factorycontract, type quant, type industryplan} from '../../../wailsjs/go/models'
import {useIndustrySession} from './industry-session'
import {describeFactoryDataset} from '../../services/dysonSphere/factory'
import {gameDirectory, loadGameDirectory} from '../../services/dysonSphere/game'
import {industryService as api, readIndustryBlueprint, type IndustryReport} from '../../services/industry-planner'

type Target = {key: number; item: number | null; rate: number | null; delivery: number | null}
type Rule = {item: number; choice: number; building: number}
type Choice = {value: number; label: string}
const CRITICAL_PHOTON_ITEM_ID = 1208
const issue = (e: unknown) => e instanceof Error ? e.message : String(e)
const directoryKey = (path: string) => path.replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase()

/** 编排跨星球规划页。昂贵的计算仅由生成按钮触发，路由缓存期间保留已选存档与结果。 */
export function useIndustryPlanner() {
  return useIndustrySession(createIndustryPlanner)
}

export function createIndustryPlanner() {
  const detail = shallowRef<factorycontract.DatasetDetail | null>(null)
  const root = ref(''), suggested = ref(''), rootExists = ref(false)
  const temporaryRoot = ref(false)
  const saves = shallowRef<environment.EnvironmentSaveItem[]>([])
  const saveId = ref<string | null>(null)
  const selection = shallowRef<industryworkspace.Selection | null>(null)
  const task = shallowRef<industryworkspace.Task | null>(null)
  const report = shallowRef<IndustryReport | null>(null)
  const developmentProgress = shallowRef<industryworkspace.TraceEvent | null>(null)
  const traceEvents = shallowRef<industryworkspace.TraceEvent[]>([])
  const traceGraph = shallowRef<industryworkspace.TraceGraph | null>(null)
  const traceTruncated = ref(false)
  let traceSequence = 0, pollSerial = 0
  const error = ref(''), exported = ref(''), busy = ref(false), exporting = ref(false), active = ref(true)
  const targets = ref<Target[]>([])
  let nextTargetKey = 0
  const addTarget = () => {
    if (targets.value.length < 100) targets.value.push({key: ++nextTargetKey, item: null, rate: 60, delivery: null})
  }
  const rules = ref<Rule[]>([]), ruleItem = ref<number | null>(null)
  const previewId = ref<number | null>(null), previewCode = ref(''), previewError = ref('')
  const resourceSite = ref<number | null>(null)
  const inspecting = ref(false)
  const form = reactive({
    center: null as number | null, warehouse: null as number | 'distributed' | null, preference: 'construction', profile: 'standard',
    mining: true, maximizeMining: false, facility: 2301, miningSpeed: 1, minerSpeed: 1, logistics: true, storage: true, minutes: 60,
    processByproducts: false, byproductProductIds: [] as number[], byproductMaterialSource: 'leftovers' as 'leftovers' | 'supplement',
    power: true, spray: false, sprayMode: 2, sprayPoints: 4, fuel: true, buffer: false,
    developFully: false, pauseBetweenWindows: false, useGPU: false, technologyMode: 'save', warpEnabled: true,
    foundation: 'none', belt: 1, sorter: 1, cargo: 200, cruise: 300, warp: 1000000, warpDistance: 120000, turnaround: 10, ships: 10,
    externalItems: [] as number[],
  })
  const items = computed<Choice[]>(() => (detail.value?.items ?? []).map(x => ({value: x.id, label: x.name})))
  const recipeIds = computed(() => new Set((detail.value?.recipes ?? []).flatMap(r => r.results)))
  const recipeItems = computed(() => {
    const added = new Set(rules.value.map(rule => rule.item))
    return items.value.filter(item => recipeIds.value.has(item.value) && !added.has(item.value))
  })
  // 交付目标与外供、配方选项分开。未读档时先列真实制造产物，读档后补齐可采集的原料。
  const lockedItems = computed(() => new Set(form.technologyMode === 'save' ? selection.value?.lockedItems : []))
  const deliveryItems = computed(() => {
    const ids = selection.value?.deliveryItems ? new Set(selection.value.deliveryItems) : recipeIds.value
    return items.value.filter(item => ids.has(item.value)).map(item => lockedItems.value.has(item.value)
      ? {...item, disabled: true} : item)
  })

  const energy = reactive({default: {mode:'auto', facilityId:2211, fuelItemId:0, gridCapacityMw:0, chargePlanetId:0, solarFactor:1, solarDuty:.5, nightSeconds:300}, allowedFacilityIds:[] as number[], overrides:[] as industryplan.EnergyOverride[]})
  const dyson = reactive({
    mode: 'unconfigured', supplies: [] as industryplan.DysonSupply[], lenses: true,
    externalPhotonLimitPerMinute: null as number | null,
  })
  // 只在展示和提交时合入自动外供，切换来源时仍以表单内的手选项为准。
  const autoSupplyPhoton = computed(() => dyson.mode === 'external' && !form.externalItems.includes(CRITICAL_PHOTON_ITEM_ID))
  const externalItems = computed({
    get: () => autoSupplyPhoton.value ? [...form.externalItems, CRITICAL_PHOTON_ITEM_ID] : form.externalItems,
    set: (ids: number[]) => {
      form.externalItems = autoSupplyPhoton.value ? ids.filter(id => id !== CRITICAL_PHOTON_ITEM_ID) : ids
    },
  })
  const externalItemOptions = computed(() => autoSupplyPhoton.value
    ? items.value.map(option => option.value === CRITICAL_PHOTON_ITEM_ID ? {...option, disabled: true} : option)
    : items.value)
  const overrideEnergy = (id:number) => {
    if (!energy.overrides.some(row=>row.planetId===id)) energy.overrides.push({planetId:id,choice:{...energy.default}} as industryplan.EnergyOverride)
  }
  const names = computed(() => new Map(items.value.map(x => [x.value, x.label])))
  const itemName = (id: number) => names.value.get(id) ?? String(id)
  const siteById = computed(() => new Map((selection.value?.sites ?? []).map(s => [s.id, s])))
  const centerSite = computed(() => form.center ? siteById.value.get(form.center) : undefined)
  const siteName = (id: number) => { const site = siteById.value.get(id); return site ? site.star + ' / ' + site.name : String(id) }
  const sites = computed(() => (selection.value?.sites ?? []).filter(s => !s.gas).map(s => ({label: siteName(s.id), value: s.id})))
  // 选择器按恒星 ID 分组，只在二级选项提交原有的数字星球 ID。
  const groupSites = (solidOnly: boolean) => {
    const groups = new Map<number, {label: string; value: string; children: Choice[]}>()
    for (const site of selection.value?.sites ?? []) {
      if (solidOnly && site.gas) continue
      let group = groups.get(site.starId)
      if (!group) {
        group = {label: site.star, value: `star:${site.starId}`, children: []}
        groups.set(site.starId, group)
      }
      const prefix = site.star + ' - '
      const label = site.name.startsWith(prefix) ? site.name.slice(prefix.length) : site.name
      group.children.push({label, value: site.id})
    }
    return [...groups.values()]
  }
  const deliverySites = computed(() => groupSites(true))
  const inspectSites = computed(() => groupSites(false))
  const currentResources = computed(() => resourceSite.value ? siteById.value.get(resourceSite.value) : undefined)
  async function inspectResources() {
    const selected = selection.value, id = resourceSite.value
    if (!selected || !id || inspecting.value) return
    inspecting.value = true
    try {
      const result = await api.inspect(selected.saveId, selected.snapshotId, id)
      if (selection.value !== selected) return
      selection.value = new industryworkspace.Selection({...selected, sites: selected.sites.map(s => s.id === id ? {...s, source: result.source, resources: result.resources} : s)})
    } catch (e) { if (selection.value === selected) error.value = issue(e) }
    finally { inspecting.value = false }
  }
  const candidates = (id: number) => (detail.value?.recipes ?? []).filter(x => x.results.includes(id))
  const directResourceItems = computed(() => {
    const result = new Set<number>()
    for (const site of selection.value?.sites ?? []) {
      if (site.gas) continue
      for (const resource of site.resources) {
        if (resource.kind === 'liquid' ||
          resource.kind === 'solid' && (site.source === 'candidate' || resource.source === 'candidate' ||
            (resource.availableCount ?? (resource.count ?? 0) - (resource.occupiedCount ?? 0)) > 0)) {
          result.add(resource.itemId)
        }
      }
    }
    return result
  })
  const recipeChoices = (r: Rule) => {
    const choices = candidates(r.item).map((x, i) => ({label: x.name, value: i + 1}))
    if (directResourceItems.value.has(r.item) || r.choice === 0) choices.push({label: '直接采集星球资源', value: 0})
    return choices
  }
  const directRules = computed(() => rules.value.filter(r => r.choice === 0))
  const directResourceError = computed(() => {
    if (!directRules.value.length) return ''
    if (!form.mining) return '直接采集星球资源需要启用新建采矿设施'
    for (const {item} of directRules.value) {
      if (externalItems.value.includes(item)) return itemName(item) + '不能同时直接采集和由玩家外供'
      if (!directResourceItems.value.has(item)) return '所选存档缺少可查的' + itemName(item) + '采集来源'
    }
    return ''
  })
  const selectedRecipe = (r: Rule): quant.Recipe | undefined => candidates(r.item)[r.choice - 1]
  const buildings = (r: Rule) => (selectedRecipe(r)?.factories ?? []).map((id, i) => ({label: itemName(id), value: i}))
  const addRule = () => {
    if (ruleItem.value && !rules.value.some(r => r.item === ruleItem.value) && candidates(ruleItem.value).length) {
      rules.value.push({item: ruleItem.value, choice: 1, building: 0})
    }
    ruleItem.value = null
  }
  // 读档前可先填目标。读档后重新核对可交付性，换档时保留玩家输入并给出调整原因。
  const targetError = computed(() => {
    if (!targets.value.length) return '添加交付目标，填写每分钟净产量。'
    for (const {item, rate} of targets.value) {
      if (!item || !rate || rate <= 0) return '请填好每个目标的产物和每分钟净产量。'
      if (lockedItems.value.has(item)) return itemName(item) + '的配方尚未解锁，请更换目标或模拟科技。'
      if (selection.value?.deliveryItems && !selection.value.deliveryItems.includes(item)) return itemName(item) + '没有可用的生产或采集方式。'
    }
    return ''
  })
  // 模拟科技按整件满船发运。输入框清空或旧表单残留小数时，试算与生成均等待修正。
  const cargoError = computed(() => form.logistics && form.technologyMode === 'custom' && (!Number.isSafeInteger(form.cargo) || form.cargo < 1)
    ? '请将单船载货件数填写为正整数。' : '')
  const running = computed(() => ['running', 'cancelling'].includes(task.value?.state ?? ''))
  const paused = computed(() => task.value?.state === 'paused')
  let version = 0, pageSerial = 0, directorySerial = 0, initialized = false
  let directoryRefresh: Promise<void> | undefined
  let timer: ReturnType<typeof setTimeout> | undefined, preview: AbortController | null = null
  const stopTimer = () => { clearTimeout(timer); timer = undefined }
  const closePreview = () => { preview?.abort(); preview = null; previewId.value = null; previewCode.value = ''; previewError.value = '' }
  // =============== 单星施工定位 ===============
  // 说明：仅打开时读取本星地标，关闭、切星或换档后忽略旧请求。
  const placementId = ref<number | null>(null), placementPage = ref(''), placementError = ref('')
  let placementSerial = 0
  const closePlacement = () => {
    ++placementSerial
    placementId.value = null
    placementPage.value = placementError.value = ''
  }
  async function showPlacement(id: number) {
    if (!task.value || !report.value?.exportable) return
    closePlacement()
    const current = placementSerial
    placementId.value = id
    try {
      const page = await api.placement(task.value.id, id)
      if (current === placementSerial) placementPage.value = page
    } catch (e) { if (current === placementSerial) placementError.value = issue(e) }
  }
  const discard = () => {
    ++version
    stopTimer()
    closePreview(); closePlacement()
    const previous = task.value
    if (previous && ['running', 'paused'].includes(previous.state)) void api.cancel(previous.id).catch(() => {})
    report.value = null; task.value = null; exported.value = ''; error.value = ''
    developmentProgress.value = null
    traceEvents.value = []; traceGraph.value = null; traceTruncated.value = false; traceSequence = 0
  }
  watch([form, targets, rules, energy, dyson], discard, {deep: true, flush: 'sync'})

  // =============== 存档会话 ===============
  // 说明：首次打开目录时选择修改时间最新的存档；相同目录刷新保留手动选择和快照。
  async function selectLatestSave(items: environment.EnvironmentSaveItem[]) {
    saves.value = items
    let latest: environment.EnvironmentSaveItem | undefined
    let latestTime = -Infinity
    for (const item of items) {
      const time = Date.parse(item.lastModifiedAt)
      if (!latest || time > latestTime) {
        latest = item
        latestTime = Number.isNaN(time) ? -Infinity : time
      }
    }
    if (latest) await chooseSave(latest.id)
  }
  const clearSelection = () => {
    ++pageSerial; discard(); saveId.value = null; selection.value = null; resourceSite.value = null
    form.center = null; form.warehouse = null
    form.processByproducts = false; form.byproductProductIds = []; form.byproductMaterialSource = 'leftovers'
    energy.overrides = []; energy.default.chargePlanetId = 0
    dyson.supplies = []
    for (const t of targets.value) t.delivery = null
  }
  function refreshDefaultDirectory(reloadGame = true): Promise<void> {
    if (directoryRefresh) return directoryRefresh
    const serial = directorySerial
    directoryRefresh = (async () => {
      let opening = false
      try {
        if (reloadGame) await loadGameDirectory()
        const resolved = await api.directory()
        if (serial !== directorySerial) return
        suggested.value = resolved.path; rootExists.value = resolved.exists
        if (temporaryRoot.value) return
        if (root.value && resolved.exists && directoryKey(root.value) === directoryKey(resolved.path)) {
          const result = await api.saves()
          if (serial === directorySerial) {
            if (saveId.value) saves.value = result
            else await selectLatestSave(result)
          }
          return
        }
        if (root.value || selection.value || task.value) clearSelection()
        root.value = ''; saves.value = []
        if (!resolved.exists) { await api.revoke(); return }
        opening = true; busy.value = true
        const result = await api.authorize(resolved.path)
        if (serial !== directorySerial) return
        root.value = resolved.path
        await selectLatestSave(result)
      } catch (e) { if (serial === directorySerial) error.value = issue(e) }
      finally { if (opening && serial === directorySerial) busy.value = false }
    })().finally(() => { directoryRefresh = undefined })
    return directoryRefresh
  }
  async function initialize() {
    busy.value = true
    const outcomes = await Promise.allSettled([refreshDefaultDirectory(), describeFactoryDataset('Vanilla')] as const)
    if (outcomes[1].status === 'fulfilled') detail.value = outcomes[1].value
    for (const event of outcomes) if (event.status === 'rejected') error.value = issue(event.reason)
    initialized = true; busy.value = false
  }
  async function openDirectory(picker: boolean) {
    if (!picker) { await restoreDirectory(); return }
    const serial = ++directorySerial
    busy.value = true; error.value = ''
    try {
      const path = await api.choose()
      if (!path || serial !== directorySerial) return
      clearSelection(); temporaryRoot.value = true; root.value = path; saves.value = []
      const result = await api.saves()
      if (serial === directorySerial) await selectLatestSave(result)
    } catch (e) {
      if (serial === directorySerial) { clearSelection(); root.value = ''; saves.value = []; error.value = issue(e) }
    } finally { if (serial === directorySerial) busy.value = false }
  }
  async function restoreDirectory() {
    if (directoryRefresh) await directoryRefresh
    if (temporaryRoot.value) {
      ++directorySerial; temporaryRoot.value = false; clearSelection(); root.value = ''; saves.value = []
    }
    await refreshDefaultDirectory()
  }
  async function chooseSave(id: string) {
    clearSelection()
    const serial = pageSerial
    error.value = ''; busy.value = true; saveId.value = id
    try {
      const selected = await api.select(id)
      if (serial === pageSerial) {
        selection.value = selected
        setTechnology(selected.technology ? 'save' : 'custom')
      }
    } catch (e) { if (serial === pageSerial) error.value = issue(e) }
    finally { if (serial === pageSerial) busy.value = false }
  }
  function setTechnology(mode: string) {
    form.technologyMode = mode
    const tech = selection.value?.technology
    if (mode === 'save' && tech) {
      Object.assign(form, {miningSpeed:tech.miningSpeed, cargo:tech.shipCargo, cruise:tech.cruiseSpeed, warp:tech.warpSpeed, warpEnabled:tech.warpUnlocked})
    }
  }
  async function revoke() {
    const serial = ++directorySerial
    clearSelection(); temporaryRoot.value = false; root.value = ''; saves.value = []; busy.value = false
    try { await api.revoke() } catch (e) { if (serial === directorySerial) error.value = issue(e) }
  }
  watch(gameDirectory, () => { if (initialized && !directoryRefresh) void refreshDefaultDirectory(false) })

  // =============== 量化输入与任务进度 ===============
  // 说明：物品选择使用量化模块的一基配方序号，设备使用零基序号。关闭喷涂时所有配方均无加成。
  function request(includeSelectedProducts = true): industryworkspace.Request {
    const overrides = new Map(rules.value.map(r => [selectedRecipe(r)?.id, r.building]))
    const schemeForRecipe = (detail.value?.recipes ?? []).map(r => {
      const mode = form.spray && (r.proliferator & form.sprayMode) ? form.sprayMode : 0
      return {building: overrides.get(r.id) ?? 0, productionMode: mode, increasePoints: mode ? form.sprayPoints : 0}
    })
    const {mode, supplies, lenses, externalPhotonLimitPerMinute} = dyson
    const payload = new industryworkspace.Request({
      saveId: saveId.value, snapshotId: selection.value?.snapshotId,
      planning: {centerPlanetId: form.center ?? 0, storagePlanetId: form.storage && typeof form.warehouse === 'number' ? form.warehouse : 0,
        allowDistributedStorage: form.storage && form.warehouse === 'distributed', preference: form.preference, profile: form.profile,
        byproductProductIds: includeSelectedProducts && form.processByproducts ? [...form.byproductProductIds] : undefined,
        allowByproductSupplement: form.processByproducts && form.byproductMaterialSource === 'supplement' ? true : undefined,
        energy: {...energy, overrides: form.power ? energy.overrides : []},
        dyson: {mode, supplies: mode === 'sphere' ? supplies : [], lenses: mode === 'sphere' && lenses}, developFully:form.developFully,
        targetPlanetIds: targets.value.map(t => t.delivery ?? 0),
        enableMining: form.mining, enableOrbitalCollectors: false, enableLogistics: form.logistics, enableStorage: form.storage, storageMinutes: form.minutes,
        mining: {maximizeOutput: form.mining && form.maximizeMining, facilityId: form.facility, speedMultiplier: form.miningSpeed, facilityMultiplier: form.facility === 2316 ? form.minerSpeed : 1},
        logistics: {cargoPerVessel: form.logistics ? form.cargo : undefined, cruiseSpeed: form.cruise, warpSpeed: form.warp, warpEnabled: form.warpEnabled, warpDistance: form.warpDistance, turnaroundSeconds: form.turnaround, vesselsPerStation: form.ships},
        quant: {dataset: 'Vanilla', targets: targets.value.map(t => ({itemId: t.item, ratePerMinute: t.rate})),
          scheme: {itemRecipeChoices: Object.fromEntries(rules.value.filter(r => r.choice > 0).map(r => [itemName(r.item), r.choice])), schemeForRecipe},
          settings: {miningSpeedMultiple: form.miningSpeed, mineralizeList: Object.fromEntries(externalItems.value.map(id => [itemName(id), true])),
            directResourceItemIds: directRules.value.map(r => r.item)}}},
      options: {technologyMode: form.technologyMode, continuous: !form.pauseBetweenWindows, useGPU: form.useGPU, power: form.power, spray: form.spray, fuel: form.fuel, buffer: form.buffer, foundation: form.foundation, beltLevel: form.belt, inserterLevel: form.sorter},
    })
    // 旧版生成模型只复制已知字段，构造完成后再将可选上限交给 Wails。
    const dysonRequest: industryplan.DysonSettings & {externalPhotonLimitPerMinute?: number} = payload.planning.dyson
    if (mode === 'external' && externalPhotonLimitPerMinute !== null) {
      dysonRequest.externalPhotonLimitPerMinute = externalPhotonLimitPerMinute
    }
    return payload
  }

  // =============== 副产物加工选项 ===============
  // 说明：按主单独立试算每个候选；选择成品和调整优先级均不改变主单余料。
  const byproductQuery = computed(() => form.processByproducts && selection.value && detail.value && !targetError.value && !directResourceError.value && !cargoError.value
    ? request(false) : null)
  const byproductPreview = shallowRef<industryworkspace.ByproductProductPreview | null>(null)
  const byproductPreviewError = ref('')
  const byproductProductOptions = computed<Choice[]>(() => (byproductPreview.value?.products ?? [])
    .map(product => ({value: product.itemId, label: itemName(product.itemId)})))
  const byproductPreviewLoading = computed(() => Boolean(byproductQuery.value && !byproductPreview.value && !byproductPreviewError.value))
  const byproductHint = computed(() => {
    if (!selection.value) return '请先选择存档。'
    if (targetError.value) return targetError.value
    if (directResourceError.value) return directResourceError.value
    if (cargoError.value) return cargoError.value
    if (byproductPreviewError.value) return '余料试算失败：' + byproductPreviewError.value
    if (!byproductPreview.value) return '正在计算主单净余料和可加工的成品…'
    if (!byproductPreview.value.leftovers.length) return '当前交付目标没有净余料。'
    if (!byproductProductOptions.value.length) return form.byproductMaterialSource === 'leftovers'
      ? '只用这些余料做不出成品，可切换到「允许产线补齐辅料」。' : '当前配方下没有能消耗这些余料的成品。'
    return '先选的成品优先加工，实际交付量以生成的规划为准。'
  })
  watch(byproductQuery, (query, _, onCleanup) => {
    byproductPreview.value = null
    byproductPreviewError.value = ''
    if (!query) return
    // 合并连续编辑的产量输入。切换目标、配方或辅料来源后，只接受最新一次试算。
    let current = true
    const timer = setTimeout(async () => {
      try {
        const result = await api.previewByproducts(query)
        if (!current) return
        byproductPreview.value = result
        const allowed = new Set(result.products.map(product => product.itemId))
        const kept = form.byproductProductIds.filter(id => allowed.has(id))
        if (kept.length !== form.byproductProductIds.length) form.byproductProductIds = kept
      } catch (e) {
        if (current) byproductPreviewError.value = issue(e)
      }
    }, 180)
    onCleanup(() => { current = false; clearTimeout(timer) })
  })
  // =============== 生成前提示 ===============
  // 说明：只校验正在使用的控件。配方、地形和功率能否满足订单仍由正式求解核对。
  const startHint = computed(() => {
    if (!selection.value) return '请选择存档。'
    if (!detail.value) return '等待原版配方数据。'
    if (targetError.value || directResourceError.value) return targetError.value || directResourceError.value
    if (cargoError.value) return cargoError.value
    if (dyson.mode === 'sphere') {
      if (!dyson.supplies.length || dyson.supplies.some(s => !s.planetIds.length)) return '请在临界光子设置中添加戴森球并选择接收星球。'
      if (new Set(dyson.supplies.map(s => s.starId)).size !== dyson.supplies.length) return '每个恒星只能设置一次戴森球。'
    }
    if (form.power) {
      for (const choice of [energy.default, ...energy.overrides.map(o => o.choice)]) {
        if (choice.mode === 'grid' && !(choice.gridCapacityMw > 0)) return '请填写已有电网可用余量。'
        if (choice.mode === 'fixed' && choice.facilityId === 2209 && !choice.chargePlanetId) return '请为能量枢纽选择充电星球。'
        if (choice.mode === 'fixed' && choice.facilityId === 2208 && dyson.mode !== 'sphere') return '射线接收站需要在临界光子设置中声明戴森球。'
      }
    }
    if (form.processByproducts && (!byproductPreview.value || !form.byproductProductIds.length)) {
      return byproductProductOptions.value.length ? '请选择副产物加工成品，或关闭加工。' : byproductHint.value
    }
    return ''
  })
  const ready = computed(() => !startHint.value)

  async function poll(token: number, id: number) {
    if (!active.value || token !== version) return
    const serial = ++pollSerial
    try {
      const delta = await api.trace(id, traceSequence)
      if (token !== version || serial !== pollSerial || !active.value) return
      const update = delta.task
      if (delta.events.length) {
        const events = delta.truncated ? delta.events : [...traceEvents.value, ...delta.events]
        traceTruncated.value ||= delta.truncated || events.length > 160
        traceEvents.value = events.slice(-160)
      }
      developmentProgress.value = delta.developmentProgress ?? null
      traceSequence = delta.lastSequence
      if (delta.graph) traceGraph.value = delta.graph
      task.value = update
      if (update.state === 'ready') {
        const result = await api.report(id)
        if (token === version && serial === pollSerial) report.value = result
      } else if (update.state === 'failed') error.value = update.error || '规划失败'
      else if (running.value && active.value) timer = setTimeout(() => { void poll(token, id) }, 450)
    } catch (e) { if (token === version && serial === pollSerial && active.value) error.value = issue(e) }
  }
  async function start() {
    if (!ready.value || busy.value || running.value || paused.value || exporting.value) return
    discard(); error.value = ''
    const token = version
    busy.value = true
    try {
      const next = await api.start(request())
      if (token !== version) { await api.cancel(next.id); return }
      task.value = next
      await poll(token, next.id)
    } catch (e) { if (token === version) error.value = issue(e) }
    finally { busy.value = false }
  }
  async function cancel() {
    const previous = task.value, token = version
    if (!previous || !running.value && !paused.value) return
    stopTimer()
    ++pollSerial
    task.value = new industryworkspace.Task({...previous, state: 'cancelling'})
    try { await api.cancel(previous.id) } catch (e) { if (token === version) error.value = issue(e) }
    if (token === version) await poll(token, previous.id)
  }
  async function resume() {
    const previous = task.value, token = version
    if (!previous || !paused.value || busy.value) return
    busy.value = true; error.value = ''; stopTimer()
    ++pollSerial
    try {
      const next = await api.resume(previous.id)
      if (token !== version) { await api.cancel(next.id); return }
      task.value = next
      await poll(token, next.id)
    } catch (e) { if (token === version) error.value = issue(e) }
    finally { busy.value = false }
  }
  async function showPreview(id: number) {
    if (!task.value) return
    closePreview(); const controller = new AbortController(); preview = controller; previewId.value = id
    try {
      const code = await readIndustryBlueprint(task.value.id, id, controller.signal)
      if (!controller.signal.aborted) previewCode.value = code
    } catch (e) { if (!controller.signal.aborted) previewError.value = issue(e) }
  }
  const previewName = computed(() => report.value?.planets?.flatMap(site => site.sheets ?? []).find(sheet => sheet.id === previewId.value)?.name ?? '')
  async function exportPack(destination: 'file' | 'library' = 'file') {
    if (task.value?.state !== 'ready' || !report.value?.exportable) return
    const token = version
    exporting.value = true
    try { const path = await (destination === 'library' ? api.library : api.export)(task.value.id); if (token === version && path) exported.value = path }
    catch (e) { if (token === version) error.value = issue(e) }
    finally { exporting.value = false }
  }
  const viewer = shallowRef<symbol>()
  let views = 0
  let started = false
  async function enter() {
    if (++views !== 1) return
    active.value = true
    if (!started) {
      started = true
      return initialize()
    }
    if (initialized) await refreshDefaultDirectory()
    if (active.value && task.value && (running.value || task.value.state === 'ready' && !report.value)) void poll(version, task.value.id)
  }
  function leave() {
    if (--views !== 0) return
    active.value = false
    ++pollSerial
    stopTimer()
  }
  onScopeDispose(() => {
    active.value = false
    ++directorySerial
    ++pageSerial
    discard()
    if (started) void api.revoke().catch(() => {})
  })
  return {enter, leave, viewer, form, energy, dyson, overrideEnergy, detail, root, suggested, rootExists, temporaryRoot, saves, saveId, selection, task, report, developmentProgress, traceEvents, traceGraph, traceTruncated, targets, addTarget, recipeItems, externalItems, externalItemOptions, itemName, siteName, sites, deliverySites, inspectSites, resourceSite, currentResources,
    rules, ruleItem, recipeChoices, buildings, addRule, directResourceError, byproductPreview, byproductProductOptions, byproductPreviewLoading, byproductHint, ready, running, paused, error, exported, busy, exporting, previewId, previewCode, previewError,
    placementId, placementPage, placementError, showPlacement, closePlacement, deliveryItems, startHint, centerSite,
    inspecting, inspectResources, openDirectory, restoreDirectory, chooseSave, setTechnology, revoke, start, resume, cancel, showPreview, previewName, closePreview, exportPack}
}
