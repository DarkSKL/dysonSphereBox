<script setup lang="ts">
import {Check, LoaderCircle, CircleAlert} from '@lucide/vue'
import {computed} from 'vue'
import {usePreloadedAvatar} from '../../../composables/usePreloadedAvatar'
import {useThemeMode} from '../../../composables/useThemeMode'
import {accountIsAuthenticated, accountUser, resolveAvatarUrl} from '../../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {createRenderer} from '../../../pet/renderer/renderer'
import {Timeline} from '../../../pet/renderer/timeline'
import {useChatView} from '../../../composables/useControlChat'
import {examples} from './examples'

// =============== 演示消息 ===============
// 说明：仅最后一轮显示等待状态，滚动位置由外层会话页管理。
defineProps<{waiting: boolean; partial: string | null}>()
const {preferences, turns} = useChatView()

// =============== 会话头像 ===============
// 说明：用户头像沿用侧栏的预加载及默认图。历史回复共享一张当前主题下的小球静帧。
// 空白页也保留同一个末轮节点，首次发送时小球无需脱离停靠点。
const rows = computed(() => turns.value.length ? turns.value : [null])
const source = computed(() => accountIsAuthenticated.value && accountUser.value?.headerImg
  ? resolveAvatarUrl(accountUser.value.headerImg, serverEffectiveAddress.value, serverAddressReady.value)
  : '')
const {displayedUrl, handleRenderError} = usePreloadedAvatar(source, {identity: () => accountUser.value?.ID})
const {themeMode} = useThemeMode()
const orbAvatar = computed(() => {
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 96
  createRenderer(canvas, false)(new Timeline(false).frame(true), {
    theme: themeMode.value, shape: 'auto', outline: false, excitation: 0, backingScale: 1,
  })
  return canvas.toDataURL()
})
</script>

<template>
  <!-- ~ 对话轮次 -->
  <!-- * 说明：按顺序呈现用户问题和模拟回答 -->
  <!-- * 交互：等待结束后显示固定示例 -->
  <!-- * 依赖：共享会话与父级等待状态 -->
  <!-- * 边界：纯文本展示，不执行工具 -->
  <!-- * 依赖：最新一轮使用固定键，追加消息时保留插槽中的唯一交互小球 -->
  <article v-for="(turn, i) in rows" :key="i === rows.length - 1 ? 'latest' : i">
    <div v-if="turn" class="user-row">
      <p class="question">{{ turn.question }}</p>
      <img class="user-avatar" :src="displayedUrl" alt="我" @error="handleRenderError" />
    </div>
    <div class="assistant-row" :class="{empty: !turn}" :aria-label="turn ? 'AI 回复' : '新对话'">
      <slot v-if="i === rows.length - 1" />
      <img v-else class="size-10 shrink-0" :src="orbAvatar" alt="AI" />
      <p v-if="!turn">工程师，想聊点什么？</p>
      <div v-else-if="waiting && i === rows.length - 1" class="tool-log">
        <LoaderCircle class="spinner" :size="14" />{{ turn.tool ? `模拟调用 · ${examples[turn.tool].label}…` : '正在思考…' }}
      </div>
      <div v-else class="answer">
        <div v-if="turn.tool === 'failure'" class="tool-log failed">
          <CircleAlert :size="14" />模拟调用失败 · 蓝图解析
        </div>
        <div v-else-if="turn.tool && preferences.toolLog" class="tool-log">
          <Check :size="14" />模拟调用 · {{ examples[turn.tool].label }}
        </div>
        <p>{{ i === rows.length - 1 ? partial ?? turn.reply : turn.reply }}</p>
      </div>
    </div>
  </article>
</template>

<style scoped lang="scss">
.tool-log { display: flex; align-items: center; }
.user-row, .assistant-row { display: flex; align-items: flex-start; gap: 10px; }
.assistant-row.empty {
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 48cqh;
  color: var(--ds-text-secondary);
  font-size: 16px;
}
.empty :deep(.orb) { width: 76px; height: 76px; }
.user-row { justify-content: flex-end; margin-bottom: 20px; }
.user-avatar {
  flex: none;
  width: 34px;
  height: 34px;
  margin-top: 4px;
  object-fit: cover;
  border-radius: 50%;
  border: 1px solid var(--ds-border-subtle);
}
.assistant-row > .tool-log, .answer { min-width: 0; padding-top: 7px; }
article + article { margin-top: 28px; }
p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.question {
  width: fit-content;
  max-width: 80%;
  min-width: 0;
  padding: 7px 15px;
  border: 1px solid var(--ds-border-default);
  border-radius: 16px 4px 16px 16px;
  background: var(--ds-active-bg);
}
article:last-child .answer { animation: reply-in .4s ease-out both; }

.tool-log { gap: 6px; margin-bottom: 8px; color: var(--ds-text-secondary); font-size: 13px; }
.tool-log > svg { color: var(--ds-success); }
.tool-log.failed, .tool-log.failed > svg { color: var(--ds-error); }
.tool-log .spinner { color: var(--ds-brand); animation: spin .9s linear infinite; }
@keyframes spin { to { transform: rotate(1turn); } }
@keyframes reply-in { from { opacity: 0; transform: translateY(6px); } }
:global(.ds-page-animations-off .messages *) { animation: none !important; }
@media (prefers-reduced-motion: reduce) {
  article .assistant-row * { animation: none !important; }
}
</style>
