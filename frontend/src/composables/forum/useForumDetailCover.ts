import {computed, nextTick, ref, watch, type Ref} from 'vue'
import type {CommunityLightboxImage} from '../../components/common/community-image-lightbox.vue'
import {buildForumMediaUrl} from '../../services/forum/forum'
import type {ForumPostDetail} from '../../types/forum'
import {useForumPresetUrl} from './useForumCoverPresets'

// =============== 详情封面与原图灯箱 ===============
// 说明：独立封面可查看原图，与正文可见图片重合时回退至预设封面。预设封面随主题切换，不进入灯箱。
// 边界：只维护当前组件的图片加载与重试状态，切帖和页面失活时由工作区统一关闭弹层。
export function useForumDetailCover(
  postDetail: Readonly<Ref<ForumPostDetail | null>>,
  detailCoverImgRef: Readonly<Ref<HTMLImageElement | null>>,
) {
  const detailPresetUrl = useForumPresetUrl()
  const detailCoverMatchesBodyBlock = computed(() => {
    const coverId = postDetail.value?.coverResourceId
    if (!coverId) return false
    return (postDetail.value?.bodyBlocks ?? []).some((blk) => blk.resourceId === coverId && blk.state === 'visible')
  })
  const detailCoverIsPreset = computed(() => (
    (!postDetail.value?.coverResourceId || detailCoverMatchesBodyBlock.value)
    && Boolean(postDetail.value?.coverPreset)
  ))
  const detailCoverUrl = computed(() => {
    const detail = postDetail.value
    if (!detail) return ''
    if (detail.coverResourceId && !detailCoverMatchesBodyBlock.value) {
      return buildForumMediaUrl(detail.coverResourceId)
    }
    if (detail.coverPreset) {
      return detailPresetUrl(detail.coverPreset)
    }
    return ''
  })
  const detailCoverFailed = ref(false)
  const detailCoverLoaded = ref(false)
  const detailCoverAttempt = ref(0)
  const detailCoverLightboxOpen = ref(false)
  const detailCoverLightboxImages = computed<CommunityLightboxImage[]>(() => {
    if (!detailCoverUrl.value || detailCoverFailed.value || detailCoverIsPreset.value) return []
    return [{
      id: postDetail.value?.coverResourceId ?? 'cover',
      src: detailCoverUrl.value,
      alt: '文章封面原图',
      title: postDetail.value ? `${postDetail.value.title} · 封面原图` : '文章封面',
    }]
  })
  const detailCoverRenderKey = computed(() => (
    detailCoverUrl.value ? `${detailCoverUrl.value}#${detailCoverAttempt.value}` : ''
  ))

  function syncCachedDetailCover(): void {
    const img = detailCoverImgRef.value
    if (img && img.complete && img.naturalWidth > 0) {
      detailCoverLoaded.value = true
    }
  }

  watch(detailCoverImgRef, () => {
    syncCachedDetailCover()
  })

  watch(detailCoverUrl, () => {
    detailCoverFailed.value = false
    detailCoverLoaded.value = false
    detailCoverAttempt.value = 0
    detailCoverLightboxOpen.value = false
    void nextTick(syncCachedDetailCover)
  })

  // 说明：仅在封面加载失败时变更图片键，正常刷新不重挂已显示的图片。
  function retryDetailCover(): void {
    if (detailCoverFailed.value && detailCoverUrl.value) {
      detailCoverFailed.value = false
      detailCoverLoaded.value = false
      detailCoverAttempt.value += 1
    }
  }

  return {
    detailCoverUrl,
    detailCoverIsPreset,
    detailCoverFailed,
    detailCoverLoaded,
    detailCoverRenderKey,
    detailCoverLightboxOpen,
    detailCoverLightboxImages,
    retryDetailCover,
  }
}
