<script setup lang="ts">
import {
  Award,
  Check,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Heart,
  LogIn,
  RefreshCw,
  SlidersHorizontal,
  X,
} from '@lucide/vue'
import {IconBrandQq} from '@tabler/icons-vue'
import {useMessage} from 'naive-ui'
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useRouter} from 'vue-router'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import {formatSponsorCents, useSponsorCard} from '../../composables/system/useSponsorCard'
import {useSponsorModal} from '../../composables/system/useSponsorModal'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {useThemeMode} from '../../composables/useThemeMode'
import {
  SPONSOR_MODAL_COPY,
  type SponsorCommunityGroup,
  type SponsorMissionSegment,
} from '../../data/sponsor-copy'
import type {SponsorSelection} from '../../types/sponsor'
import {getForumEmojiByKey, type ForumEmojiItem} from '../../utils/forum-emojis'
import {copyMultiplayerText} from '../../utils/multiplayer'
import {renderSponsorMarkdown} from '../../utils/sponsor-markdown'

// =============== 全局居中赞助弹窗 ===============
// 说明：承接左侧常驻赞助入口、星纪页与致谢页全部赞助触发点；采用深空精密工业双栏分舱布局，
//       左栏集中展示项目说明、交流 QQ 群复制、赞助须知及致谢墙/署名管理入口，
//       右栏完整承载 useSponsorCard 的实时档位、权益状态、爱发电跳链支付与订单号认领补救。
// 使用：由 layouts/MainLayout.vue 常驻挂载，通过 useSponsorModal 共享显隐状态。
// 边界：遮罩 z-index 固定为 2300（低于 AccountModal 的 2500）；账号弹窗开启期间禁止响应遮罩点击或 Escape；
//       不在 <style scoped> 中使用 :global()，通过局部 .is-dark / .is-motion-off 控制主题与动效。

const router = useRouter()
const message = useMessage()
const {isDarkMode} = useThemeMode()
const {pageAnimationsEnabled, loadPageAnimations} = usePageAnimations()
const {sponsorModalOpen, closeSponsorModal, requestCreditsFromSponsor} = useSponsorModal()

const modalCardRef = ref<HTMLElement | null>(null)
let previousFocus: HTMLElement | null = null

const openExternalUrl = (url: string): void => {
  BrowserOpenURL(url)
}

const {
  catalogError,
  verification,
  levels,
  hasLevelsData,
  membership,
  loading,
  refreshing,
  loadError,
  isVerifiedAccount,
  needsPasswordChange,
  isAccountOffline,
  selectedOption,
  selectedLevel,
  selectionNotice,
  selectionNoticeTone,
  checkingOut,
  checkoutError,
  canReopenActiveCheckout,
  paymentFeedback,
  membershipUpdated,
  progressMeterRatio,
  claimOrderNo,
  claiming,
  claimError,
  claimNotice,
  claimCooldownSeconds,
  loadSponsorData,
  selectOption,
  submitCheckout,
  reopenActiveCheckout,
  submitClaim,
  openLoginDialog,
} = useSponsorCard({
  isOpen: sponsorModalOpen,
  onOpenUrl: openExternalUrl,
})

// =============== 交流群号复制与致谢导航 ===============
// 说明：群列表与星纪页共用配置；复制优先走 Wails 原生剪贴板并在浏览器预览环境自动回退，
//       仅高亮当前已复制的那一个群号按钮，连点切换其他群时重置 1800ms 反馈计时器。
const communityGroups = SPONSOR_MODAL_COPY.communityGroups
const copiedGroupNumber = ref<string | null>(null)
let groupCopiedTimer: number | null = null

const clearGroupCopiedTimer = (): void => {
  if (groupCopiedTimer !== null) {
    window.clearTimeout(groupCopiedTimer)
    groupCopiedTimer = null
  }
}

const handleCopyGroupNumber = async (group: SponsorCommunityGroup): Promise<void> => {
  if (!group.number) return
  try {
    await copyMultiplayerText(group.number)
    copiedGroupNumber.value = group.number
    clearGroupCopiedTimer()
    groupCopiedTimer = window.setTimeout(() => {
      copiedGroupNumber.value = null
      groupCopiedTimer = null
    }, 1800)
    message.success(`已复制交流 QQ ${group.label}群号：${group.number}`)
  } catch (error) {
    const detail = error instanceof Error ? error.message : String(error || '复制失败')
    message.error(`复制交流 QQ ${group.label}群号失败：${detail}`)
  }
}

const handleNavigateCredits = (target: 'wall' | 'my'): void => {
  requestCreditsFromSponsor(target)
  void router.push('/system/credits')
}

// =============== 展示文案与状态派生 ===============
// 说明：左栏介绍片段由 SPONSOR_MODAL_COPY 集中配置驱动，关键中文以行内高亮底色突出，表情键按需从社区本地表情库解析；
//       右栏按钮文案与禁用门禁同步绑定当前顶层卡牌的可直购状态。
type ResolvedMissionSegment =
  | {readonly kind: 'text'; readonly text: string}
  | {readonly kind: 'highlight'; readonly text: string; readonly tone: 'gold' | 'teal' | 'cost'}
  | {readonly kind: 'emoji'; readonly key: string; readonly emoji: ForumEmojiItem | undefined}

const resolveMissionSegments = (
  segments: readonly SponsorMissionSegment[],
): readonly ResolvedMissionSegment[] => segments.map((seg) => (
  seg.kind === 'emoji'
    ? {kind: 'emoji', key: seg.key, emoji: getForumEmojiByKey(seg.key)}
    : seg
))

const missionIntroSegments = resolveMissionSegments(SPONSOR_MODAL_COPY.missionIntroSegments)
const missionClosingSegments = resolveMissionSegments(SPONSOR_MODAL_COPY.missionClosingSegments)

const guestPillText = computed(() => {
  if (needsPasswordChange.value) return '需改密'
  if (isAccountOffline.value) return '待验证'
  return '游客预览'
})

const activeErrorText = computed(() => (
  isVerifiedAccount.value ? loadError.value : catalogError.value
))

const showFooterDock = computed(() => (
  isVerifiedAccount.value ? Boolean(verification.value) : true
))

const claimButtonLabel = computed(() => {
  if (claiming.value) return '核验中…'
  if (claimCooldownSeconds.value > 0) return `${claimCooldownSeconds.value}s`
  return '认领'
})

const handleManualRefresh = (): void => {
  if (refreshing.value || loading.value) return
  void loadSponsorData('refresh')
}

// =============== 方案说明 Markdown 渲染与外链拦截 ===============
// 说明：为每个赞助档位渲染安全清洗后的 Markdown 权益正文，点击 HTTPS 外链统一经 BrowserOpenURL 打开。
const renderedLevelDescriptions = computed<Readonly<Record<number, string>>>(() => {
  const map: Record<number, string> = {}
  for (const tier of levels.value) {
    if (tier.description.trim()) {
      map[tier.level] = renderSponsorMarkdown(tier.description)
    }
  }
  return map
})

const customDescriptionHtml = renderSponsorMarkdown(
  '在爱发电收银台自由输入任意金额，实付金额同样按当前盒子账号累计：\n\n- 灵活支持：不限固定档位金额，随心支持《戴森球盒子》持续研发与线上服务运维。\n- 累计达标自动解锁：累计实付达到任意启用档位门槛后，自动解锁对应永久头衔与「致谢」页上榜权益。\n- 进阶专属群聊：累计实付达到 ¥88.80 及以上档位时，系统将通过盒子内消息推送赞助用户专属群聊邀请。',
)

// =============== 叠牌式赞助档位切换 ===============
// 说明：将服务端启用档位与独立自选金额整合为单卡展示的叠牌切换器，
//       支持顶部标签直达、左右方向键/按钮翻牌及点击下方叠露的下一张卡片切档。
interface SponsorDeckCard {
  readonly key: string
  readonly selection: SponsorSelection
  readonly codeLabel: string
  readonly name: string
  readonly priceText: string
  readonly isCustom: boolean
  readonly hasPlanId: boolean
  readonly isCurrent: boolean
  readonly descriptionHtml: string
}

const deckCards = computed<readonly SponsorDeckCard[]>(() => {
  const tierCards: SponsorDeckCard[] = levels.value.map((tier, index) => ({
    key: `tier-${tier.level}`,
    selection: tier.level,
    codeLabel: `TIER ${String(index + 1).padStart(2, '0')}`,
    name: tier.name || `赞助方案 ${tier.level}`,
    priceText: formatSponsorCents(tier.minAmountCents),
    isCustom: false,
    hasPlanId: tier.hasPlanId,
    isCurrent: Boolean(membership.value?.isActive && membership.value.level === tier.level),
    descriptionHtml: renderedLevelDescriptions.value[tier.level] ?? '',
  }))

  tierCards.push({
    key: 'custom',
    selection: 'custom',
    codeLabel: 'CUSTOM',
    name: '自选金额赞助',
    priceText: '自定义',
    isCustom: true,
    hasPlanId: true,
    isCurrent: false,
    descriptionHtml: customDescriptionHtml,
  })

  return tierCards
})

const viewedSelection = ref<SponsorSelection>(selectedOption.value)

watch(selectedOption, (next) => {
  viewedSelection.value = next
})

const activeDeckIndex = computed(() => {
  const cards = deckCards.value
  if (cards.length === 0) return 0
  const matched = cards.findIndex(item => item.selection === viewedSelection.value)
  if (matched >= 0) return matched
  const fallback = cards.findIndex(item => item.selection === selectedOption.value)
  return fallback >= 0 ? fallback : 0
})

const activeDeckCard = computed<SponsorDeckCard | null>(() => (
  deckCards.value[activeDeckIndex.value] ?? null
))

const isViewedTierUnavailable = computed(() => (
  Boolean(activeDeckCard.value && !activeDeckCard.value.hasPlanId)
))

const checkoutButtonLabel = computed(() => {
  if (isViewedTierUnavailable.value) return '当前档位暂未开放直购'
  if (!isVerifiedAccount.value) {
    if (needsPasswordChange.value) return '前往修改密码'
    const prefix = isAccountOffline.value ? '验证账号后赞助' : '登录后赞助'
    if (selectedLevel.value) {
      return `${prefix} · ${formatSponsorCents(selectedLevel.value.minAmountCents)}`
    }
    return hasLevelsData.value
      ? (isAccountOffline.value ? '验证后自选金额赞助' : '登录后自选金额赞助')
      : (isAccountOffline.value ? '重新验证账号' : '登录账号查看方案')
  }
  if (checkingOut.value) return '正在生成链接…'
  const isReturningSponsor = Boolean(membership.value?.isActive)
  if (selectedLevel.value) {
    const price = formatSponsorCents(selectedLevel.value.minAmountCents)
    return isReturningSponsor ? `继续赞助 · ${price}` : `前往爱发电 · ${price}`
  }
  return isReturningSponsor ? '自选金额继续赞助' : '自选金额去赞助'
})

const handleCheckoutSubmit = (): void => {
  if (isViewedTierUnavailable.value) return
  void submitCheckout()
}

const deckMaxSlot = computed(() => Math.max(0, deckCards.value.length - 1))

// 计算每张卡在斜向层叠中的景深：0 为最前左上激活卡，递增依次向右下方层叠退后。
const getCardStackDepth = (index: number): number => {
  const total = deckCards.value.length
  if (total <= 1) return 0
  return (index - activeDeckIndex.value + total) % total
}

const switchToCardIndex = (targetIndex: number): void => {
  const cards = deckCards.value
  if (cards.length === 0) return
  const normalized = ((targetIndex % cards.length) + cards.length) % cards.length
  const target = cards[normalized]
  if (!target) return
  viewedSelection.value = target.selection
  if (target.hasPlanId) {
    selectOption(target.selection)
  }
}

const stepDeck = (delta: 1 | -1): void => {
  if (deckCards.value.length <= 1) return
  switchToCardIndex(activeDeckIndex.value + delta)
}

const handleDetailLinkClick = (event: MouseEvent | KeyboardEvent): void => {
  if (!(event.target instanceof Element)) return
  const target = event.target.closest<HTMLAnchorElement>('a[data-external-href]')
  const href = target?.dataset.externalHref
  if (!href || (event instanceof MouseEvent && event.button > 1)) return
  event.preventDefault()
  event.stopPropagation()
  openExternalUrl(href)
}

// =============== 弹窗叠层保护与键盘焦点 ===============
// 说明：账号登录弹窗开启期间（body.account-modal-open）禁止关闭本弹窗，确保登录后自动回到本弹窗续接选档。
const isAccountModalOverlayActive = (): boolean => (
  document.body.classList.contains('account-modal-open')
)

const handleBackdropClick = (): void => {
  if (isAccountModalOverlayActive()) return
  closeSponsorModal()
}

const handleCloseClick = (): void => {
  if (isAccountModalOverlayActive()) return
  closeSponsorModal()
}

const handleKeydown = (event: KeyboardEvent): void => {
  if (!sponsorModalOpen.value || isAccountModalOverlayActive()) return
  if (event.key === 'Escape' && !event.isComposing) {
    event.preventDefault()
    event.stopPropagation()
    closeSponsorModal()
    return
  }
  if (event.key === 'Tab') {
    const card = modalCardRef.value
    if (!card) return
    const focusables = Array.from(
      card.querySelectorAll<HTMLElement>(
        'button, input, select, textarea, a[href], [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => (
      el.tabIndex >= 0
      && !el.matches(':disabled')
      && el.getAttribute('aria-disabled') !== 'true'
      && el.getClientRects().length > 0
      && getComputedStyle(el).visibility === 'visible'
    ))
    if (focusables.length === 0) return
    const currentIndex = focusables.indexOf(document.activeElement as HTMLElement)
    if (currentIndex < 0 || (event.shiftKey ? currentIndex === 0 : currentIndex === focusables.length - 1)) {
      event.preventDefault()
      const nextTarget = focusables[event.shiftKey ? focusables.length - 1 : 0] ?? card
      nextTarget.focus()
    }
  }
}

watch(sponsorModalOpen, async (open) => {
  if (open) {
    previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    await nextTick()
    if (sponsorModalOpen.value && !isAccountModalOverlayActive()) {
      modalCardRef.value?.focus({preventScroll: true})
    }
    return
  }
  clearGroupCopiedTimer()
  copiedGroupNumber.value = null
  const restoreTarget = previousFocus
  previousFocus = null
  await nextTick()
  if (!sponsorModalOpen.value && !isAccountModalOverlayActive() && restoreTarget?.isConnected) {
    restoreTarget.focus({preventScroll: true})
  }
})

onMounted(() => {
  void loadPageAnimations()
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  clearGroupCopiedTimer()
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<template>
  <!-- ~ 全局居中赞助弹窗 -->
  <!-- * 说明：采用工业切角双栏分舱承载项目赞助说明、交流 QQ 群、赞助须知、致谢直达与实时赞助档位选择 -->
  <!-- * 交互：点击遮罩空白或按 Escape 关闭；游客可直接预览并选档后引导登录续接；窄窗口自动转为单栏纵向堆叠 -->
  <!-- * 依赖：依赖 useSponsorModal、useSponsorCard、SPONSOR_MODAL_COPY、useThemeMode、usePageAnimations 与 copyMultiplayerText -->
  <!-- * 边界：z-index 固定 2300 严格低于 AccountModal（2500），账号弹窗开启期间屏蔽遮罩关闭与 Escape，保证登录后续接 -->
  <Teleport to="body">
    <Transition name="sponsor-modal">
      <div
        v-if="sponsorModalOpen"
        class="sponsor-modal-backdrop"
        :class="{ 'is-dark': isDarkMode, 'is-motion-off': !pageAnimationsEnabled }"
        @click.self="handleBackdropClick"
      >
        <section
          ref="modalCardRef"
          class="sm-frame"
          role="dialog"
          aria-modal="true"
          aria-labelledby="sponsor-modal-title"
          tabindex="-1"
        >
          <div class="sm-card">
            <!-- ~ 顶部双舱头（窄屏合并为固定顶栏） -->
            <div class="sm-topbar">
              <header class="sm-brand-head">
                <span class="sm-brand-badge" aria-hidden="true">
                  <Heart :size="15" :stroke-width="2" />
                </span>
                <div class="sm-brand-titles">
                  <h2 id="sponsor-modal-title" class="sm-title">{{ SPONSOR_MODAL_COPY.title }}</h2>
                  <span class="sm-subtitle">{{ SPONSOR_MODAL_COPY.eyebrow }}</span>
                </div>
              </header>

              <header class="sm-plan-head">
                <div class="sm-plan-head-left">
                  <span class="sm-plan-heading">赞助方案与权益</span>
                </div>

                <div class="sm-head-actions">
                  <div v-if="isVerifiedAccount && membership" class="sm-metric">
                    <span class="sm-metric-val type-display">{{ formatSponsorCents(membership.accumulatedCents) }}</span>
                    <span class="sm-metric-label">累计实付</span>
                  </div>
                  <span v-else-if="!isVerifiedAccount" class="sm-guest-pill">
                    {{ guestPillText }}
                  </span>

                  <button
                    type="button"
                    class="sm-icon-btn"
                    :class="{ 'is-spinning': refreshing }"
                    :disabled="refreshing || loading"
                    :title="isVerifiedAccount ? '刷新赞助权益与目录' : '刷新赞助档位目录'"
                    :aria-label="isVerifiedAccount ? '刷新赞助权益与目录' : '刷新赞助档位目录'"
                    @click.stop="handleManualRefresh"
                  >
                    <RefreshCw :size="13" :stroke-width="1.9" />
                  </button>

                  <button
                    type="button"
                    class="sm-icon-btn sm-close-btn"
                    title="关闭赞助弹窗"
                    aria-label="关闭赞助弹窗"
                    @click.stop="handleCloseClick"
                  >
                    <X :size="14" :stroke-width="1.9" />
                  </button>
                </div>
              </header>
            </div>

            <!-- ~ 2px 顶部暖金能量进度条 -->
            <div class="sm-meter" aria-hidden="true">
              <div class="sm-meter-fill" :style="{ transform: `scaleX(${progressMeterRatio.toFixed(3)})` }" />
            </div>

            <!-- ~ 主体双栏容器（窄屏降级为单滚动容器） -->
            <div class="sm-columns">
              <!-- ~ 左栏：项目说明、交流群、赞助须知与致谢入口 -->
              <!-- * 说明：固定展示项目背景说明、一键复制交流 QQ 群列表、4 条核心赞助须知，以及底部致谢墙/署名管理直达 -->
              <!-- * 交互：点击对应群号复制按钮写入系统剪贴板并独立反馈 1800ms；点击致谢入口关闭弹窗并路由至致谢页 -->
              <!-- * 依赖：SPONSOR_MODAL_COPY、copyMultiplayerText、requestCreditsFromSponsor -->
              <!-- * 边界：未配置有效 QQ 群时自动隐藏交流群卡片；高度不足时支持内部平滑滚动不截断底部入口 -->
              <aside class="sm-left-pane" aria-label="项目支持说明与赞助须知">
                <div class="sm-left-scroll">
                  <section class="sm-info-block" aria-label="关于支持戴森球盒子">
                    <p class="sm-mission-text">
                      <template v-for="(seg, index) in missionIntroSegments" :key="index">
                        <template v-if="seg.kind === 'text'">{{ seg.text }}</template>
                        <strong
                          v-else-if="seg.kind === 'highlight'"
                          class="sm-hl"
                          :class="`is-${seg.tone}`"
                        >{{ seg.text }}</strong>
                        <img
                          v-else-if="seg.kind === 'emoji' && seg.emoji"
                          class="sm-mission-emoji"
                          :src="seg.emoji.src"
                          :alt="seg.emoji.label"
                          :title="seg.emoji.label"
                          draggable="false"
                        />
                      </template>
                    </p>
                    <p class="sm-mission-text">
                      <template v-for="(seg, index) in missionClosingSegments" :key="index">
                        <template v-if="seg.kind === 'text'">{{ seg.text }}</template>
                        <strong
                          v-else-if="seg.kind === 'highlight'"
                          class="sm-hl"
                          :class="`is-${seg.tone}`"
                        >{{ seg.text }}</strong>
                        <img
                          v-else-if="seg.kind === 'emoji' && seg.emoji"
                          class="sm-mission-emoji"
                          :src="seg.emoji.src"
                          :alt="seg.emoji.label"
                          :title="seg.emoji.label"
                          draggable="false"
                        />
                      </template>
                    </p>
                  </section>

                  <section
                    v-if="communityGroups.length > 0"
                    class="sm-info-block sm-group-section"
                    aria-label="项目交流群"
                  >
                    <div class="sm-block-head">
                      <h3 class="sm-block-title">{{ SPONSOR_MODAL_COPY.communityGroupLabel }}</h3>
                      <span class="sm-block-meta">点击复制群号</span>
                    </div>
                    <div class="sm-group-pills" role="group" aria-label="点击复制交流 QQ 群号">
                      <n-tooltip
                        v-for="group in communityGroups"
                        :key="`${group.label}-${group.number}`"
                        :delay="220"
                        :z-index="2320"
                        placement="top"
                      >
                        <template #trigger>
                          <button
                            type="button"
                            class="sm-group-pill"
                            :class="{ 'is-copied': copiedGroupNumber === group.number }"
                            :aria-label="`复制交流 QQ ${group.label}群号 ${group.number}`"
                            @click.stop="handleCopyGroupNumber(group)"
                          >
                            <Check
                              v-if="copiedGroupNumber === group.number"
                              :size="13"
                              :stroke-width="2.2"
                              class="sm-group-pill-icon is-check"
                              aria-hidden="true"
                            />
                            <IconBrandQq
                              v-else
                              :size="13.5"
                              :stroke-width="1.9"
                              class="sm-group-pill-icon"
                              aria-hidden="true"
                            />
                            <template v-if="copiedGroupNumber === group.number">
                              <span class="sm-group-pill-label is-copied-text">已复制</span>
                            </template>
                            <template v-else>
                              <span class="sm-group-pill-label">{{ group.pillLabel }}</span>
                              <span class="sm-group-pill-num">{{ group.number }}</span>
                            </template>
                          </button>
                        </template>
                        {{ copiedGroupNumber === group.number ? `已复制群号 ${group.number}` : `点击复制 QQ ${group.label}：${group.number}` }}
                      </n-tooltip>
                    </div>
                  </section>

                  <section class="sm-info-block sm-guidelines-section" aria-label="赞助须知">
                    <h3 class="sm-block-title">{{ SPONSOR_MODAL_COPY.guidelinesTitle }}</h3>
                    <ol class="sm-timeline">
                      <li
                        v-for="item in SPONSOR_MODAL_COPY.guidelines"
                        :key="item.title"
                        class="sm-timeline-item"
                      >
                        <span class="sm-timeline-node" aria-hidden="true" />
                        <div class="sm-timeline-copy">
                          <strong class="sm-timeline-title">{{ item.title }}</strong>
                          <p class="sm-timeline-detail">{{ item.detail }}</p>
                        </div>
                      </li>
                    </ol>
                  </section>
                </div>

                <!-- ~ 致谢墙与署名管理固定底部区 -->
                <div class="sm-credits-box">
                  <div class="sm-credits-actions">
                    <button
                      type="button"
                      class="sm-credits-btn"
                      @click.stop="handleNavigateCredits('wall')"
                    >
                      <Award :size="12.5" :stroke-width="1.9" />
                      <span>{{ SPONSOR_MODAL_COPY.creditsWallActionLabel }}</span>
                    </button>
                    <button
                      type="button"
                      class="sm-credits-btn is-gold"
                      @click.stop="handleNavigateCredits('my')"
                    >
                      <SlidersHorizontal :size="12.5" :stroke-width="1.9" />
                      <span>{{ SPONSOR_MODAL_COPY.creditsManageActionLabel }}</span>
                    </button>
                  </div>
                </div>
              </aside>

              <!-- ~ 右栏：实时权益状态、档位单选列表与订单认领 -->
              <!-- * 说明：展示当前账号权益状态条、服务端实时档位（Markdown 权益说明）及独立自选金额赞助项 -->
              <!-- * 交互：选中方案后点击底部 CTA 发起爱发电支付或登录续接；支持回流自动刷新与手动订单号认领 -->
              <!-- * 依赖：useSponsorCard、renderSponsorMarkdown 与 BrowserOpenURL -->
              <!-- * 边界：离线或目录失败时保留重试按钮与错误说明；正文外链拦截走系统浏览器不冒泡触发选卡 -->
              <div class="sm-right-pane">
                <!-- 游客 / 未验证账号精简提示条 -->
                <section v-if="!isVerifiedAccount" class="sm-guest-panel" aria-label="游客赞助提示">
                  <Heart :size="13" :stroke-width="1.9" class="sm-guest-icon" aria-hidden="true" />
                  <span>{{ SPONSOR_MODAL_COPY.guestHint }}</span>
                </section>

                <!-- 首屏加载态 -->
                <div v-if="loading && !hasLevelsData" class="sm-state-box">
                  <RefreshCw :size="14" :stroke-width="1.9" class="sm-spin-icon" />
                  <span>{{ isVerifiedAccount ? '正在同步赞助方案与权益状态…' : '正在自动获取最新赞助档位…' }}</span>
                </div>

                <!-- 首次拉取失败态 -->
                <div v-else-if="activeErrorText && !hasLevelsData" class="sm-error-box">
                  <p class="sm-error-text">{{ activeErrorText }}</p>
                  <button type="button" class="sm-secondary-btn" @click.stop="handleManualRefresh">
                    重新加载
                  </button>
                </div>

                <!-- 主内容：斜向层叠赞助方案卡牌 + 反馈提示 -->
                <template v-else-if="hasLevelsData">
                  <div v-if="activeErrorText" class="sm-notice is-error">
                    <span>{{ activeErrorText }}</span>
                  </div>

                  <div
                    v-if="selectionNotice"
                    class="sm-notice"
                    :class="selectionNoticeTone === 'warning' ? 'is-warning' : 'is-info'"
                  >
                    <span>{{ selectionNotice }}</span>
                  </div>

                  <section
                    class="sm-section"
                    aria-label="可选赞助方案"
                    @keydown.left.prevent="stepDeck(-1)"
                    @keydown.right.prevent="stepDeck(1)"
                  >
                    <p v-if="levels.length === 0" class="sm-empty-levels">
                      暂无固定方案，仍可通过下方自选金额支持项目发展。
                    </p>

                    <!-- ~ 斜向层叠卡牌切换舞台 -->
                    <!-- * 说明：当前激活卡固定位于左上最顶层，其余赞助等级依次向右下方层叠露出底边与右边，所有卡片尺寸统一且正文超长时内部滚动 -->
                    <!-- * 交互：点击任意右下方露出卡片、底部圆点或左右按钮切换等级，同步更新底部主支付按钮 -->
                    <div
                      class="sm-cascade-deck"
                      :class="{ 'is-compact-stack': deckCards.length >= 5 }"
                      :style="{ '--max-depth': deckMaxSlot }"
                      role="radiogroup"
                      aria-label="赞助方案卡牌切换"
                    >
                      <article
                        v-for="(card, index) in deckCards"
                        :key="card.key"
                        role="radio"
                        :tabindex="0"
                        class="sm-cascade-card"
                        :class="{
                          'ds-bracket': index === activeDeckIndex,
                          'is-front': index === activeDeckIndex,
                          'is-back': index !== activeDeckIndex,
                          'is-selected': selectedOption === card.selection,
                          'is-disabled': !card.hasPlanId,
                        }"
                        :style="{
                          '--depth': getCardStackDepth(index),
                          zIndex: deckCards.length - getCardStackDepth(index),
                        }"
                        :aria-checked="selectedOption === card.selection"
                        :aria-label="`${card.name} ${card.priceText}`"
                        @click.stop="index !== activeDeckIndex && switchToCardIndex(index)"
                        @keydown.enter.prevent="switchToCardIndex(index)"
                        @keydown.space.prevent="switchToCardIndex(index)"
                      >
                        <!-- 顶部标题栏 -->
                        <header class="sm-cascade-bar">
                          <div class="sm-cascade-bar-left">
                            <span class="sm-deck-code type-mono">{{ card.codeLabel }}</span>
                            <h4 class="sm-cascade-name">{{ card.name }}</h4>
                            <span
                              v-if="card.isCurrent"
                              class="sm-option-tag is-gold"
                            >
                              当前档位
                            </span>
                            <span
                              v-else-if="index === activeDeckIndex && selectedOption === card.selection"
                              class="sm-option-tag is-selected-pill"
                            >
                              <Check :size="10" :stroke-width="2.4" />
                              <span>已选方案</span>
                            </span>
                            <span v-if="!card.hasPlanId" class="sm-option-tag">
                              暂未开放直购
                            </span>
                            <span v-if="card.isCustom" class="sm-option-tag">
                              自由填写
                            </span>
                          </div>

                          <span
                            class="sm-cascade-price"
                            :class="card.isCustom ? 'is-custom' : 'type-display'"
                          >
                            {{ card.priceText }}
                          </span>
                        </header>

                        <!-- 卡片权益正文区（固定尺寸容器内超出时独立纵向滚动） -->
                        <div class="sm-cascade-body-wrap">
                          <div
                            v-if="card.descriptionHtml"
                            class="sm-cascade-body sm-md"
                            v-html="card.descriptionHtml"
                            @click="handleDetailLinkClick"
                            @auxclick.prevent="handleDetailLinkClick"
                            @keydown.enter="handleDetailLinkClick"
                          />
                        </div>

                        <!-- 底部条：顶层显示翻牌指示，后层叠露于下方清晰展示本卡名称与价格 -->
                        <footer v-if="deckCards.length > 1" class="sm-cascade-foot">
                          <template v-if="index === activeDeckIndex">
                            <div class="sm-deck-dots" aria-hidden="true">
                              <button
                                v-for="(dotCard, dotIndex) in deckCards"
                                :key="dotCard.key"
                                type="button"
                                tabindex="-1"
                                class="sm-deck-dot"
                                :class="{ 'is-active': dotIndex === activeDeckIndex }"
                                :title="dotCard.name"
                                @click.stop="switchToCardIndex(dotIndex)"
                              />
                            </div>

                            <div class="sm-cascade-foot-right">
                              <span class="sm-deck-hint">点击层叠卡片切换等级</span>
                              <button
                                type="button"
                                class="sm-deck-nav-btn"
                                title="上一档方案"
                                aria-label="上一档方案"
                                @click.stop="stepDeck(-1)"
                              >
                                <ChevronLeft :size="12" :stroke-width="2" />
                              </button>
                              <button
                                type="button"
                                class="sm-deck-nav-btn"
                                title="下一档方案"
                                aria-label="下一档方案"
                                @click.stop="stepDeck(1)"
                              >
                                <ChevronRight :size="12" :stroke-width="2" />
                              </button>
                            </div>
                          </template>

                          <template v-else>
                            <div class="sm-peek-bar-left">
                              <span class="sm-deck-code type-mono">{{ card.codeLabel }}</span>
                              <span class="sm-peek-name">{{ card.name }}</span>
                              <span v-if="card.isCurrent" class="sm-option-tag is-gold">当前档位</span>
                            </div>
                            <span
                              class="sm-peek-price"
                              :class="card.isCustom ? 'is-custom' : 'type-display'"
                            >
                              {{ card.priceText }}
                            </span>
                          </template>
                        </footer>
                      </article>
                    </div>
                  </section>

                  <!-- 支付回流提示与重开入口 -->
                  <div
                    v-if="isVerifiedAccount && paymentFeedback"
                    class="sm-notice"
                    :class="membershipUpdated ? 'is-success' : 'is-info'"
                  >
                    <span>{{ paymentFeedback }}</span>
                    <button
                      v-if="canReopenActiveCheckout && !membershipUpdated"
                      type="button"
                      class="sm-inline-link"
                      @click.stop="reopenActiveCheckout"
                    >
                      重新打开付款页
                    </button>
                  </div>

                  <!-- 建链错误提示 -->
                  <div v-if="isVerifiedAccount && checkoutError" class="sm-notice is-error">
                    <span>{{ checkoutError }}</span>
                  </div>

                  <!-- 订单认领即时反馈 -->
                  <div v-if="isVerifiedAccount && claimError" class="sm-notice is-error">
                    <span>{{ claimError }}</span>
                  </div>
                  <div v-else-if="isVerifiedAccount && claimNotice" class="sm-notice is-success">
                    <span>{{ claimNotice }}</span>
                  </div>
                </template>
              </div>
            </div>

            <!-- ~ 底部固定操作舱（左侧直出订单认领输入栏与按钮，右侧暖金主支付按钮） -->
            <footer v-if="showFooterDock" class="sm-footer-dock">
              <div class="sm-footer-left">
                <form
                  v-if="isVerifiedAccount"
                  class="sm-footer-claim-form"
                  @submit.prevent="submitClaim"
                >
                  <input
                    v-model="claimOrderNo"
                    type="text"
                    class="sm-footer-claim-input type-mono"
                    maxlength="64"
                    placeholder="输入爱发电订单号手动认领"
                    title="仅填爱发电成功订单号，勿填关联标识"
                    aria-label="爱发电订单号认领"
                    autocomplete="off"
                    spellcheck="false"
                    :disabled="claiming"
                  />
                  <button
                    type="submit"
                    class="sm-footer-claim-btn"
                    :disabled="claiming || claimCooldownSeconds > 0 || !claimOrderNo.trim()"
                  >
                    {{ claimButtonLabel }}
                  </button>
                </form>
                <button
                  v-else
                  type="button"
                  class="sm-dock-link"
                  @click.stop="openLoginDialog"
                >
                  <LogIn :size="12" :stroke-width="1.9" />
                  <span>打开账号窗口</span>
                </button>
              </div>

              <button
                type="button"
                class="sm-cta-btn"
                :class="{ 'is-unavailable': isViewedTierUnavailable }"
                :disabled="isViewedTierUnavailable || (isVerifiedAccount && checkingOut)"
                @click.stop="handleCheckoutSubmit"
              >
                <span>{{ checkoutButtonLabel }}</span>
                <ExternalLink v-if="!isViewedTierUnavailable && isVerifiedAccount && !checkingOut" :size="12" :stroke-width="2" />
                <LogIn v-else-if="!isViewedTierUnavailable && !isVerifiedAccount" :size="12" :stroke-width="2" />
              </button>
            </footer>
          </div>
        </section>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped lang="scss">
// =============== 局部双主题语义变量与遮罩层 ===============
// 说明：日间以纯净白灰中性纸面为底、仅在主操作/价格/选卡括角克制点缀哑光拉丝金（拒绝黄灰混色发脏与重渐变）；
//       夜间延续深空曜石蓝黑 #0c1220 / #080d18 + 恒星金 #f5c451 / 能量青 #3ed6c4。
.sponsor-modal-backdrop {
  --sm-ease: cubic-bezier(0.23, 1, 0.32, 1);
  --sm-backdrop: rgb(18 18 22 / 0.44);
  --sm-shell: #ebebeb;
  --sm-surface: #fafafa;
  --sm-surface-left: #f3f3f4;
  --sm-recess: #ececee;
  --sm-card-bg: #ffffff;
  --sm-border: rgb(0 0 0 / 0.1);
  --sm-border-subtle: rgb(0 0 0 / 0.065);
  --sm-border-strong: rgb(0 0 0 / 0.24);
  --sm-frame-rim: rgb(0 0 0 / 0.14);
  --sm-text-primary: #18181b;
  --sm-text-secondary: #52525b;
  --sm-text-muted: #71717a;
  --sm-gold: #9a6700;
  --sm-gold-bright: #d49617;
  --sm-gold-shine: #f2c44e;
  --sm-gold-icon: #b87c08;
  --sm-gold-hover: #7d5300;
  --sm-gold-contrast: #1f1604;
  --sm-gold-meter-bg: #d49617;
  --sm-gold-badge-bg: #fcf6e6;
  --sm-gold-badge-border: rgb(184 124 8 / 0.28);
  --sm-gold-badge-shadow: none;
  --sm-gold-hl-bg: #fcf6e6;
  --sm-gold-btn-bg: #fcf7ea;
  --sm-gold-btn-bg-hover: #f9efd4;
  --sm-gold-btn-border: rgb(184 124 8 / 0.34);
  --sm-gold-btn-border-hover: rgb(160 104 4 / 0.56);
  --sm-card-front-rim: rgb(24 24 27 / 0.12);
  --sm-card-back-hover-rim: rgb(24 24 27 / 0.22);
  --sm-card-front-shadow:
    0 14px 32px -10px rgb(16 18 24 / 0.14),
    0 2px 6px rgb(16 18 24 / 0.05);
  --sm-cta-bg: #e5a922;
  --sm-cta-bg-hover: #d89b14;
  --sm-cta-border: #c88d0e;
  --sm-cta-border-hover: #b57d08;
  --sm-cta-shadow: 0 1px 2px rgb(160 104 4 / 0.2);
  --sm-cta-shadow-hover: 0 2px 8px rgb(160 104 4 / 0.28);
  --sm-teal: #0f766e;
  --sm-warning: #b87c08;
  --sm-error: #b43c44;
  --sm-shadow: 0 24px 60px -12px rgb(16 16 22 / 0.26);

  position: fixed;
  z-index: 2300;
  inset: 0;
  display: grid;
  place-items: center;
  padding: 20px 18px;
  background: var(--sm-backdrop);
  backdrop-filter: blur(8px);
}

.sponsor-modal-backdrop.is-dark {
  --sm-backdrop: rgb(1 4 12 / 0.68);
  --sm-shell: #03060d;
  --sm-surface: #0c1220;
  --sm-surface-left: #080d18;
  --sm-recess: #0b111f;
  --sm-card-bg: #11192b;
  --sm-border: rgb(140 170 230 / 0.14);
  --sm-border-subtle: rgb(140 170 230 / 0.08);
  --sm-border-strong: rgb(140 170 230 / 0.32);
  --sm-frame-rim: rgb(140 170 230 / 0.18);
  --sm-text-primary: #eceef8;
  --sm-text-secondary: rgb(210 215 235 / 0.78);
  --sm-text-muted: rgb(160 168 198 / 0.68);
  --sm-gold: #f5c451;
  --sm-gold-bright: #f5c451;
  --sm-gold-shine: #ffe08a;
  --sm-gold-icon: #f5c451;
  --sm-gold-hover: #ffd66e;
  --sm-gold-contrast: #140f04;
  --sm-gold-meter-bg: #f5c451;
  --sm-gold-badge-bg: rgb(245 196 81 / 0.11);
  --sm-gold-badge-border: rgb(245 196 81 / 0.32);
  --sm-gold-badge-shadow: none;
  --sm-gold-hl-bg: rgb(245 196 81 / 0.12);
  --sm-gold-btn-bg: rgb(245 196 81 / 0.09);
  --sm-gold-btn-bg-hover: rgb(245 196 81 / 0.16);
  --sm-gold-btn-border: rgb(245 196 81 / 0.34);
  --sm-gold-btn-border-hover: rgb(245 196 81 / 0.58);
  --sm-card-front-rim: rgb(140 170 230 / 0.2);
  --sm-card-back-hover-rim: rgb(245 196 81 / 0.34);
  --sm-card-front-shadow:
    0 18px 40px rgb(0 0 0 / 0.58),
    0 2px 8px rgb(0 0 0 / 0.32);
  --sm-cta-bg: #f5c451;
  --sm-cta-bg-hover: #ffd368;
  --sm-cta-border: #f5c451;
  --sm-cta-border-hover: #ffd368;
  --sm-cta-shadow: none;
  --sm-cta-shadow-hover: none;
  --sm-teal: #3ed6c4;
  --sm-warning: #f5c451;
  --sm-error: #ff6b7f;
  --sm-shadow: 0 28px 68px rgb(0 0 0 / 0.72);
}

// =============== 统一 8px 圆角双栏弹窗外壳 ===============
.sm-frame {
  position: relative;
  width: min(860px, calc(100vw - 36px));
  height: min(640px, calc(100vh - 44px));
  max-height: min(660px, calc(100vh - 44px));
  border-radius: 8px;
  box-shadow: var(--sm-shadow);
  isolation: isolate;
  outline: none;
}

.sm-frame::before {
  content: '';
  position: absolute;
  inset: 0;
  z-index: 3;
  border-radius: inherit;
  box-shadow: inset 0 0 0 1px var(--sm-frame-rim);
  pointer-events: none;
}

.sm-card {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: grid;
  grid-template-columns: 320px minmax(0, 1fr);
  grid-template-rows: auto 2px minmax(0, 1fr) auto;
  overflow: hidden;
  border-radius: inherit;
  background: var(--sm-surface);
  color: var(--sm-text-primary);
  font-size: 12px;
}

// 桌面端顶栏与双栏容器退化为 display: contents，使左右舱头、内容与底栏直接落入主网格坐标
.sm-topbar,
.sm-columns {
  display: contents;
}

// =============== 顶部双舱头 ===============
.sm-brand-head {
  position: relative;
  grid-column: 1;
  grid-row: 1;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 13px 16px 12px 15px;
  border-right: 1px solid var(--sm-border-subtle);
  background: var(--sm-surface-left);
}

.sm-brand-badge {
  display: grid;
  width: 30px;
  height: 30px;
  flex: none;
  place-items: center;
  border: 1px solid var(--sm-gold-badge-border);
  border-radius: 6px;
  background: var(--sm-gold-badge-bg);
  color: var(--sm-gold-icon);
}

.sm-brand-titles {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  gap: 1px;
}

.sm-title {
  margin: 0;
  color: var(--sm-text-primary);
  font-size: 14.5px;
  font-weight: 700;
  line-height: 1.25;
}

.sm-subtitle {
  overflow: hidden;
  color: var(--sm-text-muted);
  font-size: 10.5px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sm-plan-head {
  grid-column: 2;
  grid-row: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px 11px 18px;
  background: var(--sm-surface);
}

.sm-plan-head-left {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 8px;
}

.sm-plan-heading {
  color: var(--sm-text-primary);
  font-size: 13.5px;
  font-weight: 650;
  white-space: nowrap;
}

.sm-plan-count {
  padding: 1px 6px;
  border: 1px solid var(--sm-border);
  border-radius: 2px;
  background: var(--sm-recess);
  color: var(--sm-text-muted);
  font-size: 10px;
  line-height: 1.45;
  white-space: nowrap;
}

.sm-head-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 8px;
}

.sm-metric {
  display: flex;
  flex: none;
  flex-direction: column;
  align-items: flex-end;
  padding-right: 4px;
  line-height: 1.15;
}

.sm-metric-val {
  color: var(--sm-gold);
  font-size: 14.5px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.sm-metric-label {
  color: var(--sm-text-muted);
  font-size: 10px;
}

.sm-guest-pill {
  padding: 3px 8px;
  border: 1px solid var(--sm-border);
  border-radius: 2px;
  background: var(--sm-recess);
  color: var(--sm-text-secondary);
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
}

.sm-icon-btn {
  appearance: none;
  display: grid;
  width: 28px;
  height: 28px;
  place-items: center;
  border: 1px solid var(--sm-border);
  border-radius: 3px;
  background: var(--sm-recess);
  color: var(--sm-text-secondary);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.sm-icon-btn:hover:not(:disabled) {
  border-color: var(--sm-border-strong);
  color: var(--sm-text-primary);
}

.sm-icon-btn:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

.sm-icon-btn:disabled {
  opacity: 0.5;
  cursor: default;
}

.sm-close-btn:hover {
  border-color: var(--sm-gold-btn-border);
  background: var(--sm-gold-btn-bg);
  color: var(--sm-gold);
}

.sm-icon-btn.is-spinning svg,
.sm-spin-icon {
  animation: sm-rotate 0.9s linear infinite;
}

// =============== 2px 顶部暖金能量进度条 ===============
.sm-meter {
  position: relative;
  grid-column: 1 / -1;
  grid-row: 2;
  height: 2px;
  overflow: hidden;
  background: var(--sm-border-subtle);
}

.sm-meter-fill {
  position: absolute;
  inset: 0;
  background: var(--sm-gold-meter-bg);
  transform-origin: left center;
  transition: transform 320ms var(--sm-ease);
}

// =============== 左栏：项目说明与引导舱 ===============
.sm-left-pane {
  grid-column: 1;
  grid-row: 3 / 5;
  display: flex;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  border-right: 1px solid var(--sm-border-subtle);
  background: var(--sm-surface-left);
}

.sm-left-scroll {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  gap: 13px;
  padding: 14px 16px 12px;
  overflow-y: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.sm-info-block {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.sm-block-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.sm-block-title {
  margin: 0;
  color: var(--sm-text-primary);
  font-size: 12px;
  font-weight: 650;
  line-height: 1.3;
}

.sm-block-meta {
  color: var(--sm-text-muted);
  font-size: 10.5px;
  line-height: 1.3;
}

.sm-mission-text {
  margin: 0;
  color: var(--sm-text-secondary);
  font-size: 11.5px;
  line-height: 1.78;
}

.sm-mission-emoji {
  display: inline-block;
  width: 18px;
  height: 18px;
  margin: 0 2px;
  vertical-align: -4px;
  object-fit: contain;
  user-select: none;
}

.sm-hl {
  display: inline-block;
  margin: 0 1.5px;
  padding: 0 5px;
  border-radius: 3px;
  font-weight: 650;
  line-height: 1.44;
  white-space: nowrap;

  &.is-gold {
    background: var(--sm-gold-hl-bg);
    color: var(--sm-gold);
  }

  &.is-teal {
    background: color-mix(in srgb, var(--sm-teal) 10%, transparent);
    color: var(--sm-teal);
  }

  &.is-cost {
    border: 1px solid var(--sm-border-subtle);
    background: var(--sm-card-bg);
    color: var(--sm-text-primary);
    font-weight: 600;
    line-height: 1.38;
  }
}

// 交流 QQ 群胶囊复制按钮（纯白/深空浮起轻胶囊，前置 QQ 标识 + 直观群号，一眼区分于上方静态标签）
.sm-group-section {
  padding-top: 12px;
  border-top: 1px solid var(--sm-border-subtle);
}

.sm-group-pills {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 7px;
}

.sm-group-pill {
  appearance: none;
  display: inline-flex;
  min-width: 0;
  height: 30px;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 0 9px;
  border: 1px solid var(--sm-border);
  border-radius: 999px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.04);
  font-family: inherit;
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 150ms ease,
    background-color 150ms ease,
    color 150ms ease,
    box-shadow 150ms ease;

  &:hover {
    border-color: var(--sm-border-strong);
    box-shadow: 0 2px 6px rgb(0 0 0 / 0.06);

    .sm-group-pill-icon:not(.is-check) {
      color: var(--sm-text-primary);
    }

    .sm-group-pill-num {
      color: var(--sm-text-secondary);
    }
  }

  &:active {
    background: var(--sm-recess);
    box-shadow: none;
  }

  &:focus-visible {
    outline: 2px solid var(--sm-gold);
    outline-offset: 2px;
  }

  &.is-copied {
    border-color: color-mix(in srgb, var(--sm-teal) 44%, var(--sm-border));
    background: color-mix(in srgb, var(--sm-teal) 7%, var(--sm-card-bg));
  }
}

.sm-group-pill-icon {
  flex: none;
  color: var(--sm-text-muted);
  transition: color 150ms ease;

  &.is-check {
    color: var(--sm-teal);
  }
}

.sm-group-pill-label {
  flex: none;
  color: var(--sm-text-primary);
  font-size: 11px;
  font-weight: 600;
  line-height: 1;

  &.is-copied-text {
    color: var(--sm-teal);
  }
}

.sm-group-pill-num {
  overflow: hidden;
  color: var(--sm-text-muted);
  font-size: 11px;
  font-weight: 400;
  line-height: 1;
  font-variant-numeric: tabular-nums;
  text-overflow: ellipsis;
  transition: color 150ms ease;
}

// 赞助须知时间线（纤细暖金节点 + 1px 连接轴，保持干净留白）
.sm-guidelines-section {
  padding-top: 12px;
  border-top: 1px solid var(--sm-border-subtle);
}

.sm-timeline {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 1px 0 0;
  padding: 0;
  list-style: none;
}

.sm-timeline-item {
  position: relative;
  display: flex;
  align-items: flex-start;
  padding-left: 16px;
}

.sm-timeline-item::before {
  content: '';
  position: absolute;
  top: 12px;
  bottom: -10px;
  left: 3.5px;
  width: 1px;
  background: color-mix(in srgb, var(--sm-gold-bright) 34%, var(--sm-border));
}

.sm-timeline-item:last-child::before {
  display: none;
}

.sm-timeline-node {
  position: absolute;
  top: 4px;
  left: 0;
  width: 8px;
  height: 8px;
  border: 1.5px solid var(--sm-gold-bright);
  border-radius: 50%;
  background: var(--sm-surface-left);
}

.sm-timeline-copy {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  gap: 1px;
}

.sm-timeline-title {
  color: var(--sm-text-primary);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.35;
}

.sm-timeline-detail {
  margin: 0;
  color: var(--sm-text-muted);
  font-size: 10.5px;
  line-height: 1.46;
}

// 致谢墙与署名管理固定底栏
.sm-credits-box {
  display: flex;
  flex: none;
  flex-direction: column;
  margin-top: auto;
  padding: 10px 16px 12px;
  border-top: 1px solid var(--sm-border-subtle);
  background: var(--sm-surface-left);
}

.sm-credits-actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 7px;
}

.sm-credits-btn {
  appearance: none;
  display: inline-flex;
  height: 30px;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 0 8px;
  border: 1px solid var(--sm-border);
  border-radius: 5px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 150ms ease,
    background-color 150ms ease,
    color 150ms ease;
}

.sm-credits-btn:hover {
  border-color: var(--sm-border-strong);
  background: var(--sm-surface);
}

.sm-credits-btn.is-gold {
  border-color: var(--sm-gold-btn-border);
  background: var(--sm-gold-btn-bg);
  color: var(--sm-gold);
}

.sm-credits-btn.is-gold:hover {
  border-color: var(--sm-gold-btn-border-hover);
  background: var(--sm-gold-btn-bg-hover);
  color: var(--sm-gold-hover);
}

.sm-credits-btn:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

// =============== 右栏：实时权益与档位选择舱 ===============
.sm-right-pane {
  grid-column: 2;
  grid-row: 3;
  display: flex;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  gap: 10px;
  padding: 14px 18px 14px;
  overflow: hidden;
}

.sm-guest-panel {
  display: flex;
  flex: none;
  align-items: flex-start;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid var(--sm-border);
  border-radius: 3px;
  background: var(--sm-recess);
  color: var(--sm-text-secondary);
  font-size: 11px;
  line-height: 1.52;
}

.sm-guest-icon {
  flex: none;
  margin-top: 2px;
  color: var(--sm-gold-icon);
}

.sm-state-box {
  display: flex;
  min-height: 120px;
  flex: 1;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--sm-text-muted);
  font-size: 12px;
}

.sm-error-box {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  border-left: 2px solid var(--sm-error);
  border-radius: 2px;
  background: var(--sm-recess);
}

.sm-error-text {
  margin: 0;
  color: var(--sm-text-secondary);
  font-size: 11.5px;
  line-height: 1.55;
}

.sm-secondary-btn {
  appearance: none;
  display: inline-flex;
  height: 28px;
  align-items: center;
  justify-content: center;
  padding: 0 11px;
  border: 1px solid var(--sm-border);
  border-radius: 3px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  transition: border-color 160ms ease;
}

.sm-secondary-btn:hover {
  border-color: var(--sm-border-strong);
}

.sm-secondary-btn:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

// =============== 斜向层叠卡牌切换器 ===============
// 说明：顶层激活卡固定位于左上 (0, 0)，其余赞助等级依次向右下方层叠并露出底边与右侧边；
//       所有卡片铺满剩余舱内高度并保持统一尺寸，超长权益正文仅在卡片内部滚动，右栏外侧零滚动条。
.sm-section {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  gap: 8px;
  outline: none;
}

.sm-cascade-deck {
  --step-x: 14px;
  --step-y: 34px;

  position: relative;
  display: grid;
  min-height: 0;
  flex: 1;
  grid-template-rows: minmax(0, 1fr);
  padding-right: calc(var(--max-depth, 0) * var(--step-x));
  padding-bottom: calc(var(--max-depth, 0) * var(--step-y) + 4px);
}

.sm-cascade-deck.is-compact-stack {
  --step-x: 10px;
  --step-y: 28px;
}

.sm-cascade-card {
  --bracket-color: var(--sm-gold-bright);
  --bracket-size: 28px;
  --bracket-width: 2px;
  --bracket-inset: 0px;

  grid-area: 1 / 1;
  position: relative;
  display: flex;
  min-width: 0;
  min-height: 0;
  height: 100%;
  flex-direction: column;
  overflow: hidden;
  border: 0;
  border-radius: 6px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  outline: none;
  isolation: isolate;
  transform: translate3d(
    calc(var(--depth, 0) * var(--step-x)),
    calc(var(--depth, 0) * var(--step-y)),
    0
  );
  transition:
    transform 280ms var(--sm-ease),
    background-color 180ms ease,
    box-shadow 220ms ease;
}

// 统一 1px 精密内描边，避免整圈亮黄边框与 2px 顶条的廉价模板感；
// 顶层卡配合全局 .ds-bracket 仅在左上/右下转角点亮金色流光括线。
.sm-cascade-card::before {
  content: '';
  position: absolute;
  inset: 0;
  z-index: 3;
  border-radius: inherit;
  box-shadow: inset 0 0 0 1px var(--sm-border);
  pointer-events: none;
  transition: box-shadow 180ms ease;
}

// 顶层激活卡默认仅在左上/右下点亮括角流光；光标悬停时由两角沿四边平滑生长并合拢为完整 2px 金色边框。
.sm-cascade-card.ds-bracket::after {
  z-index: 4;
  --bracket-len: 26px;
  background:
    radial-gradient(
      circle calc(var(--bracket-len) * 1.35) at 0 0,
      var(--bracket-color) 0%,
      var(--bracket-color) 66%,
      color-mix(in srgb, var(--bracket-color) 38%, transparent) 84%,
      transparent 100%
    ) border-box,
    radial-gradient(
      circle calc(var(--bracket-len) * 1.35) at 100% 100%,
      var(--bracket-color) 0%,
      var(--bracket-color) 66%,
      color-mix(in srgb, var(--bracket-color) 38%, transparent) 84%,
      transparent 100%
    ) border-box;
  animation: ds-bracket-draw 420ms cubic-bezier(0.22, 1, 0.36, 1) backwards;
  transition: --bracket-len 460ms cubic-bezier(0.22, 1, 0.36, 1);
}

.sm-cascade-card.is-front.ds-bracket:not(.is-disabled):hover::after {
  --bracket-len: 580px;
}

.sm-cascade-card:focus-visible {
  outline: 2px solid var(--sm-gold-bright);
  outline-offset: 2px;
}

.sm-cascade-card.is-back {
  cursor: pointer;
  background: color-mix(in srgb, var(--sm-recess) calc(34% + var(--depth, 1) * 14%), var(--sm-card-bg));
  box-shadow: 0 4px 12px rgb(0 0 0 / 0.1);
}

.sponsor-modal-backdrop.is-dark .sm-cascade-card.is-back {
  box-shadow: 0 6px 18px rgb(0 0 0 / 0.42);
}

.sm-cascade-card.is-back:hover {
  background: color-mix(in srgb, var(--sm-recess) 16%, var(--sm-card-bg));
  transform: translate3d(
    calc(var(--depth, 0) * var(--step-x) + 3px),
    calc(var(--depth, 0) * var(--step-y) + 4px),
    0
  );
}

.sm-cascade-card.is-back:hover::before {
  box-shadow: inset 0 0 0 1px var(--sm-card-back-hover-rim);
}

.sm-cascade-card.is-back .sm-cascade-bar,
.sm-cascade-card.is-back .sm-cascade-body-wrap {
  opacity: 0.16;
  pointer-events: none;
}

.sm-cascade-card.is-back .sm-cascade-foot {
  border-top-color: var(--sm-border-subtle);
  background: color-mix(in srgb, var(--sm-recess) calc(22% + var(--depth, 1) * 10%), var(--sm-card-bg));
  opacity: 0.9;
  transition: opacity 160ms ease, background-color 160ms ease;
}

.sm-cascade-card.is-back:hover .sm-cascade-foot {
  background: color-mix(in srgb, var(--sm-recess) 10%, var(--sm-card-bg));
  opacity: 1;
}

.sm-cascade-card.is-front {
  background: var(--sm-card-bg);
  box-shadow: var(--sm-card-front-shadow);
}

.sm-cascade-card.is-front::before {
  box-shadow: inset 0 0 0 1px var(--sm-card-front-rim);
}

.sm-cascade-card.is-disabled {
  --bracket-color: var(--sm-border-strong);
}

// 顶部标题条
.sm-cascade-bar {
  display: flex;
  min-height: 40px;
  flex: none;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 13px;
  border-bottom: 1px solid var(--sm-border-subtle);
}

.sm-cascade-bar-left {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
  gap: 7px;
}

.sm-deck-code {
  flex: none;
  color: var(--sm-gold);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.05em;
}

.sm-cascade-name {
  margin: 0;
  overflow: hidden;
  color: var(--sm-text-primary);
  font-size: 14px;
  font-weight: 700;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sm-option-tag {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  padding: 0 5px;
  border: 1px solid var(--sm-border);
  border-radius: 2px;
  color: var(--sm-text-muted);
  font-size: 10px;
  line-height: 16px;
  white-space: nowrap;
}

.sm-option-tag.is-gold {
  border-color: var(--sm-gold-btn-border);
  background: var(--sm-gold-hl-bg);
  color: var(--sm-gold);
  font-weight: 600;
}

.sm-option-tag.is-selected-pill {
  border-color: transparent;
  border-radius: 4px;
  background: color-mix(in srgb, var(--sm-teal) 11%, transparent);
  color: var(--sm-teal);
  font-weight: 600;
}

.sm-cascade-price {
  flex: none;
  color: var(--sm-gold);
  font-size: 17px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.15;
  white-space: nowrap;
}

.sm-cascade-price.is-custom {
  color: var(--sm-text-secondary);
  font-size: 12px;
  font-weight: 650;
}

// 卡片定高内容区：超长权益正文在卡内独立滚动
.sm-cascade-body-wrap {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  padding: 12px 13px;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-width: thin;
  transition: opacity 200ms ease;
}

.sm-cascade-body {
  overflow-wrap: anywhere;
}

// 底部栏（34px 定高：顶层放翻牌控制，后层叠露于下方展示本卡名称与价格）
.sm-cascade-foot {
  display: flex;
  height: 34px;
  flex: none;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 13px;
  border-top: 1px solid var(--sm-border-subtle);
}

.sm-peek-bar-left {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
  gap: 7px;
}

.sm-peek-name {
  overflow: hidden;
  color: var(--sm-text-primary);
  font-size: 12px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sm-peek-price {
  flex: none;
  color: var(--sm-gold);
  font-size: 13px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.sm-peek-price.is-custom {
  color: var(--sm-text-secondary);
  font-size: 11px;
  font-weight: 600;
}

.sm-cascade-foot-right {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.sm-deck-dots {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.sm-deck-dot {
  appearance: none;
  width: 6px;
  height: 6px;
  padding: 0;
  border: 0;
  border-radius: 999px;
  background: var(--sm-border-strong);
  opacity: 0.45;
  cursor: pointer;
  transition:
    width 180ms var(--sm-ease),
    background-color 160ms ease,
    opacity 160ms ease;
}

.sm-deck-dot:hover {
  opacity: 0.85;
}

.sm-deck-dot.is-active {
  width: 18px;
  background: var(--sm-gold-meter-bg);
  opacity: 1;
}

.sm-deck-hint {
  margin-right: 2px;
  color: var(--sm-text-muted);
  font-size: 10px;
}

.sm-deck-nav-btn {
  appearance: none;
  display: grid;
  width: 22px;
  height: 22px;
  place-items: center;
  border: 1px solid var(--sm-border);
  border-radius: 2px;
  background: var(--sm-recess);
  color: var(--sm-text-secondary);
  cursor: pointer;
  transition:
    border-color 150ms ease,
    background-color 150ms ease,
    color 150ms ease;
}

.sm-deck-nav-btn:hover {
  border-color: var(--sm-gold-btn-border);
  background: var(--sm-gold-btn-bg);
  color: var(--sm-gold);
}

.sm-deck-nav-btn:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

.sm-md {
  color: var(--sm-text-secondary);
  font-size: 11.5px;
  line-height: 1.58;

  :deep(> :first-child) {
    margin-top: 0;
  }

  :deep(> :last-child) {
    margin-bottom: 0;
  }

  :deep(p) {
    margin: 5px 0;
  }

  :deep(h1),
  :deep(h2),
  :deep(h3),
  :deep(h4),
  :deep(h5),
  :deep(h6) {
    margin: 8px 0 4px;
    color: var(--sm-text-primary);
    font-size: 12px;
    font-weight: 650;
    line-height: 1.4;
  }

  :deep(strong),
  :deep(b) {
    color: var(--sm-text-primary);
    font-weight: 600;
  }

  :deep(em),
  :deep(i) {
    font-style: italic;
  }

  :deep(ul),
  :deep(ol) {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 6px 0;
    padding: 0;
    list-style: none;
  }

  :deep(ul > li) {
    position: relative;
    padding: 5px 0 5px 13px;
    border-top: 1px solid var(--sm-border-subtle);
    line-height: 1.58;
  }

  :deep(ul > li:first-child) {
    padding-top: 2px;
    border-top: 0;
  }

  :deep(ul > li::before) {
    content: '';
    position: absolute;
    top: 11px;
    left: 2px;
    width: 4px;
    height: 4px;
    border-radius: 50%;
    background: var(--sm-gold-bright);
  }

  :deep(ul > li:first-child::before) {
    top: 8px;
  }

  :deep(ol) {
    counter-reset: sm-ol;
  }

  :deep(ol > li) {
    position: relative;
    padding: 4px 0 4px 20px;
    border-top: 1px dashed color-mix(in srgb, var(--sm-border-subtle) 85%, transparent);
    counter-increment: sm-ol;
    line-height: 1.55;
  }

  :deep(ol > li:first-child) {
    padding-top: 2px;
    border-top: 0;
  }

  :deep(ol > li::before) {
    content: counter(sm-ol, decimal-leading-zero);
    position: absolute;
    top: 5px;
    left: 0;
    color: var(--sm-gold);
    font-family: var(--ds-font-mono);
    font-size: 9.5px;
    font-weight: 600;
  }

  :deep(ol > li:first-child::before) {
    top: 3px;
  }

  :deep(li > p) {
    margin: 2px 0;
  }

  :deep(li > ul),
  :deep(li > ol) {
    margin-top: 4px;
    padding-left: 4px;
  }

  :deep(blockquote) {
    margin: 6px 0;
    padding: 4px 8px;
    border-left: 2px solid var(--sm-border-strong);
    background: color-mix(in srgb, var(--sm-surface) 60%, transparent);
    color: var(--sm-text-muted);
  }

  :deep(hr) {
    margin: 7px 0;
    border: 0;
    border-top: 1px dashed var(--sm-border-subtle);
  }

  :deep(code) {
    padding: 1px 4px;
    border-radius: 2px;
    background: var(--sm-recess);
    color: var(--sm-text-primary);
    font-family: var(--ds-font-mono);
    font-size: 10.5px;
  }

  :deep(pre) {
    margin: 6px 0;
    padding: 7px 9px;
    overflow-x: auto;
    border: 1px solid var(--sm-border-subtle);
    border-radius: 2px;
    background: var(--sm-recess);
  }

  :deep(pre code) {
    padding: 0;
    background: transparent;
  }

  :deep(table) {
    width: 100%;
    margin: 6px 0;
    border-collapse: collapse;
    font-size: 11px;
  }

  :deep(th),
  :deep(td) {
    padding: 4px 6px;
    border: 1px solid var(--sm-border-subtle);
    text-align: left;
  }

  :deep(th) {
    background: var(--sm-recess);
    color: var(--sm-text-primary);
    font-weight: 600;
  }

  :deep(a[data-external-href]) {
    color: var(--sm-gold);
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: pointer;
  }

  :deep(a[data-external-href]:focus-visible) {
    outline: 2px solid var(--sm-gold);
    outline-offset: 2px;
  }
}

.sm-empty-levels {
  margin: 0;
  padding: 7px 9px;
  border: 1px dashed var(--sm-border);
  border-radius: 2px;
  color: var(--sm-text-muted);
  font-size: 11px;
  line-height: 1.5;
}

// 内联通知与反馈提示
.sm-notice {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 7px 10px;
  border: 1px solid var(--sm-border);
  border-radius: 3px;
  background: var(--sm-recess);
  color: var(--sm-text-secondary);
  font-size: 11px;
  line-height: 1.5;
}

.sm-notice.is-warning {
  border-color: color-mix(in srgb, var(--sm-warning) 52%, transparent);
  color: var(--sm-text-primary);
}

.sm-notice.is-success {
  border-color: color-mix(in srgb, var(--sm-teal) 52%, transparent);
  color: var(--sm-text-primary);
}

.sm-notice.is-error {
  border-color: color-mix(in srgb, var(--sm-error) 52%, transparent);
  color: var(--sm-error);
}

.sm-inline-link {
  appearance: none;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--sm-gold);
  font-family: inherit;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.sm-inline-link:hover {
  text-decoration: underline;
  text-underline-offset: 2px;
}

// =============== 右栏固定底部操作舱 ===============
.sm-footer-dock {
  grid-column: 2;
  grid-row: 4;
  display: flex;
  height: 52px;
  flex: none;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 16px 0 18px;
  border-top: 1px solid var(--sm-border-subtle);
  background: var(--sm-surface);
}

.sm-footer-left {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
}

.sm-footer-claim-form {
  display: flex;
  min-width: 0;
  width: 100%;
  max-width: 290px;
  align-items: center;
  gap: 6px;
}

.sm-footer-claim-input {
  min-width: 0;
  height: 30px;
  flex: 1;
  padding: 0 10px;
  border: 1px solid var(--sm-border);
  border-radius: 5px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  font-size: 11px;
  outline: none;
  transition: border-color 160ms ease;
}

.sm-footer-claim-input::placeholder {
  color: var(--sm-text-muted);
  font-family: var(--ds-font-ui);
}

.sm-footer-claim-input:focus {
  border-color: var(--sm-gold-bright);
}

.sm-footer-claim-btn {
  appearance: none;
  height: 30px;
  flex: none;
  padding: 0 11px;
  border: 1px solid var(--sm-border);
  border-radius: 5px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.sm-footer-claim-btn:hover:not(:disabled) {
  border-color: var(--sm-gold-btn-border);
  background: var(--sm-gold-btn-bg);
  color: var(--sm-gold);
}

.sm-footer-claim-btn:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

.sm-footer-claim-btn:disabled {
  opacity: 0.48;
  cursor: not-allowed;
}

.sm-dock-link {
  appearance: none;
  display: inline-flex;
  height: 28px;
  align-items: center;
  gap: 5px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--sm-text-muted);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease,
    color 160ms ease;
}

.sm-dock-link:hover,
.sm-dock-link.is-active {
  border-color: var(--sm-border);
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
}

.sm-dock-link:focus-visible {
  outline: 2px solid var(--sm-gold);
  outline-offset: 2px;
}

.sm-cta-btn {
  position: relative;
  appearance: none;
  display: inline-flex;
  height: 32px;
  flex: none;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 0 16px;
  overflow: hidden;
  border: 1px solid var(--sm-border-strong);
  border-radius: 5px;
  background: var(--sm-card-bg);
  color: var(--sm-text-primary);
  isolation: isolate;
  font-family: inherit;
  font-size: 12px;
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 240ms var(--sm-ease),
    color 200ms ease,
    box-shadow 260ms var(--sm-ease);

  > span,
  > svg {
    position: relative;
    z-index: 2;
  }

  // 第一阶段：悬停时金色基底从左至右铺满整枚按钮，移出时顺势向右侧退场消失。
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 0;
    background: linear-gradient(105deg, #f3ca52 0%, #e5a61c 50%, #f1c142 100%);
    transform: scaleX(0);
    transform-origin: right center;
    pointer-events: none;
    transition: transform 340ms var(--sm-ease);
  }

  // 第二阶段：铺满后衔接无缝 200% 周期金色流光循环（0% 与 50% 完全等价，纯 transform 零接缝）。
  &::after {
    content: '';
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 1;
    width: 200%;
    background: linear-gradient(
      108deg,
      transparent 0%,
      rgb(255 247 204 / 0.58) 13%,
      rgb(206 132 4 / 0.26) 25%,
      transparent 38%,
      transparent 50%,
      rgb(255 247 204 / 0.58) 63%,
      rgb(206 132 4 / 0.26) 75%,
      transparent 88%,
      transparent 100%
    );
    opacity: 0;
    pointer-events: none;
    animation: sm-cta-gold-flow 2.3s linear infinite;
    animation-play-state: paused;
    transition: opacity 140ms ease;
  }
}

.sponsor-modal-backdrop.is-dark .sm-cta-btn::before {
  background: linear-gradient(105deg, #f9d86c 0%, #ebb42a 50%, #f7cf58 100%);
}

.sm-cta-btn:hover:not(:disabled) {
  border-color: var(--sm-cta-border);
  color: var(--sm-gold-contrast);
  box-shadow: var(--sm-cta-shadow-hover);

  &::before {
    transform: scaleX(1);
    transform-origin: left center;
  }

  &::after {
    opacity: 1;
    animation-play-state: running;
    transition: opacity 240ms ease 180ms;
  }
}

.sm-cta-btn:active:not(:disabled) {
  border-color: var(--sm-cta-border-hover);
}

.sm-cta-btn:focus-visible {
  outline: 2px solid var(--sm-gold-bright);
  outline-offset: 2px;
}

.sm-cta-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.sm-cta-btn.is-unavailable:disabled {
  border-color: var(--sm-border);
  background: var(--sm-recess);
  color: var(--sm-text-muted);
  box-shadow: none;
  opacity: 1;
  cursor: not-allowed;
}

@keyframes sm-cta-gold-flow {
  from {
    transform: translate3d(-50%, 0, 0);
  }
  to {
    transform: translate3d(0%, 0, 0);
  }
}

// =============== 弹窗显隐过渡与动效约束 ===============
.sponsor-modal-enter-active,
.sponsor-modal-leave-active {
  transition: opacity 190ms var(--sm-ease);
}

.sponsor-modal-enter-active .sm-frame,
.sponsor-modal-leave-active .sm-frame {
  transition: transform 220ms var(--sm-ease), opacity 190ms var(--sm-ease);
}

.sponsor-modal-enter-from,
.sponsor-modal-leave-to {
  opacity: 0;
}

.sponsor-modal-enter-from .sm-frame,
.sponsor-modal-leave-to .sm-frame {
  opacity: 0;
  transform: translateY(8px) scale(0.985);
}

@keyframes sm-rotate {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

.sponsor-modal-backdrop.is-motion-off,
.sponsor-modal-backdrop.is-motion-off .sm-frame,
.sponsor-modal-backdrop.is-motion-off .sm-group-pill,
.sponsor-modal-backdrop.is-motion-off .sm-cta-btn,
.sponsor-modal-backdrop.is-motion-off .sm-cta-btn::before,
.sponsor-modal-backdrop.is-motion-off .sm-cta-btn::after,
.sponsor-modal-backdrop.is-motion-off .sm-meter-fill,
.sponsor-modal-backdrop.is-motion-off .sm-cascade-card,
.sponsor-modal-backdrop.is-motion-off .sm-cascade-card::before,
.sponsor-modal-backdrop.is-motion-off .sm-cascade-card::after,
.sponsor-modal-backdrop.is-motion-off .sm-cascade-body-wrap,
.sponsor-modal-backdrop.is-motion-off .sm-deck-dot {
  transition: none;
  animation: none;
}

.sponsor-modal-backdrop.is-motion-off .sm-cta-btn::after {
  opacity: 0;
}

.sponsor-modal-backdrop.is-motion-off .sm-icon-btn.is-spinning svg,
.sponsor-modal-backdrop.is-motion-off .sm-spin-icon {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .sponsor-modal-enter-active,
  .sponsor-modal-leave-active,
  .sponsor-modal-enter-active .sm-frame,
  .sponsor-modal-leave-active .sm-frame,
  .sm-group-pill,
  .sm-cta-btn,
  .sm-cta-btn::before,
  .sm-cta-btn::after,
  .sm-meter-fill,
  .sm-cascade-card,
  .sm-cascade-body-wrap,
  .sm-deck-dot {
    transition: none;
  }

  .sm-cta-btn::after {
    animation: none;
    opacity: 0;
  }

  .sm-icon-btn.is-spinning svg,
  .sm-spin-icon {
    animation: none;
  }
}

// =============== 窄窗口单栏响应式（<= 760px） ===============
// 说明：切换为固定顶栏 + 单一纵向滚动容器 + 固定底栏操作舱，确保 700×760 无横向溢出且底栏主操作常驻可见。
@media (max-width: 760px) {
  .sponsor-modal-backdrop {
    padding: 14px 12px;
  }

  .sm-frame {
    width: min(676px, calc(100vw - 24px));
    height: min(720px, calc(100vh - 28px));
    max-height: calc(100vh - 28px);
  }

  .sm-card {
    display: flex;
    flex-direction: column;
  }

  .sm-topbar {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--sm-surface-left);
  }

  .sm-brand-head {
    min-width: 0;
    flex: 1;
    padding: 11px 8px 10px 14px;
    border-right: 0;
    background: transparent;
  }

  .sm-plan-head {
    flex: none;
    padding: 10px 12px 10px 4px;
    background: transparent;
  }

  .sm-plan-head-left {
    display: none;
  }

  .sm-meter {
    flex: none;
  }

  .sm-columns {
    display: flex;
    min-height: 0;
    flex: 1;
    flex-direction: column;
    overflow-x: hidden;
    overflow-y: auto;
    scrollbar-width: thin;
  }

  .sm-left-pane {
    flex: none;
    border-right: 0;
    border-bottom: 1px solid var(--sm-border-subtle);
  }

  .sm-left-scroll {
    overflow: visible;
    padding: 12px 14px 11px;
    gap: 10px;
  }

  .sm-credits-box {
    margin-top: 0;
    padding: 10px 14px 12px;
  }

  .sm-right-pane {
    flex: none;
    overflow: visible;
    padding: 12px 14px 14px;
  }

  .sm-section,
  .sm-cascade-deck {
    flex: none;
  }

  .sm-cascade-deck {
    grid-template-rows: 296px;
  }

  .sm-footer-dock {
    padding: 0 14px;
  }
}

@media (max-width: 500px) {
  .sm-credits-actions {
    grid-template-columns: minmax(0, 1fr);
  }

  .sm-cascade-deck {
    --step-x: 8px;
    --step-y: 32px;
  }

  .sm-footer-dock {
    height: auto;
    flex-wrap: wrap;
    padding: 8px 12px;
  }

  .sm-footer-claim-form {
    max-width: none;
  }
}
</style>
