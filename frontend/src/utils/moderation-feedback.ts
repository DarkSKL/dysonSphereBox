// =============== 审核错误与作者反馈 ===============
// 说明：统一处理 Wails 拒绝值、服务包装错误和 WebSocket 房名校验。

export type ModerationRejectKind = 'quality' | 'violation' | ''
export type ModerationErrorCode = 'MODERATION_PRECHECK_FAILED' | 'MODERATION_KEYWORD_BLOCKED'

export interface ModerationFeedback {
  readonly errorCode: ModerationErrorCode
  readonly reason: string
  readonly suggestions: readonly string[]
  readonly fields: readonly string[]
}

export interface AuthorReviewFeedback {
  readonly rejectKind?: ModerationRejectKind
  readonly suggestions?: readonly string[]
  readonly issueTags?: readonly string[]
}

export function readModerationStrings(value: unknown): readonly string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string' && item.trim() !== '') : []
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return value !== null && typeof value === 'object' ? value as Record<string, unknown> : undefined
}

function asText(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

// Wails 以 JSON 字符串拒绝 Promise，领域桥接可把解析结果保存在 moderation 中。
export function parseModerationFeedback(error: unknown, fallbackCode?: ModerationErrorCode): ModerationFeedback | null {
  let outer = asRecord(error)
  const raw = typeof error === 'string' ? error : asText(outer?.message)
  if (raw.trim().startsWith('{')) {
    try {
      outer = asRecord(JSON.parse(raw)) ?? outer
    } catch {
      // 普通异常保留领域原有的提示逻辑。
    }
  }
  const data = asRecord(outer?.moderation) ?? asRecord(outer?.data) ?? outer
  if (!data) return null
  const errorCode = data.errorCode ?? fallbackCode
  if (errorCode !== 'MODERATION_PRECHECK_FAILED' && errorCode !== 'MODERATION_KEYWORD_BLOCKED') return null
  const suggestions = readModerationStrings(data.suggestions)
  const reason = asText(data.reason) || asText(outer?.message) || asText(outer?.msg)
  if (!data.errorCode && !reason && suggestions.length === 0) return null
  return {errorCode, reason, suggestions, fields: readModerationStrings(data.fields)}
}

// 历史响应可以省略作者反馈。通过态由调用处按业务状态清空。
export function readAuthorReviewFeedback(value?: {rejectKind?: unknown; suggestions?: unknown; issueTags?: unknown} | null): {
  readonly rejectKind: ModerationRejectKind | undefined
  readonly suggestions: readonly string[]
  readonly issueTags: readonly string[]
} {
  const kind = value?.rejectKind
  return {
    rejectKind: kind === 'quality' || kind === 'violation' || kind === '' ? kind : undefined,
    suggestions: readModerationStrings(value?.suggestions),
    issueTags: readModerationStrings(value?.issueTags),
  }
}

export const MODERATION_ISSUE_TAG_LABELS: Readonly<Record<string, string>> = {
  blank_test: '空白/测试内容',
  missing_description: '缺少说明',
  off_topic: '与分区不符',
  ad_spam: '广告引流',
  ad: '广告引流',
  abuse: '辱骂或人身攻击',
  impersonation: '冒充身份',
  nsfw: '不适宜内容',
}

export function moderationIssueTagLabel(tag: string): string {
  return Object.hasOwn(MODERATION_ISSUE_TAG_LABELS, tag) ? MODERATION_ISSUE_TAG_LABELS[tag] : tag
}

// =============== 发布前置阈值 ===============
// 说明：服务端可热配置每项阈值，包含 0。仅缺失或非法项回退到出厂值。

export const DEFAULT_FORUM_PRECHECK = {postTitleMinChars: 2, postBodyMinChars: 10, postBodyWithResourceMinChars: 5}
export const DEFAULT_MARKET_PRECHECK = {titleMinChars: 2, summaryMinChars: 10, descriptionMinChars: 20, changelogMinCharsOnUpdate: 5}
export const DEFAULT_FEEDBACK_PRECHECK = {starMinChars: 6, starWithImageMinChars: 2}

export function resolveModerationThresholds<K extends string>(
  defaults: Readonly<Record<K, number>>,
  supplied?: Partial<Record<K, number | null>> | null,
): Record<K, number> {
  const result: Record<K, number> = {...defaults}
  for (const key of Object.keys(defaults) as K[]) {
    const value = supplied?.[key]
    if (typeof value === 'number' && Number.isSafeInteger(value) && value >= 0) result[key] = value
  }
  return result
}

// 与服务端按 Unicode 码点计数的口径一致，连续的内部空白和标点只计一个分隔字符。
export function countEffectiveChars(value: string): number {
  const visible = value
    .replace(/\[\[(?:(?:emoji|resource|style):[^\]\r\n]*|\/style)\]\]/g, '')
    .replace(/^[ \t]*:::(?:columns(?:\[\d{2}:\d{2}\])?|column)?[ \t]*\r?$/gm, '')
    .replace(/!?\[([^\]\n]*)\]\([^\n)]*\)/g, '$1')
    .replace(/[*_~`#>|]/g, '')
    .replace(/[\p{Cc}\p{Cf}]/gu, '')
    .replace(/^[\p{White_Space}\p{P}]+|[\p{White_Space}\p{P}]+$/gu, '')
    .replace(/[\p{White_Space}\p{P}]+/gu, ' ')
  return Array.from(visible).length
}

type PrecheckIssue = {fields: readonly string[]; suggestion: string}

function precheckResult(issues: readonly (PrecheckIssue | null)[]): ModerationFeedback | null {
  const failures = issues.filter((issue): issue is PrecheckIssue => issue !== null)
  if (!failures.length) return null
  const suggestions = failures.map(issue => issue.suggestion)
  return {
    errorCode: 'MODERATION_PRECHECK_FAILED',
    reason: '发布前请先补充必要信息：' + suggestions.join('，'),
    suggestions,
    fields: failures.flatMap(issue => issue.fields),
  }
}

function checkMinimum(value: string, minChars: number, field: string, label: string): PrecheckIssue | null {
  return countEffectiveChars(value) >= minChars ? null : {fields: [field], suggestion: `${label}至少填写 ${minChars} 个有效字符`}
}

export function checkForumPostPrecheck(
  input: {title: string; body: string; hasResource: boolean},
  precheck?: Partial<typeof DEFAULT_FORUM_PRECHECK> | null,
): ModerationFeedback | null {
  const limits = resolveModerationThresholds(DEFAULT_FORUM_PRECHECK, precheck)
  return precheckResult([
    checkMinimum(input.title, limits.postTitleMinChars, 'title', '标题'),
    checkMinimum(input.body, input.hasResource ? limits.postBodyWithResourceMinChars : limits.postBodyMinChars, 'body', '正文'),
  ])
}

export function checkMarketPrecheck(
  input: {title: string; summary: string; description: string; changelog: string; newVersion: boolean},
  precheck?: Partial<typeof DEFAULT_MARKET_PRECHECK> | null,
): ModerationFeedback | null {
  const limits = resolveModerationThresholds(DEFAULT_MARKET_PRECHECK, precheck)
  const summary = checkMinimum(input.summary, limits.summaryMinChars, 'summary', '简介')
  const description = checkMinimum(input.description, limits.descriptionMinChars, 'description', '详细说明')
  return precheckResult([
    checkMinimum(input.title, limits.titleMinChars, 'title', '标题'),
    summary && description ? {
      fields: ['summary', 'description'],
      suggestion: `填写至少 ${limits.summaryMinChars} 字的资源简介，或至少 ${limits.descriptionMinChars} 字的详细使用说明`,
    } : null,
    input.newVersion ? checkMinimum(input.changelog, limits.changelogMinCharsOnUpdate, 'changelog', '更新说明') : null,
  ])
}

export function checkFeedbackStarPrecheck(
  body: string,
  hasImage: boolean,
  precheck?: Partial<typeof DEFAULT_FEEDBACK_PRECHECK> | null,
): ModerationFeedback | null {
  const limits = resolveModerationThresholds(DEFAULT_FEEDBACK_PRECHECK, precheck)
  return precheckResult([checkMinimum(body, hasImage ? limits.starWithImageMinChars : limits.starMinChars, 'body', '反馈正文')])
}
