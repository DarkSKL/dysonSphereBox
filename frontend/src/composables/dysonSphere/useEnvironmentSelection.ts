import {computed, ref, watch} from 'vue'
import type {environment} from '../../../wailsjs/go/models'
import {isBackedUpPackage} from '../../services/dysonSphere/mod/installed-mod-repository'
import {canRecoverMissingModMirror, type EnvSelectionHooks} from './useEnvironmentContextMenu'
import type {useEnvironmentDialogs} from './useEnvironmentDialogs'
import type {EnvironmentTabId, useEnvironmentState} from './useEnvironmentState'

type SelectionState = Pick<ReturnType<typeof useEnvironmentState>,
  | 'activeTab' | 'mods' | 'saves' | 'blueprintPage' | 'currentBlueprintParentId' | 'localBackupIds'
  | 'isBatchDeleting' | 'batchDeleteMods' | 'batchDeleteBlueprints' | 'batchDeleteSaves'>

// 文件夹排在文件之前，展示顺序和 Shift 范围选择共用同一份列表。删除交给既有确认框与资源状态处理。
export function useEnvironmentSelection(
  env: SelectionState,
  dialogs: Pick<ReturnType<typeof useEnvironmentDialogs>, 'openConfirmDialog'>,
) {
  const {activeTab, mods, saves, blueprintPage, currentBlueprintParentId, localBackupIds, isBatchDeleting} = env

  // =============== 多选与批量删除 ===============
  // 说明：支持工具栏按钮、右键菜单及 Ctrl/Cmd+点击 进入多选，Shift+点击 连续框选；仅作用于模组、蓝图、存档当前可见列表。
  // 边界：切换标签、切换蓝图目录或页面失活时自动退出多选；批量删除前统一经过二次确认弹窗。
  const isSelectionMode = ref(false)
  const selectedIds = ref<Set<string>>(new Set())
  const lastSelectedId = ref('')

  const blueprintItems = computed(() => blueprintPage.value?.items ?? [])
  const blueprintFolders = computed(() => blueprintItems.value.filter((item) => item.type === 'folder'))
  const blueprintFiles = computed(() => blueprintItems.value.filter((item) => item.type === 'blueprint'))

  const canSelectMod = (mod: environment.EnvironmentModItem): boolean => !isBackedUpPackage(mod) && !canRecoverMissingModMirror(mod)

  const selectableIdsForTab = (tab: EnvironmentTabId): string[] => {
    if (tab === 'mods') {
      return mods.value.filter(canSelectMod).map(item => item.id)
    }
    if (tab === 'blueprints') {
      return [
        ...blueprintFolders.value.map((item) => item.id),
        ...blueprintFiles.value.map((item) => item.id),
      ]
    }
    if (tab === 'saves') {
      return saves.value.map((item) => item.id)
    }
    return []
  }

  const activeSelectableIds = computed(() => selectableIdsForTab(activeTab.value))
  const selectedCount = computed(() => selectedIds.value.size)
  const isCardSelected = (id: string): boolean => isSelectionMode.value && selectedIds.value.has(id)

  const resetSelectionState = (): void => {
    isSelectionMode.value = false
    selectedIds.value = new Set()
    lastSelectedId.value = ''
  }

  const enterSelectionMode = (initialId?: string): void => {
    if (isBatchDeleting.value) return
    if (initialId && activeTab.value === 'mods' && !activeSelectableIds.value.includes(initialId)) return
    if (!initialId && activeSelectableIds.value.length === 0) {
      return
    }
    isSelectionMode.value = true
    if (initialId) {
      const next = new Set(selectedIds.value)
      next.add(initialId)
      selectedIds.value = next
      lastSelectedId.value = initialId
    }
  }

  const exitSelectionMode = (): void => {
    if (isBatchDeleting.value) return
    resetSelectionState()
  }

  const toggleSelectionMode = (): void => {
    if (isSelectionMode.value) exitSelectionMode()
    else enterSelectionMode()
  }

  const toggleSelectItem = (id: string, event: MouseEvent): void => {
    if (isBatchDeleting.value) return
    const ordered = activeSelectableIds.value
    const next = new Set(selectedIds.value)
    if (event.shiftKey && lastSelectedId.value) {
      const anchorIdx = ordered.indexOf(lastSelectedId.value)
      const targetIdx = ordered.indexOf(id)
      if (anchorIdx >= 0 && targetIdx >= 0) {
        const [start, end] = anchorIdx <= targetIdx ? [anchorIdx, targetIdx] : [targetIdx, anchorIdx]
        for (let idx = start; idx <= end; idx++) {
          next.add(ordered[idx])
        }
        selectedIds.value = next
        lastSelectedId.value = id
        return
      }
    }
    if (next.has(id)) {
      next.delete(id)
    } else {
      next.add(id)
    }
    selectedIds.value = next
    lastSelectedId.value = id
  }

  // 统一消费卡片的多选点击。已在多选中时，即使该项不可选也不能落到启用、重命名等普通操作。
  const handleSelectionClick = (id: string, event: MouseEvent, selectable = true): boolean => {
    if (isSelectionMode.value) {
      if (selectable) toggleSelectItem(id, event)
      return true
    }
    if (!event.ctrlKey && !event.metaKey) return false
    enterSelectionMode(id)
    return true
  }

  const toggleSelectAll = (checked: boolean): void => {
    if (isBatchDeleting.value) return
    selectedIds.value = checked ? new Set(activeSelectableIds.value) : new Set()
  }

  const invertSelection = (): void => {
    if (isBatchDeleting.value) return
    const current = selectedIds.value
    selectedIds.value = new Set(activeSelectableIds.value.filter((id) => !current.has(id)))
  }

  // =============== 多选提示与删除确认 ===============
  // 共用当前可见的目录、文件计数，提交依然使用打开确认框时冻结的标签和有序 ID。
  const selectedBlueprintCounts = computed(() => ({
    folderCount: blueprintFolders.value.filter(item => selectedIds.value.has(item.id)).length,
    fileCount: blueprintFiles.value.filter(item => selectedIds.value.has(item.id)).length,
  }))

  const selectionBarHint = computed(() => {
    if (activeTab.value === 'mods') {
      if (localBackupIds.value.size) return '已备份的本机模组不参与多选，卸载对应市场版本后恢复'
      const hasManaged = mods.value.some((item) => selectedIds.value.has(item.id) && item.installerManaged)
      return hasManaged
        ? '市场托管项仅删除客户端资源库副本，不影响游戏侧插件'
        : '仅作用于上方资源库模组，支持 Shift 连续选择'
    }
    if (activeTab.value === 'blueprints') {
      const {folderCount, fileCount} = selectedBlueprintCounts.value
      if (folderCount > 0) {
        return `含 ${folderCount} 个文件夹${fileCount > 0 ? `、${fileCount} 个蓝图` : ''}（文件夹内蓝图将一并删除）`
      }
      return '支持 Shift 连续选择，已启用蓝图会先安全禁用'
    }
    return '删除后将连同同名联机附加数据移入应用快照目录'
  })

  const confirmBatchDelete = (): void => {
    const ids = activeSelectableIds.value.filter((id) => selectedIds.value.has(id))
    if (ids.length === 0 || isBatchDeleting.value) {
      return
    }
    const tab = activeTab.value
    if (tab !== 'mods' && tab !== 'blueprints' && tab !== 'saves') {
      return
    }
    let title: string
    let content: string

    if (tab === 'mods') {
      const managedCount = mods.value.filter((item) => selectedIds.value.has(item.id) && item.installerManaged).length
      title = `删除所选 ${ids.length} 个模组`
      content = managedCount > 0
        ? `确认删除所选的 ${ids.length} 个资源库模组？已启用模组会先安全禁用；其中 ${managedCount} 个由模组市场托管的项仅删除资源库副本，不影响游戏侧文件。`
        : `确认删除所选的 ${ids.length} 个资源库模组？已启用的模组会先安全禁用。`
    } else if (tab === 'blueprints') {
      const {folderCount, fileCount} = selectedBlueprintCounts.value
      const parts = [
        ...(folderCount > 0 ? [`${folderCount} 个文件夹`] : []),
        ...(fileCount > 0 ? [`${fileCount} 个蓝图`] : []),
      ]
      title = `删除所选 ${ids.length} 项蓝图资源`
      content = folderCount > 0
        ? `确认删除所选的 ${parts.join('和')}？文件夹内的全部子目录与蓝图会一并移除，已启用蓝图会先安全禁用。`
        : `确认删除所选的 ${fileCount} 个蓝图？已启用的蓝图会先安全禁用。`
    } else {
      title = `删除所选 ${ids.length} 个存档`
      content = `确认删除所选的 ${ids.length} 个存档？存档文件及同名联机附加数据会一起移入应用快照目录。`
    }

    dialogs.openConfirmDialog({
      title,
      content,
      positiveText: `删除 (${ids.length})`,
      isDanger: true,
      submit: async () => {
        const result = tab === 'mods'
          ? await env.batchDeleteMods(ids)
          : tab === 'blueprints'
            ? await env.batchDeleteBlueprints(ids)
            : await env.batchDeleteSaves(ids)
        if (!result) {
          return
        }
        if (result.failedCount === 0) {
          resetSelectionState()
        } else {
          selectedIds.value = new Set((result.failedItems ?? []).map((failure) => failure.itemId))
        }
      },
    })
  }

  // =============== 列表变更与快捷键 ===============
  // 过滤后剔除不再可见的选项。切换目录直接清空，切换标签和缓存页面时由页面统一重置。
  watch(activeSelectableIds, (ids) => {
    if (!isSelectionMode.value || selectedIds.value.size === 0) {
      return
    }
    const available = new Set(ids)
    const current = selectedIds.value
    const pruned = new Set([...current].filter(id => available.has(id)))
    if (pruned.size !== current.size) selectedIds.value = pruned
  })

  watch(currentBlueprintParentId, () => {
    if (isSelectionMode.value) {
      resetSelectionState()
    }
  })

  // 页面负责判断前台和弹窗状态；输入框及可编辑区域保留原生快捷键。
  const applySelectionShortcut = (event: KeyboardEvent): void => {
    const target = event.target as HTMLElement | null
    if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) {
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      exitSelectionMode()
      return
    }
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
      event.preventDefault()
      toggleSelectAll(true)
      return
    }
    if (event.key === 'Delete' && selectedCount.value > 0 && !isBatchDeleting.value) {
      event.preventDefault()
      confirmBatchDelete()
    }
  }

  const selectionHooks: EnvSelectionHooks = {
    enterSelection: enterSelectionMode,
    canEnterSelection: tab => (tab === activeTab.value ? activeSelectableIds.value : selectableIdsForTab(tab)).length > 0,
  }
  return {
    blueprintItems, blueprintFolders, blueprintFiles, canSelectMod, isSelectionMode, activeSelectableIds,
    selectedCount, isCardSelected, selectionBarHint, selectionHooks, handleSelectionClick, applySelectionShortcut,
    resetSelectionState, exitSelectionMode, toggleSelectionMode, toggleSelectAll, invertSelection, confirmBatchDelete,
  }
}
