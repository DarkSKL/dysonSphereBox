<script setup lang="ts">
import {computed, defineAsyncComponent} from 'vue'
import {Settings2} from '@lucide/vue'
import {useBuildCycle} from '../../composables/dysonSphere/useBuildCycle'
import {useHomeSphereConfig} from '../../composables/dysonSphere/useHomeSphereConfig'
import {homeScene, type BackgroundLevel} from '../../services/theme/background'
import {useSurface} from '../../services/theme/surface'
import type {Layer} from '../../services/theme/types'

// =============== 与原首页对应的只读视觉 ===============
// 复用正式页面的文字样式和场景，不挂载包含账号校验、抽屉、蓝图写入的业务首页。
const SphereSample = defineAsyncComponent(() => import('./SphereSample.vue'))
const props = defineProps<{node: Layer; base?: BackgroundLevel}>()
const surface = useSurface()
const {progress} = useBuildCycle()
const current = useHomeSphereConfig()
const config = computed(() => surface.sphere ?? current.config.value)
const effective = computed(() => config.value?.autoProgress === false ? config.value.manualProgress : progress.value)
const progressText = computed(() => Math.round(effective.value * 100) + '%')
const key = computed(() => props.node.type.slice('game.home.'.length))
const whole = computed(() => key.value === 'results')
function here(part: string) {
  if (!whole.value) return key.value === part
  return !props.node.instance || !surface.parts.get(props.node.instance)?.has('game.home.' + part)
}
const scene = computed(() => homeScene(props.node, props.base))
</script>
<template>
  <!-- ~ 拆出的部件在原位置留空，独立放置时仍使用同样的文字和建造周期 -->
  <div class="sample-home" :class="{home: whole, 'home-fragment': !whole, 'over-wallpaper':scene.overWallpaper}" :style="{'--home-scene-opacity':scene.opacity}">
    <template v-if="here('scene') && scene.opacity > 0">
      <SphereSample class="home-scene" :centered="!whole" :progress="progress" :config="config"
        :over-wallpaper="scene.overWallpaper" :sky-opacity="scene.skyOpacity" />
      <div v-if="whole && !scene.overWallpaper" class="home-scrim" aria-hidden="true" />
    </template>
    <div v-if="whole || !['scene','edit','settings'].includes(key)" :class="{'home-copy': whole}" :data-position="node.props?.textPosition">
      <p v-if="here('eyebrow') && !node.props?.hideBrand" class="home-eyebrow">DYSON SPHERE BOX</p>
      <h1 v-if="here('title')" class="home-title" :style="node.props?.titleSize ? {fontSize: node.props.titleSize + 'px'} : undefined">{{ node.props?.text ?? '欢迎回来，工程师' }}</h1>
      <p v-if="here('progress') && !node.props?.hideProgress" class="home-progress">
        戴森壳建造进度 <strong v-if="here('progressValue')" class="home-progress-value">{{ progressText }}</strong>
      </p>
      <strong v-else-if="key === 'progressValue'" class="home-progress-value">{{ progressText }}</strong>
    </div>
    <div v-if="key === 'edit' || (here('settings') && (!whole || here('edit')))" class="home-editor-corner">
      <button type="button" class="home-editor-button" aria-label="自定义球壳" @click="surface.notice('自定义球壳可在盒子里打开')">
        <Settings2 :size="18" />
      </button>
    </div>
  </div>
</template>
<style scoped lang="scss" src="../dysonSphere/home/home-visual.scss"></style>
<style scoped lang="scss">
.sample-home { width: 100%; height: 100%; }
.home-fragment {
  display: flex; align-items: center; position: relative; container-type: inline-size;
  .home-title, .home-eyebrow, .home-progress, .home-editor-corner { position: static; padding: 0; margin: 0; }
  .home-editor-button { opacity: 1; }
}
.home-editor-button { display: grid; place-items: center; width: 32px; height: 32px; cursor: pointer; }
</style>
