<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {Camera, ImagePlus, RotateCcw, Trash2} from '@lucide/vue'
import {formatForumByteLimit, forumLimits} from '../../composables/forum/useForumLimits'
import type {ForumCoverAction} from '../../types/forum'
import ForumMediaImage from './forum-media-image.vue'

// =============== 帖子封面选择与 16:9 裁剪器 ===============
// 说明：支持在文档画布顶部呈现无干扰封面横幅（未设置时仅在需要处通过命令触发，不占大块虚线框），并通过独立宽敞弹窗完成 16:9 取景裁剪。
// 交互：暴露 openFilePicker、openCropFile、removeCover、restoreExistingCover 供画布与右侧设置面板共用同一裁剪流。
// 边界：导出画布固定 960×540 JPEG（≤1 MiB）；取消、失活或销毁时自动丢弃未确认裁剪状态。

const props = withDefaults(defineProps<{
  modelValue: string
  disabled: boolean
  existingCoverUrl?: string
  coverAction?: ForumCoverAction
  /** hideEmpty 为 true 时，无封面且未处于移除恢复态时不渲染占位虚线框（金山文档干净纸面模式） */
  hideEmpty?: boolean
}>(), {
  existingCoverUrl: '',
  coverAction: 'keep',
  hideEmpty: false,
})

const emit = defineEmits<{
  (event: 'update:modelValue', jpeg: string): void
  (event: 'update:coverAction', action: ForumCoverAction): void
  (event: 'editing', value: boolean): void
}>()

const message = useMessage()
const picker = ref<HTMLInputElement>()
const canvas = ref<HTMLCanvasElement>()
const source = shallowRef<HTMLImageElement>()
const editing = ref(false)
const overDropZone = ref(false)
const existingFailed = ref(false)
const zoom = ref(1)
const x = ref(0.5)
const y = ref(0.5)
let revision = 0
let drag: {id: number; left: number; top: number; x: number; y: number} | undefined
const width = 960
const height = 540

watch(() => props.existingCoverUrl, () => {
  existingFailed.value = false
})

const activeCoverUrl = computed(() => {
  if (props.modelValue) return `data:image/jpeg;base64,${props.modelValue}`
  if (props.existingCoverUrl && props.coverAction !== 'remove' && !existingFailed.value) {
    return props.existingCoverUrl
  }
  return ''
})

const canRestoreExisting = computed(() => Boolean(
  props.existingCoverUrl && (props.modelValue || props.coverAction === 'remove'),
))

// 裁剪状态仅属于当前取景操作；取消、离开或清空草稿时丢弃未确认的结果。
function cancel(): void {
  revision++
  overDropZone.value = false
  editing.value = false
  source.value = undefined
  drag = undefined
  emit('editing', false)
}
onBeforeUnmount(cancel)
onDeactivated(cancel)

const acceptedTypes = ['image/jpeg', 'image/png', 'image/webp', 'image/gif', 'image/bmp']

function openFilePicker(): void {
  if (props.disabled) return
  picker.value?.click()
}

function select(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void openCrop(file)
}

// 文件拖放和系统选图共用解码与取景流程，确认裁剪时才更新草稿。
function dragOver(event: DragEvent): void {
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  overDropZone.value = !props.disabled
  transfer.dropEffect = props.disabled ? 'none' : 'copy'
}

function drop(event: DragEvent): void {
  overDropZone.value = false
  const files = event.dataTransfer?.files
  if (props.disabled || !files?.length) return
  if (files.length !== 1) {
    message.warning('请一次拖入一张封面图片')
    return
  }
  void openCrop(files[0])
}

async function openCrop(file: File): Promise<void> {
  if (props.disabled || editing.value) return
  if (!acceptedTypes.includes(file.type)) {
    message.warning('请选择 JPG、PNG、WebP、GIF 或 BMP 图片')
    return
  }
  const current = ++revision
  editing.value = true
  emit('editing', true)
  const url = URL.createObjectURL(file)
  try {
    const image = new Image()
    image.src = url
    await image.decode()
    if (current !== revision) return
    source.value = image
    zoom.value = 1
    x.value = y.value = 0.5
    await nextTick()
    draw()
  } catch {
    if (current === revision) {
      cancel()
      message.error('无法读取图片，请选择其他文件')
    }
  } finally {
    URL.revokeObjectURL(url)
  }
}

function frame(image: HTMLImageElement): {w: number; h: number} {
  const scale = Math.max(width / image.naturalWidth, height / image.naturalHeight) * zoom.value
  return {w: image.naturalWidth * scale, h: image.naturalHeight * scale}
}

function draw(): void {
  const ctx = canvas.value?.getContext('2d')
  if (!ctx || !source.value) return
  const {w, h} = frame(source.value)
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, width, height)
  ctx.drawImage(source.value, (width - w) * x.value, (height - h) * y.value, w, h)
}
watch([zoom, x, y], draw, {flush: 'sync'})

function startDrag(event: PointerEvent): void {
  if (!source.value || !canvas.value || event.button !== 0) return
  canvas.value.setPointerCapture(event.pointerId)
  drag = {id: event.pointerId, left: event.clientX, top: event.clientY, x: x.value, y: y.value}
}

function moveDrag(event: PointerEvent): void {
  if (!drag || drag.id !== event.pointerId || !source.value || !canvas.value) return
  const {w, h} = frame(source.value)
  const ratio = width / canvas.value.getBoundingClientRect().width
  if (w > width) x.value = Math.max(0, Math.min(1, drag.x - (event.clientX - drag.left) * ratio / (w - width)))
  if (h > height) y.value = Math.max(0, Math.min(1, drag.y - (event.clientY - drag.top) * ratio / (h - height)))
}

function confirm(): void {
  if (!canvas.value || !source.value || props.disabled) return
  const maxCoverBytes = forumLimits.value.files.maxCoverBytes
  for (const quality of [0.92, 0.82, 0.7, 0.55]) {
    const url = canvas.value.toDataURL('image/jpeg', quality)
    if (!url.startsWith('data:image/jpeg;base64,')) break
    const jpeg = url.slice('data:image/jpeg;base64,'.length)
    if (atob(jpeg).length > maxCoverBytes) continue
    emit('update:modelValue', jpeg)
    emit('update:coverAction', 'replace')
    cancel()
    return
  }
  message.error(`无法生成 ${formatForumByteLimit(maxCoverBytes)} 以内的 JPEG 封面`)
}

function removeCover(): void {
  if (props.disabled) return
  emit('update:modelValue', '')
  emit('update:coverAction', props.existingCoverUrl ? 'remove' : 'keep')
}

function restoreExistingCover(): void {
  if (props.disabled || !props.existingCoverUrl) return
  existingFailed.value = false
  emit('update:modelValue', '')
  emit('update:coverAction', 'keep')
}

function handleCropModalShow(show: boolean): void {
  if (!show) cancel()
}

defineExpose({
  openFilePicker,
  openCropFile: openCrop,
  removeCover,
  restoreExistingCover,
  activeCoverUrl,
  canRestoreExisting,
})
</script>

<template>
  <!-- ~ 帖子封面展示与弹窗裁剪器 -->
  <!-- * 说明：有封面时在文档顶部呈现 16:9 横版题图；选图后打开居中取景弹窗保证裁剪视野充足 -->
  <!-- * 交互：悬浮显示更换/恢复/移除按钮；支持直接拖拽替换封面 -->
  <!-- * 边界：hideEmpty 模式下无封面不占画布顶部空间；隐藏选图控件与裁剪弹窗常驻挂载供外部命令随时唤起 -->
  <section
    v-if="activeCoverUrl || canRestoreExisting || !hideEmpty"
    class="cover-picker"
    aria-label="帖子封面"
  >
    <div
      v-if="activeCoverUrl"
      class="cover-banner"
      :class="{'is-over': overDropZone}"
      @dragover.prevent.stop="dragOver"
      @dragleave="overDropZone = false"
      @drop.prevent.stop="drop"
    >
      <ForumMediaImage
        :src="activeCoverUrl"
        alt="帖子封面"
        mode="cover"
        loading="eager"
        :draggable="false"
        @error="existingFailed = !modelValue"
      />
      <div class="cover-banner-tools">
        <button type="button" class="cover-pill-btn" :disabled="disabled" @click="openFilePicker">
          <Camera :size="13" />
          <span>更换封面</span>
        </button>
        <button
          v-if="canRestoreExisting"
          type="button"
          class="cover-pill-btn"
          :disabled="disabled"
          @click="restoreExistingCover"
        >
          <RotateCcw :size="13" />
          <span>恢复原封面</span>
        </button>
        <button
          type="button"
          class="cover-pill-btn is-danger"
          :disabled="disabled"
          @click="removeCover"
        >
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </div>

    <div v-else-if="canRestoreExisting" class="cover-restore-row">
      <span>已标记移除原帖子封面</span>
      <button type="button" class="restore-link" :disabled="disabled" @click="restoreExistingCover">
        <RotateCcw :size="13" />
        <span>恢复原封面</span>
      </button>
    </div>

    <div v-else-if="!hideEmpty" class="cover-empty-wrap">
      <button
        type="button"
        class="drop-zone"
        :class="{'is-over': overDropZone}"
        :disabled="disabled"
        @click="openFilePicker"
        @dragover.prevent.stop="dragOver"
        @dragleave="overDropZone = false"
        @drop.prevent.stop="drop"
      >
        <ImagePlus :size="20" :stroke-width="1.6" aria-hidden="true" />
        <span class="drop-copy">
          <strong>{{ overDropZone ? '松开以裁剪封面' : '添加题图封面（可选）' }}</strong>
          <small>支持拖拽图片，自动裁剪为 16:9 横版展示</small>
        </span>
      </button>
    </div>
  </section>

  <!-- 常驻隐藏文件选择与独立 16:9 封面取景裁剪弹窗 -->
  <input ref="picker" type="file" :accept="acceptedTypes.join(',')" hidden @change="select" />

  <n-modal
    :show="editing"
    preset="card"
    title="调整封面取景"
    style="width: min(92vw, 620px);"
    :mask-closable="false"
    @update:show="handleCropModalShow"
  >
    <div class="crop-modal-body">
      <p class="crop-hint">拖动画面或使用滑块微调取景范围，确认后导出 960 × 540 横版封面。</p>
      <div class="crop-stage">
        <canvas
          v-show="source"
          ref="canvas"
          :width="width"
          :height="height"
          aria-label="封面取景预览"
          @pointerdown="startDrag"
          @pointermove="moveDrag"
          @lostpointercapture="drag = undefined"
        />
        <span v-if="!source" class="crop-loading">正在读取图片…</span>
      </div>
      <div v-if="source" class="crop-sliders">
        <label>
          <span>缩放</span>
          <input v-model.number="zoom" type="range" min="1" max="4" step=".01" />
          <em class="type-mono">{{ zoom.toFixed(2) }}×</em>
        </label>
        <label>
          <span>水平</span>
          <input v-model.number="x" type="range" min="0" max="1" step=".005" />
        </label>
        <label>
          <span>垂直</span>
          <input v-model.number="y" type="range" min="0" max="1" step=".005" />
        </label>
      </div>
    </div>

    <template #footer>
      <div class="crop-actions">
        <n-button size="small" secondary @click="cancel">取消</n-button>
        <n-button size="small" type="primary" :disabled="disabled || !source" @click="confirm">确认使用封面</n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped lang="scss">
.cover-hidden-host {
  display: none;
}

.cover-picker {
  width: 100%;
}

.cover-banner {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  max-height: 310px;
  border-radius: 4px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);

  &.is-over {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 2px var(--ds-active-bg);
  }

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }

  &:hover .cover-banner-tools,
  &:focus-within .cover-banner-tools {
    opacity: 1;
  }
}

.cover-banner-tools {
  position: absolute;
  right: 12px;
  bottom: 12px;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  opacity: 0.88;
  transition: opacity 160ms ease;
}

.cover-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid rgb(255 255 255 / 0.22);
  border-radius: 4px;
  background: rgb(15 20 28 / 0.72);
  color: #f8fafc;
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  backdrop-filter: blur(8px);
  transition: background-color 140ms ease, border-color 140ms ease;

  &:hover:enabled {
    background: rgb(15 20 28 / 0.9);
    border-color: rgb(255 255 255 / 0.4);
  }

  &.is-danger:hover:enabled {
    background: rgb(180 44 52 / 0.92);
    border-color: rgb(255 190 190 / 0.42);
  }

  &:disabled {
    opacity: 0.5;
    cursor: default;
  }
}

.cover-empty-wrap {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.drop-zone {
  width: 100%;
  min-height: 76px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 14px 16px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  > * {
    pointer-events: none;
  }

  &:hover:enabled,
  &.is-over {
    background: var(--ds-active-bg);
    border-color: var(--ds-brand);
    color: var(--ds-brand);
  }

  &:disabled {
    opacity: 0.55;
    cursor: default;
  }
}

.drop-copy {
  display: grid;
  gap: 2px;
  text-align: left;

  strong {
    font-size: 13px;
    font-weight: 600;
  }

  small {
    font-size: 12px;
    color: var(--ds-text-muted);
    font-weight: 400;
  }
}

.cover-restore-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.restore-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;

  &:hover:enabled {
    text-decoration: underline;
  }
}

.crop-modal-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.crop-hint {
  margin: 0;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.crop-stage {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  overflow: hidden;

  canvas {
    display: block;
    width: 100%;
    height: auto;
    aspect-ratio: 16 / 9;
    cursor: grab;
    touch-action: none;

    &:active {
      cursor: grabbing;
    }
  }
}

.crop-loading {
  font-size: 13px;
  color: var(--ds-text-muted);
}

.crop-sliders {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;

  label {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--ds-text-secondary);

    input {
      flex: 1;
      min-width: 0;
    }

    em {
      font-style: normal;
      font-size: 11px;
      color: var(--ds-text-muted);
    }
  }
}

.crop-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
</style>
