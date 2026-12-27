<script setup lang="ts">
import {petOverlayVisible} from '../../../services/pet-overlay'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useOrbAvatar} from '../../../composables/useOrbAvatar'
import {onActivated, onMounted, ref} from 'vue'
import {History, MessageSquare, Settings} from '@lucide/vue'
import {listAgentSessions} from '../../../services/agent'
import {useRouter} from 'vue-router'
import Composer from '../../../components/dysonSphere/control/composer.vue'
import ChatSettings from '../../../components/dysonSphere/control/chat-settings.vue'
import {useControlPet} from '../../../composables/useControlPet'
import {examples} from '../../../components/dysonSphere/control/examples'
import {provideControlChat, chatScope, startChat, takeOpening} from '../../../composables/useControlChat'
import {setControlSessionOpen} from '../../../services/control-navigation'
import Flow from '../../../components/dysonSphere/control/flow.vue'
import {usePagePetDock} from '../../../composables/layout/usePetDock'
import {petActivated, petBusy} from '../../../services/box-pet'

definePage({meta: {layout: 'main', title: '主控', fullBleed: true, pageTransition: 'fade'}})

// =============== 主控场景 ===============
// 说明：提供宠物落点，进入、离开缓存页时由外壳原地收放，表情和动作不重置。
const {pageAnimationsEnabled} = usePageAnimations()
const projection = useOrbAvatar(640)
const {petDock, settled, appearance} = usePagePetDock()
const router = useRouter()
const {wake, listen} = useControlPet()
const {chat, preferences} = provideControlChat('settings')
const suggestions = [examples.catalog, examples.recipe, examples.multiplayer, examples.join]
const entry = ref<HTMLElement>()
const opening = ref(false)
const hasHistory = ref(false)

// 只有后端已有会话时提供继续入口，缓存恢复时重新检查。
async function refreshHistory() {
  try {
    chat.sessions.value = await listAgentSessions()
    hasHistory.value = chat.sessions.value.length > 0
  } catch {
    hasHistory.value = false
  }
}
onMounted(() => {
  setControlSessionOpen(false)
  void refreshHistory()
})
let firstActivation = true
onActivated(() => {
  if (!firstActivation) void refreshHistory()
  firstActivation = false
})

// 记录输入框起点，仅在首条消息提交时触发跨页位移动画。
async function send(question: string): Promise<void> {
  if (opening.value) return
  opening.value = true
  try {
    startChat(question, entry.value?.getBoundingClientRect())
    if (await router.push('/dysonSphere/control/chat')) takeOpening()
  } catch (error) {
    takeOpening()
    throw error
  } finally {
    opening.value = false
  }
}
</script>

<template>
  <!-- ~ 主控工作台 -->
  <!-- * 说明：沿用外壳星空，在左侧中央对话，宠物悬浮在画面右侧 -->
  <!-- * 交互：直接操作从快捷栏移入的宠物，发送后进入独立会话 -->
  <!-- * 依赖：usePagePetDock 关联外壳中的唯一宠物实例 -->
  <!-- * 边界：全幅页面不滚动，缩放时由容器尺寸确定球体大小 -->
  <section class="control-scene" aria-label="主控">
    <Flow :signal="Number(opening)" :anchor="settled ? petDock : null" :appearance="appearance" />
    <div class="dialogue">
      <div class="welcome">
        <h1>你好，<span>{{ preferences.name.trim() || '工程师' }}</span>
          <svg class="spark" viewBox="0 0 50 50" fill="currentColor" aria-hidden="true">
            <path d="M 20 7 C 22 19 26 23 38 25 C 26 27 22 31 20 43 C 18 31 14 27 2 25 C 14 23 18 19 20 7" />
            <path d="M 39 0 Q 40 9 49 10 Q 40 11 39 20 Q 38 11 29 10 Q 38 9 39 0" />
          </svg>
        </h1>
        <p>今天想一起探索什么？</p>
      </div>
      <div ref="entry"><Composer :key="chatScope" :busy="opening" initial @focus="wake" @typing="listen" @send="send" /></div>
      <div class="suggestions">
        <button v-for="example in suggestions" :key="example.label" type="button" :disabled="opening"
          :title="'summary' in example ? example.summary : undefined" @click="send(example.question)">
          <component :is="example.icon" :size="15" />{{ 'summary' in example ? example.label : example.question }}
        </button>
      </div>
    </div>
    <!-- 右上角设置直接打开共享面板，保留首页输入内容。 -->
    <div class="home-actions">
      <button type="button" title="进入主控对话页面" @click="router.push('/dysonSphere/control/chat')">
        <component :is="hasHistory ? History : MessageSquare" :size="15" />{{ hasHistory ? '继续上次对话' : '进入对话' }}
      </button>
      <button class="settings" type="button" title="AI 设置" aria-label="AI 设置" aria-haspopup="dialog" @click="chat.openSettings()">
        <Settings :size="18" />
      </button>
    </div>
    <ChatSettings />
    <div ref="petDock" class="control-pet-dock">
      <!-- 桌面小球可见时以静态球面投影保留停靠点，避免启动第二个动画实例。 -->
      <Transition name="project" :css="pageAnimationsEnabled">
        <div v-if="petOverlayVisible" class="projection" aria-hidden="true">
          <img :src="projection" alt="" />
        </div>
      </Transition>
      <span v-if="settled && !petActivated && !petBusy" class="pet-hint">双击唤醒</span>
    </div>
  </section>
</template>

<style scoped lang="scss">
.control-scene {
  --control-highlight: var(--ds-info);
  position: absolute;
  inset: 0;
  // 聚焦多行输入框时 WebKit 会尝试滚动祖先容器，装饰光影超出画面也不能形成滚动范围。
  overflow: clip;
  container-type: size;
  isolation: isolate;
  background: color-mix(in srgb, var(--ds-bg-shell) 36%, transparent);
}

:root[data-theme='dark'] .control-scene {
  --control-highlight: color-mix(in srgb, var(--ds-brand-hover), var(--ds-text-primary) 38%);
}

.control-pet-dock {
  --pet-size: min(24cqw, 39cqh, 360px);
  position: absolute;
  top: 50%;
  left: 78%;
  width: var(--pet-size);
  height: var(--pet-size);
  transform: translate(-50%, -50%);
}

.control-pet-dock::before {
  position: absolute;
  z-index: -1;
  inset: -90%;
  border-radius: 50%;
  background: radial-gradient(closest-side, var(--ds-brand-glow), transparent 85%);
  opacity: .35;
  pointer-events: none;
  content: '';
}

.projection {
  position: absolute;
  inset: 0;
  pointer-events: none;
  filter: drop-shadow(0 0 14px var(--ds-brand-glow));
}
.projection img {
  width: 100%;
  opacity: .75;
  mask-image: repeating-linear-gradient(to bottom, black 0 2px, #0004 2px 4px);
}
.projection::after {
  content: '';
  position: absolute;
  inset: 93% 22% 0;
  border: 1px solid var(--ds-brand);
  border-radius: 50%;
  background: radial-gradient(ellipse, var(--ds-brand-glow), transparent 70%);
  box-shadow: 0 0 12px var(--ds-brand-glow);
}
@media (prefers-reduced-motion: no-preference) {
  .project-enter-active,
  .project-leave-active {
    transition: opacity .3s, clip-path .3s;
    clip-path: inset(0);
  }
  .project-enter-from, .project-leave-to { opacity: 0; clip-path: inset(100% 0 0); }
}

.pet-hint {
  position: absolute;
  top: 105%;
  width: 100%;
  text-align: center;
  font-size: 12px;
  color: var(--ds-text-secondary);
  pointer-events: none;
}

@container (max-aspect-ratio: 6/5) {
  .control-pet-dock {
    --pet-size: min(25cqw, 36cqh, 290px);
  }
}
@container (max-width: 460px) {
  .control-pet-dock { left: 82%; }
}
.home-actions { position: absolute; right: 20px; top: 16px; display: flex; gap: 4px; z-index: 1; }
.home-actions button:not(:hover) { border-color: transparent; background: transparent; }
.home-actions .settings { width: 34px; padding: 0; justify-content: center; border-radius: 4px; }

.dialogue {
  position: absolute;
  top: 50%;
  left: 31%;
  width: min(49%, 736px);
  transform: translate(-50%, -50%);
  color: var(--ds-text-primary);
}
.welcome { margin: 0 0 32px 4px; }
h1, button, .suggestions { display: flex; align-items: center; }
h1 { font-size: 44px; font-weight: 700; line-height: 1.35; margin: 0; }
h1 span {
  min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  background: linear-gradient(110deg, var(--control-highlight), var(--ds-brand));
  background-clip: text;
  color: transparent;
}
.spark { width: .98em; margin: -.15em 0 0 .28em; color: var(--control-highlight); }
.spark path + path { color: var(--ds-brand); transform-origin: 39px 10px; animation: twinkle 4s ease-in-out infinite; }
.welcome p { margin-top: 7px; font-size: 24px; line-height: 1.55; color: var(--ds-text-secondary); }
button {
  gap: 7px;
  min-height: 34px;
  padding: 5px 13px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 36px;
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 48%, transparent);
  color: var(--ds-text-secondary);
  font-size: 13px;
  transition: background-color .2s, border-color .2s, color .2s;
}
button:hover { color: var(--ds-text-primary); border-color: var(--ds-border-strong); background: var(--ds-active-bg); }
.suggestions { flex-wrap: wrap; gap: 10px; margin-top: 18px; }
.suggestions svg { color: var(--control-highlight); }
.suggestions button:nth-child(2) svg { color: var(--ds-brand); }
@keyframes twinkle { 50% { transform: scale(.5) rotate(45deg); opacity: .65; } }
@container (max-width: 1100px) {
  h1 { font-size: 38px; }
  .welcome p { font-size: 22px; }
}
@container (max-width: 850px) {
  .dialogue { left: 30%; width: 51%; }
  h1 { font-size: 34px; }
  .welcome { margin-bottom: 24px; }
  .welcome p { font-size: 19px; }
  .suggestions { gap: 6px; margin-top: 14px; }
  .suggestions button { padding-inline: 9px; font-size: 12px; }
}
@container (max-width: 620px) {
  .dialogue { width: 53%; left: 30%; }
  h1 { font-size: 28px; }
  .welcome p { font-size: 16px; }
  .suggestions { gap: 4px; }
  .suggestions button { padding-inline: 5px; }
}
@container (max-width: 460px) {
  .dialogue { width: 58%; left: 33%; }
  h1 { font-size: min(26px, 7cqw); }
  .welcome p { font-size: 14px; }
}
@container (max-height: 540px) {
  .welcome { margin-bottom: 18px; }
}
:global(.ds-page-animations-off .dialogue *) { animation: none !important; transition: none !important; }
@media (prefers-reduced-motion: reduce) {
  .dialogue * { animation: none !important; transition: none !important; }
}
</style>

