import {onActivated, onBeforeUnmount, watch} from 'vue'
import {releaseForumLocalPreviews} from '../../services/forum/forum'
import type {ForumDraftBindings, ForumEmbedDraft, ForumResourceType, ForumSurveyDraft} from '../../types/forum'
import {extractReferencedResourceSlots, forumBindingKeys, forumResourceKinds, inspectForumRichMarkdown, nextEmbedSlot, nextSlotsForKind, nextSurveySlot, resourceKindForSlot} from '../../utils/forum/forum-markdown'
import {forumLimits} from './useForumLimits'
import {validateForumEmbedDraft, validateForumSurveyDraft} from './useForumRichBindings'
import {createEmptyBindings, previewTokens} from './useForumDraftResources'

// =============== 正文与本地附件实时同步逻辑 ===============
// 说明：确保正文文本是附件存在性的唯一事实来源——一旦某项本地附件（图片/视频/蓝图/模组/存档）
//       不再出现在正文 [[resource:...]] 标记中，即刻从响应式 bindings 中移除，消除“未插入正文”滞留附件与阻塞报错。
// 使用：由发帖工作台（forum-post-editor-view.vue）、回复编辑器（forum-editor.vue）以及草稿存取/提交入口（useForumState.ts）共用。
// 边界：不删除远端 bindings.remote / bindings.takenDown 元数据；编辑器会话内提供轻量撤销暂存，
//       以便用户误删后按 Ctrl+Z 立即恢复绑定，切草稿、重置或卸载时自动释放所有未复用预览令牌。

type LocalResource<K extends ForumResourceType> = ForumDraftBindings[typeof forumBindingKeys[K]][string]

export interface UseForumBindingSyncOptions {
  readonly getBody: () => string
  readonly getBindings: () => ForumDraftBindings
  readonly enabled: () => boolean
  readonly allowPostOnlyResources: boolean
  // 回复编辑器可独立启用蓝图，旧调用方沿用原来的发帖资源开关。
  readonly allowBlueprint?: boolean
  readonly getResetKey?: () => string
}

// 以同一组键遍历撤销栈和活跃资源，保持编号与旧单槽一致。
function allowedKinds(post: boolean, blueprint: boolean): ForumResourceType[] {
  return forumResourceKinds.filter(kind => kind === 'image' || (kind === 'blueprint' ? blueprint : post))
}

export function pruneUnreferencedLocalBindings(
  body: string,
  bindings: ForumDraftBindings,
  allowPostOnlyResources: boolean,
  allowBlueprint = allowPostOnlyResources,
): string[] {
  const referenced = new Set(extractReferencedResourceSlots(body || ''))
  const before = previewTokens(bindings)
  for (const kind of allowedKinds(allowPostOnlyResources, allowBlueprint)) {
    const group = bindings[forumBindingKeys[kind]]
    for (const slot of Object.keys(group)) if (!referenced.has(slot)) delete group[slot]
  }
  if (allowPostOnlyResources) {
    const refs = inspectForumRichMarkdown(body)
    syncRichGroup(bindings.embeds, new Set(refs.embeds))
    syncRichGroup(bindings.surveys, new Set(refs.surveys))
    bindings.surveyUpdates = bindings.surveyUpdates.filter(update => refs.surveys.includes(String(update.id)))
  }
  const active = new Set(previewTokens(bindings))
  return before.filter(token => !active.has(token))
}

/** 清理未在正文引用的本地附件并异步释放其受控预览令牌。 */
export function pruneAndReleaseUnreferencedBindings(
  body: string,
  bindings: ForumDraftBindings,
  allowPostOnlyResources: boolean,
  allowBlueprint = allowPostOnlyResources,
): void {
  const tokens = pruneUnreferencedLocalBindings(body, bindings, allowPostOnlyResources, allowBlueprint)
  if (tokens.length > 0) {
    void releaseForumLocalPreviews(tokens)
  }
}

/** 按正文引用暂存和恢复配置；保存草稿时省略暂存组即可清除孤立绑定。 */
function syncRichGroup<T>(active: Record<string, T>, references: ReadonlySet<string>, stash?: Record<string, T>): void {
  if (stash) {
    for (const slot of references) {
      if (!active[slot] && stash[slot]) {
        active[slot] = stash[slot]
        delete stash[slot]
      }
    }
  }
  for (const slot of Object.keys(active)) {
    if (references.has(slot)) continue
    if (stash) stash[slot] = active[slot]
    delete active[slot]
  }
}

export function useForumBindingSync(options: UseForumBindingSyncOptions) {
  const allowBlueprint = options.allowBlueprint ?? options.allowPostOnlyResources
  const kinds = allowedKinds(options.allowPostOnlyResources, allowBlueprint)
  let stash = createEmptyBindings()

  function releaseTokensIfUnused(tokens: string[]): void {
    if (!tokens.length) return
    const active = new Set([...previewTokens(options.getBindings()), ...previewTokens(stash)])
    const stale = tokens.filter(token => !active.has(token))
    if (stale.length) void releaseForumLocalPreviews(stale)
  }

  function discardStashedSlot(slot: string): void {
    const kind = resourceKindForSlot(slot)
    if (!kind) return
    const group = stash[forumBindingKeys[kind]]
    const item = group[slot]
    delete group[slot]
    const token = item && ('mode' in item ? item.file?.previewToken : item.previewToken)
    if (token) releaseTokensIfUnused([token])
  }

  function clearStash(): void {
    const tokens = previewTokens(stash)
    stash = createEmptyBindings()
    releaseTokensIfUnused(tokens)
  }

  /** 新版只为当前批次分配编号，旧版保留图片空位和无编号单槽。 */
  function allocateSlots(kind: ForumResourceType, count: number, unlimited: boolean, maxImages: number): string[] {
    const bindings = options.getBindings()
    const key = forumBindingKeys[kind]
    if (unlimited) return nextSlotsForKind(kind, bindings, options.getBody(), count, Object.keys(stash[key]))
    if (kind !== 'image') return bindings[key][kind] ? [] : [kind]
    const free = Array.from({length: maxImages}, (_, i) => 'image' + (i + 1)).filter(slot => !bindings.images[slot])
    return free.sort((a, b) => Number(Boolean(stash.images[a])) - Number(Boolean(stash.images[b]))).slice(0, count)
  }

  /** 弹窗既可提交单项也可提交整批。旧服务端没有空位时保留已有附件。 */
  function appendResources<K extends ForumResourceType>(kind: K, input: LocalResource<K> | LocalResource<K>[]): string[] {
    if (!options.enabled() || !kinds.includes(kind)) return []
    const group = options.getBindings()[forumBindingKeys[kind]]
    const items = Array.isArray(input) ? input : [input]
    const rules = options.allowPostOnlyResources ? forumLimits.value.post : forumLimits.value.reply
    const slots = allocateSlots(kind, items.length, rules.unlimitedResources, rules.maxImages)
    if (slots.length !== items.length) return []
    slots.forEach((slot, i) => {
      discardStashedSlot(slot)
      Object.assign(group, {[slot]: items[i]})
    })
    return slots
  }

  function stashAndRemoveBinding(slot: string): void {
    const kind = resourceKindForSlot(slot)
    if (!kind || !kinds.includes(kind)) return
    const key = forumBindingKeys[kind]
    const group = options.getBindings()[key]
    if (!group[slot]) return
    discardStashedSlot(slot)
    Object.assign(stash[key], {[slot]: group[slot]})
    delete group[slot]
  }

  /** 分配新槽位并同步插入节点，插入失败时撤回暂时绑定。 */
  function appendEmbed(input: ForumEmbedDraft, insert: (slot: string) => boolean, replaceSlot?: string): boolean {
    const limits = forumLimits.value.post
    if (!options.enabled() || !options.allowPostOnlyResources || validateForumEmbedDraft(input)) return false
    const body = options.getBody()
    const references = new Set(inspectForumRichMarkdown(body).embeds)
    if (replaceSlot && !references.delete(replaceSlot)) return false
    if (references.size >= limits.maxEmbeds) return false
    const bindings = options.getBindings()
    const slot = nextEmbedSlot(bindings, body, Object.keys(stash.embeds))
    if (!slot) return false
    bindings.embeds[slot] = {...input}
    if (insert(slot)) return true
    delete bindings.embeds[slot]
    return false
  }

  function appendSurvey(input: ForumSurveyDraft, insert: (slot: string) => boolean): boolean {
    const limits = forumLimits.value.post
    if (!options.enabled() || !options.allowPostOnlyResources || validateForumSurveyDraft(input)) return false
    const body = options.getBody()
    if (new Set(inspectForumRichMarkdown(body).surveys).size >= limits.maxSurveys) return false
    const bindings = options.getBindings()
    const slot = nextSurveySlot(bindings, body, Object.keys(stash.surveys))
    if (!slot) return false
    bindings.surveys[slot] = {...input, options: input.options.map(item => ({...item}))}
    if (insert(slot)) return true
    delete bindings.surveys[slot]
    return false
  }

  // 同一个槽位可在正文出现多次，仅当最后一处引用消失时才暂存。
  function syncBindingsWithBody(): void {
    if (!options.enabled()) return
    const bindings = options.getBindings()
    const referenced = new Set(extractReferencedResourceSlots(options.getBody() || ''))
    if (options.allowPostOnlyResources) {
      const refs = inspectForumRichMarkdown(options.getBody())
      const surveys = new Set(refs.surveys)
      syncRichGroup(bindings.embeds, new Set(refs.embeds), stash.embeds)
      syncRichGroup(bindings.surveys, surveys, stash.surveys)
      const restored = stash.surveyUpdates.filter(update => surveys.has(String(update.id)))
      const removed = bindings.surveyUpdates.filter(update => !surveys.has(String(update.id)))
      if (restored.length || removed.length) {
        const keep = bindings.surveyUpdates.filter(update => surveys.has(String(update.id)))
        bindings.surveyUpdates = [...keep, ...restored.filter(update => !keep.some(row => row.id === update.id))]
        stash.surveyUpdates = [...stash.surveyUpdates.filter(update => !surveys.has(String(update.id))), ...removed]
      }
    }
    for (const kind of kinds) {
      const key = forumBindingKeys[kind]
      for (const slot of Object.keys(stash[key])) {
        if (!referenced.has(slot) || bindings[key][slot]) continue
        Object.assign(bindings[key], {[slot]: stash[key][slot]})
        delete stash[key][slot]
      }
      for (const slot of Object.keys(bindings[key])) {
        if (!referenced.has(slot)) stashAndRemoveBinding(slot)
      }
    }
  }

  // 在同步正文之前清空上一个草稿的暂存，防止同名槽位跨草稿恢复。
  if (options.getResetKey) watch(options.getResetKey, clearStash, {flush: 'sync'})

  watch(
    () => [options.getBody(), options.enabled()] as const,
    ([, enabled]) => {
      if (enabled) syncBindingsWithBody()
    },
    {immediate: true},
  )

  onActivated(() => {
    if (options.enabled()) syncBindingsWithBody()
  })

  onBeforeUnmount(() => {
    clearStash()
  })

  return {
    syncBindingsWithBody,
    stashAndRemoveBinding,
    discardStashedSlot,
    appendResources,
    appendEmbed,
    appendSurvey,
    clearStash,
  }
}
