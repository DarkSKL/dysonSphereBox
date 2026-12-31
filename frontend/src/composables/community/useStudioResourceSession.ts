import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {candidateDefaultTitle, loadCachedCoverUrl} from '../../components/dysonSphere/market/market-helpers'
import {accountSessionKey} from '../../services/system/account'
import {releaseForumLocalPreviews} from '../../services/forum/forum'
import {coverJpegBytes} from '../../services/forum/forum-auto-cover'
import {useForumCoverPresets} from '../forum/useForumCoverPresets'
import {
  buildMarketMediaUrl,
  createMarketDraft,
  localMarketImage,
  marketActions,
  marketAttachmentLimit,
  marketContentLimit,
  marketPrecheckLimits,
  marketError,
  marketImageSlot,
  marketRepository as repo,
  marketScope,
  releaseMarketImages,
  requireMarketLogin,
} from '../../services/community/market'
import type {ForumSelectedLocalFile} from '../../types/forum'
import type {
  LibraryCandidate,
  MarketDraft,
  MarketDraftImage,
  MarketLocalImage,
  ResourceDetail,
  ResourceType,
} from '../../types/market'
import {extractReferencedResourceSlots, parseForumMarkdown} from '../../utils/forum/forum-markdown'
import {useMarketLocalDraft} from '../dysonSphere/useMarketLocalDraft'
import type {CreatorStudioReceipt, StudioRevisionFeedback} from './useCreatorStudio'
import {parseModerationFeedback, readAuthorReviewFeedback, type ModerationFeedback} from '../../utils/moderation-feedback'

// =============== 创作台单标签社区资源编辑会话 ===============
// 说明：为创作台内的单个「资源」临时标签提供独立隔离的 MarketDraft、远端原稿拉取、本机库候选、
//       正文插图槽位管理、本机草稿恢复与发布提交，卸载时自动回收本标签登记的本地预览令牌。
// 边界：不持有资源市场列表或详情弹窗状态；提交成功后返回 CreatorStudioReceipt 供标签页展示审核回执。

export function useStudioResourceSession(options: {
  readonly revisionFeedback?: () => StudioRevisionFeedback | undefined
  readonly resourceId?: number
  readonly resourceType?: ResourceType
  readonly restoreLocalDraft?: boolean
  readonly tourDemo?: boolean
}) {
  const message = useMessage()
  const loggedIn = computed(() => Boolean(accountSessionKey.value))
  const publishTypes: readonly ResourceType[] = ['mod', 'blueprint', 'save', 'mecha', 'shell']

  const draft = ref<MarketDraft>(createMarketDraft(options.resourceType ?? 'blueprint'))
  const editingDetail = ref<ResourceDetail | null>(null)
  const loadingDetail = ref(false)
  const loadDetailError = ref('')
  const libraryVisible = ref(false)
  const busy = ref(new Set<string>())
  const actionError = ref('')
  const moderationFeedback = ref<ModerationFeedback | null>(null)
  const editingReviewFeedback = computed<StudioRevisionFeedback | undefined>(() => {
    const carried = options.revisionFeedback?.()
    if (carried) return carried
    const detail = editingDetail.value
    if (detail?.pendingRevision?.state === 'rejected') {
      return {...readAuthorReviewFeedback(detail.pendingRevision), reviewReason: detail.pendingRevision.reason}
    }
    if (detail?.state === 'rejected') {
      return {...readAuthorReviewFeedback(detail), reviewReason: detail.reviewReason}
    }
  })
  const sessionOpen = ref(true)
  // =============== 封面选择与配额 ===============
  // 预设只保存标识，预览地址随主题和服务器变化。原独立封面由市场缓存提供原始文件的 Base64。
  const {coverPresets, presetUrl} = useForumCoverPresets()
  const customCoverUrl = ref('')
  const coverPreset = computed(() => draft.value.coverPreset)
  const coverPreviewUrl = computed(() => coverPreset.value ? presetUrl(coverPreset.value) : customCoverUrl.value)
  const recommendedCoverGroup = computed(() => {
    const kind = draft.value.meta.resourceType
    return kind === 'shell' ? 'blueprint' : kind === 'mecha' ? 'general' : kind
  })

  // 按资源类型解析默认匹配的官方预设，保证切换 5 类资源时封面图与指示点同步更新。
  function defaultCoverPresetForType(kind: ResourceType): string {
    switch (kind) {
      case 'mod':
        return 'mod-slot'
      case 'blueprint':
        return 'blueprint-grid'
      case 'save':
        return 'save-star-map'
      case 'mecha':
        return 'general-dyson-ring'
      case 'shell':
        return 'blueprint-shell'
    }
  }

  const autoCoverPresetId = computed(() => defaultCoverPresetForType(draft.value.meta.resourceType))
  const originalCoverBytes = ref(0)
  const removedCoverBytes = computed(() => {
    const form = draft.value
    return editingDetail.value?.hasCover && (form.cover || form.coverPreset || form.meta.removeCover)
      ? originalCoverBytes.value : 0
  })
  let measuringCover: Promise<void> | undefined
  watch(editingDetail, (item, _, cleanup) => {
    originalCoverBytes.value = 0
    measuringCover = undefined
    if (!item?.hasCover) return
    const scope = marketScope.value
    let active = true
    cleanup(() => { active = false })
    // 详情没有封面字节字段。复用检查器的缓存和在途请求，无法取得原图时不预扣未知字节。
    measuringCover = loadCachedCoverUrl(item, marketActions.getCoverURL).then(url => {
      if (!active || scope !== marketScope.value || !url.startsWith('data:image/')) return
      const offset = url.indexOf(';base64,')
      if (offset >= 0) originalCoverBytes.value = coverJpegBytes(url.slice(offset + 8))
    })
  }, {flush: 'sync'})

  async function waitForCoverMeasurement(): Promise<void> {
    if (measuringCover) await measuringCover
  }

  let coverSelection = 0
  let stagedCoverPath = ''

  function releaseCurrentStagedCover(nextPath = ''): void {
    if (stagedCoverPath && stagedCoverPath !== nextPath) {
      const prev = stagedCoverPath
      stagedCoverPath = ''
      void marketActions.releaseStagedCover(prev)
    }
  }

  const localDraft = useMarketLocalDraft(draft, sessionOpen, {disabled: options.tourDemo})

  const dictionary = repo.dictionary.use(() => true, () => loggedIn.value)
  const rules = repo.limits.use(() => true, () => loggedIn.value)
  const overviewQuery = repo.overview.use(() => loggedIn.value ? true : undefined, () => loggedIn.value)
  const candidates = repo.candidates.use(
    () => (loggedIn.value && libraryVisible.value ? draft.value.meta.resourceType : undefined),
    () => loggedIn.value,
  )

  const resourceCategories = computed(() => (dictionary.data.value?.resourceCategories ?? []).filter((c) => c.enabled))
  const modCategories = computed(() => (
    (dictionary.data.value?.modCategories ?? [])
      .filter((c) => c.enabled)
      .sort((a, b) => a.sort - b.sort || a.id - b.id)
  ))

  let baselineSignature = ''
  let loadSeq = 0

  function snapshotDraft(): string {
    const d = draft.value
    return JSON.stringify({
      id: d.id,
      meta: d.meta,
      file: d.file?.path ?? '',
      cover: d.cover?.path ?? '',
      coverPreset: d.coverPreset,
      images: d.descriptionImages.map((img) => (
        img.kind === 'existing' ? `e:${img.mediaId}` : `l:${img.slot}:${img.filePath}`
      )),
    })
  }

  function markClean(): void {
    baselineSignature = snapshotDraft()
  }

  const isDirty = computed(() => {
    if (loadingDetail.value) return false
    return snapshotDraft() !== baselineSignature
  })

  watch(() => draft.value.meta.source, (source) => {
    if (source === 'inline') draft.value.file = null
    else draft.value.meta.blueprintCode = ''
  })

  watch([draft, () => draft.value.meta.resourceType], ([form], [previous]) => {
    if (form !== previous) return
    draft.value.file = null
    draft.value.meta.source = 'upload'
    draft.value.meta.blueprintCode = ''
    draft.value.meta.categoryId = 0
    draft.value.meta.modCategoryIds = []
    // 切换资源类型时若当前为官方预选封面且未上传独立封面，同步切至新类型的推荐预设，避免指示点跳位而封面图不变。
    if (!draft.value.cover && draft.value.coverPreset) {
      draft.value.coverPreset = defaultCoverPresetForType(draft.value.meta.resourceType)
    }
  }, {flush: 'sync'})

  // 增量释放已从草稿移除的本地图片预览令牌。
  watch(
    () => draft.value.descriptionImages.flatMap((img) => (img.kind === 'local' ? [img.previewToken] : [])),
    (tokens, previous) => {
      if (previous?.length) {
        void releaseForumLocalPreviews(previous.filter((token) => !tokens.includes(token)))
      }
    },
    {flush: 'sync'},
  )

  watch(
    () => draft.value.cover?.path ?? '',
    (nextPath) => {
      if (nextPath !== stagedCoverPath) {
        releaseCurrentStagedCover(nextPath)
        if (!nextPath) customCoverUrl.value = ''
      }
    },
    {flush: 'sync'},
  )

  function requireLogin(): boolean {
    try {
      requireMarketLogin()
      return true
    } catch (error) {
      message.info(marketError(error).message)
      return false
    }
  }

  async function run<T>(name: string, action: () => Promise<T>): Promise<T | undefined> {
    if (busy.value.has(name) || !requireLogin()) return
    const scope = marketScope.value
    const nextBusy = new Set(busy.value)
    nextBusy.add(name)
    busy.value = nextBusy
    actionError.value = ''
    if (name === 'publish') moderationFeedback.value = null
    try {
      const value = await action()
      if (scope === marketScope.value) return value
    } catch (error) {
      if (scope === marketScope.value) {
        if (name === 'publish') moderationFeedback.value = parseModerationFeedback(error)
        actionError.value = marketError(error).message
        message.error(actionError.value)
      }
    } finally {
      const after = new Set(busy.value)
      after.delete(name)
      busy.value = after
    }
  }

  async function loadEditResource(resourceId: number): Promise<void> {
    if (!resourceId || !loggedIn.value) return
    loadingDetail.value = true
    loadDetailError.value = ''
    const scope = marketScope.value
    const seq = ++loadSeq
    try {
      const detail = await repo.detail.load(resourceId, true)
      if (scope !== marketScope.value || seq !== loadSeq) return
      if (!detail.isOwner) {
        loadDetailError.value = '仅资源作者本人可编辑此资源'
        return
      }
      editingDetail.value = detail
      draft.value = createMarketDraft(detail.resourceType, detail)
      markClean()
    } catch (error) {
      if (scope === marketScope.value && seq === loadSeq) {
        loadDetailError.value = marketError(error).message
      }
    } finally {
      if (scope === marketScope.value && seq === loadSeq) {
        loadingDetail.value = false
      }
    }
  }

  function addDescriptionImages(files: ForumSelectedLocalFile[], appendMarkers = false): MarketLocalImage[] {
    const form = draft.value
    try {
      if (!loggedIn.value) throw new Error('请先登录账号')
      const maxCount = marketContentLimit(rules.data.value, 'maxDescriptionImages')
      if (form.descriptionImages.length + files.length > maxCount) {
        throw new Error(`正文插图数量超过上限（最多 ${maxCount} 张）`)
      }
      const used = new Set(form.descriptionImages.map(marketImageSlot))
      const referenced = new Set(extractReferencedResourceSlots(form.meta.description))
      const available = Array.from({length: maxCount}, (_, i) => `image${i + 1}`).filter((slot) => !used.has(slot))
      available.sort((a, b) => Number(referenced.has(b)) - Number(referenced.has(a)))
      const limit = marketAttachmentLimit(rules.data.value, 'image')
      const images = files.map((file, i) => localMarketImage(file, available[i], limit))
      if (!images.length) return []
      form.descriptionImages.push(...images)
      if (form.missingAttachments) {
        form.missingAttachments.images = form.missingAttachments.images.filter(
          (hint) => !images.some((img) => img.slot === hint.slot),
        )
      }
      if (appendMarkers) {
        const markers = images.filter((img) => !referenced.has(img.slot)).map((img) => `[[resource:${img.slot}]]`)
        if (markers.length) {
          form.meta.description = [form.meta.description, ...markers].filter(Boolean).join('\n\n')
        }
      }
      return images
    } catch (error) {
      void releaseForumLocalPreviews(files.map((f) => f.previewToken || '').filter(Boolean))
      throw error
    }
  }

  function removeDescriptionImage(image: MarketDraftImage | string | number): void {
    const slot = typeof image === 'object' ? marketImageSlot(image) : String(image)
    const form = draft.value
    form.descriptionImages = form.descriptionImages.filter((entry) => marketImageSlot(entry) !== slot)
    if (form.missingAttachments) {
      form.missingAttachments.images = form.missingAttachments.images.filter((hint) => hint.slot !== slot)
    }
    const tokens = parseForumMarkdown(form.meta.description, {allowTextStyle: true})
    const removed = new Set<number>()
    const collect = (items: typeof tokens): void => {
      for (const token of items) {
        if (token.type === 'forum_resource_slot' && token.meta?.key === slot && token.map) {
          removed.add(token.map[0])
        }
        if (token.children?.length) collect(token.children)
      }
    }
    collect(tokens)
    if (removed.size) {
      form.meta.description = form.meta.description.split('\n').filter((_, i) => !removed.has(i)).join('\n')
    }
  }

  async function selectUploadFile(): Promise<void> {
    const form = draft.value
    const kind = form.meta.resourceType
    const file = await run('file', () => marketActions.selectUploadFile(kind))
    if (file && form === draft.value && form.meta.resourceType === kind) {
      selectCandidate(file)
    }
  }

  async function dropUploadFile(path: string): Promise<void> {
    const trimmed = path.trim()
    if (!trimmed) return
    const form = draft.value
    const kind = form.meta.resourceType
    const file = await run('file', () => marketActions.prepareDroppedUploadFile(kind, trimmed))
    if (file && form === draft.value && form.meta.resourceType === kind) {
      selectCandidate(file)
    }
  }

  // 统一处理原图、裁剪图、预设、恢复和清除，迟到的原生文件选择结果不能覆盖最新选择。
  function changeCover(cover: LibraryCandidate | null, preset: string, remove: boolean, preview = ''): void {
    coverSelection++
    const form = draft.value
    releaseCurrentStagedCover(cover?.path)
    stagedCoverPath = preview ? cover?.path ?? '' : ''
    form.cover = cover
    form.coverPreset = cover ? '' : preset
    customCoverUrl.value = preview
    form.meta.removeCover = remove
    if (form.missingAttachments) form.missingAttachments.coverName = ''
  }

  async function selectCoverImage(): Promise<void> {
    const form = draft.value
    const selection = coverSelection
    const cover = await run('cover', marketActions.selectCoverImage)
    if (cover && sessionOpen.value && form === draft.value && selection === coverSelection) {
      changeCover(cover, '', false)
    }
  }

  async function stageCoverImage(jpegBase64: string): Promise<void> {
    const form = draft.value
    const selection = coverSelection
    const cover = await run('cover', () => marketActions.stageCoverImage(jpegBase64))
    if (!cover) return
    if (!sessionOpen.value || form !== draft.value || selection !== coverSelection) {
      void marketActions.releaseStagedCover(cover.path)
      return
    }
    changeCover(cover, '', false, 'data:image/jpeg;base64,' + jpegBase64)
  }

  function selectCoverPreset(id: string): void {
    if (!coverPresets.value.some(item => item.id === id)) return
    changeCover(null, id, Boolean(editingDetail.value?.hasCover))
  }

  function removeCover(): void {
    changeCover(null, '', draft.value.id > 0)
  }

  function restoreCover(): void {
    const original = editingDetail.value
    changeCover(null, original?.hasCover ? '' : original?.coverPreset ?? '', false)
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
    if (!form.meta.title) {
      form.meta.title = candidateDefaultTitle(file)
    }
    libraryVisible.value = false
  }

  async function submitPublish(): Promise<CreatorStudioReceipt | null> {
    if (options.tourDemo) return null
    const form = draft.value
    const isEdit = form.id > 0
    const title = form.meta.title.trim()
    const resourceType = form.meta.resourceType
    const result = await run('publish', () => {
      const slots = new Set(extractReferencedResourceSlots(form.meta.description))
      const bound = new Set(form.descriptionImages.map(marketImageSlot))
      if ([...slots].some((slot) => !bound.has(slot))) {
        throw new Error('请重新附加或移除正文中缺少的图片')
      }
      if (form.descriptionImages.some((img) => img.kind === 'local' && !slots.has(img.slot))) {
        throw new Error('请将待传图片插入正文或移除未使用的图片')
      }
      return marketActions.publish(form)
    })
    if (!result || form !== draft.value) return null
    if (!isEdit) localDraft.markSubmitted()
    markClean()
    const rawState = (result.pendingRevisionState || result.state || 'pending') as CreatorStudioReceipt['state']
    const receiptMessage = rawState === 'visible'
      ? '资源已通过校验并公开上架，现在可以在资源市场查看详情或继续创作其他作品。'
      : rawState === 'rejected'
        ? '资源未能通过自动审核，请查看个人中心的驳回说明并修订后重新提交。'
        : rawState === 'manual'
          ? '资源已转入人工复核队列，复核完成后将通过站内通知告知。'
          : '资源已提交并进入自动内容与视觉审核，通过后将自动上架展示。'
    if (rawState === 'pending' || rawState === 'manual') message.info('资源已提交，正在审核中')
    else if (rawState === 'rejected') message.warning('资源未通过审核，请查看原因并修改')
    else message.success('资源已提交')

    return {
      kind: 'resource',
      targetId: result.id || form.id,
      title,
      state: rawState,
      isEdit,
      message: receiptMessage,
      resourceType,
    }
  }

  // 初始化当前标签会话
  if (options.tourDemo) {
    draft.value.meta.title = '赤道环绕蓝图合集（引导示例）'
    draft.value.meta.versionLabel = '1.0.0'
    draft.value.meta.gameVersion = '0.10.32'
    draft.value.meta.summary = '紧凑模块化产线蓝图，支持一键铺设与多阶段扩建 [[emoji:icarus:like]]'
    draft.value.meta.description = [
      '## 蓝图亮点',
      '',
      '采用低功耗紧凑布局，适合中后期大规模批量铺设 [[emoji:icarus:idea]]。',
      '',
      '## 部署说明',
      '',
      '在右侧可上传本机文件、从盒子本机库挑选，或直接粘贴蓝图/球壳编码。',
    ].join('\n')
    markClean()
  } else if (options.resourceId && options.resourceId > 0) {
    void loadEditResource(options.resourceId)
  } else {
    if (options.restoreLocalDraft && localDraft.hasSavedDraft.value) {
      localDraft.restoreDraft()
    }
    if (!draft.value.meta.versionLabel) {
      draft.value.meta.versionLabel = '1.0.0'
    }
    markClean()
  }

  onBeforeUnmount(() => {
    sessionOpen.value = false
    releaseCurrentStagedCover()
    void releaseMarketImages(draft.value.descriptionImages)
  })

  return {
    draft,
    editingDetail,
    loadingDetail,
    loadDetailError,
    publishTypes,
    resourceCategories,
    modCategories,
    limits: rules.data,
    overview: overviewQuery.data,
    libraryVisible,
    libraryCandidates: computed(() => candidates.data.value ?? []),
    libraryLoading: candidates.isFetching,
    libraryError: candidates.error,
    busy,
    actionError,
    moderationFeedback,
    editingReviewFeedback,
    precheckLimits: computed(() => marketPrecheckLimits(rules.data.value)),
    localDraft,
    isDirty,
    coverPreviewUrl,
    coverPreset,
    autoCoverPresetId,
    coverPresets,
    recommendedCoverGroup,
    removedCoverBytes,
    waitForCoverMeasurement,
    selectCoverPreset,
    buildMarketMediaUrl,
    descriptionImageSlot: marketImageSlot,
    getCoverURL: marketActions.getCoverURL,
    loadEditResource,
    addDescriptionImages,
    removeDescriptionImage,
    selectUploadFile,
    dropUploadFile,
    selectCoverImage,
    stageCoverImage,
    removeCover,
    restoreCover,
    openLibrary,
    selectCandidate,
    submitPublish,
  }
}
