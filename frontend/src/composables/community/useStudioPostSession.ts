import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, reactive, watch} from 'vue'
import type {ForumPostDraftModel} from '../../components/forum/forum-editor-types'
import {accountSessionKey} from '../../pages/services/account'
import {
  createForumRequestId,
  ForumError,
  getForumLocalDraft,
  releaseForumLocalPreviews,
} from '../../services/forum'
import {forumActions, forumRepository as repo} from '../../services/forum-repository'
import type {
  ForumCoverAction,
  ForumDraftBindings,
  ForumMyPostDetail,
  ForumPostStatus,
  ForumResource,
  ForumSelectedLocalFile,
} from '../../types/forum'
import {
  buildThunderstorePackageUrl,
  countForumEmojis,
  extractMentionedUserIds,
  extractReferencedResourceSlots,
  isNumericResourceSlot,
  isTakenDownSlot,
  summarizeDraftResources,
} from '../../utils/forum-markdown'
import {formatErrorMessage} from '../../utils/format'
import {countForumStyles} from '../../utils/forum-text-style'
import {pruneAndReleaseUnreferencedBindings} from '../forum/useForumBindingSync'
import {useForumLimits} from '../forum/useForumLimits'
import {useForumModeration} from '../forum/useForumModeration'
import type {CreatorStudioReceipt} from './useCreatorStudio'

// =============== 创作台单标签论坛帖子编辑会话 ===============
// 说明：为创作台内的单个「帖子」临时标签提供完全隔离的草稿模型、原稿加载、本地草稿读写、绑定校验与提交逻辑，
//       卸载时自动释放本标签登记的本地图片/视频预览令牌，不与论坛广场及其他标签的状态冲突。
// 边界：不直接操作路由跳转；提交成功后通过返回 CreatorStudioReceipt 交由宿主标签展示回执或关闭。

function createEmptyBindings(): ForumDraftBindings {
  return {
    images: {},
    video: null,
    blueprint: null,
    mod: null,
    save: null,
    remote: {},
    takenDown: {},
  }
}

function normalizePostStatus(raw?: string): ForumPostStatus {
  if (raw === 'published' || raw === 'pending' || raw === 'rejected' || raw === 'hidden') return raw
  return 'pending'
}

function collectPreviewTokens(bindings: ForumDraftBindings): string[] {
  const tokens: string[] = []
  for (const file of Object.values(bindings.images)) {
    if (file?.previewToken) tokens.push(file.previewToken)
  }
  if (bindings.video?.previewToken) {
    tokens.push(bindings.video.previewToken)
  }
  return tokens
}

function clearBindings(bindings: ForumDraftBindings): void {
  const tokens = collectPreviewTokens(bindings)
  for (const key of Object.keys(bindings.images)) {
    delete bindings.images[key]
  }
  bindings.video = null
  bindings.blueprint = null
  bindings.mod = null
  bindings.save = null
  bindings.remote = {}
  bindings.takenDown = {}
  if (tokens.length) {
    void releaseForumLocalPreviews(tokens)
  }
}

function serializeLocalBindings(bindings: ForumDraftBindings): string {
  const stripFile = (file?: ForumSelectedLocalFile | null) => (
    file ? {path: file.path, name: file.name, size: file.size, ext: file.ext, contentType: file.contentType} : null
  )
  const images: Record<string, {path: string; name: string; size: number; ext: string; contentType: string}> = {}
  for (const [slot, file] of Object.entries(bindings.images)) {
    if (file?.path) {
      images[slot] = {path: file.path, name: file.name, size: file.size, ext: file.ext, contentType: file.contentType}
    }
  }
  return JSON.stringify({
    images,
    video: stripFile(bindings.video),
    blueprint: bindings.blueprint
      ? {
          mode: bindings.blueprint.mode,
          name: bindings.blueprint.name,
          blueprintCode: bindings.blueprint.blueprintCode || undefined,
          file: stripFile(bindings.blueprint.file),
        }
      : null,
    mod: bindings.mod
      ? {
          mode: bindings.mod.mode,
          label: bindings.mod.label,
          namespace: bindings.mod.namespace || undefined,
          packageName: bindings.mod.packageName || undefined,
          version: bindings.mod.version || undefined,
          url: bindings.mod.url || undefined,
          file: stripFile(bindings.mod.file),
        }
      : null,
    save: stripFile(bindings.save),
  })
}

function buildPostDraftSignature(params: {
  editingPostId: number
  coverAction: ForumCoverAction
  coverJpeg: string
  categoryId: number | null
  title: string
  body: string
  bodyFormat: 'markdown' | 'plain'
  plainKeepIds: number[]
  bindings: ForumDraftBindings
}): string {
  return JSON.stringify({
    editingPostId: params.editingPostId,
    coverAction: params.coverAction,
    categoryId: params.categoryId,
    coverJpeg: params.coverJpeg,
    title: params.title.trim(),
    body: params.body,
    bodyFormat: params.bodyFormat,
    plainKeepIds: params.plainKeepIds,
    images: Object.keys(params.bindings.images).sort().map((slot) => [slot, params.bindings.images[slot]?.path]),
    video: params.bindings.video?.path ?? '',
    blueprint: params.bindings.blueprint
      ? [params.bindings.blueprint.mode, params.bindings.blueprint.name, params.bindings.blueprint.file?.path ?? '', params.bindings.blueprint.blueprintCode ?? '']
      : null,
    mod: params.bindings.mod
      ? [params.bindings.mod.mode, params.bindings.mod.file?.path ?? '', params.bindings.mod.namespace ?? '', params.bindings.mod.packageName ?? '', params.bindings.mod.version ?? '', params.bindings.mod.url ?? '']
      : null,
    save: params.bindings.save?.path ?? '',
  })
}

export function useStudioPostSession(options: {
  readonly postId?: number
  readonly localDraftId?: number
  readonly initialCategoryId?: number
}) {
  const message = useMessage()
  const {forumLimits, syncForumLimits} = useForumLimits()
  const moderation = useForumModeration()

  const categoriesQuery = repo.categories.use(() => true, () => Boolean(accountSessionKey.value))
  const categories = computed(() => categoriesQuery.data.value ?? [])
  const enabledCategories = computed(() => categories.value.filter((item) => item.enabled !== false))

  const draft = reactive<ForumPostDraftModel>({
    editingPostId: options.postId ?? 0,
    editingStatus: '',
    editingReviewReason: '',
    editingOriginalCategory: null,
    editingOriginalCoverId: 0,
    coverAction: 'keep',
    bodyFormat: 'markdown',
    plainKeepResources: [],
    localDraftId: options.localDraftId ?? 0,
    categoryId: options.initialCategoryId ?? null,
    title: '',
    coverJpeg: '',
    croppingCover: false,
    body: '',
    editingMentions: [],
    bindings: createEmptyBindings(),
    requestId: createForumRequestId(),
    loadingEditDetail: false,
    editLoadError: '',
    savingDraft: false,
    submitting: false,
    lastError: '',
  })

  let baselineSignature = ''
  let lastSubmittedSignature = ''
  let loadSeq = 0

  function snapshotCurrentSignature(): string {
    return buildPostDraftSignature({
      editingPostId: draft.editingPostId,
      coverAction: draft.coverAction,
      coverJpeg: draft.coverJpeg,
      categoryId: draft.categoryId,
      title: draft.title,
      body: draft.body,
      bodyFormat: draft.bodyFormat,
      plainKeepIds: draft.plainKeepResources.map((item) => item.id),
      bindings: draft.bindings,
    })
  }

  function markClean(): void {
    baselineSignature = snapshotCurrentSignature()
  }

  const isDirty = computed(() => {
    if (draft.loadingEditDetail) return false
    return snapshotCurrentSignature() !== baselineSignature
  })

  watch(enabledCategories, (list) => {
    if (draft.categoryId === null && list.length > 0 && draft.editingPostId === 0) {
      draft.categoryId = list[0].id
      if (!baselineSignature) markClean()
    }
  }, {immediate: true})

  function resetDraft(): void {
    draft.editingPostId = 0
    draft.editingStatus = ''
    draft.editingReviewReason = ''
    draft.editingOriginalCategory = null
    draft.editingOriginalCoverId = 0
    draft.coverAction = 'keep'
    draft.bodyFormat = 'markdown'
    draft.plainKeepResources = []
    draft.localDraftId = 0
    draft.title = ''
    draft.coverJpeg = ''
    draft.croppingCover = false
    draft.body = ''
    draft.editingMentions = []
    clearBindings(draft.bindings)
    draft.requestId = createForumRequestId()
    lastSubmittedSignature = ''
    draft.loadingEditDetail = false
    draft.editLoadError = ''
    draft.lastError = ''
    draft.categoryId = enabledCategories.value[0]?.id ?? null
    markClean()
  }

  async function loadEditPost(postId: number): Promise<void> {
    if (!postId || !accountSessionKey.value) return
    void syncForumLimits(false)
    if (!categories.value.length) void repo.categories.refresh(true)
    draft.editingPostId = postId
    draft.loadingEditDetail = true
    draft.editLoadError = ''

    const key = accountSessionKey.value
    const seq = ++loadSeq
    const isStillCurrent = () => key === accountSessionKey.value && seq === loadSeq && draft.editingPostId === postId

    try {
      const detail: ForumMyPostDetail = await repo.myDetail.load(postId, true)
      if (!isStillCurrent()) return
      if (detail.status === 'hidden' || !detail.canEdit) {
        draft.editLoadError = '该帖子当前不可编辑'
        return
      }
      draft.editingPostId = detail.id
      draft.editingStatus = normalizePostStatus(detail.status)
      draft.editingReviewReason = detail.reviewReason || detail.review?.reason || ''
      draft.editingOriginalCategory = detail.category || null
      draft.editingOriginalCoverId = detail.coverResourceId ?? 0
      draft.coverAction = 'keep'
      draft.coverJpeg = ''
      draft.categoryId = detail.category?.id ?? enabledCategories.value[0]?.id ?? null
      draft.title = detail.title || ''
      draft.body = detail.body || ''
      draft.editingMentions = detail.mentions ?? []
      draft.bodyFormat = detail.bodyFormat === 'plain' ? 'plain' : 'markdown'
      draft.requestId = createForumRequestId()
      lastSubmittedSignature = ''
      draft.lastError = ''

      const remoteMap: Record<string, ForumResource> = {}
      const keepPlain: ForumResource[] = []
      for (const res of detail.resources ?? []) {
        if (detail.coverResourceId && res.id === detail.coverResourceId) continue
        remoteMap[String(res.id)] = res
        if (draft.bodyFormat === 'plain') keepPlain.push(res)
      }
      draft.bindings.remote = remoteMap
      draft.plainKeepResources = keepPlain

      const takenDownMap: Record<string, {resourceId: number; state: 'takenDown' | 'unavailable'}> = {}
      for (const block of detail.bodyBlocks ?? []) {
        if (block.type === 'resource' && block.resourceId && (block.state === 'takenDown' || block.state === 'unavailable')) {
          takenDownMap[String(block.resourceId)] = {resourceId: block.resourceId, state: block.state}
        }
      }
      draft.bindings.takenDown = takenDownMap
      markClean()
    } catch (error) {
      if (isStillCurrent()) {
        draft.editLoadError = formatErrorMessage(error)
      }
    } finally {
      if (isStillCurrent()) draft.loadingEditDetail = false
    }
  }

  async function loadLocalDraft(draftId: number): Promise<void> {
    if (!draftId || !accountSessionKey.value) return
    void syncForumLimits(false)
    if (!categories.value.length) void repo.categories.refresh(true)
    draft.loadingEditDetail = true
    draft.editLoadError = ''

    const key = accountSessionKey.value
    const seq = ++loadSeq
    try {
      const detail = await getForumLocalDraft(draftId)
      if (accountSessionKey.value !== key || seq !== loadSeq) return
      draft.localDraftId = detail.id
      draft.categoryId = detail.categoryId > 0 ? detail.categoryId : (enabledCategories.value[0]?.id ?? null)
      draft.title = detail.title || ''
      draft.body = detail.body || ''
      draft.coverJpeg = detail.coverJpeg || ''
      if (detail.bindingsJson) {
        try {
          const parsed = JSON.parse(detail.bindingsJson) as Partial<ForumDraftBindings>
          if (parsed.images && typeof parsed.images === 'object') {
            for (const [slot, file] of Object.entries(parsed.images)) {
              if (file) draft.bindings.images[slot] = file
            }
          }
          if (parsed.video) draft.bindings.video = parsed.video
          if (parsed.blueprint) draft.bindings.blueprint = parsed.blueprint
          if (parsed.mod) draft.bindings.mod = parsed.mod
          if (parsed.save) draft.bindings.save = parsed.save
        } catch {
          // 忽略损坏绑定 JSON，保留标题与正文
        }
      }
      pruneAndReleaseUnreferencedBindings(draft.body, draft.bindings, true)
      if (detail.missingFiles?.length) {
        message.warning(`部分本地文件已移动或删除，已跳过：${detail.missingFiles.join('、')}`)
      }
      markClean()
    } catch (error) {
      if (accountSessionKey.value === key && seq === loadSeq) {
        draft.editLoadError = formatErrorMessage(error)
      }
    } finally {
      if (accountSessionKey.value === key && seq === loadSeq) {
        draft.loadingEditDetail = false
      }
    }
  }

  async function saveCurrentDraft(): Promise<void> {
    if (draft.editingPostId > 0 || draft.savingDraft || draft.submitting || draft.croppingCover) return
    if (draft.bodyFormat !== 'plain') {
      pruneAndReleaseUnreferencedBindings(draft.body, draft.bindings, true)
    }
    const hasContent = Boolean(
      draft.title.trim()
      || draft.body.trim()
      || draft.coverJpeg
      || Object.keys(draft.bindings.images).length
      || draft.bindings.video
      || draft.bindings.blueprint
      || draft.bindings.mod
      || draft.bindings.save,
    )
    if (!hasContent) {
      message.warning('还没有可保存的内容')
      return
    }
    const key = accountSessionKey.value
    draft.savingDraft = true
    try {
      const saved = await forumActions.saveDraft({
        id: draft.localDraftId || 0,
        categoryId: draft.categoryId ?? 0,
        title: draft.title.trim(),
        body: draft.body,
        coverJpeg: draft.coverJpeg || '',
        bindingsJson: serializeLocalBindings(draft.bindings),
        resourceSummary: summarizeDraftResources(draft.bindings),
      })
      if (accountSessionKey.value !== key) return
      draft.localDraftId = saved.id
      markClean()
      message.success('已保存到创作台草稿箱')
    } catch (error) {
      if (accountSessionKey.value === key) message.error(formatErrorMessage(error))
    } finally {
      if (accountSessionKey.value === key) draft.savingDraft = false
    }
  }

  function validateDraftBindings(): string | null {
    pruneAndReleaseUnreferencedBindings(draft.body, draft.bindings, true)
    const referenced = new Set(extractReferencedResourceSlots(draft.body))
    const boundLocalSlots = new Set<string>()
    for (const slot of Object.keys(draft.bindings.images)) {
      if (draft.bindings.images[slot]) boundLocalSlots.add(slot)
    }
    if (draft.bindings.video) boundLocalSlots.add('video')
    if (draft.bindings.blueprint) boundLocalSlots.add('blueprint')
    if (draft.bindings.mod) boundLocalSlots.add('mod')
    if (draft.bindings.save) boundLocalSlots.add('save')

    for (const slot of referenced) {
      if (isTakenDownSlot(slot, draft.bindings)) {
        return '正文中包含已被下架的资源，请先移除后再提交。'
      }
    }

    let remoteImages = 0
    let remoteVideos = 0
    let remoteBlueprints = 0
    let remoteMods = 0
    let remoteSaves = 0
    for (const slot of referenced) {
      if (boundLocalSlots.has(slot)) continue
      if (isNumericResourceSlot(slot) && draft.bindings.remote?.[slot]) {
        const type = draft.bindings.remote[slot].type
        if (type === 'image') remoteImages += 1
        else if (type === 'video') remoteVideos += 1
        else if (type === 'blueprint') remoteBlueprints += 1
        else if (type === 'mod') remoteMods += 1
        else if (type === 'save') remoteSaves += 1
        continue
      }
      return `正文中存在未关联附件的标记（${slot}），请重新选择对应附件或删除该占位。`
    }

    const maxPostImages = forumLimits.value.post.maxImages
    if (Object.keys(draft.bindings.images).length + remoteImages > maxPostImages) {
      return `帖子最多支持 ${maxPostImages} 张图片，请移除多余图片后再提交。`
    }
    if ((draft.bindings.video ? 1 : 0) + remoteVideos > 1) return '每篇帖子最多附带 1 个视频。'
    if ((draft.bindings.blueprint ? 1 : 0) + remoteBlueprints > 1) return '每篇帖子最多附带 1 份蓝图。'
    if ((draft.bindings.mod ? 1 : 0) + remoteMods > 1) return '每篇帖子最多附带 1 个模组。'
    if ((draft.bindings.save ? 1 : 0) + remoteSaves > 1) return '每篇帖子最多附带 1 份存档。'
    return null
  }

  function buildModPayload() {
    if (draft.bindings.mod?.mode !== 'thunderstore') return undefined
    if (draft.bindings.mod.url) {
      return {url: draft.bindings.mod.url, version: draft.bindings.mod.version || undefined}
    }
    if (draft.bindings.mod.version) {
      return {
        namespace: draft.bindings.mod.namespace,
        packageName: draft.bindings.mod.packageName,
        version: draft.bindings.mod.version,
      }
    }
    return {
      url: buildThunderstorePackageUrl(
        draft.bindings.mod.namespace || '',
        draft.bindings.mod.packageName || '',
      ),
    }
  }

  async function submitPost(): Promise<CreatorStudioReceipt | null> {
    if (draft.submitting || draft.croppingCover || draft.loadingEditDetail) return null
    if (!draft.categoryId) {
      message.warning('请选择帖子分类')
      return null
    }
    const postLimits = forumLimits.value.post
    const title = draft.title.trim()
    if (!title) {
      message.warning('请输入帖子标题')
      return null
    }
    if (Array.from(title).length > postLimits.titleMaxChars) {
      message.warning(`帖子标题不能超过 ${postLimits.titleMaxChars} 个字符`)
      return null
    }
    if (!draft.body.trim()) {
      message.warning('请输入帖子正文')
      return null
    }
    if (Array.from(draft.body).length > postLimits.bodyMaxChars) {
      message.warning(`帖子正文不能超过 ${postLimits.bodyMaxChars.toLocaleString('en-US')} 个字符`)
      return null
    }
    if (draft.bodyFormat !== 'plain') {
      const bindingErr = validateDraftBindings()
      if (bindingErr) {
        message.warning(bindingErr)
        return null
      }
      if (extractMentionedUserIds(draft.body).length > postLimits.maxMentions) {
        message.warning(`帖子正文最多提及 ${postLimits.maxMentions} 位不同用户`)
        return null
      }
      if (countForumEmojis(draft.body) > postLimits.maxEmojis) {
        message.warning(`帖子正文最多使用 ${postLimits.maxEmojis} 个表情`)
        return null
      }
      if (countForumStyles(draft.body) > postLimits.maxStyles) {
        message.warning(`正文文字样式标记超过上限（最多 ${postLimits.maxStyles} 处），请精简后重试`)
        return null
      }
    }

    const editingId = draft.editingPostId
    const wasRejected = draft.editingStatus === 'rejected'
    const effectiveCoverAction: ForumCoverAction = draft.coverJpeg
      ? 'replace'
      : draft.coverAction === 'remove'
        ? 'remove'
        : 'keep'
    const plainKeepIds = draft.bodyFormat === 'plain'
      ? draft.plainKeepResources.map((item) => item.id)
      : []

    const signature = buildPostDraftSignature({
      editingPostId: editingId,
      coverAction: effectiveCoverAction,
      coverJpeg: draft.coverJpeg,
      categoryId: draft.categoryId,
      title,
      body: draft.body,
      bodyFormat: draft.bodyFormat,
      plainKeepIds,
      bindings: draft.bindings,
    })
    if (lastSubmittedSignature && lastSubmittedSignature !== signature) {
      draft.requestId = createForumRequestId()
    }
    lastSubmittedSignature = signature
    const sessionKey = accountSessionKey.value
    draft.submitting = true
    draft.lastError = ''

    try {
      const media: Array<{slot: string; path: string}> = []
      for (const [slot, file] of Object.entries(draft.bindings.images)) {
        if (file?.path) media.push({slot, path: file.path})
      }
      if (draft.bindings.video?.path) {
        media.push({slot: 'video', path: draft.bindings.video.path})
      }

      const blueprint = draft.bindings.blueprint?.mode === 'inline'
        ? {name: draft.bindings.blueprint.name, blueprintCode: draft.bindings.blueprint.blueprintCode || ''}
        : undefined
      const blueprintFilePath = draft.bindings.blueprint?.mode === 'file'
        ? draft.bindings.blueprint.file?.path
        : undefined
      const mod = buildModPayload()
      const modFilePath = draft.bindings.mod?.mode === 'file'
        ? draft.bindings.mod.file?.path
        : undefined
      const saveFilePath = draft.bindings.save?.path

      if (editingId > 0) {
        const result = await forumActions.updatePost({
          postId: editingId,
          requestId: draft.requestId,
          categoryId: draft.categoryId,
          title,
          body: draft.body,
          bodyFormat: draft.bodyFormat,
          coverAction: effectiveCoverAction,
          coverJpeg: effectiveCoverAction === 'replace' ? draft.coverJpeg : undefined,
          blueprint,
          blueprintFilePath,
          mod,
          modFilePath,
          saveFilePath,
          keepResourceIds: plainKeepIds.length ? plainKeepIds : undefined,
          media,
        })
        if (accountSessionKey.value !== sessionKey) return null
        const published = result.status === 'published'
        const feedback = published
          ? '帖子修改已保存并立即生效。'
          : wasRejected
            ? '修订已重新提交审核，审核通过后将自动恢复公开展示。'
            : '修改已提交审核，审核通过后将同步更新对外展示。'
        message.success(published ? '修改已保存并生效' : '修改已提交审核')
        markClean()
        return {
          kind: 'post',
          targetId: result.id || editingId,
          title,
          state: published ? 'published' : 'pending',
          isEdit: true,
          message: feedback,
        }
      }

      const linkedDraftId = draft.localDraftId
      const result = await forumActions.publishPost({
        requestId: draft.requestId,
        coverJpeg: draft.coverJpeg || undefined,
        categoryId: draft.categoryId,
        title,
        body: draft.body,
        bodyFormat: 'markdown',
        blueprint,
        blueprintFilePath,
        mod,
        modFilePath,
        saveFilePath,
        media,
      })
      if (accountSessionKey.value !== sessionKey) return null
      if (linkedDraftId > 0) {
        void forumActions.deleteDraft(linkedDraftId).catch(() => {})
      }
      const hasPostId = (result.id || 0) > 0
      message.success('帖子已提交')
      markClean()
      return {
        kind: 'post',
        targetId: result.id || 0,
        title,
        state: hasPostId ? 'published' : 'pending',
        isEdit: false,
        message: hasPostId
          ? '帖子已提交至社区论坛，现在可以直接查看或继续创作其他作品。'
          : '帖子已提交并进入审核队列，审核完成后将通过站内通知告知。',
      }
    } catch (error) {
      if (accountSessionKey.value !== sessionKey) return null
      const text = formatErrorMessage(error)
      draft.lastError = text
      if (error instanceof ForumError && error.reason === 'conflict') {
        draft.requestId = createForumRequestId()
      }
      if (error instanceof ForumError && error.reason === 'categoryDisabled') {
        void repo.categories.refresh(true)
      }
      message.error(text)
      return null
    } finally {
      if (accountSessionKey.value === sessionKey) draft.submitting = false
    }
  }

  function removePlainKeepResource(resourceId: number): void {
    draft.plainKeepResources = draft.plainKeepResources.filter((item) => item.id !== resourceId)
  }

  // 初始化当前标签会话
  void syncForumLimits(false)
  if (options.postId && options.postId > 0) {
    void loadEditPost(options.postId)
  } else if (options.localDraftId && options.localDraftId > 0) {
    void loadLocalDraft(options.localDraftId)
  } else {
    markClean()
  }

  onBeforeUnmount(() => {
    clearBindings(draft.bindings)
  })

  return {
    draft,
    enabledCategories,
    muteStatus: moderation.muteStatus,
    isDirty,
    loadEditPost,
    loadLocalDraft,
    saveCurrentDraft,
    submitPost,
    resetDraft,
    removePlainKeepResource,
  }
}
