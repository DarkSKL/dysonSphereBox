import {computed, onBeforeUnmount, onDeactivated, onMounted, ref, watch, type Ref} from 'vue'
import {accountSessionKey, accountUser} from '../../services/system/account'
import {serverEffectiveAddress} from '../../services/system/server'
import type {MarketAttachmentHints, MarketDraft, MarketDraftSummary, PublishMeta} from '../../types/market'

// =============== 本机创作草稿 ===============
// 说明：每台服务器、每个已验证账号各保存一个新建草稿。只存文本、表单选项和附件名称。
// 边界：本机路径和预览令牌只在当前编辑实例有效，恢复时要求重新选择，绝不从存储直接授权磁盘读取。
const storageRevision = ref(0)
interface SavedDraft {
  savedAt: string
  coverPreset?: string
  meta: PublishMeta
  attachments: MarketAttachmentHints
}

interface StoredDraftResult {
  value?: SavedDraft
  corrupted: boolean
}

function attachmentHints(form: MarketDraft): MarketAttachmentHints {
  const missing = form.missingAttachments
  const images = form.descriptionImages.flatMap(image => image.kind === 'local'
    ? [{slot: image.slot, name: image.name}] : [])
  for (const hint of missing?.images ?? []) {
    if (!images.some(image => image.slot === hint.slot) && form.meta.description.includes(`[[resource:${hint.slot}]]`)) images.push(hint)
  }
  return {
    fileName: form.meta.source === 'upload' ? (form.file?.name || missing?.fileName || '') : '',
    coverName: form.coverPreset ? '' : form.cover?.name || missing?.coverName || '',
    images,
  }
}

/** 工作台预填的版本号不构成草稿，清空最后一个预设时用同一规则判断是否仍有正文或附件。 */
function hasOtherContent(meta: PublishMeta, attachments: MarketAttachmentHints): boolean {
  return Boolean(meta.title || meta.summary || meta.description || meta.changelog || meta.gameVersion || meta.blueprintCode ||
    meta.categoryId || meta.tags.length || meta.modCategoryIds.length || attachments.fileName || attachments.coverName ||
    attachments.images.length)
}

function readStored(key: string): StoredDraftResult {
  if (!key) return {corrupted: false}
  let raw: string | null
  try {
    raw = localStorage.getItem(key)
  } catch {
    return {corrupted: false}
  }
  if (!raw) return {corrupted: false}
  const clearCorrupted = (): StoredDraftResult => {
    try { localStorage.removeItem(key) } catch { /* 存储不可用时无法清理，避免影响编辑流程 */ }
    return {corrupted: true}
  }
  try {
    const value: SavedDraft | null = JSON.parse(raw)
    if (!value || typeof value.savedAt !== 'string') return clearCorrupted()
    const {meta, attachments} = value
    if (!meta || !['mod', 'blueprint', 'save', 'mecha', 'shell'].includes(meta.resourceType) ||
      !['inline', 'upload'].includes(meta.source) ||
      ![meta.title, meta.description, meta.summary, meta.changelog, meta.versionLabel, meta.gameVersion,
        meta.blueprintCode, meta.requestId].every(v => typeof v === 'string') ||
      !Number.isSafeInteger(meta.categoryId) || !Array.isArray(meta.tags) || !meta.tags.every(tag => typeof tag === 'string') ||
      !Array.isArray(meta.modCategoryIds) || !meta.modCategoryIds.every(Number.isSafeInteger) ||
      !attachments || typeof attachments.fileName !== 'string' || typeof attachments.coverName !== 'string' ||
      !Array.isArray(attachments.images) || !attachments.images.every(item =>
        item && /^image[1-9]$/.test(item.slot) && typeof item.name === 'string')) return clearCorrupted()
    // 旧版没有预设字段。仅回填标识，不把预设当成需要在本机重新选择的附件。
    if (typeof value.coverPreset !== 'string') value.coverPreset = ''
    return {value, corrupted: false}
  } catch {
    return clearCorrupted()
  }
}

/** 只在新建表单发生变化后防抖保存，切换表单时先按原身份写完上一份草稿；disabled=true 时彻底隔离本机草稿读写（供引导示例使用）。 */
export function useMarketLocalDraft(
  draft: Ref<MarketDraft>,
  visible: Ref<boolean>,
  options?: {readonly disabled?: boolean},
) {
  const disabled = Boolean(options?.disabled)
  const storageKey = computed(() => {
    if (disabled) return ''
    const id = accountUser.value?.ID
    if (!accountSessionKey.value || !id) return ''
    return `dsbox.market.draft:${encodeURIComponent(serverEffectiveAddress.value)}:${id}`
  })
  const storageError = ref('')
  const stored = computed(() => {
    void storageRevision.value
    const result = readStored(storageKey.value)
    if (result.corrupted) storageError.value = '检测到已损坏的本地草稿，已自动清理。'
    return result.value
  })
  const savedDraftSummary = computed<MarketDraftSummary | null>(() => {
    const saved = stored.value
    if (!saved) return null
    return {title: saved.meta.title, resourceType: saved.meta.resourceType, savedAt: saved.savedAt,
      imageCount: saved.attachments.images.length, hasFile: !!saved.attachments.fileName, hasCover: Boolean(saved.coverPreset || saved.attachments.coverName)}
  })
  const hasSavedDraft = computed(() => savedDraftSummary.value !== null)
  const missingAttachments = computed<MarketAttachmentHints>(() => {
    const form = draft.value
    const hints = form.missingAttachments
    return {
      fileName: !form.file && form.meta.source === 'upload' ? hints?.fileName || '' : '',
      coverName: !form.cover && !form.coverPreset ? hints?.coverName || '' : '',
      images: (hints?.images ?? []).filter(hint => form.meta.description.includes(`[[resource:${hint.slot}]]`) &&
        !form.descriptionImages.some(image => image.kind === 'local' && image.slot === hint.slot)),
    }
  })
  const needsReattach = computed(() => {
    const {fileName, coverName, images} = missingAttachments.value
    return Boolean(fileName || coverName || images.length)
  })
  const restoreHint = computed(() => needsReattach.value ? '文字和设置已恢复，请重新附加本地文件或图片。' : '')
  let timer: number | undefined
  let pending: {key: string, form: MarketDraft} | undefined

  function cancel(): void {
    window.clearTimeout(timer)
    timer = undefined
    pending = undefined
  }
  function write(key: string, form: MarketDraft): boolean {
    if (!key || form.id !== 0) return false
    const {meta} = form
    const attachments = attachmentHints(form)
    const value: SavedDraft = {savedAt: new Date().toISOString(), meta, coverPreset: form.coverPreset, attachments}
    try {
      if (!form.coverPreset && !hasOtherContent(meta, attachments)) {
        // 仅清理本表单保存的纯预设草稿，保留其他标签尚未恢复的内容。
        const previous = readStored(key).value
        if (previous?.coverPreset && previous.meta.requestId === meta.requestId && !hasOtherContent(previous.meta, previous.attachments)) {
          localStorage.removeItem(key)
          storageRevision.value++
          storageError.value = ''
        }
        return false
      }
      localStorage.setItem(key, JSON.stringify(value))
      storageRevision.value++
      storageError.value = ''
      return true
    } catch {
      storageError.value = '本机暂存空间不足或不可用，草稿仍保留在编辑器中。'
      return false
    }
  }
  function flush(): void {
    const queued = pending
    cancel()
    if (queued) write(queued.key, queued.form)
  }
  function saveNow(): boolean {
    if (draft.value.id !== 0) return false
    cancel()
    return write(storageKey.value, draft.value)
  }
  function restoreDraft(): boolean {
    const value = stored.value
    if (!value || draft.value.id !== 0) return false
    cancel()
    draft.value = {
      id: 0, meta: {...value.meta, tags: [...value.meta.tags], modCategoryIds: [...value.meta.modCategoryIds]},
      file: null, cover: null, coverPreset: value.coverPreset ?? '', descriptionImages: [],
      missingAttachments: {...value.attachments, images: value.attachments.images.map(image => ({...image}))},
    }
    visible.value = true
    return true
  }
  function discardDraft(): void {
    if (!storageKey.value || draft.value.id !== 0) return
    cancel()
    try {
      localStorage.removeItem(storageKey.value)
      storageRevision.value++
      storageError.value = ''
    } catch { storageError.value = '本机草稿暂时无法清除。' }
  }
  function markSubmitted(): void {
    if (draft.value.id === 0) discardDraft()
  }
  watch(draft, (form, previous) => {
    if (form !== previous) { flush(); return }
    if (!visible.value || !storageKey.value || form.id !== 0) return
    cancel()
    pending = {key: storageKey.value, form}
    timer = window.setTimeout(flush, 500)
  }, {deep: true, flush: 'sync'})
  watch(visible, open => { if (!open) flush() }, {flush: 'sync'})
  watch(storageKey, () => { flush(); storageError.value = '' }, {flush: 'sync'})
  onDeactivated(flush)
  onMounted(() => window.addEventListener('pagehide', flush))
  onBeforeUnmount(() => {
    window.removeEventListener('pagehide', flush)
    flush()
  })
  return {savedDraftSummary, hasSavedDraft, storageError, needsReattach, missingAttachments, restoreHint,
    saveNow, restoreDraft, discardDraft, markSubmitted}
}

/** 供创作台总览等只读场景响应式读取当前账号/服务器的本机资源草稿摘要与丢弃能力。 */
export function useMarketLocalDraftSummary() {
  const storageKey = computed(() => {
    const id = accountUser.value?.ID
    if (!accountSessionKey.value || !id) return ''
    return `dsbox.market.draft:${encodeURIComponent(serverEffectiveAddress.value)}:${id}`
  })

  const savedDraftSummary = computed<MarketDraftSummary | null>(() => {
    void storageRevision.value
    const saved = readStored(storageKey.value).value
    if (!saved) return null
    return {
      title: saved.meta.title,
      resourceType: saved.meta.resourceType,
      savedAt: saved.savedAt,
      imageCount: saved.attachments.images.length,
      hasFile: !!saved.attachments.fileName,
      hasCover: Boolean(saved.coverPreset || saved.attachments.coverName),
    }
  })

  function discardSavedDraft(): boolean {
    if (!storageKey.value) return false
    try {
      localStorage.removeItem(storageKey.value)
      storageRevision.value++
      return true
    } catch {
      return false
    }
  }

  return {savedDraftSummary, discardSavedDraft}
}
