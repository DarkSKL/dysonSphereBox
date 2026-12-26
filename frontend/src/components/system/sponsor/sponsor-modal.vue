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
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import {formatSponsorCents, useSponsorCard} from '../../../composables/system/useSponsorCard'
import {useSponsorModal} from '../../../composables/system/useSponsorModal'
import {usePageAnimations} from '../../../composables/usePageAnimations'
import {useThemeMode} from '../../../composables/useThemeMode'
import {
  SPONSOR_MODAL_COPY,
  type SponsorCommunityGroup,
  type SponsorMissionSegment,
} from '../../../data/sponsor-copy'
import type {SponsorSelection} from '../../../types/sponsor'
import {getForumEmojiByKey, type ForumEmojiItem} from '../../../utils/forum/forum-emojis'
import {copyMultiplayerText} from '../../../utils/multiplayer'
import {renderSponsorMarkdown} from '../../../utils/sponsor-markdown'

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
@use './sponsor-modal';
</style>
