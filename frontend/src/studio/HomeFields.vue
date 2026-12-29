<script setup lang="ts">
import {computed} from 'vue'
import {ChevronRight, RotateCcw} from '@lucide/vue'
import {useStudio} from './store'
import {homeLevel, innerLevel} from '../services/theme/background'
import type {Layer} from '../services/theme/types'
import RangeField from './RangeField.vue'
import ColorField from './ColorField.vue'

// 首页只列欢迎文字和三个常用开关。旧模板如果单独提出了标题，沿用原图层编辑。
const props = defineProps<{node: Layer}>()
const {model, quick} = useStudio()
const part = (key: string) => props.node.instance && model.tree.find(r =>
  r.node.instance === props.node.instance && r.node.type === 'game.home.' + key)
const customTitle = computed(() => part('title'))
const title = computed(() => (customTitle.value || undefined)?.node || props.node)
const positions = [
  ['top-left','左上'], ['top','正上'], ['top-right','右上'],
  ['left','靠左'], ['center','居中'], ['right','靠右'],
  ['bottom-left','左下'], ['bottom','正下'], ['bottom-right','右下'],
] as const
const position = computed(() => positions.find(([key]) => key === props.node.props?.textPosition)?.[1])
function textColor(value?: string) {
  if (value) (props.node.style ??= {}).color = value
  else if (props.node.style) delete props.node.style.color
}
function resetPlacement() {
  if (!props.node.props) return
  delete props.node.props.textPosition
  delete props.node.props.titleSize
}
const base = computed(() => innerLevel(model.page, innerLevel(model.doc)))
const scene = computed(() => homeLevel(props.node, base.value) > 0)
function toggle(show: boolean) {
  model.transaction(() => {
    if (show) {
      if (props.node.style?.backgroundOpacity === 0) delete props.node.style.backgroundOpacity
      if (quick.simple && !quick.active && model.page?.style?.backgroundOpacity === 0) delete model.page.style.backgroundOpacity
      // 只解除当前编辑范围的透明效果，不改动其他页面或全局壁纸。
      if (innerLevel(props.node, base.value).opacity === 0) (props.node.style ??= {}).backgroundOpacity = 1
    }
    const overPhoto = innerLevel(props.node, base.value).custom
    ;(props.node.props ??= {}).sceneOpacity = show ? (overPhoto ? .35 : 1) : 0
  })
}
function reset() {
  model.transaction(() => {
    if (title.value.props && (!customTitle.value || !customTitle.value.locked)) delete title.value.props.text
    if (!customTitle.value) {
      resetPlacement()
      if (quick.simple) textColor()
    }
    if (props.node.props) {
      delete props.node.props.sceneOpacity
      delete props.node.props.hideProgress
      delete props.node.props.hideBrand
    }
  })
}
</script>
<template>
  <!-- ~ 控件与页面共用同一份内容 -->
  <section class="studio-group studio-stack home-options">
    <div class="studio-row">
      <strong>首页内容</strong><span class="studio-grow" />
      <button class="studio-ico" title="恢复默认首页内容" aria-label="恢复默认首页内容" @click="reset"><RotateCcw :size="14" /></button>
    </div>
    <label class="studio-field">
      <span>欢迎语</span>
      <input class="studio-input" aria-label="欢迎语" placeholder="留空可隐藏欢迎语" maxlength="60"
        :disabled="!!customTitle && customTitle.locked" :value="title.props?.text ?? node.props?.text ?? '欢迎回来，工程师'"
        @input="(title.props ??= {}).text = ($event.target as HTMLInputElement).value" />
    </label>
    <template v-if="!customTitle">
      <ColorField v-if="quick.simple" label="首页文字颜色" presets :value="node.style?.color" @change="textColor" />
      <details class="placement">
        <summary><ChevronRight :size="14" />文字位置和大小<span class="studio-grow" />{{ position || '自动' }}</summary>
        <div class="studio-row">
          <div class="points" role="group" aria-label="文字位置">
            <button v-for="[key,name] in positions" :key="key" :title="name" :aria-label="'文字'+name"
              :aria-pressed="node.props?.textPosition === key" @click="(node.props ??= {}).textPosition = key"><i /></button>
          </div>
          <div class="studio-stack studio-grow">
            <RangeField label="欢迎语大小" unit="px" :min="14" :max="72" :value="node.props?.titleSize ?? 32"
              :automatic="node.props?.titleSize == null" @change="(node.props ??= {}).titleSize = $event" />
            <button class="studio-btn line" :disabled="!position && !node.props?.titleSize"
              @click="model.transaction(resetPlacement)">恢复自动排版</button>
          </div>
        </div>
      </details>
    </template>
    <label v-if="!part('eyebrow')" class="studio-check">
      <input type="checkbox" :checked="!node.props?.hideBrand" @change="(node.props ??= {}).hideBrand = !($event.target as HTMLInputElement).checked" />
      显示英文标识
    </label>
    <label v-if="!part('progress')" class="studio-check">
      <input type="checkbox" :checked="!node.props?.hideProgress" @change="(node.props ??= {}).hideProgress = !($event.target as HTMLInputElement).checked" />
      显示建造进度
    </label>
    <label v-if="!part('scene')" class="studio-check">
      <input type="checkbox" :checked="scene" @change="toggle(($event.target as HTMLInputElement).checked)" />
      显示戴森球场景
    </label>
    <RangeField v-if="!part('scene') && scene" label="戴森球可见度" :value="Math.round((node.props?.sceneOpacity ?? 1)*100)"
      @change="(node.props ??= {}).sceneOpacity = $event / 100" />
  </section>
</template>
<style scoped lang="scss">
.home-options .studio-check { min-height: 22px; gap: 8px; }
.placement {
  summary { list-style: none; display: flex; align-items: center; gap: 4px; color: var(--ds-text-secondary); cursor: pointer; font-size: 12px; min-height: 26px; }
  &[open] summary svg { transform: rotate(90deg); }
  .studio-row { margin: 8px 0 3px; gap: 12px; }
  .studio-btn { font-size: 12px; min-height: 25px; padding: 3px 5px; }
}
.points { display: grid; grid-template-columns: repeat(3, 1fr); gap: 2px; border: 1px solid var(--studio-rule); border-radius: 4px; padding: 2px;
  button { width: 24px; height: 24px; display: grid; place-items: center; border-radius: 3px; cursor: pointer; color: var(--ds-text-secondary);
    i { display: block; width: 5px; height: 5px; border-radius: 50%; background: currentColor; }
    &:hover, &[aria-pressed="true"] { background: var(--studio-active); color: var(--ds-brand); i { width: 9px; height: 9px; } }
  }
}
</style>
