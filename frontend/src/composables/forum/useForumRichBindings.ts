import type {
  ForumDraftBindings, ForumEmbedDraft, ForumMyPostDetail, ForumPostLimits, ForumPostSurvey,
  ForumPublishEmbedInput, ForumPublishSurveyInput, ForumSurveyDraft, ForumUpdateSurveyInput,
} from '../../types/forum'
import {inspectForumRichMarkdown, validateForumEmbedUrl} from '../../utils/forum/forum-markdown'

// =============== 富交互绑定的加载、校验与提交 ===============
// 编辑保留数字 ID；只有本地槽位进入新增载荷，收集表设置按原始快照计算增量。
export function restorePostRichBindings(bindings: ForumDraftBindings, detail: ForumMyPostDetail): void {
  bindings.remoteEmbeds = Object.fromEntries((detail.embeds ?? []).map(item => [String(item.id), item]))
  bindings.remoteSurveys = Object.fromEntries((detail.surveys ?? []).map(item => [String(item.id), item]))
  bindings.takenDownRichBlocks = detail.bodyBlocks?.filter(block =>
    (block.type === 'embed' || block.type === 'survey') && block.state === 'takenDown')
}

function equalOptions(left: ForumSurveyDraft['options'], right: ForumSurveyDraft['options']): boolean {
  return left.length === right.length && left.every((item, index) =>
    item.key === right[index].key && item.label.trim() === right[index].label)
}

/** 比较实际变化，确保 false、零选择上限和 null 日期进入更新载荷。 */
export function diffForumSurvey(original: ForumPostSurvey, draft: ForumUpdateSurveyInput): ForumUpdateSurveyInput {
  const update: ForumUpdateSurveyInput = {id: original.id}
  if (draft.title !== undefined && draft.title.trim() !== original.title) update.title = draft.title
  if (draft.description !== undefined && draft.description.trim() !== original.description) update.description = draft.description
  if (draft.defaultChart !== undefined && draft.defaultChart !== original.defaultChart) update.defaultChart = draft.defaultChart
  if (draft.allowChange !== undefined && draft.allowChange !== original.allowChange) update.allowChange = draft.allowChange
  if (draft.resultVisibility !== undefined && draft.resultVisibility !== original.resultVisibility) update.resultVisibility = draft.resultVisibility
  if (draft.state !== undefined && draft.state !== original.state) update.state = draft.state
  if (draft.questionType !== undefined && draft.questionType !== original.questionType) update.questionType = draft.questionType
  if (draft.maxChoices !== undefined && draft.maxChoices !== original.maxChoices) update.maxChoices = draft.maxChoices
  if (draft.options !== undefined && !equalOptions(draft.options, original.options)) update.options = draft.options.map(item => ({...item}))
  if (draft.deadline !== undefined) {
    const next = draft.deadline || null
    const previous = original.deadline || null
    if (next !== previous && (next === null || previous === null || Date.parse(next) !== Date.parse(previous))) update.deadline = next
  }
  return update
}

/** 设置一个保留收集表的草稿增量；撤销编辑时可用原值还原字段。 */
export function stageForumSurveyUpdate(bindings: ForumDraftBindings, update: ForumUpdateSurveyInput): boolean {
  const original = bindings.remoteSurveys[String(update.id)]
  if (!original || original.state === 'takenDown') return false
  const previous = bindings.surveyUpdates.find(row => row.id === update.id)
  const diff = diffForumSurvey(original, {...previous, ...update})
  if (surveyStructureLocked(original, diff)) return false
  bindings.surveyUpdates = bindings.surveyUpdates.filter(row => row.id !== update.id)
  if (Object.keys(diff).length > 1) bindings.surveyUpdates.push(diff)
  return true
}

function surveyStructureLocked(original: ForumPostSurvey, update: ForumUpdateSurveyInput): boolean {
  return original.responseCount > 0 && (update.questionType !== undefined || update.maxChoices !== undefined || update.options !== undefined)
}

export function buildPostRichAttachments(body: string, bindings: ForumDraftBindings): {
  embeds: ForumPublishEmbedInput[]
  surveys: ForumPublishSurveyInput[]
  surveyUpdates: ForumUpdateSurveyInput[]
} {
  const refs = inspectForumRichMarkdown(body)
  const surveys = new Set(refs.surveys)
  return {
    embeds: [...new Set(refs.embeds)].flatMap(slot => bindings.embeds[slot] ? [{...bindings.embeds[slot], slot}] : []),
    surveys: [...surveys].flatMap(slot => bindings.surveys[slot] ? [{...bindings.surveys[slot], slot, deadline: bindings.surveys[slot].deadline || undefined}] : []),
    surveyUpdates: bindings.surveyUpdates.flatMap(update => {
      const slot = String(update.id)
      const original = bindings.remoteSurveys[slot]
      if (!original || !surveys.has(slot)) return []
      const diff = diffForumSurvey(original, update)
      return Object.keys(diff).length > 1 ? [diff] : []
    }),
  }
}

function validText(value: string, max: number): boolean {
  return Array.from(value).length <= max && !value.includes(String.fromCharCode(0))
}

export function validateForumEmbedDraft(item: ForumEmbedDraft): string {
  if (!validateForumEmbedUrl(item.url)) return '内联网页须使用有效的公网 HTTPS 地址。'
  if (!validText(item.title, 120) || !['full', 'compact', 'ratio16x9'].includes(item.widthMode)
    || !Number.isInteger(item.height) || item.height < 240 || item.height > 1200) {
    return '请检查内联网页的标题、宽度模式和高度。'
  }
  return ''
}

export function validateForumSurveyDraft(item: ForumSurveyDraft): string {
  if (!item.title.trim() || !validText(item.title, 120) || !validText(item.description, 500)) return '请检查收集表标题与说明。'
  const maxChoices = item.maxChoices
  switch (item.questionType) {
    case 'single':
    case 'numeric':
      if (maxChoices !== 1) return '单选或数值分档只能选一项。'
      break
    case 'multi':
      if (maxChoices !== 0 && (!Number.isInteger(maxChoices) || maxChoices < 2 || maxChoices > item.options.length)) {
        return '多选上限须为 0（不限）或介于 2 与选项数量之间。'
      }
      break
    default:
      return '请选择有效的收集表题型。'
  }
  const keys = new Set<string>()
  if (item.options.length < 2 || item.options.length > 20 || item.options.some(option => {
    if (!/^[a-zA-Z0-9_-]{1,32}$/.test(option.key) || keys.has(option.key) || !option.label.trim() || !validText(option.label, 60)) return true
    keys.add(option.key)
    return false
  })) return '收集表须有 2 至 20 个有效选项，且选项键不能重复。'
  if (!['pie', 'line', 'bar'].includes(item.defaultChart) || !['always', 'afterSubmit'].includes(item.resultVisibility)) {
    return '请检查收集表图表与结果可见性。'
  }
  if (item.deadline && (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(item.deadline) || !Number.isFinite(Date.parse(item.deadline)))) {
    return '收集表截止时间须包含时区。'
  }
  return ''
}

/** 与现有附件和配额检查并列，验证保留块、各类上限和新配置。 */
export function validatePostRichBindings(body: string, bindings: ForumDraftBindings, limits: ForumPostLimits): string {
  const refs = inspectForumRichMarkdown(body)
  if (refs.invalidBlocks) return "内联网页和收集表的标记须在正文顶层独占一行。"
  if (refs.codexRefs > limits.maxCodexRefs) return limits.maxCodexRefs
    ? '帖子正文最多使用 ' + limits.maxCodexRefs + ' 个图鉴引用。' : '当前服务器未开放图鉴引用。'
  const embeds = new Set(refs.embeds)
  const surveys = new Set(refs.surveys)
  if (embeds.size > limits.maxEmbeds) return limits.maxEmbeds
    ? '每篇帖子最多放置 ' + limits.maxEmbeds + ' 个内联网页。' : '当前服务器未开放内联网页。'
  if (surveys.size > limits.maxSurveys) return limits.maxSurveys
    ? '每篇帖子最多放置 ' + limits.maxSurveys + ' 份收集表。' : '当前服务器未开放收集表。'
  for (const slot of embeds) {
    const item = bindings.embeds[slot] ?? bindings.remoteEmbeds[slot]
    if (!item && bindings.takenDownRichBlocks?.some(block => block.type === "embed" && String(block.embedId) === slot)) continue
    if (!item) return '正文中的内联网页 ' + slot + ' 未绑定或已下架。'
    const error = validateForumEmbedDraft(item)
    if (error) return error
  }
  for (const slot of surveys) {
    const item = bindings.surveys[slot]
    if (item) {
      const error = validateForumSurveyDraft(item)
      if (error) return error
      continue
    }
    const original = bindings.remoteSurveys[slot]
    if (!original && bindings.takenDownRichBlocks?.some(block => block.type === "survey" && String(block.surveyId) === slot)) continue
    if (!original) return '正文中的收集表 ' + slot + ' 未绑定或已下架。'
    const update = bindings.surveyUpdates.find(row => String(row.id) === slot)
    if (update) {
      const diff = diffForumSurvey(original, update)
      if (surveyStructureLocked(original, diff)) return '收集表已有答案，无法修改题型、选项或选择数量。'
      const error = validateForumSurveyDraft({...original, ...diff})
      if (error) return error
    }
  }
  return ''
}
