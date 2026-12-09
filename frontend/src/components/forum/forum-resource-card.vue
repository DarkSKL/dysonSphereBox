<script setup lang="ts">
import {
  AlertCircle,
  Copy,
  Download,
  ExternalLink,
  FileArchive,
  FileCode2,
  Film,
  Flag,
  Loader2,
  Package,
  Store,
  ZoomIn,
} from '@lucide/vue'
import {computed, defineAsyncComponent, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import {buildForumMediaUrl} from '../../services/forum'
import type {ForumBlockState, ForumResource} from '../../types/forum'
import {formatFileSize} from '../../utils/format'

// =============== 蓝图多视图预览按需加载 ===============
// 说明：仅在帖子正文或回复存在可见蓝图资源时按需加载多视图预览舞台（默认纯净工程图，支持切换平面预览与立体蓝图预览），
//       避免纯文本/图文帖提前引入图表与三维渲染资源。
const ForumBlueprintPreview = defineAsyncComponent(() => import('./forum-blueprint-preview.vue'))

const props = defineProps<{
  resourceId: number
  state: ForumBlockState
  resource?: ForumResource
  busyAction?: string
}>()

const emit = defineEmits<{
  (event: 'copy-blueprint', resource: ForumResource): void
  (event: 'import-blueprint', resource: ForumResource): void
  (event: 'import-save', resource: ForumResource): void
  (event: 'import-mod', resource: ForumResource): void
  (event: 'open-thunderstore', resource: ForumResource): void
  (event: 'report-resource', resource: ForumResource): void
}>()

interface ResourceMetaPart {
  readonly text: string
  readonly mono?: boolean
}

const mediaLoadFailed = ref(false)
const lightboxOpen = ref(false)

const isTakenDown = computed(() => props.state !== 'visible' || !props.resource)
const takenDownText = computed(() => (props.state === 'unavailable' ? '资源暂不可用' : '资源已下架'))
const mediaUrl = computed(() => (props.resource ? buildForumMediaUrl(props.resource.id) : ''))
watch(mediaUrl, () => {
  mediaLoadFailed.value = false
})
const isBusy = computed(() => Boolean(props.busyAction && props.resource && props.busyAction.startsWith(`${props.resource.id}:`)))
const isActionBusy = (action: string): boolean => Boolean(props.resource && props.busyAction === `${props.resource.id}:${action}`)

const resourceKindLabel = computed(() => {
  const type = props.resource?.type
  if (type === 'blueprint') return '蓝图'
  if (type === 'save') return '存档'
  if (type === 'mod') return '模组'
  return '附件'
})

// 统一三类游戏资源的元信息语法：[类型] · [来源/格式] · [体量/版本]，对齐排版节奏并去除重复文案。
const resourceMetaParts = computed<ResourceMetaPart[]>(() => {
  const res = props.resource
  if (!res) return []

  if (res.type === 'blueprint') {
    if (res.source === 'inline') {
      return [{text: '内联编码'}]
    }
    const parts: ResourceMetaPart[] = [{text: 'TXT 文件'}]
    if ((res.size ?? 0) > 0) parts.push({text: formatFileSize(res.size ?? 0), mono: true})
    return parts
  }

  if (res.type === 'save') {
    const parts: ResourceMetaPart[] = [{text: 'DSV 主存档'}]
    if ((res.size ?? 0) > 0) parts.push({text: formatFileSize(res.size ?? 0), mono: true})
    return parts
  }

  if (res.type === 'mod') {
    if (res.source === 'thunderstore') {
      const coord = [res.namespace, res.packageName].filter(Boolean).join('/')
      const parts: ResourceMetaPart[] = [
        coord ? {text: coord, mono: true} : {text: 'Thunderstore'},
        res.version ? {text: `v${res.version}`, mono: true} : {text: '最新版'},
      ]
      return parts
    }
    const parts: ResourceMetaPart[] = [{text: 'ZIP 压缩包'}]
    if ((res.size ?? 0) > 0) parts.push({text: formatFileSize(res.size ?? 0), mono: true})
    return parts
  }

  return []
})

function openExternalUrl(url?: string): void {
  if (url && /^https?:\/\//i.test(url)) {
    BrowserOpenURL(url)
  }
}
</script>

<template>
  <!-- ~ 论坛阅读资源块 -->
  <!-- * 说明：按接口确认的位置渲染图片、MP4 播放器、统一工坊附件条（蓝图/模组/存档）或原位下架占位 -->
  <!-- * 交互：蓝图支持复制编码/导入库与下方多视图预览（工程图 / 平面预览 / 立体预览），存档支持校验导入，模组支持打开市场或导入本地库，所有可见资源均可举报 -->
  <!-- * 边界：下架或不可用块保留原位置并阻断下载与预览；三类游戏附件严格共享同一头部结构、字阶与右侧主按钮对齐轴 -->
  <div v-if="isTakenDown" class="forum-resource-takedown" role="status">
    <AlertCircle :size="15" />
    <span>{{ takenDownText }}</span>
  </div>

  <figure v-else-if="resource && resource.type === 'image'" class="forum-media-block">
    <div v-if="mediaLoadFailed" class="forum-resource-takedown">
      <AlertCircle :size="15" />
      <span>图片加载失败或已下架</span>
    </div>
    <template v-else>
      <div class="forum-image-stage" @click="lightboxOpen = true">
        <img :src="mediaUrl" :alt="resource.name" loading="lazy" @error="mediaLoadFailed = true" />
        <span class="image-zoom-hint"><ZoomIn :size="14" />查看大图</span>
      </div>
      <figcaption class="forum-media-caption">
        <span class="caption-name" :title="resource.name">{{ resource.name }}</span>
        <span v-if="resource.size" class="caption-size">{{ formatFileSize(resource.size) }}</span>
        <button type="button" class="caption-report" @click="emit('report-resource', resource)">
          <Flag :size="12" />举报资源
        </button>
      </figcaption>
    </template>

    <n-modal v-model:show="lightboxOpen" preset="card" :title="resource.name" class="forum-lightbox-modal" style="width: min(92vw, 960px);">
      <div class="forum-lightbox-body">
        <img :src="mediaUrl" :alt="resource.name" />
      </div>
    </n-modal>
  </figure>

  <figure v-else-if="resource && resource.type === 'video'" class="forum-media-block">
    <div v-if="mediaLoadFailed" class="forum-resource-takedown">
      <AlertCircle :size="15" />
      <span>视频加载失败或已下架</span>
    </div>
    <template v-else>
      <div class="forum-video-stage">
        <video :src="mediaUrl" controls preload="metadata" @error="mediaLoadFailed = true" />
      </div>
      <figcaption class="forum-media-caption">
        <span class="caption-name" :title="resource.name"><Film :size="13" />{{ resource.name }}</span>
        <span v-if="resource.size" class="caption-size">{{ formatFileSize(resource.size) }}</span>
        <button type="button" class="caption-report" @click="emit('report-resource', resource)">
          <Flag :size="12" />举报资源
        </button>
      </figcaption>
    </template>
  </figure>

  <!-- ~ 统一工坊附件条（蓝图 / 模组 / 存档） -->
  <!-- * 说明：去除彩色图标底盒与高饱和实心主按钮，以裸线性图标 + 统一三段式规格信息 + 克制右对齐操作栏统一三类资源语言 -->
  <!-- * 边界：保留根类名 .forum-game-card 供文章正文定位与高亮联动；蓝图卡下方无缝衔接平面预览视口 -->
  <div v-else-if="resource" class="forum-game-card" :class="{'is-blueprint-card': resource.type === 'blueprint'}">
    <div class="card-header">
      <span class="card-glyph" aria-hidden="true">
        <FileCode2 v-if="resource.type === 'blueprint'" :size="18" :stroke-width="1.65" />
        <FileArchive v-else-if="resource.type === 'save'" :size="18" :stroke-width="1.65" />
        <Package v-else :size="18" :stroke-width="1.65" />
      </span>

      <div class="card-info">
        <div class="card-title" :title="resource.name">{{ resource.name }}</div>
        <div class="card-meta">
          <span class="meta-kind">{{ resourceKindLabel }}</span>
          <template v-for="(part, idx) in resourceMetaParts" :key="idx">
            <span class="meta-dot" aria-hidden="true">·</span>
            <span class="meta-part" :class="{'type-mono': part.mono}">{{ part.text }}</span>
          </template>
        </div>
      </div>

      <div class="card-actions">
        <!-- 次级操作统一放在主操作左侧，保证所有卡片的主操作右边缘对齐同一条竖轴 -->
        <template v-if="resource.type === 'blueprint'">
          <button
            type="button"
            class="res-btn is-ghost"
            :disabled="isBusy"
            @click="emit('copy-blueprint', resource)"
          >
            <Loader2 v-if="isActionBusy('copy-blueprint')" :size="13" class="res-spin" />
            <Copy v-else :size="13" :stroke-width="1.85" />
            <span>复制编码</span>
          </button>
          <button
            type="button"
            class="res-btn is-primary"
            :disabled="isBusy"
            @click="emit('import-blueprint', resource)"
          >
            <Loader2 v-if="isActionBusy('import-blueprint')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>导入蓝图库</span>
          </button>
        </template>

        <template v-else-if="resource.type === 'save'">
          <button
            type="button"
            class="res-btn is-primary"
            :disabled="isBusy"
            @click="emit('import-save', resource)"
          >
            <Loader2 v-if="isActionBusy('import-save')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>导入存档库</span>
          </button>
        </template>

        <template v-else-if="resource.type === 'mod' && resource.source === 'thunderstore'">
          <n-tooltip v-if="resource.url">
            <template #trigger>
              <button
                type="button"
                class="res-btn is-ghost is-icon"
                aria-label="在浏览器打开 Thunderstore 页面"
                @click="openExternalUrl(resource.url)"
              >
                <ExternalLink :size="13" :stroke-width="1.85" />
              </button>
            </template>
            在浏览器打开 Thunderstore 页面
          </n-tooltip>
          <button
            type="button"
            class="res-btn is-primary"
            :disabled="isBusy"
            @click="emit('open-thunderstore', resource)"
          >
            <Loader2 v-if="isActionBusy('open-thunderstore')" :size="13" class="res-spin" />
            <Store v-else :size="13" :stroke-width="1.85" />
            <span>{{ resource.version ? `查看 v${resource.version}` : '模组市场查看' }}</span>
          </button>
        </template>

        <template v-else-if="resource.type === 'mod'">
          <button
            type="button"
            class="res-btn is-primary"
            :disabled="isBusy"
            @click="emit('import-mod', resource)"
          >
            <Loader2 v-if="isActionBusy('import-mod')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>导入模组库</span>
          </button>
        </template>

        <span class="action-sep" aria-hidden="true" />

        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="res-btn is-icon is-report"
              :disabled="isBusy"
              aria-label="举报资源"
              @click="emit('report-resource', resource)"
            >
              <Flag :size="13" :stroke-width="1.85" />
            </button>
          </template>
          举报此资源
        </n-tooltip>
      </div>
    </div>

    <div v-if="resource.type === 'blueprint'" class="card-preview-shell">
      <ForumBlueprintPreview :resource="resource" />
    </div>
  </div>
</template>

<style scoped lang="scss">
.forum-resource-takedown {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 12px 0;
  padding: 10px 14px;
  border-radius: 4px;
  border: 1px dashed var(--ds-border-default);
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-size: 13px;
}

.forum-media-block {
  margin: 14px 0;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  overflow: hidden;
}

.forum-image-stage {
  position: relative;
  display: flex;
  justify-content: center;
  padding: 10px;
  cursor: zoom-in;

  img {
    max-width: 100%;
    max-height: 460px;
    border-radius: 4px;
    object-fit: contain;
  }

  .image-zoom-hint {
    position: absolute;
    right: 16px;
    bottom: 16px;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 4px 8px;
    border-radius: 4px;
    background: rgb(0 0 0 / 0.58);
    color: #fff;
    font-size: 11px;
    opacity: 0;
    transition: opacity 0.15s ease;
  }

  &:hover .image-zoom-hint {
    opacity: 1;
  }
}

.forum-video-stage {
  background: #000;
  display: flex;
  justify-content: center;

  video {
    width: 100%;
    max-height: 460px;
    outline: none;
  }
}

.forum-media-caption {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 12px;
  border-top: 1px solid var(--ds-border-subtle);
  font-size: 12px;
  color: var(--ds-text-muted);
}

.caption-name {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.caption-size {
  flex-shrink: 0;
  font-family: var(--ds-font-mono);
}

.caption-report {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font-size: 12px;
  cursor: pointer;
  padding: 2px 4px;
  border-radius: 4px;

  &:hover {
    color: var(--ds-error);
    background: var(--ds-error-bg);
  }
}

// =============== 统一工坊附件条（蓝图 / 模组 / 存档） ===============
.forum-game-card {
  display: flex;
  flex-direction: column;
  margin: 14px 0;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);
  overflow: hidden;
  transition: border-color 160ms ease, background-color 160ms ease;

  &:hover {
    border-color: rgb(0 0 0 / 0.24);
  }
}

:global(:root[data-theme='dark']) .forum-game-card:hover {
  border-color: rgb(140 170 230 / 0.28);
}

.card-header {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 12px;
  padding: 11px 14px;
}

.card-glyph {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.card-info {
  flex: 1 1 200px;
  min-width: 0;
}

.card-title {
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.card-meta {
  display: flex;
  align-items: center;
  flex-wrap: nowrap;
  gap: 6px;
  margin-top: 2px;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--ds-text-muted);
  overflow: hidden;
}

.meta-kind {
  color: var(--ds-text-secondary);
  font-weight: 500;
  flex-shrink: 0;
}

.meta-dot {
  opacity: 0.45;
  flex-shrink: 0;
}

.meta-part {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.card-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  margin-left: auto;
}

.action-sep {
  width: 1px;
  height: 14px;
  margin: 0 1px;
  background: var(--ds-border-subtle);
  flex-shrink: 0;
}

.res-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color 140ms ease,
    border-color 140ms ease,
    color 140ms ease,
    opacity 140ms ease;

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }

  &.is-ghost:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);
    color: var(--ds-text-primary);
  }

  &.is-primary {
    border-color: rgb(0 0 0 / 0.22);
    background: var(--ds-bg-panel-elevated);
    color: var(--ds-text-primary);
    font-weight: 600;

    &:hover:not(:disabled) {
      border-color: var(--ds-brand);
      background: var(--ds-brand);
      color: var(--ds-brand-contrast-text);
    }
  }

  &.is-icon {
    width: 28px;
    padding: 0;
  }

  &.is-report {
    color: var(--ds-text-muted);
    opacity: 0.62;

    &:hover:not(:disabled) {
      opacity: 1;
      background: var(--ds-error-bg);
      color: var(--ds-error);
    }
  }
}

:global(:root[data-theme='dark']) .res-btn.is-primary {
  border-color: rgb(76 194 255 / 0.32);
  background: rgb(76 194 255 / 0.1);
  color: var(--ds-brand);

  &:hover:not(:disabled) {
    border-color: rgb(76 194 255 / 0.58);
    background: rgb(76 194 255 / 0.18);
    color: #9be0ff;
  }
}

.res-spin {
  animation: res-btn-spin 800ms linear infinite;
}

@keyframes res-btn-spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

.card-preview-shell {
  min-height: clamp(356px, 46vh, 456px);
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-app);
  overflow: hidden;
}

.forum-lightbox-body {
  display: flex;
  justify-content: center;
  max-height: 76vh;
  overflow: auto;

  img {
    max-width: 100%;
    max-height: 74vh;
    object-fit: contain;
  }
}
</style>
