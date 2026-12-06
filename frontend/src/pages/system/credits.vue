<script setup lang="ts">
import {
  Heart,
  RefreshCw,
  SlidersHorizontal,
} from '@lucide/vue'
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'
import {BrowserOpenURL} from '../../../wailsjs/runtime/runtime'
import OrbitalLoader from '../../components/common/orbital-loader.vue'
import SponsorPopover from '../../components/system/about/sponsor-popover.vue'
import MarqueeWall from '../../components/system/credits/marquee-wall.vue'
import MyAcknowledgmentPopover from '../../components/system/credits/my-acknowledgment-popover.vue'
import {useCreditsPage} from '../../composables/system/useCreditsPage'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {useThemeMode} from '../../composables/useThemeMode'
import {ABOUT_DISCLAIMER} from '../../data/about-dossier'
import {loadServerAddress} from '../services/server'
import type {SponsorAcknowledgmentVisibility} from '../../types/sponsor'

definePage({meta: {layout: 'main', title: '致谢', fullBleed: true}})

// =============== 独立致谢页 · 纯致谢墙 ===============
// 说明：移除下方冗余的分级与静态目录表格，聚焦纯粹的全幅横向致谢墙体验：
//       上方为简洁居中页头与「成为赞助者 / 管理我的致谢」入口，中段铺展全视口宽度横向滚动墙
//       （用户赞助卡片左侧带真实头像，开源与社区鸣谢保持纯排版），底部保留一行克制的免责说明。
// 使用：注册在全局系统导航栏（与日志、星纪、全局设置同级），路由为 /system/credits。
// 边界：挂载时同步服务器有效地址以支持相对路径头像解析；账号登录弹窗打开期间保护切角浮卡不被误收起。

const {isDarkMode} = useThemeMode()
const {pageAnimationsEnabled, loadPageAnimations} = usePageAnimations()
const credits = useCreditsPage()

type ActiveOverlay = 'none' | 'my' | 'sponsor'
const activeOverlay = ref<ActiveOverlay>('none')
const dockRef = ref<HTMLElement | null>(null)

const myPopoverOpen = computed(() => activeOverlay.value === 'my')
const sponsorPopoverOpen = computed(() => activeOverlay.value === 'sponsor')

const isBusyRefreshing = computed(() => (
  credits.listRefreshing.value || credits.listLoading.value || credits.myLoading.value
))

// =============== 浮卡开关与事件联动 ===============
const openMySettings = (): void => {
  activeOverlay.value = 'my'
  if (credits.isVerifiedAccount.value && !credits.mySettings.value && !credits.myLoading.value) {
    void credits.loadMyAcknowledgment()
  }
}

const toggleMyPopover = (): void => {
  if (activeOverlay.value === 'my') {
    activeOverlay.value = 'none'
    return
  }
  openMySettings()
}

const openSponsor = (): void => {
  activeOverlay.value = 'sponsor'
}

const toggleSponsorPopover = (): void => {
  activeOverlay.value = activeOverlay.value === 'sponsor' ? 'none' : 'sponsor'
}

const handleSaveMyAcknowledgment = (overrideVisibility?: SponsorAcknowledgmentVisibility): void => {
  void credits.saveMyAcknowledgment(overrideVisibility)
}

const handleRefreshAll = (): void => {
  if (isBusyRefreshing.value) return
  void credits.refreshAll()
}

const openUrl = (url: string): void => {
  BrowserOpenURL(url)
}

// =============== 外点收起与账号弹窗保护 ===============
const handleDocumentPointerDown = (event: PointerEvent): void => {
  if (activeOverlay.value === 'none') return
  if (document.body.classList.contains('account-modal-open')) return
  const target = event.target as HTMLElement | null
  if (!target) return
  if (dockRef.value?.contains(target)) return
  if (target.closest('[data-popover-trigger]')) return
  activeOverlay.value = 'none'
}

const handleWindowKeyDown = (event: KeyboardEvent): void => {
  if (event.key !== 'Escape' || activeOverlay.value === 'none') return
  if (document.body.classList.contains('account-modal-open')) return
  activeOverlay.value = 'none'
}

onMounted(() => {
  void loadPageAnimations()
  void loadServerAddress().catch(() => {})
  document.addEventListener('pointerdown', handleDocumentPointerDown)
  window.addEventListener('keydown', handleWindowKeyDown)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', handleDocumentPointerDown)
  window.removeEventListener('keydown', handleWindowKeyDown)
})
</script>

<template>
  <!-- ~ 独立致谢页（纯致谢墙布局） -->
  <!-- * 说明：满幅通透铺设在 CosmicBackdrop 之上，呈现居中页头、全幅横向致谢墙与底部免责声明 -->
  <!-- * 交互：点击「成为赞助者 / 管理我的致谢」在右上角展开互斥切角浮卡；墙内悬停自动暂停并支持分页加载 -->
  <!-- * 依赖：useCreditsPage、MarqueeWall、MyAcknowledgmentPopover、SponsorPopover -->
  <!-- * 边界：通过 fullBleed 居中铺展在桌面视口内，超小窗口下可平稳纵向滚动无截断 -->
  <section
    class="credits-page"
    :class="{ 'is-dark': isDarkMode, 'is-motion-off': !pageAnimationsEnabled }"
    aria-label="致谢"
  >
    <!-- ~ 右上角操作锚点与互斥切角浮卡 -->
    <div ref="dockRef" class="floating-dock">
      <div
        class="dock-bar"
        :class="{ 'is-elevated': myPopoverOpen || sponsorPopoverOpen }"
      >
        <template v-if="myPopoverOpen || sponsorPopoverOpen">
          <button
            type="button"
            class="dock-pill"
            :class="{ 'is-open': myPopoverOpen }"
            :aria-expanded="myPopoverOpen"
            aria-haspopup="dialog"
            @click.stop="toggleMyPopover"
          >
            <span v-if="credits.mySettings.value?.listed" class="live-dot" aria-hidden="true" />
            <SlidersHorizontal v-else :size="12" :stroke-width="1.85" />
            <span>我的致谢</span>
          </button>

          <button
            type="button"
            class="dock-pill is-gold"
            :class="{ 'is-open': sponsorPopoverOpen }"
            :aria-expanded="sponsorPopoverOpen"
            aria-haspopup="dialog"
            @click.stop="toggleSponsorPopover"
          >
            <Heart :size="12" :stroke-width="1.9" />
            <span>赞助支持</span>
          </button>

          <span class="dock-sep" aria-hidden="true" />
        </template>

        <button
          type="button"
          class="dock-refresh-btn"
          :class="{ 'is-spinning': isBusyRefreshing }"
          :disabled="isBusyRefreshing"
          title="刷新致谢墙"
          aria-label="刷新致谢墙"
          @click.stop="handleRefreshAll"
        >
          <RefreshCw :size="13" :stroke-width="1.85" />
        </button>
      </div>

      <MyAcknowledgmentPopover
        :open="myPopoverOpen"
        :animations-enabled="pageAnimationsEnabled"
        :is-verified-account="credits.isVerifiedAccount.value"
        :needs-password-change="credits.needsPasswordChange.value"
        :is-account-offline="credits.isAccountOffline.value"
        :settings="credits.mySettings.value"
        :loading="credits.myLoading.value"
        :saving="credits.mySaving.value"
        :error-message="credits.myError.value"
        :save-feedback="credits.mySaveFeedback.value"
        :draft-visibility="credits.draftVisibility.value"
        :draft-display-name="credits.draftDisplayName.value"
        :draft-message="credits.draftMessage.value"
        :display-name-runes="credits.displayNameRunes.value"
        :message-runes="credits.messageRunes.value"
        :local-validation-error="credits.localValidationError.value"
        :has-pending-draft-change="credits.hasPendingDraftChange.value"
        @update:draft-visibility="(v) => { credits.draftVisibility.value = v }"
        @update:draft-display-name="(v) => { credits.draftDisplayName.value = v }"
        @update:draft-message="(v) => { credits.draftMessage.value = v }"
        @save="handleSaveMyAcknowledgment"
        @refresh="credits.loadMyAcknowledgment()"
        @login="credits.openLoginDialog()"
        @retry-verify="credits.retryAccountVerify()"
        @open-sponsor="openSponsor"
      />

      <SponsorPopover
        :open="sponsorPopoverOpen"
        :animations-enabled="pageAnimationsEnabled"
        @open-url="openUrl"
      />
    </div>

    <!-- ~ 纯致谢墙垂直舞台 -->
    <div class="credits-stage">
      <!-- 1. 简洁居中页头 -->
      <header class="credits-hero">
        <h1 class="hero-title">致谢</h1>
        <p class="hero-desc">
          戴森球盒子免费开源，感谢每一位赞助者与开源社区伙伴的支持。
        </p>

        <div class="hero-actions">
          <button
            type="button"
            class="hero-primary-btn"
            data-popover-trigger
            :aria-expanded="sponsorPopoverOpen"
            @click="toggleSponsorPopover"
          >
            <Heart :size="14" :stroke-width="2" class="hero-heart" />
            <span>成为赞助者</span>
          </button>

          <button
            type="button"
            class="hero-secondary-btn"
            data-popover-trigger
            :aria-expanded="myPopoverOpen"
            @click="toggleMyPopover"
          >
            <span v-if="credits.mySettings.value?.listed" class="live-dot" aria-hidden="true" />
            <SlidersHorizontal v-else :size="13" :stroke-width="1.85" />
            <span>{{ credits.mySettings.value?.listed ? '我的致谢 · 已上榜' : '管理我的致谢' }}</span>
          </button>
        </div>

        <p class="hero-footnote">
          赞助者默认不公开显示，已赞助账号可在「我的致谢」随时开启或撤回。
        </p>

        <div v-if="credits.listLoading.value && credits.groups.value.length === 0" class="hero-status">
          <OrbitalLoader size="xs" inline label="正在同步赞助名单…" />
        </div>

        <div v-else-if="credits.listError.value" class="hero-warn-line">
          <span>{{ credits.listError.value }}</span>
          <button
            type="button"
            class="hero-retry-link"
            @click="credits.loadPublicAcknowledgments('refresh')"
          >
            重试
          </button>
        </div>
      </header>

      <!-- 2. 全幅横向致谢墙主体 -->
      <MarqueeWall
        :groups="credits.groups.value"
        :total-sponsors="credits.totalSponsors.value"
        :loaded-sponsors-count="credits.loadedSponsorsCount.value"
        :has-more-sponsors="credits.hasMoreSponsors.value"
        :loading-more="credits.loadingMore.value"
        :as-of="credits.asOf.value"
        :animations-enabled="pageAnimationsEnabled"
        @open-url="openUrl"
        @load-more="credits.loadMoreSponsors()"
      />

      <!-- 3. 底部克制免责说明 -->
      <footer class="credits-footer">
        <p>{{ ABOUT_DISCLAIMER }}</p>
      </footer>
    </div>
  </section>
</template>

<style scoped lang="scss">
// =============== 致谢页局部双主题语义变量 ===============
// 说明：日间保持白灰黑无彩色基调 + 古铜金 / 松绿；夜间保持深空黑透明材质 + 恒星金 / 能量青。
.credits-page {
  --about-shell: var(--ds-bg-shell);
  --about-panel: var(--ds-bg-panel);
  --about-panel-elevated: #f8f8f8;
  --about-recess: #e5e5e7;
  --about-brand: var(--ds-brand);
  --about-gold: #9b6c14;
  --about-teal: #0e8f7e;
  --about-shadow: 0 12px 28px rgb(24 24 26 / 0.12);

  --wall-surface: rgb(247 247 248 / 0.88);
  --wall-surface-elevated: rgb(252 252 253 / 0.96);
  --wall-recess: rgb(232 232 235 / 0.78);
  --wall-gold: #9b6c14;
  --wall-teal: #0e8f7e;
  // 致谢墙按身份类型区分的名称高亮色（日间严守高对比低饱和色阶，不引入亮蓝）
  --wall-name-sponsor-top: #8a5609;
  --wall-name-sponsor: #9e6b18;
  --wall-name-cocreate: #0c6f63;
  --wall-name-ecosystem: #3b6a55;
  --wall-name-modders: #543a7c;
  --primary-cta-bg: #18181a;
  --primary-cta-hover: #2c2c30;
  --primary-cta-ink: #f6f6f7;
  --primary-cta-heart: #f0be4a;

  --sp-max-height: calc(100vh - 134px);
  --ack-max-height: calc(100vh - 134px);

  position: relative;
  width: 100%;
  height: 100%;
  overflow: hidden;
  background: transparent;
  color: var(--ds-text-primary);
}

.credits-page.is-dark {
  --about-panel-elevated: #0f1624;
  --about-recess: #080d17;
  --about-gold: #ffc93a;
  --about-teal: #42d8c8;
  --about-shadow: 0 14px 36px rgb(0 0 0 / 0.64);

  --wall-surface: rgb(10 15 26 / 0.72);
  --wall-surface-elevated: rgb(15 22 36 / 0.88);
  --wall-recess: rgb(6 10 19 / 0.76);
  --wall-gold: #ffc93a;
  --wall-teal: #42d8c8;
  // 夜间名称高亮色（与全站社区头衔色阶同源，区分赞助、核心共创、生态基石与模组作者）
  --wall-name-sponsor-top: #ffd686;
  --wall-name-sponsor: #f2be68;
  --wall-name-cocreate: #7ed7ff;
  --wall-name-ecosystem: #4be0c0;
  --wall-name-modders: #c8baff;
  --primary-cta-bg: #eef0f7;
  --primary-cta-hover: #ffffff;
  --primary-cta-ink: #080d17;
  --primary-cta-heart: #c98600;
}

// =============== 右上角操作锚点 ===============
.floating-dock {
  position: absolute;
  top: 14px;
  right: 24px;
  z-index: 60;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
}

.dock-bar {
  display: flex;
  align-items: center;
  gap: 2px;
  border-radius: 4px;
  transition:
    padding 180ms ease,
    background-color 180ms ease,
    border-color 180ms ease,
    box-shadow 180ms ease;
}

.dock-bar.is-elevated {
  padding: 3px;
  border: 1px solid var(--ds-border-default);
  background: var(--wall-surface-elevated);
  box-shadow: var(--about-shadow);
  backdrop-filter: blur(10px);
}

.dock-sep {
  width: 1px;
  height: 14px;
  margin: 0 2px;
  background: var(--ds-border-subtle);
}

.dock-pill {
  appearance: none;
  display: inline-flex;
  height: 28px;
  align-items: center;
  gap: 6px;
  padding: 0 11px;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-family: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition:
    background-color 160ms ease,
    color 160ms ease;
}

.dock-pill:hover {
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

.dock-pill.is-open {
  background: var(--ds-active-bg);
  color: var(--ds-text-primary);
}

.dock-pill.is-gold svg {
  color: var(--wall-gold);
}

.dock-pill.is-gold:hover {
  background: color-mix(in srgb, var(--wall-gold) 10%, transparent);
  color: var(--ds-text-primary);
}

.dock-pill.is-gold.is-open {
  background: color-mix(in srgb, var(--wall-gold) 15%, transparent);
  color: var(--wall-gold);
}

.dock-refresh-btn {
  appearance: none;
  display: grid;
  width: 28px;
  height: 28px;
  place-items: center;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition:
    background-color 160ms ease,
    color 160ms ease;
}

.dock-refresh-btn:hover:not(:disabled) {
  background: var(--ds-hover-bg);
  color: var(--ds-text-primary);
}

.dock-refresh-btn:disabled {
  opacity: 0.45;
  cursor: default;
}

.dock-refresh-btn.is-spinning svg {
  animation: credits-spin 0.9s linear infinite;
}

// =============== 纯致谢墙舞台 ===============
.credits-stage {
  display: flex;
  width: 100%;
  height: 100%;
  flex-direction: column;
  justify-content: space-between;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-width: thin;
}

// =============== 居中页头 ===============
.credits-hero {
  display: flex;
  flex: none;
  max-width: 640px;
  margin: 0 auto;
  padding: clamp(28px, 4.5vh, 48px) 32px 12px;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.hero-title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 34px;
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1.2;
}

.hero-desc {
  margin: 12px 0 0;
  color: var(--ds-text-secondary);
  font-size: 14px;
  line-height: 1.65;
}

.hero-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 10px;
  margin-top: 22px;
}

.hero-primary-btn {
  appearance: none;
  display: inline-flex;
  height: 36px;
  align-items: center;
  gap: 7px;
  padding: 0 18px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: var(--primary-cta-bg);
  color: var(--primary-cta-ink);
  font-family: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 160ms ease;
}

.hero-primary-btn:hover {
  background: var(--primary-cta-hover);
}

.hero-heart {
  color: var(--primary-cta-heart);
}

.hero-secondary-btn {
  appearance: none;
  display: inline-flex;
  height: 36px;
  align-items: center;
  gap: 7px;
  padding: 0 15px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--wall-surface);
  color: var(--ds-text-primary);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease;
}

.hero-secondary-btn:hover {
  border-color: var(--ds-border-strong);
  background: var(--wall-surface-elevated);
}

.live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--wall-teal);
}

.hero-footnote {
  margin: 14px 0 0;
  color: var(--ds-text-muted);
  font-size: 12px;
  line-height: 1.55;
}

.hero-status {
  margin-top: 12px;
}

.hero-warn-line {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  padding: 4px 10px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 3px;
  background: var(--wall-surface);
  color: var(--ds-warning);
  font-size: 11.5px;
}

.hero-retry-link {
  appearance: none;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.hero-retry-link:hover {
  text-decoration: underline;
  text-underline-offset: 2px;
}

// =============== 底部克制免责说明 ===============
.credits-footer {
  flex: none;
  width: 100%;
  max-width: 1100px;
  margin: 0 auto;
  padding: 10px 32px 22px;
  text-align: center;
}

.credits-footer p {
  margin: 0;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.6;
  opacity: 0.78;
}

@keyframes credits-spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .dock-refresh-btn.is-spinning svg {
    animation: none;
  }
}
</style>
