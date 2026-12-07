<script setup lang="ts">
import {
  Check,
  ChevronRight,
  FileCode2,
  Folder,
  FolderOpen,
  RefreshCw,
  Search,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import {
  GetBlueprintDetail,
  GetOverview,
  ListBlueprints,
} from '../../../wailsjs/go/environment/EnvironmentManagerService'
import type {environment} from '../../../wailsjs/go/models'
import {selectForumResourceFile} from '../../services/forum'
import type {ForumBlueprintDraft, ForumSelectedLocalFile} from '../../types/forum'
import {formatErrorMessage, formatFileSize} from '../../utils/format'
import {
  formatCompactDate,
  formatCompactDateTime,
  isAbsoluteNativePath,
  joinNativePath,
  normalizePathForCompare,
} from './forum-editor-types'

// =============== 蓝图资源网格选择器与内联编码弹窗 ===============
// 说明：默认展示盒子「资源 -> 蓝图」托管的目录与蓝图卡片网格，附带格式、体积、状态与渐进解析摘要；同时支持粘贴蓝图编码或从本地选择 .txt 文件。
// 交互：点击文件夹进入子目录、面包屑返回上级；单击选中蓝图并异步读取建筑数/尺寸摘要；双击可快速插入；左下角保留本地 .txt 选择入口。
// 边界：不阻塞无法完成二进制结构解码的合法 .txt 蓝图（仍按原文件上传）；超过 512 KiB、空文件或 .json 文件在网格中置灰禁选。

interface BlueprintDetailEntry {
  loading: boolean
  detail: environment.EnvironmentBlueprintDetail | null
  error: string
}

const props = defineProps<{
  show: boolean
  initial?: ForumBlueprintDraft | null
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'confirm', draft: ForumBlueprintDraft): void
}>()

const MAX_BLUEPRINT_BYTES = 512 * 1024
const message = useMessage()

const blueprintSkeletonTiles = [
  {isFolder: true, nameWidth: '64%', secondLine: '', sizeWidth: '34px'},
  {isFolder: false, nameWidth: '88%', secondLine: '52%', sizeWidth: '46px'},
  {isFolder: false, nameWidth: '76%', secondLine: '', sizeWidth: '42px'},
  {isFolder: false, nameWidth: '92%', secondLine: '44%', sizeWidth: '50px'},
  {isFolder: false, nameWidth: '72%', secondLine: '', sizeWidth: '38px'},
  {isFolder: false, nameWidth: '84%', secondLine: '56%', sizeWidth: '44px'},
] as const

// =============== 标签页与托管蓝图库状态 ===============
const activeTab = ref<'library' | 'inline'>('library')
const appDataRoot = ref('')
const currentParentId = ref('')
const breadcrumbs = ref<environment.EnvironmentBlueprintBreadcrumb[]>([])
const items = ref<environment.EnvironmentBlueprintItem[]>([])
const totalBlueprints = ref(0)
const totalFolders = ref(0)
const keyword = ref('')
const loading = ref(false)
const loadError = ref('')
const selectedId = ref('')
const confirming = ref(false)
const pickingLocal = ref(false)

const detailCache = ref<Record<string, BlueprintDetailEntry>>({})
let loadSequence = 0
let confirmSequence = 0

// =============== 内联蓝图编码表单状态 ===============
const inlineName = ref('')
const inlineCode = ref('')

// =============== 托管列表排序、过滤与可用性校验 ===============
function resolveBlueprintDisabledReason(item: environment.EnvironmentBlueprintItem): string {
  if (item.type !== 'blueprint') return ''
  const ext = (item.extension || '').toLowerCase()
  if (ext !== '.txt' && ext !== '.bp') {
    return `不支持 ${ext || '该格式'}`
  }
  if (!Number.isFinite(item.sizeBytes) || item.sizeBytes <= 0) {
    return '空文件'
  }
  if (item.sizeBytes > MAX_BLUEPRINT_BYTES) {
    return '超过 512 KiB'
  }
  return ''
}

function resolveBlueprintStatusText(item: environment.EnvironmentBlueprintItem): string {
  if (item.state === 'enabled') return '已启用'
  if (item.state === 'disabled') return '已禁用'
  return '未启用'
}

function resolveFormatLabel(item: environment.EnvironmentBlueprintItem): string {
  const raw = (item.extension || '').replace(/^\./, '').toUpperCase()
  return raw || 'TXT'
}

function resolveBlueprintLibraryPath(item: environment.EnvironmentBlueprintItem): string {
  const cachedPath = detailCache.value[item.id]?.detail?.libraryPath
  if (cachedPath) {
    // GetBlueprintDetail 返回的 libraryPath 是相对 appDataRoot 的路径（如 blueprints/foo.txt），必须补齐根目录后再传给上传校验。
    return isAbsoluteNativePath(cachedPath)
      ? cachedPath
      : joinNativePath(appDataRoot.value, cachedPath)
  }
  return joinNativePath(appDataRoot.value, 'blueprints', item.relativePath)
}

function resolveParentFolderHint(relativePath: string): string {
  const clean = (relativePath || '').replace(/\\/g, '/')
  const lastSlash = clean.lastIndexOf('/')
  if (lastSlash <= 0) return ''
  return clean.slice(0, lastSlash)
}

const filteredItems = computed<environment.EnvironmentBlueprintItem[]>(() => {
  const q = keyword.value.trim().toLowerCase()
  const matched = q
    ? items.value.filter((item) => (
      item.name.toLowerCase().includes(q)
      || item.relativePath.toLowerCase().includes(q)
    ))
    : items.value
  // 目录优先排在前面，保持与盒子资源库一致的浏览直觉
  return [...matched].sort((a, b) => {
    if (a.type !== b.type) return a.type === 'folder' ? -1 : 1
    return a.name.localeCompare(b.name, 'zh-CN')
  })
})

const selectedItem = computed<environment.EnvironmentBlueprintItem | null>(() => (
  items.value.find((item) => item.id === selectedId.value && item.type === 'blueprint') ?? null
))

const selectedDetailEntry = computed<BlueprintDetailEntry | null>(() => (
  selectedItem.value ? detailCache.value[selectedItem.value.id] ?? null : null
))

const selectedMetaMetrics = computed(() => {
  const parsed = selectedDetailEntry.value?.detail?.parsed
  if (!parsed) return null
  const buildings = parsed.summary?.buildingCount ?? 0
  const areas = parsed.summary?.areaCount ?? 0
  const boxX = parsed.binary?.dragBoxSize?.x ?? 0
  const boxY = parsed.binary?.dragBoxSize?.y ?? 0
  const version = (parsed.meta?.gameVersion || '').trim()
  const description = (parsed.meta?.description || '').trim()
  return {
    buildings,
    areas,
    footprint: boxX > 0 && boxY > 0 ? `${boxX} × ${boxY}` : '',
    version,
    description,
  }
})

const inlineCodeBytes = computed(() => new TextEncoder().encode(inlineCode.value.trim()).length)
const isInlineTooLarge = computed(() => inlineCodeBytes.value > MAX_BLUEPRINT_BYTES)

const canConfirm = computed(() => {
  if (confirming.value || pickingLocal.value) return false
  if (activeTab.value === 'inline') {
    return inlineName.value.trim().length > 0 && inlineCode.value.trim().length > 0 && !isInlineTooLarge.value
  }
  const item = selectedItem.value
  if (!item) return false
  if (resolveBlueprintDisabledReason(item)) return false
  const ext = (item.extension || '').toLowerCase()
  if (ext === '.txt' && !resolveBlueprintLibraryPath(item)) return false
  return true
})

// =============== 托管目录加载与异步蓝图结构解析 ===============
async function loadBlueprintDirectory(parentId: string, refreshOverview = false): Promise<void> {
  const seq = ++loadSequence
  loading.value = true
  loadError.value = ''
  if (refreshOverview) {
    detailCache.value = {}
  }
  try {
    if (refreshOverview || !appDataRoot.value) {
      const overview = await GetOverview()
      if (seq !== loadSequence) return
      appDataRoot.value = overview.appDataRoot || ''
    }
    const page = await ListBlueprints(parentId, '')
    if (seq !== loadSequence) return
    currentParentId.value = page.parentId || ''
    breadcrumbs.value = page.breadcrumbs ?? []
    items.value = page.items ?? []
    totalBlueprints.value = page.totalBlueprints ?? 0
    totalFolders.value = page.totalFolders ?? 0

    // 若当前目录存在与 initial 路径匹配的蓝图，自动回显选中态
    if (props.initial?.mode === 'file' && props.initial.file?.path) {
      const targetKey = normalizePathForCompare(props.initial.file.path)
      const matched = items.value.find((item) => (
        item.type === 'blueprint'
        && !resolveBlueprintDisabledReason(item)
        && normalizePathForCompare(resolveBlueprintLibraryPath(item)) === targetKey
      ))
      if (matched) {
        selectedId.value = matched.id
        void ensureBlueprintDetail(matched)
      } else if (!items.value.some((item) => item.id === selectedId.value)) {
        selectedId.value = ''
      }
    } else if (!items.value.some((item) => item.id === selectedId.value)) {
      selectedId.value = ''
    }
  } catch (error) {
    if (seq !== loadSequence) return
    loadError.value = `读取盒子蓝图库失败：${formatErrorMessage(error)}`
  } finally {
    if (seq === loadSequence) {
      loading.value = false
    }
  }
}

async function ensureBlueprintDetail(item: environment.EnvironmentBlueprintItem): Promise<environment.EnvironmentBlueprintDetail | null> {
  const existing = detailCache.value[item.id]
  if (existing && !existing.loading) {
    return existing.detail
  }
  detailCache.value = {
    ...detailCache.value,
    [item.id]: {loading: true, detail: null, error: ''},
  }
  try {
    const detail = await GetBlueprintDetail(item.id)
    detailCache.value = {
      ...detailCache.value,
      [item.id]: {loading: false, detail, error: ''},
    }
    return detail
  } catch (error) {
    detailCache.value = {
      ...detailCache.value,
      [item.id]: {loading: false, detail: null, error: formatErrorMessage(error)},
    }
    return null
  }
}

watch(() => props.show, (open) => {
  confirmSequence++
  confirming.value = false
  if (!open) {
    loadSequence++
    loading.value = false
    return
  }
  keyword.value = ''
  loadError.value = ''
  detailCache.value = {}
  if (props.initial?.mode === 'inline') {
    activeTab.value = 'inline'
    inlineName.value = props.initial.name
    inlineCode.value = props.initial.blueprintCode || ''
  } else {
    activeTab.value = 'library'
    inlineName.value = ''
    inlineCode.value = ''
  }
  void loadBlueprintDirectory('', true)
})

// =============== 卡片交互与确认提交 ===============
function handleCardClick(item: environment.EnvironmentBlueprintItem): void {
  if (item.type === 'folder') {
    keyword.value = ''
    selectedId.value = ''
    void loadBlueprintDirectory(item.id)
    return
  }
  if (resolveBlueprintDisabledReason(item)) return
  selectedId.value = item.id
  void ensureBlueprintDetail(item)
}

function handleCardDoubleClick(item: environment.EnvironmentBlueprintItem): void {
  if (item.type !== 'blueprint' || resolveBlueprintDisabledReason(item)) return
  selectedId.value = item.id
  void confirmSelection()
}

function navigateToFolder(parentId: string): void {
  if (parentId === currentParentId.value && !keyword.value) return
  keyword.value = ''
  selectedId.value = ''
  void loadBlueprintDirectory(parentId)
}

async function handlePickLocalFile(): Promise<void> {
  if (pickingLocal.value || confirming.value) return
  const seq = ++confirmSequence
  pickingLocal.value = true
  try {
    const result = await selectForumResourceFile('blueprint')
    if (!props.show || seq !== confirmSequence) return
    if (result.canceled || !result.files.length) return
    const file = result.files[0]
    emit('confirm', {
      mode: 'file',
      name: file.name,
      file,
    })
    emit('update:show', false)
  } catch (error) {
    if (props.show && seq === confirmSequence) {
      message.error(formatErrorMessage(error))
    }
  } finally {
    pickingLocal.value = false
  }
}

async function confirmSelection(): Promise<void> {
  if (!canConfirm.value) return

  if (activeTab.value === 'inline') {
    emit('confirm', {
      mode: 'inline',
      name: inlineName.value.trim(),
      blueprintCode: inlineCode.value.trim(),
    })
    emit('update:show', false)
    return
  }

  const item = selectedItem.value
  if (!item) return
  const ext = (item.extension || '').toLowerCase()

  if (ext === '.bp') {
    const seq = ++confirmSequence
    confirming.value = true
    try {
      const detail = await ensureBlueprintDetail(item)
      // 异步解析返回后确认弹窗仍打开且属于当前确认请求，避免用户中途关闭后静默插入。
      if (!props.show || seq !== confirmSequence) return
      const trimmedCode = detail?.code?.trim() || ''
      if (!trimmedCode) {
        message.error('无法读取该 .bp 蓝图编码，请改用 .txt 蓝图或手动粘贴编码。')
        return
      }
      if (new TextEncoder().encode(trimmedCode).length > MAX_BLUEPRINT_BYTES) {
        message.error('该蓝图编码超过 512 KiB 上限，无法插入。')
        return
      }
      emit('confirm', {
        mode: 'inline',
        name: item.name,
        blueprintCode: trimmedCode,
      })
      emit('update:show', false)
    } finally {
      if (seq === confirmSequence) {
        confirming.value = false
      }
    }
    return
  }

  const filePath = resolveBlueprintLibraryPath(item)
  if (!filePath) {
    message.error('未能解析盒子蓝图库路径，请刷新后重试或改用本地选择。')
    return
  }
  const fileName = item.relativePath.replace(/\\/g, '/').split('/').pop() || `${item.name}.txt`
  const file: ForumSelectedLocalFile = {
    path: filePath,
    name: fileName,
    size: item.sizeBytes,
    ext: '.txt',
    contentType: 'text/plain; charset=utf-8',
  }
  emit('confirm', {
    mode: 'file',
    name: item.name || fileName,
    file,
  })
  emit('update:show', false)
}
</script>

<template>
  <!-- ~ 选择蓝图弹窗（盒子蓝图库网格 + 内联蓝图编码） -->
  <!-- * 说明：默认展示盒子托管的蓝图目录与网格卡片，提供格式、体积、启用状态与建筑/尺寸摘要；也可切换粘贴编码或直接选择本地 .txt 文件 -->
  <!-- * 交互：点击文件夹逐层浏览，面包屑快速返回；单击蓝图选中并加载结构摘要，双击直接插入正文 -->
  <!-- * 边界：二进制结构解析失败不阻塞合法 .txt 蓝图上传；超限、空文件及不支持格式在网格中置灰禁选 -->
  <n-modal
    :show="show"
    preset="card"
    title="选择蓝图"
    style="width: min(92vw, 760px);"
    @update:show="emit('update:show', $event)"
  >
    <n-tabs v-model:value="activeTab" type="line" size="small">
      <n-tab-pane name="library" :tab="totalBlueprints > 0 ? `盒子蓝图库 (${totalBlueprints})` : '盒子蓝图库'">
        <div class="library-picker">
          <!-- 顶部搜索、统计与刷新 -->
          <div class="picker-toolbar">
            <n-input
              v-model:value="keyword"
              size="small"
              placeholder="筛选当前目录的蓝图或文件夹…"
              clearable
            >
              <template #prefix><Search :size="14" /></template>
            </n-input>
            <span v-if="!loading && !loadError" class="toolbar-summary type-mono">
              {{ totalBlueprints }} 蓝图<template v-if="totalFolders > 0"> · {{ totalFolders }} 目录</template>
            </span>
            <button
              type="button"
              class="refresh-btn"
              title="刷新盒子蓝图库"
              aria-label="刷新盒子蓝图库"
              :disabled="loading"
              @click="loadBlueprintDirectory(currentParentId, true)"
            >
              <RefreshCw :size="14" :class="{'is-spinning': loading}" />
            </button>
          </div>

          <!-- 目录面包屑导航 -->
          <nav v-if="breadcrumbs.length > 0" class="breadcrumb-bar" aria-label="蓝图目录路径">
            <button type="button" class="crumb-btn" @click="navigateToFolder('')">
              <FolderOpen :size="13" />
              <span>全部蓝图</span>
            </button>
            <template v-for="(crumb, idx) in breadcrumbs" :key="crumb.id">
              <ChevronRight :size="12" class="crumb-sep" aria-hidden="true" />
              <button
                type="button"
                class="crumb-btn"
                :class="{'is-current': idx === breadcrumbs.length - 1}"
                @click="navigateToFolder(crumb.id)"
              >
                <span>{{ crumb.name }}</span>
              </button>
            </template>
          </nav>

          <!-- 错误 / 加载 / 空态 -->
          <div v-if="loadError" class="picker-empty is-error">
            <p>{{ loadError }}</p>
            <n-button size="tiny" secondary @click="loadBlueprintDirectory(currentParentId, true)">重试</n-button>
          </div>

          <div v-else-if="loading && !items.length" class="picker-grid" role="status" aria-label="正在读取蓝图列表" aria-busy="true">
            <div v-for="(tile, idx) in blueprintSkeletonTiles" :key="idx" class="bp-tile is-skeleton" aria-hidden="true">
              <div class="tile-head">
                <span class="ds-skel ds-skel-round" style="width: 16px; height: 16px;" />
                <span
                  class="ds-skel ds-skel-soft"
                  :class="tile.isFolder ? 'ds-skel-round' : 'ds-skel-pill'"
                  :style="{width: tile.isFolder ? '36px' : '50px', height: '18px'}"
                />
              </div>

              <div class="skel-tile-name">
                <span class="ds-skel ds-skel-strong" :style="{width: tile.nameWidth, height: '14px'}" />
                <span v-if="tile.secondLine" class="ds-skel" :style="{width: tile.secondLine, height: '13px'}" />
              </div>

              <div class="tile-meta">
                <span class="meta-primary">
                  <span v-if="!tile.isFolder" class="ds-skel ds-skel-soft" style="width: 24px; height: 11px;" />
                  <span class="ds-skel ds-skel-soft" :style="{width: tile.sizeWidth, height: '11px'}" />
                </span>
                <span class="ds-skel ds-skel-soft" style="width: 42px; height: 11px;" />
              </div>
            </div>
          </div>

          <div v-else-if="!filteredItems.length" class="picker-empty">
            <template v-if="keyword.trim()">
              <p>当前目录下未找到匹配「{{ keyword.trim() }}」的蓝图或文件夹。</p>
              <n-button size="tiny" secondary @click="keyword = ''">清空筛选</n-button>
            </template>
            <template v-else>
              <p>
                {{ currentParentId ? '该目录暂无蓝图文件。' : '盒子蓝图库暂无托管蓝图，可先在「资源 → 蓝图」导入管理，或通过左下角选择本地 .txt 文件。' }}
              </p>
              <n-button v-if="currentParentId" size="tiny" secondary @click="navigateToFolder('')">返回根目录</n-button>
            </template>
          </div>

          <!-- 蓝图与目录网格 -->
          <div v-else class="picker-grid" role="listbox" aria-label="盒子托管蓝图列表">
            <button
              v-for="item in filteredItems"
              :key="item.id"
              type="button"
              class="bp-tile"
              :class="{
                'is-folder': item.type === 'folder',
                'is-enabled': item.type === 'blueprint' && item.state === 'enabled' && !resolveBlueprintDisabledReason(item),
                'is-selected': item.type === 'blueprint' && selectedId === item.id,
                'is-disabled': item.type === 'blueprint' && Boolean(resolveBlueprintDisabledReason(item)),
              }"
              :disabled="item.type === 'blueprint' && Boolean(resolveBlueprintDisabledReason(item))"
              :aria-pressed="item.type === 'blueprint' ? selectedId === item.id : undefined"
              :title="resolveBlueprintDisabledReason(item) || item.name"
              @click="handleCardClick(item)"
              @dblclick="handleCardDoubleClick(item)"
            >
              <!-- 顶部：图标 + 状态 / 选中标记 -->
              <div class="tile-head">
                <span class="tile-icon" aria-hidden="true">
                  <Folder v-if="item.type === 'folder'" :size="16" :stroke-width="1.85" />
                  <FileCode2 v-else :size="16" :stroke-width="1.85" />
                </span>

                <span v-if="item.type === 'folder'" class="tile-folder-cue">
                  <span>目录</span>
                  <ChevronRight :size="12" />
                </span>

                <span v-else-if="selectedId === item.id" class="tile-check" aria-label="已选中">
                  <Check :size="12" :stroke-width="2.6" />
                </span>

                <span
                  v-else-if="resolveBlueprintDisabledReason(item)"
                  class="tile-status is-invalid"
                >
                  {{ resolveBlueprintDisabledReason(item) }}
                </span>

                <span
                  v-else
                  class="tile-status"
                  :class="item.state === 'enabled' ? 'is-on' : 'is-off'"
                >
                  <i class="status-dot" aria-hidden="true" />
                  {{ resolveBlueprintStatusText(item) }}
                </span>
              </div>

              <!-- 中部：名称（最多两行截断） -->
              <div class="tile-name">{{ item.name }}</div>

              <!-- 底部：简洁元信息 -->
              <div class="tile-meta">
                <template v-if="item.type === 'folder'">
                  <span class="meta-primary type-mono">{{ item.childCount }} 项</span>
                  <span v-if="item.sizeBytes > 0" class="meta-secondary type-mono">{{ formatFileSize(item.sizeBytes) }}</span>
                </template>
                <template v-else>
                  <span class="meta-primary">
                    <span class="ext-tag type-display">{{ resolveFormatLabel(item) }}</span>
                    <span class="type-mono">{{ formatFileSize(item.sizeBytes) }}</span>
                  </span>
                  <span class="meta-secondary type-mono">{{ formatCompactDate(item.updatedAt) }}</span>
                </template>
              </div>
            </button>
          </div>

          <!-- 底部已选蓝图信息摘要条 -->
          <div class="selection-strip" :class="{'is-active': Boolean(selectedItem)}">
            <template v-if="selectedItem">
              <div class="strip-top">
                <span class="strip-name" :title="selectedItem.name">{{ selectedItem.name }}</span>
                <span v-if="resolveParentFolderHint(selectedItem.relativePath)" class="strip-folder type-mono">
                  {{ resolveParentFolderHint(selectedItem.relativePath) }}
                </span>
                <span class="strip-size type-mono">
                  {{ formatFileSize(selectedItem.sizeBytes) }} / 512 KB · {{ formatCompactDateTime(selectedItem.updatedAt) }}
                </span>
              </div>

              <div class="strip-detail">
                <template v-if="selectedDetailEntry?.loading">
                  <span class="metric-chip" aria-hidden="true">
                    <span class="metric-label">建筑</span>
                    <span class="ds-skel ds-skel-strong ds-skel-inline" style="width: 34px; height: 12px;" />
                  </span>
                  <span class="metric-chip" aria-hidden="true">
                    <span class="metric-label">尺寸</span>
                    <span class="ds-skel ds-skel-soft ds-skel-inline" style="width: 46px; height: 12px;" />
                  </span>
                  <span class="metric-chip" aria-hidden="true">
                    <span class="metric-label">版本</span>
                    <span class="ds-skel ds-skel-soft ds-skel-inline" style="width: 56px; height: 12px;" />
                  </span>
                </template>
                <template v-else-if="selectedMetaMetrics">
                  <span class="metric-chip">
                    <span class="metric-label">建筑</span>
                    <strong class="type-display">{{ selectedMetaMetrics.buildings.toLocaleString() }}</strong>
                  </span>
                  <span v-if="selectedMetaMetrics.footprint" class="metric-chip">
                    <span class="metric-label">尺寸</span>
                    <strong class="type-mono">{{ selectedMetaMetrics.footprint }}</strong>
                  </span>
                  <span v-if="selectedMetaMetrics.areas > 1" class="metric-chip">
                    <span class="metric-label">区域</span>
                    <strong class="type-display">{{ selectedMetaMetrics.areas }}</strong>
                  </span>
                  <span v-if="selectedMetaMetrics.version" class="metric-chip">
                    <span class="metric-label">版本</span>
                    <strong class="type-mono">{{ selectedMetaMetrics.version }}</strong>
                  </span>
                  <span
                    v-if="selectedMetaMetrics.description && selectedMetaMetrics.description !== selectedItem.name"
                    class="strip-desc"
                    :title="selectedMetaMetrics.description"
                  >
                    {{ selectedMetaMetrics.description }}
                  </span>
                </template>
                <span v-else-if="selectedDetailEntry?.error" class="strip-muted">
                  {{ selectedItem.extension.toLowerCase() === '.bp'
                    ? '未能解析该 .bp 蓝图编码，请改选 .txt 蓝图。'
                    : '结构预览暂不可用，确认后仍将按原 .txt 蓝图文件上传。' }}
                </span>
                <span v-else class="strip-muted">确认后将直接关联盒子托管的蓝图文件并插入正文。</span>
              </div>
            </template>

            <span v-else class="strip-placeholder">
              点击卡片选中蓝图（双击可直接插入），或从左下角选择本地 .txt 蓝图文件。
            </span>
          </div>
        </div>
      </n-tab-pane>

      <n-tab-pane name="inline" tab="粘贴蓝图编码">
        <div class="inline-form">
          <div class="form-field">
            <label class="field-label">蓝图名称</label>
            <n-input
              v-model:value="inlineName"
              placeholder="例如：黑雾防线全自动产线"
              maxlength="120"
              clearable
            />
          </div>
          <div class="form-field">
            <div class="field-label-row">
              <label class="field-label">蓝图编码</label>
              <span class="field-counter type-mono" :class="{'is-error': isInlineTooLarge}">
                {{ formatFileSize(inlineCodeBytes) }} / 512 KB
              </span>
            </div>
            <n-input
              v-model:value="inlineCode"
              type="textarea"
              class="type-mono"
              :autosize="{minRows: 6, maxRows: 11}"
              placeholder="粘贴游戏内复制的 BLUEPRINT:... 编码"
            />
          </div>
          <p v-if="isInlineTooLarge" class="field-hint is-error">
            蓝图编码已超过 512 KiB 上限，无法提交。
          </p>
          <p v-else class="field-hint">
            上限 512 KiB；也可切换至「盒子蓝图库」或点击左下角选择本地 .txt 蓝图文件。
          </p>
        </div>
      </n-tab-pane>
    </n-tabs>

    <template #footer>
      <div class="modal-footer">
        <n-button
          quaternary
          size="small"
          class="local-pick-btn"
          :loading="pickingLocal"
          :disabled="confirming"
          @click="handlePickLocalFile"
        >
          <template #icon><FolderOpen :size="14" /></template>
          从本地选择 .txt 文件
        </n-button>

        <div class="footer-right">
          <n-button secondary @click="emit('update:show', false)">取消</n-button>
          <n-button type="primary" :loading="confirming" :disabled="!canConfirm" @click="confirmSelection">
            插入到正文
          </n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
.library-picker {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-top: 6px;
}

.picker-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
}

.toolbar-summary {
  flex-shrink: 0;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
}

.refresh-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.is-spinning {
  animation: picker-spin 900ms linear infinite;
}

@keyframes picker-spin {
  to {
    transform: rotate(360deg);
  }
}

.breadcrumb-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  padding: 5px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
}

.crumb-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-current {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.crumb-sep {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.picker-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  max-height: 316px;
  overflow-y: auto;
  padding-right: 4px;
}

.bp-tile {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  min-height: 98px;
  padding: 10px 11px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &.is-skeleton {
    cursor: default;
    pointer-events: none;
  }

  &:hover:not(:disabled):not(.is-skeleton) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }

  &.is-folder {
    .tile-icon {
      color: var(--ds-folder-accent);
    }

    &:hover {
      border-color: var(--ds-folder-accent);
    }
  }

  &.is-enabled .tile-icon {
    color: var(--ds-res-on);
  }

  &.is-selected {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
  }

  &.is-disabled {
    opacity: 0.5;
    cursor: not-allowed;
    border-style: dashed;
  }
}

.tile-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-height: 20px;
}

.tile-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.tile-folder-cue {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-size: 11px;
  color: var(--ds-folder-accent);
}

.tile-check {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 999px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  flex-shrink: 0;
}

.tile-status {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 11px;
  line-height: 1.4;
  white-space: nowrap;

  &.is-on {
    background: var(--ds-res-on-soft);
    color: var(--ds-res-on);

    .status-dot {
      background: var(--ds-res-on);
    }
  }

  &.is-off {
    background: var(--ds-res-off-soft);
    color: var(--ds-text-muted);

    .status-dot {
      border: 1.5px solid var(--ds-res-off);
      background: transparent;
    }
  }

  &.is-invalid {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.status-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  flex-shrink: 0;
}

.tile-name {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.38;
  color: var(--ds-text-primary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
  margin-bottom: auto;
}

.skel-tile-name {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-bottom: auto;
}

.tile-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.meta-primary {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
}

.ext-tag {
  font-size: 10px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.meta-secondary {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--ds-text-muted);
}

.picker-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 168px;
  padding: 20px 16px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  text-align: center;

  p {
    margin: 0;
    max-width: 420px;
    font-size: 12.5px;
    line-height: 1.6;
    color: var(--ds-text-muted);
  }

  &.is-error p {
    color: var(--ds-error);
  }
}

.selection-strip {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 52px;
  justify-content: center;
  padding: 9px 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);

  &.is-active {
    border-color: var(--ds-border-default);
  }
}

.strip-top {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 6px 10px;
}

.strip-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.strip-folder {
  font-size: 11px;
  color: var(--ds-folder-accent);
}

.strip-size {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.strip-detail {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
  font-size: 12px;
}

.metric-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ds-text-primary);
  font-size: 12px;

  strong {
    font-weight: 600;
  }
}

.metric-label {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.strip-desc {
  flex: 1;
  min-width: 140px;
  font-size: 11.5px;
  color: var(--ds-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.strip-muted,
.strip-placeholder {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.inline-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 6px;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.field-label-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.field-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.field-counter {
  font-size: 11.5px;
  color: var(--ds-text-muted);

  &.is-error {
    color: var(--ds-error);
  }
}

.field-hint {
  margin: 0;
  font-size: 12px;
  color: var(--ds-text-muted);

  &.is-error {
    color: var(--ds-error);
  }
}

.modal-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.footer-right {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

@media (max-width: 640px) {
  .picker-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 440px) {
  .picker-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
