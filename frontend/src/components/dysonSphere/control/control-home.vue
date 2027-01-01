<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useOrbAvatar} from '../../../composables/useOrbAvatar'
import {nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref} from 'vue'
import {ArrowRight, PanelLeftOpen, Settings} from '@lucide/vue'
import {useRouter} from 'vue-router'
import AssistantSwitcher from './assistant-switcher.vue'
import Composer from './composer.vue'
import ChatSettings from './chat-settings.vue'
import {useControlPet} from '../../../composables/useControlPet'
import {examples, gameExamples} from './examples'
import {
  chatScope, openChatHistory, provideControlChat, startChat, takeChatEntry, takeHomeReturn, takeOpening,
} from '../../../composables/useControlChat'
import {
  CONTROL_CHAT_PATH, CONTROL_GAME_CHAT_PATH, gameWorkspaceOpen, setControlSessionOpen, setGameSessionOpen,
} from '../../../services/control-navigation'
import Flow from './flow.vue'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {petActivated, petBusy} from '../../../services/box-pet'

// =============== 助手主控页共用的居中单轴场景 ===============
// 说明：盒子助手与游戏助手复用同一套中轴构图（纯原生球体 → 问候语 → 与对话页同宽的输入栏 → 快捷入口），
//       仅按助手类型切换会话快照、导航目标与快捷提问，并将首页操作归属对应助手。
// 边界：不直接创建会话或发送消息，点击后携带起点坐标交给对应助手的对话页消费。
const props = defineProps<{ gameMode: boolean }>()
const assistantType = props.gameMode ? 'game' as const : 'box' as const
const {pageAnimationsEnabled} = usePageAnimations()
const projection = useOrbAvatar(640)
const {petDock, settled, appearance} = usePagePetDock()
const router = useRouter()
const {wake, listen} = useControlPet()
const {chat, preferences} = provideControlChat(props.gameMode ? 'game-home' : 'settings')
const suggestions = props.gameMode
  ? gameExamples
  : [examples.multiplayer, examples.catalog, examples.recipe, examples.join]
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
  const from = takeHomeReturn(assistantType)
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
  // 进入首页即视为切到对应助手工作区，并重置会话继续标记，避免侧边栏入口直接跳回旧会话。
  gameWorkspaceOpen.value = props.gameMode
  if (props.gameMode) setGameSessionOpen(false)
  else setControlSessionOpen(false)
  void playReverseReturn()
})

let firstActivation = true
onActivated(() => {
  // 缓存页可能经由助手切换重新激活，需同步最近工作区归属与首页起始状态。
  gameWorkspaceOpen.value = props.gameMode
  if (props.gameMode) setGameSessionOpen(false)
  else setControlSessionOpen(false)
  cancelExitAnimations()
  if (!firstActivation) {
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
    openChatHistory(origin, assistantType)
    if (await router.push(props.gameMode ? CONTROL_GAME_CHAT_PATH : CONTROL_CHAT_PATH)) {
      takeChatEntry(assistantType)
      cancelExitAnimations()
    }
  } catch (error) {
    takeChatEntry(assistantType)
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
    startChat(question, origin, assistantType)
    if (await router.push(props.gameMode ? CONTROL_GAME_CHAT_PATH : CONTROL_CHAT_PATH)) {
      takeOpening(assistantType)
      takeChatEntry(assistantType)
      cancelExitAnimations()
    }
  } catch (error) {
    takeOpening(assistantType)
    takeChatEntry(assistantType)
    cancelExitAnimations()
    throw error
  } finally {
    opening.value = false
  }
}
</script>

<template>
  <!-- ~ 助手主控工作台（居中单轴构图） -->
  <!-- * 说明：沿用外壳星空与点阵数字雨，按“球体 → 问候 → 同宽输入台 → 快捷入口”垂直居中排布 -->
  <!-- * 交互：提交提问时主控元素分向撤出，输入台与球体直接位移落入对话页，对话页组件错峰组装就位 -->
  <!-- * 依赖：usePagePetDock 关联唯一原生宠物实例；gameMode 决定会话快照、导航目标与快捷提问归属 -->
  <!-- * 边界：全幅页面不滚动，高宽受限时按容器查询平滑压缩纵向间距 -->
  <section ref="sceneRef" class="control-scene" :aria-label="gameMode ? '游戏助手' : '主控'">
    <Flow :signal="Number(opening)" :anchor="settled ? petDock : null" :appearance="appearance" />

    <!-- ~ 顶部轻操作栏 -->
    <header class="home-topbar">
      <button ref="historyBtnRef" class="topbar-btn history-btn" type="button" title="打开会话列表" aria-label="打开会话列表" @click="openHistory">
        <PanelLeftOpen :size="17" />
      </button>
      <AssistantSwitcher />
      <button ref="settingsBtnRef" class="topbar-btn settings-btn" type="button" title="AI 设置" aria-label="AI 设置" aria-haspopup="dialog" @click="chat.openSettings()">
        <Settings :size="17" />
      </button>
    </header>

    <!-- ~ 中央焦点主轴 -->
    <div class="focal-column">
      <!-- ~ 原生球体停靠位（零额外 CSS 光晕与圆环特效） -->
      <div class="orb-stage">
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
        <Composer :key="chatScope" :busy="opening" initial @focus="wake" @typing="listen" @send="send" />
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

<style scoped lang="scss">
.control-scene {
  --control-highlight: var(--ds-info);
  position: absolute;
  inset: 0;
  overflow: clip;
  container-type: size;
  isolation: isolate;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, var(--ds-bg-shell) 36%, transparent);
}

:root[data-theme='dark'] .control-scene {
  --control-highlight: color-mix(in srgb, var(--ds-brand-hover), var(--ds-text-primary) 38%);
}

// =============== 顶部轻操作栏（与对话页 46px 顶栏严格对齐） ===============
.home-topbar {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 46px;
  padding: 0 14px;
  pointer-events: none;

  > button {
    pointer-events: auto;
  }
}

.topbar-btn {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition: background-color 140ms ease-out, border-color 140ms ease-out, color 140ms ease-out, transform 100ms ease-out;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-active-bg);
  }

  &:active {
    transform: scale(0.95);
  }
}

// =============== 中央焦点主轴 ===============
.focal-column {
  position: relative;
  z-index: 1;
  width: min(760px, 90cqw);
  display: flex;
  flex-direction: column;
  align-items: center;
  padding-top: 12px;
  color: var(--ds-text-primary);
}

.orb-stage {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  margin-bottom: 34px;
}

.control-pet-dock {
  --pet-size: clamp(104px, min(20cqw, 25cqh), 156px);
  position: relative;
  width: var(--pet-size);
  height: var(--pet-size);
}

.projection {
  position: absolute;
  inset: 0;
  pointer-events: none;
}

.projection img {
  width: 100%;
  height: 100%;
  opacity: 0.78;
}

@media (prefers-reduced-motion: no-preference) {
  .project-enter-active,
  .project-leave-active {
    transition: opacity 240ms ease-out, transform 240ms cubic-bezier(0.22, 1, 0.36, 1);
  }
  .project-enter-from,
  .project-leave-to {
    opacity: 0;
    transform: scale(0.94);
  }
}

// 绝对定位脱离文档流，避免球体落位 settled 切换时把居中主轴和球体顶高 10px 产生落地抖动。
.pet-hint {
  position: absolute;
  top: calc(100% + 8px);
  left: 50%;
  transform: translate3d(-50%, 4px, 0);
  font-size: 11.5px;
  color: var(--ds-text-muted);
  white-space: nowrap;
  pointer-events: none;
  line-height: 1;
  opacity: 0;
  transition: opacity 200ms ease-out, transform 220ms cubic-bezier(0.22, 1, 0.36, 1);

  &.is-visible {
    opacity: 1;
    transform: translate3d(-50%, 0, 0);
  }
}

.welcome {
  text-align: center;
  margin-bottom: 24px;
}

.welcome h1 {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  max-width: 100%;
  margin: 0;
  font-size: 36px;
  font-weight: 700;
  line-height: 1.28;
}

.welcome h1 span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  background: linear-gradient(110deg, var(--control-highlight), var(--ds-brand));
  background-clip: text;
  color: transparent;
}

.spark {
  flex: none;
  width: 0.82em;
  margin: -0.1em 0 0 0.24em;
  color: var(--control-highlight);
}

.spark path + path {
  color: var(--ds-brand);
  transform-origin: 39px 10px;
  animation: twinkle 4.2s ease-in-out infinite;
}

.welcome p {
  margin: 7px 0 0;
  font-size: 17px;
  line-height: 1.5;
  color: var(--ds-text-secondary);
}

.entry-anchor {
  width: 100%;
}

.suggestions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 9px;
  margin-top: 16px;
  width: 100%;
}

.suggestion-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-height: 34px;
  padding: 5px 13px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 999px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 62%, transparent);
  backdrop-filter: blur(8px);
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 150ms ease-out, border-color 150ms ease-out, color 150ms ease-out, transform 110ms ease-out;

  &:hover:enabled {
    color: var(--ds-text-primary);
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel-elevated);

    .chip-arrow {
      opacity: 0.9;
      transform: translateX(3px);
    }
  }

  &:active:enabled {
    transform: scale(0.97);
  }

  &:disabled {
    opacity: 0.6;
    cursor: default;
  }
}

.chip-icon {
  flex: none;
  color: var(--control-highlight);
}

.suggestion-chip:nth-child(2) .chip-icon {
  color: var(--ds-brand);
}

.chip-arrow {
  flex: none;
  opacity: 0.35;
  transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), opacity 150ms ease-out;
}

@keyframes twinkle {
  50% {
    transform: scale(0.55) rotate(45deg);
    opacity: 0.65;
  }
}

// =============== 响应式与宽屏容器适配 ===============
@container (min-width: 1280px) {
  .focal-column { width: clamp(820px, 62cqw, 1040px); }
}

@container (min-width: 1680px) {
  .focal-column { width: clamp(960px, 58cqw, 1140px); }
}

@container (min-width: 1360px) and (min-height: 800px) {
  .control-pet-dock { --pet-size: 164px; }
  .welcome h1 { font-size: 40px; }
  .welcome p { font-size: 18px; }
  .suggestions { gap: 11px; margin-top: 18px; }
}

@container (max-width: 760px) {
  .welcome h1 { font-size: 30px; }
  .welcome p { font-size: 15px; }
  .suggestions { gap: 7px; }
  .suggestion-chip { padding: 4px 11px; font-size: 12px; }
}

@container (max-height: 600px) {
  .orb-stage { margin-bottom: 24px; }
  .control-pet-dock { --pet-size: clamp(84px, 19cqh, 124px); }
  .welcome { margin-bottom: 16px; }
  .welcome h1 { font-size: 28px; }
  .welcome p { font-size: 14px; }
  .suggestions { margin-top: 12px; }
}

@container (max-width: 480px) {
  .home-topbar { padding: 0 10px; }
  .welcome h1 { font-size: 24px; }
  .chip-arrow { display: none; }
}

:global(.ds-page-animations-off .control-scene *) {
  animation: none !important;
  transition: none !important;
}

@media (prefers-reduced-motion: reduce) {
  .control-scene * {
    animation: none !important;
    transition: none !important;
  }
}
</style>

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
