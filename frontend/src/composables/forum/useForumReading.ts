import {ref, watch, watchPostEffect, type Ref} from 'vue'
import {useOwnsThemeKeys} from '../../services/theme/port'
import {buildOutlineTree, type DocOutlineHeading} from '../../utils/forum/forum-outline'
import type {DetailSectionAnchor} from '../../components/forum/detail/forum-detail-toc.vue'
import type {useForumState} from './useForumState'

type ReadingState = Pick<ReturnType<typeof useForumState>,
  'viewMode' | 'currentPostId' | 'postDetail' | 'detailPrivateMeta' | 'replies' | 'focusedReplyId' | 'childThreadsRevision'
>

type ElementRef<T extends HTMLElement = HTMLElement> = Readonly<Ref<T | null>>

interface ReadingElements {
  detailScrollRef: ElementRef
  editorialStageRef: ElementRef
  detailMainContentRef: ElementRef
  articleHeader: ElementRef
  articleBodyRef: ElementRef
  repliesHeading: ElementRef<HTMLHeadingElement>
  composerSectionRef: ElementRef
}

// =============== 详情阅读舞台与目录 ===============
// 说明：侧栏、窄屏目录和吸顶标题共用一套阅读进度，按实际渲染的正文与回复节点定位。
// 边界：保活页面各自持有 DOM 引用，切帖过渡期间跳过正在退场的节点。
const DETAIL_COMPACT_BREAKPOINT = 900
const RESOURCE_SELECTOR = '.forum-game-card, .forum-media-block, .forum-legacy-attachments'

export function useForumReading(forum: ReadingState, elements: ReadingElements, hasResources: () => boolean) {
  const ownsKeys = useOwnsThemeKeys()
  const {viewMode, currentPostId, postDetail, detailPrivateMeta, replies, focusedReplyId, childThreadsRevision} = forum
  const {
    detailScrollRef, editorialStageRef, detailMainContentRef,
    articleHeader, articleBodyRef, repliesHeading, composerSectionRef,
  } = elements
  const isCompactDetail = ref(false)
  const tocDrawerOpen = ref(false)
  const isDetailScrollable = ref(false)
  const showBackToTop = ref(false)
  const titlePinned = ref(false)
  const articleHeadings = ref<DocOutlineHeading[]>([])
  const activeTocAnchorId = ref('article-top')
  const readingProgress = ref(0)

  let scrollRafId = 0

  // 监听阅读舞台实际宽度，与 CSS @container editorial-stage (max-width: 900px) 保持完全一致。
  watch(editorialStageRef, (stageEl, _, onCleanup) => {
    if (!stageEl) return
    const syncWidth = (width: number) => {
      const compact = width > 0 && width <= DETAIL_COMPACT_BREAKPOINT
      if (isCompactDetail.value !== compact) {
        isCompactDetail.value = compact
        if (!compact) {
          tocDrawerOpen.value = false
        }
      }
      handleDetailScroll()
    }
    syncWidth(stageEl.clientWidth)
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver((entries) => {
      const width = entries[0]?.contentRect.width ?? stageEl.clientWidth
      syncWidth(width)
    })
    observer.observe(stageEl)
    onCleanup(() => observer.disconnect())
  }, {flush: 'post'})

  // 窄屏目录抽屉开启时支持按 Escape 快速关闭。
  watch(tocDrawerOpen, (open, _, onCleanup) => {
    if (!open) return
    const handleKeydown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && ownsKeys()) {
        tocDrawerOpen.value = false
      }
    }
    window.addEventListener('keydown', handleKeydown)
    onCleanup(() => window.removeEventListener('keydown', handleKeydown))
  })

  // 整个篇首移出阅读区后才出现紧凑栏；封面、长标题和窗口缩放都会改变这个边界。
  watch([detailScrollRef, articleHeader], ([root, header], _, onCleanup) => {
    titlePinned.value = false
    if (!root || !header || header.closest('[inert]')) return
    const observer = new IntersectionObserver(([entry]) => {
      titlePinned.value = !entry.isIntersecting && entry.rootBounds !== null
        && entry.boundingClientRect.bottom <= entry.rootBounds.top
    }, {root})
    observer.observe(header)
    onCleanup(() => observer.disconnect())
  }, {flush: 'post'})

  // =============== 阅读进度与目录定位 ===============
  // 说明：滚动接近底部时优先标记讨论区和回复框，私读视图只定位正文。
  function updateReadingTelemetry(): void {
    const root = detailScrollRef.value
    if (!root) {
      showBackToTop.value = false
      isDetailScrollable.value = false
      readingProgress.value = 0
      activeTocAnchorId.value = 'article-top'
      return
    }

    const scrollTop = root.scrollTop
    showBackToTop.value = scrollTop > 120

    const maxScroll = Math.max(0, root.scrollHeight - root.clientHeight)
    isDetailScrollable.value = maxScroll > 8
    readingProgress.value = maxScroll <= 8
      ? 0
      : Math.min(100, Math.max(0, Math.round((scrollTop / maxScroll) * 100)))

    if (scrollTop > 24 && maxScroll > 48 && scrollTop >= maxScroll - 24) {
      if (composerSectionRef.value && !detailPrivateMeta.value) {
        activeTocAnchorId.value = 'article-composer'
        return
      }
      if (repliesHeading.value && !detailPrivateMeta.value) {
        activeTocAnchorId.value = 'article-replies'
        return
      }
    }

    const thresholdY = root.getBoundingClientRect().top + 96

    if (composerSectionRef.value && !detailPrivateMeta.value) {
      if (composerSectionRef.value.getBoundingClientRect().top <= thresholdY) {
        activeTocAnchorId.value = 'article-composer'
        return
      }
    }

    if (repliesHeading.value && !detailPrivateMeta.value) {
      if (repliesHeading.value.getBoundingClientRect().top <= thresholdY) {
        activeTocAnchorId.value = 'article-replies'
        return
      }
    }

    if (articleHeadings.value.length > 0 && articleBodyRef.value) {
      for (let i = articleHeadings.value.length - 1; i >= 0; i -= 1) {
        const item = articleHeadings.value[i]
        const el = articleBodyRef.value.querySelector<HTMLElement>(`[data-article-heading="${item.id}"]`)
        if (el && el.getBoundingClientRect().top <= thresholdY) {
          activeTocAnchorId.value = item.id
          return
        }
      }
      // 位于正文首段且尚未滚过首个标题时，高亮首个标题作为当前阅读段。
      activeTocAnchorId.value = articleHeadings.value[0].id
      return
    } else if (hasResources() && articleBodyRef.value) {
      const firstResource = articleBodyRef.value.querySelector<HTMLElement>(RESOURCE_SELECTOR)
      if (firstResource && firstResource.getBoundingClientRect().top <= thresholdY) {
        activeTocAnchorId.value = 'article-resources'
        return
      }
    }

    activeTocAnchorId.value = 'article-top'
  }

  function handleDetailScroll(): void {
    if (scrollRafId) return
    scrollRafId = requestAnimationFrame(() => {
      scrollRafId = 0
      updateReadingTelemetry()
    })
  }

  function scrollDetailToTop(): void {
    detailScrollRef.value?.scrollTo({top: 0, behavior: 'smooth'})
  }

  function jumpToReplies(): void {
    repliesHeading.value?.scrollIntoView({behavior: 'smooth', block: 'start'})
    repliesHeading.value?.focus({preventScroll: true})
  }

  function jumpToArticleHeading(heading: DocOutlineHeading): void {
    const el = articleBodyRef.value?.querySelector<HTMLElement>(`[data-article-heading="${heading.id}"]`)
    if (!el) return
    tocDrawerOpen.value = false
    el.scrollIntoView({behavior: 'smooth', block: 'start'})
    activeTocAnchorId.value = heading.id
  }

  // =============== 资源定位与短暂高亮 ===============
  // 说明：连续跳转时只保留最后一个资源的高亮，失活或卸载后终止计时。
  let resourceFlashTimer = 0
  let lastFlashedResourceEl: HTMLElement | null = null

  function clearResourceFlash(): void {
    if (resourceFlashTimer) {
      window.clearTimeout(resourceFlashTimer)
      resourceFlashTimer = 0
    }
    if (lastFlashedResourceEl) {
      lastFlashedResourceEl.classList.remove('is-resource-flash')
      lastFlashedResourceEl = null
    }
  }

  function jumpToDetailResource(resourceId: number): void {
    tocDrawerOpen.value = false
    const target = articleBodyRef.value?.querySelector<HTMLElement>(`[data-resource-id="${resourceId}"]`)
    if (!target) return
    target.scrollIntoView({behavior: 'smooth', block: 'center'})
    activeTocAnchorId.value = `resource-${resourceId}`
    clearResourceFlash()
    target.classList.add('is-resource-flash')
    lastFlashedResourceEl = target
    resourceFlashTimer = window.setTimeout(() => {
      clearResourceFlash()
    }, 1500)
  }

  function jumpToDetailSection(section: DetailSectionAnchor): void {
    tocDrawerOpen.value = false
    if (section === 'top') {
      scrollDetailToTop()
      activeTocAnchorId.value = 'article-top'
      return
    }
    if (section === 'resources') {
      const firstResource = articleBodyRef.value?.querySelector<HTMLElement>(RESOURCE_SELECTOR)
      if (firstResource) {
        firstResource.scrollIntoView({behavior: 'smooth', block: 'center'})
        activeTocAnchorId.value = 'article-resources'
      }
      return
    }
    if (section === 'replies') {
      jumpToReplies()
      activeTocAnchorId.value = 'article-replies'
      return
    }
    if (section === 'composer') {
      composerSectionRef.value?.scrollIntoView({behavior: 'smooth', block: 'start'})
      activeTocAnchorId.value = 'article-composer'
    }
  }

  // 正文渲染完成后扫描实际 Markdown 标题节点，确保目录与 DOM 一一对应并立即同步阅读进度。
  watchPostEffect(() => {
    const isDetail = viewMode.value === 'detail'
    const detail = postDetail.value
    const bodyEl = articleBodyRef.value
    if (!isDetail || !detail || !bodyEl) {
      if (!bodyEl?.closest('[inert]')) {
        articleHeadings.value = []
      }
      return
    }
    // 防止旧帖 280ms 退场期间新帖数据提前返回时误扫描旧帖 DOM。
    if (bodyEl.closest('[inert]') || detail.id !== currentPostId.value) return
    // 显式读取正文与回复计数以在内容变更后重新同步目录和进度。
    void detail.body
    void detail.bodyFormat
    void replies.value.length

    const nodes = bodyEl.querySelectorAll<HTMLElement>(
      '.forum-markdown-prose h1, .forum-markdown-prose h2, .forum-markdown-prose h3, .forum-markdown-prose h4',
    )
    const rawHeadings: Array<{id: string; level: number; text: string}> = []
    nodes.forEach((node, index) => {
      const text = (node.textContent || '').trim()
      if (!text) return
      const level = Math.min(4, Math.max(1, Number(node.tagName.slice(1)) || 2))
      const headingId = `article-h-${index}-${level}`
      node.setAttribute('data-article-heading', headingId)
      rawHeadings.push({id: headingId, level, text})
    })
    articleHeadings.value = buildOutlineTree(rawHeadings)
    updateReadingTelemetry()
  })

  // 等新帖根节点完成 out-in 过渡挂载后再将滚动位置归零，避免旧帖退场刚开始时瞬间跳回顶部。
  watch(detailMainContentRef, (mainEl) => {
    if (!mainEl || mainEl.closest('[inert]')) return
    if (detailScrollRef.value) {
      detailScrollRef.value.scrollTop = 0
    }
    updateReadingTelemetry()
  }, {flush: 'post'})

  // 回复分页与帖子正文独立返回，且可能在新帖 out-in 挂载前就绪；待非退场 DOM 渲染完成后再聚焦通知对应回复（含二级子回复）。
  watchPostEffect(() => {
    if (!focusedReplyId.value || !postDetail.value) return
    const mainEl = detailMainContentRef.value
    void articleBodyRef.value
    void replies.value.length
    void childThreadsRevision.value
    if (!mainEl || mainEl.closest('[inert]')) return
    const target = mainEl.querySelector<HTMLElement>(`[data-reply-id="${focusedReplyId.value}"]`)
    if (!target) return
    target.scrollIntoView({block: 'center'})
    target.focus({preventScroll: true})
  })

  // 说明：由工作区在关闭弹层后释放滚动帧和高亮定时器，保留保活页面的滚动位置。
  function clearReadingEffects(): void {
    if (scrollRafId) {
      cancelAnimationFrame(scrollRafId)
      scrollRafId = 0
    }
    clearResourceFlash()
  }

  return {
    isCompactDetail,
    tocDrawerOpen,
    isDetailScrollable,
    showBackToTop,
    titlePinned,
    articleHeadings,
    activeTocAnchorId,
    readingProgress,
    handleDetailScroll,
    scrollDetailToTop,
    jumpToReplies,
    jumpToArticleHeading,
    jumpToDetailResource,
    jumpToDetailSection,
    clearReadingEffects,
  }
}
