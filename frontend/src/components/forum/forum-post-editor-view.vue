<script setup lang="ts">
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ChevronDown,
  ChevronsRight,
  Columns2,
  FileArchive,
  FileCode2,
  ImagePlus,
  Maximize2,
  MoreHorizontal,
  Package,
  PanelRight,
  Plus,
  Save,
  Send,
  Trash2,
  X,
} from '@lucide/vue'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import Table from '@tiptap/extension-table'
import TableCell from '@tiptap/extension-table-cell'
import TableHeader from '@tiptap/extension-table-header'
import TableRow from '@tiptap/extension-table-row'
import StarterKit from '@tiptap/starter-kit'
import {EditorContent, useEditor} from '@tiptap/vue-3'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import {accountUser, defaultAvatarUrl, resolveAvatarUrl} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {
  buildForumMediaUrl,
  releaseForumLocalPreviews,
  selectForumImages,
  selectForumResourceFile,
  selectForumVideo,
} from '../../services/forum'
import type {
  ForumBlueprintDraft,
  ForumCategory,
  ForumModDraft,
  ForumResource,
  ForumSelectedLocalFile,
} from '../../types/forum'
import {
  buildForumPreviewSegments,
  extractReferencedResourceSlots,
  hasMarkdownTable,
  isNumericResourceSlot,
  isTakenDownSlot,
  markdownToTiptapHtml,
  tiptapDocToMarkdown,
} from '../../utils/forum-markdown'
import {formatErrorMessage, formatFileSize} from '../../utils/format'
import ForumBlueprintModal from './forum-blueprint-modal.vue'
import ForumCoverPicker from './forum-cover-picker.vue'
import ForumEditorBubbleMenu, {type BubbleSourceAction} from './forum-editor-bubble-menu.vue'
import ForumEditorInspector from './forum-editor-inspector.vue'
import ForumEditorOutline from './forum-editor-outline.vue'
import ForumEditorToolbar from './forum-editor-toolbar.vue'
import type {
  DocAttachmentItem,
  DocEditorMode,
  DocOutlineHeading,
  DocOutlineTab,
  DocPublishCheckItem,
  DocSelectableCategory,
  DocWidthMode,
  ForumPostDraftModel,
} from './forum-editor-types'
import {
  extractOutlineFromMarkdown,
  extractOutlineFromProseMirrorDoc,
  resolveForumCategoryTone,
} from './forum-editor-types'
import ForumModPickerModal from './forum-mod-picker-modal.vue'
import {ForumResourceNode} from './forum-resource-node'
import ForumSavePickerModal from './forum-save-picker-modal.vue'

// =============== 社区论坛发帖与编辑工作台（金山文档风宽屏三栏架构） ===============
// 说明：参考金山文档的轻盈全屏文档体验：顶部双层固定控制区（文档标题操作栏 + 居中单行格式工具条），下方三栏自适应（左侧可折叠目录/附件栏 + 居中无框文档画布 + 宽屏右侧发布设置与检查器）。
// 交互：完整承接新建发帖、草稿续写、已发帖编辑与驳回重提；支持可视化 / Markdown 分屏预览切换、标准 / 宽幅页宽切换、目录点击定位与 Ctrl+S 快捷存草稿。
// 边界：所有提交与草稿状态由父级 useForumState 持有；不暴露底层 [[resource:...]] 语法给可视化作者；窄窗口自动将左右辅助栏转为浮层或折叠态，保证正文写作宽度。

export type {ForumPostDraftModel}

const props = defineProps<{
  readonly draft: ForumPostDraftModel
  readonly enabledCategories: ForumCategory[]
  readonly backLabel: string
}>()

const emit = defineEmits<{
  (event: 'back'): void
  (event: 'reset'): void
  (event: 'save-draft'): void
  (event: 'submit'): void
  (event: 'retry-load'): void
  (event: 'remove-plain-resource', resourceId: number): void
}>()

const MAX_IMAGES = 8
const MAX_TITLE_CHARS = 120
const MAX_BODY_CHARS = 10000
const WIDTH_MODE_STORAGE_KEY = 'dsbox:forum-editor-width-mode'

const message = useMessage()

// =============== 容器响应式宽度与三栏布局控制 ===============
// 说明：监听编辑器根容器真实宽度（而非仅 window 宽度），以便在应用侧边栏展开/收起时精准适配三栏与工具条密度。
const studioRootRef = ref<HTMLElement | null>(null)
const canvasHostRef = ref<HTMLElement | null>(null)
const canvasScrollRef = ref<HTMLElement | null>(null)
const titleTextareaRef = ref<HTMLTextAreaElement | null>(null)
const sourceTextareaRef = ref<HTMLTextAreaElement | null>(null)
const coverPickerRef = ref<InstanceType<typeof ForumCoverPicker> | null>(null)

const studioWidth = ref(1440)
const leftUserToggled = ref(false)
const rightUserToggled = ref(false)
const leftOpen = ref(true)
const rightOpen = ref(true)
const outlineTab = ref<DocOutlineTab>('outline')

function readInitialWidthMode(): DocWidthMode {
  try {
    return localStorage.getItem(WIDTH_MODE_STORAGE_KEY) === 'wide' ? 'wide' : 'standard'
  } catch {
    return 'standard'
  }
}
const widthMode = ref<DocWidthMode>(readInitialWidthMode())

const compactInsert = computed(() => studioWidth.value < 1080)
const leftIsOverlay = computed(() => studioWidth.value < 960)
const rightIsOverlay = computed(() => studioWidth.value < 1320)
const paperLayoutWidth = computed(() => (
  !isPlainMode.value && editorMode.value === 'source' && showSourcePreview.value
    ? 1380
    : widthMode.value === 'wide'
      ? 1120
      : 820
))

const canvasSideMargin = computed(() => {
  const rightDocked = rightOpen.value && !rightIsOverlay.value ? 288 : 0
  const canvasWidth = Math.max(0, studioWidth.value - rightDocked)
  return (canvasWidth - paperLayoutWidth.value) / 2
})

// 说明：当左侧悬浮目录卡片展开且画布居中后的左侧自然留白不足以避开卡片时，为滚动区补充左内边距避免正文被遮挡。
const floatingOutlineNeedsClearance = computed(() => (
  leftOpen.value && !leftIsOverlay.value && canvasSideMargin.value < 262
))

// 说明：当左侧目录折叠且画布左侧留白不足以避开左上角「目录」唤出按钮时，为滚动区增加顶部避让，避免遮挡帖子大标题。
const reopenButtonNeedsClearance = computed(() => (
  !leftOpen.value && canvasSideMargin.value < 96
))

let resizeObserver: ResizeObserver | null = null

function syncAutoPanelVisibility(width: number): void {
  if (!leftUserToggled.value) {
    leftOpen.value = width >= 980
  }
  if (!rightUserToggled.value) {
    rightOpen.value = width >= 1320
  }
}

function toggleLeftPanel(): void {
  leftUserToggled.value = true
  leftOpen.value = !leftOpen.value
}

function toggleRightPanel(): void {
  rightUserToggled.value = true
  rightOpen.value = !rightOpen.value
}

function toggleWidthMode(): void {
  widthMode.value = widthMode.value === 'standard' ? 'wide' : 'standard'
  try {
    localStorage.setItem(WIDTH_MODE_STORAGE_KEY, widthMode.value)
  } catch {
    // 本地存储不可用时仅保留当前会话页宽
  }
}

// =============== 编辑状态、作者资料与文案映射 ===============
const editorMode = ref<DocEditorMode>('wysiwyg')
const showSourcePreview = ref(true)
const reviewNoticeDismissed = ref(false)
const blueprintModalOpen = ref(false)
const modModalOpen = ref(false)
const saveModalOpen = ref(false)
const linkModalOpen = ref(false)
const linkUrlInput = ref('')
const clearConfirmOpen = ref(false)
const activeHeadingId = ref('')
const outlineHeadings = ref<DocOutlineHeading[]>([])
const failedPreviewUrls = ref<Record<string, boolean>>({})
const isActive = ref(true)
let syncingFromEditor = false
let headingHighlightTimer: ReturnType<typeof setTimeout> | null = null

function markPreviewImageFailed(url?: string): void {
  if (!url || failedPreviewUrls.value[url]) return
  failedPreviewUrls.value = {...failedPreviewUrls.value, [url]: true}
}

const isEditing = computed(() => props.draft.editingPostId > 0)
const isRejectedEdit = computed(() => isEditing.value && props.draft.editingStatus === 'rejected')
const isPlainMode = computed(() => props.draft.bodyFormat === 'plain')
const titleCharCount = computed(() => Array.from(props.draft.title || '').length)
const bodyCharCount = computed(() => Array.from(props.draft.body || '').length)

const estimatedReadMinutes = computed(() => {
  const plainLen = (props.draft.body || '')
    .replace(/\[\[resource:[^\]]+\]\]/g, '')
    .replace(/[#>*`~\-[\]()]/g, '')
    .replace(/\s+/g, '')
    .length
  if (plainLen === 0) return 0
  return Math.max(1, Math.ceil(plainLen / 380))
})

const authorDisplayName = computed(() => accountUser.value?.nickName || accountUser.value?.userName || '当前创作者')
const authorAvatarUrl = computed(() => {
  const raw = accountUser.value?.headerImg
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
})

function handleAvatarError(event: Event): void {
  const img = event.currentTarget as HTMLImageElement | null
  if (img && img.src !== defaultAvatarUrl) img.src = defaultAvatarUrl
}

const statusBadge = computed<{text: string; tone: 'neutral' | 'warn' | 'error' | 'brand'}>(() => {
  if (!isEditing.value) {
    return props.draft.localDraftId > 0
      ? {text: `草稿 #${props.draft.localDraftId}`, tone: 'brand'}
      : {text: '新建帖子', tone: 'neutral'}
  }
  if (props.draft.editingStatus === 'rejected') return {text: '审核未通过', tone: 'error'}
  if (props.draft.editingStatus === 'pending') return {text: '待审修改', tone: 'warn'}
  return {text: '编辑中', tone: 'brand'}
})

const submitLabel = computed(() => {
  if (props.draft.lastError) return '重试提交'
  if (props.draft.editingStatus === 'rejected') return '重新提交审核'
  if (isEditing.value) return '保存修改'
  return '发布帖子'
})

const existingCoverUrl = computed(() => (
  isEditing.value && props.draft.editingOriginalCoverId > 0
    ? buildForumMediaUrl(props.draft.editingOriginalCoverId)
    : ''
))

const activeCoverUrl = computed(() => {
  if (props.draft.coverJpeg) return `data:image/jpeg;base64,${props.draft.coverJpeg}`
  if (existingCoverUrl.value && props.draft.coverAction !== 'remove') return existingCoverUrl.value
  return ''
})

const canRestoreCover = computed(() => Boolean(
  existingCoverUrl.value && (props.draft.coverJpeg || props.draft.coverAction === 'remove'),
))

const selectableCategories = computed<DocSelectableCategory[]>(() => {
  const list: DocSelectableCategory[] = props.enabledCategories.map((item) => ({
    id: item.id,
    name: item.name,
    code: item.code,
    sort: item.sort,
  }))
  const orig = props.draft.editingOriginalCategory
  if (isEditing.value && orig && orig.id > 0 && !list.some((item) => item.id === orig.id)) {
    list.unshift({
      id: orig.id,
      name: `${orig.name}（原分类，已停用）`,
      code: orig.code,
      sort: orig.sort,
      disabledHint: true,
    })
  }
  return list
})

const selectedCategory = computed(() => (
  selectableCategories.value.find((item) => item.id === props.draft.categoryId) ?? null
))

const categoryDropdownOptions = computed(() => selectableCategories.value.map((item) => ({
  label: item.name,
  key: item.id,
})))

const moreMenuOptions = [
  {label: '清空当前草稿内容', key: 'clear'},
]

const pickerResetKey = computed(() => `${props.draft.editingPostId}:${props.draft.localDraftId}:${props.draft.requestId}`)

// =============== 资源引用统计、附件列表与发布前实时检查 ===============
const referencedSlots = computed(() => new Set(extractReferencedResourceSlots(props.draft.body || '')))

const activeRemoteResources = computed<Array<{slot: string; resource: ForumResource}>>(() => {
  const remoteMap = props.draft.bindings.remote
  if (!remoteMap) return []
  const items: Array<{slot: string; resource: ForumResource}> = []
  for (const slot of referencedSlots.value) {
    if (!isNumericResourceSlot(slot)) continue
    const res = remoteMap[slot]
    if (res) items.push({slot, resource: res})
  }
  return items
})

const remoteImageCount = computed(() => activeRemoteResources.value.filter((item) => item.resource.type === 'image').length)
const imageCount = computed(() => Object.keys(props.draft.bindings.images).length + remoteImageCount.value)
const activeRemoteVideo = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'video')?.resource ?? null)
const activeRemoteBlueprint = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'blueprint')?.resource ?? null)
const activeRemoteMod = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'mod')?.resource ?? null)
const activeRemoteSave = computed(() => activeRemoteResources.value.find((item) => item.resource.type === 'save')?.resource ?? null)

const hasVideo = computed(() => Boolean(props.draft.bindings.video || activeRemoteVideo.value))
const hasBlueprint = computed(() => Boolean(props.draft.bindings.blueprint || activeRemoteBlueprint.value))
const hasMod = computed(() => Boolean(props.draft.bindings.mod || activeRemoteMod.value))
const hasSave = computed(() => Boolean(props.draft.bindings.save || activeRemoteSave.value))

const videoLabel = computed(() => props.draft.bindings.video?.name || activeRemoteVideo.value?.name || '')
const blueprintLabel = computed(() => props.draft.bindings.blueprint?.name || activeRemoteBlueprint.value?.name || '')
const modLabel = computed(() => props.draft.bindings.mod?.label || activeRemoteMod.value?.name || '')
const saveLabel = computed(() => props.draft.bindings.save?.name || activeRemoteSave.value?.name || '')

function normalizeResourceKind(type: string): DocAttachmentItem['kind'] {
  if (type === 'image' || type === 'video' || type === 'blueprint' || type === 'mod' || type === 'save') return type
  return 'unknown'
}

const attachmentItems = computed<DocAttachmentItem[]>(() => {
  const items: DocAttachmentItem[] = []
  if (isPlainMode.value) {
    for (const res of props.draft.plainKeepResources) {
      items.push({
        slot: String(res.id),
        kind: normalizeResourceKind(res.type),
        label: res.name || resourceKindLabel(res.type),
        detail: (res.size ?? 0) > 0 ? formatFileSize(res.size ?? 0) : resourceKindLabel(res.type),
        referenced: true,
        isRemote: true,
      })
    }
    return items
  }

  for (let i = 1; i <= MAX_IMAGES; i++) {
    const slot = `image${i}`
    const file = props.draft.bindings.images[slot]
    if (file) {
      items.push({
        slot,
        kind: 'image',
        label: file.name,
        detail: `本地图片 · ${formatFileSize(file.size)}`,
        referenced: referencedSlots.value.has(slot),
        isRemote: false,
        previewUrl: file.previewUrl,
      })
    }
  }
  if (props.draft.bindings.video) {
    items.push({
      slot: 'video',
      kind: 'video',
      label: props.draft.bindings.video.name,
      detail: `MP4 视频 · ${formatFileSize(props.draft.bindings.video.size)}`,
      referenced: referencedSlots.value.has('video'),
      isRemote: false,
    })
  }
  if (props.draft.bindings.blueprint) {
    items.push({
      slot: 'blueprint',
      kind: 'blueprint',
      label: props.draft.bindings.blueprint.name,
      detail: props.draft.bindings.blueprint.mode === 'file'
        ? `蓝图文件 · ${formatFileSize(props.draft.bindings.blueprint.file?.size ?? 0)}`
        : '内联蓝图编码',
      referenced: referencedSlots.value.has('blueprint'),
      isRemote: false,
    })
  }
  if (props.draft.bindings.mod) {
    items.push({
      slot: 'mod',
      kind: 'mod',
      label: props.draft.bindings.mod.label,
      detail: props.draft.bindings.mod.mode === 'file'
        ? `模组压缩包 · ${formatFileSize(props.draft.bindings.mod.file?.size ?? 0)}`
        : `Thunderstore${props.draft.bindings.mod.version ? ` v${props.draft.bindings.mod.version}` : ''}`,
      referenced: referencedSlots.value.has('mod'),
      isRemote: false,
    })
  }
  if (props.draft.bindings.save) {
    items.push({
      slot: 'save',
      kind: 'save',
      label: props.draft.bindings.save.name,
      detail: `主存档 · ${formatFileSize(props.draft.bindings.save.size)}`,
      referenced: referencedSlots.value.has('save'),
      isRemote: false,
    })
  }

  for (const {slot, resource} of activeRemoteResources.value) {
    const kind = normalizeResourceKind(resource.type)
    items.push({
      slot,
      kind,
      label: resource.name || `已有${resourceKindLabel(resource.type)}`,
      detail: (resource.size ?? 0) > 0 ? `已上传 · ${formatFileSize(resource.size ?? 0)}` : `已上传${resourceKindLabel(resource.type)}`,
      referenced: true,
      isRemote: true,
      previewUrl: kind === 'image' ? buildForumMediaUrl(resource.id) : undefined,
    })
  }

  for (const slot of referencedSlots.value) {
    if (isTakenDownSlot(slot, props.draft.bindings)) {
      items.push({
        slot,
        kind: 'unknown',
        label: `已下架资源 #${slot}`,
        detail: '需移除后再提交',
        referenced: true,
        isRemote: true,
        isTakenDown: true,
      })
    }
  }

  return items
})

const unreferencedLocalAttachments = computed(() => (
  attachmentItems.value.filter((item) => !item.isRemote && !item.referenced)
))

const publishChecks = computed<DocPublishCheckItem[]>(() => {
  const titleTrimmed = props.draft.title.trim()
  const titleCheck: DocPublishCheckItem = !titleTrimmed
    ? {key: 'title', label: '帖子标题', detail: '请输入标题（最多 120 字）', status: 'pending'}
    : titleCharCount.value > MAX_TITLE_CHARS
      ? {key: 'title', label: '帖子标题', detail: `已超出上限（${titleCharCount.value}/${MAX_TITLE_CHARS}）`, status: 'error'}
      : {key: 'title', label: '帖子标题', detail: `已填写 ${titleCharCount.value} / ${MAX_TITLE_CHARS} 字`, status: 'ok'}

  const catCheck: DocPublishCheckItem = selectedCategory.value
    ? {key: 'category', label: '发布板块', detail: selectedCategory.value.name, status: 'ok'}
    : {key: 'category', label: '发布板块', detail: '请选择所属板块', status: 'pending'}

  const bodyTrimmed = props.draft.body.trim()
  const bodyCheck: DocPublishCheckItem = !bodyTrimmed
    ? {key: 'body', label: '正文内容', detail: '请编写帖子正文', status: 'pending'}
    : bodyCharCount.value > MAX_BODY_CHARS
      ? {key: 'body', label: '正文内容', detail: `已超出上限（${bodyCharCount.value}/${MAX_BODY_CHARS}）`, status: 'error'}
      : {key: 'body', label: '正文内容', detail: `${bodyCharCount.value} / ${MAX_BODY_CHARS} 字符`, status: 'ok'}

  const checks: DocPublishCheckItem[] = [titleCheck, catCheck, bodyCheck]

  if (!isPlainMode.value) {
    const takenDownCount = attachmentItems.value.filter((item) => item.isTakenDown).length
    const unrefCount = unreferencedLocalAttachments.value.length
    if (takenDownCount > 0) {
      checks.push({key: 'resources', label: '正文资源校验', detail: `存在 ${takenDownCount} 项已下架资源，请先移除`, status: 'error'})
    } else if (unrefCount > 0) {
      checks.push({key: 'resources', label: '正文资源校验', detail: `有 ${unrefCount} 项已选附件尚未插入正文`, status: 'error'})
    } else if (imageCount.value > MAX_IMAGES) {
      checks.push({key: 'resources', label: '正文资源校验', detail: `图片数量超过 ${MAX_IMAGES} 张上限`, status: 'error'})
    } else {
      checks.push({
        key: 'resources',
        label: '正文资源校验',
        detail: attachmentItems.value.length > 0 ? `已正常嵌入 ${attachmentItems.value.length} 项资源` : '无异常占位',
        status: 'ok',
      })
    }
  }

  return checks
})

const hasCheckError = computed(() => publishChecks.value.some((item) => item.status === 'error'))

const previewSegments = computed(() => (
  editorMode.value === 'source' && showSourcePreview.value
    ? buildForumPreviewSegments(props.draft.body || '', props.draft.bindings)
    : []
))

// =============== TipTap 文档编辑器实例与大纲同步 ===============
function refreshOutline(): void {
  if (isPlainMode.value) {
    outlineHeadings.value = []
    activeHeadingId.value = ''
    return
  }
  if (editorMode.value === 'wysiwyg' && editor.value) {
    outlineHeadings.value = extractOutlineFromProseMirrorDoc(editor.value.state.doc)
    syncActiveHeadingFromSelection()
  } else {
    outlineHeadings.value = extractOutlineFromMarkdown(props.draft.body || '')
  }
}

function syncActiveHeadingFromSelection(): void {
  const ed = editor.value
  if (!ed || !outlineHeadings.value.length) return
  const cursorPos = ed.state.selection.from
  let matched = outlineHeadings.value[0].id
  for (const item of outlineHeadings.value) {
    if (typeof item.pos === 'number' && item.pos <= cursorPos) {
      matched = item.id
    } else if (typeof item.pos === 'number' && item.pos > cursorPos) {
      break
    }
  }
  activeHeadingId.value = matched
}

const editor = useEditor({
  content: markdownToTiptapHtml(props.draft.body || ''),
  editable: !props.draft.submitting,
  editorProps: {
    transformPastedHTML(html: string): string {
      return html
        .replace(/<img\b[^>]*>/gi, '')
        .replace(/\sdata-forum-resource(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?/gi, '')
    },
    handlePaste: (view, event) => {
      const text = event.clipboardData?.getData('text/plain') ?? ''
      if (!hasMarkdownTable(text)) return false
      const html = markdownToTiptapHtml(text.replace(/\r\n/g, '\n').trim())
      if (!html) return false
      // 交给 ProseMirror 的粘贴管线按当前选区插入，避免段落被切出多余空行。
      event.preventDefault()
      view.pasteHTML(html)
      return true
    },
  },
  extensions: [
    StarterKit.configure({
      heading: {levels: [1, 2, 3, 4]},
    }),
    Table.configure({resizable: false}),
    TableRow,
    TableHeader,
    TableCell,
    Link.configure({
      openOnClick: false,
      autolink: true,
      protocols: ['http', 'https'],
      HTMLAttributes: {
        rel: 'noopener noreferrer',
      },
    }),
    Placeholder.configure({
      placeholder: '开始正文写作，输入 # 创建标题自动生成目录，或通过上方工具栏插入截图、蓝图、模组与存档…',
    }),
    ForumResourceNode.configure({
      getBindings: () => props.draft.bindings,
      onRemoveSlot: (slot) => removeBinding(slot, false),
    }),
  ],
  onCreate: () => {
    refreshOutline()
  },
  onUpdate: ({editor: instance}) => {
    if (editorMode.value !== 'wysiwyg') return
    syncingFromEditor = true
    props.draft.body = tiptapDocToMarkdown(instance.getJSON())
    outlineHeadings.value = extractOutlineFromProseMirrorDoc(instance.state.doc)
    syncActiveHeadingFromSelection()
    void nextTick(() => {
      syncingFromEditor = false
    })
  },
  onSelectionUpdate: () => {
    syncActiveHeadingFromSelection()
  },
})

watch(() => props.draft.submitting, (disabled) => {
  editor.value?.setEditable(!disabled)
})

watch(() => props.draft.editingPostId, () => {
  reviewNoticeDismissed.value = false
  failedPreviewUrls.value = {}
})

// 外部加载编辑原稿、恢复草稿或清空表单时，将最新 Markdown 同步回 TipTap 与标题高度。
// 边界：可视化编辑器已注册表格扩展，GFM 表格可双向载入与回写。
watch(
  () => [props.draft.body, props.draft.loadingEditDetail, props.draft.bodyFormat] as const,
  ([nextBody, loading, format]) => {
    if (loading || format !== 'markdown') {
      refreshOutline()
      return
    }
    if (syncingFromEditor || editorMode.value !== 'wysiwyg') {
      refreshOutline()
      return
    }
    const instance = editor.value
    if (!instance) return
    const currentMarkdown = tiptapDocToMarkdown(instance.getJSON())
    if (currentMarkdown !== (nextBody || '')) {
      instance.commands.setContent(markdownToTiptapHtml(nextBody || ''), false)
    }
    refreshOutline()
  },
)

watch(() => props.draft.title, () => {
  void nextTick(autoResizeTitle)
})

function autoResizeTitle(): void {
  const el = titleTextareaRef.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.max(42, el.scrollHeight)}px`
}

function handleTitleEnter(): void {
  if (isPlainMode.value) return
  if (editorMode.value === 'wysiwyg') {
    editor.value?.commands.focus('start')
  } else {
    sourceTextareaRef.value?.focus()
  }
}

// =============== 模式切换（可视化 <-> Markdown 源码） ===============
function switchEditorMode(target: DocEditorMode): void {
  if (editorMode.value === target || isPlainMode.value) return
  editorMode.value = target
  if (target === 'wysiwyg') {
    editor.value?.commands.setContent(markdownToTiptapHtml(props.draft.body || ''), false)
    void nextTick(() => {
      refreshOutline()
      editor.value?.commands.focus('end')
    })
  } else {
    refreshOutline()
    void nextTick(() => sourceTextareaRef.value?.focus())
  }
}

// =============== 滚动大纲追踪与目录跳转 ===============
function handleCanvasScroll(): void {
  if (!outlineHeadings.value.length || !canvasScrollRef.value) return
  const container = canvasScrollRef.value
  const headingEls = editorMode.value === 'wysiwyg'
    ? container.querySelectorAll<HTMLElement>('.doc-prosemirror .ProseMirror h1, .doc-prosemirror .ProseMirror h2, .doc-prosemirror .ProseMirror h3, .doc-prosemirror .ProseMirror h4')
    : container.querySelectorAll<HTMLElement>('.source-preview-pane h1, .source-preview-pane h2, .source-preview-pane h3, .source-preview-pane h4')
  if (!headingEls.length) return

  const containerTop = container.getBoundingClientRect().top
  let activeIdx = 0
  headingEls.forEach((el, idx) => {
    const offset = el.getBoundingClientRect().top - containerTop
    if (offset <= 112) {
      activeIdx = idx
    }
  })
  const matched = outlineHeadings.value[activeIdx]
  if (matched) activeHeadingId.value = matched.id
}

function flashElement(el: HTMLElement): void {
  el.classList.remove('is-outline-flash')
  void el.offsetWidth
  el.classList.add('is-outline-flash')
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  headingHighlightTimer = setTimeout(() => {
    el.classList.remove('is-outline-flash')
  }, 1100)
}

function jumpToHeading(heading: DocOutlineHeading): void {
  activeHeadingId.value = heading.id
  if (leftIsOverlay.value) leftOpen.value = false

  const container = canvasScrollRef.value
  if (!container) return

  if (editorMode.value === 'wysiwyg') {
    const headingEls = container.querySelectorAll<HTMLElement>(
      '.doc-prosemirror .ProseMirror h1, .doc-prosemirror .ProseMirror h2, .doc-prosemirror .ProseMirror h3, .doc-prosemirror .ProseMirror h4',
    )
    const targetEl = headingEls[heading.index]
    if (targetEl) {
      targetEl.scrollIntoView({behavior: 'smooth', block: 'start'})
      flashElement(targetEl)
    }
    if (editor.value && typeof heading.pos === 'number') {
      editor.value.chain().focus().setTextSelection(heading.pos + 1).run()
    }
    return
  }

  // Markdown 源码模式：同步滚动预览标题与源码文本框行位。
  const previewHeadings = container.querySelectorAll<HTMLElement>(
    '.source-preview-pane h1, .source-preview-pane h2, .source-preview-pane h3, .source-preview-pane h4',
  )
  const previewTarget = previewHeadings[heading.index]
  if (previewTarget) {
    previewTarget.scrollIntoView({behavior: 'smooth', block: 'start'})
    flashElement(previewTarget)
  }

  const textarea = sourceTextareaRef.value
  if (textarea && typeof heading.line === 'number') {
    const lines = (props.draft.body || '').replace(/\r\n/g, '\n').split('\n')
    let offset = 0
    for (let i = 0; i < heading.line && i < lines.length; i++) {
      offset += lines[i].length + 1
    }
    textarea.focus()
    textarea.setSelectionRange(offset, offset + (lines[heading.line]?.length ?? 0))
  }
}

function insertQuickHeading(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (editorMode.value === 'wysiwyg' && editor.value) {
    editor.value.chain().focus().toggleHeading({level: 2}).run()
  } else {
    applySourceFormat('h2')
  }
}

function locateAttachmentInBody(slot: string): void {
  if (leftIsOverlay.value) leftOpen.value = false
  const container = canvasScrollRef.value
  if (!container) return
  const escaped = slot.replace(/"/g, '\\"')
  const targetEl = container.querySelector<HTMLElement>(`[data-slot="${escaped}"], [data-preview-slot="${escaped}"]`)
  if (targetEl) {
    targetEl.scrollIntoView({behavior: 'smooth', block: 'center'})
    flashElement(targetEl)
    return
  }
  if (editorMode.value === 'source' && sourceTextareaRef.value) {
    const marker = `[[resource:${slot}]]`
    const idx = (props.draft.body || '').indexOf(marker)
    if (idx >= 0) {
      sourceTextareaRef.value.focus()
      sourceTextareaRef.value.setSelectionRange(idx, idx + marker.length)
    }
  }
}

// =============== Markdown 源码快捷格式插入 ===============
function applySourceFormat(
  action: BubbleSourceAction,
  payload?: {href?: string; range?: {start: number; end: number}; rows?: number; cols?: number},
): void {
  const textarea = sourceTextareaRef.value
  const current = props.draft.body || ''
  const start = payload?.range?.start ?? textarea?.selectionStart ?? current.length
  const end = payload?.range?.end ?? textarea?.selectionEnd ?? current.length
  const selected = current.slice(start, end)
  const before = current.slice(0, start)
  const after = current.slice(end)

  const restoreRange = (selStart: number, selEnd: number): void => {
    void nextTick(() => {
      textarea?.focus()
      textarea?.setSelectionRange(selStart, selEnd)
    })
  }

  const wrapInline = (prefix: string, suffix: string, fallback: string): void => {
    if (selected && selected.startsWith(prefix) && selected.endsWith(suffix) && selected.length > prefix.length + suffix.length) {
      const unwrapped = selected.slice(prefix.length, selected.length - suffix.length)
      props.draft.body = `${before}${unwrapped}${after}`
      restoreRange(start, start + unwrapped.length)
      return
    }
    if (selected && before.endsWith(prefix) && after.startsWith(suffix)) {
      const nextBefore = before.slice(0, before.length - prefix.length)
      const nextAfter = after.slice(suffix.length)
      props.draft.body = `${nextBefore}${selected}${nextAfter}`
      restoreRange(nextBefore.length, nextBefore.length + selected.length)
      return
    }
    const inner = selected || fallback
    props.draft.body = `${before}${prefix}${inner}${suffix}${after}`
    const selStart = start + prefix.length
    restoreRange(selStart, selStart + inner.length)
  }

  const setHeadingLine = (level: number): void => {
    const lineStart = current.lastIndexOf('\n', Math.max(0, start - 1)) + 1
    const lineEndIdx = current.indexOf('\n', end)
    const lineEnd = lineEndIdx === -1 ? current.length : lineEndIdx
    const block = current.slice(lineStart, lineEnd)
    const replaced = block
      .split('\n')
      .map((line) => {
        const cleaned = line.replace(/^\s{0,3}#{1,6}\s+/, '')
        return level > 0 ? `${'#'.repeat(level)} ${cleaned}` : cleaned
      })
      .join('\n')
    props.draft.body = `${current.slice(0, lineStart)}${replaced}${current.slice(lineEnd)}`
    restoreRange(lineStart, lineStart + replaced.length)
  }

  const prependLine = (prefix: string, fallback: string): void => {
    const linePrefix = before && !before.endsWith('\n') ? '\n' : ''
    const inner = selected || fallback
    props.draft.body = `${before}${linePrefix}${prefix}${inner}${after}`
    const selStart = before.length + linePrefix.length + prefix.length
    restoreRange(selStart, selStart + inner.length)
  }

  switch (action) {
    case 'paragraph':
      setHeadingLine(0)
      return
    case 'h1':
      setHeadingLine(1)
      return
    case 'h2':
      setHeadingLine(2)
      return
    case 'h3':
      setHeadingLine(3)
      return
    case 'h4':
      setHeadingLine(4)
      return
    case 'bold':
      wrapInline('**', '**', '加粗文本')
      return
    case 'italic':
      wrapInline('*', '*', '斜体文本')
      return
    case 'strike':
      wrapInline('~~', '~~', '删除线文本')
      return
    case 'code':
      wrapInline('`', '`', 'code')
      return
    case 'codeBlock':
      prependLine('```\n', '在此输入代码\n```')
      return
    case 'blockquote':
      prependLine('> ', '引用说明')
      return
    case 'bulletList':
      prependLine('- ', '列表项')
      return
    case 'orderedList':
      prependLine('1. ', '列表项')
      return
    case 'hr':
      prependLine('\n---\n', '')
      return
    case 'table': {
      const clampSize = (value: number | undefined): number => {
        const parsed = Number(value)
        if (!Number.isFinite(parsed) || parsed < 1) return 3
        return Math.min(20, Math.trunc(parsed))
      }
      const rows = clampSize(payload?.rows)
      const cols = clampSize(payload?.cols)
      const header = Array.from({length: cols}, (_, index) => `表头 ${index + 1}`)
      const cellLine = (value: string) => `| ${Array.from({length: cols}, () => value).join(' | ')} |`
      const table = [
        `| ${header.join(' | ')} |`,
        `| ${Array.from({length: cols}, () => '---').join(' | ')} |`,
        ...Array.from({length: Math.max(0, rows - 1)}, () => cellLine('内容')),
      ].join('\n')
      const firstCell = '表头 1'

      // 可视化模式直接插入原生表格节点，保证后续可继续增删行列与回写 Markdown。
      if (editorMode.value === 'wysiwyg') {
        editor.value?.chain().focus().insertTable({rows, cols, withHeaderRow: true}).run()
        return
      }

      // 源码模式：在光标处插入，并保证表格前后与相邻段落各留一个空行。
      const leading = !before || before.endsWith('\n\n')
        ? ''
        : before.endsWith('\n') ? '\n' : '\n\n'
      const trailing = !after
        ? '\n'
        : after.startsWith('\n\n')
          ? ''
          : after.startsWith('\n') ? '\n' : '\n\n'
      props.draft.body = `${before}${leading}${table}${trailing}${after}`
      const tableStart = (before + leading).length
      const cellStart = tableStart + table.indexOf(firstCell)
      restoreRange(cellStart, cellStart + firstCell.length)
      return
    }
    case 'link': {
      const targetHref = payload?.href?.trim() || 'https://example.com'
      const inner = selected || '链接文字'
      const wrapped = `[${inner}](${targetHref})`
      props.draft.body = `${before}${wrapped}${after}`
      restoreRange(start + 1, start + 1 + inner.length)
      return
    }
    case 'clearFormat': {
      if (!selected) return
      const cleaned = selected
        .replace(/^\s{0,3}(?:#{1,6}\s+|>\s?)/gm, '')
        .replace(/\[([^\]]+)\]\((https?:\/\/[^)]+)\)/g, '$1')
        .replace(/(\*\*|~~|`)([\s\S]*?)\1/g, '$2')
        .replace(/\*([^*]+)\*/g, '$1')
      props.draft.body = `${before}${cleaned}${after}`
      restoreRange(start, start + cleaned.length)
      return
    }
  }
}

// =============== 资源插入、移除与槽位同步 ===============
function insertSlotTags(slots: string[]): void {
  const validSlots = slots.filter(Boolean)
  if (!validSlots.length) return

  if (editorMode.value === 'wysiwyg' && editor.value) {
    const contentNodes = validSlots.flatMap((slot) => [
      {type: 'forumResource', attrs: {slot}},
      {type: 'paragraph'},
    ])
    editor.value.chain().focus().insertContent(contentNodes).run()
    return
  }

  const current = props.draft.body || ''
  const textarea = sourceTextareaRef.value
  const tagBlock = validSlots.map((slot) => `[[resource:${slot}]]`).join('\n\n')
  if (!textarea) {
    props.draft.body = current.trimEnd() ? `${current.trimEnd()}\n\n${tagBlock}\n` : `${tagBlock}\n`
    return
  }
  const start = textarea.selectionStart ?? current.length
  const end = textarea.selectionEnd ?? current.length
  const before = current.slice(0, start)
  const after = current.slice(end)
  const prefix = before && !before.endsWith('\n\n') ? (before.endsWith('\n') ? '\n' : '\n\n') : ''
  const suffix = after && !after.startsWith('\n\n') ? (after.startsWith('\n') ? '\n' : '\n\n') : '\n'
  props.draft.body = `${before}${prefix}${tagBlock}${suffix}${after}`
  const nextCursor = (before + prefix + tagBlock + suffix).length
  void nextTick(() => {
    textarea.focus()
    textarea.setSelectionRange(nextCursor, nextCursor)
  })
}

function removeSlotTagFromBody(slot: string): void {
  if (editorMode.value === 'wysiwyg' && editor.value) {
    const {state, view} = editor.value
    const tr = state.tr
    const positions: Array<{from: number; to: number}> = []
    state.doc.descendants((node, pos) => {
      if (node.type.name === 'forumResource' && node.attrs.slot === slot) {
        positions.push({from: pos, to: pos + node.nodeSize})
      }
    })
    if (positions.length) {
      for (let i = positions.length - 1; i >= 0; i--) {
        tr.delete(positions[i].from, positions[i].to)
      }
      view.dispatch(tr)
      return
    }
  }

  const escaped = slot.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const pattern = new RegExp(`^\\s*\\[\\[resource:${escaped}\\]\\]\\s*$`, 'gm')
  props.draft.body = (props.draft.body || '').replace(pattern, '').replace(/\n{3,}/g, '\n\n').trim()
}

function removeBinding(slot: string, alsoRemoveTags = true): void {
  const tokensToRelease: string[] = []
  if (/^image[1-8]$/.test(slot)) {
    const file = props.draft.bindings.images[slot]
    if (file?.previewToken) tokensToRelease.push(file.previewToken)
    delete props.draft.bindings.images[slot]
  } else if (slot === 'video') {
    if (props.draft.bindings.video?.previewToken) tokensToRelease.push(props.draft.bindings.video.previewToken)
    props.draft.bindings.video = null
  } else if (slot === 'blueprint') {
    props.draft.bindings.blueprint = null
  } else if (slot === 'mod') {
    props.draft.bindings.mod = null
  } else if (slot === 'save') {
    props.draft.bindings.save = null
  }
  if (tokensToRelease.length) {
    void releaseForumLocalPreviews(tokensToRelease)
  }
  if (alsoRemoveTags) {
    removeSlotTagFromBody(slot)
  }
}

function handleRemoveAttachmentItem(item: DocAttachmentItem): void {
  if (isPlainMode.value) {
    const numericId = Number(item.slot)
    if (numericId > 0) emit('remove-plain-resource', numericId)
    return
  }
  if (item.isRemote || item.isTakenDown) {
    removeSlotTagFromBody(item.slot)
    return
  }
  removeBinding(item.slot, true)
}

function removeRemoteResourcesByKind(kind: 'video' | 'blueprint' | 'mod' | 'save'): void {
  const toRemove = activeRemoteResources.value
    .filter((item) => item.resource.type === kind)
    .map((item) => item.slot)
  for (const slot of toRemove) {
    removeSlotTagFromBody(slot)
  }
}

async function handleInsertImages(): Promise<void> {
  if (props.draft.submitting || isPlainMode.value) return
  const remaining = MAX_IMAGES - imageCount.value
  const freeSlots: string[] = []
  for (let i = 1; i <= MAX_IMAGES && freeSlots.length < remaining; i++) {
    const slot = `image${i}`
    if (!props.draft.bindings.images[slot]) freeSlots.push(slot)
  }
  if (!freeSlots.length) {
    message.warning(`最多只能插入 ${MAX_IMAGES} 张图片`)
    return
  }
  try {
    const result = await selectForumImages(freeSlots.length)
    if (result.canceled || !result.files.length) return
    const insertedSlots: string[] = []
    result.files.forEach((file, idx) => {
      const slot = freeSlots[idx]
      if (!slot) return
      props.draft.bindings.images[slot] = file
      insertedSlots.push(slot)
    })
    insertSlotTags(insertedSlots)
  } catch (error) {
    message.error(formatErrorMessage(error))
  }
}

async function handleInsertVideo(): Promise<void> {
  if (props.draft.submitting || isPlainMode.value) return
  try {
    const result = await selectForumVideo()
    if (result.canceled || !result.files.length) return
    const nextFile = result.files[0]
    if (props.draft.bindings.video?.previewToken) {
      void releaseForumLocalPreviews([props.draft.bindings.video.previewToken])
    }
    removeRemoteResourcesByKind('video')
    const hadTag = referencedSlots.value.has('video')
    props.draft.bindings.video = nextFile
    if (!hadTag) insertSlotTags(['video'])
  } catch (error) {
    message.error(formatErrorMessage(error))
  }
}

function openBlueprintPicker(): void {
  if (props.draft.submitting || isPlainMode.value) return
  blueprintModalOpen.value = true
}

function handleConfirmBlueprint(draft: ForumBlueprintDraft): void {
  removeRemoteResourcesByKind('blueprint')
  const hadTag = referencedSlots.value.has('blueprint')
  props.draft.bindings.blueprint = draft
  if (!hadTag) insertSlotTags(['blueprint'])
}

async function handleModAction(key: 'thunderstore' | 'file'): Promise<void> {
  if (props.draft.submitting || isPlainMode.value) return
  if (key === 'thunderstore') {
    modModalOpen.value = true
    return
  }
  try {
    const result = await selectForumResourceFile('mod')
    if (result.canceled || !result.files.length) return
    const file = result.files[0]
    removeRemoteResourcesByKind('mod')
    const hadTag = referencedSlots.value.has('mod')
    props.draft.bindings.mod = {mode: 'file', label: file.name, file}
    if (!hadTag) insertSlotTags(['mod'])
  } catch (error) {
    message.error(formatErrorMessage(error))
  }
}

function handleConfirmThunderstoreMod(draft: ForumModDraft): void {
  removeRemoteResourcesByKind('mod')
  const hadTag = referencedSlots.value.has('mod')
  props.draft.bindings.mod = draft
  if (!hadTag) insertSlotTags(['mod'])
}

function openSavePicker(): void {
  if (props.draft.submitting || isPlainMode.value) return
  saveModalOpen.value = true
}

function handleConfirmSave(file: ForumSelectedLocalFile): void {
  removeRemoteResourcesByKind('save')
  const hadTag = referencedSlots.value.has('save')
  props.draft.bindings.save = file
  if (!hadTag) insertSlotTags(['save'])
}

// =============== 链接、清空与画布点击交互 ===============
function openLinkModal(): void {
  if (!editor.value || editorMode.value !== 'wysiwyg') return
  linkUrlInput.value = String(editor.value.getAttributes('link').href || '')
  linkModalOpen.value = true
}

function applyLink(): void {
  if (!editor.value) return
  const href = linkUrlInput.value.trim()
  if (!href) {
    editor.value.chain().focus().extendMarkRange('link').unsetLink().run()
    linkModalOpen.value = false
    return
  }
  if (!/^https?:\/\//i.test(href)) {
    message.warning('仅支持 http:// 或 https:// 链接')
    return
  }
  editor.value.chain().focus().extendMarkRange('link').setLink({href}).run()
  linkModalOpen.value = false
}

function handleMoreAction(key: string): void {
  if (key !== 'clear') return
  const hasContent = Boolean(
    props.draft.title.trim()
    || props.draft.body.trim()
    || props.draft.coverJpeg
    || attachmentItems.value.length > 0,
  )
  if (!hasContent) {
    emit('reset')
    return
  }
  clearConfirmOpen.value = true
}

function confirmClearDraft(): void {
  clearConfirmOpen.value = false
  emit('reset')
}

function focusBodyTail(): void {
  if (props.draft.submitting || isPlainMode.value) return
  if (editorMode.value === 'wysiwyg') {
    editor.value?.commands.focus('end')
  } else {
    sourceTextareaRef.value?.focus()
  }
}

function handlePreviewClick(event: MouseEvent): void {
  const target = event.target as HTMLElement | null
  const anchor = target?.closest('a[data-forum-link]') as HTMLAnchorElement | null
  if (!anchor) return
  event.preventDefault()
  const href = anchor.getAttribute('data-forum-link') || anchor.getAttribute('href') || ''
  if (/^https?:\/\//i.test(href)) {
    BrowserOpenURL(href)
  }
}

function slotDisplayName(slot: string): string {
  if (slot === 'video') return props.draft.bindings.video?.name || '视频'
  if (slot === 'blueprint') return props.draft.bindings.blueprint?.name || '蓝图'
  if (slot === 'mod') return props.draft.bindings.mod?.label || '模组'
  if (slot === 'save') return props.draft.bindings.save?.name || '存档'
  if (isNumericResourceSlot(slot)) {
    const remote = props.draft.bindings.remote?.[slot]
    if (remote) return remote.name || '已上传附件'
  }
  return props.draft.bindings.images[slot]?.name || slot
}

function remoteResourceForSlot(slot: string): ForumResource | null {
  return isNumericResourceSlot(slot) ? props.draft.bindings.remote?.[slot] ?? null : null
}

function resourceKindLabel(type: ForumResource['type']): string {
  if (type === 'blueprint') return '蓝图'
  if (type === 'mod') return '模组'
  if (type === 'save') return '存档'
  if (type === 'video') return '视频'
  return '图片'
}

// =============== 键盘快捷键（Ctrl+S 存草稿）与生命周期 ===============
// 仅在组件处于活跃状态、根节点真实挂载可见且未处于退场 inert 冻结态时才接管 Ctrl+S，防止 KeepAlive 切页后误拦截。
function isEditorShortcutActive(): boolean {
  if (!isActive.value) return false
  const root = studioRootRef.value
  if (!root || !root.isConnected || root.offsetParent === null) return false
  if (root.closest('[inert]')) return false
  return true
}

function handleKeydown(event: KeyboardEvent): void {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    if (!isEditorShortcutActive()) return
    event.preventDefault()
    if (!isEditing.value && !props.draft.submitting && !props.draft.croppingCover) {
      emit('save-draft')
    }
  }
}

onMounted(() => {
  isActive.value = true
  void nextTick(autoResizeTitle)
  window.addEventListener('keydown', handleKeydown)
  const root = studioRootRef.value
  if (root && typeof ResizeObserver !== 'undefined') {
    studioWidth.value = root.clientWidth || 1440
    syncAutoPanelVisibility(studioWidth.value)
    resizeObserver = new ResizeObserver((entries) => {
      // 退场动画期间节点已冻结为 inert，跳过宽度回调以避免退场画面抖动。
      if (root.closest('[inert]')) return
      const width = entries[0]?.contentRect.width
      if (!width) return
      studioWidth.value = width
      syncAutoPanelVisibility(width)
    })
    resizeObserver.observe(root)
  }
})

onActivated(() => {
  isActive.value = true
})

onDeactivated(() => {
  isActive.value = false
})

onBeforeUnmount(() => {
  isActive.value = false
  window.removeEventListener('keydown', handleKeydown)
  resizeObserver?.disconnect()
  resizeObserver = null
  if (headingHighlightTimer) clearTimeout(headingHighlightTimer)
  editor.value?.destroy()
})
</script>

<template>
  <!-- ~ 金山文档风宽屏发帖与编辑工作台 -->
  <!-- * 说明：全幅无外边距铺满工作区；顶部由「文档标题操作栏 + 固定单行格式工具条」构成，主体为「左目录/附件 + 中无框纸面画布 + 右发布设置检查器」三栏 -->
  <!-- * 交互：支持可视化/Markdown分屏切换、标准/宽幅页宽切换、目录折叠跳转、弹窗裁剪封面、Ctrl+S 存草稿与实时发布检查 -->
  <!-- * 边界：窄容器下左右辅助栏自动退让为浮层或收起，保证居中画布写作舒适；加载编辑原稿或裁剪封面期间禁用提交 -->
  <div ref="studioRootRef" class="doc-studio">
    <!-- ~ 顶层一：文档标题与发布主操作栏 -->
    <header class="doc-topbar">
      <div class="topbar-left">
        <button
          type="button"
          class="topbar-back-btn"
          :disabled="draft.submitting"
          :title="backLabel"
          @click="emit('back')"
        >
          <ArrowLeft :size="15" :stroke-width="2" />
          <span class="back-label">{{ backLabel }}</span>
        </button>

        <span class="topbar-sep" aria-hidden="true" />

        <span class="doc-live-title" :class="{'is-placeholder': !draft.title.trim()}" :title="draft.title.trim() || '无标题帖子'">
          {{ draft.title.trim() || '无标题帖子' }}
        </span>

        <span class="status-pill" :class="`tone-${statusBadge.tone}`">
          {{ statusBadge.text }}
        </span>
      </div>

      <div class="topbar-right">
        <!-- 编辑模式切换（可视化 / Markdown） -->
        <div v-if="!isPlainMode" class="mode-segment" role="group" aria-label="编辑模式">
          <button
            type="button"
            class="seg-btn"
            :class="{'is-active': editorMode === 'wysiwyg'}"
            @click="switchEditorMode('wysiwyg')"
          >
            可视化
          </button>
          <button
            type="button"
            class="seg-btn"
            :class="{'is-active': editorMode === 'source'}"
            @click="switchEditorMode('source')"
          >
            Markdown
          </button>
        </div>

        <!-- 页宽模式切换（标准 / 宽幅） -->
        <n-tooltip v-if="editorMode === 'wysiwyg' || isPlainMode || !showSourcePreview" placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn"
              :class="{'is-active': widthMode === 'wide'}"
              :aria-label="widthMode === 'wide' ? '切换为标准阅读宽度' : '切换为宽幅写作宽度'"
              @click="toggleWidthMode"
            >
              <Maximize2 v-if="widthMode === 'standard'" :size="15" :stroke-width="1.85" />
              <Columns2 v-else :size="15" :stroke-width="1.85" />
            </button>
          </template>
          {{ widthMode === 'wide' ? '当前宽幅模式，点击切回标准页宽' : '当前标准页宽，点击切换宽幅模式' }}
        </n-tooltip>

        <!-- 右侧发布设置栏开关 -->
        <n-tooltip placement="bottom">
          <template #trigger>
            <button
              type="button"
              class="topbar-icon-btn"
              :class="{'is-active': rightOpen}"
              :aria-label="rightOpen ? '收起发布设置栏' : '展开发布设置栏'"
              @click="toggleRightPanel"
            >
              <PanelRight :size="15" :stroke-width="1.85" />
              <i v-if="hasCheckError && !rightOpen" class="btn-alert-dot" aria-hidden="true" />
            </button>
          </template>
          {{ rightOpen ? '收起发布设置' : '发布设置与检查' }}
        </n-tooltip>

        <span class="topbar-sep" aria-hidden="true" />

        <template v-if="!isEditing">
          <n-button
            quaternary
            size="small"
            :disabled="draft.submitting || draft.croppingCover"
            :loading="draft.savingDraft"
            @click="emit('save-draft')"
          >
            <template #icon><Save :size="14" /></template>
            存草稿
          </n-button>

          <n-dropdown trigger="click" :options="moreMenuOptions" @select="handleMoreAction">
            <button
              type="button"
              class="topbar-icon-btn"
              title="更多操作"
              aria-label="更多操作"
              :disabled="draft.submitting"
            >
              <MoreHorizontal :size="16" :stroke-width="1.9" />
            </button>
          </n-dropdown>
        </template>

        <n-button
          type="primary"
          size="small"
          class="publish-cta-btn"
          :disabled="draft.croppingCover || draft.loadingEditDetail || Boolean(draft.editLoadError)"
          :loading="draft.submitting"
          @click="emit('submit')"
        >
          <template #icon><Send :size="13" /></template>
          {{ submitLabel }}
        </n-button>
      </div>
    </header>

    <!-- ~ 顶层二：固定全宽居中格式与插入工具条（加载原稿期间渲染同高骨架防止画布跳动） -->
    <div
      v-if="!isPlainMode && draft.loadingEditDetail"
      class="toolbar-skeleton-bar"
      aria-hidden="true"
    >
      <div class="toolbar-skeleton-rail">
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="toolbar-skeleton-sep" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 82px; height: 26px;" />
        <span class="toolbar-skeleton-sep" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="toolbar-skeleton-sep" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 26px; height: 24px;" />
        <span class="toolbar-skeleton-sep" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
        <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 58px; height: 26px;" />
      </div>
    </div>
    <ForumEditorToolbar
      v-else-if="!isPlainMode && !draft.editLoadError"
      :editor="editor"
      :editor-mode="editorMode"
      :show-source-preview="showSourcePreview"
      :disabled="draft.submitting"
      :image-count="imageCount"
      :max-images="MAX_IMAGES"
      :has-video="hasVideo"
      :has-blueprint="hasBlueprint"
      :has-mod="hasMod"
      :has-save="hasSave"
      :compact-insert="compactInsert"
      @toggle-source-preview="showSourcePreview = !showSourcePreview"
      @open-link="openLinkModal"
      @insert-images="handleInsertImages"
      @insert-video="handleInsertVideo"
      @insert-blueprint="openBlueprintPicker"
      @mod-action="handleModAction"
      @insert-save="openSavePicker"
      @source-format="applySourceFormat"
    />

    <!-- ~ 三栏自适应写作主舞台 -->
    <div class="doc-workspace">
      <!-- 窄容器浮层背景遮罩 -->
      <div
        v-if="(leftOpen && leftIsOverlay) || (rightOpen && rightIsOverlay)"
        class="drawer-backdrop"
        @click="leftIsOverlay && (leftOpen = false); rightIsOverlay && (rightOpen = false)"
      />

      <!-- 左侧悬浮目录与附件卡片（贴靠画布左侧，随内容自适应高度不铺满） -->
      <Transition name="outline-float">
        <ForumEditorOutline
          v-if="leftOpen"
          class="workspace-left-card"
          :class="{'is-overlay': leftIsOverlay}"
          :headings="outlineHeadings"
          :active-heading-id="activeHeadingId"
          :attachments="attachmentItems"
          :active-tab="outlineTab"
          :is-plain-mode="isPlainMode"
          :disabled="draft.submitting"
          :image-count="imageCount"
          :max-images="MAX_IMAGES"
          @update:active-tab="outlineTab = $event"
          @collapse="toggleLeftPanel"
          @jump-heading="jumpToHeading"
          @insert-heading="insertQuickHeading"
          @locate-attachment="locateAttachmentInBody"
          @insert-attachment="(slot) => insertSlotTags([slot])"
          @remove-attachment="handleRemoveAttachmentItem"
        />
      </Transition>

      <!-- 居中无框文档纸面画布 -->
      <main ref="canvasHostRef" class="doc-canvas-host">
        <!-- 选区悬浮快捷格式条（划词或键盘选中文本时就近浮现） -->
        <ForumEditorBubbleMenu
          v-if="!isPlainMode && !draft.loadingEditDetail && !draft.editLoadError"
          :editor="editor"
          :editor-mode="editorMode"
          :host-el="canvasHostRef"
          :scroll-el="canvasScrollRef"
          :source-textarea="sourceTextareaRef"
          :disabled="draft.submitting"
          :active="isActive"
          @source-format="applySourceFormat"
        />

        <!-- 左侧目录折叠后的左上角唤出按钮（与悬浮卡片左上角对齐） -->
        <n-tooltip v-if="!leftOpen" placement="right">
          <template #trigger>
            <button
              type="button"
              class="outline-reopen-btn"
              aria-label="展开文档目录栏"
              @click="toggleLeftPanel"
            >
              <ChevronsRight :size="15" :stroke-width="1.9" />
              <span>目录</span>
            </button>
          </template>
          展开目录与附件栏
        </n-tooltip>

        <div
          ref="canvasScrollRef"
          class="doc-canvas-scroll"
          :class="{
            'has-outline-clearance': floatingOutlineNeedsClearance,
            'has-reopen-clearance': reopenButtonNeedsClearance,
          }"
          @scroll.passive="handleCanvasScroll"
        >
          <div
            class="doc-paper"
            :class="{
              'is-wide': widthMode === 'wide',
              'is-source-split': !isPlainMode && editorMode === 'source' && showSourcePreview,
            }"
          >
            <!-- 加载编辑原稿实景骨架（复刻大标题、元信息行与文档正文结构） -->
            <div v-if="draft.loadingEditDetail" class="paper-loading" role="status" aria-label="正在读取帖子原稿">
              <div class="doc-title-block" aria-hidden="true">
                <span class="ds-skel ds-skel-strong" style="width: 64%; height: 34px;" />
              </div>

              <div class="doc-meta-row" aria-hidden="true">
                <div class="meta-left">
                  <span class="meta-avatar ds-skel ds-skel-circle" />
                  <span class="ds-skel" style="width: 64px; height: 13px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 26px; height: 12px;" />
                  <span class="meta-divider">|</span>
                  <span class="skel-meta-cat ds-skel ds-skel-soft ds-skel-round" />
                  <span class="meta-dot">·</span>
                  <span class="ds-skel ds-skel-soft" style="width: 108px; height: 12px;" />
                </div>
                <div class="meta-right">
                  <span class="ds-skel ds-skel-soft ds-skel-round" style="width: 74px; height: 24px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 66px; height: 12px;" />
                </div>
              </div>

              <div class="paper-skel-body" aria-hidden="true">
                <div class="paper-skel-paragraph">
                  <span class="ds-skel" style="width: 96%; height: 15px;" />
                  <span class="ds-skel" style="width: 92%; height: 15px;" />
                  <span class="ds-skel" style="width: 68%; height: 15px;" />
                </div>

                <span class="ds-skel ds-skel-strong" style="width: 34%; height: 21px; margin-top: 8px;" />

                <div class="paper-skel-paragraph">
                  <span class="ds-skel" style="width: 100%; height: 15px;" />
                  <span class="ds-skel" style="width: 88%; height: 15px;" />
                </div>

                <div class="paper-skel-quote">
                  <span class="ds-skel ds-skel-soft" style="width: 86%; height: 14px;" />
                  <span class="ds-skel ds-skel-soft" style="width: 62%; height: 14px;" />
                </div>

                <div class="paper-skel-list">
                  <div class="paper-skel-li">
                    <span class="paper-skel-bullet" />
                    <span class="ds-skel" style="width: 72%; height: 14px;" />
                  </div>
                  <div class="paper-skel-li">
                    <span class="paper-skel-bullet" />
                    <span class="ds-skel" style="width: 58%; height: 14px;" />
                  </div>
                </div>
              </div>
            </div>

            <!-- 加载编辑原稿失败 -->
            <div v-else-if="draft.editLoadError" class="paper-error-state">
              <p class="state-title">读取帖子原稿失败</p>
              <p class="state-desc">{{ draft.editLoadError }}</p>
              <div class="state-actions">
                <n-button size="small" secondary @click="emit('retry-load')">重新加载</n-button>
                <n-button size="small" @click="emit('back')">{{ backLabel }}</n-button>
              </div>
            </div>

            <template v-else>
              <!-- 审核驳回原因提示 -->
              <div v-if="isRejectedEdit && !reviewNoticeDismissed" class="doc-alert is-error" role="status">
                <AlertCircle :size="15" class="alert-icon" aria-hidden="true" />
                <div class="alert-copy">
                  <strong>上次审核未通过</strong>
                  <p>{{ draft.editingReviewReason || '请根据社区规范修改内容后重新提交审核。' }}</p>
                </div>
                <button type="button" class="alert-close" aria-label="收起提示" @click="reviewNoticeDismissed = true">
                  <X :size="14" />
                </button>
              </div>

              <!-- 已发帖编辑轻提示 -->
              <div v-else-if="isEditing && draft.editingStatus === 'published'" class="doc-alert is-muted">
                <AlertCircle :size="14" class="alert-icon" aria-hidden="true" />
                <span>保存修改后，若站点开启审核，帖子将在复审通过前暂停对外显示，通过后自动恢复并保留原有回复。</span>
              </div>

              <!-- 提交失败恢复提示 -->
              <div v-if="draft.lastError" class="doc-alert is-error" role="alert">
                <AlertCircle :size="15" class="alert-icon" aria-hidden="true" />
                <div class="alert-copy">
                  <strong>提交失败</strong>
                  <p>{{ draft.lastError }}（当前正文与已选附件均已保留，可直接点击右上角「重试提交」。）</p>
                </div>
              </div>

              <!-- 顶部题图封面（无封面时不占画布高度，通过元信息栏或右侧设置面板添加） -->
              <ForumCoverPicker
                ref="coverPickerRef"
                :key="pickerResetKey"
                v-model="draft.coverJpeg"
                v-model:cover-action="draft.coverAction"
                :existing-cover-url="existingCoverUrl"
                :disabled="draft.submitting"
                :hide-empty="true"
                @editing="draft.croppingCover = $event"
              />

              <!-- 无框文档大标题（参考金山文档标题区，支持自动换行增高与回车直达正文） -->
              <div class="doc-title-block">
                <textarea
                  ref="titleTextareaRef"
                  v-model="draft.title"
                  rows="1"
                  maxlength="120"
                  class="doc-title-input"
                  placeholder="请输入帖子标题…"
                  :disabled="draft.submitting"
                  aria-label="帖子标题"
                  @input="autoResizeTitle"
                  @keydown.enter.prevent="handleTitleEnter"
                />
              </div>

              <!-- 金山文档风标题下方文档元信息条（作者、板块直选、字数阅读时长、快捷加封面） -->
              <div class="doc-meta-row">
                <div class="meta-left">
                  <img class="meta-avatar" :src="authorAvatarUrl" alt="" @error="handleAvatarError" />
                  <span class="meta-author">{{ authorDisplayName }}</span>
                  <span class="meta-verb">{{ isEditing ? '编辑' : '创建' }}</span>
                  <span class="meta-divider" aria-hidden="true">|</span>

                  <n-dropdown
                    trigger="click"
                    :options="categoryDropdownOptions"
                    :disabled="draft.submitting"
                    @select="(id: number) => (draft.categoryId = id)"
                  >
                    <button
                      type="button"
                      class="meta-category-btn"
                      :class="{'is-unset': !selectedCategory}"
                      :disabled="draft.submitting"
                      title="切换发布板块"
                    >
                      <i
                        class="meta-cat-mark"
                        :class="resolveForumCategoryTone(selectedCategory)"
                        aria-hidden="true"
                      />
                      <span>{{ selectedCategory?.name || '选择发布板块' }}</span>
                      <ChevronDown :size="12" :stroke-width="2" />
                    </button>
                  </n-dropdown>

                  <span class="meta-dot" aria-hidden="true">·</span>
                  <span class="meta-stat type-mono">
                    {{ bodyCharCount }} 字<template v-if="estimatedReadMinutes > 0"> · 约 {{ estimatedReadMinutes }} 分钟阅读</template>
                  </span>
                </div>

                <div class="meta-right">
                  <button
                    v-if="!activeCoverUrl"
                    type="button"
                    class="meta-ghost-btn"
                    :disabled="draft.submitting"
                    @click="coverPickerRef?.openFilePicker()"
                  >
                    <ImagePlus :size="13" :stroke-width="1.85" />
                    <span>添加封面</span>
                  </button>

                  <span
                    class="meta-title-count type-mono"
                    :class="{'is-over': titleCharCount > MAX_TITLE_CHARS, 'is-near': titleCharCount >= 100}"
                  >
                    标题 {{ titleCharCount }}/{{ MAX_TITLE_CHARS }}
                  </span>
                </div>
              </div>

              <!-- 未插入正文的本地附件提醒条（即使收起双侧栏也不会遗漏提交阻塞项） -->
              <div v-if="unreferencedLocalAttachments.length > 0" class="unreferenced-strip" role="status">
                <div class="unref-head">
                  <AlertTriangle :size="14" />
                  <span>有 {{ unreferencedLocalAttachments.length }} 项已选附件尚未插入正文，发布前请插入或移除：</span>
                </div>
                <div class="unref-chips">
                  <div v-for="item in unreferencedLocalAttachments" :key="item.slot" class="unref-chip">
                    <span class="unref-name" :title="item.label">{{ item.label }}</span>
                    <button
                      type="button"
                      class="unref-btn is-insert"
                      :disabled="draft.submitting"
                      @click="insertSlotTags([item.slot])"
                    >
                      <Plus :size="12" />插入正文
                    </button>
                    <button
                      type="button"
                      class="unref-btn is-remove"
                      :disabled="draft.submitting"
                      title="移除附件"
                      @click="handleRemoveAttachmentItem(item)"
                    >
                      <Trash2 :size="12" />
                    </button>
                  </div>
                </div>
              </div>

              <!-- ~ 文档正文编辑区 -->
              <!-- 模式一：所见即所得无框文档画布 -->
              <div v-if="!isPlainMode && editorMode === 'wysiwyg'" class="doc-body-wysiwyg">
                <EditorContent v-if="editor" :editor="editor" class="doc-prosemirror" />
                <div class="doc-canvas-tail" aria-hidden="true" @click="focusBodyTail" />
              </div>

              <!-- 模式二：Markdown 源码与宽屏双栏实时预览 -->
              <div
                v-else-if="!isPlainMode"
                class="doc-body-source"
                :class="{'has-preview': showSourcePreview}"
              >
                <div class="source-editor-pane">
                  <div class="pane-head">
                    <span>Markdown 源码</span>
                    <span class="type-mono">{{ bodyCharCount }} / {{ MAX_BODY_CHARS }}</span>
                  </div>
                  <textarea
                    ref="sourceTextareaRef"
                    v-model="draft.body"
                    class="source-textarea type-mono"
                    :disabled="draft.submitting"
                    placeholder="使用 Markdown 编写正文，支持插入 [[resource:...]] 媒体与游戏资源…"
                    spellcheck="false"
                  />
                </div>

                <div v-if="showSourcePreview" class="source-preview-pane" @click="handlePreviewClick">
                  <div class="pane-head">
                    <span>实时预览</span>
                    <span>渲染效果</span>
                  </div>

                  <div v-if="!previewSegments.length" class="preview-empty">
                    在左侧输入 Markdown，此处将同步渲染排版、图片与游戏资源卡片。
                  </div>

                  <div v-else class="preview-stream">
                    <template v-for="(seg, idx) in previewSegments" :key="idx">
                      <div v-if="seg.kind === 'html'" class="preview-prose" v-html="seg.html" />
                      <div
                        v-else
                        class="preview-resource-box"
                        :class="{'is-unbound': !seg.bound}"
                        :data-preview-slot="seg.slot"
                      >
                        <template v-if="seg.bound && /^image[1-8]$/.test(seg.slot) && draft.bindings.images[seg.slot]?.previewUrl">
                          <img
                            v-if="!failedPreviewUrls[draft.bindings.images[seg.slot].previewUrl!]"
                            :key="draft.bindings.images[seg.slot].previewUrl"
                            :src="draft.bindings.images[seg.slot].previewUrl"
                            :alt="slotDisplayName(seg.slot)"
                            class="preview-img"
                            @error="markPreviewImageFailed(draft.bindings.images[seg.slot].previewUrl)"
                          />
                          <span v-else class="preview-img-fallback">
                            <AlertTriangle :size="14" />
                            <span>图片预览加载失败</span>
                          </span>
                          <span class="preview-caption type-mono">{{ slotDisplayName(seg.slot) }}</span>
                        </template>
                        <template v-else-if="seg.bound && seg.slot === 'video' && draft.bindings.video?.previewUrl">
                          <video :src="draft.bindings.video.previewUrl" controls preload="metadata" class="preview-video" />
                          <span class="preview-caption type-mono">{{ slotDisplayName('video') }}</span>
                        </template>
                        <template v-else-if="seg.bound && remoteResourceForSlot(seg.slot)?.type === 'image'">
                          <img
                            v-if="!failedPreviewUrls[buildForumMediaUrl(remoteResourceForSlot(seg.slot)!.id)]"
                            :key="buildForumMediaUrl(remoteResourceForSlot(seg.slot)!.id)"
                            :src="buildForumMediaUrl(remoteResourceForSlot(seg.slot)!.id)"
                            :alt="slotDisplayName(seg.slot)"
                            class="preview-img"
                            @error="markPreviewImageFailed(buildForumMediaUrl(remoteResourceForSlot(seg.slot)!.id))"
                          />
                          <span v-else class="preview-img-fallback">
                            <AlertTriangle :size="14" />
                            <span>图片预览加载失败</span>
                          </span>
                          <span class="preview-caption type-mono">{{ slotDisplayName(seg.slot) }}</span>
                        </template>
                        <template v-else-if="seg.bound && remoteResourceForSlot(seg.slot)?.type === 'video'">
                          <video :src="buildForumMediaUrl(remoteResourceForSlot(seg.slot)!.id)" controls preload="metadata" class="preview-video" />
                          <span class="preview-caption type-mono">{{ slotDisplayName(seg.slot) }}</span>
                        </template>
                        <template v-else-if="seg.bound">
                          <span class="preview-resource-label">{{ slotDisplayName(seg.slot) }}</span>
                        </template>
                        <template v-else-if="isTakenDownSlot(seg.slot, draft.bindings)">
                          <AlertTriangle :size="14" />
                          <span>该资源已被下架，请移除此行后再提交</span>
                        </template>
                        <template v-else>
                          <AlertTriangle :size="14" />
                          <span>未关联附件：[[resource:{{ seg.slot }}]]</span>
                        </template>
                      </div>
                    </template>
                  </div>
                </div>
              </div>

              <!-- 模式三：兼容旧版纯文本帖无框编辑 -->
              <div v-else class="doc-body-plain">
                <textarea
                  v-model="draft.body"
                  class="plain-textarea"
                  :disabled="draft.submitting"
                  placeholder="请输入帖子正文…"
                  maxlength="10000"
                />

                <div v-if="draft.plainKeepResources.length > 0" class="plain-attachments">
                  <div class="plain-att-head">已附带资源（旧版纯文本帖）</div>
                  <div v-for="res in draft.plainKeepResources" :key="res.id" class="plain-att-row">
                    <FileCode2 v-if="res.type === 'blueprint'" :size="15" />
                    <Package v-else-if="res.type === 'mod'" :size="15" />
                    <FileArchive v-else :size="15" />
                    <span class="plain-att-name">{{ res.name || resourceKindLabel(res.type) }}</span>
                    <span v-if="(res.size ?? 0) > 0" class="plain-att-size type-mono">{{ formatFileSize(res.size ?? 0) }}</span>
                    <button
                      type="button"
                      class="plain-att-remove"
                      :disabled="draft.submitting"
                      @click="emit('remove-plain-resource', res.id)"
                    >
                      <Trash2 :size="13" />移除
                    </button>
                  </div>
                </div>
              </div>
            </template>
          </div>
        </div>
      </main>

      <!-- 右侧发布设置与检查面板（宽屏固定，窄屏抽屉） -->
      <ForumEditorInspector
        v-if="rightOpen"
        :draft="draft"
        :selectable-categories="selectableCategories"
        :active-cover-url="activeCoverUrl"
        :can-restore-cover="canRestoreCover"
        :image-count="imageCount"
        :max-images="MAX_IMAGES"
        :video-label="videoLabel"
        :blueprint-label="blueprintLabel"
        :mod-label="modLabel"
        :save-label="saveLabel"
        :checks="publishChecks"
        :is-editing="isEditing"
        :is-overlay="rightIsOverlay"
        @close="toggleRightPanel"
        @select-category="(id) => (draft.categoryId = id)"
        @pick-cover="coverPickerRef?.openFilePicker()"
        @drop-cover-file="(file) => coverPickerRef?.openCropFile(file)"
        @restore-cover="coverPickerRef?.restoreExistingCover()"
        @remove-cover="coverPickerRef?.removeCover()"
        @insert-images="handleInsertImages"
        @insert-video="handleInsertVideo"
        @insert-blueprint="openBlueprintPicker"
        @mod-action="handleModAction"
        @insert-save="openSavePicker"
        @save-draft="emit('save-draft')"
      />
    </div>

    <!-- ~ 底部静默文档状态条 -->
    <footer class="doc-statusbar">
      <div class="status-left">
        <span>{{ isPlainMode ? '旧版纯文本' : editorMode === 'wysiwyg' ? '可视化文档' : 'Markdown 源码' }}</span>
        <span class="status-sep" aria-hidden="true">·</span>
        <span class="type-mono">{{ outlineHeadings.length }} 个标题</span>
        <span class="status-sep" aria-hidden="true">·</span>
        <span class="type-mono">{{ attachmentItems.length }} 项附件</span>
      </div>

      <div class="status-right">
        <span v-if="!isEditing" class="status-hint">Ctrl+S 存草稿</span>
        <span class="status-sep" v-if="!isEditing" aria-hidden="true">·</span>
        <span class="type-mono" :class="{'is-over': bodyCharCount > MAX_BODY_CHARS}">
          正文 {{ bodyCharCount }} / {{ MAX_BODY_CHARS }}
        </span>
      </div>
    </footer>

    <!-- ~ 附属业务弹窗（蓝图选择 / 存档选择 / 模组市场 / 超链接 / 清空确认） -->
    <ForumBlueprintModal v-model:show="blueprintModalOpen" :initial="draft.bindings.blueprint" @confirm="handleConfirmBlueprint" />
    <ForumSavePickerModal v-model:show="saveModalOpen" :initial="draft.bindings.save" @confirm="handleConfirmSave" />
    <ForumModPickerModal v-model:show="modModalOpen" :initial="draft.bindings.mod" @confirm="handleConfirmThunderstoreMod" />

    <n-modal v-model:show="linkModalOpen" preset="card" title="设置链接" style="width: min(90vw, 440px);">
      <n-input v-model:value="linkUrlInput" placeholder="https://example.com" clearable @keyup.enter="applyLink" />
      <template #footer>
        <div class="modal-footer-row">
          <n-button secondary @click="linkModalOpen = false">取消</n-button>
          <n-button type="primary" @click="applyLink">确定</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="clearConfirmOpen" preset="card" title="清空当前草稿" style="width: min(90vw, 400px);">
      <p class="confirm-text">确定要清空当前编辑中的标题、正文、封面与已选附件吗？此操作无法撤销。</p>
      <template #footer>
        <div class="modal-footer-row">
          <n-button secondary @click="clearConfirmOpen = false">取消</n-button>
          <n-button type="error" @click="confirmClearDraft">确认清空</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<style scoped lang="scss">
.doc-studio {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-height: 0;
  min-width: 0;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
}

// =============== 顶层一：文档标题与发布栏 ===============
.doc-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  height: 48px;
  padding: 0 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.topbar-left {
  flex: 1 1 auto;
}

.topbar-right {
  flex: 0 0 auto;
}

.topbar-back-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 8px 0 6px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.topbar-sep {
  width: 1px;
  height: 15px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.doc-live-title {
  min-width: 0;
  max-width: 360px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &.is-placeholder {
    color: var(--ds-text-muted);
    font-weight: 500;
  }
}

.status-pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: 3px;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;

  &.tone-neutral {
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
  }

  &.tone-brand {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &.tone-warn {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }

  &.tone-error {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.mode-segment {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}

.seg-btn {
  height: 24px;
  padding: 0 9px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.topbar-icon-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-border-subtle);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
}

.btn-alert-dot {
  position: absolute;
  top: 5px;
  right: 5px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ds-error);
}

.publish-cta-btn {
  padding-inline: 14px;
  font-weight: 600;
}

// =============== 三栏工作区 ===============
.doc-workspace {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  overflow: hidden;
}

.drawer-backdrop {
  position: absolute;
  inset: 0;
  z-index: 20;
  background: rgb(0 0 0 / 0.24);
}

.workspace-left-card {
  position: absolute;
  top: 16px;
  left: 14px;
  z-index: 16;
  max-height: calc(100% - 32px);

  &.is-overlay {
    z-index: 25;
  }
}

.outline-float-enter-active,
.outline-float-leave-active {
  transition: opacity 150ms cubic-bezier(0.22, 1, 0.36, 1), transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
}

.outline-float-enter-from,
.outline-float-leave-to {
  opacity: 0;
  transform: translateX(-8px);
}

.doc-canvas-host {
  position: relative;
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--ds-bg-panel-elevated);
}

.outline-reopen-btn {
  position: absolute;
  top: 16px;
  left: 14px;
  z-index: 10;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 30px;
  padding: 0 10px 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 6px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.doc-canvas-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  scroll-behavior: smooth;
  padding: 28px clamp(24px, 4vw, 64px) 0;
  transition:
    padding-left 180ms cubic-bezier(0.22, 1, 0.36, 1),
    padding-top 180ms cubic-bezier(0.22, 1, 0.36, 1);

  &.has-outline-clearance {
    padding-left: 262px;
  }

  &.has-reopen-clearance {
    padding-top: 56px;
  }
}

.doc-paper {
  width: 100%;
  max-width: 820px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 16px;
  transition: max-width 200ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-wide {
    max-width: 1120px;
  }

  &.is-source-split {
    max-width: 1380px;
  }
}

.toolbar-skeleton-bar {
  flex-shrink: 0;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  padding: 0 16px;
  overflow: hidden;
}

.toolbar-skeleton-rail {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-height: 40px;
}

.toolbar-skeleton-sep {
  width: 1px;
  height: 16px;
  margin: 0 5px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.paper-loading {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.skel-meta-cat {
  width: 92px;
  height: 24px;
  border: 1px solid var(--ds-border-subtle);
}

.paper-skel-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-top: 6px;
}

.paper-skel-paragraph {
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.paper-skel-quote {
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding: 12px 16px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.paper-skel-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-left: 8px;
}

.paper-skel-li {
  display: flex;
  align-items: center;
  gap: 10px;
}

.paper-skel-bullet {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ds-border-strong);
  opacity: 0.55;
  flex-shrink: 0;
}

.paper-error-state {
  padding: 64px 20px;
  text-align: center;
}

.state-title {
  margin: 0 0 8px;
  font-size: 16px;
  font-weight: 700;
}

.state-desc {
  margin: 0 0 16px;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.state-actions {
  display: inline-flex;
  gap: 8px;
}

// =============== 状态提示条（全边框柔色，无左侧色条） ===============
.doc-alert {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 14px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  font-size: 12.5px;
  line-height: 1.6;

  &.is-error {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-muted {
    align-items: center;
    background: var(--ds-bg-panel);
    color: var(--ds-text-secondary);
  }
}

.alert-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.alert-copy {
  flex: 1;
  min-width: 0;

  strong {
    display: block;
    font-size: 13px;
    font-weight: 600;
  }

  p {
    margin: 2px 0 0;
  }
}

.alert-close {
  padding: 2px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: inherit;
  cursor: pointer;
  opacity: 0.72;

  &:hover {
    opacity: 1;
    background: var(--ds-hover-bg);
  }
}

// =============== 无框大标题与金山文档元信息行 ===============
.doc-title-block {
  padding-top: 4px;
}

.doc-title-input {
  display: block;
  width: 100%;
  min-height: 42px;
  padding: 0;
  border: none;
  outline: none;
  resize: none;
  overflow: hidden;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 30px;
  font-weight: 700;
  line-height: 1.32;
  letter-spacing: 0;

  &::placeholder {
    color: var(--ds-text-disabled);
    font-weight: 700;
  }
}

.doc-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 16px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.meta-left,
.meta-right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.meta-avatar {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  object-fit: cover;
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.meta-author {
  color: var(--ds-text-primary);
  font-weight: 600;
}

.meta-verb {
  color: var(--ds-text-muted);
}

.meta-divider,
.meta-dot {
  color: var(--ds-border-default);
}

.meta-category-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &.is-unset {
    border-style: dashed;
    color: var(--ds-warning);
    border-color: var(--ds-warning-border);
  }
}

.meta-cat-mark {
  width: 3px;
  height: 10px;
  border-radius: 1px;
  flex-shrink: 0;

  &.tone-brand { background: var(--ds-brand); }
  &.tone-emerald { background: var(--ds-res-on); }
  &.tone-gold { background: var(--ds-folder-accent); }
  &.tone-muted { background: var(--ds-text-muted); }
}

.meta-stat {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.meta-ghost-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.meta-title-count {
  font-size: 11.5px;
  color: var(--ds-text-muted);

  &.is-near {
    color: var(--ds-warning);
  }

  &.is-over {
    color: var(--ds-error);
    font-weight: 600;
  }
}

// =============== 未引用附件行内提醒 ===============
.unreferenced-strip {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-warning-bg);
  font-size: 12px;
  color: var(--ds-warning);
}

.unref-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-weight: 600;
}

.unref-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.unref-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
}

.unref-name {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.unref-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 5px;
  border: none;
  border-radius: 3px;
  background: transparent;
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;

  &.is-insert {
    color: var(--ds-brand);
    font-weight: 600;
    &:hover { background: var(--ds-active-bg); }
  }

  &.is-remove {
    color: var(--ds-text-muted);
    &:hover { color: var(--ds-error); background: var(--ds-error-bg); }
  }
}

// =============== 无框文档正文（可视化模式） ===============
.doc-body-wysiwyg {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 460px;
}

.doc-prosemirror {
  :deep(.ProseMirror) {
    outline: none;
    min-height: 360px;
    padding-top: 4px;
    font-size: 15px;
    line-height: 1.85;
    color: var(--ds-text-primary);
    word-break: break-word;

    p.is-editor-empty:first-child::before {
      content: attr(data-placeholder);
      float: left;
      color: var(--ds-text-muted);
      pointer-events: none;
      height: 0;
    }

    h1, h2, h3, h4 {
      scroll-margin-top: 24px;
      font-weight: 700;
      line-height: 1.4;
      color: var(--ds-text-primary);
      border-radius: 4px;
      transition: background-color 280ms ease;
    }

    h1 { font-size: 23px; margin: 28px 0 12px; }
    h2 { font-size: 19px; margin: 24px 0 10px; }
    h3 { font-size: 16.5px; margin: 20px 0 8px; }
    h4 { font-size: 15px; margin: 16px 0 6px; }

    > :first-child {
      margin-top: 0;
    }

    .is-outline-flash {
      background: var(--ds-active-bg);
    }

    p {
      margin: 0 0 12px;
    }

    ul, ol {
      margin: 8px 0 14px;
      padding-left: 24px;
    }

    ul { list-style: disc; }
    ol { list-style: decimal; }

    li {
      margin: 4px 0;

      > p {
        margin-bottom: 4px;
      }
    }

    // 仿金山文档轻柔概述卡片样式的引用块：完整细边框 + 柔底色
    blockquote {
      margin: 14px 0;
      padding: 12px 16px;
      border-radius: 4px;
      border: 1px solid var(--ds-border-default);
      background: var(--ds-bg-panel);
      color: var(--ds-text-secondary);

      > :last-child {
        margin-bottom: 0;
      }
    }

    code {
      padding: 2px 6px;
      border-radius: 3px;
      background: var(--ds-active-bg);
      font-family: var(--ds-font-mono);
      font-size: 13px;
      font-variant-ligatures: none;
    }

    pre {
      margin: 14px 0;
      padding: 14px 16px;
      border-radius: 4px;
      border: 1px solid var(--ds-border-subtle);
      background: var(--ds-bg-panel);
      font-family: var(--ds-font-mono);
      font-size: 13px;
      line-height: 1.65;
      overflow-x: auto;

      code {
        padding: 0;
        background: transparent;
        font-size: inherit;
      }
    }

    a {
      color: var(--ds-brand);
      text-decoration: underline;
      text-underline-offset: 3px;
    }

    hr {
      margin: 22px 0;
      border: none;
      border-top: 1px solid var(--ds-border-default);
    }

    table {
      width: 100%;
      margin: 14px 0;
      border-collapse: collapse;
      table-layout: fixed;
      font-size: 14px;
    }

    th, td {
      position: relative;
      min-width: 60px;
      padding: 7px 10px;
      border: 1px solid var(--ds-border-default);
      vertical-align: top;
      text-align: left;
    }

    th {
      background: var(--ds-bg-panel);
      font-weight: 600;
    }

    .selectedCell::after {
      content: '';
      position: absolute;
      inset: 0;
      background: var(--ds-active-bg);
      pointer-events: none;
    }

    .tableWrapper {
      overflow-x: auto;
    }

    .column-resize-handle {
      position: absolute;
      top: 0;
      right: -2px;
      bottom: 0;
      width: 4px;
      background: var(--ds-brand);
      pointer-events: none;
    }
  }
}

.doc-canvas-tail {
  min-height: 180px;
  flex: 1;
  cursor: text;
}

// =============== Markdown 源码与宽屏分栏预览 ===============
.doc-body-source {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 24px;
  min-height: 540px;
  padding-bottom: 80px;

  &.has-preview {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }
}

.source-editor-pane,
.source-preview-pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.source-preview-pane {
  padding-left: 24px;
  border-left: 1px solid var(--ds-border-subtle);
}

.pane-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  margin-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.source-textarea {
  flex: 1;
  width: 100%;
  min-height: 480px;
  padding: 0;
  border: none;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 13.5px;
  line-height: 1.8;
}

.preview-empty {
  padding: 20px 0;
  font-size: 13px;
  color: var(--ds-text-muted);
}

.preview-stream {
  display: flex;
  flex-direction: column;
  gap: 10px;
  font-size: 15px;
  line-height: 1.85;
  color: var(--ds-text-primary);
}

.preview-prose {
  :deep(h1), :deep(h2), :deep(h3), :deep(h4) {
    scroll-margin-top: 24px;
    font-weight: 700;
    line-height: 1.4;
    border-radius: 4px;
  }

  :deep(h1) { font-size: 22px; margin: 22px 0 10px; }
  :deep(h2) { font-size: 18.5px; margin: 20px 0 8px; }
  :deep(h3) { font-size: 16px; margin: 16px 0 6px; }
  :deep(h4) { font-size: 14.5px; margin: 14px 0 6px; }
  :deep(.is-outline-flash) { background: var(--ds-active-bg); }
  :deep(p) { margin: 0 0 10px; }
  :deep(ul) { list-style: disc; padding-left: 22px; margin: 6px 0 12px; }
  :deep(ol) { list-style: decimal; padding-left: 22px; margin: 6px 0 12px; }

  :deep(blockquote) {
    margin: 12px 0;
    padding: 10px 14px;
    border-radius: 4px;
    border: 1px solid var(--ds-border-default);
    background: var(--ds-bg-panel);
    color: var(--ds-text-secondary);
  }

  :deep(pre) {
    margin: 12px 0;
    padding: 12px 14px;
    border-radius: 4px;
    border: 1px solid var(--ds-border-subtle);
    background: var(--ds-bg-panel);
    overflow-x: auto;
  }

  :deep(code) {
    padding: 1px 5px;
    border-radius: 3px;
    background: var(--ds-active-bg);
    font-size: 13px;
  }

  :deep(pre code) {
    padding: 0;
    background: transparent;
  }

  :deep(a) {
    color: var(--ds-brand);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  :deep(table) {
    width: 100%;
    border-collapse: collapse;
    margin: 12px 0;
    font-size: 13.5px;

    th, td {
      padding: 8px 12px;
      border: 1px solid var(--ds-border-default);
      text-align: left;
    }

    th {
      background: var(--ds-bg-panel);
      font-weight: 600;
    }
  }
}

.preview-resource-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 12.5px;

  &.is-unbound {
    flex-direction: row;
    align-items: center;
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.preview-img {
  max-width: 100%;
  max-height: 280px;
  object-fit: contain;
  border-radius: 4px;
}

.preview-img-fallback {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 10px 12px;
  border-radius: 4px;
  border: 1px dashed var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-muted);
  font-size: 12px;
}

.preview-video {
  width: 100%;
  max-height: 280px;
  border-radius: 4px;
  background: #000;
}

.preview-caption {
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.preview-resource-label {
  font-weight: 600;
  color: var(--ds-text-primary);
}

// =============== 旧版纯文本帖无框编辑 ===============
.doc-body-plain {
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding-bottom: 80px;
}

.plain-textarea {
  width: 100%;
  min-height: 380px;
  padding: 4px 0;
  border: none;
  outline: none;
  resize: vertical;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 15px;
  line-height: 1.85;
}

.plain-attachments {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 14px;
  border-top: 1px solid var(--ds-border-subtle);
}

.plain-att-head {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.plain-att-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 13px;
}

.plain-att-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.plain-att-size {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.plain-att-remove {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;

  &:hover:enabled {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

// =============== 底部静默文档状态条 ===============
.doc-statusbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 28px;
  padding: 0 16px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 11.5px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.status-left,
.status-right {
  display: flex;
  align-items: center;
  gap: 7px;
  white-space: nowrap;
}

.status-sep {
  opacity: 0.45;
}

.status-right .is-over {
  color: var(--ds-error);
  font-weight: 600;
}

.modal-footer-row {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.confirm-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-secondary);
}

@media (max-width: 900px) {
  .doc-topbar {
    padding: 0 10px;
    gap: 8px;
  }

  .back-label,
  .doc-live-title,
  .status-hint {
    display: none;
  }

  .doc-title-input {
    font-size: 24px;
  }

  .doc-body-source.has-preview {
    grid-template-columns: minmax(0, 1fr);
  }

  .source-preview-pane {
    padding-left: 0;
    padding-top: 16px;
    border-left: none;
    border-top: 1px solid var(--ds-border-subtle);
  }
}
</style>
