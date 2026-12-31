import type {ContextEntry} from './agent-context'

// =============== 诊断字段投影 ===============
// 只读受控计量字段。历史记录可能缺列、缺供应商回执或只有截断摘要，禁止回显未知数据。
const groups = {
  '系统提示': '提示字节', '检索证据': '证据字节', '推理内容': '推理字节',
  '用户消息': '用户字节', '工具交互': '交互字节', '其他消息': '其他字节',
}
const labels: Record<string, string> = {transport: '连接中断', provider: '模型服务拒绝', protocol: '响应解析失败'}

function read(body: string) {
  if (!body || body.length > 8192) return
  try {
    const data: unknown = JSON.parse(body)
    if (data && typeof data === 'object' && !Array.isArray(data)) return data as Record<string,unknown>
  } catch {
    // 旧摘要可能在 JSON 边界前截断。展开详情时使用完整正文重新解析。
  }
}
function number(data: Record<string,unknown>, name: string) {
  const n = data[name]
  if (typeof n === 'number' && Number.isSafeInteger(n) && n >= 0) return n
}
const format = new Intl.NumberFormat('zh-CN')
export const amount = (n?: number) => n === undefined ? '未知' : format.format(n)

// projectUsage 职责：缓存已含在总输入中。只有同一响应给出可靠计数时才计算差值。
export function projectUsage(body: string) {
  const record = read(body)
  if (!record || !['轮次', '输入', '请求字节', '输出'].some(key => Object.hasOwn(record, key))) return
  const value = (key: string) => number(record, key)
  const input = value('输入')
  const reported = value('缓存')
  const cached = reported !== undefined && (input === undefined || reported <= input) ? reported : undefined
  const uncached = input !== undefined && cached !== undefined ? input - cached : undefined
  const error = record['失败类别']
  const split = Object.entries(groups).map(([label, name]) => ({label, bytes: value(name)}))
  return {
    round: value('轮次'), input, cached, uncached, output: value('输出'),
    request: value('请求字节') || undefined, messages: value('历史字节') || undefined, tools: value('工具字节'),
    candidates: value('候选'), chosen: value('已选'), dropped: value('淘汰'),
    duration: value('耗时毫秒'), selection: value('选择毫秒'),
    reason: typeof error === 'string' && error ? (Object.hasOwn(labels, error) ? labels[error] : '其他错误') : '',
    split, hasSplit: split.some(item => item.bytes !== undefined),
  }
}

// diagnosticTitle 仅把摘要中的计数与时间投影为标题，不把原始 JSON 或供应商参数显示在列表。
export function diagnosticTitle(item: ContextEntry) {
  const usage = projectUsage(item.summary)
  if (!usage) return '请求用量详情'
  const round = usage.round === undefined ? '请求' : '第 ' + amount(usage.round) + ' 轮'
  return round + ' · 输入 ' + amount(usage.input) + (usage.input === undefined ? '' : ' Token')
}
