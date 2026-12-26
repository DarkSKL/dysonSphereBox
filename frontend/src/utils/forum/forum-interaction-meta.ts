import type {ForumAuthorSort, ForumCategory, ForumPostSort, ForumPostSummary} from '../../types/forum'

// =============== 论坛互动展示配置与计数格式化 ===============
// 说明：统一提供论坛广场/作者主页排序枚举文案、紧凑计数格式化与失效收藏提示文案，
//       确保列表、网格、详情、博主卡与我的收藏共享一致的展示口径。
// 边界：不持有响应式状态或网络请求；非法或负数计数统一回退为 0。

export interface ForumSortOption<T extends string> {
  readonly value: T
  readonly label: string
}

/** 论坛广场 6 项排序配置，严格对齐后端 GET /client/forum/posts sort 枚举。 */
export const FORUM_POST_SORT_OPTIONS: readonly ForumSortOption<ForumPostSort>[] = [
  {value: 'latest', label: '最新'},
  {value: 'hot', label: '热门'},
  {value: 'likes', label: '点赞最多'},
  {value: 'favorites', label: '收藏最多'},
  {value: 'views', label: '浏览最多'},
  {value: 'replies', label: '回复最多'},
]

/** 作者主页公开帖子 4 项排序配置。 */
export const FORUM_AUTHOR_SORT_OPTIONS: readonly ForumSortOption<ForumAuthorSort>[] = [
  {value: 'latest', label: '最新'},
  {value: 'likes', label: '点赞最多'},
  {value: 'replies', label: '回复最多'},
  {value: 'views', label: '浏览最多'},
]

// 说明：编辑器可选分类只带部分字段，按分类名称或编码映射与论坛列表一致的色调。
const categoryTonePalette = ['tone-brand', 'tone-emerald', 'tone-gold', 'tone-muted'] as const

export function resolveForumCategoryTone(category?: Partial<Pick<ForumCategory, 'id' | 'code' | 'name' | 'sort'>> | null): string {
  if (!category) return 'tone-muted'
  const code = (category.code || '').toLowerCase()
  const name = category.name || ''
  if (code.includes('guide') || name.includes('攻略') || name.includes('教程')) return 'tone-brand'
  if (code.includes('work') || code.includes('show') || name.includes('作品') || name.includes('蓝图')) return 'tone-emerald'
  if (code.includes('chat') || code.includes('talk') || name.includes('闲聊') || name.includes('交流')) return 'tone-muted'
  const index = Math.abs((category.id || 0) + (category.sort || 0)) % categoryTonePalette.length
  return categoryTonePalette[index]
}

/** 帖子、列表与回复的完整时间。无效时间保留原文，缺失时显示占位符。 */
export function formatForumDateTime(raw: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString('zh-CN', {
    hour12: false,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** 紧凑计数格式化：千级显示 1.2k，万级显示 1.2w，去冗余小数 .0，与社区视觉体系一致。 */
export function formatForumCount(value?: number): string {
  const num = Number.isFinite(value) && (value ?? 0) > 0 ? Math.floor(value ?? 0) : 0
  if (num >= 10000) {
    const raw = (num / 10000).toFixed(num >= 100000 ? 0 : 1)
    return `${raw.replace(/\.0$/, '')}w`
  }
  if (num >= 1000) {
    const raw = (num / 1000).toFixed(1)
    return `${raw.replace(/\.0$/, '')}k`
  }
  return String(num)
}

/** 千分位完整计数，用于悬浮 title 与无障碍读屏文案。 */
export function formatForumExactCount(value?: number): string {
  const num = Number.isFinite(value) && (value ?? 0) > 0 ? Math.floor(value ?? 0) : 0
  return num.toLocaleString('zh-CN')
}

/** 将后端 unavailableReason 映射为面向玩家的清晰提示文案。 */
export function formatFavoriteUnavailableText(reason?: string): string {
  if (reason === 'deleted') {
    return '该帖子已被删除'
  }
  return '该帖子已被隐藏或下架'
}

export type ForumPrimaryMetricKey = 'likes' | 'favorites' | 'views' | 'replies'

export interface ForumPrimaryMetricDisplay {
  readonly key: ForumPrimaryMetricKey
  readonly label: string
  readonly count: number
  readonly formatted: string
  readonly exact: string
  readonly activeTone: '' | 'liked' | 'favorited'
  readonly ariaLabel: string
  readonly title: string
}

/** 按广场排序口径确定列表行右上角主展示指标，避免与底部次要计数重复。 */
export function resolveForumPrimaryMetricKey(sort: ForumPostSort): ForumPrimaryMetricKey {
  if (sort === 'favorites') return 'favorites'
  if (sort === 'views') return 'views'
  if (sort === 'replies') return 'replies'
  return 'likes'
}

/** 生成列表行右上角机械数字主指标的展示结构与无障碍文案。 */
export function resolveForumPrimaryMetric(
  item: Pick<ForumPostSummary, 'viewCount' | 'likeCount' | 'favoriteCount' | 'replyCount' | 'liked' | 'favorited'>,
  sort: ForumPostSort,
): ForumPrimaryMetricDisplay {
  const key = resolveForumPrimaryMetricKey(sort)
  switch (key) {
    case 'favorites': {
      const count = item.favoriteCount ?? 0
      const exact = formatForumExactCount(count)
      return {
        key,
        label: '收藏',
        count,
        formatted: formatForumCount(count),
        exact,
        activeTone: item.favorited ? 'favorited' : '',
        ariaLabel: `${item.favorited ? '已收藏，' : ''}${exact} 次收藏`,
        title: `${item.favorited ? '已收藏 · ' : ''}收藏 ${exact}`,
      }
    }
    case 'views': {
      const count = item.viewCount ?? 0
      const exact = formatForumExactCount(count)
      return {
        key,
        label: '浏览',
        count,
        formatted: formatForumCount(count),
        exact,
        activeTone: '',
        ariaLabel: `${exact} 次浏览`,
        title: `浏览 ${exact}`,
      }
    }
    case 'replies': {
      const count = item.replyCount ?? 0
      const exact = formatForumExactCount(count)
      return {
        key,
        label: '回复',
        count,
        formatted: formatForumCount(count),
        exact,
        activeTone: '',
        ariaLabel: `${exact} 条回复`,
        title: `回复 ${exact}`,
      }
    }
    default: {
      const count = item.likeCount ?? 0
      const exact = formatForumExactCount(count)
      return {
        key: 'likes',
        label: '点赞',
        count,
        formatted: formatForumCount(count),
        exact,
        activeTone: item.liked ? 'liked' : '',
        ariaLabel: `${item.liked ? '已赞，' : ''}${exact} 次点赞`,
        title: `${item.liked ? '已赞 · ' : ''}点赞 ${exact}`,
      }
    }
  }
}
