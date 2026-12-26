<script setup lang="ts">
import {Check, Copy, Download, Link2, RotateCw, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref, shallowRef, watch} from 'vue'
import {useThemeMode} from '../../../composables/useThemeMode'
import type {MarketShare, ResourceDetail, ResourceSummary} from '../../../types/market'
import {shareCardCanvasToBlob} from '../../../utils/forum/forum-share-card'
import {formatErrorMessage} from '../../../utils/format'
import OrbitalLoader from '../../common/orbital-loader.vue'
import {
  loadCachedCoverUrl,
  renderMarketShareCard,
  type MarketShareTheme,
} from './market-helpers'

// =============== 资源分享与 Canvas 分享卡导出弹窗 ===============
// 说明：生成 8 位 Base62 公开短链与 2× 高清自绘 Canvas 分享海报（无外链、跟随昼夜主题），支持一键复制链接/短码、复制图片及保存 PNG 落盘。
// 边界：短链未就绪前禁用保存按钮；非桌面预览环境保存失败时优雅降级为浏览器下载。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly resource: ResourceDetail | ResourceSummary | null
  readonly share?: MarketShare
  readonly loadingShare?: boolean
  readonly savingCard?: boolean
  readonly getCoverUrl?: (item: ResourceSummary) => Promise<string>
}>(), {
  loadingShare: false,
  savingCard: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'request-share', resourceId: number): void
  (event: 'copy-share'): void
  (event: 'save-card', payload: {name: string; canvas: HTMLCanvasElement}): void
}>()

const message = useMessage()
const {isDarkMode} = useThemeMode()
const cardTheme = computed<MarketShareTheme>(() => (isDarkMode.value ? 'cosmos' : 'paper'))

const canvasHostRef = ref<HTMLDivElement | null>(null)
const canvasRef = shallowRef<HTMLCanvasElement | null>(null)
const rendering = ref(false)
const renderError = ref('')
const copyingImage = ref(false)
const copiedMark = ref<'url' | 'code' | 'image' | null>(null)
let renderSeq = 0
let copiedTimer: number | undefined

function flashCopied(kind: 'url' | 'code' | 'image'): void {
  window.clearTimeout(copiedTimer)
  copiedMark.value = kind
  copiedTimer = window.setTimeout(() => { copiedMark.value = null }, 1800)
}

function buildFileName(): string {
  const res = props.resource
  const cleanTitle = (res?.title || '').trim().slice(0, 26).replace(/[<>:"/\\|?*\s]+/g, '-').replace(/^-+|-+$/g, '')
  return cleanTitle ? `DSBOX-资源-${res?.id ?? 0}-${cleanTitle}.png` : `DSBOX-资源分享-${res?.id ?? 'card'}.png`
}

async function rebuildCard(): Promise<void> {
  const res = props.resource
  if (!props.show || !res) return
  const seq = ++renderSeq
  rendering.value = true
  renderError.value = ''
  try {
    const coverDataUrl = res.hasCover && props.getCoverUrl
      ? await loadCachedCoverUrl(res, props.getCoverUrl)
      : ''
    if (seq !== renderSeq || !props.show) return
    const canvas = await renderMarketShareCard(
      {
        resource: res,
        coverDataUrl: coverDataUrl || undefined,
        shareUrl: props.share?.shareUrl,
        shareCode: props.share?.shareCode,
      },
      cardTheme.value,
    )
    if (seq !== renderSeq || !props.show) return
    canvasRef.value = canvas
  } catch (err) {
    if (seq !== renderSeq) return
    canvasRef.value = null
    renderError.value = formatErrorMessage(err)
  } finally {
    if (seq === renderSeq) rendering.value = false
  }
}

watch(
  [canvasHostRef, canvasRef],
  ([host, canvas]) => {
    if (!host) return
    if (!canvas) {
      host.replaceChildren()
      return
    }
    canvas.className = 'market-share-canvas'
    if (host.firstChild !== canvas) {
      host.replaceChildren(canvas)
    }
  },
  {flush: 'post'},
)

watch(
  () => [props.show, props.resource?.id] as const,
  ([open, id]) => {
    if (!open || !id) {
      canvasRef.value = null
      renderError.value = ''
      return
    }
    if (!props.share) {
      emit('request-share', id)
    }
    void rebuildCard()
  },
)

watch(
  () => [props.share?.shareUrl, props.share?.shareCode, props.resource?.author?.avatar, cardTheme.value] as const,
  () => {
    if (props.show && props.resource) {
      void rebuildCard()
    }
  },
)

async function copyShortCode(): Promise<void> {
  const code = props.share?.shareCode
  if (!code) return
  try {
    await navigator.clipboard.writeText(code)
    flashCopied('code')
    message.success(`已复制短码 ${code}`)
  } catch {
    message.error('复制短码失败')
  }
}

function handleCopyUrl(): void {
  if (!props.share) return
  emit('copy-share')
  flashCopied('url')
  message.success('已复制资源分享链接')
}

async function handleCopyImage(): Promise<void> {
  const canvas = canvasRef.value
  if (!canvas || !props.share || copyingImage.value) return
  copyingImage.value = true
  try {
    if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) {
      throw new Error('当前环境不支持直接复制图片，请点击「保存分享卡片图片」')
    }
    const blob = await shareCardCanvasToBlob(canvas)
    await navigator.clipboard.write([new ClipboardItem({'image/png': blob})])
    flashCopied('image')
    message.success('分享卡片已复制到剪贴板')
  } catch (err) {
    message.error(formatErrorMessage(err))
  } finally {
    copyingImage.value = false
  }
}

function handleSaveCard(): void {
  const canvas = canvasRef.value
  if (!canvas || !props.share || props.savingCard) return
  emit('save-card', {name: buildFileName(), canvas})
}
</script>

<template>
  <!-- ~ 资源分享与卡片导出弹窗 -->
  <!-- * 说明：展示 2× 高清 Canvas 资源分享卡片、官网短链与 8 位分享短码 -->
  <!-- * 交互：可一键保存 PNG 分享卡片、复制图片到剪贴板、复制官网分享链接或 8 位短码 -->
  <!-- * 依赖：依赖 useResourceMarket 的 share、createShare、copyShare 与 saveShareCardImage -->
  <!-- * 边界：仅公开可见资源可签发短链；主题自动跟随应用昼夜模式 -->
  <n-modal :show="show" @update:show="emit('update:show', $event)">
    <n-card
      class="market-share-modal"
      :bordered="false"
      role="dialog"
      aria-modal="true"
      title="分享资源"
      :header-style="{padding: '14px 18px 0'}"
      :content-style="{padding: '14px 18px 18px'}"
    >
      <template #header-extra>
        <n-button quaternary circle size="small" title="关闭" @click="emit('update:show', false)">
          <template #icon><X :size="16" :stroke-width="1.8" /></template>
        </n-button>
      </template>

      <div class="share-body">
        <div class="share-stage">
          <div v-if="renderError" class="share-stage-state is-error">
            <p>{{ renderError }}</p>
            <n-button size="small" secondary @click="rebuildCard">
              <template #icon><RotateCw :size="13" /></template>
              重新绘制卡片
            </n-button>
          </div>
          <div v-else-if="!canvasRef" class="share-stage-state">
            <OrbitalLoader size="sm" label="正在绘制分享卡片…" />
          </div>
          <div v-else ref="canvasHostRef" class="share-canvas-host" role="img" :aria-label="`${resource?.title || '资源'} 分享卡片`" />
        </div>

        <div class="share-card-actions">
          <n-button
            type="primary"
            class="flex-1"
            :loading="savingCard"
            :disabled="!canvasRef || !share || rendering || loadingShare"
            @click="handleSaveCard"
          >
            <template #icon><Download :size="14" :stroke-width="1.9" /></template>
            保存分享卡片图片
          </n-button>
          <n-button
            secondary
            class="flex-1"
            :loading="copyingImage"
            :disabled="!canvasRef || !share || rendering || loadingShare"
            @click="handleCopyImage"
          >
            <template #icon>
              <Check v-if="copiedMark === 'image'" :size="14" />
              <Copy v-else :size="14" />
            </template>
            {{ copiedMark === 'image' ? '已复制图片' : '复制图片' }}
          </n-button>
        </div>

        <div class="share-link-box">
          <div class="share-link-row">
            <Link2 :size="14" class="share-link-icon" aria-hidden="true" />
            <span v-if="share?.shareUrl" class="share-link-url type-mono" :title="share.shareUrl">
              {{ share.shareUrl }}
            </span>
            <span v-else class="share-link-pending">正在获取分享短链…</span>
            <button
              type="button"
              class="share-inline-btn"
              :disabled="!share"
              @click="handleCopyUrl"
            >
              <Check v-if="copiedMark === 'url'" :size="12" />
              <Copy v-else :size="12" />
              <span>{{ copiedMark === 'url' ? '已复制' : '复制链接' }}</span>
            </button>
          </div>

          <div class="share-code-row">
            <span class="share-code-label">8 位分享短码</span>
            <code class="share-code-val type-mono">{{ share?.shareCode || '--------' }}</code>
            <button
              type="button"
              class="share-inline-btn"
              :disabled="!share?.shareCode"
              @click="copyShortCode"
            >
              <Check v-if="copiedMark === 'code'" :size="12" />
              <Copy v-else :size="12" />
              <span>{{ copiedMark === 'code' ? '已复制' : '复制短码' }}</span>
            </button>
          </div>
          <p class="share-footnote">
            访客可通过官网链接预览封面、参数与评价，在戴森球盒子内粘贴短码或打开深链即可一键直达。
          </p>
        </div>
      </div>
    </n-card>
  </n-modal>
</template>

<style scoped lang="scss">
.market-share-modal {
  width: min(92vw, 456px);
}

.share-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.share-stage {
  display: flex;
  justify-content: center;
  align-items: flex-start;
  max-height: min(56vh, 490px);
  overflow-y: auto;
  scrollbar-width: none;
  -ms-overflow-style: none;
  padding: 12px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);

  &::-webkit-scrollbar {
    display: none;
    width: 0;
    height: 0;
  }
}

.share-stage-state {
  display: flex;
  min-height: 220px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--ds-text-muted);
  font-size: 12.5px;

  &.is-error {
    color: var(--ds-error);
  }
}

.share-canvas-host {
  width: 100%;
  max-width: 390px;

  :deep(.market-share-canvas) {
    display: block;
    width: 100%;
    height: auto;
    border-radius: 8px;
    box-shadow: 0 10px 26px rgb(0 0 0 / 0.18);
  }
}

.share-card-actions {
  display: flex;
  gap: 8px;
}

.share-link-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.share-link-row,
.share-code-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.share-link-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.share-link-url,
.share-link-pending {
  min-width: 0;
  flex: 1;
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
}

.share-link-pending {
  color: var(--ds-text-muted);
}

.share-code-label {
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.share-code-val {
  flex: 1;
  color: var(--ds-brand);
  font-size: 13px;
  font-weight: 700;
  letter-spacing: 0.06em;
}

.share-inline-btn {
  display: inline-flex;
  height: 24px;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    color: var(--ds-text-primary);
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.45;
  }
}

.share-footnote {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.55;
}
</style>
