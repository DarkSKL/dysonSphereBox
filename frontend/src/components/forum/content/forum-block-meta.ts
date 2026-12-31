// =============== 内联网页与收集表展示文案 ===============
// 说明：插入面板、编辑器节点和正文卡片共享相同的域名与选项标签，不依赖游戏图鉴。

/** 从合法 HTTPS 网址提取域名用于外链安全卡展示。 */
export function extractEmbedHostname(rawUrl: string): string {
  try {
    return new URL(rawUrl).hostname.toLowerCase()
  } catch {
    return ''
  }
}

/** 将内联页面宽度模式格式化为可读中文标签。 */
export function formatEmbedWidthModeLabel(mode: 'full' | 'compact' | 'ratio16x9'): string {
  if (mode === 'compact') return '居中紧凑 75%'
  if (mode === 'ratio16x9') return '16:9 比例'
  return '铺满正文'
}

/** 将收集表题型格式化为可读中文标签。 */
export function formatSurveyQuestionTypeLabel(type: 'single' | 'multi' | 'numeric', maxChoices = 1): string {
  if (type === 'numeric') return '数值分档'
  if (type === 'multi') return maxChoices > 0 ? `多选·最多 ${maxChoices} 项` : '多选·不限'
  return '单选分类'
}

/** 将收集表图表类型格式化为可读中文标签。 */
export function formatSurveyChartLabel(chart: 'pie' | 'line' | 'bar'): string {
  if (chart === 'line') return '折线图'
  if (chart === 'bar') return '分类柱状图'
  return '饼图'
}
