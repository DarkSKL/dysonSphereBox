<script setup lang="ts">
import {
  Check,
  FileArchive,
  FolderOpen,
  RefreshCw,
  Search,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import {
  GetOverview,
  ListSaves,
  RefreshSaves,
} from '../../../wailsjs/go/environment/EnvironmentManagerService'
import type {environment} from '../../../wailsjs/go/models'
import {selectForumResourceFile} from '../../services/forum'
import type {ForumSelectedLocalFile} from '../../types/forum'
import {formatErrorMessage, formatFileSize} from '../../utils/format'
import {
  formatCompactDate,
  formatCompactDateTime,
  joinNativePath,
  normalizePathForCompare,
} from './forum-editor-types'

// =============== 存档资源网格选择器弹窗 ===============
// 说明：与蓝图选择器保持一致的网格卡片设计，直接展示盒子识别到的游戏 .dsv 主存档列表（含存档类型、文件大小与修改时间），同时保留本地 .dsv 选择入口。
// 交互：支持按名称筛选、刷新存档目录、单击查看摘要与双击直接插入正文；底部提供从本地选择任意 .dsv 存档文件的快捷入口。
// 边界：严格对齐论坛上传限制（仅 .dsv、非空、上限 512 MiB）；超出上限或空文件在网格中置灰禁选。

const props = defineProps<{
  show: boolean
  initial?: ForumSelectedLocalFile | null
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'confirm', file: ForumSelectedLocalFile): void
}>()

const MAX_SAVE_BYTES = 512 * 1024 * 1024
const message = useMessage()

const saveSkeletonTiles = [
  {badgePill: true, badgeWidth: '52px', nameWidth: '78%', secondLine: '', sizeWidth: '50px'},
  {badgePill: false, badgeWidth: '26px', nameWidth: '88%', secondLine: '48%', sizeWidth: '58px'},
  {badgePill: false, badgeWidth: '26px', nameWidth: '68%', secondLine: '', sizeWidth: '46px'},
  {badgePill: true, badgeWidth: '52px', nameWidth: '82%', secondLine: '42%', sizeWidth: '54px'},
  {badgePill: false, badgeWidth: '26px', nameWidth: '74%', secondLine: '', sizeWidth: '48px'},
  {badgePill: false, badgeWidth: '26px', nameWidth: '90%', secondLine: '54%', sizeWidth: '62px'},
] as const

// =============== 托管存档列表状态 ===============
const saveRootPath = ref('')
const saveRootExists = ref(true)
const saveRootMessage = ref('')
const saves = ref<environment.EnvironmentSaveItem[]>([])
const keyword = ref('')
const loading = ref(false)
const loadError = ref('')
const selectedId = ref('')
const pickingLocal = ref(false)

let loadSequence = 0

// =============== 存档校验与标签识别 ===============
function resolveSaveDisabledReason(item: environment.EnvironmentSaveItem): string {
  if (!Number.isFinite(item.sizeBytes) || item.sizeBytes <= 0) {
    return '空文件'
  }
  if (item.sizeBytes > MAX_SAVE_BYTES) {
    return '超过 512 MB'
  }
  return ''
}

function resolveSaveKindTag(item: environment.EnvironmentSaveItem): {label: string; isFormat: boolean} {
  const lower = (item.name || '').toLowerCase()
  if (lower === '_lastexit_') return {label: '退出存档', isFormat: false}
  if (lower.startsWith('_autosave')) return {label: '自动存档', isFormat: false}
  return {label: 'DSV', isFormat: true}
}

function resolveSavePath(item: environment.EnvironmentSaveItem): string {
  return joinNativePath(saveRootPath.value, item.relativePath || item.fileName)
}

function resolveSaveSubfolder(relativePath: string): string {
  const clean = (relativePath || '').replace(/\\/g, '/')
  const lastSlash = clean.lastIndexOf('/')
  if (lastSlash <= 0) return ''
  return clean.slice(0, lastSlash)
}

const filteredSaves = computed<environment.EnvironmentSaveItem[]>(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return saves.value
  return saves.value.filter((item) => (
    item.name.toLowerCase().includes(q)
    || item.fileName.toLowerCase().includes(q)
    || item.relativePath.toLowerCase().includes(q)
  ))
})

const selectedSave = computed<environment.EnvironmentSaveItem | null>(() => (
  saves.value.find((item) => item.id === selectedId.value) ?? null
))

const canConfirm = computed(() => {
  if (pickingLocal.value || !selectedSave.value) return false
  if (resolveSaveDisabledReason(selectedSave.value)) return false
  return Boolean(resolveSavePath(selectedSave.value))
})

// =============== 托管存档加载与刷新 ===============
async function loadSaveLibrary(forceRefresh = false): Promise<void> {
  const seq = ++loadSequence
  loading.value = true
  loadError.value = ''
  try {
    const [overview, list] = await Promise.all([
      GetOverview(),
      forceRefresh ? RefreshSaves() : ListSaves(''),
    ])
    if (seq !== loadSequence) return
    saveRootPath.value = overview.saveRoot?.path || ''
    saveRootExists.value = Boolean(overview.saveRoot?.exists)
    saveRootMessage.value = overview.saveRoot?.message || ''
    saves.value = list ?? []

    if (props.initial?.path) {
      const targetKey = normalizePathForCompare(props.initial.path)
      const matched = saves.value.find((item) => (
        !resolveSaveDisabledReason(item)
        && normalizePathForCompare(resolveSavePath(item)) === targetKey
      ))
      if (matched) {
        selectedId.value = matched.id
      } else if (!saves.value.some((item) => item.id === selectedId.value)) {
        selectedId.value = ''
      }
    } else if (!saves.value.some((item) => item.id === selectedId.value)) {
      selectedId.value = ''
    }
  } catch (error) {
    if (seq !== loadSequence) return
    loadError.value = `读取盒子存档列表失败：${formatErrorMessage(error)}`
  } finally {
    if (seq === loadSequence) {
      loading.value = false
    }
  }
}

watch(() => props.show, (open) => {
  if (!open) return
  keyword.value = ''
  loadError.value = ''
  void loadSaveLibrary(false)
})

// =============== 卡片交互与确认提交 ===============
function handleCardClick(item: environment.EnvironmentSaveItem): void {
  if (resolveSaveDisabledReason(item)) return
  selectedId.value = item.id
}

function handleCardDoubleClick(item: environment.EnvironmentSaveItem): void {
  if (resolveSaveDisabledReason(item)) return
  selectedId.value = item.id
  confirmSelection()
}

async function handlePickLocalFile(): Promise<void> {
  if (pickingLocal.value) return
  pickingLocal.value = true
  try {
    const result = await selectForumResourceFile('save')
    if (result.canceled || !result.files.length) return
    emit('confirm', result.files[0])
    emit('update:show', false)
  } catch (error) {
    message.error(formatErrorMessage(error))
  } finally {
    pickingLocal.value = false
  }
}

function confirmSelection(): void {
  if (!canConfirm.value || !selectedSave.value) return
  const item = selectedSave.value
  const filePath = resolveSavePath(item)
  if (!filePath) {
    message.error('未能定位游戏存档目录，请刷新后重试或改用本地选择。')
    return
  }
  const file: ForumSelectedLocalFile = {
    path: filePath,
    name: item.fileName || `${item.name}.dsv`,
    size: item.sizeBytes,
    ext: '.dsv',
    contentType: 'application/octet-stream',
  }
  emit('confirm', file)
  emit('update:show', false)
}
</script>

<template>
  <!-- ~ 选择存档弹窗（盒子托管存档网格） -->
  <!-- * 说明：展示盒子定位到的游戏 .dsv 主存档网格卡片，包含存档名称、自动/退出标识、文件大小与最后修改时间；底部支持从本地选择 .dsv -->
  <!-- * 交互：支持即时筛选、刷新游戏存档目录、单击选中并查看摘要、双击快速插入正文 -->
  <!-- * 边界：仅允许选择非空且不超过 512 MiB 的 .dsv 主存档，超限存档在网格中置灰禁选 -->
  <n-modal
    :show="show"
    preset="card"
    title="选择存档"
    style="width: min(92vw, 760px);"
    @update:show="emit('update:show', $event)"
  >
    <div class="save-picker">
      <!-- 顶部搜索、计数与刷新 -->
      <div class="picker-toolbar">
        <n-input
          v-model:value="keyword"
          size="small"
          placeholder="搜索存档名称或文件名…"
          clearable
        >
          <template #prefix><Search :size="14" /></template>
        </n-input>
        <span v-if="!loading && !loadError" class="toolbar-summary type-mono">
          {{ saves.length }} 个存档
        </span>
        <button
          type="button"
          class="refresh-btn"
          title="重新扫描游戏存档目录"
          aria-label="重新扫描游戏存档目录"
          :disabled="loading"
          @click="loadSaveLibrary(true)"
        >
          <RefreshCw :size="14" :class="{'is-spinning': loading}" />
        </button>
      </div>

      <!-- 当前存档目录提示条 -->
      <div v-if="saveRootPath" class="root-path-bar" :class="{'is-warn': !saveRootExists}">
        <span class="root-label">存档目录</span>
        <span class="root-value type-mono" :title="saveRootPath">{{ saveRootPath }}</span>
      </div>

      <!-- 错误 / 加载 / 空态 -->
      <div v-if="loadError" class="picker-empty is-error">
        <p>{{ loadError }}</p>
        <n-button size="tiny" secondary @click="loadSaveLibrary(true)">重试</n-button>
      </div>

      <div v-else-if="loading && !saves.length" class="picker-grid" role="status" aria-label="正在读取存档列表" aria-busy="true">
        <div v-for="(tile, idx) in saveSkeletonTiles" :key="idx" class="save-tile is-skeleton" aria-hidden="true">
          <div class="tile-head">
            <span class="ds-skel ds-skel-round" style="width: 16px; height: 16px;" />
            <span
              class="ds-skel ds-skel-soft"
              :class="tile.badgePill ? 'ds-skel-pill' : 'ds-skel-round'"
              :style="{width: tile.badgeWidth, height: tile.badgePill ? '17px' : '13px'}"
            />
          </div>

          <div class="skel-tile-name">
            <span class="ds-skel ds-skel-strong" :style="{width: tile.nameWidth, height: '14px'}" />
            <span v-if="tile.secondLine" class="ds-skel" :style="{width: tile.secondLine, height: '13px'}" />
          </div>

          <div class="tile-meta">
            <span class="ds-skel ds-skel-soft" :style="{width: tile.sizeWidth, height: '11px'}" />
            <span class="ds-skel ds-skel-soft" style="width: 58px; height: 11px;" />
          </div>
        </div>
      </div>

      <div v-else-if="!filteredSaves.length" class="picker-empty">
        <template v-if="keyword.trim()">
          <p>未找到匹配「{{ keyword.trim() }}」的存档文件。</p>
          <n-button size="tiny" secondary @click="keyword = ''">清空搜索</n-button>
        </template>
        <template v-else>
          <p>
            {{ saveRootMessage || '未在游戏存档目录中扫描到 .dsv 存档，可在「资源 → 存档」确认目录，或通过左下角直接选择本地 .dsv 文件。' }}
          </p>
        </template>
      </div>

      <!-- 存档网格 -->
      <div v-else class="picker-grid" role="listbox" aria-label="游戏主存档列表">
        <button
          v-for="item in filteredSaves"
          :key="item.id"
          type="button"
          class="save-tile"
          :class="{
            'is-selected': selectedId === item.id,
            'is-disabled': Boolean(resolveSaveDisabledReason(item)),
          }"
          :disabled="Boolean(resolveSaveDisabledReason(item))"
          :aria-pressed="selectedId === item.id"
          :title="resolveSaveDisabledReason(item) || item.fileName"
          @click="handleCardClick(item)"
          @dblclick="handleCardDoubleClick(item)"
        >
          <div class="tile-head">
            <span class="tile-icon" aria-hidden="true">
              <FileArchive :size="16" :stroke-width="1.85" />
            </span>

            <span v-if="selectedId === item.id" class="tile-check" aria-label="已选中">
              <Check :size="12" :stroke-width="2.6" />
            </span>

            <span v-else-if="resolveSaveDisabledReason(item)" class="tile-badge is-invalid">
              {{ resolveSaveDisabledReason(item) }}
            </span>

            <span
              v-else
              class="tile-badge"
              :class="resolveSaveKindTag(item).isFormat ? 'is-format type-display' : 'is-kind'"
            >
              {{ resolveSaveKindTag(item).label }}
            </span>
          </div>

          <div class="tile-name type-mono">{{ item.name }}</div>

          <div class="tile-meta">
            <span class="meta-size type-mono">{{ formatFileSize(item.sizeBytes) }}</span>
            <span class="meta-date type-mono">{{ formatCompactDate(item.lastModifiedAt, true) }}</span>
          </div>
        </button>
      </div>

      <!-- 底部已选存档摘要条 -->
      <div class="selection-strip" :class="{'is-active': Boolean(selectedSave)}">
        <template v-if="selectedSave">
          <div class="strip-top">
            <span class="strip-name type-mono" :title="selectedSave.fileName">{{ selectedSave.fileName }}</span>
            <span v-if="resolveSaveSubfolder(selectedSave.relativePath)" class="strip-folder type-mono">
              {{ resolveSaveSubfolder(selectedSave.relativePath) }}
            </span>
            <span class="strip-size type-mono">{{ formatFileSize(selectedSave.sizeBytes) }} / 512 MB</span>
          </div>
          <div class="strip-detail">
            <span class="strip-muted">最后修改于</span>
            <span class="strip-time type-mono">{{ formatCompactDateTime(selectedSave.lastModifiedAt) }}</span>
            <span class="strip-sep" aria-hidden="true">·</span>
            <span class="strip-muted">仅上传所选 .dsv 主存档，不会修改本地存档文件</span>
          </div>
        </template>
        <span v-else class="strip-placeholder">
          点击卡片选中游戏存档（双击可直接插入），或从左下角选择本地 .dsv 存档文件。
        </span>
      </div>
    </div>

    <template #footer>
      <div class="modal-footer">
        <n-button
          quaternary
          size="small"
          class="local-pick-btn"
          :loading="pickingLocal"
          @click="handlePickLocalFile"
        >
          <template #icon><FolderOpen :size="14" /></template>
          从本地选择 .dsv 文件
        </n-button>

        <div class="footer-right">
          <n-button secondary @click="emit('update:show', false)">取消</n-button>
          <n-button type="primary" :disabled="!canConfirm" @click="confirmSelection">
            插入到正文
          </n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
.save-picker {
  display: flex;
  flex-direction: column;
  gap: 10px;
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

.root-path-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  font-size: 11.5px;

  &.is-warn {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }
}

.root-label {
  flex-shrink: 0;
  color: var(--ds-text-muted);
}

.root-value {
  flex: 1;
  min-width: 0;
  color: var(--ds-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.picker-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  max-height: 340px;
  overflow-y: auto;
  padding-right: 4px;
}

.save-tile {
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
    border-color: var(--ds-save-accent);
    background: var(--ds-hover-bg);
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
  color: var(--ds-save-accent);
  flex-shrink: 0;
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

.tile-badge {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  line-height: 1.4;
  white-space: nowrap;

  &.is-format {
    font-size: 10.5px;
    font-weight: 600;
    color: var(--ds-save-accent);
  }

  &.is-kind {
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--ds-res-off-soft);
    color: var(--ds-text-secondary);
  }

  &.is-invalid {
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.tile-name {
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.38;
  color: var(--ds-text-primary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-all;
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

.meta-size {
  color: var(--ds-text-secondary);
  white-space: nowrap;
}

.meta-date {
  flex-shrink: 0;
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
    max-width: 440px;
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
  gap: 5px;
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
  gap: 6px;
  font-size: 12px;
}

.strip-time {
  color: var(--ds-text-secondary);
}

.strip-sep,
.strip-muted,
.strip-placeholder {
  font-size: 12px;
  color: var(--ds-text-muted);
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
