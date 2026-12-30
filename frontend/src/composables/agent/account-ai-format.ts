// =============== 账号 AI 额度与模型展示格式化 ===============
// 说明：统一维护 Token 紧凑/精确计数、计费倍率标签、额度包来源、流水类型与到期时间展示。
// 使用：由模型选择器、账号额度弹层、模型管理摘要与站内信礼包卡片复用。
// 边界：纯格式化函数，不持有状态、不发起网络或 Wails 调用。

import type {AccountAILedgerItem} from '../../services/agent'

/** 余额偏低柔和提醒阈值（单位：Token）。 */
export const LOW_QUOTA_THRESHOLD = 20_000

const multiplierEPS = 0.001

// normalizeMultiplier 将倍率规整为正数，缺省或非法值按 1x 处理。
function normalizeMultiplier(value?: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return 1
  return value
}

// formatMultiplierValue 去除末尾多余零（如 1.0 -> 1、1.50 -> 1.5、2.25 -> 2.25）。
function formatMultiplierValue(value: number): string {
  const fixed = value.toFixed(2).replace(/\.?0+$/, '')
  return fixed || '1'
}

// hasCustomMultiplier 判断模型输入或输出倍率是否偏离标准 1x。
export function hasCustomMultiplier(inputMultiplier?: number, outputMultiplier?: number): boolean {
  const input = normalizeMultiplier(inputMultiplier)
  const output = normalizeMultiplier(outputMultiplier)
  return Math.abs(input - 1) > multiplierEPS || Math.abs(output - 1) > multiplierEPS
}

// formatMultiplierLabel 生成紧凑倍率文案；标准 1x 返回空串以保持界面克制。
export function formatMultiplierLabel(inputMultiplier?: number, outputMultiplier?: number): string {
  if (!hasCustomMultiplier(inputMultiplier, outputMultiplier)) return ''
  const input = normalizeMultiplier(inputMultiplier)
  const output = normalizeMultiplier(outputMultiplier)
  if (Math.abs(input - output) <= multiplierEPS) {
    return `${formatMultiplierValue(input)}x`
  }
  return `入 ${formatMultiplierValue(input)}x / 出 ${formatMultiplierValue(output)}x`
}

// formatMultiplierTooltip 生成悬浮说明，明确告知输入与输出 Token 的计费倍率。
export function formatMultiplierTooltip(inputMultiplier?: number, outputMultiplier?: number): string {
  const input = normalizeMultiplier(inputMultiplier)
  const output = normalizeMultiplier(outputMultiplier)
  return `输入倍率 ${formatMultiplierValue(input)}x · 输出倍率 ${formatMultiplierValue(output)}x`
}

// formatTokenCompact 将 Token 数量转换为中文紧凑展示（如 58.2 万、120 万、880 万、8,400）。
export function formatTokenCompact(tokens: number): string {
  if (!Number.isFinite(tokens)) return '0'
  const sign = tokens < 0 ? '-' : ''
  const abs = Math.abs(Math.trunc(tokens))
  const trimDecimalZeros = (raw: string): string => raw.replace(/(\.\d*?[1-9])0+$|\.0+$/, '$1')
  if (abs >= 100_000_000) {
    const val = trimDecimalZeros((abs / 100_000_000).toFixed(abs >= 1_000_000_000 ? 1 : 2))
    return `${sign}${val} 亿`
  }
  if (abs >= 10_000) {
    const val = abs >= 1_000_000
      ? String(Math.round(abs / 10_000))
      : trimDecimalZeros((abs / 10_000).toFixed(1))
    return `${sign}${val} 万`
  }
  return `${sign}${abs.toLocaleString('zh-CN')}`
}

// formatTokenExact 返回千分位精确整数，供悬浮提示、礼包主数值与流水核对。
export function formatTokenExact(tokens: number): string {
  if (!Number.isFinite(tokens)) return '0'
  return Math.trunc(tokens).toLocaleString('zh-CN')
}

// formatSignedTokens 返回带正负号的精确变动值（如 +500,000 / -1,280）。
export function formatSignedTokens(delta: number): string {
  if (!Number.isFinite(delta) || delta === 0) return '0'
  const prefix = delta > 0 ? '+' : '-'
  return `${prefix}${formatTokenExact(Math.abs(delta))}`
}

// formatGrantSourceLabel 映射额度包来源类型。
export function formatGrantSourceLabel(sourceType: string): string {
  switch (sourceType) {
    case 'starter':
      return '体验包'
    case 'sponsor_level':
      return '赞助赠礼'
    case 'sponsor_order':
      return '赞助同步'
    case 'ops_gift':
      return '运营礼包'
    case 'admin_adjust':
      return '官方发放'
    default:
      return '额度包'
  }
}

// formatGrantTitle 清洗并渲染额度包标题，兼容历史数据中未展开的 {{giftTokens}} 占位符。
export function formatGrantTitle(title: string, totalTokens?: number): string {
  const cleaned = (title || '').trim()
  if (!cleaned) return '账号 AI 额度包'
  if (!cleaned.includes('{{giftTokens}}')) return cleaned
  const replacement = typeof totalTokens === 'number' && Number.isFinite(totalTokens) && totalTokens > 0
    ? formatTokenCompact(totalTokens)
    : ''
  return cleaned.replaceAll('{{giftTokens}}', replacement).replace(/\s{2,}/g, ' ').trim()
}

// formatGrantStatusLabel 映射额度包状态标签。
export function formatGrantStatusLabel(status: string): string {
  switch (status) {
    case 'active':
      return '生效中'
    case 'exhausted':
      return '已用完'
    case 'expired':
      return '已过期'
    case 'revoked':
      return '已作废'
    default:
      return status || '未知'
  }
}

// formatLedgerTitle 为流水项生成自然简洁的中文主标题。
export function formatLedgerTitle(item: AccountAILedgerItem): string {
  if (item.remark?.trim()) return item.remark.trim()
  switch (item.changeType) {
    case 'consume':
      return item.modelCode ? `对话消耗 · ${item.modelCode}` : '对话消耗'
    case 'grant':
      if (item.refType === 'starter') return '新手体验额度包入账'
      if (item.refType === 'sponsor_level') return '赞助会员额度包入账'
      if (item.refType === 'sponsor_order') return '赞助同步额度入账'
      if (item.refType === 'ops_gift') return '官方礼包额度入账'
      return '额度包入账'
    case 'revoke':
      return '额度包作废回收'
    case 'admin_adjust':
      return '官方额度调整'
    default:
      return '额度变动'
  }
}

// formatShortDate 将 ISO 时间格式化为 YYYY-MM-DD；空值或非法值返回空串。
export function formatShortDate(value: string | null | undefined): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return ''
  return date.toLocaleDateString('zh-CN', {year: 'numeric', month: '2-digit', day: '2-digit'})
}

// formatShortDateTime 将 ISO 时间格式化为 YYYY-MM-DD HH:mm。
export function formatShortDateTime(value: string | null | undefined): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return ''
  return date.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

// formatValidityDays 格式化礼包或额度包有效天数说明。
export function formatValidityDays(days: number): string {
  if (!Number.isFinite(days) || days <= 0) return '永久有效'
  return `有效期 ${Math.trunc(days)} 天`
}
