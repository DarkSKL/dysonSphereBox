// =============== 游戏目录与 BepInEx ===============
// 说明：集中封装游戏设置页使用的 Wails 绑定：游戏目录读写、目录选择、Steam 识别与 BepInEx 状态/安装/卸载。
// 使用：游戏设置页各分区调用；configuredGameDir 为模块级共享状态，BepInEx 分区据此刷新。
// 边界：游戏目录校验以后端 DSPGAME.exe 检测为准；前端不直接访问文件系统。

import {computed, ref} from 'vue'
import {SelectDysonSphereDirectory} from '../../../../wailsjs/go/main/App'
import {GetLatestVersion, GetStatus, InstallForGame, UninstallForGame} from '../../../../wailsjs/go/modDependence/BepInExService'
import type {contract, system} from '../../../../wailsjs/go/models'
import {GetConfig, SetConfig} from '../../../../wailsjs/go/system/ConfigurationService'
import {CheckDysonSphereExe, LoadOrInitDysonSphereExe, OpenDysonSphereGame} from '../../../../wailsjs/go/system/EnvironmentService'
import {refreshModResources} from '../../../services/installed-mod-repository'

const GAME_CONFIG_GROUP = 'Game'
const GAME_CONFIG_KEY = 'StartupFilePath'

export type BepInExStatus = contract.BepInExStatus
export type BepInExPackage = contract.BepInExPackage
export type GameLaunchResult = system.GameLaunchResult

export type GameDirSelectResult =
  | {readonly status: 'cancelled'}
  | {readonly status: 'saved', readonly path: string}
  | {readonly status: 'invalid', readonly path: string}

interface GameBridgeWindow extends Window {
  go?: Record<string, unknown>
}

// 已保存且有效的游戏目录；空字符串表示未配置或已失效
const configuredGameDir = ref('')
// 数据库中保存的原始值，目录失效时仍用于回显
const storedGameDir = ref('')
const isGameDirLoaded = ref(false)
let gameDirRead = 0

const assertDesktopBridge = (): void => {
  if (!(window as GameBridgeWindow).go) {
    throw new Error('游戏设置需要在戴森球盒子桌面应用中运行（wails dev 或打包应用）。')
  }
}

// =============== 游戏目录 ===============
// 安装前可核对已保存的路径，此读取不会变更共享状态。
export async function readSavedGameDirectory(): Promise<string> {
  assertDesktopBridge()
  return (await GetConfig(GAME_CONFIG_GROUP, GAME_CONFIG_KEY)).trim()
}

// 比较已保存路径与后端状态的游戏目录，兼容旧配置保存的可执行文件路径。
export function isSameGameDirectory(left: string, right: string): boolean {
  if (!left || !right) return false
  const directoryKey = (path: string): string => path.replaceAll('/', '\\').replace(/\\+$/, '')
    .toLowerCase().replace(/\\dspgame\.exe$/, '')
  return directoryKey(left) === directoryKey(right)
}

// 读取配置后校验 DSPGAME.exe，仅发布未被更新请求取代的读取结果。
export async function loadGameDirectory(): Promise<void> {
  const read = ++gameDirRead
  try {
    const stored = await readSavedGameDirectory()
    if (read !== gameDirRead) return
    const valid = Boolean(stored) && await CheckDysonSphereExe(stored)
    if (read !== gameDirRead) return
    storedGameDir.value = stored
    configuredGameDir.value = valid ? stored : ''
  } catch (error) {
    if (read === gameDirRead) throw error
  } finally {
    if (read === gameDirRead) isGameDirLoaded.value = true
  }
}

// 选定目录已保存，作废在途配置读取，避免旧校验完成后回写旧目录。
const publishSelectedDirectory = (path: string): void => {
  gameDirRead++
  storedGameDir.value = path
  configuredGameDir.value = path
  isGameDirLoaded.value = true
}

// saveGameDirectory 保存手动填写的路径；后端会归一化为游戏目录，找不到 DSPGAME.exe 时拒绝保存。
export async function saveGameDirectory(raw: string): Promise<string> {
  assertDesktopBridge()
  await SetConfig(GAME_CONFIG_GROUP, GAME_CONFIG_KEY, raw.trim())
  await loadGameDirectory()
  return configuredGameDir.value
}

// selectGameDirectory 打开系统目录选择器；有效目录由后端直接保存，无效目录只返回原路径不保存。
export async function selectGameDirectory(): Promise<GameDirSelectResult> {
  assertDesktopBridge()
  const path = await SelectDysonSphereDirectory()
  if (!path) {
    return {status: 'cancelled'}
  }
  if (!await CheckDysonSphereExe(path)) {
    return {status: 'invalid', path}
  }
  publishSelectedDirectory(path)
  return {status: 'saved', path}
}

// detectGameDirectory 优先沿用已保存的有效目录，否则从 Steam 库定位并保存。
export async function detectGameDirectory(): Promise<string> {
  assertDesktopBridge()
  const path = await LoadOrInitDysonSphereExe()
  if (!path) {
    throw new Error('未能在 Steam 库中找到戴森球计划，请手动选择游戏目录。')
  }
  publishSelectedDirectory(path)
  return path
}

// =============== 启动游戏 ===============
// openGame 启动已保存游戏目录中的戴森球计划游戏本体。
// 说明：后端直接启动 DSPGAME.exe 且不等待游戏退出；调用前应确认 configuredGameDir 非空。
export function openGame(): Promise<GameLaunchResult> {
  assertDesktopBridge()
  return OpenDysonSphereGame()
}

// =============== BepInEx ===============
// 说明：全部操作作用于已保存的游戏目录；调用前应确认 configuredGameDir 非空。
export function getBepInExStatus(): Promise<BepInExStatus> {
  assertDesktopBridge()
  return GetStatus()
}

// getLatestBepInExPackage 查询 Thunderstore 上可安装的 BepInEx 版本。
export function getLatestBepInExPackage(): Promise<BepInExPackage> {
  assertDesktopBridge()
  return GetLatestVersion()
}

// installBepInEx 按已确认的绝对游戏目录安装或修复，由后端在写入前核对当前配置。
export function installBepInEx(expectedGameDir: string): Promise<contract.BepInExInstallResult> {
  assertDesktopBridge()
  return InstallForGame(expectedGameDir)
}

// uninstallBepInEx 按确认时的绝对游戏目录提交，后端复核目录并决定是否只清理登记。
export async function uninstallBepInEx(expectedGameDir: string, recordsOnly: boolean): Promise<contract.BepInExUninstallResult> {
  assertDesktopBridge()
  try {
    return await UninstallForGame(expectedGameDir, recordsOnly)
  } finally {
    // 提交后的暂存回收也可能报错，成功和失败都回读受影响的模组列表。
    void refreshModResources('installer').catch(error => console.warn('刷新模组资源失败', error))
  }
}

export const gameDirectory = configuredGameDir
export const gameDirectoryStored = storedGameDir
export const gameDirectoryLoaded = isGameDirLoaded
export const hasGameDirectory = computed(() => Boolean(configuredGameDir.value))
