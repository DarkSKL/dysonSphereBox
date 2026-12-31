// =============== 公告列表与详情元信息 ===============
// 说明：统一直达详情和历史公告的类型名称，两个入口保留各自的日期显示习惯。
export function kindLabel(kind: string): string {
  return kind === 'promotion' ? '推广' : kind === 'announcement' ? '公告' : '通知'
}

type AnnouncementTime = string | null | undefined

/** 空值与无法解析的日期都使用同一占位，不能将空时间解释为时间戳零。 */
function validDate(value: AnnouncementTime): Date | undefined {
  if (!value) return undefined
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? undefined : date
}

/** 历史列表和历史详情沿用系统本地格式。 */
export function formatHistoryTime(value: AnnouncementTime): string {
  return validDate(value)?.toLocaleString() ?? '时间未知'
}

/** 按 ID 直达详情固定使用中文 24 小时制。 */
export function formatDirectTime(value: AnnouncementTime): string {
  return validDate(value)?.toLocaleString('zh-CN', {hour12: false}) ?? '时间未知'
}
