<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useOrbAvatar} from '../../../composables/useOrbAvatar'
import {nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref} from 'vue'
import {ArrowRight, PanelLeftOpen, Settings} from '@lucide/vue'
import {useRouter} from 'vue-router'
import GameControls from '../../../components/dysonSphere/control/game-controls.vue'
import Composer from '../../../components/dysonSphere/control/composer.vue'
import ChatSettings from '../../../components/dysonSphere/control/chat-settings.vue'
import {useInTheme} from '../../../services/theme/port'
import {useControlPet} from '../../../composables/useControlPet'
import {examples} from '../../../components/dysonSphere/control/examples'
import {
  chatScope, openChatHistory, provideControlChat, startChat, takeChatEntry, takeHomeReturn, takeOpening,
} from '../../../composables/useControlChat'
import {CONTROL_CHAT_PATH, setControlSessionOpen} from '../../../services/control-navigation'
import Flow from '../../../components/dysonSphere/control/flow.vue'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {petActivated, petBusy} from '../../../services/box-pet'

definePage({meta: {layout: 'main', title: '主控', fullBleed: true}})

// =============== 主控居中单轴场景 ===============
// 说明：采用单一中轴构图（纯原生球体 → 问候语 → 与对话页同宽的输入栏 → 快捷入口），
//       让主控到对话的切换成为无横向畸变的垂直因果沉降。
const {pageAnimationsEnabled} = usePageAnimations()
const projection = useOrbAvatar(640)
const {petDock, settled, appearance} = usePagePetDock()
const router = useRouter()
// 主题工作区没有原生球体宿主，不占用停靠空间或触发宠物唤醒。
const embedded = useInTheme()
const pet = embedded ? undefined : useControlPet()
const {chat, preferences} = provideControlChat('settings')
const suggestions = [examples.multiplayer, examples.catalog, examples.recipe, examples.join]
const sceneRef = ref<HTMLElement>()
const entry = ref<HTMLElement>()
const historyBtnRef = ref<HTMLElement>()
const settingsBtnRef = ref<HTMLElement>()
const welcomeRef = ref<HTMLElement>()
const chipsRef = ref<HTMLElement>()
const opening = ref(false)
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
let returnAnimations: Animation[] = []
let exitAnimations: Animation[] = []
let transitionToken = 0

function cancelReturnAnimations(): void {
  returnAnimations.forEach(item => item.cancel())
  returnAnimations = []
}

function cancelExitAnimations(): void {
  exitAnimations.forEach(item => item.cancel())
  exitAnimations = []
}

function cleanupAnimations(): void {
  transitionToken += 1
  cancelReturnAnimations()
  cancelExitAnimations()
}

// =============== 第一阶段退场清场（主控 → 对话） ===============
// 说明：在真正切往对话页之前，先让主控的快捷芯片、问候语、顶角按钮与背景流线彻底退场移除，
//       共享输入台与球体原地保持稳定；全部退场完成后再进入第二阶段（路由切换 + 输入台/球体直移 + 对话组装）。
async function playHomeExit(): Promise<void> {
  if (reduced.matches || !pageAnimationsEnabled.value) return
  cancelReturnAnimations()
  cancelExitAnimations()

  const easeOut = 'cubic-bezier(0.23, 1, 0.32, 1)'
  const anims: Animation[] = []

  if (chipsRef.value) {
    const chips = chipsRef.value.querySelectorAll<HTMLElement>('.suggestion-chip')
    const mid = (chips.length - 1) / 2
    chips.forEach((chip, index) => {
      const sideX = index < mid ? -14 : 14
      const dist = Math.abs(index - mid)
      anims.push(chip.animate([
        {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
        {opacity: 0, transform: `translate3d(${sideX}px, 26px, 0) scale(0.95)`},
      ], {duration: 165, delay: Math.round(dist * 20), easing: easeOut, fill: 'forwards'}))
    })
  }

  const heading = welcomeRef.value?.querySelector<HTMLElement>('h1')
  const subtitle = welcomeRef.value?.querySelector<HTMLElement>('p')
  if (heading) {
    anims.push(heading.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
      {opacity: 0, transform: 'translate3d(0, -24px, 0) scale(0.97)'},
    ], {duration: 165, easing: easeOut, fill: 'forwards'}))
  }
  if (subtitle) {
    anims.push(subtitle.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(0, -16px, 0)'},
    ], {duration: 155, delay: 14, easing: easeOut, fill: 'forwards'}))
  }

  if (historyBtnRef.value) {
    anims.push(historyBtnRef.value.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(-24px, 0, 0)'},
    ], {duration: 150, easing: easeOut, fill: 'forwards'}))
  }
  if (settingsBtnRef.value) {
    anims.push(settingsBtnRef.value.animate([
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
      {opacity: 0, transform: 'translate3d(24px, 0, 0)'},
    ], {duration: 150, easing: easeOut, fill: 'forwards'}))
  }

  const ambientNodes = sceneRef.value?.querySelectorAll<HTMLElement>('.pet-hint, .control-flow')
  ambientNodes?.forEach(node => {
    anims.push(node.animate([
      {opacity: getComputedStyle(node).opacity},
      {opacity: 0},
    ], {duration: 145, easing: 'ease-out', fill: 'forwards'}))
  })

  exitAnimations = anims
  if (!anims.length) return
  await Promise.allSettled(anims.map(item => item.finished))
}

// =============== 逆向因果组装动画（对话 → 主控，第二阶段） ===============
// 说明：对话页已在第一阶段完成退场清场；本阶段直接将共享输入台自底部平滑抬升归位，
//       随后右上/左上轻按钮、问候语与下方 4 枚快捷芯片错峰落位。
async function playReverseReturn(): Promise<void> {
  const from = takeHomeReturn()
  cancelExitAnimations()
  if (!from || reduced.matches || !pageAnimationsEnabled.value) return
  await nextTick()
  const el = entry.value
  if (!el?.isConnected) return
  cancelReturnAnimations()
  const easeOut = 'cubic-bezier(0.23, 1, 0.32, 1)'
  const to = el.getBoundingClientRect()
  const dx = (from.left + from.width / 2) - (to.left + to.width / 2)
  const dy = from.top - to.top
  if (Math.hypot(dx, dy) > 2) {
    returnAnimations.push(el.animate([
      {transform: `translate3d(${dx}px, ${dy}px, 0)`},
      {transform: 'translate3d(0, 0, 0)'},
    ], {duration: 340, easing: easeOut}))
  }
  if (historyBtnRef.value) {
    returnAnimations.push(historyBtnRef.value.animate([
      {opacity: 0, transform: 'translate3d(-28px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 240, delay: 75, easing: easeOut, fill: 'backwards'}))
  }
  if (settingsBtnRef.value) {
    returnAnimations.push(settingsBtnRef.value.animate([
      {opacity: 0, transform: 'translate3d(28px, 0, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 240, delay: 75, easing: easeOut, fill: 'backwards'}))
  }
  const heading = welcomeRef.value?.querySelector<HTMLElement>('h1')
  const subtitle = welcomeRef.value?.querySelector<HTMLElement>('p')
  if (heading) {
    returnAnimations.push(heading.animate([
      {opacity: 0, transform: 'translate3d(0, -24px, 0) scale(0.97)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
    ], {duration: 250, delay: 80, easing: easeOut, fill: 'backwards'}))
  }
  if (subtitle) {
    returnAnimations.push(subtitle.animate([
      {opacity: 0, transform: 'translate3d(0, -16px, 0)'},
      {opacity: 1, transform: 'translate3d(0, 0, 0)'},
    ], {duration: 240, delay: 110, easing: easeOut, fill: 'backwards'}))
  }
  if (chipsRef.value) {
    const chips = chipsRef.value.querySelectorAll<HTMLElement>('.suggestion-chip')
    const mid = (chips.length - 1) / 2
    chips.forEach((chip, index) => {
      const sideX = index < mid ? -14 : 14
      const dist = Math.abs(index - mid)
      returnAnimations.push(chip.animate([
        {opacity: 0, transform: `translate3d(${sideX}px, 24px, 0) scale(0.95)`},
        {opacity: 1, transform: 'translate3d(0, 0, 0) scale(1)'},
      ], {duration: 240, delay: 105 + Math.round(dist * 24), easing: easeOut, fill: 'backwards'}))
    })
  }
}

onMounted(() => {
  if (embedded) return
  setControlSessionOpen(false)
  void playReverseReturn()
})

let firstActivation = true
onActivated(() => {
  cancelExitAnimations()
  if (!firstActivation && !embedded) {
    void playReverseReturn()
  }
  firstActivation = false
})
onDeactivated(cleanupAnimations)
onBeforeUnmount(cleanupAnimations)

// =============== 会话列表入口 ===============
// 说明：先等待主控外围部件完全移除，再携带输入台坐标进入对话页并展开会话列表。
async function openHistory(): Promise<void> {
  if (opening.value) return
  opening.value = true
  const token = ++transitionToken
  try {
    const origin = entry.value?.getBoundingClientRect()
    await playHomeExit()
    if (token !== transitionToken) return
    openChatHistory(origin)
    if (await router.push(CONTROL_CHAT_PATH)) {
      takeChatEntry()
      cancelExitAnimations()
    }
  } catch (error) {
    takeChatEntry()
    cancelExitAnimations()
    throw error
  } finally {
    opening.value = false
  }
}

// =============== 提问发射 ===============
// 说明：第一阶段完成主控芯片与标题退场清场，结束后进入第二阶段切往对话页并执行共享输入台直移与组装。
async function send(question: string): Promise<void> {
  if (opening.value) return
  opening.value = true
  const token = ++transitionToken
  try {
    const origin = entry.value?.getBoundingClientRect()
    await playHomeExit()
    if (token !== transitionToken) return
    startChat(question, origin)
    if (await router.push(CONTROL_CHAT_PATH)) {
      takeOpening()
      takeChatEntry()
      cancelExitAnimations()
    }
  } catch (error) {
    takeOpening()
    takeChatEntry()
    cancelExitAnimations()
    throw error
  } finally {
    opening.value = false
  }
}
</script>

<template>
  <!-- ~ 主控工作台（居中单轴构图） -->
  <!-- * 说明：沿用外壳星空与点阵数字雨，按“球体 → 问候 → 同宽输入台 → 快捷入口”垂直居中排布 -->
  <!-- * 交互：提交提问时主控元素分向撤出，输入台与球体直接位移落入对话页，对话页组件错峰组装就位 -->
  <!-- * 依赖：usePagePetDock 关联唯一原生宠物实例，不叠加任何额外球体特效 -->
  <!-- * 边界：全幅页面不滚动，高宽受限时按容器查询平滑压缩纵向间距 -->
  <section ref="sceneRef" class="control-scene" aria-label="主控">
    <Flow v-if="!embedded" :signal="Number(opening)" :anchor="settled ? petDock : null" :appearance="appearance" />

    <!-- ~ 顶部轻操作栏 -->
    <header class="home-topbar">
      <button ref="historyBtnRef" class="topbar-btn history-btn" type="button" title="打开会话列表" aria-label="打开会话列表" @click="openHistory">
        <PanelLeftOpen :size="17" />
      </button>
      <GameControls />
      <button ref="settingsBtnRef" class="topbar-btn settings-btn" type="button" title="AI 设置" aria-label="AI 设置" aria-haspopup="dialog" @click="chat.openSettings()">
        <Settings :size="17" />
      </button>
    </header>

    <!-- ~ 中央焦点主轴 -->
    <div class="focal-column">
      <!-- ~ 原生球体停靠位（零额外 CSS 光晕与圆环特效） -->
      <div v-if="!embedded" class="orb-stage">
        <div ref="petDock" class="control-pet-dock">
          <Transition name="project" :css="pageAnimationsEnabled">
            <div v-if="petOverlayVisible" class="projection" aria-hidden="true">
              <img :src="projection" alt="" />
            </div>
          </Transition>
        </div>
        <span
          class="pet-hint"
          :class="{'is-visible': settled && !petActivated && !petBusy}"
          :aria-hidden="!(settled && !petActivated && !petBusy)"
        >双击唤醒</span>
      </div>

      <!-- ~ 居中问候区 -->
      <div ref="welcomeRef" class="welcome">
        <h1>
          你好，<span>{{ preferences.name.trim() || '工程师' }}</span>
          <svg class="spark" viewBox="0 0 50 50" fill="currentColor" aria-hidden="true">
            <path d="M 20 7 C 22 19 26 23 38 25 C 26 27 22 31 20 43 C 18 31 14 27 2 25 C 14 23 18 19 20 7" />
            <path d="M 39 0 Q 40 9 49 10 Q 40 11 39 20 Q 38 11 29 10 Q 38 9 39 0" />
          </svg>
        </h1>
        <p>今天想一起探索什么？</p>
      </div>

      <!-- ~ 共享输入台 -->
      <div ref="entry" class="entry-anchor">
        <Composer :key="chatScope" :busy="opening" initial @focus="pet?.wake()" @typing="pet?.listen()" @send="send" />
      </div>

      <!-- ~ 居中快捷指令行 -->
      <div ref="chipsRef" class="suggestions">
        <button
          v-for="example in suggestions"
          :key="example.label"
          type="button"
          class="suggestion-chip"
          :disabled="opening"
          :title="'summary' in example ? example.summary : undefined"
          @click="send(example.question)"
        >
          <component :is="example.icon" class="chip-icon" :size="14" aria-hidden="true" />
          <span>{{ 'summary' in example ? example.label : example.question }}</span>
          <ArrowRight class="chip-arrow" :size="12" aria-hidden="true" />
        </button>
      </div>
    </div>

    <ChatSettings />
  </section>
</template>

<style scoped lang="scss" src="../../../components/dysonSphere/control/control-visual.scss"></style>

<style lang="scss">
// =============== 主控 ↔ 对话两段式过渡无缝交棒 ===============
// 说明：退场清场已在路由切换前的第一阶段完成，切入瞬间保持满不透明度直接交棒共享输入台与球体，避免叠层穿插与闪烁。
@media (prefers-reduced-motion: no-preference) {
  .app-route-viewport:has(.ds-page-fade-leave-active .chat) {
    .ds-page-fade-enter-active:has(.control-scene) {
      transition: none;
    }

    .ds-page-fade-enter-from:has(.control-scene) {
      opacity: 1;
    }
  }
}
</style>
