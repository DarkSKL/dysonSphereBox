<script setup lang="ts">
import {computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch, type Directive} from 'vue'
import {useMessage} from 'naive-ui'
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import {useThemeMode} from '../../composables/useThemeMode'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {createPet, stateLabels, type Pet, type PetAction, type PetState, type PetTheme} from '../../pet/renderer'
import {actions} from '../../pet/renderer/catalog'

definePage({meta: {layout: 'main', title: '表情预览与调试', keepAlive: false}})

// =============== 表情目录 ===============
// 说明：直接使用渲染器注册表，搜索只影响目录，不中断正在观察的表情。
const states = Object.keys(stateLabels) as PetState[]
const labels: Record<PetAction, string> = {blink: '眨眼', greet: '打招呼', bounce: '弹跳', spin: '旋转', burst: '爆发'}
const query = ref('')
const filtered = computed(() => states.filter(id => (stateLabels[id] + id).toLowerCase().includes(query.value.trim().toLowerCase())))
const selected = ref<PetState | null>('happy')
const current = ref<PetState>('happy')
const {themeMode} = useThemeMode()
const theme = ref<PetTheme>(themeMode.value)
const {pageAnimationsEnabled} = usePageAnimations()
const speed = ref(1)
const size = ref(180)
const reduced = ref(false)
const paused = ref(false)
const canvas = ref<HTMLCanvasElement>()
const message = useMessage()
let preview: Pet | undefined

// =============== 独立画布 ===============
// 说明：缩略图仅在指针悬停或键盘聚焦时播放。筛选移除节点时释放观察器和动画帧。
const thumbnails = new Map<HTMLCanvasElement, Pet>()
const hover = ref<PetState>()
const vThumbnail: Directive<HTMLCanvasElement, PetState> = {
  mounted(el, {value}) {
    thumbnails.set(el, createPet(el, {initialState: value, theme: theme.value, motionEnabled: false}))
  },
  unmounted(el) {
    thumbnails.get(el)?.destroy()
    thumbnails.delete(el)
  },
}
watch([hover, pageAnimationsEnabled], ([id, enabled], [previous]) => {
  thumbnails.forEach((pet, el) => {
    if (el.dataset.state === id || el.dataset.state === previous) pet.setMotionEnabled(enabled && el.dataset.state === id)
  })
})
watch(theme, mode => {
  preview?.setTheme(mode)
  thumbnails.forEach(pet => pet.setTheme(mode))
})
watch(pageAnimationsEnabled, enabled => preview?.setMotionEnabled(enabled))
onMounted(() => {
  if (!canvas.value) return
  preview = createPet(canvas.value, {
    theme: theme.value, initialState: selected.value, autoSleep: false,
    motionEnabled: pageAnimationsEnabled.value, playbackRate: () => speed.value,
    onStatus(state, staticMode) {
      current.value = state
      reduced.value = staticMode
    },
  })
})
// 工作区会缓存路由，离开时停止所有时钟，返回时保留用户的暂停选择。
onDeactivated(() => {
  hover.value = undefined
  preview?.setPaused(true)
})
onActivated(() => preview?.setPaused(paused.value))
onBeforeUnmount(() => preview?.destroy())

// =============== 预览控制 ===============
// 说明：空值交给真实陪伴时间线。所有操作仅影响当前页，不向桌面发送指令。
function pause(value: boolean): void {
  paused.value = value
  preview?.setPaused(value)
}
function play(id: PetState | null): void {
  selected.value = id
  pause(false)
  preview?.setState(id)
}
function trigger(action: PetAction): void {
  pause(false)
  preview?.trigger(action)
}
function follow(event: PointerEvent): void {
  const rect = canvas.value?.getBoundingClientRect()
  if (rect) preview?.setGaze(2 * (event.clientX - rect.left) / rect.width - 1, 2 * (event.clientY - rect.top) / rect.height - 1)
}

// 复制当前画面的固定表情指令，便于在业务页面复现。
async function copyState(): Promise<void> {
  const code = `dispatchPetCommand({ type: 'state', state: '${current.value}' })`
  try {
    if (!(window as Window & {runtime?: unknown}).runtime || !await ClipboardSetText(code)) {
      await navigator.clipboard.writeText(code)
    }
    message.success('已复制表情调用代码')
  } catch {
    message.error('复制失败，请检查剪贴板权限')
  }
}
</script>

<template>
  <!-- ~ 预览工作区 -->
  <!-- * 说明：独立预览与目录并排，窄窗口上下排列，主题仅作用于画布。 -->
  <section class="lab">
    <header class="flex items-center gap-4 flex-wrap">
      <n-button text @click="$router.push('/dysonSphere/settings')">← 游戏设置</n-button>
      <h1 class="text-lg font-semibold">表情预览与调试</h1>
      <span>仅在本页预览，不影响实际宠物</span>
    </header>
    <div class="workspace">
      <!-- ~ 主画布与短动作 -->
      <!-- * 交互：指针控制视线，重播和短动作恢复播放，减少动态效果时保留静态预览。 -->
      <div class="inspector">
        <div class="stage" :class="theme">
          <canvas ref="canvas" :style="{width: size + 'px', height: size + 'px'}"
                  @pointermove="follow" @pointerleave="preview?.clearGaze()" />
        </div>
        <div class="flex items-center gap-2">
          <strong class="text-base">{{ stateLabels[current] }}</strong>
          <code>{{ current }}</code>
          <n-button class="ml-auto" text @click="copyState">复制调用代码</n-button>
        </div>
        <div class="flex gap-2 flex-wrap">
          <n-button size="small" :disabled="reduced" @click="pause(!paused)">{{ paused ? '继续' : '暂停' }}</n-button>
          <n-button size="small" :disabled="reduced" @click="play(selected)">重播</n-button>
          <n-button size="small" :disabled="reduced" :type="selected === null ? 'primary' : 'default'"
                    @click="play(selected === null ? current : null)">{{ selected === null ? '固定当前表情' : '自动陪伴' }}</n-button>
        </div>
        <div class="controls">
          <span>主题</span>
          <n-radio-group v-model:value="theme" size="small">
            <n-radio-button value="light">日间</n-radio-button>
            <n-radio-button value="dark">夜间</n-radio-button>
          </n-radio-group>
          <span>尺寸</span>
          <n-radio-group v-model:value="size" size="small">
            <n-radio-button v-for="n in [48, 96, 180, 240]" :key="n" :value="n">{{ n }}</n-radio-button>
          </n-radio-group>
          <span>倍速</span>
          <n-radio-group v-model:value="speed" :disabled="reduced" size="small">
            <n-radio-button v-for="n in [0.25, 0.5, 1, 2]" :key="n" :value="n">{{ n }}×</n-radio-button>
          </n-radio-group>
        </div>
        <strong>短动作</strong>
        <div class="flex flex-wrap gap-1">
          <n-button v-for="id in actions" :key="id" size="small" :disabled="reduced" :title="id" @click="trigger(id)">{{ labels[id] }}</n-button>
        </div>
        <span v-if="reduced">页面或系统已关闭动画，仅显示静态表情。</span>
        <span v-else-if="selected === null">陪伴模式会自动切换表情，移动鼠标可引导视线。</span>
      </div>

      <!-- ~ 表情目录 -->
      <!-- * 依赖：按注册顺序展示全部状态，支持中文名和标识筛选。 -->
      <div class="min-w-0">
        <div class="flex items-center gap-3 mb-3">
          <strong class="shrink-0">表情库 · {{ filtered.length }} / {{ states.length }}</strong>
          <n-input v-model:value="query" clearable placeholder="搜索表情或英文标识" />
        </div>
        <div class="gallery">
          <button v-for="id in filtered" :key="id" :aria-pressed="selected === id"
                  @mouseenter="hover = id" @mouseleave="hover = undefined" @focus="hover = id"
                  @blur="hover = undefined" @click="play(id)">
            <canvas v-thumbnail="id" :data-state="id" class="w-16 h-16" />
            <strong>{{ stateLabels[id] }}</strong>
            <code>{{ id }}</code>
          </button>
        </div>
        <n-empty v-if="!filtered.length" description="没有匹配的表情" class="mt-8" />
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.lab {
  max-width: var(--ds-page-max-width);
  margin: auto;
  padding: var(--ds-page-padding-top) var(--ds-page-padding-x) var(--ds-page-padding-bottom);
  container-type: inline-size;
  color: var(--ds-text-primary);
  font-size: 13px;
}
span, code { color: var(--ds-text-secondary); }
code { font: 11px var(--ds-font-mono); }
.workspace { display: grid; grid-template-columns: 306px 1fr; gap: 24px; margin-top: 18px; }
.inspector { position: sticky; top: 12px; align-self: start; display: grid; gap: 12px; }
.stage {
  height: 248px;
  display: grid;
  place-items: center;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  &.light { background: radial-gradient(circle, #fff, #e6e6e6); }
  &.dark { background: radial-gradient(circle, #202634, #090b10); }
}
.controls { display: grid; grid-template-columns: 44px 1fr; align-items: center; row-gap: 8px; }
.gallery {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(108px, 1fr));
  gap: 6px;
  button {
    display: grid;
    justify-items: center;
    padding: 6px 0 10px;
    background: var(--ds-bg-panel);
    border: 1px solid var(--ds-border-subtle);
    border-radius: 4px;
    &:hover, &:focus-visible { border-color: var(--ds-border-strong); }
    &[aria-pressed=true] { border-color: var(--ds-brand); color: var(--ds-brand); background: var(--ds-brand-glow); }
  }
}
@container (max-width: 680px) {
  .workspace { grid-template-columns: 1fr; }
  .inspector { position: static; }
}
@media (max-height: 640px) { .inspector { position: static; } }
</style>
