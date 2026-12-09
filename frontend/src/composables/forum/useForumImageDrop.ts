import {useMessage} from 'naive-ui'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref} from 'vue'
import {prepareForumDroppedImages, stageForumDroppedImages} from '../../services/forum'
import {
  claimDomFileDrop,
  hasDraggedFiles,
  retainWailsFileDrop,
  type ResolvedDroppedFiles,
} from '../../services/wails-file-drop'
import type {ForumSelectedLocalFile} from '../../types/forum'
import {formatErrorMessage} from '../../utils/format'
import {formatForumByteLimit, forumLimits} from './useForumLimits'

// =============== 论坛编辑器图片拖入组合式逻辑 ===============
// 说明：统一承接发帖工作台与回复输入框的外部图片拖入交互、拖放高亮状态防闪烁、Wails 真实路径优先校验、
//       无路径时的二进制回退暂存，以及格式/体积/配额边界提示。
// 边界：仅响应携带外部 Files 的拖放，绝不拦截 TipTap 内部文本或资源块拖拽；失活/卸载时自动清理未决认领。

const IMAGE_EXTENSION_RE = /\.(?:jpe?g|png|gif|webp)$/i
const SUPPORTED_IMAGE_MIMES = new Set(['image/jpeg', 'image/png', 'image/gif', 'image/webp'])

export interface UseForumImageDropOptions {
  /** 当前是否允许接收图片拖入（禁用、提交中、纯文本模式、裁剪封面或弹窗打开时返回 false） */
  readonly enabled: () => boolean
  /** 返回当前剩余可绑定的空闲槽位列表（例如 ['image2', 'image3']） */
  readonly getFreeSlots: () => string[]
  /** 当前编辑器允许的最大图片总数（按服务端配置动态生效） */
  readonly getMaxImages: () => number
  /** 可选：当前单张图片体积上限（字节），缺省时读取全局动态限制配置 */
  readonly getMaxImageBytes?: () => number
  /** 校验通过后回调，负责写入 bindings.images 并向正文插入资源块节点 */
  readonly onInsertFiles: (files: ForumSelectedLocalFile[], dropPos?: number | null) => void
  /** 可选：判断当前事件是否位于子级专属拖放区（如帖子封面区），命中时主动让出避免双重高亮 */
  readonly shouldIgnoreTarget?: (target: EventTarget | null) => boolean
  /** 可选：根据松手坐标计算编辑器正文插入位置 */
  readonly resolveDropPos?: (clientX: number, clientY: number) => number | null
}

function isSupportedImagePath(path: string): boolean {
  return IMAGE_EXTENSION_RE.test(path.trim())
}

function isSupportedImageFile(file: File): boolean {
  if (file.type && SUPPORTED_IMAGE_MIMES.has(file.type.toLowerCase())) {
    return true
  }
  return IMAGE_EXTENSION_RE.test(file.name.trim())
}

function readFileAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const raw = typeof reader.result === 'string' ? reader.result : ''
      const commaIndex = raw.indexOf(',')
      const encoded = commaIndex >= 0 ? raw.slice(commaIndex + 1).trim() : raw.trim()
      if (!encoded) {
        reject(new Error(`无法读取图片（${file.name || '未命名图片'}）`))
        return
      }
      resolve(encoded)
    }
    reader.onerror = () => {
      reject(new Error(`无法读取图片（${file.name || '未命名图片'}）`))
    }
    reader.readAsDataURL(file)
  })
}

export function useForumImageDrop(options: UseForumImageDropOptions) {
  const message = useMessage()
  const isDragOver = ref(false)
  const isImporting = ref(false)
  const remainingSlots = computed(() => options.getFreeSlots().length)
  const isLimitReached = computed(() => remainingSlots.value <= 0)

  let dragDepth = 0
  let inactive = false
  let disposeRuntimeBridge: (() => void) | null = null
  let cancelPendingClaim: (() => void) | null = null

  function resetDragState(): void {
    dragDepth = 0
    isDragOver.value = false
  }

  function resolveMaxImageBytes(): number {
    return options.getMaxImageBytes?.() ?? forumLimits.value.files.maxImageBytes
  }

  function reportPartialSkip(
    insertedCount: number,
    skippedNonImages: number,
    skippedOversize: number,
    overflowCount: number,
  ): void {
    const parts: string[] = []
    if (skippedNonImages > 0) parts.push(`忽略 ${skippedNonImages} 个非图片文件`)
    if (skippedOversize > 0) parts.push(`跳过 ${skippedOversize} 张超过 ${formatForumByteLimit(resolveMaxImageBytes())} 的图片`)
    if (overflowCount > 0) parts.push(`${overflowCount} 张超出上限（最多 ${options.getMaxImages()} 张）`)
    if (!parts.length) return
    message.warning(`已插入 ${insertedCount} 张图片，${parts.join('，')}`)
  }

  async function processDroppedPayload(payload: ResolvedDroppedFiles, dropPos: number | null): Promise<void> {
    if (inactive || !options.enabled() || isImporting.value) return
    const freeSlots = options.getFreeSlots()
    if (!freeSlots.length) {
      message.warning(`最多只能插入 ${options.getMaxImages()} 张图片`)
      return
    }

    isImporting.value = true
    try {
      // 优先走 Wails 原生解析的本机真实路径：零拷贝且与本地草稿箱无缝兼容。
      if (payload.paths.length > 0) {
        const imagePaths = payload.paths.filter(isSupportedImagePath)
        const skippedNonImages = payload.paths.length - imagePaths.length
        if (!imagePaths.length) {
          message.warning('正文仅支持拖入 JPEG、PNG、GIF、WebP 格式的图片')
          return
        }
        const acceptedPaths = imagePaths.slice(0, freeSlots.length)
        const overflowCount = imagePaths.length - acceptedPaths.length
        const result = await prepareForumDroppedImages(acceptedPaths, freeSlots.length)
        if (inactive || !result.files.length) return
        options.onInsertFiles(result.files, dropPos)
        reportPartialSkip(result.files.length, skippedNonImages, 0, overflowCount)
        return
      }

      // 回退通道：拖入来源为浏览器内存图片或非桌面运行时，读取二进制交由 Go 校验暂存。
      if (payload.files.length > 0) {
        const maxImageBytes = resolveMaxImageBytes()
        const maxImageLabel = formatForumByteLimit(maxImageBytes)
        const validFiles: File[] = []
        let skippedNonImages = 0
        let skippedOversize = 0
        for (const file of payload.files) {
          if (!isSupportedImageFile(file)) {
            skippedNonImages += 1
            continue
          }
          if (file.size <= 0 || file.size > maxImageBytes) {
            skippedOversize += 1
            continue
          }
          validFiles.push(file)
        }
        if (!validFiles.length) {
          if (skippedOversize > 0 && skippedNonImages === 0) {
            message.warning(`单张图片不能超过 ${maxImageLabel}`)
          } else if (skippedOversize > 0) {
            message.warning(`拖入的图片超出 ${maxImageLabel} 上限或包含不支持的文件格式`)
          } else {
            message.warning('正文仅支持拖入 JPEG、PNG、GIF、WebP 格式的图片')
          }
          return
        }
        const acceptedFiles = validFiles.slice(0, freeSlots.length)
        const overflowCount = validFiles.length - acceptedFiles.length
        const encoded = await Promise.all(
          acceptedFiles.map(async (file) => ({
            name: file.name || 'image.png',
            contentBase64: await readFileAsBase64(file),
          })),
        )
        if (inactive) return
        const result = await stageForumDroppedImages(encoded, freeSlots.length)
        if (inactive || !result.files.length) return
        options.onInsertFiles(result.files, dropPos)
        reportPartialSkip(result.files.length, skippedNonImages, skippedOversize, overflowCount)
      }
    } catch (error) {
      message.error(formatErrorMessage(error))
    } finally {
      isImporting.value = false
    }
  }

  function handleDragEnter(event: DragEvent): void {
    if (!options.enabled() || !hasDraggedFiles(event)) return
    if (options.shouldIgnoreTarget?.(event.target)) {
      resetDragState()
      return
    }
    event.preventDefault()
    dragDepth += 1
    isDragOver.value = true
  }

  function handleDragOver(event: DragEvent): void {
    if (!options.enabled() || !hasDraggedFiles(event)) return
    if (options.shouldIgnoreTarget?.(event.target)) {
      resetDragState()
      return
    }
    event.preventDefault()
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = 'copy'
    }
    isDragOver.value = true
  }

  function handleDragLeave(event: DragEvent): void {
    if (!hasDraggedFiles(event)) return
    if (options.shouldIgnoreTarget?.(event.target)) {
      resetDragState()
      return
    }
    const current = event.currentTarget as HTMLElement | null
    const related = event.relatedTarget as Node | null
    if (!related || (current && !current.contains(related))) {
      resetDragState()
      return
    }
    dragDepth = Math.max(0, dragDepth - 1)
    if (dragDepth === 0) {
      isDragOver.value = false
    }
  }

  function handleDrop(event: DragEvent): void {
    resetDragState()
    if (!hasDraggedFiles(event)) return
    if (options.shouldIgnoreTarget?.(event.target)) return
    event.preventDefault()
    if (!options.enabled() || isImporting.value) return

    const dropPos = options.resolveDropPos?.(event.clientX, event.clientY) ?? null
    cancelPendingClaim?.()
    cancelPendingClaim = claimDomFileDrop(event, (payload) => {
      cancelPendingClaim = null
      void processDroppedPayload(payload, dropPos)
    })
  }

  onMounted(() => {
    inactive = false
    disposeRuntimeBridge = retainWailsFileDrop()
    window.addEventListener('dragend', resetDragState)
    window.addEventListener('blur', resetDragState)
  })

  onActivated(() => {
    inactive = false
  })

  onDeactivated(() => {
    inactive = true
    resetDragState()
    cancelPendingClaim?.()
    cancelPendingClaim = null
  })

  onBeforeUnmount(() => {
    inactive = true
    resetDragState()
    cancelPendingClaim?.()
    cancelPendingClaim = null
    window.removeEventListener('dragend', resetDragState)
    window.removeEventListener('blur', resetDragState)
    disposeRuntimeBridge?.()
    disposeRuntimeBridge = null
  })

  return {
    isDragOver,
    isImporting,
    remainingSlots,
    isLimitReached,
    handleDragEnter,
    handleDragOver,
    handleDragLeave,
    handleDrop,
    resetDragState,
  }
}
