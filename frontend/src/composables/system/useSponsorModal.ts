import {readonly, ref, type Ref} from 'vue'

// =============== 全局赞助弹窗 ===============
// 说明：主布局与各页面共享同一份显隐状态，调用方只读订阅，通过下列动作更新。
const modalOpen = ref(false)
export const sponsorModalOpen: Readonly<Ref<boolean>> = readonly(modalOpen)

/** 从任意入口唤起主布局中的赞助弹窗。 */
export function openSponsorModal(): void {
  modalOpen.value = true
}

/** 关闭弹窗时保留尚未被致谢页接收的请求。 */
export function closeSponsorModal(): void {
  modalOpen.value = false
}

/** 常驻入口再次点击时收起已打开的弹窗。 */
export function toggleSponsorModal(): void {
  modalOpen.value = !modalOpen.value
}

// =============== 致谢页的一次性请求 ===============
// 说明：路由跳转由调用方处理。仅「我的致谢」需要在页面挂载或停留期间额外打开浮卡。
export type SponsorCreditsTarget = 'wall' | 'my'

const pendingOverlay = ref<'my' | null>(null)
export const pendingCreditsOverlay: Readonly<Ref<'my' | null>> = readonly(pendingOverlay)

/** 关闭赞助弹窗并交接目标，选择致谢墙时撤销此前的署名管理请求。 */
export function requestCreditsFromSponsor(target: SponsorCreditsTarget = 'wall'): SponsorCreditsTarget {
  closeSponsorModal()
  pendingOverlay.value = target === 'my' ? 'my' : null
  return target
}

/** 由致谢页读取后立即清空，避免挂载和监听回调重复打开浮卡。 */
export function consumePendingCreditsOverlay(): 'my' | null {
  const target = pendingOverlay.value
  pendingOverlay.value = null
  return target
}

const sponsorModal = {
  sponsorModalOpen,
  pendingCreditsOverlay,
  openSponsorModal,
  closeSponsorModal,
  toggleSponsorModal,
  requestCreditsFromSponsor,
  consumePendingCreditsOverlay,
} as const

/** 供布局和页面统一解构共享状态与操作。 */
export function useSponsorModal(): typeof sponsorModal {
  return sponsorModal
}
