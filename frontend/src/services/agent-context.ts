import {control} from './agent-control'

// =============== 主窗上下文管理契约 ===============
// 仅传槽引用和不透明标识。文件对话框、授权与预览内容全部由宿主管理。
export const contextService = control
export type ContextSettings = Awaited<ReturnType<typeof control.GetContextSettings>>
export type ContextEntry = Awaited<ReturnType<typeof control.GetContextEntry>>
export type TransferResult = Awaited<ReturnType<typeof control.TransferContextEntries>>
export type TransferRequest = Parameters<typeof control.TransferContextEntries>[0]
export type ContextPatch = Record<string, boolean | number | ContextSettings['modelSlot']>

// 临时工作区按前台偏好白名单显示和提交。学习、长期存储和未知字段一律不转发。
export const temporaryOptions = new Set([
  'workingMemory', 'autoManage', 'agentManage', 'sharedContext', 'perception', 'dynamicTools',
  'skillSelection', 'historySearch', 'localRecall', 'compression', 'adaptiveBudget', 'diagnostics',
])
export function safePreferencePatch(patch: ContextPatch) {
  const keys = Object.keys(patch)
  return keys.length > 0 && keys.every(id => temporaryOptions.has(id) && typeof patch[id] === 'boolean')
}

// 仅展示已知错误，避免把文件路径、模型或身份信息带入通知。
const errors = {
  ACCOUNT_PENDING: '账号服务暂不可用，正在等待身份验证',
  ACCOUNT_PASSWORD_REQUIRED: '请先完成账号密码修改，再回来读取设置',
  CONTEXT_INITIALIZING: '上下文插件正在初始化，请稍后刷新',
  PLUGIN_UNAVAILABLE: '上下文插件暂不可用，请刷新插件目录',
  STORE_ERROR: '无法读写本地存储，请检查存储状态后重试',
  SETTINGS_INVALID: '设置内容损坏或版本不兼容，已停止写入以保护原配置',
  MODEL_UNAVAILABLE: '学习模型已失效，请重新选择',
  LIMIT: '超出本地存储或文件限制',
  REVISION_CONFLICT: '数据已更新，请核对最新版本后重新操作',
  NOT_AVAILABLE: '来源已失效或当前无权访问',
  INVALID_ARGUMENT: '请检查输入内容和配置范围',
  BUSY: '设置正在变更，请稍后刷新',
  BUDGET_EXCEEDED: '今日额度不足',
  TIMEOUT: '操作超时，请刷新并核实结果',
  CANCELED: '已取消',
}
// 只解析宿主约定的状态码，原始异常可能包含本地路径或连接信息。
export function contextCode(error: unknown) {
  return (Object.keys(errors) as (keyof typeof errors)[]).find(key => String(error).includes(key))
}
export function contextError(error: unknown) {
  const code = contextCode(error)
  return code ? errors[code] : '无法确认操作结果，请刷新后核对'
}
