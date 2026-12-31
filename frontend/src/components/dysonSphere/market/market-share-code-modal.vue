<script setup lang="ts">
import {Link2, X} from '@lucide/vue'
import {ref, watch} from 'vue'

// =============== 粘贴分享码 / 分享链接直达弹窗 ===============
// 说明：接收 8 位分享短码、官网资源分享链接或 dsbox://market/share/<code> 深链，提交后由全局深链处理器解析并直达对应资源详情。
// 边界：支持未登录游客直接解析公开短码；格式无效时由深链处理器给出可读错误提示。

const props = defineProps<{
  readonly show: boolean
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'open-share', text: string): void
}>()

const inputText = ref('')

watch(() => props.show, (open) => {
  if (open) inputText.value = ''
})

function handleOpen(): void {
  const cleaned = inputText.value.trim()
  if (!cleaned) return
  emit('open-share', cleaned)
  emit('update:show', false)
}
</script>

<template>
  <!-- ~ 分享码直达弹窗 -->
  <!-- * 说明：输入 8 位短码或完整分享链接快速打开资源详情 -->
  <!-- * 交互：按回车或点击前往即可解析并跳转（模组跳社区模组，其余跳资源市场） -->
  <!-- * 依赖：依赖 useResourceMarket.openShare（requestMarketShare） -->
  <!-- * 边界：空输入禁用提交 -->
  <n-modal :show="show" @update:show="emit('update:show', $event)">
    <n-card
      class="market-code-modal"
      :bordered="false"
      role="dialog"
      aria-modal="true"
      title="打开资源分享码"
    >
      <template #header-extra>
        <n-button quaternary circle size="small" title="关闭" @click="emit('update:show', false)">
          <template #icon><X :size="16" :stroke-width="1.8" /></template>
        </n-button>
      </template>

      <div class="code-modal-body">
        <p class="code-modal-desc">
          粘贴 8 位资源分享短码、官网链接或 <code class="type-mono">dsbox://market/share/...</code> 链接即可一键直达。
        </p>
        <n-input
          v-model:value="inputText"
          class="type-mono"
          size="small"
          clearable
          placeholder="例如：Ab3K9mPx 或 https://.../resource/author/Ab3K9mPx"
          :input-props="{spellcheck: false, autocomplete: 'off'}"
          @keyup.enter="handleOpen"
        >
          <template #prefix><Link2 :size="14" :stroke-width="1.8" /></template>
        </n-input>
      </div>

      <template #footer>
        <div class="code-modal-footer">
          <n-button size="small" secondary @click="emit('update:show', false)">取消</n-button>
          <n-button size="small" type="primary" :disabled="!inputText.trim()" @click="handleOpen">
            前往资源
          </n-button>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>

<style scoped lang="scss">
.market-code-modal {
  width: min(92vw, 460px);
}

.code-modal-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.code-modal-desc {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.6;
}

.code-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
