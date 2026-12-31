<script setup lang="ts">
import {
  AlertTriangle,
  Bot,
  FolderOpen,
  RefreshCw,
  RotateCcw,
  Trash2,
  ZoomIn,
  ZoomOut,
} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref, watch} from 'vue'
import type {environment} from '../../../../wailsjs/go/models'
import {ClipboardSetText} from '../../../../wailsjs/runtime/runtime'
import {formatDate, formatErrorMessage, formatFileSize} from '../../../utils/format'
import OrbitalLoader from '../../common/orbital-loader.vue'

// =============== 内置机甲鉴赏预览弹窗 ===============
// 说明：以玩家视角重构的精炼双栏鉴赏卡片（左栏官方 216×280 渲染图缩放拖拽舞台，右栏机甲身份、
//       同步状态、提纯去噪配色方案、核心文件档案与进游戏换装微提示），固定高度零滚动条、昼夜双主题适配。
// 交互：滚轮缩放 50%~400%、左键拖拽平移、双击复位；点击色块复制 #RRGGBB；关闭时保持画面至退场动画结束再清理，杜绝塌陷闪烁。
// 边界：只读预览；目录打开与删除机甲由父级执行既有确认流程。

const props = defineProps<{
  readonly show: boolean
  readonly asset: environment.ManagedAsset | null
  readonly loadPreview: (id: string) => Promise<environment.MechaPreviewDetail>
}>()

const emit = defineEmits<{
  (event: 'update:show', visible: boolean): void
  (event: 'after-leave'): void
  (event: 'open-directory'): void
  (event: 'delete', asset: environment.ManagedAsset): void
}>()

const message = useMessage()

// =============== 加载态与版本号防竞态 ===============
const detail = ref<environment.MechaPreviewDetail | null>(null)
const loading = ref(false)
const errorMessage = ref('')
let loadSeq = 0

// =============== 左侧渲染图缩放与拖拽平移 ===============
const MIN_SCALE = 0.5
const MAX_SCALE = 4
const scale = ref(1)
const panX = ref(0)
const panY = ref(0)
const dragging = ref(false)
const imgFailed = ref(false)
let dragPointerId = -1
let dragStartX = 0
let dragStartY = 0
let dragOriginX = 0
let dragOriginY = 0

function resetStageView(): void {
  scale.value = 1
  panX.value = 0
  panY.value = 0
  dragging.value = false
  dragPointerId = -1
}

function clampScale(next: number): number {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, Math.round(next * 100) / 100))
}

function zoomBy(factor: number): void {
  scale.value = clampScale(scale.value * factor)
}

function handleStageWheel(event: WheelEvent): void {
  if (!hasPreviewImage.value) return
  event.preventDefault()
  const factor = event.deltaY < 0 ? 1.16 : 1 / 1.16
  zoomBy(factor)
}

function handlePointerDown(event: PointerEvent): void {
  if (event.button !== 0 || !hasPreviewImage.value) return
  event.preventDefault()
  const target = event.currentTarget as HTMLElement | null
  target?.setPointerCapture(event.pointerId)
  dragging.value = true
  dragPointerId = event.pointerId
  dragStartX = event.clientX
  dragStartY = event.clientY
  dragOriginX = panX.value
  dragOriginY = panY.value
}

function handlePointerMove(event: PointerEvent): void {
  if (!dragging.value || event.pointerId !== dragPointerId) return
  panX.value = dragOriginX + (event.clientX - dragStartX)
  panY.value = dragOriginY + (event.clientY - dragStartY)
}

function handlePointerUp(event: PointerEvent): void {
  if (event.pointerId !== dragPointerId) return
  const target = event.currentTarget as HTMLElement | null
  if (target?.hasPointerCapture(event.pointerId)) {
    target.releasePointerCapture(event.pointerId)
  }
  dragging.value = false
  dragPointerId = -1
}

async function fetchDetail(): Promise<void> {
  const target = props.asset
  const seq = ++loadSeq
  resetStageView()
  imgFailed.value = false
  detail.value = null
  errorMessage.value = ''

  if (!props.show || !target) {
    loading.value = false
    return
  }

  loading.value = true
  try {
    const result = await props.loadPreview(target.id)
    if (seq !== loadSeq || !props.show) return
    detail.value = result
  } catch (error) {
    if (seq !== loadSeq || !props.show) return
    errorMessage.value = formatErrorMessage(error) || '读取机甲预览数据失败'
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

watch(
  () => [props.show, props.asset?.id] as const,
  ([visible, assetId]) => {
    // 关闭瞬间仅取消未完成请求，绝不清空已展示数据，避免退场动画闪烁与尺寸塌陷。
    if (!visible) {
      loadSeq += 1
      loading.value = false
      return
    }
    if (!assetId) return
    if (detail.value?.asset?.id === assetId && !errorMessage.value) return
    void fetchDetail()
  },
  {immediate: true},
)

function handleAfterLeave(): void {
  if (props.show) return
  loadSeq += 1
  loading.value = false
  detail.value = null
  errorMessage.value = ''
  imgFailed.value = false
  resetStageView()
  emit('after-leave')
}

// =============== 玩家视角信息提炼 ===============
const activeAsset = computed(() => detail.value?.asset ?? props.asset)

const previewImageSrc = computed(() => (
  detail.value?.thumbnailDataUrl || props.asset?.thumbnailDataUrl || ''
))

const hasPreviewImage = computed(() => Boolean(previewImageSrc.value && !imgFailed.value))

const scalePercentText = computed(() => `${Math.round(scale.value * 100)}%`)

const imageTransformStyle = computed(() => ({
  transform: `translate(${panX.value}px, ${panY.value}px) scale(${scale.value})`,
}))

const resolutionText = computed(() => {
  const w = detail.value?.thumbnailWidth ?? 0
  const h = detail.value?.thumbnailHeight ?? 0
  return w > 0 && h > 0 ? `${w} × ${h}` : ''
})

// 优先展示有温度的机甲内部名（如「乌拉拉」），下方轻量展示等宽文件名。
const heroTitle = computed(() => {
  const internal = (detail.value?.displayName || activeAsset.value?.displayName || '').trim()
  const assetName = (activeAsset.value?.name || '').trim()
  if (internal && internal !== assetName) return internal
  return assetName || activeAsset.value?.fileName || '机甲预览'
})

const heroSubtitleFile = computed(() => {
  const fileName = (activeAsset.value?.fileName || '').trim()
  if (!fileName || fileName === heroTitle.value) return ''
  return fileName
})

const syncStatusInfo = computed<{label: string; tone: 'synced' | 'game' | 'library'}>(() => {
  const raw = activeAsset.value?.source || ''
  if (raw === 'both') return {label: '已同步至游戏目录', tone: 'synced'}
  if (raw === 'game') return {label: '位于游戏目录', tone: 'game'}
  return {label: '仅在盒子本机库', tone: 'library'}
})

// =============== 配色提纯（严格过滤 alpha === 0 空槽并按 #RRGGBB 去重，最多 8 色） ===============
function normalizeHex6(color: environment.MechaColor): string {
  const raw = (color.hex || '').trim().toUpperCase()
  if (/^#[0-9A-F]{6}$/.test(raw)) return raw
  if (/^#[0-9A-F]{8}$/.test(raw)) return raw.slice(0, 7)
  const toHex = (v: number) => Math.max(0, Math.min(255, Math.round(v || 0))).toString(16).padStart(2, '0').toUpperCase()
  return `#${toHex(color.r)}${toHex(color.g)}${toHex(color.b)}`
}

const curatedPalette = computed<string[]>(() => {
  const d = detail.value
  if (!d) return []
  const seen = new Set<string>()
  const picked: string[] = []

  // 先提取主配色板中的非透明有效色
  for (const color of d.mainColors ?? []) {
    if ((color.a ?? 0) <= 0) continue
    const hex = normalizeHex6(color)
    if (!seen.has(hex)) {
      seen.add(hex)
      picked.push(hex)
    }
    if (picked.length >= 8) return picked
  }

  // 再补充自定义装甲材质中的高频非透明有效色（彻底屏蔽通道号、材质原型 ID 与透明空槽）
  const freq = new Map<string, number>()
  for (const mat of d.armorMaterials ?? []) {
    for (const color of mat.colors ?? []) {
      if ((color.a ?? 0) <= 0) continue
      const hex = normalizeHex6(color)
      if (!seen.has(hex)) {
        freq.set(hex, (freq.get(hex) ?? 0) + 1)
      }
    }
  }
  const rankedArmorColors = Array.from(freq.entries())
    .sort((a, b) => b[1] - a[1])
    .map(([hex]) => hex)

  for (const hex of rankedArmorColors) {
    if (picked.length >= 8) break
    picked.push(hex)
  }

  return picked
})

async function copyHexColor(hex: string): Promise<void> {
  try {
    let copied = false
    if (typeof ClipboardSetText === 'function') {
      copied = await ClipboardSetText(hex)
    }
    if (!copied && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(hex)
      copied = true
    }
    if (!copied) throw new Error('无法写入剪贴板')
    message.success(`已复制色值 ${hex}`)
  } catch (error) {
    message.error(`复制色值失败：${formatErrorMessage(error)}`)
  }
}
</script>

<template>
  <!-- ~ 内置机甲鉴赏预览弹窗 -->
  <!-- * 说明：760×460 稳态宽屏双栏平面卡片，左栏高清渲染图缩放拖拽舞台，右栏身份/配色/档案/换装提示，零冗余技术参数 -->
  <!-- * 交互：滚轮缩放、左键拖拽平移、双击复位、点击色块复制 #RRGGBB；退场动画结束后再清理数据防止尺寸塌陷 -->
  <!-- * 依赖：EnvironmentManagerService.GetMechaPreview 与 ClipboardSetText -->
  <!-- * 边界：仅只读预览；目录打开与删除操作交由父级触发既有二次确认 -->
  <n-modal
    :show="show"
    preset="card"
    title="机甲预览"
    class="mecha-preview-modal"
    :bordered="true"
    :header-style="{padding: '12px 18px'}"
    :content-style="{padding: '0'}"
    :footer-style="{padding: '10px 18px'}"
    @update:show="emit('update:show', $event)"
    @after-leave="handleAfterLeave"
  >
    <div class="mecha-preview-body">
      <!-- 左侧：官方 216×280 高清图舞台 -->
      <div class="mecha-stage-pane">
        <div
          class="mecha-stage-canvas"
          :class="{'is-interactive': hasPreviewImage, 'is-dragging': dragging}"
          @wheel="handleStageWheel"
          @pointerdown="handlePointerDown"
          @pointermove="handlePointerMove"
          @pointerup="handlePointerUp"
          @pointercancel="handlePointerUp"
          @dblclick="resetStageView"
        >
          <img
            v-if="hasPreviewImage"
            :src="previewImageSrc"
            :alt="heroTitle"
            class="mecha-stage-img"
            :style="imageTransformStyle"
            draggable="false"
            @error="imgFailed = true"
          />
          <div v-else-if="!loading" class="mecha-stage-empty">
            <Bot :size="36" :stroke-width="1.5" aria-hidden="true" />
            <span>该机甲文件未内嵌官方预览图</span>
          </div>
          <div v-if="loading && !hasPreviewImage" class="mecha-stage-loading">
            <OrbitalLoader size="md" />
          </div>
        </div>

        <div class="mecha-stage-controls">
          <div class="stage-zoom-group" role="group" aria-label="缩放控制">
            <button
              type="button"
              class="stage-ctrl-btn"
              :disabled="!hasPreviewImage || scale <= MIN_SCALE"
              title="缩小"
              aria-label="缩小"
              @click="zoomBy(1 / 1.2)"
            >
              <ZoomOut :size="13" :stroke-width="1.8" />
            </button>
            <span class="stage-zoom-val type-mono">{{ scalePercentText }}</span>
            <button
              type="button"
              class="stage-ctrl-btn"
              :disabled="!hasPreviewImage || scale >= MAX_SCALE"
              title="放大"
              aria-label="放大"
              @click="zoomBy(1.2)"
            >
              <ZoomIn :size="13" :stroke-width="1.8" />
            </button>
            <span class="stage-ctrl-div" aria-hidden="true" />
            <button
              type="button"
              class="stage-ctrl-btn"
              :disabled="!hasPreviewImage || (scale === 1 && panX === 0 && panY === 0)"
              title="复位视图（双击图片也可复位）"
              aria-label="复位视图"
              @click="resetStageView"
            >
              <RotateCcw :size="12.5" :stroke-width="1.8" />
            </button>
          </div>
          <span v-if="resolutionText" class="stage-res type-mono">{{ resolutionText }}</span>
        </div>
      </div>

      <!-- 右侧：玩家视角鉴赏信息区（零滚动条、1px 细分隔线平铺） -->
      <div class="mecha-showcase-pane">
        <div v-if="loading && !detail" class="mecha-showcase-state">
          <OrbitalLoader size="md" />
          <span>正在读取机甲外观信息…</span>
        </div>

        <div v-else-if="errorMessage && !detail" class="mecha-showcase-state is-error" role="alert">
          <AlertTriangle :size="20" :stroke-width="1.7" />
          <strong>机甲预览读取失败</strong>
          <span>{{ errorMessage }}</span>
          <n-button size="tiny" secondary @click="fetchDetail">
            <template #icon><RefreshCw :size="12" :stroke-width="1.8" /></template>
            重试
          </n-button>
        </div>

        <template v-else-if="activeAsset">
          <!-- ① 机甲身份与同步状态 -->
          <section class="showcase-block is-identity">
            <h2 class="mecha-hero-title" :title="heroTitle">{{ heroTitle }}</h2>
            <div class="mecha-hero-sub">
              <span v-if="heroSubtitleFile" class="mecha-hero-file type-mono" :title="heroSubtitleFile">
                {{ heroSubtitleFile }}
              </span>
              <span class="mecha-sync-badge" :class="`is-${syncStatusInfo.tone}`">
                <i class="mecha-sync-dot" aria-hidden="true" />
                <span>{{ syncStatusInfo.label }}</span>
              </span>
            </div>

            <p v-if="detail?.description" class="mecha-author-note" :title="detail.description">
              {{ detail.description }}
            </p>

            <p v-if="detail?.armorParseWarning" class="mecha-parse-note" role="status">
              <AlertTriangle :size="13" :stroke-width="1.8" class="shrink-0" aria-hidden="true" />
              <span>{{ detail.armorParseWarning }}</span>
            </p>
          </section>

          <!-- ② 配色方案（连续色带 + 提纯非透明色块，点击复制 #RRGGBB） -->
          <section v-if="curatedPalette.length > 0" class="showcase-block">
            <div class="block-head">
              <h3 class="block-title">配色方案</h3>
              <span class="block-hint">点击色块复制色号</span>
            </div>

            <div class="palette-ribbon" aria-hidden="true">
              <span
                v-for="hex in curatedPalette"
                :key="`bar-${hex}`"
                class="palette-ribbon-seg"
                :style="{background: hex}"
              />
            </div>

            <div class="palette-swatches">
              <n-tooltip v-for="hex in curatedPalette" :key="`sw-${hex}`" trigger="hover">
                <template #trigger>
                  <button
                    type="button"
                    class="color-chip"
                    :style="{background: hex}"
                    :aria-label="`复制色值 ${hex}`"
                    @click="copyHexColor(hex)"
                  />
                </template>
                {{ hex }} · 点击复制
              </n-tooltip>
            </div>
          </section>

          <!-- ③ 文件档案（仅 4 项玩家关注信息） -->
          <section class="showcase-block is-archive">
            <h3 class="block-title">文件档案</h3>
            <dl class="archive-grid">
              <dt>文件名</dt>
              <dd class="type-mono is-ellipsis" :title="activeAsset.fileName">{{ activeAsset.fileName }}</dd>
              <dt>所在位置</dt>
              <dd class="type-mono is-ellipsis" :title="activeAsset.relativePath || activeAsset.fileName">
                {{ activeAsset.relativePath || activeAsset.fileName }}
              </dd>
              <dt>文件大小</dt>
              <dd class="type-display">{{ formatFileSize(activeAsset.sizeBytes) }}</dd>
              <dt>更新时间</dt>
              <dd class="type-display">{{ formatDate(activeAsset.lastModifiedAt) }}</dd>
            </dl>
          </section>

          <!-- ④ 极轻换装提示 -->
          <p class="mecha-apply-tip">
            进游戏按 C 打开机甲面板 → 机甲自定义 → 加载外观即可应用
          </p>
        </template>
      </div>
    </div>

    <template #footer>
      <div class="mecha-modal-footer">
        <span class="mecha-footer-tip">左键拖拽平移 · 滚轮缩放 · 双击复位</span>
        <div class="mecha-footer-actions">
          <n-button size="small" secondary @click="emit('open-directory')">
            <template #icon><FolderOpen :size="14" :stroke-width="1.8" /></template>
            打开机甲目录
          </n-button>
          <n-button
            v-if="activeAsset"
            size="small"
            type="error"
            secondary
            @click="emit('delete', activeAsset)"
          >
            <template #icon><Trash2 :size="14" :stroke-width="1.8" /></template>
            删除机甲
          </n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
:global(.mecha-preview-modal) {
  width: min(88vw, 760px);
}

// 固定稳态高度，确保打开、加载、展示与退场动画全程零变形塌陷
.mecha-preview-body {
  display: flex;
  height: 460px;
  overflow: hidden;
  border-top: 1px solid var(--ds-border-subtle);
  border-bottom: 1px solid var(--ds-border-subtle);
}

// =============== 左侧高清画幅舞台 ===============
.mecha-stage-pane {
  position: relative;
  display: flex;
  width: 344px;
  flex-shrink: 0;
  flex-direction: column;
  border-right: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}

.mecha-stage-canvas {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  align-items: center;
  justify-content: center;
  user-select: none;
  background-image:
    linear-gradient(to right, color-mix(in srgb, var(--ds-border-subtle) 42%, transparent) 1px, transparent 1px),
    linear-gradient(to bottom, color-mix(in srgb, var(--ds-border-subtle) 42%, transparent) 1px, transparent 1px);
  background-size: 24px 24px;

  &.is-interactive {
    cursor: grab;
  }

  &.is-dragging {
    cursor: grabbing;
  }
}

.mecha-stage-img {
  max-width: 86%;
  max-height: 82%;
  border-radius: 3px;
  box-shadow: 0 10px 28px rgb(0 0 0 / 0.24);
  transform-origin: center center;
  will-change: transform;
  pointer-events: none;
}

.mecha-stage-empty,
.mecha-stage-loading {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 24px;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  text-align: center;
}

.mecha-stage-controls {
  position: absolute;
  right: 12px;
  bottom: 12px;
  left: 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  pointer-events: none;
}

.stage-zoom-group {
  display: inline-flex;
  align-items: center;
  gap: 1px;
  padding: 2px 3px;
  border: 1px solid color-mix(in srgb, var(--ds-border-subtle) 85%, transparent);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-overlay-bg) 82%, transparent);
  pointer-events: auto;
}

.stage-ctrl-btn {
  display: inline-flex;
  width: 22px;
  height: 22px;
  align-items: center;
  justify-content: center;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.32;
  }
}

.stage-zoom-val {
  min-width: 38px;
  color: var(--ds-text-secondary);
  font-size: 11px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}

.stage-ctrl-div {
  width: 1px;
  height: 11px;
  margin: 0 2px;
  background: var(--ds-border-subtle);
}

.stage-res {
  padding: 2px 7px;
  border: 1px solid color-mix(in srgb, var(--ds-border-subtle) 85%, transparent);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-overlay-bg) 78%, transparent);
  color: var(--ds-text-muted);
  font-size: 10.5px;
  pointer-events: auto;
}

// =============== 右侧玩家视角鉴赏区 ===============
.mecha-showcase-pane {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  padding: 20px 22px 16px;
  background: var(--ds-bg-panel);
  overflow: hidden;
}

.mecha-showcase-state {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  text-align: center;

  &.is-error {
    color: var(--ds-error);

    strong {
      font-size: 13.5px;
    }

    span {
      max-width: 22rem;
      color: var(--ds-text-secondary);
    }
  }
}

.showcase-block {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 15px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &.is-identity {
    gap: 6px;
    padding-top: 0;
  }

  &.is-archive {
    border-bottom: none;
    padding-bottom: 8px;
  }
}

.mecha-hero-title {
  margin: 0;
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 18px;
  font-weight: 700;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mecha-hero-sub {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 12px;
  min-width: 0;
}

.mecha-hero-file {
  min-width: 0;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mecha-sync-badge {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 500;

  &.is-synced {
    color: var(--ds-success);

    .mecha-sync-dot {
      background: var(--ds-success);
    }
  }

  &.is-game {
    color: var(--ds-brand);

    .mecha-sync-dot {
      background: var(--ds-brand);
    }
  }

  &.is-library {
    color: var(--ds-text-muted);

    .mecha-sync-dot {
      background: var(--ds-text-muted);
    }
  }
}

.mecha-sync-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.mecha-author-note {
  margin: 6px 0 0;
  padding: 2px 0 2px 10px;
  border-left: 2px solid var(--ds-border-strong);
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.55;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.mecha-parse-note {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 4px 0 0;
  color: var(--ds-warning);
  font-size: 11.5px;
  line-height: 1.4;
}

.block-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.block-title {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.block-hint {
  color: var(--ds-text-muted);
  font-size: 11px;
}

// 连续机甲色带 + 极简色块
.palette-ribbon {
  display: flex;
  width: 100%;
  height: 8px;
  overflow: hidden;
  border-radius: 4px;
  border: 1px solid color-mix(in srgb, var(--ds-text-primary) 12%, transparent);
}

.palette-ribbon-seg {
  flex: 1;
  min-width: 0;
}

.palette-swatches {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.color-chip {
  width: 26px;
  height: 22px;
  padding: 0;
  border: 1px solid color-mix(in srgb, var(--ds-text-primary) 18%, transparent);
  border-radius: 4px;
  cursor: pointer;
  transition: transform 130ms ease, border-color 130ms ease, box-shadow 130ms ease;

  &:hover {
    transform: translateY(-1px);
    border-color: var(--ds-brand);
    box-shadow: 0 2px 6px rgb(0 0 0 / 0.16);
  }

  &:focus-visible {
    outline: 2px solid var(--ds-focus-ring);
    outline-offset: 1px;
  }
}

// 4 项精炼文件档案
.archive-grid {
  display: grid;
  grid-template-columns: 4.5rem minmax(0, 1fr);
  gap: 9px 12px;
  margin: 0;
  font-size: 12.5px;
  line-height: 1.4;

  dt {
    color: var(--ds-text-muted);
  }

  dd {
    min-width: 0;
    margin: 0;
    color: var(--ds-text-primary);
    font-variant-numeric: tabular-nums;

    &.is-ellipsis {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  }
}

// 底部极轻换装提示
.mecha-apply-tip {
  margin: auto 0 0;
  padding-top: 10px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.45;
  opacity: 0.85;
}

.mecha-modal-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.mecha-footer-tip {
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.mecha-footer-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

@media (max-width: 720px) {
  .mecha-preview-body {
    flex-direction: column;
    height: auto;
    max-height: 76vh;
    overflow-y: auto;
  }

  .mecha-stage-pane {
    width: 100%;
    height: 260px;
    border-right: none;
    border-bottom: 1px solid var(--ds-border-subtle);
  }

  .mecha-showcase-pane {
    overflow: visible;
  }
}
</style>
