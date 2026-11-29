<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {Camera, ImagePlus, RotateCcw, Trash2} from '@lucide/vue'
import type {ForumCoverAction} from '../../types/forum'

// =============== 帖子封面选择与 16:9 裁剪器 ===============
// 说明：支持新帖选图裁剪与编辑态封面三态（keep 保留原封面 / replace 替换新图 / remove 移除封面）。
// 边界：预览画布即导出画布（960×540 JPEG，≤1 MiB）；取消或离开页面时自动丢弃未确认裁剪状态。

const props = withDefaults(defineProps<{
  modelValue: string
  disabled: boolean
  existingCoverUrl?: string
  coverAction?: ForumCoverAction
}>(), {
  existingCoverUrl: '',
  coverAction: 'keep',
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
  for (const quality of [0.92, 0.82, 0.7, 0.55]) {
    const url = canvas.value.toDataURL('image/jpeg', quality)
    if (!url.startsWith('data:image/jpeg;base64,')) break
    const jpeg = url.slice('data:image/jpeg;base64,'.length)
    if (atob(jpeg).length > 1024 * 1024) continue
    emit('update:modelValue', jpeg)
    emit('update:coverAction', 'replace')
    cancel()
    return
  }
  message.error('无法生成 1 MiB 以内的 JPEG 封面')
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
</script>

<template>
  <!-- ~ 帖子封面选择与裁剪区 -->
  <!-- * 说明：展示 16:9 封面横幅预览，支持拖入/点击选图裁剪、移除与恢复原封面 -->
  <!-- * 交互：点击或拖放图片进入取景裁剪；确认后输出 960×540 JPEG 并更新 coverAction -->
  <!-- * 边界：disabled 为 true 时禁用所有封面操作；原有远端封面加载失败时自动回退为空槽 -->
  <section class="cover-picker" aria-label="帖子封面">
    <input ref="picker" type="file" :accept="acceptedTypes.join(',')" hidden @change="select" />

    <div v-if="editing" class="crop-panel">
      <div class="crop-head">
        <strong>调整封面取景</strong>
        <span>拖动画面或调节滑块 · 960 × 540</span>
      </div>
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
      <div v-else class="crop-sliders">
        <label><span>缩放</span><input v-model.number="zoom" type="range" min="1" max="4" step=".01" /></label>
        <label><span>水平</span><input v-model.number="x" type="range" min="0" max="1" step=".005" /></label>
        <label><span>垂直</span><input v-model.number="y" type="range" min="0" max="1" step=".005" /></label>
      </div>
      <div class="crop-actions">
        <n-button size="small" type="primary" :disabled="disabled || !source" @click="confirm">确认封面</n-button>
        <n-button size="small" secondary @click="cancel">取消</n-button>
      </div>
    </div>

    <div
      v-else-if="activeCoverUrl"
      class="cover-banner"
      :class="{'is-over': overDropZone}"
      @dragover.prevent.stop="dragOver"
      @dragleave="overDropZone = false"
      @drop.prevent.stop="drop"
    >
      <img
        :src="activeCoverUrl"
        alt="帖子封面"
        draggable="false"
        @error="existingFailed = !modelValue"
      />
      <div class="cover-banner-tools">
        <button type="button" class="cover-pill-btn" :disabled="disabled" @click="picker?.click()">
          <Camera :size="14" />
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

    <div v-else class="cover-empty-wrap">
      <button
        type="button"
        class="drop-zone"
        :class="{'is-over': overDropZone}"
        :disabled="disabled"
        @click="picker?.click()"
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
      <div v-if="canRestoreExisting" class="cover-restore-row">
        <span>已标记移除原封面</span>
        <button type="button" class="restore-link" :disabled="disabled" @click="restoreExistingCover">
          <RotateCcw :size="13" />恢复原封面
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.cover-picker {
  width: 100%;
}

.cover-banner {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  max-height: 290px;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);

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
}

.cover-banner-tools {
  position: absolute;
  right: 12px;
  bottom: 12px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.cover-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border: 1px solid rgba(255, 255, 255, 0.22);
  border-radius: 4px;
  background: rgba(15, 20, 28, 0.68);
  color: #f8fafc;
  font-size: 12px;
  cursor: pointer;
  backdrop-filter: blur(8px);
  transition: background-color 140ms ease, border-color 140ms ease;

  &:hover:enabled {
    background: rgba(15, 20, 28, 0.86);
    border-color: rgba(255, 255, 255, 0.36);
  }

  &.is-danger:hover:enabled {
    background: rgba(190, 42, 42, 0.86);
    border-color: rgba(255, 180, 180, 0.4);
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
  min-height: 82px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 14px 16px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 6px;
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

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: 2px;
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
    font-size: 13.5px;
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
  padding: 6px 10px;
  border-radius: 4px;
  background: var(--ds-hover-bg);
  font-size: 12px;
  color: var(--ds-text-muted);
}

.restore-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--ds-brand);
  font-size: 12px;
  cursor: pointer;

  &:hover:enabled {
    text-decoration: underline;
  }
}

.crop-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
  border-radius: 6px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);

  canvas {
    width: min(100%, 520px);
    height: auto;
    aspect-ratio: 16 / 9;
    border-radius: 4px;
    cursor: grab;
    touch-action: none;

    &:active {
      cursor: grabbing;
    }
  }
}

.crop-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;

  strong {
    font-size: 13.5px;
    color: var(--ds-text-primary);
  }

  span {
    font-size: 12px;
    color: var(--ds-text-muted);
  }
}

.crop-loading {
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.crop-sliders {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 18px;

  label {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--ds-text-secondary);
  }
}

.crop-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
