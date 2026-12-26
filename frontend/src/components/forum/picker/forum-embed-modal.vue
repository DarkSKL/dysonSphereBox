<script setup lang="ts">
import {Globe, ShieldCheck} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {ForumEmbedDraft} from '../../../types/forum'
import {validateForumEmbedUrl} from '../../../utils/forum/forum-markdown'
import {extractEmbedHostname, formatEmbedWidthModeLabel} from '../content/forum-block-meta'
import ForumResourcePickerShell from './forum-resource-picker-shell.vue'

// =============== 内联页面指令式配置面板 ===============
// 说明：沿用统一无壳层指令面板（ForumResourcePickerShell）与 _forum-resource-picker 表单原语，
//       用于新建或编辑主帖外链网页块：校验公网 HTTPS 网址、设置标题、宽度比例模式与展开高度。
// 交互：实时反馈 URL 安全校验结果；提供高度预设（320/480/640/800 px）与自定义数字输入（240..1200 px）；底条展示默认收起态摘要。
// 边界：严格复用 validateForumEmbedUrl 阻断 HTTP、内网、localhost 与纯 IP 地址；绝不在弹窗内预加载目标网页。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly initialValue?: ForumEmbedDraft | null
  readonly editingSlot?: string
  readonly disabled?: boolean
}>(), {
  initialValue: null,
  editingSlot: '',
  disabled: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'confirm', draft: ForumEmbedDraft, editingSlot: string): void
}>()

const HEIGHT_PRESETS = [320, 480, 640, 800] as const

const urlInput = ref('')
const titleInput = ref('')
const widthMode = ref<ForumEmbedDraft['widthMode']>('full')
const heightInput = ref<number>(480)
const touchedUrl = ref(false)

const isEditing = computed(() => Boolean(props.editingSlot))

watch(() => props.show, (visible) => {
  if (!visible) return
  touchedUrl.value = false
  if (props.initialValue) {
    urlInput.value = props.initialValue.url || ''
    titleInput.value = props.initialValue.title || ''
    widthMode.value = props.initialValue.widthMode || 'full'
    heightInput.value = Number.isInteger(props.initialValue.height)
      ? Math.max(240, Math.min(1200, props.initialValue.height))
      : 480
  } else {
    urlInput.value = ''
    titleInput.value = ''
    widthMode.value = 'full'
    heightInput.value = 480
  }
})

const trimmedUrl = computed(() => urlInput.value.trim())
const isUrlValid = computed(() => Boolean(trimmedUrl.value) && validateForumEmbedUrl(trimmedUrl.value))
const resolvedHost = computed(() => (isUrlValid.value ? extractEmbedHostname(trimmedUrl.value) : ''))

const normalizedHeight = computed(() => {
  const n = Math.round(Number(heightInput.value))
  if (!Number.isFinite(n)) return 480
  return Math.max(240, Math.min(1200, n))
})

const previewTitle = computed(() => titleInput.value.trim() || resolvedHost.value || '未命名网页')
const canConfirm = computed(() => (
  !props.disabled
  && isUrlValid.value
  && Array.from(titleInput.value.trim()).length <= 120
  && Number.isInteger(normalizedHeight.value)
  && normalizedHeight.value >= 240
  && normalizedHeight.value <= 1200
))

function handleConfirm(): void {
  touchedUrl.value = true
  if (!canConfirm.value) return
  emit('confirm', {
    url: trimmedUrl.value,
    title: titleInput.value.trim(),
    widthMode: widthMode.value,
    height: normalizedHeight.value,
  }, props.editingSlot)
  emit('update:show', false)
}
</script>

<template>
  <!-- ~ 内联页面指令式配置面板 -->
  <!-- * 说明：采用单一 1px 外框与扁平表单行，配置公网 HTTPS 网址、标题、宽度模式与展开高度 -->
  <!-- * 交互：实时显示安全校验状态与默认收起态检视摘要，回车快捷提交 -->
  <!-- * 依赖：ForumResourcePickerShell 与 validateForumEmbedUrl -->
  <!-- * 边界：非公网 HTTPS 网址时阻止提交并明确提示原因 -->
  <ForumResourcePickerShell
    :show="show"
    :title="isEditing ? '编辑内联页面' : '插入内联页面'"
    size="standard"
    @update:show="emit('update:show', $event)"
  >
    <template #icon>
      <Globe :size="15" :stroke-width="1.9" />
    </template>

    <div class="rp-form-pane embed-pane">
      <div class="rp-field">
        <div class="rp-field-head">
          <label class="rp-field-label" for="forum-embed-url-input">公网 HTTPS 网址</label>
          <span class="rp-field-meta">必填 · 仅支持公网域名</span>
        </div>
        <n-input
          id="forum-embed-url-input"
          v-model:value="urlInput"
          size="small"
          class="type-mono"
          placeholder="https://wiki.biligame.com/dsp/首页"
          clearable
          :disabled="disabled"
          :status="(touchedUrl || trimmedUrl) && !isUrlValid ? 'error' : undefined"
          @blur="touchedUrl = true"
          @keyup.enter="handleConfirm"
        />
        <div
          class="rp-inline-status"
          :class="isUrlValid ? 'is-valid' : ((touchedUrl || trimmedUrl) ? 'is-error' : '')"
          role="status"
        >
          <template v-if="isUrlValid">
            <span>安全校验通过 · 来源域名：</span>
            <strong class="type-mono">{{ resolvedHost }}</strong>
          </template>
          <template v-else-if="trimmedUrl">
            不支持该地址：须使用公网 https:// 域名，禁止 HTTP、localhost、内网后缀（.local/.lan）或纯 IP 地址。
          </template>
          <template v-else>
            仅允许公网 https:// 网页，不支持内网、本地、纯 IP 或 HTTP 地址。
          </template>
        </div>
      </div>

      <div class="rp-field">
        <div class="rp-field-head">
          <label class="rp-field-label" for="forum-embed-title-input">显示标题（可选）</label>
          <span class="rp-field-meta">留空默认显示来源域名 · {{ Array.from(titleInput).length }}/120</span>
        </div>
        <n-input
          id="forum-embed-title-input"
          v-model:value="titleInput"
          size="small"
          placeholder="例如：戴森球量化计算器 / 戴森球 Wiki"
          :maxlength="120"
          clearable
          :disabled="disabled"
        />
      </div>

      <div class="embed-layout-row">
        <div class="rp-field">
          <div class="rp-field-head">
            <span class="rp-field-label">展开宽度与比例</span>
          </div>
          <n-radio-group v-model:value="widthMode" size="small" :disabled="disabled">
            <n-radio-button value="full">铺满正文</n-radio-button>
            <n-radio-button value="compact">居中紧凑 75%</n-radio-button>
            <n-radio-button value="ratio16x9">16:9 比例</n-radio-button>
          </n-radio-group>
        </div>

        <div class="rp-field">
          <div class="rp-field-head">
            <span class="rp-field-label">展开高度（px）</span>
            <span class="rp-field-meta">
              {{ widthMode === 'ratio16x9' ? '16:9 模式下作参考高度' : '240–1200 px' }}
            </span>
          </div>
          <div class="height-controls">
            <div class="height-presets" role="group" aria-label="高度预设">
              <button
                v-for="preset in HEIGHT_PRESETS"
                :key="preset"
                type="button"
                class="preset-btn type-mono"
                :class="{'is-active': normalizedHeight === preset}"
                :disabled="disabled"
                @click="heightInput = preset"
              >
                {{ preset }}
              </button>
            </div>
            <n-input-number
              v-model:value="heightInput"
              size="small"
              class="height-input type-mono"
              :min="240"
              :max="1200"
              :step="40"
              :precision="0"
              :disabled="disabled"
              aria-label="自定义高度像素"
            >
              <template #suffix>px</template>
            </n-input-number>
          </div>
        </div>
      </div>
    </div>

    <template #inspector>
      <div class="rp-inspector">
        <div class="rp-inspector-main">
          <ShieldCheck :size="13.5" class="inspector-safe-icon" aria-hidden="true" />
          <span class="rp-inspector-title">{{ previewTitle }}</span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted type-mono">{{ resolvedHost || 'example.com' }}</span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted">{{ formatEmbedWidthModeLabel(widthMode) }}</span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted type-mono">{{ widthMode === 'ratio16x9' ? '16:9' : `${normalizedHeight}px` }}</span>
        </div>
      </div>
    </template>

    <template #footer-hint>
      <span class="rp-inspector-muted">默认收起为安全预览条，读者点击后在强沙箱中加载</span>
    </template>

    <template #footer-right>
      <n-button size="small" secondary :disabled="disabled" @click="emit('update:show', false)">取消</n-button>
      <n-button size="small" type="primary" :disabled="!canConfirm" @click="handleConfirm">
        {{ isEditing ? '保存配置' : '插入到正文' }}
      </n-button>
    </template>
  </ForumResourcePickerShell>
</template>

<style scoped lang="scss">
@use '../../../styles/forum-resource-picker';

.embed-pane {
  overflow-y: auto;
}

.embed-layout-row {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--ds-border-subtle);
}

.height-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.height-presets {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.preset-btn {
  height: 28px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: border-color 130ms ease, background-color 130ms ease, color 130ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.height-input {
  width: 118px;
}

.inspector-safe-icon {
  color: var(--ds-success);
  flex-shrink: 0;
}
</style>
