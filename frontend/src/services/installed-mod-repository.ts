import {ref} from 'vue'
import {ListInstalledPackages} from '../../wailsjs/go/modDependence/InstallerService'
import {EventsOn} from '../../wailsjs/runtime/runtime'
import type {InstallProgressPayload} from '../types/mod'
import {eventBus} from '../utils/event-bus'
import {refreshQueries, scopedQueries} from './query'

const local = scopedQueries('installed-mods', ref('device'))

/** 资源页与市场使用同一份安装记录，市场标记由包摘要的 key 派生。 */
export const installedMods = local('packages', async (_: true) => (await ListInstalledPackages()) ?? [])

// 两个入口只认各自的显式备份标记。旧版绑定缺少该字段时，名称和警告文案不影响操作权限。
export const localBackupHint = '本机版本已备份。卸载对应的 Thunderstore 模组后，会自动恢复本机版本。'
export const backupHint = '当前使用本机资源。禁用对应的本机模组后，会自动恢复市场版本。'
export function isBackedUpPackage(pack?: {name: string; backedUp?: boolean} | null): boolean {
  return pack?.backedUp === true
}

/** 本机切换、导入和安装器操作完成后统一回读。关闭确认窗只表示决策结束，不能提前刷新。 */
export async function refreshModResources(source: 'library' | 'market' | 'installer'): Promise<void> {
  eventBus.emit('mod:resources:after', source)
  await installedMods.refresh(true)
}

/** 安装器完成写入后刷新安装记录，页面可独立订阅进度与冲突提示。 */
export function installInstalledModSync(): () => void {
  const runtime = (window as Window & {runtime?: {EventsOnMultiple?: unknown}}).runtime
  if (typeof runtime?.EventsOnMultiple !== 'function') return () => undefined
  return EventsOn('modDependence:installProgress', ({state}: InstallProgressPayload) => {
    if (state !== 'done' && state !== 'installed' && state !== 'uninstalled') return
    void refreshQueries(installedMods.filter(true))
  })
}
