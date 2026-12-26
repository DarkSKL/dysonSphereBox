<script setup lang="ts">
import {
  AlertCircle,
  ChevronLeft,
  ChevronRight,
  ImagePlus,
  Loader2,
  Moon,
  RotateCcw,
  Sparkles,
  Sun,
  Trash2,
  Upload,
} from '@lucide/vue'
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {
  BUILTIN_FORUM_COVER_PRESETS,
  forumCoverFallback,
  useForumPresetUrl,
} from '../../../composables/forum/useForumCoverPresets'
import {useThemeMode} from '../../../composables/useThemeMode'
import {
  claimDomFileDrop,
  hasDraggedFiles,
  retainWailsFileDrop,
} from '../../../services/wails-file-drop'
import type {ForumCoverPresetItem, ForumCoverTheme} from '../../../types/forum'
import type {ResourceDetail, ResourceSummary} from '../../../types/market'
import MarketCover from '../../dysonSphere/market/market-cover.vue'
import ForumMediaImage from '../../forum/media/forum-media-image.vue'

// =============== 创作台共用置顶静态封面轮播组件 ===============
// 说明：统一服务「发布帖子」与「发布资源」右侧检查器顶部第一项，提供像素级对齐的 16:9 静态封面预览；
//       光标悬浮封面图时浮现左右透明撑满切图区、顶部来源/序号条与底部快捷操作栏（全部预设 / 恢复自动 / 清除），
//       同时支持图上双击上传与拖入图片（兼容 DOM drop 与 Wails WebView2 OnFileDrop）。
// 交互：严格静态（绝不自动轮播）；左右边缘切换区、指示点与悬浮操作按钮均阻断单击/双击冒泡，
//       杜绝连续点击切图时误触发双击上传。
// 边界：不持有业务草稿持久化逻辑；仅按 props 渲染当前封面状态并将用户意图通过事件上抛给调用方。

const props = withDefaults(defineProps<{
  readonly presets: readonly ForumCoverPresetItem[]
  readonly recommendedGroup?: string
  readonly selectedPresetId?: string
  readonly autoPresetId?: string
  readonly customCoverUrl?: string
  readonly customFileName?: string
  readonly existingMarketResource?: ResourceDetail | null
  readonly getMarketCoverUrl?: (item: ResourceSummary) => Promise<string>
  readonly isCustomCover?: boolean
  readonly badgeText: string
  readonly badgeHighlight?: boolean
  readonly statusLine?: string
  readonly generating?: boolean
  readonly showBlueprintThemeSwitch?: boolean
  readonly blueprintTheme?: ForumCoverTheme
  readonly showClearButton?: boolean
  readonly clearLabel?: string
  readonly clearIcon?: 'trash' | 'reset'
  readonly canRestoreCover?: boolean
  readonly restoreLabel?: string
  readonly errorMessage?: string
  readonly disabled?: boolean
  readonly busyText?: string
  readonly presetModalOpen?: boolean
}>(), {
  recommendedGroup: 'general',
  selectedPresetId: '',
  autoPresetId: '',
  customCoverUrl: '',
  customFileName: '',
  existingMarketResource: null,
  getMarketCoverUrl: undefined,
  isCustomCover: false,
  badgeHighlight: false,
  statusLine: '',
  generating: false,
  showBlueprintThemeSwitch: false,
  blueprintTheme: 'dark',
  showClearButton: false,
  clearLabel: '清除',
  clearIcon: 'trash',
  canRestoreCover: false,
  restoreLabel: '恢复原有封面',
  errorMessage: '',
  disabled: false,
  busyText: '',
  presetModalOpen: false,
})

const emit = defineEmits<{
  (event: 'pick-cover'): void
  (event: 'drop-cover-file', file: File): void
  (event: 'drop-cover-path', path: string): void
  (event: 'select-preset', presetId: string): void
  (event: 'open-all-presets'): void
  (event: 'clear-cover'): void
  (event: 'restore-cover'): void
  (event: 'change-blueprint-theme', theme: ForumCoverTheme): void
}>()

const {themeMode} = useThemeMode()
const resolvePresetUrl = useForumPresetUrl()

const sectionRef = ref<HTMLElement | null>(null)
const dragOver = ref(false)
const presetImgError = ref(false)
let releaseWailsDrop: (() => void) | null = null
let cancelDropClaim: (() => void) | null = null

// =============== 15 款官方预设智能排序（推荐组 3 款前置，其余 12 款顺排） ===============
const orderedPresets = computed<ForumCoverPresetItem[]>(() => {
  const list = props.presets.length > 0 ? props.presets : BUILTIN_FORUM_COVER_PRESETS
  const rec = props.recommendedGroup || 'general'
  const primary: ForumCoverPresetItem[] = []
  const rest: ForumCoverPresetItem[] = []
  for (const item of list) {
    if (item.group === rec) primary.push(item)
    else rest.push(item)
  }
  return [...primary, ...rest]
})

const recommendedCount = computed(() => {
  const rec = props.recommendedGroup || 'general'
  return orderedPresets.value.filter((item) => item.group === rec).length
})

const hasPresets = computed(() => orderedPresets.value.length > 0)

// =============== 当前展示源解析（自定义/自动图 vs 官方预选/默认推荐） ===============
const hasExternalImage = computed(() => Boolean(
  props.customCoverUrl || props.existingMarketResource || props.customFileName,
))

const displayedPreset = computed<ForumCoverPresetItem | null>(() => {
  if (!orderedPresets.value.length) return null
  if (props.selectedPresetId) {
    return orderedPresets.value.find((item) => item.id === props.selectedPresetId) ?? orderedPresets.value[0]
  }
  if (hasExternalImage.value) return null
  if (props.autoPresetId) {
    return orderedPresets.value.find((item) => item.id === props.autoPresetId) ?? orderedPresets.value[0]
  }
  return orderedPresets.value[0]
})

const displayedPresetIndex = computed(() => {
  const active = displayedPreset.value
  if (!active) return -1
  return orderedPresets.value.findIndex((item) => item.id === active.id)
})

const displayedPresetUrl = computed(() => {
  const active = displayedPreset.value
  if (!active) return ''
  return resolvePresetUrl(active.id)
})

const fallbackUrl = computed(() => forumCoverFallback(themeMode.value))
const effectivePresetSrc = computed(() => (
  presetImgError.value || !displayedPresetUrl.value ? fallbackUrl.value : displayedPresetUrl.value
))

watch([displayedPresetUrl, themeMode], () => {
  presetImgError.value = false
})

const resolvedStatusLine = computed(() => {
  if (props.statusLine) return props.statusLine
  if (displayedPreset.value) {
    return `默认推荐 · ${displayedPreset.value.name} · 不占配额`
  }
  return '16:9 横版封面 · 支持上传或选用官方预设'
})

const presetCounterText = computed(() => {
  if (displayedPresetIndex.value < 0 || !orderedPresets.value.length) return ''
  return `${displayedPresetIndex.value + 1}/${orderedPresets.value.length}`
})

const gestureHintText = computed(() => (
  props.isCustomCover ? '双击或拖入更换' : '双击上传 · 拖入图片'
))

// =============== 静态轮播切换（绝不自动轮播，切图按钮禁止触发双击上传） ===============
function stepPreset(delta: -1 | 1): void {
  if (props.disabled || !orderedPresets.value.length) return
  const total = orderedPresets.value.length
  let nextIdx: number
  if (displayedPresetIndex.value >= 0) {
    nextIdx = (displayedPresetIndex.value + delta + total) % total
  } else {
    nextIdx = delta > 0 ? 0 : total - 1
  }
  const target = orderedPresets.value[nextIdx]
  if (target) emit('select-preset', target.id)
}

function handleSelectDot(presetId: string): void {
  if (props.disabled) return
  emit('select-preset', presetId)
}

// =============== 图上双击上传与拖入导入（兼容 DOM + Windows WebView2） ===============
function handleStageDblClick(event: MouseEvent): void {
  if (props.disabled) return
  const target = event.target as HTMLElement | null
  if (target?.closest('button, [data-no-dblclick-upload]')) return
  emit('pick-cover')
}

function onStageDragOver(event: DragEvent): void {
  if (!hasDraggedFiles(event)) return
  dragOver.value = !props.disabled
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = props.disabled ? 'none' : 'copy'
  }
}

function onStageDragLeave(event: DragEvent): void {
  const current = event.currentTarget as HTMLElement | null
  const related = event.relatedTarget as Node | null
  if (!related || (current && !current.contains(related))) {
    dragOver.value = false
  }
}

// 说明：故意不调用 stopPropagation，使事件能冒泡至 Wails window drop 监听器完成原生路径解析。
function onStageDrop(event: DragEvent): void {
  dragOver.value = false
  if (props.disabled || !hasDraggedFiles(event)) return
  cancelDropClaim?.()
  cancelDropClaim = claimDomFileDrop(event, (payload) => {
    cancelDropClaim = null
    if (payload.files[0]) {
      emit('drop-cover-file', payload.files[0])
      return
    }
    if (payload.paths[0]) {
      emit('drop-cover-path', payload.paths[0])
    }
  })
}

function acquireDropBridge(): void {
  if (!releaseWailsDrop) {
    releaseWailsDrop = retainWailsFileDrop()
  }
}

function cleanupDropBridge(): void {
  dragOver.value = false
  cancelDropClaim?.()
  cancelDropClaim = null
  releaseWailsDrop?.()
  releaseWailsDrop = null
}

onMounted(acquireDropBridge)
onActivated(acquireDropBridge)
onDeactivated(cleanupDropBridge)
onBeforeUnmount(cleanupDropBridge)

defineExpose({
  sectionRef,
})
</script>

<template>
  <!-- ~ 共用置顶静态封面轮播区 -->
  <!-- * 说明：用于帖子与资源检查器「发布」页签最顶部，静息仅展示纯净 16:9 封面与底部指示点，悬浮时在图上呈现来源序号、左右全高透明切换区与底部快捷操作 -->
  <!-- * 交互：悬浮展示左右边缘全高透明切图区及顶部状态/底部操作浮层；双击中央画幅或拖入图片进入 960×540 裁剪；全部控件阻断双击冒泡防误触 -->
  <!-- * 依赖：useForumPresetUrl、useThemeMode、wails-file-drop、ForumMediaImage 与 MarketCover -->
  <!-- * 边界：绝不开启自动播放；拖拽悬停与工程图绘制态自动让位浮层避免遮挡；蓝图工程图态附带深/浅图纸切换胶囊 -->
  <section ref="sectionRef" class="inspector-section cover-carousel-section" aria-label="封面图">
    <div class="section-head">
      <h3>封面图</h3>
      <span
        class="cover-mode-pill"
        :class="{
          'is-manual': badgeHighlight,
          'is-over': Boolean(errorMessage),
        }"
      >
        {{ badgeText }}
      </span>
    </div>

    <div
      class="cover-carousel-card"
      :class="{
        'is-over': dragOver,
        'is-error': Boolean(errorMessage),
        'is-disabled': disabled,
      }"
      @dragover.prevent="onStageDragOver"
      @dragleave="onStageDragLeave"
      @drop.prevent="onStageDrop"
    >
      <!-- 16:9 静态封面画幅（双击上传 / 拖入裁剪 / 悬浮展示全高透明切图区与状态操作浮层） -->
      <div
        class="cover-carousel-stage"
        :class="{
          'has-dots': hasPresets,
          'is-drag-over': dragOver,
          'is-generating': generating,
        }"
        :title="disabled ? '' : `${gestureHintText}（960 × 540）`"
        @dblclick="handleStageDblClick"
      >
        <!-- 1. 官方微浮雕预选 / 默认推荐封面 -->
        <img
          v-if="displayedPreset"
          :key="`${displayedPreset.id}-${themeMode}`"
          :src="effectivePresetSrc"
          :alt="`官方封面 · ${displayedPreset.name}`"
          class="cover-stage-img"
          loading="eager"
          decoding="async"
          referrerpolicy="no-referrer"
          :draggable="false"
          @error="presetImgError = true"
        />

        <!-- 2. 自定义上传 / 论坛首图 / 蓝图工程图预览 -->
        <ForumMediaImage
          v-else-if="customCoverUrl"
          :src="customCoverUrl"
          alt="封面预览"
          mode="cover"
          loading="eager"
          :draggable="false"
          keep-placeholder-on-error
        />

        <!-- 3. 市场编辑态原有线上封面 -->
        <MarketCover
          v-else-if="existingMarketResource"
          :resource="existingMarketResource"
          :get-cover-url="getMarketCoverUrl"
          compact
        />

        <!-- 4. 已选文件但暂缺预览地址兜底 -->
        <div v-else-if="customFileName" class="cover-stage-fallback">
          <ImagePlus :size="16" :stroke-width="1.7" aria-hidden="true" />
          <span :title="customFileName">{{ customFileName }}</span>
        </div>

        <!-- 5. 预设列表尚未加载且无封面时的 16:9 空槽兜底 -->
        <div v-else class="cover-stage-empty">
          <ImagePlus :size="18" :stroke-width="1.65" aria-hidden="true" />
          <span>{{ busyText || '双击或拖入封面图' }}</span>
          <small>自动裁剪为 960 × 540 横版</small>
        </div>

        <!-- 左侧与右侧透明撑满切换按钮（仅光标悬浮或键盘聚焦时显示，阻断单击与双击冒泡） -->
        <template v-if="hasPresets">
          <button
            type="button"
            class="carousel-nav is-prev"
            aria-label="上一款官方封面"
            title="上一款官方封面"
            :disabled="disabled"
            @click.stop="stepPreset(-1)"
            @dblclick.stop
          >
            <span class="carousel-nav-chevron" aria-hidden="true">
              <ChevronLeft :size="16" :stroke-width="2" />
            </span>
          </button>

          <button
            type="button"
            class="carousel-nav is-next"
            aria-label="下一款官方封面"
            title="下一款官方封面"
            :disabled="disabled"
            @click.stop="stepPreset(1)"
            @dblclick.stop
          >
            <span class="carousel-nav-chevron" aria-hidden="true">
              <ChevronRight :size="16" :stroke-width="2" />
            </span>
          </button>
        </template>

        <!-- 顶部悬浮状态浮层（当前来源/名称 + 序号，仅悬浮时显现且透传鼠标不阻挡两侧切图与双击） -->
        <div class="cover-hover-top">
          <span class="cover-status-text" :title="resolvedStatusLine">{{ resolvedStatusLine }}</span>
          <span v-if="presetCounterText" class="cover-index-tag type-mono">{{ presetCounterText }}</span>
        </div>

        <!-- 底部悬浮微操作浮层（手势提示 + 全部预设 / 清除恢复，仅悬浮时显现且按钮独立阻断冒泡） -->
        <div class="cover-hover-bottom">
          <span class="cover-gesture-hint">{{ gestureHintText }}</span>

          <div class="cover-aux-actions" data-no-dblclick-upload @click.stop @dblclick.stop>
            <button
              v-if="hasPresets"
              type="button"
              class="cover-aux-btn"
              :class="{'is-active': presetModalOpen || Boolean(selectedPresetId)}"
              :disabled="disabled"
              @click.stop="emit('open-all-presets')"
              @dblclick.stop
            >
              <Sparkles :size="11" aria-hidden="true" />
              <span>全部预设</span>
            </button>

            <button
              v-if="showClearButton"
              type="button"
              class="cover-aux-btn is-reset"
              :disabled="disabled"
              @click.stop="emit('clear-cover')"
              @dblclick.stop
            >
              <RotateCcw v-if="clearIcon === 'reset'" :size="11" aria-hidden="true" />
              <Trash2 v-else :size="11" aria-hidden="true" />
              <span>{{ clearLabel }}</span>
            </button>
          </div>
        </div>

        <!-- 底部紧凑指示圆点（推荐组 3 款前置，点击即切图并阻断双击冒泡） -->
        <div
          v-if="hasPresets"
          class="carousel-dots-rail"
          role="tablist"
          aria-label="切换官方预选封面"
          data-no-dblclick-upload
          @click.stop
          @dblclick.stop
        >
          <template v-for="(item, idx) in orderedPresets" :key="item.id">
            <span
              v-if="idx === recommendedCount && recommendedCount > 0 && recommendedCount < orderedPresets.length"
              class="carousel-dots-sep"
              aria-hidden="true"
            />
            <button
              type="button"
              role="tab"
              class="carousel-dot"
              :class="{
                'is-active': idx === displayedPresetIndex,
                'is-recommended': idx < recommendedCount,
              }"
              :aria-selected="idx === displayedPresetIndex"
              :aria-label="`切换到官方封面：${item.name}`"
              :title="item.name"
              :disabled="disabled"
              @click.stop="handleSelectDot(item.id)"
              @dblclick.stop
            />
          </template>
        </div>

        <!-- 蓝图工程图后台绘制遮罩 -->
        <div v-if="generating" class="cover-generating-mask">
          <Loader2 :size="15" class="cover-spin" aria-hidden="true" />
          <span>绘制工程图中…</span>
        </div>

        <!-- 拖入本地图片悬停品牌虚线浮层 -->
        <div v-if="dragOver" class="cover-drop-overlay" aria-hidden="true">
          <Upload :size="18" :stroke-width="1.8" />
          <span>松手裁剪为 960×540 封面</span>
        </div>
      </div>

      <!-- 论坛自动蓝图工程图：深色 / 浅色图纸一键切换胶囊 -->
      <div
        v-if="showBlueprintThemeSwitch"
        class="bp-theme-row"
        data-no-dblclick-upload
        @click.stop
        @dblclick.stop
      >
        <span class="bp-theme-label">图纸底色</span>
        <div class="bp-theme-segmented" role="radiogroup" aria-label="蓝图工程图封面底色">
          <button
            type="button"
            role="radio"
            class="bp-theme-btn"
            :class="{'is-active': blueprintTheme === 'dark'}"
            :aria-checked="blueprintTheme === 'dark'"
            :disabled="disabled"
            @click.stop="emit('change-blueprint-theme', 'dark')"
            @dblclick.stop
          >
            <Moon :size="11.5" aria-hidden="true" />
            <span>深色图纸</span>
          </button>
          <button
            type="button"
            role="radio"
            class="bp-theme-btn"
            :class="{'is-active': blueprintTheme === 'light'}"
            :aria-checked="blueprintTheme === 'light'"
            :disabled="disabled"
            @click.stop="emit('change-blueprint-theme', 'light')"
            @dblclick.stop
          >
            <Sun :size="11.5" aria-hidden="true" />
            <span>浅色图纸</span>
          </button>
        </div>
      </div>
    </div>

    <button
      v-if="canRestoreCover"
      type="button"
      class="restore-cover-link"
      :disabled="disabled"
      @click.stop="emit('restore-cover')"
      @dblclick.stop
    >
      <RotateCcw :size="12" aria-hidden="true" />
      <span>{{ restoreLabel }}</span>
    </button>

    <div v-if="errorMessage" class="field-audit-line is-error" role="alert">
      <AlertCircle :size="12.5" aria-hidden="true" />
      <span>{{ errorMessage }}</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
// =============== 置顶封面静态轮播区块（严格遵循 --ds-* 昼/夜语义与 4px 扁平克制规范） ===============
.cover-carousel-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;

  h3 {
    margin: 0;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.cover-mode-pill {
  display: inline-flex;
  align-items: center;
  height: 19px;
  padding: 0 6px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-muted);
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;

  &.is-manual {
    border-color: color-mix(in srgb, var(--ds-brand) 38%, transparent);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &.is-over {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.cover-carousel-card {
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  overflow: hidden;
  transition: border-color 140ms ease;

  &.is-over {
    border-color: var(--ds-brand);
  }

  &.is-error {
    border-color: var(--ds-error);
  }

  &.is-disabled {
    opacity: 0.72;
  }
}

.cover-carousel-stage {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  background: var(--ds-bg-inset);
  overflow: hidden;
  cursor: pointer;
  user-select: none;

  :deep(.forum-media-image),
  :deep(.market-cover) {
    width: 100%;
    height: 100%;
    border-radius: 0;
  }
}

.cover-stage-img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  animation: cover-stage-fade 150ms ease;
}

@keyframes cover-stage-fade {
  from {
    opacity: 0.65;
  }
  to {
    opacity: 1;
  }
}

.cover-stage-fallback,
.cover-stage-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  height: 100%;
  padding: 12px;
  color: var(--ds-text-muted);
  font-size: 12px;
  text-align: center;

  small {
    font-size: 10.5px;
    color: var(--ds-text-disabled);
  }
}

.cover-stage-fallback {
  flex-direction: row;
  gap: 6px;

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

// =============== 左右边缘透明撑满切换按钮（仅光标悬浮或键盘聚焦时显示） ===============
.carousel-nav {
  --nav-accent: var(--ds-brand);
  position: absolute;
  top: 0;
  bottom: 0;
  z-index: 3;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  padding: 0;
  border: none;
  border-radius: 0;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  opacity: 0;
  outline: none;
  transition:
    opacity 180ms cubic-bezier(0.23, 1, 0.32, 1),
    color 140ms ease;

  &::before {
    content: '';
    position: absolute;
    top: 16%;
    bottom: 16%;
    z-index: 1;
    width: 1.5px;
    background: linear-gradient(180deg, transparent 0%, var(--nav-accent) 50%, transparent 100%);
    opacity: 0;
    transform: scaleY(0.55);
    transition:
      opacity 200ms cubic-bezier(0.23, 1, 0.32, 1),
      transform 240ms cubic-bezier(0.23, 1, 0.32, 1);
    pointer-events: none;
  }

  &::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 0;
    opacity: 0;
    transition: opacity 180ms cubic-bezier(0.23, 1, 0.32, 1);
    pointer-events: none;
  }

  &.is-prev {
    left: 0;

    &::before {
      left: 0;
    }

    &::after {
      background: linear-gradient(
        90deg,
        color-mix(in srgb, var(--ds-bg-panel) 76%, transparent) 0%,
        color-mix(in srgb, var(--ds-bg-panel) 24%, transparent) 66%,
        transparent 100%
      );
    }
  }

  &.is-next {
    right: 0;

    &::before {
      right: 0;
    }

    &::after {
      background: linear-gradient(
        270deg,
        color-mix(in srgb, var(--ds-bg-panel) 76%, transparent) 0%,
        color-mix(in srgb, var(--ds-bg-panel) 24%, transparent) 66%,
        transparent 100%
      );
    }
  }

  &:hover:not(:disabled),
  &:focus-visible:not(:disabled) {
    opacity: 1;
    color: var(--ds-brand);

    &::before {
      opacity: 0.9;
      transform: scaleY(1);
    }

    &::after {
      opacity: 1;
    }
  }

  &.is-prev:hover:not(:disabled) .carousel-nav-chevron,
  &.is-prev:focus-visible:not(:disabled) .carousel-nav-chevron {
    transform: translateX(-2px);
  }

  &.is-next:hover:not(:disabled) .carousel-nav-chevron,
  &.is-next:focus-visible:not(:disabled) .carousel-nav-chevron {
    transform: translateX(2px);
  }

  &.is-prev:active:not(:disabled) .carousel-nav-chevron {
    transform: translateX(-2px) scale(0.92);
  }

  &.is-next:active:not(:disabled) .carousel-nav-chevron {
    transform: translateX(2px) scale(0.92);
  }

  &:disabled {
    cursor: not-allowed;
  }
}

.cover-carousel-stage.has-dots .carousel-nav {
  padding-bottom: 18px;
}

.carousel-nav-chevron {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  filter: drop-shadow(0 1px 3px color-mix(in srgb, var(--ds-bg-panel) 88%, transparent));
  transition: transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

// =============== 图上悬浮状态条与底部快捷操作浮层（仅悬浮或键盘聚焦时展现） ===============
.cover-hover-top {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  z-index: 4;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 8px 14px;
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--ds-bg-panel) 92%, transparent) 0%,
    color-mix(in srgb, var(--ds-bg-panel) 62%, transparent) 66%,
    transparent 100%
  );
  opacity: 0;
  transform: translateY(-3px);
  pointer-events: none;
  transition:
    opacity 160ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.cover-hover-bottom {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 4;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 18px 8px 7px;
  background: linear-gradient(
    0deg,
    color-mix(in srgb, var(--ds-bg-panel) 94%, transparent) 0%,
    color-mix(in srgb, var(--ds-bg-panel) 70%, transparent) 62%,
    transparent 100%
  );
  opacity: 0;
  transform: translateY(3px);
  pointer-events: none;
  transition:
    opacity 160ms cubic-bezier(0.23, 1, 0.32, 1),
    transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.cover-carousel-stage.has-dots .cover-hover-bottom {
  padding-bottom: 24px;
}

.cover-carousel-stage:hover:not(.is-drag-over):not(.is-generating),
.cover-carousel-stage:has(:focus-visible):not(.is-drag-over):not(.is-generating) {
  .carousel-nav {
    opacity: 0.86;

    &:hover:not(:disabled),
    &:focus-visible:not(:disabled) {
      opacity: 1;
    }

    &:disabled {
      opacity: 0.35;
    }
  }

  .cover-hover-top,
  .cover-hover-bottom {
    opacity: 1;
    transform: translateY(0);
  }

  .cover-aux-actions {
    pointer-events: auto;
  }
}

// =============== 底部紧凑指示圆点（15 款循环切换，推荐 3 款前置） ===============
.carousel-dots-rail {
  position: absolute;
  left: 50%;
  bottom: 5px;
  transform: translateX(-50%);
  z-index: 5;
  display: inline-flex;
  align-items: center;
  gap: 3.5px;
  padding: 3px 7px;
  border-radius: 999px;
  border: 1px solid color-mix(in srgb, var(--ds-border-subtle) 85%, transparent);
  background: color-mix(in srgb, var(--ds-bg-panel) 82%, transparent);
  max-width: calc(100% - 16px);
}

.carousel-dots-sep {
  width: 1px;
  height: 6px;
  margin: 0 1px;
  background: var(--ds-border-strong);
  opacity: 0.7;
  flex-shrink: 0;
}

.carousel-dot {
  width: 4.5px;
  height: 4.5px;
  padding: 0;
  border: none;
  border-radius: 999px;
  background: color-mix(in srgb, var(--ds-text-muted) 42%, transparent);
  cursor: pointer;
  flex-shrink: 0;
  transition: width 160ms ease, background-color 140ms ease;

  &.is-recommended {
    background: color-mix(in srgb, var(--ds-text-secondary) 56%, transparent);
  }

  &:hover:not(:disabled) {
    background: var(--ds-text-primary);
  }

  &.is-active {
    width: 13px;
    background: var(--ds-brand);
  }

  &:disabled {
    cursor: not-allowed;
  }
}

// =============== 蓝图工程图绘制与拖放悬停遮罩 ===============
.cover-generating-mask {
  position: absolute;
  inset: 0;
  z-index: 6;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  background: rgb(6 10 20 / 0.56);
  color: #eef4ff;
  font-size: 11.5px;
  font-weight: 500;
}

.cover-spin {
  animation: cover-carousel-spin 900ms linear infinite;
}

@keyframes cover-carousel-spin {
  to {
    transform: rotate(360deg);
  }
}

.cover-drop-overlay {
  position: absolute;
  inset: 5px;
  z-index: 7;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 5px;
  border: 1.5px dashed var(--ds-brand);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-panel) 90%, transparent);
  color: var(--ds-brand);
  font-size: 11.5px;
  font-weight: 600;
  pointer-events: none;
}

// =============== 悬浮状态文案、快捷操作按钮与蓝图深浅底色胶囊 ===============
.cover-status-text {
  min-width: 0;
  flex: 1;
  font-size: 10.5px;
  line-height: 1.35;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cover-index-tag {
  flex-shrink: 0;
  font-size: 10px;
  line-height: 1.35;
  color: var(--ds-text-secondary);
  font-variant-numeric: tabular-nums;
}

.cover-gesture-hint {
  min-width: 0;
  flex: 1;
  font-size: 10px;
  line-height: 1.3;
  color: var(--ds-text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.cover-aux-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  pointer-events: none;
}

.cover-aux-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  height: 21px;
  padding: 0 6px;
  border: 1px solid color-mix(in srgb, var(--ds-border-default) 92%, transparent);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 86%, transparent);
  backdrop-filter: blur(6px);
  -webkit-backdrop-filter: blur(6px);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: color-mix(in srgb, var(--ds-brand) 55%, transparent);
    background: color-mix(in srgb, var(--ds-active-bg) 82%, var(--ds-bg-panel-elevated));
    color: var(--ds-brand);
    font-weight: 600;
  }

  &.is-reset:hover:not(:disabled) {
    border-color: var(--ds-error-border);
    background: color-mix(in srgb, var(--ds-error-bg) 88%, var(--ds-bg-panel-elevated));
    color: var(--ds-error);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.bp-theme-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
}

.bp-theme-label {
  font-size: 11px;
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.bp-theme-segmented {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  gap: 2px;
}

.bp-theme-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 130ms ease, color 130ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.restore-cover-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  align-self: flex-start;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 11px;
  cursor: pointer;

  &:hover:not(:disabled) {
    text-decoration: underline;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.field-audit-line {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 7px 9px;
  border-radius: 4px;
  font-size: 11px;
  line-height: 1.45;

  svg {
    margin-top: 1px;
    flex-shrink: 0;
  }

  &.is-error {
    border: 1px solid var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

@media (prefers-reduced-motion: reduce) {
  .cover-stage-img {
    animation: none;
  }

  .carousel-nav,
  .carousel-nav::before,
  .carousel-nav::after,
  .carousel-nav-chevron,
  .cover-hover-top,
  .cover-hover-bottom {
    transition: none;
    transform: none;
  }
}

:global(.ds-page-animations-off) .cover-stage-img {
  animation: none;
}

:global(.ds-page-animations-off) .carousel-nav,
:global(.ds-page-animations-off) .carousel-nav::before,
:global(.ds-page-animations-off) .carousel-nav::after,
:global(.ds-page-animations-off) .carousel-nav-chevron,
:global(.ds-page-animations-off) .cover-hover-top,
:global(.ds-page-animations-off) .cover-hover-bottom {
  transition: none;
}
</style>
