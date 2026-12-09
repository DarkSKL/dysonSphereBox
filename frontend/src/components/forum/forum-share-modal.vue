<script setup lang="ts">
import {Check, Copy, Download, FileText, Link2, RotateCw} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, onDeactivated, ref, shallowRef, watch} from 'vue'

import {useThemeMode} from '../../composables/useThemeMode'
import {accountSessionKey, defaultAvatarUrl, resolveAvatarUrl} from '../../pages/services/account'
import {serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'
import {
  buildForumMediaUrl,
  copyForumShareText,
  ForumError,
  saveForumShareCardImage,
} from '../../services/forum'
import {useForumPostShare} from '../../services/forum-repository'
import type {ForumPostDetail} from '../../types/forum'
import {
  extractShareCardExcerpt,
  renderForumShareCard,
  shareCardCanvasToBase64,
  shareCardCanvasToBlob,
  type RenderedShareCard,
  type ShareCardTheme,
} from '../../utils/forum-share-card'
import {formatErrorMessage} from '../../utils/format'

// =============== 帖子分享卡片弹窗 ===============
// 说明：先向服务端获取规范短链，再在本地以 2× 高清 Canvas 渲染编辑分享卡片（含封面/报头、元信息、摘录与二维码）。
// 交互：卡片风格自动跟随应用整体日夜主题，支持一键复制图片、一键保存 PNG 图片，以及底部短链与文案一键复制。
// 边界：关闭弹窗、切换账号或失活时清理当前回执与定时器；非桌面环境保存自动回退为浏览器下载。

const props = defineProps<{
  readonly show: boolean
  readonly post: ForumPostDetail | null
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
}>()

const message = useMessage()
const {isDarkMode} = useThemeMode()
const {data: share, error, isPending: loadingShare, mutate, reset} = useForumPostShare()

const cardTheme = computed<ShareCardTheme>(() => (isDarkMode.value ? 'cosmos' : 'paper'))
const renderingCard = ref(false)
const renderError = ref('')
const renderedCard = shallowRef<RenderedShareCard | null>(null)

const copyingImage = ref(false)
const savingImage = ref(false)
const copyingTextKind = ref<'url' | 'text' | null>(null)
const copiedMark = ref<'image' | 'url' | 'text' | null>(null)

let renderSeq = 0
let copiedTimer: number | undefined

const modalVisible = computed({
  get: () => props.show,
  set: (value: boolean) => emit('update:show', value),
})

// =============== 帖子展示信息提取 ===============
const formattedCreatedDate = computed(() => {
  const raw = props.post?.createdAt
  if (!raw) return ''
  const date = new Date(raw)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return ''
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}/${month}/${day}`
})

const resourceLabels = computed<string[]>(() => {
  const post = props.post
  if (!post) return []
  const kinds = new Set<string>()
  for (const kind of post.resourceTypes ?? []) kinds.add(kind)
  for (const res of post.resources ?? []) {
    if (res.type && res.type !== 'image') kinds.add(res.type)
  }
  const ordered: Array<[string, string]> = [
    ['blueprint', '含蓝图'],
    ['save', '含存档'],
    ['mod', '含模组'],
    ['video', '含视频'],
  ]
  return ordered.filter(([key]) => kinds.has(key)).map(([, label]) => label)
})

const resolvedAuthorAvatar = computed(() => {
  const raw = props.post?.authorAvatar
  if (!raw) return defaultAvatarUrl
  return resolveAvatarUrl(raw, serverEffectiveAddress.value, serverAddressReady.value) || defaultAvatarUrl
})

const resolvedCoverUrl = computed(() => {
  const coverId = props.post?.coverResourceId ?? 0
  return coverId > 0 ? buildForumMediaUrl(coverId) : ''
})

// =============== 短链拉取与卡片渲染编排 ===============
function clearFeedbackTimers(): void {
  window.clearTimeout(copiedTimer)
  copiedTimer = undefined
  copiedMark.value = null
}

function flashCopied(kind: 'image' | 'url' | 'text'): void {
  clearFeedbackTimers()
  copiedMark.value = kind
  copiedTimer = window.setTimeout(() => {
    copiedMark.value = null
  }, 2000)
}

function resetModalState(): void {
  renderSeq += 1
  renderingCard.value = false
  renderError.value = ''
  renderedCard.value = null
  copyingImage.value = false
  savingImage.value = false
  copyingTextKind.value = null
  clearFeedbackTimers()
  reset()
}

function loadShare(): void {
  const postId = props.post?.id ?? 0
  if (!postId || loadingShare.value) return
  renderError.value = ''
  renderedCard.value = null
  mutate(postId)
}

async function rebuildShareCard(): Promise<void> {
  const post = props.post
  const shareData = share.value
  if (!props.show || !post || !shareData) return

  const seq = ++renderSeq
  renderingCard.value = true
  renderError.value = ''
  try {
    const title = (post.title || shareData.title || '').trim() || '社区帖子'
    const excerpt = extractShareCardExcerpt(post.body || '', post.excerpt || '', title)
    const result = await renderForumShareCard(
      {
        postId: post.id,
        title,
        categoryName: post.category?.name || shareData.categoryName || '社区讨论',
        categoryCode: post.category?.code,
        isFeatured: Boolean(post.isFeatured),
        authorName: post.authorName || '社区成员',
        authorTitle: post.authorTitle?.name || '',
        authorAvatarUrl: resolvedAuthorAvatar.value,
        createdAtText: formattedCreatedDate.value,
        excerpt,
        replyCount: post.replyCount ?? 0,
        resourceLabels: resourceLabels.value,
        coverUrl: resolvedCoverUrl.value || undefined,
        shareUrl: shareData.shareUrl,
        shareCode: shareData.shareCode,
      },
      cardTheme.value,
    )
    if (seq !== renderSeq || !props.show) return
    renderedCard.value = result
  } catch (err) {
    if (seq !== renderSeq) return
    renderedCard.value = null
    renderError.value = formatErrorMessage(err)
  } finally {
    if (seq === renderSeq) {
      renderingCard.value = false
    }
  }
}

watch(
  () => props.show,
  (shown) => {
    if (shown) {
      loadShare()
    } else {
      resetModalState()
    }
  },
)

watch(
  () => [share.value?.shareUrl, share.value?.shareCode, cardTheme.value, props.post?.id] as const,
  ([url]) => {
    if (props.show && url) {
      void rebuildShareCard()
    }
  },
)

watch(accountSessionKey, () => {
  if (props.show) modalVisible.value = false
})

onDeactivated(() => {
  if (props.show) modalVisible.value = false
})

onBeforeUnmount(() => {
  clearFeedbackTimers()
})

// =============== 导出与复制动作 ===============
function buildDefaultFileName(): string {
  const id = props.post?.id ?? 0
  const rawTitle = (props.post?.title || share.value?.title || '').trim().slice(0, 28)
  const cleanTitle = rawTitle.replace(/[<>:"/\\|?*\s]+/g, '-').replace(/^-+|-+$/g, '')
  return cleanTitle ? `DSBOX-${id}-${cleanTitle}.png` : `DSBOX-帖子分享-${id || 'card'}.png`
}

function triggerBrowserDownload(blob: Blob, fileName: string): void {
  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = fileName
  anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1500)
}

/** 一键将高清分享卡片写入系统图片剪贴板。 */
async function handleCopyImage(): Promise<void> {
  const current = renderedCard.value
  if (!current || copyingImage.value || savingImage.value) return
  copyingImage.value = true
  try {
    if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) {
      throw new Error('当前环境不支持直接复制图片，请点击「保存图片」导出文件')
    }
    const blob = await shareCardCanvasToBlob(current.canvas)
    await navigator.clipboard.write([new ClipboardItem({'image/png': blob})])
    flashCopied('image')
    message.success('分享卡片已复制到剪贴板')
  } catch (err) {
    message.error(formatErrorMessage(err))
  } finally {
    copyingImage.value = false
  }
}

/** 打开原生保存对话框导出 PNG 分享卡片，非桌面预览环境自动回退浏览器下载。 */
async function handleSaveImage(): Promise<void> {
  const current = renderedCard.value
  if (!current || savingImage.value || copyingImage.value) return
  savingImage.value = true
  const fileName = buildDefaultFileName()
  try {
    const base64 = shareCardCanvasToBase64(current.canvas)
    try {
      const savedPath = await saveForumShareCardImage(fileName, base64)
      if (!savedPath) return
      message.success('分享卡片图片已保存')
    } catch (err) {
      const canFallbackBrowser =
        err instanceof ForumError
        && (err.reason === 'bridgeUnsupported' || err.message.includes('桌面运行上下文'))
      if (!canFallbackBrowser) throw err
      const blob = await shareCardCanvasToBlob(current.canvas)
      triggerBrowserDownload(blob, fileName)
      message.success('已开始下载分享卡片图片')
    }
  } catch (err) {
    message.error(formatErrorMessage(err))
  } finally {
    savingImage.value = false
  }
}

/** 一键复制规范短链或含标题分享文案。 */
async function handleCopyLink(kind: 'url' | 'text'): Promise<void> {
  const currentShare = share.value
  if (!currentShare || copyingTextKind.value) return
  copyingTextKind.value = kind
  try {
    await copyForumShareText(kind === 'url' ? currentShare.shareUrl : currentShare.copyText)
    flashCopied(kind)
    message.success(kind === 'url' ? '已复制分享短链' : '已复制标题和短链')
  } catch (err) {
    message.error(formatErrorMessage(err))
  } finally {
    copyingTextKind.value = null
  }
}
</script>

<template>
  <!-- ~ 帖子分享卡片弹窗 -->
  <!-- * 说明：展示编辑风分享卡片预览（自动跟随整体日夜主题）、一键复制/保存图片以及底部短链一键复制 -->
  <!-- * 交互：打开即拉取规范短链并绘制 2× 高清 PNG；复制/保存均提供即时状态反馈与错误提示 -->
  <!-- * 依赖：useForumPostShare、renderForumShareCard、saveForumShareCardImage、copyForumShareText -->
  <!-- * 边界：公开可见帖子方可触发；网络或渲染失败提供显式重试，不阻塞短链复制 -->
  <n-modal
    v-model:show="modalVisible"
    preset="card"
    title="分享帖子"
    :bordered="false"
    class="forum-share-modal"
    style="width: min(92vw, 452px);"
    :content-style="{padding: '12px 18px 18px'}"
    :header-style="{padding: '14px 18px 10px'}"
  >
    <div class="share-modal-body">
      <!-- 错误重试态 -->
      <div v-if="error" class="share-state-box is-error" role="alert">
        <p class="share-state-text">{{ formatErrorMessage(error) }}</p>
        <n-button size="small" secondary @click="loadShare">
          <template #icon><RotateCw :size="13" /></template>
          重新获取分享链接
        </n-button>
      </div>

      <template v-else>
        <!-- ~ 海报卡片预览舞台 -->
        <div class="share-poster-stage">
          <div
            v-if="loadingShare || (!renderedCard && !renderError)"
            class="poster-skeleton"
            role="status"
            aria-label="正在生成分享卡片"
          >
            <span class="ds-skel ds-skel-soft" style="width: 100%; height: 112px; border-radius: 4px;" />
            <span class="ds-skel ds-skel-strong" style="width: 78%; height: 22px;" />
            <span class="ds-skel" style="width: 48%; height: 14px;" />
            <span class="ds-skel ds-skel-soft" style="width: 100%; height: 42px;" />
            <div class="poster-skel-foot">
              <div class="poster-skel-foot-text">
                <span class="ds-skel" style="width: 110px; height: 14px;" />
                <span class="ds-skel ds-skel-soft" style="width: 152px; height: 12px;" />
              </div>
              <span class="ds-skel ds-skel-soft" style="width: 72px; height: 72px; border-radius: 4px;" />
            </div>
          </div>

          <div v-else-if="renderError" class="share-state-box is-error" role="alert">
            <p class="share-state-text">{{ renderError }}</p>
            <n-button size="small" secondary @click="rebuildShareCard">
              <template #icon><RotateCw :size="13" /></template>
              重新生成卡片
            </n-button>
          </div>

          <div v-else-if="renderedCard" class="poster-frame" :class="{'is-updating': renderingCard}">
            <img
              class="poster-preview-img"
              :src="renderedCard.previewUrl"
              :width="renderedCard.width"
              :height="renderedCard.height"
              :alt="`${post?.title || '帖子'} 分享卡片预览`"
              draggable="false"
            />
          </div>
        </div>

        <!-- ~ 图片主操作栏：一键复制图片 / 保存图片 -->
        <div class="poster-action-row">
          <n-button
            type="primary"
            class="poster-action-btn"
            :loading="copyingImage"
            :disabled="!renderedCard || renderingCard || savingImage"
            @click="handleCopyImage"
          >
            <template #icon>
              <Check v-if="copiedMark === 'image'" :size="15" />
              <Copy v-else :size="15" />
            </template>
            {{ copiedMark === 'image' ? '已复制图片' : '复制图片' }}
          </n-button>

          <n-button
            secondary
            class="poster-action-btn"
            :loading="savingImage"
            :disabled="!renderedCard || renderingCard || copyingImage"
            @click="handleSaveImage"
          >
            <template #icon><Download :size="15" /></template>
            保存图片
          </n-button>
        </div>

        <!-- ~ 底部短链一键复制栏 -->
        <div v-if="share" class="shortlink-section">
          <div class="shortlink-bar">
            <Link2 :size="14" class="shortlink-icon" aria-hidden="true" />
            <span class="shortlink-url type-mono" :title="share.shareUrl">{{ share.shareUrl }}</span>
            <button
              type="button"
              class="shortlink-copy-btn"
              :class="{'is-copied': copiedMark === 'url'}"
              :disabled="Boolean(copyingTextKind)"
              @click="handleCopyLink('url')"
            >
              <Check v-if="copiedMark === 'url'" :size="13" aria-hidden="true" />
              <Copy v-else :size="13" aria-hidden="true" />
              <span>{{ copiedMark === 'url' ? '已复制' : '复制短链' }}</span>
            </button>
          </div>

          <div class="shortlink-foot">
            <span class="shortlink-note">访客可阅读正文与配图，蓝图与附件需在盒子内打开</span>
            <button
              type="button"
              class="copy-full-btn"
              :disabled="Boolean(copyingTextKind)"
              @click="handleCopyLink('text')"
            >
              <Check v-if="copiedMark === 'text'" :size="12" aria-hidden="true" />
              <FileText v-else :size="12" aria-hidden="true" />
              <span>{{ copiedMark === 'text' ? '已复制文案' : '复制标题和短链' }}</span>
            </button>
          </div>
        </div>
      </template>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.share-modal-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.share-state-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 220px;
  padding: 20px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  text-align: center;

  &.is-error .share-state-text {
    color: var(--ds-error);
  }
}

.share-state-text {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ds-text-secondary);
}

.share-poster-stage {
  display: flex;
  justify-content: center;
  align-items: flex-start;
  max-height: min(58vh, 496px);
  padding: 14px;
  border-radius: 6px;
  background: var(--ds-bg-panel);
  overflow-y: auto;
}

.poster-skeleton {
  width: 100%;
  max-width: 364px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px;
  border-radius: 6px;
  background: var(--ds-bg-panel-elevated);
}

.poster-skel-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
  margin-top: 4px;
  border-top: 1px solid var(--ds-border-subtle);
}

.poster-skel-foot-text {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.poster-frame {
  width: 100%;
  max-width: 380px;
  border-radius: 6px;
  overflow: hidden;
  box-shadow: 0 10px 28px rgb(0 0 0 / 0.14), 0 1px 3px rgb(0 0 0 / 0.08);
  transition: opacity 140ms ease;

  &.is-updating {
    opacity: 0.72;
  }
}

.poster-preview-img {
  display: block;
  width: 100%;
  height: auto;
  user-select: none;
}

.poster-action-row {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.poster-action-btn {
  width: 100%;
  font-weight: 600;
}

.shortlink-section {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding-top: 11px;
  border-top: 1px solid var(--ds-border-subtle);
}

.shortlink-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 34px;
  padding: 3px 4px 3px 10px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
}

.shortlink-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.shortlink-url {
  flex: 1;
  min-width: 0;
  font-size: 11.5px;
  color: var(--ds-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  user-select: all;
}

.shortlink-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
  }

  &.is-copied {
    border-color: var(--ds-success);
    color: var(--ds-success);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.shortlink-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.shortlink-note {
  font-size: 11px;
  color: var(--ds-text-muted);
  line-height: 1.45;
}

.copy-full-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 4px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}
</style>
