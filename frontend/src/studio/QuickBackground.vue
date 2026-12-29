<script setup lang="ts">
import {computed} from 'vue'
import {Check, Film, ImagePlus, Orbit, RotateCcw, X} from '@lucide/vue'
import {useStudio} from './store'
import {mediaUrl} from '../services/theme/surface'
import {paint} from '../services/theme/layout'
import type {Layer, Surface} from '../services/theme/types'
import {hasPaint, windowPainted} from '../services/theme/background'
import RangeField from './RangeField.vue'
import ColorField from './ColorField.vue'

// =============== 换背景 ===============
// 默认使用原图缩略图而非托管文件名。选择透明时只改底层，不抹掉图片和显示参数。
const props = defineProps<{surface?: Surface; title: string; inherited?: Surface; home?: Layer; scene?: boolean; nav?: boolean; readable?: boolean}>()
const {model, session} = useStudio()
const spec = computed(() => props.surface?.background)
const standalone = computed(() => props.surface && 'type' in props.surface && props.surface.type === 'game.home.scene')
const inherited = computed(() => !hasPaint(props.surface) && hasPaint(props.inherited))
const display = computed(() => inherited.value ? props.inherited : props.surface)
const src = computed(() => mediaUrl({session: session.session}, display.value?.background?.source))
const video = computed(() => src.value.endsWith('.mp4'))
const poster = computed(() => mediaUrl({session: session.session}, display.value?.background?.poster))
const canShade = computed(() => props.readable && !props.home && inherited.value)
const overWallpaper = computed(() => props.nav && !hasPaint(props.surface) && windowPainted(model.doc,model.page))
const opacity = computed(() => props.surface?.style?.backgroundOpacity ?? (canShade.value || overWallpaper.value ? 0 : 1))
const transparency = computed(() => Math.round((1 - opacity.value) * 100))
const changed = computed(() => hasPaint(props.surface) || props.surface?.style?.backgroundOpacity != null)
const thumb = computed(() => {
  const style = display.value?.style
  return paint({backgroundColor:style?.backgroundColor, gradientTo:style?.gradientTo, angle:style?.angle})
})
const label = computed(() => {
  if (overWallpaper.value && !opacity.value) return '透出整窗背景'
  if (canShade.value && opacity.value > 0) return '跟随日夜的底色'
  if (canShade.value) return props.inherited === model.doc ? '沿用全局背景' : '沿用本页背景'
  if (opacity.value === 0) return '背景已透明'
  if (inherited.value) return props.inherited === model.doc ? '沿用全局背景' : '沿用本页背景'
  if (spec.value) return video.value ? '视频背景' : src.value.endsWith('.gif') ? '动图背景' : '图片背景'
  if (props.surface?.style?.gradientTo) return '渐变背景'
  if (props.surface?.style?.backgroundColor) return '纯色背景'
  if (standalone.value) return '内置星空'
  if (props.scene) return '戴森球场景'
  return props.nav ? '默认导航底色' : '跟随盒子外观'
})
function target(): Surface {
  return props.surface ?? model.ensureNav()
}
async function pick() {
  const current = props.surface, key = session.fileId
  const file = await session.pick(true)
  if (!file || current !== props.surface || key !== session.fileId) return
  model.transaction(() => {
    const s = target()
    // 换图时保留位置和铺放方式，清理旧封面以及可能把新图完全盖住的效果。
    const old = s.background
    s.background = {source:file, fit: old?.fit === 'contain' || old?.fit === 'stretch' ? old.fit : 'cover',
      x: old?.x, y: old?.y}
    if (s.style?.backgroundOpacity === 0) delete s.style.backgroundOpacity
  })
}
function setColor(value?: string) {
  const s = target()
  const style = s.style ??= {}
  if (value) {
    style.backgroundColor = value
    delete style.gradientTo
    if (style.backgroundOpacity === 0) delete style.backgroundOpacity
  } else delete style.backgroundColor
}
function setTransparency(value: number) {
  const s = target()
  ;(s.style ??= {}).backgroundOpacity = (100-value) / 100
}
function reset() {
  model.transaction(() => {
    const s = target()
    delete s.background
    if (!s.style) return
    delete s.style.backgroundColor
    delete s.style.gradientTo
    delete s.style.backgroundOpacity
    delete s.style.angle
    if (!Object.keys(s.style).length) delete s.style
  })
}
</script>
<template>
  <!-- ~ 同一组操作支持本页、模块、全部页面和导航栏 -->
  <section class="studio-group studio-stack quick-bg">
    <div class="studio-row head">
      <strong>{{ title }}</strong><span class="studio-grow" />
      <button v-if="changed" class="studio-btn small" title="恢复默认背景，可撤销" @click="reset"><RotateCcw :size="13" />还原</button>
    </div>
    <div class="material">
      <button type="button" class="thumb" aria-label="选择背景素材" title="选择图片、动图或视频" @click="pick">
        <span class="chip" :style="thumb">
          <video v-if="src && video" :key="src" :src="src" :poster="poster || undefined" muted playsinline preload="metadata" />
          <img v-else-if="src" :src="src" alt="" draggable="false" />
          <Orbit v-else-if="(scene || standalone) && !hasPaint(display)" :size="29" :stroke-width="1.3" />
          <ImagePlus v-else-if="!hasPaint(display)" :size="21" :stroke-width="1.4" />
          <Film v-if="video" class="film" :size="15" />
        </span>
      </button>
      <div class="material-body">
        <div class="studio-row">
          <span class="studio-truncate">{{ label }}</span>
          <button v-if="spec" class="studio-ico" aria-label="移除背景素材" title="移除图片或视频" @click="delete target().background"><X :size="14" /></button>
        </div>
        <button class="studio-btn line small" @click="pick">{{ spec ? '更换图片或视频' : '选择图片或视频' }}</button>
      </div>
    </div>
    <div v-if="spec" class="choices">
      <button v-for="[key,text] in [['cover','铺满'],['contain','完整显示'],['stretch','拉伸']] as const" :key="key"
        :class="{active: (spec.fit || 'cover') === key}" @click="spec.fit = key">{{ text }}</button>
    </div>
    <div class="studio-fields">
      <ColorField :label="spec ? '图片下的底色' : '背景颜色'" :value="surface?.style?.backgroundColor" @change="setColor" />
      <span v-if="standalone && inherited" class="studio-muted">已透出壁纸</span>
      <button v-else class="studio-btn line clear" :class="{active: !canShade && transparency === 100}" :aria-pressed="canShade ? undefined : transparency === 100"
        @click="model.transaction(() => setTransparency(transparency === 100 ? (canShade ? 22 : 0) : 100))">
        <template v-if="canShade && transparency === 100">加底色</template>
        <template v-else><Check v-if="transparency === 100" :size="14" /><i v-else class="chess" />透明</template>
      </button>
    </div>
    <RangeField v-if="!standalone || !inherited" :label="canShade ? '底色透明度' : standalone && !hasPaint(display) ? '星空透明度' : '背景透明度'"
      :value="transparency" @change="setTransparency" />
    <template v-if="spec">
      <RangeField label="背景亮度" :min="10" :max="180" :value="Math.round((spec.brightness ?? 1)*100)" @change="spec.brightness = $event/100" />
      <RangeField label="背景模糊" :max="80" unit="px" :value="Math.round(spec.blur || 0)" @change="spec.blur = $event" />
    </template>
    <p v-if="standalone" class="studio-muted">{{ inherited ? '球体直接显示在壁纸上。可单独为它选择图片或底色。' : '只调整球体背后的背景，球体本身始终可见。' }}</p>
    <p v-else-if="canShade" class="studio-muted">{{ transparency === 100 ? '文字看不清？加一层底色，保留下面的壁纸。' : '底色随日夜模式变化，调高透明度能看到更多壁纸。' }}</p>
    <p v-else-if="transparency === 100 && !nav && props.inherited && !hasPaint(props.inherited)" class="studio-muted">
      文字和按钮仍然可见。<button class="wallpaper-link" @click="model.editArea('page'); model.inspector='theme'">设置全局壁纸</button>
    </p>
    <p v-else-if="transparency === 100" class="studio-muted">背景已透出下层，文字和按钮保持原样。</p>
    <p v-else-if="!nav && (surface === model.doc || surface === model.page)" class="studio-muted">图片、GIF 和静音循环的 MP4 会铺满窗口，包含顶部栏。</p>
    <p v-else-if="!spec && !nav" class="studio-muted">支持图片、GIF 和静音循环的 MP4。</p>
  </section>
</template>
<style scoped lang="scss">
.quick-bg { gap: 12px; }
.wallpaper-link { color: var(--ds-brand); cursor: pointer; text-decoration: underline; text-underline-offset: 3px; }
.head { min-height: 26px; }
.small { font-size: 12px; padding: 2px 7px; min-height: 26px; }
.material { display: flex; gap: 11px; align-items: center; }
.material-body { flex: 1; display: flex; flex-direction: column; flex-wrap: wrap; align-items: flex-start; gap: 6px; min-width: 0; font-size: 12px; color: var(--ds-text-secondary); }
.material-body .studio-ico { width: 18px; min-height: 18px; }
.thumb, .chess {
  background: repeating-conic-gradient(var(--ds-hover-bg) 0 25%, transparent 0 50%) 0 / 12px 12px, var(--ds-bg-app);
  border: 1px solid var(--studio-rule); overflow: hidden; border-radius: 4px;
}
.thumb { width: 38%; aspect-ratio: 1.55; max-height: 86px; cursor: pointer; &:hover { border-color: var(--ds-brand); } }
.chip { position: relative; width: 100%; height: 100%; display: grid; place-items: center; color: var(--ds-text-secondary);
  img, video { position: absolute; width: 100%; height: 100%; object-fit: cover; }
  .film { position: absolute; left: 5px; bottom: 4px; color: #fff; filter: drop-shadow(0 1px 3px #000); } }
.chess { height: 14px; width: 14px; background-size: 7px 7px; border-radius: 2px; }
.clear { align-self: end; }
.choices { display: flex; gap: 4px; font-size: 12px; border: 1px solid var(--studio-faint); border-radius: 4px; padding: 2px;
  button { border-radius: 3px; flex: auto; padding: 4px; cursor: pointer; color: var(--ds-text-secondary);
    &.active, &:hover { background: var(--studio-active); color: var(--ds-brand); }
  } }
</style>
