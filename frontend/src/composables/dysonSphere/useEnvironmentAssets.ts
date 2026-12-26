import {type DropdownOption, useMessage} from 'naive-ui'
import {computed, nextTick, ref} from 'vue'
import type {environment} from '../../../wailsjs/go/models'
import type {useEnvironmentDialogs} from './useEnvironmentDialogs'
import type {useEnvironmentState} from './useEnvironmentState'

type AssetMenuTarget =
  | {kind: 'mecha-space'}
  | {kind: 'mecha'; item: environment.ManagedAsset}
  | {kind: 'shell-space'}
  | {kind: 'shell'; item: environment.ManagedAsset}

type AssetActions = Pick<ReturnType<typeof useEnvironmentState>,
  | 'selectAndImportMechas' | 'syncEnvironmentResources' | 'openMechaDirectory' | 'selectAndSetEnvironmentRootDirectory'
  | 'selectAndImportShellFiles' | 'openShellDirectory' | 'quickImportShell' | 'copyShellCode' | 'deleteMecha' | 'deleteShell'>

// =============== 机甲与球壳预览 ===============
// 说明：点击卡片和右键操作共用本页的预览状态，退场后再释放当前资源。
// 边界：文件操作全部交给已有资源状态，删除仍需通过原确认弹窗。
export function useEnvironmentAssets(
  env: AssetActions,
  dialogs: Pick<ReturnType<typeof useEnvironmentDialogs>, 'openConfirmDialog'>,
  closeResourceMenu: () => void,
) {
  const message = useMessage()
  const assetContextMenu = ref<{visible: boolean; x: number; y: number; target: AssetMenuTarget | null}>({
    visible: false,
    x: 0,
    y: 0,
    target: null,
  })

  const mechaPreviewVisible = ref(false)
  const mechaPreviewAsset = ref<environment.ManagedAsset | null>(null)

  const shellPreviewVisible = ref(false)
  const shellPreviewAsset = ref<environment.ManagedAsset | null>(null)
  const shellPreviewExpandCode = ref(false)

  function openMechaPreview(item: environment.ManagedAsset): void {
    mechaPreviewAsset.value = item
    mechaPreviewVisible.value = true
  }

  function handleMechaPreviewAfterLeave(): void {
    if (!mechaPreviewVisible.value) {
      mechaPreviewAsset.value = null
    }
  }

  function openShellPreview(item: environment.ManagedAsset, expandCode = false): void {
    shellPreviewAsset.value = item
    shellPreviewExpandCode.value = expandCode
    shellPreviewVisible.value = true
  }

  function handleShellPreviewAfterLeave(): void {
    if (!shellPreviewVisible.value) {
      shellPreviewAsset.value = null
      shellPreviewExpandCode.value = false
    }
  }

  function resetAssetPreviews(): void {
    mechaPreviewVisible.value = false
    mechaPreviewAsset.value = null
    shellPreviewVisible.value = false
    shellPreviewAsset.value = null
    shellPreviewExpandCode.value = false
    closeAssetContextMenu()
  }

  // =============== 机甲与球壳菜单 ===============
  // 目标与菜单位置在打开时冻结，执行动作前先收起菜单，避免跨标签误用当前列表。
  const shellQuickImport = ref({visible: false, name: '', code: '', isSubmitting: false})

  const assetContextMenuOptions = computed<DropdownOption[]>(() => {
    const target = assetContextMenu.value.target
    if (!target) return []
    switch (target.kind) {
      case 'mecha-space':
        return [
          {label: '导入机甲文件 (.mecha)', key: 'mecha-import'},
          {type: 'divider', key: 'mecha-space-div'},
          {label: '重新扫描机甲', key: 'mecha-sync'},
          {label: '打开机甲目录', key: 'mecha-open-dir'},
          {label: '选择机甲目录', key: 'mecha-select-dir'},
        ]
      case 'mecha':
        return [
          {label: '预览机甲', key: 'mecha-preview'},
          {label: '打开机甲目录', key: 'mecha-open-dir'},
          {type: 'divider', key: 'mecha-danger-div'},
          {label: '删除机甲', key: 'mecha-delete', props: {style: 'color: var(--ds-error);'}},
        ]
      case 'shell-space':
        return [
          {label: '导入球壳文件 (.txt)', key: 'shell-import'},
          {label: '粘贴球壳码 (DYBP:)', key: 'shell-quick-import'},
          {type: 'divider', key: 'shell-space-div'},
          {label: '重新扫描球壳', key: 'shell-sync'},
          {label: '打开球壳目录', key: 'shell-open-dir'},
        ]
      case 'shell':
        return [
          {label: '3D 预览球壳', key: 'shell-preview'},
          {label: '复制球壳码', key: 'shell-copy'},
          {label: '查看球壳码原文', key: 'shell-view-code'},
          {label: '打开球壳目录', key: 'shell-open-dir'},
          {type: 'divider', key: 'shell-danger-div'},
          {label: '删除球壳', key: 'shell-delete', props: {style: 'color: var(--ds-error);'}},
        ]
    }
  })

  function openAssetContextMenu(event: MouseEvent, target: AssetMenuTarget): void {
    event.preventDefault()
    event.stopPropagation()
    closeResourceMenu()
    assetContextMenu.value = {visible: false, x: event.clientX, y: event.clientY, target}
    void nextTick(() => { assetContextMenu.value.visible = true })
  }

  function closeAssetContextMenu(): void {
    assetContextMenu.value.visible = false
  }

  // =============== 导入与删除确认 ===============
  // 草稿校验失败时保留输入，删除确认捕获打开时的资源，仅关闭同一份资源的预览。
  function openShellQuickImport(): void {
    shellQuickImport.value = {visible: true, name: '', code: '', isSubmitting: false}
  }

  async function submitShellQuickImport(): Promise<boolean> {
    const name = shellQuickImport.value.name.trim()
    const code = shellQuickImport.value.code.trim()
    if (!name) {
      message.warning('请输入球壳名称')
      return false
    }
    if (!code) {
      message.warning('请粘贴 DYBP: 戴森球壳编码')
      return false
    }
    shellQuickImport.value.isSubmitting = true
    try {
      await env.quickImportShell(name, code)
      shellQuickImport.value.visible = false
      return true
    } catch {
      return false
    } finally {
      shellQuickImport.value.isSubmitting = false
    }
  }

  function confirmDeleteMecha(item: environment.ManagedAsset): void {
    dialogs.openConfirmDialog({
      title: '删除机甲',
      content: `确定删除机甲「${item.name}」（${item.fileName}）？文件将从机甲目录中移除。`,
      positiveText: '删除机甲',
      isDanger: true,
      submit: async () => {
        await env.deleteMecha(item.id)
        if (mechaPreviewAsset.value?.id === item.id) mechaPreviewVisible.value = false
      },
    })
  }

  function confirmDeleteShell(item: environment.ManagedAsset): void {
    dialogs.openConfirmDialog({
      title: '删除球壳',
      content: `确定删除球壳「${item.name}」（${item.fileName}）？该球壳文件将从本机球壳库移除。`,
      positiveText: '删除球壳',
      isDanger: true,
      submit: async () => {
        await env.deleteShell(item.id)
        if (shellPreviewAsset.value?.id === item.id) {
          shellPreviewVisible.value = false
        }
      },
    })
  }

  async function handleAssetContextMenuSelect(key: string | number): Promise<void> {
    const action = String(key)
    const target = assetContextMenu.value.target
    closeAssetContextMenu()
    if (!target) return
    switch (action) {
      case 'mecha-import':
        return env.selectAndImportMechas()
      case 'mecha-sync':
        return env.syncEnvironmentResources('mecha')
      case 'mecha-open-dir':
        return env.openMechaDirectory()
      case 'mecha-select-dir':
        return env.selectAndSetEnvironmentRootDirectory('mecha')
      case 'mecha-preview':
        if (target.kind === 'mecha') openMechaPreview(target.item)
        return
      case 'mecha-delete':
        if (target.kind === 'mecha') confirmDeleteMecha(target.item)
        return
      case 'shell-import':
        return env.selectAndImportShellFiles()
      case 'shell-quick-import':
        openShellQuickImport()
        return
      case 'shell-sync':
        return env.syncEnvironmentResources('shell')
      case 'shell-open-dir':
        return env.openShellDirectory()
      case 'shell-preview':
        if (target.kind === 'shell') openShellPreview(target.item, false)
        return
      case 'shell-copy':
        if (target.kind === 'shell') return env.copyShellCode(target.item.id)
        return
      case 'shell-view-code':
        if (target.kind === 'shell') openShellPreview(target.item, true)
        return
      case 'shell-delete':
        if (target.kind === 'shell') confirmDeleteShell(target.item)
        return
    }
  }

  return {
    assetContextMenu, assetContextMenuOptions, openAssetContextMenu, closeAssetContextMenu, handleAssetContextMenuSelect,
    mechaPreviewVisible, mechaPreviewAsset, openMechaPreview, handleMechaPreviewAfterLeave, confirmDeleteMecha,
    shellPreviewVisible, shellPreviewAsset, shellPreviewExpandCode, openShellPreview, handleShellPreviewAfterLeave,
    confirmDeleteShell, shellQuickImport, openShellQuickImport, submitShellQuickImport, resetAssetPreviews,
  }
}
