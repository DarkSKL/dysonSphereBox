import {useMessage} from 'naive-ui'
import {computed, ref, type Ref} from 'vue'
import type {environment} from '../../../wailsjs/go/models'
import {claimDomFileDrop, hasDraggedFiles, retainWailsFileDrop, subscribeWailsFileDrop} from '../../services/wails-file-drop'
import {useInTheme} from '../../services/theme/port'
import type {useEnvironmentState} from './useEnvironmentState'

type DragState = Pick<ReturnType<typeof useEnvironmentState>, 'activeTab' | 'currentBlueprintParentId' | 'importMod' | 'moveBlueprint'>

// =============== 资源拖放 ===============
// 说明：外部模组文件只接受原生回调中的磁盘路径，内部蓝图移动只接受本页发起的资源标识。
// 边界：注册和释放时点由缓存页面统一控制，拖放本身不发起目录扫描或改写权限策略。
export function useEnvironmentDragDrop(env: DragState, isPageActive: Readonly<Ref<boolean>>) {
  const message = useMessage()
  const embedded = useInTheme()
  let releaseClaim: (() => void) | undefined
  const {activeTab, currentBlueprintParentId} = env

  // =============== 模组文件拖入 ===============
  // 说明：拖入 .zip 或裸 .dll 时显示蒙版，真实路径只信任 Wails OnFileDrop 回调，并复用资源库导入规则。
  // 边界：页面被 KeepAlive 缓存或不在模组标签时忽略拖入，不支持的扩展名不会提交给后端。
  const modDragDepth = ref(0)
  const isModDragActive = computed(() => modDragDepth.value > 0)
  const isImportingDroppedMod = ref(false)

  const importDroppedModPaths = async (paths: string[]): Promise<void> => {
    if (!isPageActive.value || activeTab.value !== 'mods' || isImportingDroppedMod.value) {
      return
    }
    const modPaths = paths.filter((path) => {
      const lower = path.toLowerCase()
      return lower.endsWith('.zip') || lower.endsWith('.dll')
    })
    if (modPaths.length === 0) {
      message.warning('只支持拖入 .zip 压缩包或 .dll 模组文件导入。')
      return
    }
    isImportingDroppedMod.value = true
    try {
      await env.importMod(modPaths)
    } catch {
      // 导入失败已由 importMod 提示
    } finally {
      isImportingDroppedMod.value = false
    }
  }

  const handleModDragEnter = (event: DragEvent): void => {
    if (!hasDraggedFiles(event)) return
    event.preventDefault()
    modDragDepth.value += 1
  }

  const handleModDragOver = (event: DragEvent): void => {
    if (!hasDraggedFiles(event)) return
    event.preventDefault()
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = 'copy'
    }
  }

  const handleModDragLeave = (event: DragEvent): void => {
    if (!hasDraggedFiles(event)) return
    modDragDepth.value = Math.max(0, modDragDepth.value - 1)
  }

  const resetModDrag = (): void => {
    modDragDepth.value = 0
  }

  const handleModDrop = (event: DragEvent): void => {
    event.preventDefault()
    resetModDrag()
    if (embedded && hasDraggedFiles(event)) {
      // 两个资源库同屏时只允许实际接收拖放的那一份处理文件。
      releaseClaim?.()
      releaseClaim = claimDomFileDrop(event, ({paths}) => { if (paths.length) void importDroppedModPaths(paths) })
    }
  }

  // KeepAlive 首次挂载也会激活，只保留一份全局订阅。
  let disposeFileDrop: (() => void) | null = null
  const registerFileDrop = (): void => {
    if (disposeFileDrop) return
    disposeFileDrop = embedded ? retainWailsFileDrop() : subscribeWailsFileDrop((_x, _y, paths) => {
      void importDroppedModPaths(paths)
    })
  }
  const unregisterFileDrop = (): void => {
    releaseClaim?.()
    releaseClaim = undefined
    disposeFileDrop?.()
    disposeFileDrop = null
  }

  // =============== 蓝图拖拽移动 ===============
  // 说明：卡片可拖入文件夹或面包屑，页面只传递资源 ID 和目标父级 ID。
  // 边界：循环移动、启用迁移和文件失败由后端校验并返回错误。
  const draggedBlueprintId = ref('')
  const blueprintDropTargetId = ref<string | null>(null)
  let isMovingBlueprint = false

  const startBlueprintDrag = (event: DragEvent, item: environment.EnvironmentBlueprintItem): void => {
    draggedBlueprintId.value = item.id
    blueprintDropTargetId.value = null
    event.dataTransfer?.setData('text/plain', item.id)
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'move'
    }
  }

  const clearBlueprintDrag = (): void => {
    draggedBlueprintId.value = ''
    blueprintDropTargetId.value = null
  }

  const markBlueprintDropTarget = (event: DragEvent, targetParentId: string): void => {
    if (!draggedBlueprintId.value || draggedBlueprintId.value === targetParentId) {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    blueprintDropTargetId.value = targetParentId
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = 'move'
    }
  }

  const clearBlueprintDropTarget = (event: DragEvent): void => {
    event.stopPropagation()
    blueprintDropTargetId.value = null
  }

  const isBlueprintDropTarget = (targetParentId: string): boolean => (
    Boolean(draggedBlueprintId.value) && blueprintDropTargetId.value === targetParentId
  )

  const dropBlueprint = async (event: DragEvent, targetParentId: string): Promise<void> => {
    event.preventDefault()
    event.stopPropagation()
    const itemId = draggedBlueprintId.value
    clearBlueprintDrag()
    if (!itemId || isMovingBlueprint || itemId === targetParentId || targetParentId === currentBlueprintParentId.value) {
      return
    }
    isMovingBlueprint = true
    try {
      await env.moveBlueprint(itemId, targetParentId)
    } catch {
      // 移动失败已由 moveBlueprint 提示
    } finally {
      isMovingBlueprint = false
    }
  }

  return {
    isModDragActive, isImportingDroppedMod, handleModDragEnter, handleModDragOver, handleModDragLeave, handleModDrop,
    registerFileDrop, unregisterFileDrop, resetModDrag,
    draggedBlueprintId, startBlueprintDrag, clearBlueprintDrag, markBlueprintDropTarget, clearBlueprintDropTarget,
    isBlueprintDropTarget, dropBlueprint,
  }
}
