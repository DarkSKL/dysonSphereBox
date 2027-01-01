import {ref} from 'vue'

// =============== 助手工作区导航状态 ===============
// 说明：记录本次运行中最近使用的助手工作区、两个助手会话页是否已打开会话，供侧边栏主控入口和助手切换器决定导航目标。
// 使用：首页与对话页同步打开状态，布局层与助手切换器读取状态解析导航目标。
// 边界：仅保存在当前渲染进程内存中，应用重启后默认回到主控首页。
export const CONTROL_HOME_PATH = '/dysonSphere/control'
export const CONTROL_CHAT_PATH = '/dysonSphere/control/chat'
export const CONTROL_GAME_PATH = '/dysonSphere/control/game'
export const CONTROL_GAME_CHAT_PATH = '/dysonSphere/control/game/chat'
export const gameWorkspaceOpen = ref(false)
export const controlSessionOpen = ref(false)
export const gameSessionOpen = ref(false)

/** 更新盒子助手会话页打开状态；离开主控工作区时保持原值，便于再次进入时恢复会话。 */
export function setControlSessionOpen(open: boolean): void {
  controlSessionOpen.value = open
}

/** 更新游戏助手会话页打开状态；离开主控工作区时保持原值，便于再次进入时恢复会话。 */
export function setGameSessionOpen(open: boolean): void {
  gameSessionOpen.value = open
}

/** 解析盒子助手入口目标：已打开会话时回到会话页，否则回到首页。 */
export function boxWorkspaceTarget(): string {
  return controlSessionOpen.value ? CONTROL_CHAT_PATH : CONTROL_HOME_PATH
}

/** 解析游戏助手入口目标：已打开会话时回到会话页，否则回到首页。 */
export function gameWorkspaceTarget(): string {
  return gameSessionOpen.value ? CONTROL_GAME_CHAT_PATH : CONTROL_GAME_PATH
}

/** 解析主控侧边栏入口目标：优先回到最近使用的助手工作区，再按该助手会话打开状态落位。 */
export function controlWorkspaceTarget(): string {
  return gameWorkspaceOpen.value ? gameWorkspaceTarget() : boxWorkspaceTarget()
}
