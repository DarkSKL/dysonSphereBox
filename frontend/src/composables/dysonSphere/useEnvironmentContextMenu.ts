import type {DropdownOption} from 'naive-ui'
import {computed, nextTick, ref} from 'vue'
import {contract, environment} from '../../../wailsjs/go/models'
import {isBackedUpPackage} from '../../services/installed-mod-repository'
import type {useEnvironmentDialogs} from './useEnvironmentDialogs'
import type {useEnvironmentState} from './useEnvironmentState'
import type {useInstalledModState} from './useInstalledModState'

export type EnvContextMenuKind =
  | 'mod-space'
  | 'mod'
  | 'market'
  | 'blueprint-space'
  | 'blueprint-folder'
  | 'blueprint-file'
  | 'save-space'
  | 'save'

export interface EnvContextMenuTarget {
  kind: EnvContextMenuKind
  mod?: environment.EnvironmentModItem
  pack?: contract.InstalledPackageSummary
  blueprint?: environment.EnvironmentBlueprintItem
  save?: environment.EnvironmentSaveItem
}

export interface EnvSelectionHooks {
  /** 进入当前标签的多选模式，传入 initialId 时同时勾选该项 */
  enterSelection: (initialId?: string) => void
  /** 判断对应标签当前是否存在可多选的资源项 */
  canEnterSelection: (tab: 'mods' | 'blueprints' | 'saves') => boolean
}

export interface EnvBlueprintLaunchHooks {
  /** 在「蓝图建造」中打开工厂蓝图副本进行编辑 */
  openInBuilder: (blueprint: environment.EnvironmentBlueprintItem) => void
  /** 在「量化与蓝图」生成器中反算并预览工厂蓝图 */
  openInGenerator: (blueprint: environment.EnvironmentBlueprintItem) => void
}

type EnvironmentState = ReturnType<typeof useEnvironmentState>
type EnvironmentDialogs = ReturnType<typeof useEnvironmentDialogs>
type InstalledModState = ReturnType<typeof useInstalledModState>

// 缺少可用的库副本时，卡片直接提供从游戏侧恢复的入口。
export function canRecoverMissingModMirror(mod: environment.EnvironmentModItem): boolean {
  return mod.state === 'missing' && !mod.supported && !isBackedUpPackage(mod)
}

export const missingModMirrorHint = '如果游戏侧也缺文件，可右键选择“禁用模组”。如还有需要保留的文件，请先另存。'

// =============== 资源页右键菜单 ===============
// 说明：按右键目标生成菜单项，并把选择分发到资源库、蓝图、存档和市场模组动作。
// 边界：菜单只收集意图；所有真实文件写入、冲突判断和回滚仍由后端服务负责。
export const useEnvironmentContextMenu = (
  env: EnvironmentState,
  dialogs: EnvironmentDialogs,
  installed: InstalledModState,
  syncMods?: () => Promise<void>,
  selectionHooks?: EnvSelectionHooks,
  blueprintLaunchHooks?: EnvBlueprintLaunchHooks,
) => {
  const menu = ref<{visible: boolean, x: number, y: number, target: EnvContextMenuTarget | null}>({
    visible: false,
    x: 0,
    y: 0,
    target: null,
  })

  const needsSyncRepair = (state?: string): boolean => state === 'conflict' || state === 'missing'

  const syncRepairOptions = (prefix: 'mod' | 'blueprint'): DropdownOption[] => [
    {type: 'divider', key: `${prefix}-repair-divider`},
    {label: '用游戏侧更新客户端镜像', key: `${prefix}-update-client`},
    {label: '用客户端镜像恢复游戏侧', key: `${prefix}-restore-game`},
    {label: '解除同步记录', key: `${prefix}-unlink-sync`},
  ]

  const modMaintenanceOptions = (): DropdownOption[] => [
    {type: 'divider', key: 'mod-maintenance-divider'},
    {label: '同步模组 / r2modman Profile', key: 'mod-sync'},
    {label: '打开资源库目录', key: 'mod-open-dir'},
    {label: '打开游戏插件目录', key: 'mod-open-real-dir'},
  ]

  const blueprintMaintenanceOptions = (): DropdownOption[] => [
    {type: 'divider', key: 'blueprint-maintenance-divider'},
    {label: '同步本机蓝图', key: 'blueprint-sync'},
    {label: '打开资源库目录', key: 'blueprint-open-dir'},
    {label: '打开游戏蓝图目录', key: 'blueprint-open-real-dir'},
    {label: '选择蓝图目录', key: 'blueprint-select-dir'},
  ]

  const saveMaintenanceOptions = (): DropdownOption[] => [
    {type: 'divider', key: 'save-maintenance-divider'},
    {label: '重新扫描存档', key: 'save-sync'},
    {label: '打开存档目录', key: 'save-open-dir'},
    {label: '选择存档目录', key: 'save-select-dir'},
  ]

  const options = computed<DropdownOption[]>(() => {
    const target = menu.value.target
    if (!target) {
      return []
    }
    switch (target.kind) {
      case 'mod-space':
        return [
          {label: '导入 zip 压缩包', key: 'mod-import-zip'},
          {label: '导入模组目录', key: 'mod-import-dir'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection', disabled: !selectionHooks.canEnterSelection('mods')}] : []),
          ...modMaintenanceOptions(),
        ]
      case 'mod': {
        const mod = env.mods.value.find(item => item.id === target.mod?.id)
        if (!mod) return []
        // 备份中的库项只保留查看入口。普通市场占用项仍允许删除库副本和加入多选。
        if (isBackedUpPackage(mod)) {
          return [
            {label: '查看详情', key: 'mod-detail'},
            ...modMaintenanceOptions(),
            {type: 'divider', key: 'mod-danger-divider'},
            {label: '已备份，请先卸载接替它的安装包', key: 'mod-delete', disabled: true},
          ]
        }
        if (canRecoverMissingModMirror(mod)) {
          return [
            {label: '查看详情', key: 'mod-detail'},
            {label: '从游戏侧恢复客户端镜像', key: 'mod-update-client'},
            {label: '禁用模组', key: 'mod-disable'},
            {label: '解除同步记录', key: 'mod-unlink-sync'},
            ...modMaintenanceOptions(),
          ]
        }
        const managed = Boolean(mod.installerManaged)
        return [
          {label: '查看详情', key: 'mod-detail'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection'}] : []),
          // 同名来源可能被标记为市场管理，实际同步记录和目标归属由后端按库项 ID 核对。
          ...(needsSyncRepair(mod.state) ? syncRepairOptions('mod') : []),
          ...(needsSyncRepair(mod.state) && mod.supported ? [{label: '禁用模组', key: 'mod-disable'}] : []),
          ...modMaintenanceOptions(),
          {type: 'divider', key: 'mod-danger-divider'},
          {label: managed ? '删除资源库副本' : '删除模组', key: 'mod-delete'},
        ]
      }
      case 'market':
        return [
          {label: '查看详情', key: 'market-detail'},
          {label: '打开游戏插件目录', key: 'mod-open-real-dir'},
          {type: 'divider', key: 'market-danger-divider'},
          {label: isBackedUpPackage(target.pack) ? '已备份，请先禁用本机版本' : '卸载模组', key: 'market-uninstall',
            disabled: installed.hasActiveOperation.value || isBackedUpPackage(target.pack)},
        ]
      case 'blueprint-space':
        return [
          {label: '新建文件夹', key: 'blueprint-new-folder'},
          {label: '导入文件', key: 'blueprint-import'},
          {label: '快速导入', key: 'blueprint-quick-import'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection', disabled: !selectionHooks.canEnterSelection('blueprints')}] : []),
          ...blueprintMaintenanceOptions(),
        ]
      case 'blueprint-folder':
        return [
          {label: '进入文件夹', key: 'blueprint-enter-folder'},
          {label: '重命名', key: 'blueprint-rename'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection'}] : []),
          ...blueprintMaintenanceOptions(),
          {type: 'divider', key: 'blueprint-folder-danger-divider'},
          {label: '删除文件夹', key: 'blueprint-delete'},
        ]
      case 'blueprint-file': {
        const isFactoryBlueprint = target.blueprint?.blueprintKind !== 'sphere'
        return [
          {label: '查看详情', key: 'blueprint-detail'},
          ...(blueprintLaunchHooks && isFactoryBlueprint ? [
            {label: '在蓝图建造中打开', key: 'blueprint-open-builder'},
            {label: '在生成器中打开', key: 'blueprint-open-generator'},
          ] : []),
          {label: '重命名', key: 'blueprint-rename'},
          {label: '导出蓝图', key: 'blueprint-export'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection'}] : []),
          ...(needsSyncRepair(target.blueprint?.state) ? syncRepairOptions('blueprint') : []),
          ...blueprintMaintenanceOptions(),
          {type: 'divider', key: 'blueprint-file-danger-divider'},
          {label: '删除蓝图', key: 'blueprint-delete'},
        ]
      }
      case 'save-space':
        return [
          {label: '导入存档', key: 'save-import'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection', disabled: !selectionHooks.canEnterSelection('saves')}] : []),
          ...saveMaintenanceOptions(),
        ]
      default:
        return [
          {label: '重命名', key: 'save-rename'},
          {label: '导出存档', key: 'save-export'},
          ...(selectionHooks ? [{label: '批量多选', key: 'enter-selection'}] : []),
          ...saveMaintenanceOptions(),
          {type: 'divider', key: 'save-danger-divider'},
          {label: '删除存档', key: 'save-delete'},
        ]
    }
  })

  const open = (event: MouseEvent, target: EnvContextMenuTarget): void => {
    event.preventDefault()
    event.stopPropagation()
    menu.value.visible = false
    const anchor = target.kind === 'mod' && event.type === 'click' && event.detail === 0
      ? (event.currentTarget as HTMLElement | null)?.getBoundingClientRect() : undefined
    menu.value.x = anchor?.left ?? event.clientX
    menu.value.y = anchor?.bottom ?? event.clientY
    menu.value.target = target
    void nextTick(() => {
      menu.value.visible = true
    })
  }

  const close = (): void => {
    menu.value.visible = false
  }

  // =============== 可复用弹窗入口 ===============
  // 说明：卡片点击和右键菜单共用的输入、确认弹窗，保持两种入口的文案与行为一致。
  const openSaveRename = (save: environment.EnvironmentSaveItem): void => {
    dialogs.openTextDialog({
      title: '重命名存档',
      label: '存档名称',
      value: save.name,
      placeholder: '输入新的存档名称',
      positiveText: '重命名',
      submit: async (value) => {
        if (value !== save.name) {
          await env.renameSave(save.id, value)
        }
      },
    })
  }

  const openMarketUninstall = (pack: contract.InstalledPackageSummary): void => {
    dialogs.openConfirmDialog({
      title: '卸载模组',
      content: `卸载“${pack.displayName || pack.name}”？将移除独占的插件文件与安装记录。如有切换前的备份，会恢复原版本。已有配置始终保留。`,
      positiveText: '卸载',
      isDanger: true,
      submit: () => installed.uninstallInstalledPackage(pack.packageKey),
    })
  }

  const openNewBlueprintFolder = (): void => {
    dialogs.openTextDialog({
      title: '新建文件夹',
      label: '文件夹名称',
      value: '新建文件夹',
      placeholder: '输入文件夹名称',
      positiveText: '创建',
      submit: async (value) => env.createBlueprintFolder(value),
    })
  }

  const openBlueprintQuickImport = (): void => {
    dialogs.openQuickImportDialog(async (name, code) => env.quickImportBlueprint(name, code))
  }

  const openModDelete = (mod: environment.EnvironmentModItem): void => {
    dialogs.openConfirmDialog({
      title: mod.installerManaged ? '删除资源库副本' : '删除模组',
      content: mod.installerManaged
        ? `删除“${mod.name}”的资源库副本？游戏侧文件由模组市场管理，不会被删除。`
        : `删除模组资源“${mod.name}”？已启用时会先安全禁用。`,
      positiveText: '删除',
      isDanger: true,
      submit: async () => env.deleteMod(mod),
    })
  }

  const openSyncRepairConfirm = (
    action: 'update-client' | 'restore-game' | 'unlink-sync',
    itemId: string,
    kind: 'mod' | 'blueprint',
    name: string,
  ): void => {
    if (action === 'update-client') {
      const mod = kind === 'mod' ? env.mods.value.find(item => item.id === itemId) : undefined
      const hint = mod && canRecoverMissingModMirror(mod) ? ` ${missingModMirrorHint}` : ''
      dialogs.openConfirmDialog({
        title: '更新客户端镜像',
        content: `使用游戏侧文件更新“${name}”的客户端镜像？${hint}`,
        positiveText: '更新镜像',
        isDanger: false,
        submit: async () => env.updateClientMirrorFromGame(itemId, kind),
      })
      return
    }
    if (action === 'restore-game') {
      dialogs.openConfirmDialog({
        title: '恢复游戏侧文件',
        content: `使用客户端镜像覆盖“${name}”的游戏侧文件？`,
        positiveText: '恢复游戏侧',
        isDanger: false,
        submit: async () => env.restoreGameFromClientMirror(itemId, kind),
      })
      return
    }
    dialogs.openConfirmDialog({
      title: '解除同步记录',
      content: `解除“${name}”的同步记录？客户端镜像和游戏侧文件都会保留，之后需要手动处理游戏侧文件。`,
      positiveText: '解除同步',
      isDanger: true,
      submit: async () => env.unlinkSyncRecord(itemId, kind),
    })
  }

  // 点击缺失卡片与右键菜单使用同一个确认，提交仍由后端核对原始路径。
  const openMissingModRepair = (mod: environment.EnvironmentModItem): boolean => {
    if (!canRecoverMissingModMirror(mod)) return false
    const current = env.mods.value.find(item => item.id === mod.id)
    if (!current || !canRecoverMissingModMirror(current)) return false
    openSyncRepairConfirm('update-client', current.id, 'mod', current.name)
    return true
  }

  // =============== 菜单分发 ===============
  // 说明：危险或覆盖类操作统一先进入确认弹窗；目录、导入和详情类操作直接执行。
  const handleSelect = async (key: string | number): Promise<void> => {
    const action = String(key)
    const target = menu.value.target
    const staleModAction = target?.kind === 'mod' && !options.value.some(option => option.key === key && !option.disabled)
    close()
    if (!target || staleModAction) {
      return
    }
    const mod = target.mod && env.mods.value.find(item => item.id === target.mod?.id)
    const {pack, blueprint, save} = target

    switch (action) {
      case 'enter-selection':
        selectionHooks?.enterSelection(mod?.id ?? blueprint?.id ?? save?.id)
        return
      case 'mod-import-zip':
        return env.selectAndImportModFiles()
      case 'mod-import-dir':
        return env.selectAndImportModDirectory()
      case 'mod-sync':
        return syncMods ? syncMods() : env.syncEnvironmentResources('mod')
      case 'mod-open-dir':
        return env.openModLibraryDir()
      case 'mod-open-real-dir':
        return env.openModRealDir()
      case 'blueprint-new-folder':
        return openNewBlueprintFolder()
      case 'blueprint-import':
        return env.selectAndImportBlueprintFiles()
      case 'blueprint-quick-import':
        return openBlueprintQuickImport()
      case 'blueprint-sync':
        return env.syncEnvironmentResources('blueprint')
      case 'blueprint-open-dir':
        return env.openBlueprintLibraryDir()
      case 'blueprint-open-real-dir':
        return env.openBlueprintRealDir()
      case 'blueprint-select-dir':
        return env.selectAndSetEnvironmentRootDirectory('blueprint')
      case 'save-import':
        return env.selectAndImportSaves()
      case 'save-sync':
        return env.syncEnvironmentResources('save')
      case 'save-open-dir':
        return env.openSaveDir()
      case 'save-select-dir':
        return env.selectAndSetEnvironmentRootDirectory('save')
    }

    if (mod) {
      if (action === 'mod-detail') {
        return env.loadModDetail(mod.id)
      }
      if (isBackedUpPackage(mod)) return
      if (action === 'mod-delete') {
        return openModDelete(mod)
      }
      if (action === 'mod-disable') {
        if (canRecoverMissingModMirror(mod)) {
          return dialogs.openConfirmDialog({
            title: '禁用模组',
            content: `禁用“${mod.name}”？请先另存仍需保留的文件。如果此模组接替了已备份的安装包，禁用时会尝试恢复该安装包。`,
            positiveText: '禁用模组',
            isDanger: true,
            submit: () => env.toggleMod(mod, true),
          })
        }
        await env.toggleMod(mod, true).catch(() => undefined)
        return
      }
      if (action.startsWith('mod-')) {
        return openSyncRepairConfirm(action.slice(4) as 'update-client' | 'restore-game' | 'unlink-sync', mod.id, 'mod', mod.name)
      }
    }
    if (pack) {
      if (action === 'market-detail') {
        return installed.openInstalledPackage(pack.packageKey)
      }
      if (action === 'market-uninstall') {
        return openMarketUninstall(pack)
      }
    }
    if (blueprint) {
      switch (action) {
        case 'blueprint-detail':
          return env.loadBlueprintDetail(blueprint.id, blueprint)
        case 'blueprint-open-builder':
          blueprintLaunchHooks?.openInBuilder(blueprint)
          return
        case 'blueprint-open-generator':
          blueprintLaunchHooks?.openInGenerator(blueprint)
          return
        case 'blueprint-enter-folder':
          return env.enterBlueprintFolder(blueprint.id)
        case 'blueprint-export':
          return env.selectAndExportBlueprint(blueprint.id)
        case 'blueprint-rename':
          return dialogs.openTextDialog({
            title: blueprint.type === 'folder' ? '重命名文件夹' : '重命名蓝图',
            label: '名称',
            value: blueprint.name,
            placeholder: '输入新的名称',
            positiveText: '重命名',
            submit: async (value) => {
              if (value !== blueprint.name) {
                await env.renameBlueprint(blueprint.id, value)
              }
            },
          })
        case 'blueprint-delete':
          return dialogs.openConfirmDialog({
            title: blueprint.type === 'folder' ? '删除文件夹' : '删除蓝图',
            content: `删除蓝图资源“${blueprint.name}”？已启用蓝图会先安全禁用。`,
            positiveText: '删除',
            isDanger: true,
            submit: async () => env.deleteBlueprint(blueprint.id),
          })
        case 'blueprint-update-client':
        case 'blueprint-restore-game':
        case 'blueprint-unlink-sync':
          return openSyncRepairConfirm(action.slice(10) as 'update-client' | 'restore-game' | 'unlink-sync', blueprint.id, 'blueprint', blueprint.name)
      }
    }
    if (save) {
      switch (action) {
        case 'save-rename':
          return openSaveRename(save)
        case 'save-export':
          return env.selectAndExportSave(save.id)
        case 'save-delete':
          return dialogs.openConfirmDialog({
            title: '删除存档',
            content: `删除存档“${save.name}”？存档及同名联机附加数据会一起移入应用快照目录。`,
            positiveText: '删除存档',
            isDanger: true,
            submit: async () => env.deleteSave(save.id),
          })
      }
    }
  }

  return {
    menu,
    options,
    open,
    close,
    handleSelect,
    openMissingModRepair,
    openSaveRename,
    openMarketUninstall,
    openNewBlueprintFolder,
    openBlueprintQuickImport,
  }
}
