// =============== 模型服务厂商预设 ===============
// 说明：集中维护 OpenAI 兼容厂商的展示名称与默认 Base URL，供设置页和模型列表缓存共用。
// 使用：设置页切换厂商时回填默认地址，后端仍以用户提交的 Base URL 为准。
// 边界：仅包含 OpenAI 兼容 /chat/completions 与 /models 协议，不承载密钥或业务请求。
export interface AgentProviderPreset {
  readonly id: string
  readonly label: string
  readonly baseUrl: string
  readonly hint: string
}

// 内置连接只供主控选择，真实地址及授权由后端固定。
export const accountProviderId = 'dsbox-account'
export const accountModel = 'DysonSphereBox AI'
export const dshProviderId = 'dsh-account'
export const customProviderId = 'custom'

export const agentProviderPresets: readonly AgentProviderPreset[] = [
  {id: 'openai', label: 'OpenAI', baseUrl: 'https://api.openai.com/v1', hint: 'OpenAI 官方 OpenAI 兼容接口'},
  {id: 'deepseek', label: 'DeepSeek', baseUrl: 'https://api.deepseek.com/v1', hint: 'DeepSeek 开放平台'},
  {id: 'dashscope', label: '通义千问', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', hint: '阿里云百炼 OpenAI 兼容模式'},
  {id: 'zhipu', label: '智谱 GLM', baseUrl: 'https://open.bigmodel.cn/api/paas/v4', hint: '智谱开放平台'},
  {id: 'moonshot', label: 'Kimi', baseUrl: 'https://api.moonshot.cn/v1', hint: 'Moonshot AI 开放平台'},
  {id: 'siliconflow', label: '硅基流动', baseUrl: 'https://api.siliconflow.cn/v1', hint: 'SiliconFlow 模型服务'},
  {id: 'openrouter', label: 'OpenRouter', baseUrl: 'https://openrouter.ai/api/v1', hint: 'OpenRouter 聚合接口'},
  {id: 'volces', label: '火山方舟', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3', hint: '火山引擎方舟服务'},
  {id: customProviderId, label: '自定义 API', baseUrl: '', hint: '手动填写任意 OpenAI 兼容服务地址'},
]

// findAgentProvider 按标识查找厂商预设。
// 使用：设置页恢复历史配置或解析未知厂商标识；边界：未命中时回退到自定义 API 预设，避免界面缺失选项。
export function findAgentProvider(id: string): AgentProviderPreset {
  const normalized = id.trim().toLowerCase()
  if (normalized === dshProviderId) {
    return {id: dshProviderId, label: 'DeepSeek Harness', baseUrl: 'https://api.deepseek.com/anthropic', hint: 'DeepSeek 账号官方通道'}
  }
  return agentProviderPresets.find(item => item.id === normalized)
    ?? agentProviderPresets[agentProviderPresets.length - 1]
}

// normalizeProviderId 清理厂商标识并回退默认值。
// 使用：前端设置表单与模型缓存键计算；边界：空值统一按自定义 API 处理。
export function normalizeProviderId(id: string | undefined): string {
  const normalized = id?.trim().toLowerCase() ?? ''
  return normalized || customProviderId
}
