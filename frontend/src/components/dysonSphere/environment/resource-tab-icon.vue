<script setup lang="ts">
import {computed, type CSSProperties} from 'vue'
import blueprintMaskUrl from '../../../assets/images/resource-tabs/blueprint.png'
import mechaMaskUrl from '../../../assets/images/resource-tabs/mecha.png'
import modMaskUrl from '../../../assets/images/resource-tabs/mod.png'
import saveMaskUrl from '../../../assets/images/resource-tabs/save.png'
import shellMaskUrl from '../../../assets/images/resource-tabs/shell.png'
import type {EnvironmentTabId} from '../../../composables/dysonSphere/useEnvironmentState'

// =============== 资源页顶栏定制实心剪影图标 ===============
// 说明：复用与侧栏社区图标一致的 CSS mask + currentColor 单色遮罩方案，将 5 枚 128×128 定制剪影 PNG
//       映射至本机资源标签（模组 / 蓝图 / 存档 / 机甲 / 球壳），自动承接昼夜主题色、未选中灰、悬停与激活态高亮色。
// 边界：仅负责装饰性图标渲染，尺寸默认 16px，不承载交互状态；使用静态 ES import 确保 Vite 生产打包与 Wails 内嵌路径可靠。

const props = withDefaults(defineProps<{
  readonly kind: EnvironmentTabId
  readonly size?: number
}>(), {
  size: 16,
})

const MASK_URLS: Readonly<Record<EnvironmentTabId, string>> = {
  mods: modMaskUrl,
  blueprints: blueprintMaskUrl,
  saves: saveMaskUrl,
  mechas: mechaMaskUrl,
  shells: shellMaskUrl,
}

const iconStyle = computed<CSSProperties>(() => {
  const maskValue = `url("${MASK_URLS[props.kind]}")`
  return {
    width: `${props.size}px`,
    height: `${props.size}px`,
    maskImage: maskValue,
    WebkitMaskImage: maskValue,
  }
})
</script>

<template>
  <!-- ~ 资源顶栏单色实心剪影遮罩图标 -->
  <span class="resource-tab-icon" :style="iconStyle" aria-hidden="true" />
</template>

<style scoped lang="scss">
.resource-tab-icon {
  display: inline-block;
  flex-shrink: 0;
  background-color: currentColor;
  -webkit-mask-position: center;
  -webkit-mask-repeat: no-repeat;
  -webkit-mask-size: contain;
  mask-position: center;
  mask-repeat: no-repeat;
  mask-size: contain;
  transition:
    color 160ms ease,
    background-color 160ms ease,
    opacity 160ms ease;
}
</style>
