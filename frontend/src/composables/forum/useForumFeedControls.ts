import {Bookmark, Check, Clock, Eye, Flame, MessageSquare, ThumbsUp} from '@lucide/vue'
import type {DropdownOption} from 'naive-ui'
import {computed, h, nextTick, ref} from 'vue'
import {FORUM_POST_SORT_OPTIONS, resolveForumPrimaryMetricKey} from '../../utils/forum/forum-interaction-meta'
import type {ForumPostSort} from '../../types/forum'
import {extractForumShareCode} from '../../utils/forum/forum-share'
import type {useForumState} from './useForumState'

type FeedControls = Pick<ReturnType<typeof useForumState>,
  'postsSort' | 'setPostsSort' | 'setPostsSearch' | 'submitPostsSearch' | 'applyPendingPosts'
>

// =============== 广场展示偏好与排序选项 ===============
// 说明：仅持久化列表或网格偏好，存储不可用时仍允许在本次会话切换。
type ForumPostsLayoutMode = 'list' | 'grid'

const POSTS_LAYOUT_STORAGE_KEY = 'dsbox.forum.postsLayout'

function readStoredPostsLayout(): ForumPostsLayoutMode {
  try {
    return window.localStorage.getItem(POSTS_LAYOUT_STORAGE_KEY) === 'grid' ? 'grid' : 'list'
  } catch {
    return 'list'
  }
}

const FORUM_POST_SORT_ICONS: Record<ForumPostSort, typeof Clock> = {
  latest: Clock,
  hot: Flame,
  likes: ThumbsUp,
  favorites: Bookmark,
  views: Eye,
  replies: MessageSquare,
}

// 说明：每个保活工作区独立维护布局，查询、防抖和分页仍交给论坛状态管理。
export function useForumFeedControls(forum: FeedControls, listScroll: () => HTMLElement | null | undefined) {
  const {postsSort} = forum
  const postsLayout = ref<ForumPostsLayoutMode>(readStoredPostsLayout())

  function setPostsLayout(mode: ForumPostsLayoutMode): void {
    if (postsLayout.value === mode) return
    postsLayout.value = mode
    try {
      window.localStorage.setItem(POSTS_LAYOUT_STORAGE_KEY, mode)
    } catch {
      // 浏览器存储不可用时仅保留当前会话状态。
    }
  }

  // =============== 广场帖子排序菜单（6 项排序）与列表主指标口径 ===============
  // 说明：将 6 项排序紧凑收纳在顶栏搜索框与视图切换之间，保持单行命令轨整洁不额外占用纵向内容高度；
  //       列表行右上角机械数字主指标随 postsSort 动态切换，底部次要指标自动隐藏该项以杜绝重复。
  const primaryMetricKey = computed(() => resolveForumPrimaryMetricKey(postsSort.value))

  const currentPostsSortLabel = computed(() => (
    FORUM_POST_SORT_OPTIONS.find((item) => item.value === postsSort.value)?.label ?? '最新'
  ))

  const postsSortMenuOptions = computed<DropdownOption[]>(() => (
    FORUM_POST_SORT_OPTIONS.map((item) => {
      const active = postsSort.value === item.value
      const SortIcon = FORUM_POST_SORT_ICONS[item.value]
      return {
        key: item.value,
        label: () => h(
          'span',
          {
            style: {
              display: 'inline-flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: '14px',
              minWidth: '88px',
              fontWeight: active ? '600' : '400',
              color: active ? 'var(--ds-brand)' : undefined,
            },
          },
          [
            h('span', item.label),
            h(Check, {
              size: 13,
              strokeWidth: 2.2,
              style: {
                opacity: active ? 1 : 0,
                color: 'var(--ds-brand)',
                flexShrink: 0,
              },
            }),
          ],
        ),
        icon: () => h(SortIcon, {
          size: 13.5,
          strokeWidth: 1.9,
          style: {
            color: active ? 'var(--ds-brand)' : 'var(--ds-text-muted)',
          },
        }),
      }
    })
  ))

  function handlePostsSortSelect(key: string | number): void {
    const matched = FORUM_POST_SORT_OPTIONS.find((item) => item.value === key)
    if (matched) {
      forum.setPostsSort(matched.value)
    }
  }

  // =============== 广场帖子搜索交互 ===============
  // 说明：同步顶部搜索输入框内容到论坛列表状态，支持防抖检索、回车即时提交与一键清空。
  function handlePostsSearchInput(event: Event): void {
    const target = event.target as HTMLInputElement
    forum.setPostsSearch(target.value)
  }

  // 先识别剪贴板完整文案，避免搜索框的关键词长度上限截断短链。
  function handlePostsSearchPaste(event: ClipboardEvent): void {
    const text = event.clipboardData?.getData('text/plain')
    if (!text || !extractForumShareCode(text)) return
    event.preventDefault()
    forum.setPostsSearch(text.replace(/[\r\n]+/g, ' '))
  }

  // 回车提交当前输入，中文输入法确认选词时保留默认行为。
  function handlePostsSearchSubmit(event: KeyboardEvent): void {
    if (event.isComposing) return
    event.preventDefault()
    forum.submitPostsSearch()
  }

  // 说明：静默更新由用户确认后再滚回顶部，遵循系统和盒子的减弱动效设置。
  async function applyListUpdate(): Promise<void> {
    if (!await forum.applyPendingPosts()) return
    await nextTick()
    const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      || Boolean(listScroll()?.closest('.ds-page-animations-off'))
    listScroll()?.scrollTo({top: 0, behavior: reduceMotion ? 'instant' : 'smooth'})
  }

  return {
    postsLayout,
    setPostsLayout,
    primaryMetricKey,
    currentPostsSortLabel,
    postsSortMenuOptions,
    handlePostsSortSelect,
    handlePostsSearchInput,
    handlePostsSearchPaste,
    handlePostsSearchSubmit,
    applyListUpdate,
  }
}
