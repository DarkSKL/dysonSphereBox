<script setup lang="ts">
import {nextTick, onBeforeUnmount, onDeactivated, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {ImagePlus} from '@lucide/vue'

const props = defineProps<{modelValue: string; disabled: boolean}>()
const emit = defineEmits<{
  (event: 'update:modelValue', jpeg: string): void
  (event: 'editing', value: boolean): void
}>()
const message = useMessage()
const picker = ref<HTMLInputElement>()
const canvas = ref<HTMLCanvasElement>()
const source = shallowRef<HTMLImageElement>()
const editing = ref(false)
const overDropZone = ref(false)
const zoom = ref(1)
const x = ref(0.5)
const y = ref(0.5)
let revision = 0
let drag: {id: number; left: number; top: number; x: number; y: number} | undefined
const width = 960
const height = 540

// 裁剪状态仅属于当前取景操作；取消、离开或清空草稿时丢弃未确认的结果。
function cancel() {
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

function select(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void openCrop(file)
}

// 文件拖放和系统选图共用解码与取景流程，确认裁剪时才更新草稿。
function dragOver(event: DragEvent) {
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  overDropZone.value = !props.disabled
  transfer.dropEffect = props.disabled ? 'none' : 'copy'
}

function drop(event: DragEvent) {
  overDropZone.value = false
  const files = event.dataTransfer?.files
  if (props.disabled || !files?.length) return
  if (files.length !== 1) {
    message.warning('请一次拖入一张封面图片')
    return
  }
  void openCrop(files[0])
}

async function openCrop(file: File) {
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

function frame(image: HTMLImageElement) {
  const scale = Math.max(width / image.naturalWidth, height / image.naturalHeight) * zoom.value
  return {w: image.naturalWidth * scale, h: image.naturalHeight * scale}
}

function draw() {
  const ctx = canvas.value?.getContext('2d')
  if (!ctx || !source.value) return
  const {w, h} = frame(source.value)
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, width, height)
  ctx.drawImage(source.value, (width - w) * x.value, (height - h) * y.value, w, h)
}
watch([zoom, x, y], draw, {flush: 'sync'})

function startDrag(event: PointerEvent) {
  if (!source.value || !canvas.value || event.button !== 0) return
  canvas.value.setPointerCapture(event.pointerId)
  drag = {id: event.pointerId, left: event.clientX, top: event.clientY, x: x.value, y: y.value}
}

function moveDrag(event: PointerEvent) {
  if (!drag || drag.id !== event.pointerId || !source.value || !canvas.value) return
  const {w, h} = frame(source.value)
  const ratio = width / canvas.value.getBoundingClientRect().width
  if (w > width) x.value = Math.max(0, Math.min(1, drag.x - (event.clientX - drag.left) * ratio / (w - width)))
  if (h > height) y.value = Math.max(0, Math.min(1, drag.y - (event.clientY - drag.top) * ratio / (h - height)))
}

function confirm() {
  if (!canvas.value || !source.value || props.disabled) return
  for (const quality of [0.92, 0.82, 0.7, 0.55]) {
    const url = canvas.value.toDataURL('image/jpeg', quality)
    if (!url.startsWith('data:image/jpeg;base64,')) break
    const jpeg = url.slice('data:image/jpeg;base64,'.length)
    if (atob(jpeg).length > 1024 * 1024) continue
    emit('update:modelValue', jpeg)
    cancel()
    return
  }
  message.error('无法生成 1 MiB 以内的 JPEG 封面')
}
</script>

<template>
  <!-- 预览画布同时作为导出画布，确认后才替换草稿封面。 -->
  <section class="cover-picker" aria-label="文章封面">
    <strong>帖子封面 <small>（可选）</small></strong>
    <input ref="picker" type="file" :accept="acceptedTypes.join(',')" hidden @change="select" />
    <template v-if="editing">
      <canvas v-show="source" ref="canvas" :width="width" :height="height" aria-label="封面取景预览"
        @pointerdown="startDrag" @pointermove="moveDrag" @lostpointercapture="drag = undefined" />
      <span v-if="!source">正在读取图片…</span>
      <template v-else>
        <small>拖动图片或调整滑块取景 · 960 × 540</small>
        <label>缩放 <input v-model.number="zoom" type="range" min="1" max="4" step=".01" /></label>
        <label>水平 <input v-model.number="x" type="range" min="0" max="1" step=".005" /></label>
        <label>垂直 <input v-model.number="y" type="range" min="0" max="1" step=".005" /></label>
      </template>
      <div class="actions">
        <n-button size="small" type="primary" :disabled="disabled || !source" @click="confirm">确认裁剪</n-button>
        <n-button size="small" @click="cancel">取消</n-button>
      </div>
    </template>
    <template v-else>
      <button type="button" class="drop-zone" :class="{'is-over': overDropZone}" :disabled="disabled"
        @click="picker?.click()" @dragover.prevent.stop="dragOver" @dragleave="overDropZone = false"
        @drop.prevent.stop="drop">
        <img v-if="modelValue" :src="'data:image/jpeg;base64,' + modelValue" alt="已选封面" draggable="false" />
        <ImagePlus v-else :size="24" :stroke-width="1.5" aria-hidden="true" />
        <span class="drop-copy">
          <strong>{{ overDropZone ? '松开以裁剪封面' : modelValue ? '拖入新图片或点击更换封面' : '拖入图片或点击选择封面' }}</strong>
          <small>可裁剪为 16:9 横版封面</small>
        </span>
      </button>
      <n-button v-if="modelValue" size="small" :disabled="disabled" @click="emit('update:modelValue', '')">移除封面</n-button>
    </template>
  </section>
</template>

<style scoped>
.cover-picker { display: grid; justify-items: start; gap: 8px; }
.cover-picker small { color: var(--ds-text-muted); font-weight: normal; }
canvas, img { max-width: 100%; height: auto; aspect-ratio: 16 / 9; border-radius: 4px; }
canvas { width: 480px; cursor: grab; touch-action: none; }
canvas:active { cursor: grabbing; }
.drop-zone {
  width: 100%;
  min-height: 84px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  padding: 12px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-secondary);
  cursor: pointer;
}
.drop-zone > * { pointer-events: none; }
.drop-zone:hover:enabled, .drop-zone.is-over {
  background: var(--ds-active-bg);
  border-color: var(--ds-brand);
  color: var(--ds-brand);
}
.drop-zone:focus-visible { outline: 2px solid var(--ds-brand); outline-offset: 2px; }
.drop-zone:disabled { opacity: .55; cursor: default; }
.drop-zone img { width: 96px; }
.drop-copy { display: grid; gap: 3px; text-align: left; }
label, .actions { display: flex; align-items: center; gap: 8px; }
</style>
