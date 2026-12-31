import {ref} from 'vue'
import {ListInstalledPackages} from '../../../../wailsjs/go/modDependence/InstallerService'
import {eventBus} from '../../../utils/event-bus'
import type {contract} from '../../../../wailsjs/go/models'
import {queryClient, scopedQueries} from '../../query'
import {modPackageIdentity} from './mod-operation-progress'
import {createModOperations} from './mod-operation-repository'

const local = scopedQueries('installed-mods', ref('device'))

/** 资源页与市场使用同一份安装记录，市场标记由包摘要的 key 派生。 */
export const installedMods = local('packages', async (_: true) => (await ListInstalledPackages()) ?? [])

// 两个入口只认各自的显式备份标记。旧版绑定缺少该字段时，名称和警告文案不影响操作权限。
export const localBackupHint = '本机版本已备份。请先卸载接替它的安装包以恢复本机版本。'
export const backupHint = '当前使用本机资源。禁用对应的本机模组后，会自动恢复已备份的安装包。'
export function isBackedUpPackage(pack?: {name: string; backedUp?: boolean} | null): boolean {
  return pack?.backedUp === true
}

/** 本机切换、导入和安装器操作完成后统一回读。关闭确认窗只表示决策结束，不能提前刷新。 */
export async function refreshModResources(source: 'library' | 'market' | 'installer'): Promise<void> {
  eventBus.emit('mod:resources:after', source)
  await installedMods.refresh(true)
}

/** 安装器写入和实时进度按设备共享。资源页回调可以同时刷新其环境概览。 */
export const modOperations = createModOperations(async (notify) => {
  if (!notify) return refreshModResources('installer')
  await Promise.all([installedMods.refresh(true), notify()])
}, (targetKey) => {
  const identity = modPackageIdentity(targetKey)
  if (!identity) return
  return queryClient.getQueryData<contract.InstalledPackageSummary[]>(installedMods.keyOf(true))
    ?.find((pack) => pack.source === 'thunderstore' && !isBackedUpPackage(pack)
      && pack.packageKey !== targetKey && modPackageIdentity(pack.packageKey) === identity)
    ?.packageKey
})

/** 应用入口在两页未挂载时也继续接收提交事件，HMR 释放自己的监听引用。 */
export function installInstalledModSync(): () => void {
  return modOperations.retain()
}
