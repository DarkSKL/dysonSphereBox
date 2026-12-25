import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch} from 'vue'
import {useRouter} from 'vue-router'
import {EventsOn} from '../../../wailsjs/runtime/runtime'
import {candidateDefaultTitle} from '../../components/dysonSphere/market/market-helpers'
import {accountSessionKey} from '../../pages/services/account'
import {serverEffectiveAddress} from '../../pages/services/server'
import {
  buildMarketMediaUrl, copyMarketShare, createMarketDraft, existingMarketImage, isBlueprintPack,
  localMarketImage, marketActions, marketAttachmentLimit, marketContentLimit, marketError, marketImageSlot, marketPreviewKey, marketRepository as repo, marketScope,
  pendingMarketTarget, releaseMarketImages,
  requireMarketLogin, saveMarketShareCard, selectMarketImages,
} from '../../services/market'
import {releaseForumLocalPreviews} from '../../services/forum'
import {forumRepository} from '../../services/forum-repository'
import {checkModDependencies, inspectModPackage} from '../../pages/services/dysonSphere/environment'
import type {ForumSelectedLocalFile} from '../../types/forum'
import type {
  AllResourceFilter, DeleteResourceResult, LibraryCandidate, MarketDraft, MarketDraftImage, MarketLocalImage, MarketReviewImageDraft,
  MarketImportRecord, MarketImportStatus, MarketLocalImportRecord, MarketModerationReviewTarget,
  MarketShare, PublishResult, ResourceDetail, ResourceMarketMode, ResourceQuery, ResourceSort,
  ResourceState, ResourceSummary, ResourceType, ReviewSort,
} from '../../types/market'
import {extractReferencedResourceSlots, parseForumMarkdown} from '../../utils/forum-markdown'
import {
  MAX_CREATOR_STUDIO_TABS,
  closeStudioTabByTarget,
  openStudioEditResource,
  openStudioNewResource,
} from '../community/useCreatorStudio'
import {requestMarketShare} from '../forum/useForumDeepLink'
import {useAppEvent} from '../useAppEvent'
import {refreshModResources} from '../../services/installed-mod-repository'
import {isModSourceSwitchCancelled} from './useModSourceSwitch'
import {useMarketLocalDraft} from './useMarketLocalDraft'

// =============== 本机导入状态 ===============
// 说明：市场与社区模组共享同一份本机索引，按服务器隔离。晚到的扫描不能覆盖切服或后续导入结果。
const importRecords = shallowRef<Readonly<Record<number, MarketLocalImportRecord>>>({})
const importSyncError = ref('')
let importScan = 0
async function syncImportRecords(): Promise<void> {
  const scan = ++importScan
  const server = serverEffectiveAddress.value.trim().toLowerCase().replace(/\/+$/, '')
  // 合并同一轮挂载、激活及深链打开产生的重复扫描。
  await Promise.resolve()
  if (scan !== importScan) return
  try {
    const rows = await marketActions.listImportRecords()
    if (scan !== importScan) return
    const next: Record<number, MarketLocalImportRecord> = {}
    for (const row of rows) {
      if (row.serverUrl === server && row.targetPaths.length) next[row.resourceId] = row
    }
    importRecords.value = next
    importSyncError.value = ''
  } catch (error) {
    if (scan === importScan) importSyncError.value = marketError(error).message
  }
}
watch(serverEffectiveAddress, () => {
  importRecords.value = {}
  importSyncError.value = ''
  void syncImportRecords()
}, {flush: 'sync'})

function getImportRecord(item?: ResourceSummary | null): MarketImportRecord | null {
  if (!item) return null
  const record = importRecords.value[item.id]
  if (!record || record.resourceType !== item.resourceType) return null
  const same = record.versionNumber === item.versionNumber &&
    (!record.sha256 || !item.sha256 || record.sha256.toLowerCase() === item.sha256.toLowerCase())
  return {
    status: same ? 'imported' : 'updatable', versionNumber: record.versionNumber,
    versionLabel: record.versionLabel, importedAt: record.importedAt, targetPath: record.targetPaths[0],
  }
}

function getImportStatus(item: ResourceSummary): MarketImportStatus {
  return getImportRecord(item)?.status ?? 'none'
}

// =============== 资源市场页面状态 ===============
// 说明：社区市场、资源页、社区模组和创作中心复用交互流程，查询按服务器、账号和筛选键隔离。
// 边界：调用方可以传入标签页是否激活及深链打开回调，游戏目录只在导入前检查。
export function useResourceMarket(options: {
  mode?: ResourceMarketMode
  enabled?: () => boolean
  onOpen?: () => void
} = {}) {
  const message = useMessage()
  const router = useRouter()
  const mode: ResourceMarketMode = options.mode ?? 'resource'
  const allMode = mode === 'all'
  const community = mode === 'community'
  const creator = mode === 'creator'
  const publishTypes: readonly ResourceType[] = allMode || creator ? ['mod', 'blueprint', 'save', 'mecha', 'shell']
    : community ? ['mod'] : ['blueprint', 'save', 'mecha', 'shell']
  const active = ref(true)
  const enabled = computed(() => active.value && (options.enabled?.() ?? true))
  const loggedIn = computed(() => Boolean(accountSessionKey.value))
  const resourceType = ref<AllResourceFilter>(community ? 'mod' : '')
  const categoryId = ref(0)
  const modCategoryId = ref(0)
  const authorId = ref(0)
  const keyword = ref('')
  const search = ref('')
  const sortBy = ref<ResourceSort>('latest')
  const page = ref(1)
  const pageSize = ref(20)
  const selectedResourceId = ref(0)
  const detailVisible = computed({get: () => selectedResourceId.value > 0, set: show => { if (!show) closeDetail() }})
  const previewVisible = ref(false)
  const reviewsVisible = ref(false)
  const reviewPage = ref(1)
  const reviewPageSize = ref(20)
  const reviewSort = ref<ReviewSort>('latest')
  const mineVisible = ref(false)
  const myPage = ref(1)
  const myPageSize = ref(20)
  const myState = ref<ResourceState | ''>('')
  const mySearch = ref('')
  const normalizedMySearch = computed(() => [...mySearch.value.trim()].slice(0, 80).join(''))
  watch([myState, myPageSize, normalizedMySearch], () => { myPage.value = 1 })
  const draft = ref<MarketDraft>(createMarketDraft(community ? 'mod' : 'blueprint'))
  const studioVisible = ref(false)
  const studioReturnTo = ref('')
  const localDraft = useMarketLocalDraft(draft, studioVisible)
  const reviewImages = ref<MarketReviewImageDraft[]>([])
  const reviewImagesChanged = ref(false)
  const libraryVisible = ref(false)
  const share = shallowRef<MarketShare>()
  const busy = ref(new Set<string>())
  const actionError = ref('')
  let searchTimer: number | undefined

  // =============== 查询订阅与激活 ===============
  const dictionary = repo.dictionary.use(() => true, () => active.value && (creator || studioVisible.value))
  const rules = repo.limits.use(() => true, () => active.value && (creator || studioVisible.value))
  // 社区市场的空筛选返回全部五类，资源模式仅查询非模组资源。
  const queryType = computed(() => {
    if (community) return 'mod'
    if (allMode) return resourceType.value
    return resourceType.value && resourceType.value !== 'mod' ? resourceType.value : 'blueprint,save,mecha,shell'
  })
  const query = computed<ResourceQuery>(() => ({
    resourceType: queryType.value,
    categoryId: categoryId.value, modCategoryId: modCategoryId.value, keyword: search.value,
    authorId: authorId.value, sort: sortBy.value, page: page.value, pageSize: pageSize.value,
  }))
  const list = repo.home.use(() => query.value, () => enabled.value && !creator)
  const selected = repo.detail.use(() => selectedResourceId.value || undefined, () => active.value)
  const detail = computed(() => selected.data.value ?? null)
  // 沿用论坛的当前账号权限投影，旧服务器没有市场字段时不开放治理入口。
  const forumLimits = forumRepository.limits.use(() => true, () => active.value && loggedIn.value && detailVisible.value)
  const capabilities = computed(() => loggedIn.value ? forumLimits.data.value?.governanceCapabilities : undefined)
  const canTakeDownMarketResource = computed(() => capabilities.value?.canTakeDownMarketResource === true)
  const canHideMarketReview = computed(() => capabilities.value?.canHideMarketReview === true)
  const preview = repo.preview.use(() => previewVisible.value && detail.value?.blueprintPreviewAvailable && !isBlueprintPack(detail.value)
    ? marketPreviewKey(detail.value) : undefined, () => active.value)
  const reviewsQuery = repo.reviews.use(() => reviewsVisible.value && selectedResourceId.value && detail.value?.state === 'visible'
    ? {id: selectedResourceId.value, page: reviewPage.value, pageSize: reviewPageSize.value, sort: reviewSort.value}
    : undefined, () => active.value)
  // 创作中心直接订阅本人发布列表，不弹出市场的“我的发布”窗口，也不消费公共市场深链。
  const showMine = computed(() => loggedIn.value && (mineVisible.value || (creator && enabled.value)))
  const myList = repo.mine.use(() => showMine.value
    ? {state: myState.value, keyword: normalizedMySearch.value, page: myPage.value, pageSize: myPageSize.value}
    : undefined, () => active.value)
  const myResources = computed(() => myList.data.value?.list ?? [])
  const myTotal = computed(() => myList.data.value?.total ?? 0)
  const myLoading = myList.isFetching
  const myError = myList.error
  const overviewQuery = repo.overview.use(() => loggedIn.value && (showMine.value || studioVisible.value)
    ? true : undefined, () => active.value)
  const candidates = repo.candidates.use(() => loggedIn.value && libraryVisible.value
    ? draft.value.meta.resourceType : undefined, () => active.value)
  const resourceCategories = computed(() => (dictionary.data.value?.resourceCategories ?? []).filter(c => c.enabled))
  const modCategories = computed(() => (dictionary.data.value?.modCategories ?? []).filter(c => c.enabled)
    .sort((a, b) => a.sort - b.sort || a.id - b.id))
  const resources = computed(() => list.data.value?.list ?? [])
  // 列表已看到更高版本时，让详情绕过旧快照。只监听版本和当前选中项，普通浏览沿用 Go 缓存。
  const listedVersion = computed(() => {
    const id = selectedResourceId.value
    return Math.max(resources.value.find(item => item.id === id)?.versionNumber ?? 0,
      myResources.value.find(item => item.id === id)?.versionNumber ?? 0)
  })
  watch([active, marketScope, selectedResourceId, listedVersion, () => detail.value?.versionNumber],
    ([isActive, scope, id, version, shown]) => {
      if (isActive && scope && id && shown !== undefined && version > shown) void repo.detail.load(id, true).catch(() => undefined)
    })
  const total = computed(() => list.data.value?.total ?? 0)
  const reviews = computed(() => reviewsQuery.data.value?.list ?? [])
  const myReview = computed(() => detail.value?.myReview ?? null)
  const marketUnsupported = computed(() => [dictionary, list, rules, selected, myList, overviewQuery]
    .some(q => q.error.value && marketError(q.error.value).reason === 'marketUnsupported'))
  const errorMessage = computed(() => {
    if (marketUnsupported.value) return '当前服务器暂未开启资源市场服务'
    const error = (creator ? myError.value || overviewQuery.error.value : list.error.value) || dictionary.error.value || rules.error.value
    return error ? marketError(error).message : ''
  })

  function submitSearch(): void {
    window.clearTimeout(searchTimer)
    search.value = keyword.value.trim()
    page.value = 1
  }
  watch(keyword, () => {
    window.clearTimeout(searchTimer)
    searchTimer = window.setTimeout(submitSearch, 300)
  })
  watch(resourceType, () => {
    categoryId.value = 0
    modCategoryId.value = 0
  }, {flush: 'sync'})
  // 工作台关闭时清理本机附件并回到发起页面。
  watch(studioVisible, open => {
    if (open) return
    libraryVisible.value = false
    const returnTo = studioReturnTo.value
    studioReturnTo.value = ''
    draft.value = createMarketDraft(community ? 'mod' : 'blueprint')
    if (active.value && returnTo && /^\/(?!\/)/.test(returnTo) && !returnTo.includes('\\') &&
      router.currentRoute.value.path === '/community/market' && router.currentRoute.value.fullPath !== returnTo) {
      void router.replace(returnTo).catch(() => message.warning('无法返回来源页面，请从导航重新进入'))
    }
  }, {flush: 'sync'})
  watch(() => draft.value.meta.source, source => {
    if (source === 'inline') draft.value.file = null
    else draft.value.meta.blueprintCode = ''
  })
  watch([resourceType, categoryId, modCategoryId, authorId, sortBy, pageSize], () => { page.value = 1 }, {flush: 'sync'})
  watch([reviewSort, reviewPageSize], () => { reviewPage.value = 1 })
  // 等当前页查询结束后再按总数回退，避免未加载或过时的缓存页触发回退。
  watch([myList.data, myList.isFetching], ([data, fetching]) => {
    if (fetching || !myList.isSuccess.value || !data || data.page !== myPage.value) return
    const lastPage = Math.max(1, Math.ceil(data.total / Math.max(1, myPageSize.value)))
    if (myPage.value > lastPage) myPage.value = lastPage
  })
  watch([draft, () => draft.value.meta.resourceType], ([form], [previous]) => {
    if (form !== previous) return
    draft.value.file = null
    draft.value.meta.source = 'upload'
    draft.value.meta.blueprintCode = ''
    draft.value.meta.categoryId = 0
    draft.value.meta.modCategoryIds = []
  }, {flush: 'sync'})

  async function refresh(): Promise<void> {
    await Promise.all([syncImportRecords(), creator ? undefined : repo.home.refresh(query.value), creator ? repo.dictionary.refresh(true) : undefined, creator ? repo.limits.refresh(true) : undefined,
      selectedResourceId.value ? repo.detail.refresh(selectedResourceId.value) : undefined,
      reviewsVisible.value ? repo.reviews.refresh() : undefined,
      showMine.value ? repo.mine.refresh() : undefined,
      showMine.value ? repo.overview.refresh() : undefined])
  }

  function openDetail(item: ResourceSummary | number): void {
    const id = typeof item === 'number' ? item : item.id
    if (!Number.isSafeInteger(id) || id < 1) return
    void syncImportRecords()
    options.onOpen?.()
    previewVisible.value = false
    share.value = undefined
    if (selectedResourceId.value !== id) reviewsVisible.value = false
    reviewPage.value = 1
    if (selectedResourceId.value === id) void repo.detail.refresh(id)
    selectedResourceId.value = id
  }

  function closeDetail(): void {
    reviewsVisible.value = false
    selectedResourceId.value = 0
    previewVisible.value = false
    share.value = undefined
  }

  function consumePendingMarketTarget(): void {
    const target = pendingMarketTarget.value
    if (creator || !target || !active.value) return
    if (!allMode && (target.resourceType === 'mod') !== community) return
    pendingMarketTarget.value = undefined
    mineVisible.value = false
    openDetail(target.resourceId)
  }
  watch(pendingMarketTarget, consumePendingMarketTarget, {immediate: true})
  useAppEvent('mod:resources:after', source => {
    if (source !== 'market') void syncImportRecords()
  })
  const syncOnFocus = () => { if (active.value) void syncImportRecords() }
  let stopSilentSync: (() => void) | undefined
  void syncImportRecords()
  onMounted(() => {
    window.addEventListener('focus', syncOnFocus)
    stopSilentSync = EventsOn('resource:silentSynced', () => { void syncImportRecords() })
  })
  onActivated(() => { active.value = true; void syncImportRecords(); consumePendingMarketTarget() })
  onDeactivated(() => { active.value = false })
  onBeforeUnmount(() => {
    active.value = false
    window.removeEventListener('focus', syncOnFocus)
    stopSilentSync?.()
    window.clearTimeout(searchTimer)
    void releaseMarketImages([...draft.value.descriptionImages, ...reviewImages.value])
  })
  watch(serverEffectiveAddress, closeDetail, {flush: 'sync'})
  watch(marketScope, () => {
    // 登录后保留当前公开详情，重新读取本人状态。切服时旧资源编号没有意义。
    busy.value = new Set()
    actionError.value = ''
    share.value = undefined
    mineVisible.value = false
    mySearch.value = ''
    myPage.value = 1
    studioReturnTo.value = ''
    resetReviewImages(false)
    studioVisible.value = false
    libraryVisible.value = false
    draft.value = createMarketDraft(community ? 'mod' : 'blueprint')
  }, {flush: 'sync'})

  // =============== 用户操作与身份校验 ===============
  function requireLogin(): boolean {
    try { requireMarketLogin(); return true }
    catch (error) { message.info(marketError(error).message); return false }
  }
  async function run<T>(name: string, action: () => Promise<T>, login = true): Promise<T | undefined> {
    if (busy.value.has(name) || (login && !requireLogin())) return
    const scope = marketScope.value
    const pending = busy.value
    pending.add(name)
    actionError.value = ''
    try {
      const value = await action()
      if (scope === marketScope.value) return value
    } catch (error) {
      if (scope === marketScope.value) {
        if (name.startsWith('import:') && isModSourceSwitchCancelled(error)) {
          message.info('已保留原来的模组来源')
          return
        }
        actionError.value = marketError(error).message
        message.error(actionError.value)
      }
    } finally { pending.delete(name) }
  }

  function openPreview(): void {
    const item = detail.value
    if (!item?.blueprintPreviewAvailable || isBlueprintPack(item)) return
    if (previewVisible.value && preview.error.value) void repo.preview.load(marketPreviewKey(item), true).catch(() => undefined)
    previewVisible.value = true
  }
  function openMine(): void {
    if (requireLogin()) mineVisible.value = true
  }
  // =============== 创作工作台入口 ===============
  function notifyStudioLimitReached(result: {opened: boolean; limitReached?: boolean}): void {
    if (result.limitReached) {
      message.warning(`工作台最多同时打开 ${MAX_CREATOR_STUDIO_TABS} 个临时编辑标签，请先关闭不需要的标签。`)
    }
  }
  function openStudioCreate(kind?: ResourceType, returnTo = ''): void {
    if (!requireLogin()) return
    const defaultType = community ? 'mod' : allMode && resourceType.value ? resourceType.value : 'blueprint'
    const fallbackReturnTo = creator ? '/community/profile?tab=resources' : router.currentRoute.value.fullPath
    notifyStudioLimitReached(openStudioNewResource(kind ?? defaultType, {
      returnTo: returnTo || fallbackReturnTo,
    }))
  }
  function openStudioEdit(current: ResourceDetail, returnTo = ''): void {
    if (!requireLogin()) return
    if (!current.isOwner) { message.warning('仅作者可编辑资源'); return }
    if (current.state === 'takenDown') { message.warning('版务下架的资源无法编辑'); return }
    const fallbackReturnTo = creator ? '/community/profile?tab=resources' : router.currentRoute.value.fullPath
    notifyStudioLimitReached(openStudioEditResource(current.id, returnTo || fallbackReturnTo))
  }
  function closeStudio(): void { studioVisible.value = false }
  function beginPublish(kind?: ResourceType): void { openStudioCreate(kind) }
  async function beginEdit(item: Pick<ResourceSummary, 'id'> & {state?: ResourceState}, returnTo = ''): Promise<void> {
    if (!requireLogin()) return
    if (item.state === 'takenDown') { message.warning('版务下架的资源无法编辑'); return }
    const fallbackReturnTo = creator ? '/community/profile?tab=resources' : router.currentRoute.value.fullPath
    notifyStudioLimitReached(openStudioEditResource(item.id, returnTo || fallbackReturnTo))
  }

  // =============== 论坛图片预览与正文槽位 ===============
  // 说明：预览令牌由论坛服务登记。删除、切换草稿或评价时，只释放不再被引用的本机令牌。
  watch(() => [...draft.value.descriptionImages, ...reviewImages.value]
    .flatMap(image => image.kind === 'local' ? [image.previewToken] : []), (tokens, previous) => {
    void releaseForumLocalPreviews(previous.filter(token => !tokens.includes(token)))
  }, {flush: 'sync'})
  function releaseSelected(files: ForumSelectedLocalFile[]): void {
    void releaseForumLocalPreviews(files.map(file => file.previewToken || '').filter(Boolean))
  }
  function addDescriptionImages(files: ForumSelectedLocalFile[], appendMarkers = true): MarketLocalImage[] {
    const form = draft.value
    try {
      if (!studioVisible.value || !loggedIn.value) throw new Error('请先打开发布工作台')
      const maxCount = marketContentLimit(rules.data.value, 'maxDescriptionImages')
      if (form.descriptionImages.length + files.length > maxCount) {
        throw new Error('正文插图数量超过上限')
      }
      const used = new Set(form.descriptionImages.map(marketImageSlot))
      // 优先补齐恢复草稿中缺少本地附件的槽位，不改变原文的位置或顺序。
      const referenced = new Set(extractReferencedResourceSlots(form.meta.description))
      const available = Array.from({length: maxCount}, (_, i) => `image${i + 1}`).filter(slot => !used.has(slot))
      available.sort((a, b) => Number(referenced.has(b)) - Number(referenced.has(a)))
      const limit = marketAttachmentLimit(rules.data.value, 'image')
      const images = files.map((file, i) => localMarketImage(file, available[i], limit))
      if (!images.length) return []
      form.descriptionImages.push(...images)
      if (form.missingAttachments) {
        form.missingAttachments.images = form.missingAttachments.images.filter(hint => !images.some(image => image.slot === hint.slot))
      }
      if (appendMarkers) {
        const markers = images.filter(img => !referenced.has(img.slot)).map(img => `[[resource:${img.slot}]]`)
        if (markers.length) form.meta.description = [form.meta.description, ...markers].filter(Boolean).join('\n\n')
      }
      return images
    } catch (error) {
      releaseSelected(files)
      throw error
    }
  }
  function selectDescriptionImages(source?: Parameters<typeof selectMarketImages>[1], appendMarkers = true) {
    const form = draft.value
    return run('descriptionImages', async () => {
      const limit = marketContentLimit(rules.data.value, 'maxDescriptionImages')
      const files = await selectMarketImages(limit - form.descriptionImages.length, source)
      if (!active.value || form !== draft.value) { releaseSelected(files); return [] }
      return addDescriptionImages(files, appendMarkers)
    })
  }
  function removeDescriptionImage(image: MarketDraftImage | string | number): void {
    const slot = typeof image === 'object' ? marketImageSlot(image) : String(image)
    const form = draft.value
    form.descriptionImages = form.descriptionImages.filter(entry => marketImageSlot(entry) !== slot)
    if (form.missingAttachments) form.missingAttachments.images = form.missingAttachments.images.filter(hint => hint.slot !== slot)
    // 按论坛解析器的有效块行号删除，代码示例中的同名标记保持原样。
    const tokens = parseForumMarkdown(form.meta.description, {allowTextStyle: true})
    const removed = new Set<number>()
    const collect = (items: typeof tokens): void => {
      for (const token of items) {
        if (token.type === 'forum_resource_slot' && token.meta?.key === slot && token.map) removed.add(token.map[0])
        if (token.children?.length) collect(token.children)
      }
    }
    collect(tokens)
    if (removed.size) form.meta.description = form.meta.description.split('\n').filter((_, i) => !removed.has(i)).join('\n')
  }

  // 评价配图独立于正文槽位。编辑过程中不要用后台刷新结果覆盖用户的选择。
  function resetReviewImages(restore = true): void {
    reviewImages.value = restore ? (myReview.value?.images ?? []).map(existingMarketImage) : []
    reviewImagesChanged.value = false
  }
  watch(selectedResourceId, () => resetReviewImages(false), {flush: 'sync'})
  watch(myReview, () => { if (!reviewImagesChanged.value) resetReviewImages() }, {immediate: true})
  function addReviewImages(files: ForumSelectedLocalFile[]): MarketLocalImage[] {
    try {
      if (!loggedIn.value || !selectedResourceId.value) throw new Error('请先打开资源详情')
      if (reviewImages.value.length + files.length > marketContentLimit(rules.data.value, 'maxReviewImages')) {
        throw new Error('评价配图数量超过上限')
      }
      const limit = marketAttachmentLimit(rules.data.value, 'reviewImage')
      const images = files.map((file, i) => localMarketImage(file, `image${i + 1}`, limit))
      if (images.length) {
        reviewImagesChanged.value = true
        reviewImages.value.push(...images)
      }
      return images
    } catch (error) {
      releaseSelected(files)
      throw error
    }
  }
  function selectReviewImages(source?: Parameters<typeof selectMarketImages>[1]) {
    const id = selectedResourceId.value
    return run('reviewImages', async () => {
      const limit = marketContentLimit(rules.data.value, 'maxReviewImages')
      const files = await selectMarketImages(limit - reviewImages.value.length, source, 'reviewImage')
      if (!active.value || id !== selectedResourceId.value) { releaseSelected(files); return [] }
      return addReviewImages(files)
    })
  }
  function removeReviewImage(index: number): void {
    if (!Number.isInteger(index) || index < 0 || index >= reviewImages.value.length) return
    reviewImagesChanged.value = true
    reviewImages.value.splice(index, 1)
  }
  async function selectUploadFile(): Promise<void> {
    const form = draft.value
    const kind = form.meta.resourceType
    const file = await run('file', () => marketActions.selectUploadFile(kind))
    if (file && form === draft.value && form.meta.resourceType === kind) selectCandidate(file)
  }
  async function selectCoverImage(): Promise<void> {
    const form = draft.value
    const cover = await run('cover', marketActions.selectCoverImage)
    if (cover && form === draft.value) {
      form.cover = cover
      form.coverPreset = ''
      form.meta.removeCover = false
      if (form.missingAttachments) form.missingAttachments.coverName = ''
    }
  }
  function openLibrary(): void {
    if (requireLogin()) libraryVisible.value = true
  }
  function selectCandidate(file: LibraryCandidate): void {
    if (!requireLogin()) return
    const form = draft.value
    form.file = file
    if (form.missingAttachments) form.missingAttachments.fileName = ''
    form.meta.source = 'upload'
    form.meta.blueprintCode = ''
    if (!form.meta.title) form.meta.title = candidateDefaultTitle(file)
    libraryVisible.value = false
  }
  async function submitPublish() {
    const form = draft.value
    const result = await run('publish', () => {
      const slots = new Set(extractReferencedResourceSlots(form.meta.description))
      const bound = new Set(form.descriptionImages.map(marketImageSlot))
      if ([...slots].some(slot => !bound.has(slot))) throw new Error('请重新附加或移除正文中缺少的图片')
      if (form.descriptionImages.some(img => img.kind === 'local' && !slots.has(img.slot))) {
        throw new Error('请将待传图片插入正文或移除未使用的图片')
      }
      return marketActions.publish(form)
    })
    if (!result || form !== draft.value) return result
    if (form.id === 0) localDraft.markSubmitted()
    closeStudio()
    const state = result.pendingRevisionState || result.state
    if (state === 'pending' || state === 'manual') message.info('资源已提交，正在审核中')
    else if (state === 'rejected') message.warning('资源未通过审核，请在我的发布查看原因')
    else message.success('资源已提交')
    return result
  }

  // =============== 作者资源管理 ===============
  // 说明：同一资源的三种状态变更互斥。旧详情弹窗仍消费 takeDown 键，写后回读统一由市场仓库执行。
  async function runResourceAction<T>(
    id: number, action: 'withdraw' | 'restore' | 'delete', submit: (id: number) => Promise<T>,
  ): Promise<T | undefined> {
    const pending = busy.value
    if (!Number.isSafeInteger(id) || id <= 0 || ['withdraw', 'restore', 'delete'].some(name => pending.has(name + ':' + id))) return
    const legacyKey = 'takeDown:' + id
    if (action === 'withdraw') pending.add(legacyKey)
    try {
      return await run(action + ':' + id, () => submit(id))
    } finally {
      if (action === 'withdraw') pending.delete(legacyKey)
    }
  }

  /** 下架后关闭正在展示该资源的详情，避免继续使用失效的分享短链。 */
  async function withdrawResource(id: number): Promise<PublishResult | undefined> {
    const result = await runResourceAction(id, 'withdraw', marketActions.withdrawResource)
    if (!result) return
    if (selectedResourceId.value === id) closeDetail()
    message.success('资源已下架')
    return result
  }

  /** 重新上架只更新状态，不复用下架前的分享信息。 */
  async function restoreResource(id: number): Promise<PublishResult | undefined> {
    const result = await runResourceAction(id, 'restore', marketActions.restoreResource)
    if (!result) return
    if (selectedResourceId.value === id) share.value = undefined
    message.success('资源已重新上架')
    return result
  }

  /** 删除回执只清理同一目标的详情和编辑标签，不关闭请求期间新打开的其他资源。 */
  async function deleteResource(id: number): Promise<DeleteResourceResult | undefined> {
    const result = await runResourceAction(id, 'delete', marketActions.deleteResource)
    if (!result) return
    if (selectedResourceId.value === id) closeDetail()
    closeStudioTabByTarget('resource', id)
    message.success('资源已彻底删除')
    return result
  }
  /** 版务下架只关闭本次处置的详情，避免请求期间新打开的资源被关闭。 */
  async function moderateTakeDownResource(id: number, reason: string): Promise<boolean> {
    const result = await run('moderateTakeDownResource:' + id, () => marketActions.moderateTakeDownResource(id, reason))
    if (!result) return false
    if (selectedResourceId.value === id) closeDetail()
    message.success('已下架该资源')
    return true
  }
  /** 以目标和评价编号防止重复提交，评分和分页由市场仓库按回执同步。 */
  async function moderateHideReview(payload: {
    reviewId: number
    target: MarketModerationReviewTarget
    reason: string
  }): Promise<boolean> {
    const {reviewId, target, reason} = payload
    const result = await run(`moderateHideReview:${target}:${reviewId}`, () => marketActions.moderateHideReview(reviewId, target, reason))
    if (!result) return false
    message.success(result.target === 'reply' ? '已隐藏该作者回复' : '已隐藏该评价')
    return true
  }
  function toggleLike(item: ResourceSummary) {
    return run('like:' + item.id, () => marketActions.setResourceLike(item.id, !item.likedByMe))
  }
  function submitReview(rating: number, body: string, keepImageIds?: number[], imagePaths?: string[]) {
    const id = selectedResourceId.value
    return run('review', async () => {
      if (detail.value?.isOwner) throw new Error('不能评价自己的资源')
      if (!Number.isInteger(rating) || rating < 1 || rating > 5 || !body.trim()) throw new Error('请选择 1 至 5 星并填写评价')
      const result = await marketActions.saveReview(id, {
        rating, body,
        keepImageIds: keepImageIds ?? reviewImages.value.flatMap(image => image.kind === 'existing' ? [image.mediaId] : []),
        imagePaths: imagePaths ?? reviewImages.value.flatMap(image => image.kind === 'local' ? [image.filePath] : []),
      })
      if (selectedResourceId.value === id) resetReviewImages()
      if (result.review?.state === 'pending' || result.review?.state === 'manual') message.info('评价已提交，正在审核中')
      else if (result.review?.state === 'rejected') message.warning(result.review.reviewReason || '评价未通过审核')
      else message.success('评价已提交')
      return result
    })
  }
  function deleteMyReview() {
    const id = selectedResourceId.value
    return run('review', async () => {
      const result = await marketActions.saveReview(id)
      if (selectedResourceId.value === id) resetReviewImages(false)
      return result
    })
  }
  function replyReview(reviewId: number, reply: string) {
    const id = selectedResourceId.value
    return run('reply:' + reviewId, async () => {
      const result = await marketActions.saveReply(id, reviewId, reply)
      if (result.authorReplyState === 'pending' || result.authorReplyState === 'manual') message.info('回复已提交，正在审核中')
      else if (result.authorReplyState === 'rejected') message.warning(result.authorReplyReviewReason || '回复未通过审核')
      else message.success('回复已提交')
      return result
    })
  }
  function deleteReviewReply(reviewId: number) {
    return run('reply:' + reviewId, () => marketActions.saveReply(selectedResourceId.value, reviewId))
  }
  async function importResource(item: ResourceSummary) {
    const session = accountSessionKey.value
    const result = await run('import:' + item.id, async () => {
      // 模组、蓝图与球壳只入本机库，存档与机甲由各自的导入服务检查实际目标目录。
      if (session !== accountSessionKey.value) throw new Error('账号已切换，请重新选择资源')
      return marketActions.importResource(item)
    })
    if (result) {
      await Promise.all([syncImportRecords(), item.resourceType === 'mod' ? refreshModResources('market') : undefined])
      message.success(result.message)
    }
    return result
  }
  async function copyShellCode(item: ResourceSummary): Promise<void> {
    await run('copyCode:' + item.id, async () => {
      await marketActions.copyShellCode(item)
      message.success('球壳编码已复制')
    }, false)
  }
  async function copyBlueprintCode(item: ResourceSummary): Promise<void> {
    await run('copyCode:' + item.id, async () => {
      await marketActions.copyBlueprintCode(item)
      message.success('蓝图编码已复制')
    }, false)
  }
  async function saveResourceFile(id: number) {
    const target = await run('save:' + id, () => marketActions.saveResourceFile(id))
    if (target) message.success('文件已保存')
    return target
  }
  async function createShare(id = selectedResourceId.value) {
    const selectedId = selectedResourceId.value
    const result = await run('share', () => marketActions.createShare(id))
    if (result && selectedId === selectedResourceId.value) share.value = result
    return result
  }
  function copyShare() {
    const value = share.value
    if (value) return run('copy', () => copyMarketShare(value), false)
  }
  function saveShareCardImage(name: string, image: string | HTMLCanvasElement) {
    return run('card', () => saveMarketShareCard(name, image), false)
  }
  async function reportTarget(type: 'resource' | 'review', id: number, reason: string) {
    const result = await run('report', () => marketActions.reportTarget(type, id, reason))
    if (result) message.success('举报已受理')
    return result
  }

  return {
    mode, publishTypes, copyShellCode, copyBlueprintCode, isBlueprintPack,
    loggedIn, requireLogin, marketUnsupported, errorMessage, actionError, busy,
    busyKeys: busy, canTakeDownMarketResource, canHideMarketReview, moderateTakeDownResource, moderateHideReview,
    resourceType, resourceCategories, modCategories, categoryId, modCategoryId, authorId, keyword, sortBy, page, pageSize,
    modVoteThreshold: computed(() => dictionary.data.value?.modVoteThreshold ?? 3),
    resources, total, loading: list.isFetching, limits: rules.data, submitSearch, refresh,
    selectedResourceId, detailVisible, detail, detailLoading: selected.isFetching, detailError: selected.error,
    openDetail, closeDetail, previewVisible, preview: preview.data, previewLoading: preview.isFetching,
    previewError: preview.error, openPreview, getCoverURL: marketActions.getCoverURL,
    reviewsVisible, reviewSort, reviewPage, reviewPageSize, reviews, reviewTotal: computed(() => reviewsQuery.data.value?.total ?? 0),
    reviewsLoading: reviewsQuery.isFetching, reviewsError: reviewsQuery.error, myReview,
    toggleLike, upsertReview: submitReview, submitReview, deleteMyReview, replyReview, deleteReviewReply, reportTarget,
    studioVisible, studioReturnTo, openStudioCreate, openStudioEdit, closeStudio, localDraft,
    buildMarketMediaUrl, addDescriptionImages, selectDescriptionImages, removeDescriptionImage, descriptionImageSlot: marketImageSlot,
    reviewImages, addReviewImages, selectReviewImages, removeReviewImage, resetReviewImages,
    draft, beginPublish, beginEdit, selectUploadFile, selectCoverImage, submitPublish,
    withdrawResource, restoreResource, deleteResource, takeDownResource: withdrawResource,
    libraryVisible, openLibrary, libraryCandidates: computed(() => candidates.data.value ?? []),
    libraryLoading: candidates.isFetching, libraryError: candidates.error, selectCandidate,
    mineVisible, openMine, myPage, myPageSize, myState, mySearch, myResources,
    myTotal, myLoading, myError,
    overview: overviewQuery.data, overviewLoading: overviewQuery.isFetching, overviewError: overviewQuery.error,
    importRecords, importSyncError, syncImportRecords, getImportRecord, getImportStatus,
    importResource, saveResourceFile, share, createShare, copyShare, saveShareCardImage,
    openShare: requestMarketShare, consumePendingMarketTarget,
    inspectModPackage, checkModDependencies,
  }
}
