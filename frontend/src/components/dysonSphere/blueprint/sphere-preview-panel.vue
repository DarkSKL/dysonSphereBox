<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useThemeMode} from '../../../composables/useThemeMode'
import {
  DEFAULT_BLUEPRINT_APPEARANCE,
  type BlueprintAppearance,
  type SphereBlueprint,
} from '../../../packages/dyson-sphere/src/blueprint'
import {
  createDysonSphere,
  type DysonSphereController,
} from '../../../packages/dyson-sphere/src'
import {formatErrorMessage} from '../../../utils/format'

// =============== 戴森球 3D 预览画布 ===============
// 说明：基于 packages/dyson-sphere 渲染 DYBP 戴森球壳与太阳帆轨道，默认向后兼容原蓝图抽屉交互，
//       可选启用左键拖动旋转（primaryDrag）与骨架/壳面/帆轨道实时开关（showAppearanceControls）。
// 边界：只读预览，不写入本地文件，也不改动首页已保存的戴森球外观配置。

interface SpherePreviewPanelProps {
  /** 后端解析后的戴森球蓝图模型（DYBP） */
  readonly blueprint: SphereBlueprint
  /** 允许鼠标左键与中键双键拖动旋转 */
  readonly primaryDrag?: boolean
  /** 显示骨架 / 壳面 / 帆轨道即时显隐开关 */
  readonly showAppearanceControls?: boolean
}

const props = withDefaults(defineProps<SpherePreviewPanelProps>(), {
  primaryDrag: false,
  showAppearanceControls: false,
})

// =============== 场景状态与控制 ===============
const containerRef = ref<HTMLDivElement | null>(null)
const showHiddenLayers = ref(false)
const renderError = ref('')
const appearance = ref<BlueprintAppearance>({...DEFAULT_BLUEPRINT_APPEARANCE})
const {themeMode, loadThemeMode} = useThemeMode()

let controller: DysonSphereController | null = null
let unmounted = false

const hiddenLayerCount = computed(() =>
  (props.blueprint.layers ?? []).filter((layer) => !layer.visible).length,
)

const interactionHint = computed(() =>
  props.primaryDrag ? '左键 / 中键拖动旋转 · 滚轮缩放' : '中键拖动旋转 · 滚轮缩放',
)

const appearanceOptions: ReadonlyArray<{readonly key: keyof BlueprintAppearance; readonly label: string}> = [
  {key: 'structure', label: '骨架'},
  {key: 'surfaceDetail', label: '壳面'},
  {key: 'orbits', label: '帆轨道'},
]

function normalizeSphereBlueprint(raw: SphereBlueprint, forceShowHidden: boolean): SphereBlueprint {
  const layers = (raw.layers ?? []).map((layer) => ({
    ...layer,
    visible: forceShowHidden ? true : Boolean(layer.visible),
    nodes: layer.nodes ?? [],
    frames: layer.frames ?? [],
    shells: layer.shells ?? [],
  }))
  const orbits = raw.orbits ?? []
  return {
    ...raw,
    layers,
    orbits,
  }
}

function applyAppearance(): void {
  if (!controller || !controller.supported) return
  controller.setBlueprintAppearance({...appearance.value})
}

function toggleAppearance(key: keyof BlueprintAppearance): void {
  appearance.value = {
    ...appearance.value,
    [key]: !appearance.value[key],
  }
  applyAppearance()
}

function applyBlueprint(): void {
  if (!controller) return
  if (!controller.supported) {
    renderError.value = '当前环境不支持 WebGL，无法渲染戴森球蓝图预览。'
    return
  }
  renderError.value = ''
  try {
    controller.setBlueprint(normalizeSphereBlueprint(props.blueprint, showHiddenLayers.value))
    applyAppearance()
  } catch (err) {
    renderError.value = formatErrorMessage(err) || '戴森球蓝图预览渲染失败'
  }
}

function resetView(): void {
  controller?.resetView()
}

onMounted(async () => {
  await loadThemeMode()
  await nextTick()
  if (unmounted || !containerRef.value) return
  controller = createDysonSphere(containerRef.value, {
    theme: themeMode.value,
    interaction: {
      wheelZoom: true,
      orbitDrag: true,
      primaryOrbitDrag: props.primaryDrag,
      pointerAttract: false,
    },
  })
  applyAppearance()
  applyBlueprint()
})

onBeforeUnmount(() => {
  unmounted = true
  controller?.dispose()
  controller = null
})

watch(
  () => props.blueprint,
  () => {
    showHiddenLayers.value = false
    appearance.value = {...DEFAULT_BLUEPRINT_APPEARANCE}
    applyBlueprint()
  },
)

watch(showHiddenLayers, () => {
  applyBlueprint()
})

watch(themeMode, (mode) => {
  controller?.setTheme(mode, true)
})
</script>

<template>
  <!-- ~ 戴森球蓝图 3D 预览 -->
  <!-- * 说明：在资源详情抽屉内为 DYBP 戴森球/太阳帆轨道提供只读三维预览，兼容昼夜双主题 -->
  <!-- * 交互：支持拖动旋转、滚轮缩放、视角重置、隐藏球层显隐切换及可选骨架/壳面/帆轨道即时开关 -->
  <!-- * 依赖：复用 packages/dyson-sphere 场景控制器与 useThemeMode 主题同步 -->
  <!-- * 边界：仅预览，不修改本地蓝图文件，也不影响首页已保存的戴森球配置 -->
  <section class="sphere-preview-panel">
    <div ref="containerRef" class="sphere-preview-mount" />

    <div v-if="!renderError" class="sphere-preview-actions">
      <div
        v-if="showAppearanceControls"
        class="sphere-appearance-group"
        role="group"
        aria-label="图层显示开关"
      >
        <button
          v-for="item in appearanceOptions"
          :key="item.key"
          type="button"
          class="sphere-appearance-btn"
          :class="{'is-active': appearance[item.key]}"
          :aria-pressed="appearance[item.key]"
          @click="toggleAppearance(item.key)"
        >
          {{ item.label }}
        </button>
      </div>

      <n-button
        v-if="hiddenLayerCount > 0"
        size="tiny"
        secondary
        @click="showHiddenLayers = !showHiddenLayers"
      >
        {{ showHiddenLayers ? '仅显示可见层' : `显示隐藏层 (${hiddenLayerCount})` }}
      </n-button>
      <n-button size="tiny" secondary @click="resetView">重置视角</n-button>
    </div>

    <span v-if="!renderError" class="sphere-preview-hint">{{ interactionHint }}</span>

    <div v-if="renderError" class="sphere-preview-error" role="alert">
      <strong>戴森球蓝图预览暂不可用</strong>
      <span>{{ renderError }}</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
.sphere-preview-panel {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  background: var(--ds-bg-panel);
}

.sphere-preview-mount {
  width: 100%;
  height: 100%;
}

.sphere-preview-actions {
  position: absolute;
  top: 12px;
  right: 12px;
  z-index: 3;
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  align-items: center;
  gap: 6px;
}

// 克制平铺图层开关组（无发光、1px 细描边，兼容昼夜双主题）
.sphere-appearance-group {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-overlay-bg);
}

.sphere-appearance-btn {
  display: inline-flex;
  height: 20px;
  align-items: center;
  padding: 0 8px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color 140ms ease,
    color 140ms ease;

  &:hover:not(.is-active) {
    color: var(--ds-text-primary);
  }

  &.is-active {
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: -1px;
  }
}

.sphere-preview-hint {
  position: absolute;
  bottom: 12px;
  left: 12px;
  z-index: 3;
  padding: 3px 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-overlay-bg);
  color: var(--ds-text-muted);
  font-size: 11px;
  pointer-events: none;
}

.sphere-preview-error {
  position: absolute;
  inset: 0;
  z-index: 4;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 20px;
  background: var(--ds-overlay-bg);
  color: var(--ds-text-secondary);
  font-size: 12px;
  text-align: center;

  strong {
    color: var(--ds-error);
    font-size: 13px;
  }
}
</style>
