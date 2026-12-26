import {computed, onScopeDispose, shallowRef, watch} from 'vue'
import type {ForumPostDraftModel} from '../../types/forum-editor'
import {accountSessionKey} from '../../services/system/account'
import {buildForumMediaUrl} from '../../services/forum/forum'
import {
  blueprintSourceKey, coverJpegBytes, generateForumBlueprintCover,
  type ForumBlueprintCover, type ForumCoverBlueprint,
} from '../../services/forum/forum-auto-cover'
import type {ForumCategory, ForumMyPostDetail, ForumResolvedCoverState} from '../../types/forum'
import {extractReferencedResourceSlots, resourceKindForSlot} from '../../utils/forum/forum-markdown'
import {inferAutoCoverPreset, useForumPresetUrl} from './useForumCoverPresets'

// =============== 编辑原封面与手动操作 ===============
// 只记录用户的选择。正文首图、自动预设及生成的 JPEG 全部从当前资源派生，不能锁死下一次自动匹配。
export function resetForumPostCover(draft: ForumPostDraftModel, detail?: ForumMyPostDetail): void {
  const source = detail?.coverMode || detail?.coverSource
  draft.editingOriginalCoverId = source === 'firstImage' ? 0 : detail?.coverResourceId ?? 0
  draft.editingOriginalCoverPreset = draft.editingOriginalCoverId || source === 'auto' || source === 'auto-preset'
    ? '' : detail?.coverPreset ?? ''
  draft.autoBlueprintCoverTheme = 'dark'
  draft.coverJpeg = ''
  draft.coverPreset = draft.editingOriginalCoverPreset
  draft.coverAction = 'keep'
}

export function changeForumPostCover(draft: ForumPostDraftModel, choice: {jpeg?: string; preset?: string}): void {
  draft.coverJpeg = choice.jpeg || ''
  draft.coverPreset = choice.jpeg ? '' : choice.preset || ''
  if (draft.coverJpeg || draft.coverPreset) {
    draft.coverAction = draft.coverPreset && draft.coverPreset === draft.editingOriginalCoverPreset ? 'keep' : 'replace'
  } else {
    draft.coverAction = draft.editingOriginalCoverId || draft.editingOriginalCoverPreset ? 'remove' : 'keep'
  }
}

// =============== 正文首图与首份蓝图 ===============
function resolveBodyCover(draft: ForumPostDraftModel) {
  const bindings = draft.bindings
  const kinds: string[] = []
  let blueprint: ForumCoverBlueprint | undefined
  let imageUrl: string | undefined
  const slots = draft.bodyFormat === 'plain'
    ? draft.plainKeepResources.map(item => String(item.id))
    : extractReferencedResourceSlots(draft.body)
  for (const slot of new Set(slots)) {
    if (bindings.takenDown?.[slot]) continue
    const remote = bindings.remote?.[slot]
    const kind = remote?.type ?? resourceKindForSlot(slot)
    if (!kind) continue
    if (kind === 'image') {
      const url = remote ? buildForumMediaUrl(remote.id) : bindings.images[slot]?.previewUrl
      if (url) {
        imageUrl = url
        break
      }
    } else if (kind === 'blueprint' && !blueprint) {
      const local = bindings.blueprints[slot]
      if (remote) blueprint = {kind: 'remote', resource: remote}
      else if (local?.mode === 'inline') blueprint = {kind: 'inline', code: local.blueprintCode ?? ''}
      else if (local?.file) blueprint = {kind: 'file', file: local.file}
    }
    kinds.push(kind)
  }
  return {kinds, imageUrl, blueprint}
}

/** 广场与创作台统一派生封面、预览和提交动作；异步成图只允许写回当前会话的同一来源和主题。 */
export function useForumPostCover(draft: ForumPostDraftModel, categories: () => readonly ForumCategory[]) {
  const presetUrl = useForumPresetUrl()
  const originalUpload = computed(() => draft.editingOriginalCoverId > 0 && draft.coverAction === 'keep')
  const body = computed(() => resolveBodyCover(draft))
  const automatic = computed(() => !draft.coverJpeg && !draft.coverPreset && !originalUpload.value)
  const source = computed(() => automatic.value && !draft.loadingEditDetail && !body.value.imageUrl ? body.value.blueprint : undefined)
  const sourceKey = computed(() => source.value ? blueprintSourceKey(source.value) : '')
  const fallback = computed(() => {
    const category = categories().find(item => item.id === draft.categoryId) ?? draft.editingOriginalCategory
    return inferAutoCoverPreset(body.value.kinds, category?.code)
  })
  const generated = shallowRef<ForumBlueprintCover | null>(null)
  const generating = shallowRef(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  let generation = 0

  async function renderNow(): Promise<boolean> {
    clearTimeout(timer)
    const item = source.value
    if (!item || !generating.value) return true
    const current = generation
    const result = await generateForumBlueprintCover(item, draft.autoBlueprintCoverTheme)
    if (current !== generation) return false
    generated.value = result
    generating.value = false
    return true
  }

  // 只在首份蓝图、手选状态、图纸主题或会话变化后重排任务，正文其他编辑不影响已完成的封面。
  watch([sourceKey, () => draft.autoBlueprintCoverTheme, accountSessionKey], () => {
    clearTimeout(timer)
    generation++
    generated.value = null
    generating.value = Boolean(source.value)
    if (generating.value) timer = setTimeout(() => { void renderNow() }, 280)
  }, {immediate: true, flush: 'sync'})

  onScopeDispose(() => {
    generation++
    clearTimeout(timer)
  })

  const resolvedCoverState = computed<ForumResolvedCoverState>(() => {
    const theme = draft.autoBlueprintCoverTheme
    const base = {
      theme, generating: false, bytes: 0, presetId: '',
      coverAction: draft.coverAction === 'remove' ? 'remove' as const : 'keep' as const,
    }
    if (draft.coverJpeg) {
      return {...base, mode: 'manual-upload', previewUrl: 'data:image/jpeg;base64,' + draft.coverJpeg,
        bytes: coverJpegBytes(draft.coverJpeg), coverAction: 'replace', coverJpeg: draft.coverJpeg}
    }
    if (draft.coverPreset) {
      const keep = draft.coverPreset === draft.editingOriginalCoverPreset
      return {...base, mode: 'manual-preset', presetId: draft.coverPreset, previewUrl: presetUrl(draft.coverPreset),
        coverAction: keep ? 'keep' : 'replace', coverPreset: keep ? undefined : draft.coverPreset}
    }
    if (originalUpload.value) return {...base, mode: 'manual-upload', previewUrl: buildForumMediaUrl(draft.editingOriginalCoverId)}
    if (body.value.imageUrl) return {...base, mode: 'auto-first-image', previewUrl: body.value.imageUrl}
    const image = generated.value
    if (source.value && (image || generating.value)) {
      return {...base, mode: 'auto-blueprint', generating: generating.value,
        previewUrl: image ? 'data:image/jpeg;base64,' + image.jpeg : presetUrl(fallback.value),
        coverAction: image ? 'replace' : base.coverAction, coverJpeg: image?.jpeg, bytes: image?.bytes ?? 0}
    }
    return {...base, mode: 'auto-preset', presetId: fallback.value, previewUrl: presetUrl(fallback.value)}
  })

  /** 用户在防抖期点击提交时立即成图。保留请求边界，确保重置、切号和组件卸载不会误发。 */
  async function prepareCoverForSubmit(): Promise<boolean> {
    const session = accountSessionKey.value
    const requestId = draft.requestId
    draft.submitting = true
    try {
      const current = await renderNow()
      return current && session === accountSessionKey.value && requestId === draft.requestId
    } finally {
      if (requestId === draft.requestId) draft.submitting = false
    }
  }

  return {resolvedCoverState, prepareCoverForSubmit}
}
