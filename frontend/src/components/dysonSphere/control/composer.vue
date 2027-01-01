<script setup lang="ts">
import {ArrowUp, ChevronDown, Cpu, LoaderCircle, Square} from '@lucide/vue'
import ModelPanel from './model-panel.vue'
import AccountQuotaPopover from './account-quota-popover.vue'
import {accountIsAuthenticated} from '../../../services/system/account'
import {accountProviderId, findAgentProvider} from '../../../services/agent-providers'
import {effortLabel} from '../../../composables/agent/model-effort'
import {computed, onActivated, onDeactivated, onMounted, reactive, ref, toRefs, watch} from 'vue'
import {preferences} from '../../../composables/useControlChat'
import {modelCatalogKey, useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {useAccountAIQuota} from '../../../composables/agent/useAccountAIQuota'
import {openSponsorModal} from '../../../composables/system/useSponsorModal'

// =============== 对话输入与模型选择 ===============
// 说明：主控与对话页共用同一输入栏；左下角承载模型选择、思考等级面板与账号 AI 额度弹层，右下角承载三态形变发送/停止键。
const props = defineProps<{busy: boolean; running?: boolean; initial: boolean; buffer?: {draft: string}}>()
const emit = defineEmits<{stop: []; focus: []; typing: []; send: [question: string]}>()
const {draft} = toRefs(props.buffer ?? reactive({draft: ''}))
const {active, profiles, switching, refreshActiveConnection} = useModelCatalog()
const {accountModels, isExhaustedQuota, findAccountModel, ensureAccountAIReady} = useAccountAIQuota()
const open = ref(false)
const builtin = computed(() => active.provider === accountProviderId)
const showExhaustedHint = computed(() => builtin.value && isExhaustedQuota.value)
const profile = computed(() => profiles.value.find(p => modelCatalogKey(p.provider, p.baseUrl) === modelCatalogKey(active.provider, active.provider === accountProviderId ? '' : active.baseUrl)))
const accountMeta = computed(() => builtin.value ? findAccountModel(active.model) : undefined)
const providerLabel = computed(() => profile.value?.label || findAgentProvider(active.provider).label)
const displayName = computed(() => accountMeta.value?.name || profile.value?.models?.find(m => m.id === active.model)?.label || active.model)
const level = computed(() => {
  if (builtin.value) {
    if (accountMeta.value) return effortLabel(active.accountEffort || profile.value?.efforts?.[active.model])
    if (active.accountEffort) return effortLabel(active.accountEffort)
    return accountModels.loaded && accountModels.models.length > 0 ? '' : 'Auto'
  }
  return effortLabel(profile.value?.efforts?.[active.model])
})
const sendVisualState = computed<'running' | 'busy' | 'ready' | 'idle'>(() => {
  if (props.running) return 'running'
  if (props.busy) return 'busy'
  return draft.value.trim() ? 'ready' : 'idle'
})

function submit(): void {
  const question = draft.value.trim()
  if (!question || props.busy) return
  emit('send', question)
  if (!props.buffer) draft.value = ''
}

function handleKey(event: KeyboardEvent): void {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return
  if (preferences.value.ctrlEnter && !event.ctrlKey && !event.metaKey) return
  event.preventDefault()
  if (!event.repeat) submit()
}

function syncAccountQuotaIfNeeded(): void {
  if (builtin.value && accountIsAuthenticated.value) {
    void ensureAccountAIReady(false)
  }
}

watch([builtin, accountIsAuthenticated], syncAccountQuotaIfNeeded)

onMounted(() => {
  void refreshActiveConnection()
  syncAccountQuotaIfNeeded()
})
onActivated(() => {
  void refreshActiveConnection()
  syncAccountQuotaIfNeeded()
})
onDeactivated(() => { open.value = false })
</script>

<template>
  <!-- ~ 对话输入栏 -->
  <!-- * 说明：克制磨砂平层卡片承载文字输入、模型切换和三态发送控制 -->
  <!-- * 交互：聚焦细边提亮、模型按钮箭头平滑旋转、发送键在空态/就绪/生成中顺滑形变 -->
  <!-- * 依赖：父级持有会话与提问进度，模型目录状态来自 useModelCatalog -->
  <!-- * 边界：中文输入法选词期间回车不提交，空白或忙碌态防重复触发 -->
  <form class="composer" @submit.prevent="submit">
    <n-input
      v-model:value="draft"
      type="textarea"
      :bordered="false"
      :placeholder="initial ? '想聊点什么？' : '继续对话…'"
      :input-props="{'aria-label': '对话内容', spellcheck: false}"
      :autosize="{minRows: 2, maxRows: 4}"
      @focus="emit('focus')"
      @input="emit('typing')"
      @keydown="handleKey"
    />

    <div class="composer-actions">
      <!-- ~ 模型选择：锚定左下角弹出本地模型目录与思考等级滑动条 -->
      <n-popover
        v-model:show="open"
        trigger="click"
        placement="top-start"
        :show-arrow="false"
        :style="{padding: 0}"
        @update:show="show => show && refreshActiveConnection()"
      >
        <template #trigger>
          <button
            type="button"
            class="model"
            aria-haspopup="dialog"
            :aria-expanded="open"
            :title="active.model ? [builtin ? '' : providerLabel, active.model, level].filter(Boolean).join(' / ') : '选择模型'"
          >
            <LoaderCircle v-if="switching" class="spin" :size="14" />
            <Cpu v-else :size="14" />
            <span v-if="active.model && !builtin" class="provider">{{ providerLabel }} /</span>
            <span class="model-name">{{ displayName || (active.loaded ? '选择模型' : '加载模型…') }}</span>
            <span v-if="level" class="level">{{ level }}</span>
            <ChevronDown class="chev" :class="{'is-open': open}" :size="13" />
          </button>
        </template>
        <ModelPanel v-if="open" @close="open = false" />
      </n-popover>

      <!-- ~ 账号 AI Token 额度环形指示器：仅在选中官方账号模型时展示，悬停展开额度与流水详情 -->
      <AccountQuotaPopover v-if="builtin" compact trigger="hover" show-switch-action @switch-model="open = true" />

      <button
        v-if="showExhaustedHint"
        type="button"
        class="assistant-label is-exhausted"
        title="额度耗尽，点击前往赞助"
        aria-label="额度耗尽，点击前往赞助"
        @click="openSponsorModal()"
      >
        <span class="assistant-label-text">额度耗尽，点击前往赞助</span>
      </button>
      <span v-else class="assistant-label">{{ preferences.assistant.trim() || 'AI 助手' }}</span>
      <span class="key-hint">{{ preferences.ctrlEnter ? 'Ctrl + Enter 发送' : 'Enter 发送' }}</span>

      <button
        v-if="running"
        type="button"
        class="send is-running"
        aria-label="停止生成"
        title="停止生成"
        @click="emit('stop')"
      >
        <Transition name="send-glyph" mode="out-in">
          <Square key="stop" :size="13" fill="currentColor" />
        </Transition>
      </button>
      <button
        v-else
        type="button"
        @click="submit"
        class="send"
        :class="`is-${sendVisualState}`"
        :disabled="!draft.trim() || busy"
        aria-label="发送"
        :title="preferences.ctrlEnter ? '发送（Ctrl + Enter）' : '发送（Enter）'"
      >
        <Transition name="send-glyph" mode="out-in">
          <LoaderCircle v-if="busy" key="busy" class="spin" :size="16" />
          <ArrowUp v-else key="go" :size="18" :stroke-width="2.3" />
        </Transition>
      </button>
    </div>
  </form>
</template>

<style scoped lang="scss" src="./composer-visual.scss"></style>
