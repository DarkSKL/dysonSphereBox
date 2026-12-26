import {computed} from 'vue'
import {coverJpegBytes} from '../../services/forum/forum-auto-cover'
import {releaseForumLocalPreviews, type PublishForumPostPayload, type PublishForumReplyPayload} from '../../services/forum/forum'
import type {ForumCoverAction, ForumCoverTheme, ForumResolvedCoverState, ForumDraftBindings, ForumModDraft, ForumMyQuota, ForumQuotaPreflight, ForumResource, ForumSelectedLocalFile} from '../../types/forum'
import {buildThunderstorePackageUrl, extractReferencedResourceSlots, inspectForumRichMarkdown, forumBindingKeys, forumResourceKinds, isSlotBound, isTakenDownSlot, resourceKindForSlot} from '../../utils/forum/forum-markdown'
import {validatePostRichBindings} from './useForumRichBindings'
import {formatForumByteLimit, forumLimits, forumQuota} from './useForumLimits'

// =============== 本地附件快照 ===============
// 广场与创作台共享同一序列化规则，签名和草稿都不包含临时令牌及远端资源内容。
export function createEmptyBindings(): ForumDraftBindings {
  return {images: {}, videos: {}, blueprints: {}, mods: {}, saves: {}, embeds: {}, surveys: {}, remoteEmbeds: {}, remoteSurveys: {}, takenDownRichBlocks: [], surveyUpdates: [], remote: {}, takenDown: {}}
}

export function previewTokens(bindings: ForumDraftBindings): string[] {
  const files = [...Object.values(bindings.images), ...Object.values(bindings.videos),
    ...Object.values(bindings.blueprints).map(bp => bp.file)]
  return files.flatMap(file => file?.previewToken ? [file.previewToken] : [])
}

export function clearBindings(bindings: ForumDraftBindings): void {
  const tokens = previewTokens(bindings)
  Object.assign(bindings, createEmptyBindings(), {originalCover: undefined})
  if (tokens.length) void releaseForumLocalPreviews(tokens)
}

export function serializeLocalBindings({images, videos, blueprints, mods, saves, embeds, surveys}: ForumDraftBindings): string {
  return JSON.stringify({images, videos, blueprints, mods, saves, embeds, surveys}, (key, value: unknown) =>
    key === 'previewUrl' || key === 'previewToken' ? undefined : value)
}

/** Go 读库时已迁移旧版单槽，按组导入以免覆盖远端绑定。 */
export function restoreLocalBindings(bindings: ForumDraftBindings, json: string): void {
  const parsed = JSON.parse(json) as Partial<ForumDraftBindings>
  for (const key of [...Object.values(forumBindingKeys), "embeds", "surveys"] as const) {
    if (parsed[key]) Object.assign(bindings[key], parsed[key])
  }
}

export function buildPostDraftSignature(params: {
  editingPostId: number
  coverAction: ForumCoverAction
  coverJpeg: string
  coverPreset: string
  autoBlueprintCoverTheme: ForumCoverTheme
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
    coverPreset: params.coverPreset,
    autoBlueprintCoverTheme: params.autoBlueprintCoverTheme,
    title: params.title.trim(),
    body: params.body,
    bodyFormat: params.bodyFormat,
    plainKeepIds: params.plainKeepIds,
    bindings: serializeLocalBindings(params.bindings),
    surveyUpdates: params.bindings.surveyUpdates,
  })
}

// =============== 提交协议 ===============
// 桌面桥接收完整路径，服务端只收到文件内容。旧版服务器仍使用未编号的单项字段。
function modReference(mod: ForumModDraft): NonNullable<PublishForumPostPayload['mod']> {
  if (mod.url) return {url: mod.url, version: mod.version || undefined}
  if (mod.version) return {namespace: mod.namespace, packageName: mod.packageName, version: mod.version}
  return {url: buildThunderstorePackageUrl(mod.namespace || '', mod.packageName || '')}
}

type Attachments = Omit<PublishForumPostPayload, 'requestId' | 'categoryId' | 'title' | 'body' | 'bodyFormat' | 'coverJpeg' | 'coverPreset'>

export function buildPostAttachments(b: ForumDraftBindings): Attachments {
  const result: Attachments = {}
  const media: NonNullable<Attachments['media']> = []
  const add = (slot: string, file?: ForumSelectedLocalFile) => {
    if (file?.path) media.push({slot, path: file.path})
  }
  for (const [slot, file] of Object.entries(b.images)) add(slot, file)
  for (const [slot, file] of Object.entries(b.videos)) add(slot, file)
  for (const [slot, file] of Object.entries(b.saves)) {
    if (slot === 'save') result.saveFilePath = file.path
    else add(slot, file)
  }
  for (const [slot, bp] of Object.entries(b.blueprints)) {
    if (bp.mode === 'inline') {
      const data = {name: bp.name, blueprintCode: bp.blueprintCode ?? ''}
      if (slot === 'blueprint') result.blueprint = data
      else (result.blueprints ??= []).push({slot, ...data})
    } else if (slot === 'blueprint') result.blueprintFilePath = bp.file?.path
    else add(slot, bp.file)
  }
  for (const [slot, mod] of Object.entries(b.mods)) {
    if (mod.mode === 'thunderstore') {
      if (slot === 'mod') result.mod = modReference(mod)
      else (result.mods ??= []).push({slot, ...modReference(mod)})
    } else if (slot === 'mod') result.modFilePath = mod.file?.path
    else add(slot, mod.file)
  }
  return {...result, media}
}

export function buildReplyAttachments(b: ForumDraftBindings): Pick<PublishForumReplyPayload, 'images' | 'blueprint' | 'blueprints' | 'blueprintFilePath'> {
  const {media, blueprint, blueprints, blueprintFilePath} = buildPostAttachments(b)
  return {images: media, blueprint, blueprints, blueprintFilePath}
}

// =============== 论坛存储配额增量预检 ===============
// 复用资源发布页的增量口径，单独核算被替换的封面和本次删除的旧附件。
interface ResourceDraft {
  body: string
  bindings: ForumDraftBindings
  bodyFormat?: string
  plainKeepResources?: ForumResource[]
  coverJpeg?: string
  coverAction?: ForumCoverAction
}

const encoder = new TextEncoder()
function codeBytes(code?: string): number {
  return code ? encoder.encode(code).length : 0
}

function fileBytes(file?: ForumSelectedLocalFile): number {
  return Math.max(0, file?.size ?? 0)
}

export function projectForumQuota(quota: ForumMyQuota | undefined, pendingBytes: number, removedBytes: number): ForumQuotaPreflight {
  const usedBytes = quota?.usedBytes ?? 0
  const limitBytes = quota?.limitBytes ?? 0
  const projectedBytes = Math.max(0, usedBytes - removedBytes) + pendingBytes
  return {
    usedBytes, limitBytes, pendingBytes, removedBytes, projectedBytes,
    exceeded: limitBytes > 0 && projectedBytes > limitBytes,
    remainingBytes: Math.max(0, limitBytes - projectedBytes),
  }
}

/** 主帖和两种回复共用。按资源 ID 去重，重复嵌入同一项不增加占用；蓝图编码长度只在绑定发生变化时重算。 */
export function useForumDraftResources(draft: ResourceDraft, reply = false, coverState?: () => ForumResolvedCoverState) {
  const references = computed(() => new Set(draft.bodyFormat === 'plain'
    ? draft.plainKeepResources?.map(item => String(item.id)) ?? []
    : extractReferencedResourceSlots(draft.body)))
  const kept = computed(() => Object.values(draft.bindings.remote ?? {}).filter(item => references.value.has(String(item.id))))
  const pendingAttachmentBytes = computed(() => {
    const b = draft.bindings
    let bytes = 0
    for (const group of [b.images, b.videos, b.saves]) {
      for (const file of Object.values(group)) bytes += fileBytes(file)
    }
    for (const mod of Object.values(b.mods)) if (mod.mode === 'file') bytes += fileBytes(mod.file)
    for (const bp of Object.values(b.blueprints)) {
      if (bp.mode === 'file') bytes += fileBytes(bp.file)
      else if (forumLimits.value.files.inlineBlueprintCountsQuota) bytes += codeBytes(bp.blueprintCode)
    }
    return bytes
  })
  // 封面状态随正文变动时复用已算好的附件字节，避免每次输入都重新编码多份蓝图。
  const pendingUploadBytes = computed(() => pendingAttachmentBytes.value + (coverState?.().bytes ?? coverJpegBytes(draft.coverJpeg)))
  const removedRemoteBytes = computed(() => {
    let bytes = 0
    const cover = draft.bindings.originalCover
    const action = coverState?.().coverAction ?? (draft.coverJpeg ? 'replace' : draft.coverAction)
    if (cover && (action === 'remove' || action === 'replace')) bytes += Math.max(0, cover.size ?? 0)
    for (const item of Object.values(draft.bindings.remote ?? {})) {
      if (references.value.has(String(item.id))) continue
      if (item.source === 'upload') bytes += Math.max(0, item.size ?? 0)
      else if (item.source === 'inline' && forumLimits.value.files.inlineBlueprintCountsQuota) {
        bytes += item.size || codeBytes(item.blueprintCode)
      }
    }
    return bytes
  })
  const quotaPreflight = computed(() => projectForumQuota(forumQuota.value, pendingUploadBytes.value, removedRemoteBytes.value))
  const thunderstoreCount = computed(() => kept.value.filter(item => item.source === 'thunderstore').length
    + Object.values(draft.bindings.mods).filter(item => item.mode === 'thunderstore').length)
  const resourceError = computed(() => {
    const b = draft.bindings
    const limits = forumLimits.value
    const rules = reply ? limits.reply : limits.post
    if (reply) {
      const rich = inspectForumRichMarkdown(draft.body)
      if (rich.embeds.length || rich.surveys.length) return '回复只支持行内图鉴引用，网页和收集表请插入主帖。'
      if (rich.codexRefs > limits.reply.maxCodexRefs) return limits.reply.maxCodexRefs
        ? '回复正文最多使用 ' + limits.reply.maxCodexRefs + ' 个图鉴引用。' : '当前服务器未开放图鉴引用。'
    }
    if (!reply && draft.bodyFormat !== "plain") {
      const richError = validatePostRichBindings(draft.body, b, limits.post)
      if (richError) return richError
    }
    for (const slot of references.value) {
      if (isTakenDownSlot(slot, b)) return '正文中包含已下架资源，请先移除。'
      if (!isSlotBound(slot, b)) return `正文中的资源 ${slot} 未绑定，请重新插入或移除。`
    }
    if (reply && kept.value.length) return '回复仅支持本地图片和蓝图。'
    for (const kind of forumResourceKinds) {
      const slots = Object.keys(b[forumBindingKeys[kind]])
      if (slots.some(slot => resourceKindForSlot(slot) !== kind)) return '附件槽位无效，请重新插入。'
      if (reply && slots.length && kind !== 'image' && kind !== 'blueprint') return '回复仅支持图片和蓝图。'
      if (draft.bodyFormat === 'plain' && slots.length && (kind === 'image' || kind === 'video')) return '纯文本帖子不能包含图片或视频。'
      if (!rules.unlimitedResources) {
        const count = slots.length + kept.value.filter(item => item.type === kind).length
        if (kind === 'image') {
          if (count > rules.maxImages) return `最多支持 ${rules.maxImages} 张图片。`
        } else if (count > 1 || slots.some(slot => slot !== kind)) return '当前服务器仅支持单份同类附件，请移除后重新插入。'
      }
    }
    for (const group of [b.images, b.videos, b.saves]) {
      if (Object.values(group).some(file => !file.path?.trim())) return '附件路径无效，请重新选择。'
    }
    for (const item of [...Object.values(b.blueprints), ...Object.values(b.mods)]) {
      if (item.mode === 'file' && !item.file?.path?.trim()) return '附件路径无效，请重新选择。'
    }
    if (thunderstoreCount.value > limits.post.maxThunderstoreMods) return `每篇帖子最多引用 ${limits.post.maxThunderstoreMods} 个 Thunderstore 模组（包含保留项）。`
    const q = quotaPreflight.value
    if (q.exceeded) return `预计超出论坛配额 ${formatForumByteLimit(q.projectedBytes - q.limitBytes)}（预计 ${formatForumByteLimit(q.projectedBytes)} / ${formatForumByteLimit(q.limitBytes)}），请移除附件或清理旧帖。`
    return ''
  })
  return {quotaPreflight, pendingUploadBytes, removedRemoteBytes, thunderstoreCount, resourceError}
}
