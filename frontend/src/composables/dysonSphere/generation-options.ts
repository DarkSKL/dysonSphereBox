import {reactive} from 'vue'

// =============== 生成调试选项 ===============
// 说明：检查面板切换调试模式，时间流侧栏切换差量采集。两个开关默认关闭，工作区在提交请求时读取。
// 边界：选项不进入生成签名，不主动触发生成。显式调试可以为已拒绝实时跟随的组合重新请求差量。
export const generationDebugOptions = reactive({debugMode: false, emitPreviewDeltas: false})

// =============== 实时跟随开关 ===============
// 说明：可视化组件随标签显隐与页面激活状态更新 active；所有工作区共享同一份跟随状态。
// 边界：收到 GEN_E_PROGRESS_PREVIEW 时，当前任务按普通模式重试一次。后续自动跟随与预览跳过该模式和密度组合。
export const algorithmFollow = reactive({active: false, unsupported: new Set<string>()})

/** 实时跟随不可用组合的键 */
export const algorithmFollowKey = (mode: number, density: string): string => `${mode}|${density}`
