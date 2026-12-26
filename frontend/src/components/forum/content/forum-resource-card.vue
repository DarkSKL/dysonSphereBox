<script setup lang="ts">
import {useForumMediaPlayback} from '../../../composables/forum/useForumMediaPlayback'
import {
  AlertCircle,
  ChevronDown,
  Copy,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  FileArchive,
  FileCode2,
  Film,
  Flag,
  Layers,
  Loader2,
  Package,
  Store,
  ZoomIn,
} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import {buildForumMediaUrl} from '../../../services/forum/forum'
import type {ForumBlockState, ForumResource} from '../../../types/forum'
import {defineResilientAsyncComponent} from '../../../utils/async-component'
import {formatFileSize} from '../../../utils/format'
import CommunityImageLightbox, {type CommunityLightboxImage} from '../../common/community-image-lightbox.vue'
import ForumMediaImage from '../media/forum-media-image.vue'

// =============== 蓝图多视图预览按需加载 ===============
// 说明：仅在帖子正文或回复存在可见蓝图资源时按需加载多视图预览舞台（默认纯净工程图，支持切换平面预览与立体蓝图预览），
//       避免纯文本/图文帖提前引入图表与三维渲染资源。
const ForumBlueprintPreview = defineResilientAsyncComponent(() => import('../media/forum-blueprint-preview.vue'))

const props = withDefaults(defineProps<{
  resourceId: number
  state: ForumBlockState
  resource?: ForumResource
  busyAction?: string
  resolveImageUrl?: (resourceId: number) => string
  hideReportButton?: boolean
  collapsibleBlueprintPreview?: boolean
  /** 由外层容器统一接管同篇/同条回复的多图灯箱轮播，开启后仅派发 preview-image 事件 */
  externalLightbox?: boolean
}>(), {
  hideReportButton: false,
  collapsibleBlueprintPreview: false,
  externalLightbox: false,
})

const emit = defineEmits<{
  (event: 'copy-blueprint', resource: ForumResource): void
  (event: 'import-blueprint', resource: ForumResource): void
  (event: 'import-save', resource: ForumResource): void
  (event: 'import-mod', resource: ForumResource): void
  (event: 'open-thunderstore', resource: ForumResource): void
  (event: 'report-resource', resource: ForumResource): void
  (event: 'preview-image', resource: ForumResource): void
}>()

interface ResourceMetaPart {
  readonly text: string
  readonly mono?: boolean
}

const mediaLoadFailed = ref(false)
const imageLoading = ref(true)
const lightboxOpen = ref(false)
// 评论区蓝图预览按需展开状态：默认收起不挂载预览组件，切换资源 ID 时自动重置。
const previewExpanded = ref(false)

watch(() => props.resource?.id, () => {
  previewExpanded.value = false
})

const showBlueprintPreview = computed(() => Boolean(
  props.resource?.type === 'blueprint'
  && (!props.collapsibleBlueprintPreview || previewExpanded.value),
))

function toggleBlueprintPreview(): void {
  if (!props.collapsibleBlueprintPreview || props.resource?.type !== 'blueprint') return
  previewExpanded.value = !previewExpanded.value
}

const isTakenDown = computed(() => props.state !== 'visible' || !props.resource)
const takenDownText = computed(() => (props.state === 'unavailable' ? '资源暂不可用' : '资源已下架'))
const mediaUrl = computed(() => (
  props.resource
    ? (props.resolveImageUrl ? props.resolveImageUrl(props.resource.id) : buildForumMediaUrl(props.resource.id))
    : ''
))
watch(mediaUrl, () => {
  mediaLoadFailed.value = false
  imageLoading.value = Boolean(mediaUrl.value)
})

const standaloneLightboxImages = computed<CommunityLightboxImage[]>(() => {
  if (props.externalLightbox || !props.resource || props.resource.type !== 'image' || !mediaUrl.value) {
    return []
  }
  return [{
    id: props.resource.id,
    src: mediaUrl.value,
    alt: props.resource.name,
    title: props.resource.name,
    size: props.resource.size,
    reportable: !props.hideReportButton,
  }]
})

function openImageLightbox(): void {
  if (imageLoading.value || mediaLoadFailed.value || !props.resource || props.resource.type !== 'image') return
  if (props.externalLightbox) {
    emit('preview-image', props.resource)
    return
  }
  lightboxOpen.value = true
}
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

const {playForumVideo} = useForumMediaPlayback()
</script>

<template>
  <!-- ~ 论坛阅读资源块 -->
  <!-- * 说明：按接口确认的位置渲染图片、MP4 播放器、统一工坊附件条（蓝图/模组/存档）或原位下架占位 -->
  <!-- * 交互：蓝图支持复制编码/导入库与下方多视图预览（工程图 / 平面预览 / 立体预览），存档支持校验导入，模组支持打开市场或导入本地库，所有可见资源均可举报 -->
  <!-- * 边界：下架或不可用块保留原位置并阻断下载与预览；三类游戏附件严格共享同一头部结构、字阶与右侧主按钮对齐轴 -->
  <div v-if="isTakenDown" class="forum-resource-takedown" :data-resource-id="resourceId" role="status">
    <AlertCircle :size="15" />
    <span>{{ takenDownText }}</span>
  </div>

  <!-- ~ 正文内嵌图片（图片为主体，极简辅助描边） -->
  <!-- * 说明：去除占满整栏的灰框与底部常驻文件栏，由图片自身尺寸撑开紧凑画框，仅保留 1px 内发丝边与轻阴影辅助区分浅色/深色背景 -->
  <!-- * 交互：点击图片打开原图灯箱；悬停或键盘聚焦时在图片右下角轻盈浮现「查看大图 / 举报」磨砂胶囊，文件名与大小收纳入灯箱底栏 -->
  <!-- * 边界：保留 .forum-media-block 类名供文章目录/资源快捷跳转定位；裂图时原位退化为统一下架/失败提示条 -->
  <figure
    v-else-if="resource && resource.type === 'image'"
    class="forum-media-block is-image"
    :data-resource-id="resource.id"
    data-resource-type="image"
  >
    <div v-if="mediaLoadFailed" class="forum-resource-takedown">
      <AlertCircle :size="15" />
      <span>图片加载失败或已下架</span>
    </div>
    <div
      v-else
      class="forum-image-frame"
      :class="{
        'ds-bracket-hover': !imageLoading,
        'is-loading': imageLoading,
      }"
      @click="openImageLightbox"
    >
      <ForumMediaImage
        :src="mediaUrl"
        :alt="resource.name"
        mode="intrinsic"
        @state-change="imageLoading = $event === 'loading'"
        @error="mediaLoadFailed = true"
      />
      <div v-if="!imageLoading" class="image-float-bar" @click.stop>
        <button
          type="button"
          class="image-float-btn is-zoom"
          aria-label="查看大图"
          @click="openImageLightbox"
        >
          <ZoomIn :size="12.5" :stroke-width="2" />
          <span>查看大图</span>
        </button>
        <template v-if="!hideReportButton">
          <span class="image-float-sep" aria-hidden="true" />
          <n-tooltip placement="top">
            <template #trigger>
              <button
                type="button"
                class="image-float-btn is-report"
                aria-label="举报资源"
                @click="emit('report-resource', resource)"
              >
                <Flag :size="12" :stroke-width="1.9" />
              </button>
            </template>
            举报此图片
          </n-tooltip>
        </template>
      </div>
    </div>

    <CommunityImageLightbox
      v-if="!externalLightbox"
      v-model:show="lightboxOpen"
      :images="standaloneLightboxImages"
      @report="resource && emit('report-resource', resource)"
    />
  </figure>

  <figure
    v-else-if="resource && resource.type === 'video'"
    class="forum-media-block is-video"
    :data-resource-id="resource.id"
    data-resource-type="video"
  >
    <div v-if="mediaLoadFailed" class="forum-resource-takedown">
      <AlertCircle :size="15" />
      <span>视频加载失败或已下架</span>
    </div>
    <template v-else>
      <div class="forum-video-stage">
        <video @play="playForumVideo" :src="mediaUrl" controls preload="metadata" @error="mediaLoadFailed = true" />
      </div>
      <figcaption class="forum-media-caption">
        <span class="caption-name" :title="resource.name"><Film :size="13" />{{ resource.name }}</span>
        <span v-if="resource.size" class="caption-size">{{ formatFileSize(resource.size) }}</span>
        <button v-if="!hideReportButton" type="button" class="caption-report" @click="emit('report-resource', resource)">
          <Flag :size="12" />举报资源
        </button>
      </figcaption>
    </template>
  </figure>

  <!-- ~ 统一工坊附件条（蓝图 / 模组 / 存档） -->
  <!-- * 说明：去除彩色图标底盒与高饱和实心主按钮，以裸线性图标 + 统一三段式规格信息 + 克制右对齐操作栏统一三类资源语言 -->
  <!-- * 交互：帖子正文蓝图默认展开预览；评论区启用 collapsibleBlueprintPreview 时默认收起，点击「展开预览」后按需挂载 -->
  <!-- * 边界：保留根类名 .forum-game-card 供文章正文定位与高亮联动；窄容器下头部优雅换行且标题省略不溢出 -->
  <div
    v-else-if="resource"
    class="forum-game-card"
    :data-resource-id="resource.id"
    :data-resource-type="resource.type"
    :class="{
      'is-blueprint-card': resource.type === 'blueprint',
      'is-collapsible-blueprint': resource.type === 'blueprint' && collapsibleBlueprintPreview,
      'is-preview-expanded': showBlueprintPreview,
    }"
  >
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
            v-if="collapsibleBlueprintPreview"
            type="button"
            class="res-btn is-ghost is-preview-toggle"
            :class="{'is-active': previewExpanded}"
            :aria-expanded="previewExpanded"
            @click="toggleBlueprintPreview"
          >
            <EyeOff v-if="previewExpanded" :size="13" :stroke-width="1.85" />
            <Eye v-else :size="13" :stroke-width="1.85" />
            <span>{{ previewExpanded ? '收起预览' : '展开预览' }}</span>
          </button>
          <button
            type="button"
            class="res-btn is-ghost"
            :class="{'is-loading': isActionBusy('copy-blueprint')}"
            :disabled="isBusy"
            :aria-busy="isActionBusy('copy-blueprint')"
            @click="emit('copy-blueprint', resource)"
          >
            <Loader2 v-if="isActionBusy('copy-blueprint')" :size="13" class="res-spin" />
            <Copy v-else :size="13" :stroke-width="1.85" />
            <span>{{ isActionBusy('copy-blueprint') ? '复制中…' : '复制编码' }}</span>
          </button>
          <button
            type="button"
            class="res-btn is-primary"
            :class="{'is-loading': isActionBusy('import-blueprint')}"
            :disabled="isBusy"
            :aria-busy="isActionBusy('import-blueprint')"
            @click="emit('import-blueprint', resource)"
          >
            <Loader2 v-if="isActionBusy('import-blueprint')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>{{ isActionBusy('import-blueprint') ? '导入中…' : '导入蓝图库' }}</span>
          </button>
        </template>

        <template v-else-if="resource.type === 'save'">
          <button
            type="button"
            class="res-btn is-primary"
            :class="{'is-loading': isActionBusy('import-save')}"
            :disabled="isBusy"
            :aria-busy="isActionBusy('import-save')"
            @click="emit('import-save', resource)"
          >
            <Loader2 v-if="isActionBusy('import-save')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>{{ isActionBusy('import-save') ? '导入中…' : '导入存档库' }}</span>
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
            :class="{'is-loading': isActionBusy('open-thunderstore')}"
            :disabled="isBusy"
            :aria-busy="isActionBusy('open-thunderstore')"
            @click="emit('open-thunderstore', resource)"
          >
            <Loader2 v-if="isActionBusy('open-thunderstore')" :size="13" class="res-spin" />
            <Store v-else :size="13" :stroke-width="1.85" />
            <span>{{ isActionBusy('open-thunderstore') ? '打开中…' : (resource.version ? `查看 v${resource.version}` : '模组市场查看') }}</span>
          </button>
        </template>

        <template v-else-if="resource.type === 'mod'">
          <button
            type="button"
            class="res-btn is-primary"
            :class="{'is-loading': isActionBusy('import-mod')}"
            :disabled="isBusy"
            :aria-busy="isActionBusy('import-mod')"
            @click="emit('import-mod', resource)"
          >
            <Loader2 v-if="isActionBusy('import-mod')" :size="13" class="res-spin" />
            <Download v-else :size="13" :stroke-width="1.9" />
            <span>{{ isActionBusy('import-mod') ? '导入中…' : '导入模组库' }}</span>
          </button>
        </template>

        <template v-if="!hideReportButton">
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
        </template>
      </div>
    </div>

    <!-- ~ 多蓝图防崩折叠提示条 -->
    <!-- * 说明：当开启折叠保护且预览收起时，提供整条可点击的清晰展开提示，避免读者忽略蓝图预览能力 -->
    <button
      v-if="resource.type === 'blueprint' && collapsibleBlueprintPreview && !previewExpanded"
      type="button"
      class="blueprint-collapsed-bar"
      @click="toggleBlueprintPreview"
    >
      <span class="collapsed-bar-left">
        <Layers :size="13" :stroke-width="1.8" class="collapsed-bar-icon" aria-hidden="true" />
        <span class="collapsed-bar-text">多蓝图防卡顿折叠中 · 点击按需展开工程图 / 立体预览</span>
      </span>
      <span class="collapsed-bar-cta">
        <span>展开预览</span>
        <ChevronDown :size="13" :stroke-width="2" aria-hidden="true" />
      </span>
    </button>

    <Transition name="bp-preview-reveal">
      <div v-if="showBlueprintPreview" class="card-preview-shell">
        <ForumBlueprintPreview :resource="resource" />
      </div>
    </Transition>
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

  &.is-image {
    display: flex;
    flex-direction: column;
    align-items: flex-start;

    .forum-resource-takedown {
      width: 100%;
      margin: 0;
    }
  }

  &.is-video {
    border-radius: 4px;
    border: 1px solid var(--ds-border-subtle);
    background: var(--ds-bg-panel);
    overflow: hidden;
  }
}

// =============== 正文图片紧凑画框（无多余留白，内发丝边 + 悬停括角辅助） ===============
.forum-image-frame {
  --bracket-color: rgb(24 24 26 / 0.46);
  --bracket-size: 14px;
  --bracket-width: 2px;
  position: relative;
  display: inline-block;
  max-width: 100%;
  line-height: 0;
  border-radius: 4px;
  overflow: hidden;
  background: var(--ds-bg-panel);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.045), 0 4px 12px rgb(0 0 0 / 0.04);
  cursor: zoom-in;
  transition: box-shadow 180ms ease;

  // 加载期间维持克制 16:9 占位盒呈现统一戴森环底图与扫光特效，解码完成后释放回图片自然比例。
  &.is-loading {
    display: block;
    width: var(--forum-image-loading-width, 380px);
    max-width: 100%;
    cursor: default;
  }

  // 1px 内发丝边框贴合图片真实边缘，避免高 DPI 缩放裂缝并让浅色截图与底色清晰分离。
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 2;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.095);
    pointer-events: none;
    transition: box-shadow 180ms ease;
  }

  &::after {
    z-index: 3;
  }

  &:not(.is-loading):hover,
  &:not(.is-loading):focus-within {
    box-shadow: 0 2px 6px rgb(0 0 0 / 0.06), 0 8px 20px rgb(0 0 0 / 0.065);

    &::before {
      box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.16);
    }

    .image-float-bar {
      opacity: 1;
      transform: translateY(0);
      pointer-events: auto;
    }
  }
}

:root[data-theme='dark'] .forum-image-frame {
  --bracket-color: rgb(76 194 255 / 0.72);
  box-shadow: 0 2px 10px rgb(0 0 0 / 0.34);

  &::before {
    box-shadow: inset 0 0 0 1px rgb(176 206 255 / 0.15);
  }

  &:hover,
  &:focus-within {
    box-shadow: 0 4px 18px rgb(0 0 0 / 0.46);

    &::before {
      box-shadow: inset 0 0 0 1px rgb(76 194 255 / 0.3);
    }
  }
}

.image-float-bar {
  position: absolute;
  right: 8px;
  bottom: 8px;
  z-index: 4;
  display: inline-flex;
  align-items: center;
  max-width: calc(100% - 16px);
  height: 26px;
  padding: 2px;
  border-radius: 4px;
  border: 1px solid rgb(255 255 255 / 0.18);
  background: rgb(8 12 22 / 0.72);
  color: #f4f6fb;
  line-height: 1;
  backdrop-filter: blur(8px);
  box-shadow: 0 4px 12px rgb(0 0 0 / 0.24);
  opacity: 0;
  transform: translateY(3px);
  pointer-events: none;
  transition: opacity 150ms ease, transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
}

.image-float-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: #f4f6fb;
  font: inherit;
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 130ms ease, color 130ms ease;

  &:hover {
    background: rgb(255 255 255 / 0.14);
  }

  &:focus-visible {
    outline: 1.5px solid #fff;
    outline-offset: -1.5px;
  }

  &.is-report {
    width: 22px;
    padding: 0;
    color: rgb(244 246 251 / 0.8);

    &:hover {
      background: rgb(224 64 78 / 0.32);
      color: #ffd0d5;
    }
  }
}

.image-float-sep {
  width: 1px;
  height: 12px;
  margin: 0 2px;
  background: rgb(255 255 255 / 0.2);
  flex-shrink: 0;
}

@media (prefers-reduced-motion: reduce) {
  .image-float-bar {
    transition: opacity 150ms ease;
    transform: none;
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

:root[data-theme='dark'] .forum-game-card:hover {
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
  flex: 1 1 160px;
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
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 6px;
  max-width: 100%;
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

  &.is-loading:disabled {
    opacity: 0.92;
    cursor: progress;
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &.is-ghost:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    border-color: var(--ds-border-subtle);
    color: var(--ds-text-primary);
  }

  &.is-ghost.is-active {
    border-color: var(--ds-border-default);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;

    &:hover:not(:disabled) {
      border-color: var(--ds-border-strong);
      background: var(--ds-pressed-bg);
      color: var(--ds-brand);
    }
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

:root[data-theme='dark'] .res-btn.is-primary {
  border-color: rgb(76 194 255 / 0.32);
  background: rgb(76 194 255 / 0.1);
  color: var(--ds-brand);

  &:hover:not(:disabled) {
    border-color: rgb(76 194 255 / 0.58);
    background: rgb(76 194 255 / 0.18);
    color: #9be0ff;
  }
}

:root[data-theme='dark'] .res-btn.is-ghost.is-active {
  border-color: rgb(76 194 255 / 0.24);
  background: rgb(76 194 255 / 0.07);
  color: var(--ds-brand);

  &:hover:not(:disabled) {
    border-color: rgb(76 194 255 / 0.44);
    background: rgb(76 194 255 / 0.14);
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

.blueprint-collapsed-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  width: 100%;
  padding: 7px 14px;
  border: none;
  border-top: 1px dashed var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-app) 68%, var(--ds-bg-panel));
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11.5px;
  line-height: 1.35;
  text-align: left;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);

    .collapsed-bar-cta {
      color: var(--ds-brand);
    }
  }

  &:focus-visible {
    outline: 2px solid var(--ds-brand);
    outline-offset: -2px;
  }
}

.collapsed-bar-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.collapsed-bar-icon {
  color: var(--ds-brand);
  flex-shrink: 0;
  opacity: 0.85;
}

.collapsed-bar-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.collapsed-bar-cta {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  flex-shrink: 0;
  font-weight: 600;
  color: var(--ds-text-secondary);
  transition: color 140ms ease;
}

.card-preview-shell {
  min-height: clamp(356px, 46vh, 456px);
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-app);
  overflow: hidden;
}

.bp-preview-reveal-enter-active,
.bp-preview-reveal-leave-active {
  transition:
    opacity 150ms cubic-bezier(0.22, 1, 0.36, 1),
    transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
}

.bp-preview-reveal-enter-from,
.bp-preview-reveal-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

@media (prefers-reduced-motion: reduce) {
  .bp-preview-reveal-enter-active,
  .bp-preview-reveal-leave-active {
    transition: none;
  }

  .bp-preview-reveal-enter-from,
  .bp-preview-reveal-leave-to {
    transform: none;
  }
}

.ds-page-animations-off .bp-preview-reveal-enter-active,
.ds-page-animations-off .bp-preview-reveal-leave-active {
  transition: none;
}
</style>
