import {computed, type Ref} from 'vue'
import type {DetailResourceNavItem, DetailResourceSummaryItem} from '../../components/forum/detail/forum-detail-toc.vue'
import type {ForumPostDetail} from '../../types/forum'
import {replaceForumMentionsWithPlainText} from '../../utils/forum/forum-markdown'

// =============== 正文阅读统计与附件摘要 ===============
// 说明：摘要按固定类别顺序统计，目录按正文出现顺序去重后补充未嵌入的附件。两者都排除独立封面。
const resourceKindLabels: Record<string, string> = {
  blueprint: '蓝图',
  save: '存档',
  mod: '模组',
  video: '视频',
  image: '图片',
}

export function useForumArticleSummary(postDetail: Readonly<Ref<ForumPostDetail | null>>) {
  const articleWordCount = computed(() => {
    const raw = postDetail.value?.body || ''
    if (!raw) return 0
    return replaceForumMentionsWithPlainText(raw, postDetail.value?.mentions)
      .replace(/\[\[resource:[^\]]+\]\]/g, '')
      .replace(/```[\s\S]*?```/g, (block) => block.replace(/```[^\n]*\n?|\n?```/g, ''))
      .replace(/[#>*`~\-[\]()]/g, '')
      .replace(/\s+/g, '')
      .length
  })

  const articleReadMinutes = computed(() => (
    articleWordCount.value > 0 ? Math.max(1, Math.ceil(articleWordCount.value / 360)) : 1
  ))

  const articleResourceSummary = computed<DetailResourceSummaryItem[]>(() => {
    const detail = postDetail.value
    if (!detail?.resources?.length) return []
    const order = ['blueprint', 'save', 'mod', 'video', 'image']
    const counts = new Map<string, number>()
    for (const res of detail.resources) {
      if (detail.coverResourceId && res.id === detail.coverResourceId) continue
      const key = res.type || 'other'
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
    const items: DetailResourceSummaryItem[] = []
    for (const key of order) {
      const count = counts.get(key) ?? 0
      if (count > 0) {
        items.push({key, label: resourceKindLabels[key] || key, count})
      }
    }
    return items
  })

  const articleResourceBannerText = computed(() => (
    articleResourceSummary.value
      .map((item) => `${item.label}${item.count > 1 ? ` ×${item.count}` : ''}`)
      .join(' · ')
  ))

  // =============== 详情目录多资源分项清单与多蓝图计数 ===============
  // 说明：按正文块出现顺序收集所有可见非图片主要资源（蓝图/视频/模组/存档），供目录「附带资源」点击精准滚到对应卡片；
  //       同时统计主帖可见蓝图份数，>= 2 份时自动开启防崩折叠保护。
  const articleResourceNavItems = computed<DetailResourceNavItem[]>(() => {
    const detail = postDetail.value
    if (!detail?.resources?.length) return []
    const byId = new Map(detail.resources.map((res) => [res.id, res]))
    const ordered: DetailResourceNavItem[] = []
    const seen = new Set<number>()
    const pushResource = (id: number) => {
      if (seen.has(id) || (detail.coverResourceId && id === detail.coverResourceId)) return
      const res = byId.get(id)
      if (!res || res.type === 'image') return
      seen.add(id)
      ordered.push({
        id: res.id,
        type: res.type,
        kindLabel: resourceKindLabels[res.type] || '附件',
        label: res.name || `${resourceKindLabels[res.type] || '资源'} #${res.id}`,
      })
    }
    for (const blk of detail.bodyBlocks ?? []) {
      if (blk.state === 'visible' && typeof blk.resourceId === 'number' && blk.resourceId > 0) {
        pushResource(blk.resourceId)
      }
    }
    for (const res of detail.resources) {
      pushResource(res.id)
    }
    return ordered
  })

  const postBlueprintCount = computed(() => (
    articleResourceNavItems.value.filter((item) => item.type === 'blueprint').length
  ))

  return {
    articleWordCount,
    articleReadMinutes,
    articleResourceSummary,
    articleResourceBannerText,
    articleResourceNavItems,
    postBlueprintCount,
  }
}
