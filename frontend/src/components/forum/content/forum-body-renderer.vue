<script setup lang="ts">
import {AlertTriangle, FileArchive, FileCode2, Film, Image as ImageIcon, Package} from '@lucide/vue'
import {computed, nextTick, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import {useForumCodex} from '../../../composables/forum/useForumCodex'
import {encyclopediaSpriteReady} from '../../../services/encyclopedia/catalog'
import {buildForumMediaUrl} from '../../../services/forum/forum'
import type {ForumBodyBlock, ForumCodexRef, ForumDraftBindings, ForumMentionUser, ForumPostEmbed, ForumPostSurvey, ForumResource} from '../../../types/forum'
import {
  buildForumPreviewSegments,
  buildForumReadingSegments,
  isImageResourceSlot,
  isNumericResourceSlot,
  parseCodexToken,
} from '../../../utils/forum/forum-markdown'
import {formatFileSize} from '../../../utils/format'
import CommunityImageLightbox, {type CommunityLightboxImage} from '../../common/community-image-lightbox.vue'
import {buildCodexSpriteStyle, FORUM_CODEX_KIND_LABELS, resolveForumCodexEntrySync} from './forum-codex-meta'
import ForumEmbedCard from './forum-embed-card.vue'
import ForumResourceCard from './forum-resource-card.vue'
import ForumSurveyCard from './forum-survey-card.vue'

const props = withDefaults(defineProps<{
  body: string
  bodyFormat?: string
  bodyBlocks?: ForumBodyBlock[]
  resources?: ForumResource[]
  embeds?: ForumPostEmbed[]
  surveys?: ForumPostSurvey[]
  mentions?: ForumMentionUser[]
  currentUserId?: number
  busyAction?: string
  allowTextStyle?: boolean
  previewBindings?: ForumDraftBindings
  resolveImageUrl?: (resourceId: number) => string
  hideReportButton?: boolean
  collapsibleBlueprintPreview?: boolean
}>(), {
  hideReportButton: false,
  collapsibleBlueprintPreview: false,
})

const emit = defineEmits<{
  (event: 'open-codex', ref: ForumCodexRef): void
  (event: 'open-author', userId: number): void
  (event: 'copy-blueprint', resource: ForumResource): void
  (event: 'import-blueprint', resource: ForumResource): void
  (event: 'import-save', resource: ForumResource): void
  (event: 'import-mod', resource: ForumResource): void
  (event: 'open-thunderstore', resource: ForumResource): void
  (event: 'report-resource', resource: ForumResource): void
}>()

const isMarkdown = computed(() => props.bodyFormat === 'markdown')
const rootRef = ref<HTMLElement | null>(null)
const {ready: codexReady, load: loadForumCodex} = useForumCodex()
const segments = computed(() => (
  isMarkdown.value
    ? props.previewBindings
      ? buildForumPreviewSegments(props.body, props.previewBindings, props.mentions, props.currentUserId, props.allowTextStyle)
      : buildForumReadingSegments(props.body, props.bodyBlocks, props.resources, props.mentions, props.currentUserId, props.allowTextStyle, props.embeds, props.surveys, props.allowTextStyle)
    : []
))

// =============== 行内游戏图鉴真实图标水合 ===============
// 说明：保持 DOMPurify 禁止 style 属性的严格净化边界，在安全 HTML 挂载后以原生 DOM API 为 [data-forum-codex] 注入本地离线精灵图图标与成就徽标。
function createAchievementSvg(size: number): SVGSVGElement {
  const ns = 'http://www.w3.org/2000/svg'
  const svg = document.createElementNS(ns, 'svg')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('width', String(size))
  svg.setAttribute('height', String(size))
  svg.setAttribute('fill', 'none')
  svg.setAttribute('stroke', 'currentColor')
  svg.setAttribute('stroke-width', '2')
  svg.setAttribute('stroke-linecap', 'round')
  svg.setAttribute('stroke-linejoin', 'round')
  svg.setAttribute('aria-hidden', 'true')
  const paths = [
    'M6 9H4.5a2.5 2.5 0 0 1 0-5H6',
    'M18 9h1.5a2.5 2.5 0 0 0 0-5H18',
    'M4 22h16',
    'M10 14.66V17c0 .55-.47.98-.97 1.21C7.85 18.75 7 20.24 7 22',
    'M14 14.66V17c0 .55.47.98.97 1.21C16.15 18.75 17 20.24 17 22',
    'M18 2H6v7a6 6 0 0 0 12 0V2Z',
  ]
  for (const d of paths) {
    const path = document.createElementNS(ns, 'path')
    path.setAttribute('d', d)
    svg.appendChild(path)
  }
  return svg
}

function hydrateCodexBadges(): void {
  const host = rootRef.value
  if (!host) return
  const nodes = host.querySelectorAll<HTMLElement>('[data-forum-codex]')
  if (!nodes.length) return
  if (!codexReady.value) {
    void loadForumCodex()
  }
  const interactive = !props.previewBindings
  for (const el of Array.from(nodes)) {
    const token = el.getAttribute('data-forum-codex') ?? ''
    const refItem = parseCodexToken(token)
    if (!refItem) continue
    const kindLabel = FORUM_CODEX_KIND_LABELS[refItem.kind] ?? '图鉴'
    const iconSize = refItem.mode === 'icon' ? 20 : 16

    el.className = `forum-codex is-kind-${refItem.kind} is-mode-${refItem.mode}${interactive ? ' is-interactive' : ''}`
    el.setAttribute('title', interactive ? `${kindLabel} · ${refItem.label}（点击查看详情）` : `${kindLabel} · ${refItem.label}`)
    el.setAttribute('aria-label', `${kindLabel}：${refItem.label}`)

    const iconHost = document.createElement('span')
    iconHost.className = 'forum-codex-icon'
    iconHost.setAttribute('aria-hidden', 'true')

    if (refItem.kind === 'achievement') {
      iconHost.classList.add('is-achievement')
      iconHost.appendChild(createAchievementSvg(iconSize - 2))
    } else {
      const entry = codexReady.value ? resolveForumCodexEntrySync(refItem.kind, refItem.id) : undefined
      const sprite = buildCodexSpriteStyle(entry, iconSize)
      if (sprite) {
        iconHost.classList.add('is-sprite')
        if (sprite.monochrome) iconHost.classList.add('is-monochrome')
        Object.assign(iconHost.style, sprite.style)
      } else {
        iconHost.classList.add('is-fallback')
        iconHost.textContent = '◈'
      }
    }

    if (refItem.mode === 'icon') {
      el.replaceChildren(iconHost)
    } else {
      const labelSpan = document.createElement('span')
      labelSpan.className = 'forum-codex-label'
      labelSpan.textContent = refItem.label
      el.replaceChildren(iconHost, labelSpan)
    }
  }
}

watch(
  () => [segments.value, codexReady.value, encyclopediaSpriteReady.value] as const,
  () => {
    void nextTick(hydrateCodexBadges)
  },
  {immediate: true, flush: 'post'},
)

// =============== 多蓝图自动折叠防崩保护 ===============
// 说明：同一篇主帖或单条回复中存在 >= 2 份可见蓝图时，自动开启蓝图预览折叠保护（单蓝图维持默认展开），
//       避免同屏并行挂载多个大型工程图/三维视图引发卡顿或显存压力。
const visibleBlueprintCount = computed(() => {
  const seen = new Set<number>()
  if (isMarkdown.value) {
    if (props.previewBindings) return 0
    for (const seg of segments.value) {
      if (seg.kind === 'columns') {
        for (const col of seg.columns) {
          for (const leaf of col) {
            if (leaf.kind === 'resource' && leaf.state === 'visible' && leaf.resource?.type === 'blueprint') {
              seen.add(leaf.resource.id)
            }
          }
        }
      } else if (seg.kind === 'resource' && seg.state === 'visible' && seg.resource?.type === 'blueprint') {
        seen.add(seg.resource.id)
      }
    }
    return seen.size
  }
  for (const item of props.resources ?? []) {
    if (item.type === 'blueprint') seen.add(item.id)
  }
  return seen.size
})

const effectiveCollapsibleBlueprintPreview = computed(() => (
  props.collapsibleBlueprintPreview || visibleBlueprintCount.value >= 2
))

// =============== 正文/回复内可见图片统一放大灯箱 ===============
// 说明：按阅读顺序汇总当前正文或单条回复中的所有可见图片（含双栏内与旧版纯文本附件），点击任意图即可放大缩放并在同组图片间切换。
const bodyLightboxOpen = ref(false)
const bodyLightboxIndex = ref(0)

const galleryResources = computed<ForumResource[]>(() => {
  const list: ForumResource[] = []
  const seen = new Set<number>()
  const pushImage = (res?: ForumResource): void => {
    if (!res || res.type !== 'image' || seen.has(res.id)) return
    seen.add(res.id)
    list.push(res)
  }

  if (isMarkdown.value) {
    if (props.previewBindings) return list
    for (const seg of segments.value) {
      if (seg.kind === 'columns') {
        for (const col of seg.columns) {
          for (const leaf of col) {
            if (leaf.kind === 'resource' && leaf.state === 'visible') {
              pushImage(leaf.resource)
            }
          }
        }
      } else if (seg.kind === 'resource' && seg.state === 'visible') {
        pushImage(seg.resource)
      }
    }
    return list
  }

  for (const item of props.resources ?? []) {
    pushImage(item)
  }
  return list
})

const galleryLightboxImages = computed<CommunityLightboxImage[]>(() => (
  galleryResources.value.map((res) => ({
    id: res.id,
    src: props.resolveImageUrl ? props.resolveImageUrl(res.id) : buildForumMediaUrl(res.id),
    alt: res.name,
    title: res.name,
    size: res.size,
    reportable: !props.hideReportButton,
  }))
))

function openBodyImageLightbox(resource: ForumResource): void {
  const idx = galleryResources.value.findIndex((item) => item.id === resource.id)
  if (idx < 0) return
  bodyLightboxIndex.value = idx
  bodyLightboxOpen.value = true
}

function handleBodyLightboxReport(payload: {index: number}): void {
  const target = galleryResources.value[payload.index]
  if (target) {
    emit('report-resource', target)
  }
}

// 拦截正文中的 @ 提及胶囊与安全外链点击：提及跳转作者主页，外链改由桌面系统浏览器打开。
// 从已净化的 HTML 取回图鉴短码，由阅读页决定如何打开详情。
function openCodex(target: HTMLElement | null): boolean {
  const token = target?.closest('[data-forum-codex]')?.getAttribute('data-forum-codex')
  const item = token && parseCodexToken(token)
  if (!item || props.previewBindings) return false
  emit('open-codex', item)
  return true
}

function handleMarkdownClick(event: MouseEvent): void {
  const target = event.target as HTMLElement | null
  if (openCodex(target)) {
    event.preventDefault()
    return
  }
  const mentionEl = target?.closest('[data-forum-mention]') as HTMLElement | null
  if (mentionEl) {
    event.preventDefault()
    const userId = Number(mentionEl.getAttribute('data-forum-mention') || '0')
    if (Number.isSafeInteger(userId) && userId > 0) {
      emit('open-author', userId)
    }
    return
  }
  const anchor = target?.closest('a[data-forum-link]') as HTMLAnchorElement | null
  if (!anchor) return
  event.preventDefault()
  const href = anchor.getAttribute('data-forum-link') || anchor.getAttribute('href') || ''
  if (/^https?:\/\//i.test(href)) {
    BrowserOpenURL(href)
  }
}

interface PreviewSlotCard {
  readonly kind: 'blueprint' | 'mod' | 'save' | 'image' | 'video' | 'unbound'
  readonly kindLabel: string
  readonly title: string
  readonly parts: readonly {readonly text: string; readonly mono?: boolean}[]
  readonly unbound?: boolean
}

// 将源码分屏预览里的资源槽位解析为与正文阅读态同源的工坊附件条，避免裸露 [[resource:...]] 内部键名。
function resolvePreviewSlot(slot: string, bound: boolean): PreviewSlotCard {
  const b = props.previewBindings
  if (b?.blueprints[slot]) {
    const bp = b.blueprints[slot]
    return {
      kind: 'blueprint',
      kindLabel: '蓝图',
      title: bp.name || '未命名蓝图',
      parts: bp.mode === 'file'
        ? [{text: 'TXT 文件'}, ...((bp.file?.size ?? 0) > 0 ? [{text: formatFileSize(bp.file?.size ?? 0), mono: true}] : [])]
        : [{text: '内联编码'}, {text: `${bp.blueprintCode?.length ?? 0} 字符`, mono: true}],
    }
  }
  if (b?.mods[slot]) {
    const mod = b.mods[slot]
    const coord = [mod.namespace, mod.packageName].filter(Boolean).join('/')
    return {
      kind: 'mod',
      kindLabel: '模组',
      title: mod.label || coord || '模组资源',
      parts: mod.mode === 'file'
        ? [{text: 'ZIP 压缩包'}, ...((mod.file?.size ?? 0) > 0 ? [{text: formatFileSize(mod.file?.size ?? 0), mono: true}] : [])]
        : [coord ? {text: coord, mono: true} : {text: 'Thunderstore'}, mod.version ? {text: `v${mod.version}`, mono: true} : {text: '最新版'}],
    }
  }
  if (b?.saves[slot]) {
    return {
      kind: 'save',
      kindLabel: '存档',
      title: b.saves[slot].name,
      parts: [{text: 'DSV 主存档'}, ...(b.saves[slot].size > 0 ? [{text: formatFileSize(b.saves[slot].size), mono: true}] : [])],
    }
  }
  if (b?.videos[slot]) {
    return {
      kind: 'video',
      kindLabel: '视频',
      title: b.videos[slot].name,
      parts: [{text: 'MP4 视频'}, ...(b.videos[slot].size > 0 ? [{text: formatFileSize(b.videos[slot].size), mono: true}] : [])],
    }
  }
  if (b && isImageResourceSlot(slot) && b.images[slot]) {
    const img = b.images[slot]
    return {
      kind: 'image',
      kindLabel: '图片',
      title: img.name,
      parts: img.size > 0 ? [{text: formatFileSize(img.size), mono: true}] : [],
    }
  }
  if (b && isNumericResourceSlot(slot) && b.remote?.[slot]) {
    const res = b.remote[slot]
    const size = res.size ?? 0
    if (res.type === 'blueprint') {
      return {
        kind: 'blueprint',
        kindLabel: '蓝图',
        title: res.name || '已附带蓝图',
        parts: res.source === 'inline' ? [{text: '内联编码'}] : [{text: 'TXT 文件'}, ...(size > 0 ? [{text: formatFileSize(size), mono: true}] : [])],
      }
    }
    if (res.type === 'mod') {
      const coord = [res.namespace, res.packageName].filter(Boolean).join('/')
      return {
        kind: 'mod',
        kindLabel: '模组',
        title: res.name || coord || '已附带模组',
        parts: res.source === 'thunderstore'
          ? [coord ? {text: coord, mono: true} : {text: 'Thunderstore'}, res.version ? {text: `v${res.version}`, mono: true} : {text: '最新版'}]
          : [{text: 'ZIP 压缩包'}, ...(size > 0 ? [{text: formatFileSize(size), mono: true}] : [])],
      }
    }
    if (res.type === 'save') {
      return {
        kind: 'save',
        kindLabel: '存档',
        title: res.name || '已附带存档',
        parts: [{text: 'DSV 主存档'}, ...(size > 0 ? [{text: formatFileSize(size), mono: true}] : [])],
      }
    }
    return {
      kind: res.type === 'video' ? 'video' : 'image',
      kindLabel: res.type === 'video' ? '视频' : '图片',
      title: res.name || '已附带媒体',
      parts: size > 0 ? [{text: formatFileSize(size), mono: true}] : [],
    }
  }
  return {
    kind: 'unbound',
    kindLabel: bound ? '资源' : '未绑定',
    title: bound ? `已绑定资源 (${slot})` : `未绑定资源槽位 (${slot})`,
    parts: [{text: slot, mono: true}],
    unbound: !bound,
  }
}

function columnGridStyle(leftRatio: number): Record<string, string> {
  const left = Math.min(75, Math.max(25, Math.round(leftRatio || 50)))
  return {
    '--forum-col-left': `${left}fr`,
    '--forum-col-right': `${100 - left}fr`,
  }
}

function handleMarkdownKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Enter' && event.key !== ' ') return
  const target = event.target as HTMLElement | null
  if (openCodex(target)) {
    event.preventDefault()
    return
  }
  const mentionEl = target?.closest('[data-forum-mention]') as HTMLElement | null
  if (!mentionEl) return
  event.preventDefault()
  const userId = Number(mentionEl.getAttribute('data-forum-mention') || '0')
  if (Number.isSafeInteger(userId) && userId > 0) {
    emit('open-author', userId)
  }
}
</script>

<template>
  <!-- ~ 论坛正文阅读渲染器 -->
  <!-- * 说明：Markdown 帖全文解析并按 bodyBlocks 确认位置插入资源卡；旧版纯文本帖按原文+底部附件列表渲染 -->
  <!-- * 交互：点击外链由系统浏览器打开，点击资源卡触发复制/导入/市场/举报 -->
  <!-- * 边界：HTML 片段已经 DOMPurify 净化，禁用原始 HTML 与外部图片直连 -->
  <div ref="rootRef" class="forum-body-renderer" @click="handleMarkdownClick" @keydown="handleMarkdownKeydown">
    <template v-if="isMarkdown">
      <template v-for="(segment, index) in segments" :key="`${segment.kind}-${index}`">
        <!-- ~ 正文双栏排版块 -->
        <!-- * 说明：阅读态与源码预览态共享同一无框 CSS Grid 双栏布局，栏内可混排文字、列表、代码与图片/资源卡 -->
        <!-- * 边界：窄视口下自动折行成单列，避免栏宽过窄导致图片或表格挤压 -->
        <div
          v-if="segment.kind === 'columns'"
          class="forum-columns-block"
          :style="columnGridStyle(segment.leftRatio)"
        >
          <div
            v-for="(colItems, colIdx) in segment.columns"
            :key="colIdx"
            class="forum-column-cell"
          >
            <template v-for="(leaf, leafIdx) in colItems" :key="`${leaf.kind}-${leafIdx}`">
              <div v-if="leaf.kind === 'html'" class="forum-markdown-prose" v-html="leaf.html" />
              <div
                v-else-if="leaf.kind === 'slot'"
                class="forum-preview-resource"
                :class="{'is-unbound': !leaf.bound}"
              >
                <template v-for="card in [resolvePreviewSlot(leaf.slot, leaf.bound)]" :key="leaf.slot">
                  <span class="preview-res-glyph" aria-hidden="true">
                    <FileCode2 v-if="card.kind === 'blueprint'" :size="17" :stroke-width="1.65" />
                    <Package v-else-if="card.kind === 'mod'" :size="17" :stroke-width="1.65" />
                    <FileArchive v-else-if="card.kind === 'save'" :size="17" :stroke-width="1.65" />
                    <Film v-else-if="card.kind === 'video'" :size="17" :stroke-width="1.65" />
                    <ImageIcon v-else-if="card.kind === 'image'" :size="17" :stroke-width="1.65" />
                    <AlertTriangle v-else :size="16" :stroke-width="1.75" />
                  </span>
                  <div class="preview-res-body">
                    <div class="preview-res-title" :title="card.title">{{ card.title }}</div>
                    <div class="preview-res-meta">
                      <span class="preview-meta-kind">{{ card.kindLabel }}</span>
                      <template v-for="(part, pIdx) in card.parts" :key="pIdx">
                        <span class="preview-meta-dot" aria-hidden="true">·</span>
                        <span :class="{'type-mono': part.mono}">{{ part.text }}</span>
                      </template>
                    </div>
                  </div>
                </template>
              </div>
              <ForumResourceCard
                v-else-if="leaf.kind === 'resource'"
                :resource-id="leaf.resourceId"
                :state="leaf.state"
                :resource="leaf.resource"
                :busy-action="busyAction"
                :resolve-image-url="resolveImageUrl"
                :hide-report-button="hideReportButton"
                :collapsible-blueprint-preview="effectiveCollapsibleBlueprintPreview"
                external-lightbox
                @preview-image="openBodyImageLightbox"
                @copy-blueprint="emit('copy-blueprint', $event)"
                @import-blueprint="emit('import-blueprint', $event)"
                @import-save="emit('import-save', $event)"
                @import-mod="emit('import-mod', $event)"
                @open-thunderstore="emit('open-thunderstore', $event)"
                @report-resource="emit('report-resource', $event)"
              />
            </template>
          </div>
        </div>
        <div v-else-if="segment.kind === 'html'" class="forum-markdown-prose" v-html="segment.html" />
        <div
          v-else-if="segment.kind === 'slot'"
          class="forum-preview-resource"
          :class="{'is-unbound': !segment.bound}"
        >
          <template v-for="card in [resolvePreviewSlot(segment.slot, segment.bound)]" :key="segment.slot">
            <span class="preview-res-glyph" aria-hidden="true">
              <FileCode2 v-if="card.kind === 'blueprint'" :size="17" :stroke-width="1.65" />
              <Package v-else-if="card.kind === 'mod'" :size="17" :stroke-width="1.65" />
              <FileArchive v-else-if="card.kind === 'save'" :size="17" :stroke-width="1.65" />
              <Film v-else-if="card.kind === 'video'" :size="17" :stroke-width="1.65" />
              <ImageIcon v-else-if="card.kind === 'image'" :size="17" :stroke-width="1.65" />
              <AlertTriangle v-else :size="16" :stroke-width="1.75" />
            </span>
            <div class="preview-res-body">
              <div class="preview-res-title" :title="card.title">{{ card.title }}</div>
              <div class="preview-res-meta">
                <span class="preview-meta-kind">{{ card.kindLabel }}</span>
                <template v-for="(part, pIdx) in card.parts" :key="pIdx">
                  <span class="preview-meta-dot" aria-hidden="true">·</span>
                  <span :class="{'type-mono': part.mono}">{{ part.text }}</span>
                </template>
              </div>
            </div>
          </template>
        </div>
        <!-- ~ 网页与收集表阅读插槽 -->
        <!-- * 说明：阅读页通过具名插槽挂载完整交互卡片；源码分屏预览态走默认回退展示收起态安全条与题目结构 -->
        <slot v-else-if="segment.kind === 'embed'" name="embed" :segment="segment">
          <ForumEmbedCard
            :state="'state' in segment ? segment.state : 'visible'"
            :embed="segment.embed"
            :preview-only="Boolean(previewBindings)"
          />
        </slot>
        <slot v-else-if="segment.kind === 'survey'" name="survey" :segment="segment">
          <ForumSurveyCard
            :state="'state' in segment ? segment.state : 'visible'"
            :survey="'surveyId' in segment ? segment.survey : undefined"
            :preview-draft="!('surveyId' in segment) && segment.survey ? {...segment.survey, ...(('update' in segment ? segment.update : undefined) ?? {})} : undefined"
          />
        </slot>
        <ForumResourceCard
          v-else
          :resource-id="segment.resourceId"
          :state="segment.state"
          :resource="segment.resource"
          :busy-action="busyAction"
          :resolve-image-url="resolveImageUrl"
          :hide-report-button="hideReportButton"
          :collapsible-blueprint-preview="effectiveCollapsibleBlueprintPreview"
          external-lightbox
          @preview-image="openBodyImageLightbox"
          @copy-blueprint="emit('copy-blueprint', $event)"
          @import-blueprint="emit('import-blueprint', $event)"
          @import-save="emit('import-save', $event)"
          @import-mod="emit('import-mod', $event)"
          @open-thunderstore="emit('open-thunderstore', $event)"
          @report-resource="emit('report-resource', $event)"
        />
      </template>
    </template>

    <template v-else>
      <div class="forum-plain-body">{{ body }}</div>
      <div v-if="resources && resources.length > 0" class="forum-legacy-attachments">
        <div class="legacy-title">附带资源</div>
        <ForumResourceCard
          v-for="item in resources"
          :key="item.id"
          :resource-id="item.id"
          state="visible"
          :resource="item"
          :busy-action="busyAction"
          :resolve-image-url="resolveImageUrl"
          :hide-report-button="hideReportButton"
          :collapsible-blueprint-preview="effectiveCollapsibleBlueprintPreview"
          external-lightbox
          @preview-image="openBodyImageLightbox"
          @copy-blueprint="emit('copy-blueprint', $event)"
          @import-blueprint="emit('import-blueprint', $event)"
          @import-save="emit('import-save', $event)"
          @import-mod="emit('import-mod', $event)"
          @open-thunderstore="emit('open-thunderstore', $event)"
          @report-resource="emit('report-resource', $event)"
        />
      </div>
    </template>

    <CommunityImageLightbox
      v-if="galleryLightboxImages.length > 0"
      v-model:show="bodyLightboxOpen"
      v-model:index="bodyLightboxIndex"
      :images="galleryLightboxImages"
      @report="handleBodyLightboxReport"
    />
  </div>
</template>

<style scoped lang="scss">
// =============== 正文双栏排版块（阅读态与源码预览态） ===============
.forum-columns-block {
  display: grid;
  grid-template-columns: minmax(0, var(--forum-col-left, 50fr)) minmax(0, var(--forum-col-right, 50fr));
  gap: 20px;
  align-items: start;
  margin: 14px 0;
}

.forum-column-cell {
  min-width: 0;

  > :first-child {
    margin-top: 0;
  }

  > :last-child {
    margin-bottom: 0;
  }

  :deep(.forum-markdown-prose:first-child > *:first-child) {
    margin-top: 0;
  }

  :deep(.forum-markdown-prose:last-child > *:last-child) {
    margin-bottom: 0;
  }

  :deep(.forum-media-block) {
    margin: 10px 0;
  }

  > :deep(.forum-media-block:first-child) {
    margin-top: 0;
  }

  > :deep(.forum-media-block:last-child) {
    margin-bottom: 0;
  }
}

@media (max-width: 640px) {
  .forum-columns-block {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
}

.forum-preview-resource {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 12px 0;
  padding: 10px 14px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel);

  &.is-unbound {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);

    .preview-res-glyph {
      color: var(--ds-warning);
    }
  }
}

.preview-res-glyph {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  color: var(--ds-text-secondary);
  flex-shrink: 0;
}

.preview-res-body {
  flex: 1;
  min-width: 0;
}

.preview-res-title {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.preview-res-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  overflow: hidden;
  white-space: nowrap;
}

.preview-meta-kind {
  color: var(--ds-text-secondary);
  font-weight: 500;
}

.preview-meta-dot {
  opacity: 0.45;
}
.forum-plain-body {
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.75;
  font-size: 14px;
  color: var(--ds-text-primary);
}

.forum-legacy-attachments {
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--ds-border-subtle);
}

.legacy-title {
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.forum-markdown-prose {
  font-size: 14px;
  line-height: 1.75;
  color: var(--ds-text-primary);
  word-break: break-word;

  :deep(h1),
  :deep(h2),
  :deep(h3),
  :deep(h4) {
    margin: 18px 0 8px;
    font-weight: 700;
    line-height: 1.4;
    color: var(--ds-text-primary);
    scroll-margin-top: 72px;
  }

  :deep(h1) { font-size: 20px; }
  :deep(h2) { font-size: 17px; }
  :deep(h3) { font-size: 15px; }

  :deep(p) {
    margin: 0 0 10px;
  }

  :deep(p:last-child) {
    margin-bottom: 0;
  }

  :deep(ul),
  :deep(ol) {
    margin: 6px 0 10px;
    padding-left: 22px;
  }

  :deep(ul) { list-style: disc; }
  :deep(ol) { list-style: decimal; }

  :deep(blockquote) {
    margin: 10px 0;
    padding: 6px 12px;
    border-left: 3px solid var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-secondary);
  }

  :deep(code) {
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--ds-active-bg);
    font-family: var(--ds-font-mono);
    font-size: 12.5px;
  }

  :deep(pre) {
    margin: 10px 0;
    padding: 12px 14px;
    border-radius: 6px;
    border: 1px solid var(--ds-border-subtle);
    background: var(--ds-bg-panel);
    overflow-x: auto;

    code {
      padding: 0;
      background: transparent;
      font-size: 12.5px;
      line-height: 1.6;
    }
  }

  :deep(hr) {
    margin: 14px 0;
    border: none;
    border-top: 1px solid var(--ds-border-subtle);
  }

  :deep(a) {
    color: var(--ds-brand);
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: pointer;

    &:hover {
      opacity: 0.82;
    }
  }

  :deep(.forum-mention) {
    display: inline-block;
    padding: 0 3px;
    margin: 0 1px 0 0;
    border-radius: 3px;
    background: transparent;
    color: var(--ds-mention-text);
    font-weight: 600;
    line-height: 1.45;
    white-space: nowrap;
    text-decoration: underline;
    text-decoration-color: var(--ds-mention-underline);
    text-underline-offset: 3px;
    text-decoration-thickness: 1px;
    cursor: pointer;
    transition: background-color 140ms ease, color 140ms ease, text-decoration-color 140ms ease;

    &:hover {
      background: var(--ds-mention-hover-bg);
      text-decoration-color: var(--ds-mention-underline-hover);
    }

    &:focus-visible {
      outline: 1.5px solid var(--ds-brand);
      outline-offset: 1px;
    }

    &.is-self {
      padding: 0 5px;
      background: var(--ds-mention-self-bg);
      text-decoration: none;
    }

    &.is-unavailable {
      padding: 0 1px;
      background: transparent;
      color: var(--ds-text-muted);
      font-weight: 400;
      text-decoration: none;
      cursor: default;

      &:hover {
        background: transparent;
        text-decoration: none;
      }
    }
  }

  :deep(.forum-emoji-only-line) {
    line-height: 1.3;
  }

  :deep(.forum-emoji) {
    display: inline-block;
    width: 24px;
    height: 24px;
    margin: 0 2px;
    vertical-align: -6px;
    object-fit: contain;
    user-select: none;

    &.is-large {
      width: 56px;
      height: 56px;
      margin: 2px 6px 2px 0;
      vertical-align: middle;
    }
  }

  :deep(.forum-emoji-fallback) {
    display: inline-block;
    padding: 0 3px;
    border-radius: 3px;
    background: var(--ds-hover-bg);
    color: var(--ds-text-muted);
    font-size: 12.5px;
    line-height: 1.45;
  }

  :deep(.forum-codex) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    vertical-align: -3px;
    margin: 0 2px;
    padding: 1px 6px 1px 4px;
    border: 1px solid var(--ds-border-default);
    border-radius: 3px;
    background: var(--ds-bg-panel);
    color: var(--ds-text-primary);
    font-size: 12.5px;
    font-weight: 500;
    line-height: 1.4;
    white-space: nowrap;
    user-select: none;
    transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

    &.is-mode-icon {
      padding: 1px 3px;
      vertical-align: -5px;
    }

    &.is-kind-achievement {
      border-color: var(--ds-warning-border);
      background: var(--ds-warning-bg);
    }

    &.is-interactive {
      cursor: pointer;

      &:hover {
        border-color: var(--ds-brand);
        background: var(--ds-active-bg);
      }

      &:focus-visible {
        outline: 1.5px solid var(--ds-brand);
        outline-offset: 1px;
      }
    }
  }

  :deep(.forum-codex-icon) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    background-repeat: no-repeat;
    pointer-events: none;

    &.is-monochrome {
      background: var(--ds-text-primary);
      mask-repeat: no-repeat;
      -webkit-mask-repeat: no-repeat;
    }

    &.is-achievement {
      color: var(--ds-warning);
    }

    &.is-fallback {
      font-size: 12px;
      line-height: 1;
      color: var(--ds-text-muted);
    }
  }

  :deep(.forum-codex-label) {
    line-height: 1.35;
  }

  :deep(table) {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
    margin: 10px 0;
    font-size: 13px;

    @for $w from 40 through 99 {
      &[data-table-width='#{$w}'] {
        width: #{$w * 1%};
      }
    }

    th, td {
      padding: 7px 10px;
      border: 1px solid var(--ds-border-default);
      text-align: left;
      vertical-align: top;
      overflow-wrap: anywhere;

      &[data-cell-align='center'] {
        text-align: center;
      }

      &[data-cell-align='right'] {
        text-align: right;
      }

      &[data-cell-valign='middle'] {
        vertical-align: middle;
      }

      &[data-cell-valign='bottom'] {
        vertical-align: bottom;
      }
    }

    th {
      background: var(--ds-bg-panel);
      font-weight: 600;
    }

    :is(th, td)[data-cell-bg] {
      background: var(--forum-table-bg);
    }
  }
}
</style>
