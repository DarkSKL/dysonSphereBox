import {computed, onScopeDispose, ref, shallowRef, watch} from 'vue'
import {parseModerationFeedback, type ModerationFeedback} from '../../utils/moderation-feedback'

import {accountSessionKey, verifiedAccountSession} from '../../services/system/account'
import {FeedbackError, prepareImages, releaseLocalPreviews, selectImages, stageDroppedImages, stageImageFiles} from '../../services/community/feedback'
import {commitFeedback} from '../../services/community/feedback-repository'
import {
  countFeedbackEmojis, feedbackImageUrl, feedbackPreview, type DraftFeedbackImage, type DroppedImageInput,
  type Entry, type ReplyTarget, type SelectedImage, type StarDetail, type StarWrite,
} from '../../types/feedback'
import {formatForumEmojiToken, type ForumEmojiItem} from '../../utils/forum/forum-emojis'

export type EditorMode = 'publish' | 'edit' | 'supplement' | 'comment'
interface Editor {mode: EditorMode; starId: string}
interface Draft {body: string; showName: boolean}
interface Attempt {requestId: string; bodyVersion: string; fingerprint: string}

const emptyDraft: Draft = {body: '', showName: false}

function normalizedFeedbackText(value: string): string {
  return value.replace(/\r\n?/g, '\n')
}

function draftKey(editor: Editor): string {
  return editor.mode + ':' + editor.starId
}

// 追评仅要求本人、已通过且未撤回，正文是否锁定只影响编辑。
export function canSupplement(detail?: StarDetail | null): boolean {
  return !!detail?.owned && !detail.withdrawn && detail.original.reviewState === 'approved'
}

// =============== 草稿提交与恢复 ===============
// 说明：草稿和请求号按写入语义与星分开。网络结果未知时沿用原请求 ID 和正文版本。
export function useFeedbackEditor(
  onSaved: (mode: EditorMode, result: StarWrite | undefined, body: string) => void,
  onConflict: (reason: string, starId: string) => void,
) {
  const editor = shallowRef<Editor | null>(null)
  const draft = shallowRef<Draft>(emptyDraft)
  const images = shallowRef<DraftFeedbackImage[]>([])
  const imageBusy = ref(false)
  const replyTo = shallowRef<ReplyTarget | null>(null)
  const error = ref('')
  const moderationFeedback = ref<ModerationFeedback | null>(null)
  const saving = ref(false)
  const drafts = new Map<string, Draft>()
  const attempts = new Map<string, Attempt>()
  let generation = 0

  const commenting = computed(() => editor.value?.mode === 'comment')
  const limit = computed(() => commenting.value ? 300 : 1000)
  const imageLimit = computed(() => commenting.value ? 2 : 4)
  const remainingImages = computed(() => imageLimit.value - images.value.length)
  const emojiLimit = computed(() => commenting.value ? 8 : 16)
  const emojiCount = computed(() => countFeedbackEmojis(draft.value.body))
  const length = computed(() => [...normalizedFeedbackText(draft.value.body)].length)
  const valid = computed(() => {
    if (!editor.value || imageBusy.value || remainingImages.value < 0 || emojiCount.value > emojiLimit.value ||
      length.value > limit.value || replyTo.value?.unavailable) return false
    return !!draft.value.body.trim() || ((commenting.value || editor.value.mode === 'supplement') && images.value.length > 0)
  })

  function update(next: Draft): void {
    if (!editor.value || saving.value) return
    draft.value = next
    drafts.set(draftKey(editor.value), next)
  }

  function open(mode: EditorMode, detail?: StarDetail): void {
    if (saving.value) return
    if (mode !== 'publish' && (!detail || detail.withdrawn)) return
    if (mode === 'edit' && (!detail?.owned || !detail.canEdit)) return
    if (mode === 'supplement' && !canSupplement(detail)) return
    if (mode === 'comment' && detail?.original.reviewState !== 'approved') return
    const next = {mode, starId: mode === 'publish' ? '' : detail?.starId ?? ''}
    if (editor.value && draftKey(editor.value) === draftKey(next)) return
    close()
    editor.value = next
    draft.value = drafts.get(draftKey(next)) ?? (mode === 'edit' && detail
      ? {body: detail.original.body, showName: false}
      : emptyDraft)
    if (mode === 'edit' && detail) {
      const session = verifiedAccountSession.value?.generation ?? ''
      images.value = (detail.original.images ?? []).map(image => ({
        ...image, kind: 'existing', previewUrl: feedbackImageUrl(image.id, session),
      }))
    }
  }

  function close(discard = false): void {
    if (discard && editor.value) {
      drafts.delete(draftKey(editor.value))
      attempts.delete(draftKey(editor.value))
    }
    void releaseLocalPreviews(images.value.flatMap(image => image.kind === 'local' ? [image.previewToken] : []))
    images.value = []
    imageBusy.value = false
    replyTo.value = null
    editor.value = null
    draft.value = emptyDraft
    error.value = ''
    moderationFeedback.value = null
  }

  // =============== 回复与表情 ===============
  // 同星内切换回复对象保留当前留言草稿，避免将引用对象带入追评。
  function openReply(detail: StarDetail, entry: Entry): void {
    if (saving.value || detail.withdrawn || detail.original.reviewState !== 'approved' ||
      entry.kind === 'star' || entry.reviewState !== 'approved') return
    open('comment', detail)
    replyTo.value = {
      id: entry.id, kind: entry.kind, unavailable: false,
      displayName: entry.kind === 'official' ? '开发组' : entry.displayName || (entry.isAuthor ? '楼主' : '玩家'),
      preview: feedbackPreview(entry.body) || (entry.images?.length ? '[图片]' : ''),
    }
    error.value = ''
  }

  function clearReplyTo(): void {
    if (saving.value) return
    replyTo.value = null
    error.value = ''
  }

  // 选区遵循 textarea 的 UTF-16 偏移量，字符额度按 Unicode 码点计算。返回值用于恢复光标。
  function insertEmoji(emoji: ForumEmojiItem | string, start = draft.value.body.length, end = start): number | null {
    const token = formatForumEmojiToken(typeof emoji === 'string' ? emoji : emoji.key)
    if (!editor.value || saving.value || !token) return null
    const body = draft.value.body.slice(0, start) + token + draft.value.body.slice(end)
    if (countFeedbackEmojis(body) > emojiLimit.value || [...normalizedFeedbackText(body)].length > limit.value) {
      error.value = '表情数量或正文字数已达上限。'
      return null
    }
    update({...draft.value, body})
    error.value = ''
    return start + token.length
  }

  // =============== 本机附件 ===============
  // 选择器关闭前可能已切换编辑器，旧结果只回收令牌，不能写进下一份草稿。
  async function appendImages(read: (remaining: number) => Promise<SelectedImage[]>): Promise<void> {
    const target = editor.value
    if (!target || saving.value || imageBusy.value) return
    if (remainingImages.value <= 0) {
      error.value = `最多添加 ${imageLimit.value} 张图片。`
      return
    }
    imageBusy.value = true
    error.value = ''
    try {
      const files = await read(remainingImages.value)
      if (target !== editor.value || files.length > remainingImages.value) {
        void releaseLocalPreviews(files.map(file => file.previewToken))
        return
      }
      images.value = [...images.value, ...files.map(file => ({...file, kind: 'local' as const}))]
    } catch (failure) {
      if (target === editor.value) error.value = failure instanceof Error ? failure.message : '读取图片失败。'
    } finally {
      if (target === editor.value) imageBusy.value = false
    }
  }

  const chooseImages = (): Promise<void> => appendImages(selectImages)
  const addImagePaths = (paths: string[]): Promise<void> => appendImages(count => prepareImages(paths, count))
  const addImageFiles = (files: readonly File[]): Promise<void> => appendImages(count => stageImageFiles(files, count))
  const addDroppedImages = (items: DroppedImageInput[]): Promise<void> => appendImages(count => stageDroppedImages(items, count))

  function removeImage(index: number): void {
    const image = images.value[index]
    if (!image || saving.value) return
    images.value = images.value.filter((_, i) => i !== index)
    if (image.kind === 'local') void releaseLocalPreviews([image.previewToken])
    error.value = ''
  }

  function transferToSupplement(detail: StarDetail): void {
    if (saving.value || !canSupplement(detail) || editor.value?.starId !== detail.starId || editor.value.mode !== 'edit') return
    const body = draft.value.body
    // 主动转为追评时将新增本地图的所有权移交给新草稿，已发布附件仍归原文。
    const local = images.value.filter(image => image.kind === 'local')
    images.value = []
    close(true)
    open('supplement', detail)
    images.value = local
    update({body, showName: false})
  }

  // =============== 幂等写入 ===============
  // 网络失败后仅完全相同的正文、署名、引用和有序附件复用原请求号。
  async function submit(detail?: StarDetail): Promise<void> {
    const target = editor.value
    if (!target || saving.value || !valid.value || (target.starId && target.starId !== detail?.starId)) return
    if (detail?.withdrawn || (target.mode === 'edit' && (!detail?.owned || !detail.canEdit)) ||
      (target.mode === 'supplement' && !canSupplement(detail)) ||
      (target.mode === 'comment' && detail?.original.reviewState !== 'approved')) return
    const scope = generation
    const key = draftKey(target)
    const body = normalizedFeedbackText(draft.value.body)
    const showName = draft.value.showName
    const replyToId = target.mode === 'comment' ? replyTo.value?.id : undefined
    const keepImageIds = images.value.flatMap(image => image.kind === 'existing' ? [image.id] : [])
    const imagePaths = images.value.flatMap(image => image.kind === 'local' ? [image.path] : [])
    const fingerprint = JSON.stringify([body, showName, replyToId, keepImageIds, imagePaths])
    let attempt = attempts.get(key)
    if (!attempt || attempt.fingerprint !== fingerprint) {
      attempt = {requestId: crypto.randomUUID(), fingerprint, bodyVersion: detail?.original.bodyVersion ?? ''}
      attempts.set(key, attempt)
    }
    const {requestId, bodyVersion} = attempt
    saving.value = true
    error.value = ''
    moderationFeedback.value = null
    try {
      let result: StarWrite | undefined
      switch (target.mode) {
        case 'publish':
          result = await commitFeedback('Publish', {requestId, body, showName, imagePaths})
          break
        case 'edit':
          result = await commitFeedback('Edit', {requestId, body, starId: target.starId, bodyVersion, keepImageIds, imagePaths})
          break
        default:
          await commitFeedback('Reply', {requestId, body, starId: target.starId, bodyVersion, kind: target.mode, replyToId, imagePaths})
      }
      if (scope !== generation) return
      close(true)
      onSaved(target.mode, result, body)
    } catch (failure) {
      if (scope !== generation) return
      moderationFeedback.value = parseModerationFeedback(failure)
      error.value = failure instanceof Error ? failure.message : '提交失败，草稿已保留。'
      if (failure instanceof FeedbackError) {
        if (['invalidInput', 'versionChanged', 'editLocked', 'requestConflict', 'unavailable'].includes(failure.reason)) attempts.delete(key)
        if (replyToId && failure.reason === 'unavailable' && replyTo.value) {
          replyTo.value = {...replyTo.value, unavailable: true, preview: '该内容已不可见'}
          error.value = '回复目标已不可见，请清除引用后重试。'
          onConflict('replyUnavailable', target.starId)
        } else {
          onConflict(failure.reason, target.starId)
        }
      }
    } finally {
      if (scope === generation) saving.value = false
    }
  }

  function reset(): void {
    generation++
    moderationFeedback.value = null
    saving.value = false
    close()
    drafts.clear()
    attempts.clear()
  }

  watch(accountSessionKey, reset, {flush: 'sync'})
  onScopeDispose(reset)

  return {
    editor, draft, error, moderationFeedback, saving, limit, length, valid, open, close, update, submit, transferToSupplement,
    images, imageBusy, imageLimit, remainingImages, chooseImages, addImagePaths, addImageFiles, addDroppedImages, removeImage,
    replyTo, openReply, clearReplyTo, emojiCount, emojiLimit, insertEmoji,
  }
}
