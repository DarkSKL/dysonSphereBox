<script setup lang="ts">
import {ImagePlus, Trash2} from '@lucide/vue'
import type {Backdrop} from '../services/theme/types'
import {useStudio} from './store'
import NumberField from './NumberField.vue'
import ColorField from './ColorField.vue'
import RangeField from './RangeField.vue'
import type {Appearance} from '../services/theme/types'

// 本机选择器返回托管编号，选择和修改只影响正在编辑的草稿。
const props = defineProps<{surface: {background?: Backdrop; style?: Appearance}; expanded?: boolean; title?: string}>()
const {session} = useStudio()
async function choose(poster = false) {
  const target = props.surface
  const file = await session.pick(!poster)
  if (!file || target !== props.surface) return
  if (poster && target.background) target.background.poster = file
  else {
    target.background = {...target.background, source: file}
    if (!file.endsWith('.mp4')) delete target.background.poster
    if (target.style?.backgroundOpacity === 0) delete target.style.backgroundOpacity
  }
}
</script>
<template>
  <!-- ~ 图片和静音视频均在当前画布预览 -->
  <details class="studio-group" :open="expanded || !!surface.background">
    <summary>{{ title || '背景素材' }}</summary>
    <div class="studio-stack">
      <div class="studio-row">
        <button class="studio-btn line studio-grow" @click="choose()"><ImagePlus :size="15" />{{ surface.background ? '替换背景' : '选择图片或视频' }}</button>
        <button v-if="surface.background" class="studio-ico danger" title="清除背景" @click="delete surface.background"><Trash2 :size="15" /></button>
      </div>
      <RangeField label="背景透明度" :value="Math.round((1-(surface.style?.backgroundOpacity ?? 1))*100)"
        @change="(surface.style ??= {}).backgroundOpacity=(100-$event)/100" />
      <div v-if="surface.background" class="studio-fields">
        <div v-if="surface.background.source.endsWith('.mp4')" class="wide studio-row">
          <button class="studio-btn line" @click="choose(true)">{{ surface.background.poster ? '更换视频封面' : '添加视频封面' }}</button>
          <button v-if="surface.background.poster" class="studio-ico" aria-label="移除封面" @click="delete surface.background.poster"><Trash2 :size="14" /></button>
        </div>
        <label class="studio-field"><span>显示方式</span>
          <select v-model="surface.background.fit" class="studio-input">
            <option :value="undefined">默认铺满</option><option value="cover">铺满</option><option value="contain">完整显示</option>
            <option value="stretch">拉伸</option><option value="tile">平铺</option><option value="free">原始尺寸</option>
          </select>
        </label>
        <NumberField label="缩放" unit="%" :min="1" :max="1000" :value="surface.background.zoom" :fallback="100" @change="surface.background.zoom = $event" />
        <NumberField label="水平位置" unit="%" :max="100" :value="surface.background.x" :fallback="50" @change="surface.background.x = $event" />
        <NumberField label="垂直位置" unit="%" :max="100" :value="surface.background.y" :fallback="50" @change="surface.background.y = $event" />
        <NumberField label="素材不透明度" :max="1" :step=".05" :value="surface.background.opacity" :fallback="1" @change="surface.background.opacity = $event" />
        <NumberField label="亮度" :max="3" :step=".05" :value="surface.background.brightness" :fallback="1" @change="surface.background.brightness = $event" />
        <NumberField label="模糊" unit="px" :max="80" :value="surface.background.blur" :fallback="0" @change="surface.background.blur = $event" />
        <ColorField label="遮罩" :value="surface.background.overlay" @change="surface.background.overlay = $event" />
      </div>
      <p v-else class="studio-muted">JPG、PNG、WebP、GIF 或 MP4。视频静音循环播放。</p>
    </div>
  </details>
</template>
