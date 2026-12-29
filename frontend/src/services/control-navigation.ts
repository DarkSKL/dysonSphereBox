import {ref} from 'vue'

// =============== 主控入口返回目标 ===============
// 说明：记录本次运行中主控是否已打开会话页，供侧边栏主控入口决定返回会话页还是首页。
// 使用：主控首页与会话页同步打开状态，布局层读取状态解析导航目标。
// 边界：仅保存在当前渲染进程内存中，应用重启后默认回到主控首页。
export const CONTROL_HOME_PATH = '/dysonSphere/control'
export const CONTROL_CHAT_PATH = '/dysonSphere/control/chat'
export const GAME_ASSISTANT_PATH = '/dysonSphere/control/game-assistant'
export const controlAssistantMode = ref<'tool' | 'game'>('tool')
export const controlSessionOpen = ref(false)

/** 更新主控会话页打开状态；离开主控工作区时保持原值，便于再次进入时恢复会话。 */
export function setControlSessionOpen(open: boolean): void {
  controlSessionOpen.value = open
}

/** 记录最近使用的助手入口，切换工作区时保留当前模式。 */
export function setControlAssistantMode(mode: 'tool' | 'game'): void {
  controlAssistantMode.value = mode
}
