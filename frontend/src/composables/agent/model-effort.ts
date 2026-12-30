// =============== 模型思考等级 ===============
// 说明：只为已知模型提供预设，未知兼容接口由用户明确选择是否发送 reasoning_effort。
const labels = new Map(Object.entries({
  default: '默认', none: '关闭', off: '关闭', minimal: '最低', low: '低', medium: '中', high: '高', xhigh: '极高', max: '最高',
}))

export function effortLabel(value?: string): string {
  return labels.get(value ?? '') ?? ''
}

// 动态档位保留服务返回的名称，默认选项注明当前模型的默认等级。
export function modelEffortLabel(value: string, defaultEffort?: string): string {
  if (value === 'default' && defaultEffort) return `默认（${effortLabel(defaultEffort) || defaultEffort}）`
  return effortLabel(value) || value
}

export function effortOptions(provider: string, model: string): string[] | null {
  if (provider === 'deepseek' && /^deepseek-(flash|v4-(flash|pro))$/.test(model)) {
    return ['default', 'none', 'low', 'high', 'max']
  }
  if (provider === 'openai') {
    const id = model.replace(/-\d{4}-\d{2}-\d{2}$/, '')
    if (/^gpt-5\.[245](-mini|-nano)?$/.test(id)) return ['default', 'none', 'low', 'medium', 'high', 'xhigh']
    if (id === 'gpt-5.1') return ['default', 'none', 'low', 'medium', 'high']
    if (/^gpt-5(-mini|-nano)?$/.test(id)) return ['default', 'minimal', 'low', 'medium', 'high']
    if (/^(o1|o3|o3-mini|o4-mini)$/.test(id)) return ['default', 'low', 'medium', 'high']
    if (/^gpt-(4o|4\.1|3\.5-turbo)(-|$)/.test(id)) return []
  }
  return null
}
