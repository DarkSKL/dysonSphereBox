<script setup lang="ts">
import {Award, Briefcase} from '@lucide/vue'
import {computed} from 'vue'
import {ABOUT_CREW_COMMIT_BASE, ABOUT_CREW_MEMBERS, ABOUT_LEAD_PROFILE} from '../../../data/about-dossier'
import type {AboutAccentTone, AboutTagTone} from '../../../types/about'
import AboutMemberAvatar from './member-avatar.vue'
import AboutSectionHead from './section-head.vue'

// =============== 组件输入 ===============
// 说明：接收页面动画开关，关闭动画时仅保持静态展示，不在样式中引用全局类名。
interface CrewRosterProps {
  readonly animationsEnabled?: boolean
}

withDefaults(defineProps<CrewRosterProps>(), {
  animationsEnabled: true,
})

// =============== 可见乘员与样式映射 ===============
// 说明：过滤标记 hidden 的成员；将角色色系与标签语义映射到全局 --ds-* 变量，不硬编码日夜颜色。
const visibleCrewMembers = computed(() => ABOUT_CREW_MEMBERS.filter((member) => !member.hidden))

const resolveToneColor = (tone: AboutAccentTone): string => {
  if (tone === 'gold') return 'var(--ds-featured-accent)'
  if (tone === 'teal') return 'var(--ds-res-on)'
  return 'var(--ds-brand)'
}

const resolveTagClass = (tone: AboutTagTone): string => {
  if (tone === 'cert') return 'is-cert'
  if (tone === 'career') return 'is-career'
  return 'is-engineering'
}

const calcCommitPercent = (commits?: number): string => {
  if (!commits || commits <= 0) return '0%'
  const ratio = Math.min(100, Math.max(3, (commits / ABOUT_CREW_COMMIT_BASE) * 100))
  return `${ratio.toFixed(1)}%`
}
</script>

<template>
  <!-- ~ 乘员名册分区 -->
  <!-- * 说明：上方为主创档案面板（瞄准环头像、简介及资质/履历/领域标签）；下方为联合开发者档案行 -->
  <!-- * 交互：悬停主创面板时头像瞄准环缓旋；悬停带提示的标签展示详细说明 -->
  <!-- * 依赖：依赖 ABOUT_LEAD_PROFILE、ABOUT_CREW_MEMBERS 与 AboutMemberAvatar 头像组件 -->
  <!-- * 边界：hidden 成员自动隐藏；图片加载失败自动回退矢量头像；关闭页面动画时禁用瞄准环旋转 -->
  <section class="about-section" :class="{ 'is-motion-off': !animationsEnabled }" aria-labelledby="about-crew-title">
    <AboutSectionHead
      id="about-crew-title"
      title="乘员名册"
      meta="核心开发与联合共建"
    />

    <!-- ~ 主创档案 -->
    <article class="lead-card">
      <div class="lead-portrait">
        <svg class="lead-reticle" viewBox="0 0 120 120" fill="none" aria-hidden="true">
          <circle cx="60" cy="60" r="57" stroke="var(--ds-border-default)" />
          <g class="lead-reticle-spin">
            <path d="M16 31 A51 51 0 0 1 89 16" stroke="var(--ds-featured-accent)" stroke-width="1.6" stroke-linecap="round" />
            <path d="M104 89 A51 51 0 0 1 31 104" stroke="var(--ds-brand)" stroke-width="1.2" stroke-linecap="round" stroke-opacity="0.8" />
          </g>
          <g stroke="var(--ds-text-muted)" stroke-opacity="0.7">
            <line x1="60" y1="0" x2="60" y2="6" />
            <line x1="60" y1="114" x2="60" y2="120" />
            <line x1="0" y1="60" x2="6" y2="60" />
            <line x1="114" y1="60" x2="120" y2="60" />
          </g>
        </svg>
        <div class="lead-portrait-img">
          <AboutMemberAvatar
            :preset="ABOUT_LEAD_PROFILE.avatarPreset"
            :src="ABOUT_LEAD_PROFILE.avatarSrc"
            :object-position="ABOUT_LEAD_PROFILE.avatarPosition"
            :name="ABOUT_LEAD_PROFILE.name"
            unique-key="lead-darkskl"
          />
        </div>
      </div>

      <div class="lead-copy">
        <div class="lead-top">
          <h3 class="lead-name type-display">{{ ABOUT_LEAD_PROFILE.name }}</h3>
          <span v-if="ABOUT_LEAD_PROFILE.role" class="lead-role">{{ ABOUT_LEAD_PROFILE.role }}</span>
        </div>
        <p class="lead-bio">{{ ABOUT_LEAD_PROFILE.bio }}</p>

        <!-- ~ 资质、履历与领域标签 -->
        <!-- * 说明：专业认证采用日冕鎏金、管理履历采用星云紫/岩紫、技术方向采用青蓝语义色 -->
        <div class="dossier-tags" aria-label="资质与履历标签">
          <template v-for="tag in ABOUT_LEAD_PROFILE.tags" :key="tag.key">
            <n-tooltip v-if="tag.tooltip" placement="bottom" :style="{ maxWidth: '300px' }">
              <template #trigger>
                <span class="dossier-tag" :class="resolveTagClass(tag.tone)" tabindex="0">
                  <Award v-if="tag.tone === 'cert'" :size="12" :stroke-width="2" class="dossier-tag-icon" aria-hidden="true" />
                  <Briefcase v-else-if="tag.tone === 'career'" :size="11.5" :stroke-width="1.9" class="dossier-tag-icon" aria-hidden="true" />
                  <span v-else class="dossier-tag-dot" aria-hidden="true" />
                  {{ tag.label }}
                </span>
              </template>
              {{ tag.tooltip }}
            </n-tooltip>
            <span v-else class="dossier-tag" :class="resolveTagClass(tag.tone)">
              <Award v-if="tag.tone === 'cert'" :size="12" :stroke-width="2" class="dossier-tag-icon" aria-hidden="true" />
              <Briefcase v-else-if="tag.tone === 'career'" :size="11.5" :stroke-width="1.9" class="dossier-tag-icon" aria-hidden="true" />
              <span v-else class="dossier-tag-dot" aria-hidden="true" />
              {{ tag.label }}
            </span>
          </template>
        </div>
      </div>
    </article>

    <!-- ~ 联合开发者列表 -->
    <div v-if="visibleCrewMembers.length" class="crew-list">
      <div
        v-for="member in visibleCrewMembers"
        :key="member.id"
        class="crew-row"
        :style="{ '--crew-accent': resolveToneColor(member.tone) }"
      >
        <div class="crew-avatar">
          <svg class="crew-avatar-ring" viewBox="0 0 58 58" fill="none" aria-hidden="true">
            <circle cx="29" cy="29" r="28" stroke="var(--ds-border-default)" />
            <path d="M7.5 16.5A25.5 25.5 0 0 1 36.5 4.2" stroke="var(--crew-accent)" stroke-width="1.6" stroke-linecap="round" />
          </svg>
          <div class="crew-avatar-img">
            <AboutMemberAvatar
              :preset="member.avatarPreset"
              :src="member.avatarSrc"
              :object-position="member.avatarPosition"
              :name="member.name"
              :unique-key="member.id"
            />
          </div>
        </div>

        <div class="crew-identity">
          <div class="crew-name">{{ member.name }}</div>
          <span class="crew-role">{{ member.role }}</span>
        </div>

        <div class="crew-body">
          <p class="crew-bio">{{ member.bio }}</p>
          <div v-if="member.tags?.length" class="dossier-tags is-compact">
            <span
              v-for="tag in member.tags"
              :key="tag.key"
              class="dossier-tag"
              :class="resolveTagClass(tag.tone)"
            >
              <span class="dossier-tag-dot" aria-hidden="true" />
              {{ tag.label }}
            </span>
          </div>
        </div>

        <div class="crew-contrib">
          <div class="crew-contrib-top">
            <span>{{ member.commits ? '代码提交' : '参与方式' }}</span>
            <strong v-if="member.commits" class="type-display">{{ member.commits }}</strong>
            <span v-else class="crew-contrib-note">{{ member.contributionLabel }}</span>
          </div>
          <div class="crew-bar" aria-hidden="true">
            <i :style="{ width: calcCommitPercent(member.commits) }" />
          </div>
          <div class="crew-bar-ticks" aria-hidden="true">
            <span />
            <span />
            <span />
            <span />
            <span />
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.lead-card {
  position: relative;
  display: grid;
  grid-template-columns: 120px minmax(0, 1fr);
  gap: 22px;
  align-items: center;
  padding: 20px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: linear-gradient(105deg, var(--about-gold-soft), transparent 46%), var(--about-panel-bg);

  // 与全局 .ds-bracket 同语义的双角括线：左上金色呼应专业资质，右下品牌色呼应工程档案
  &::before,
  &::after {
    position: absolute;
    width: 16px;
    height: 16px;
    pointer-events: none;
    content: '';
  }

  &::before {
    top: -1px;
    left: -1px;
    border-top: 2px solid var(--ds-featured-accent);
    border-left: 2px solid var(--ds-featured-accent);
    border-top-left-radius: 4px;
  }

  &::after {
    right: -1px;
    bottom: -1px;
    border-right: 2px solid var(--ds-brand);
    border-bottom: 2px solid var(--ds-brand);
    border-bottom-right-radius: 4px;
  }
}

.lead-portrait {
  position: relative;
  width: 120px;
  height: 120px;
}

.lead-reticle {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  overflow: visible;
}

.lead-reticle-spin {
  transform-origin: 60px 60px;
  transition: transform 1.2s cubic-bezier(0.22, 1, 0.36, 1);
}

.lead-card:hover .lead-reticle-spin {
  transform: rotate(60deg);
}

.lead-portrait-img {
  position: absolute;
  inset: 16px;
  overflow: hidden;
  border: 1px solid var(--ds-featured-border);
  border-radius: 50%;
}

.lead-top {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 10px;
}

.lead-name {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 24px;
  font-weight: 700;
  line-height: 1.2;
}

.lead-role {
  color: var(--ds-featured-accent);
  font-size: 12px;
  font-weight: 600;
}

.lead-bio {
  max-width: 620px;
  margin: 8px 0 0;
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.78;
}

.dossier-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 12px;

  &.is-compact {
    gap: 6px;
    margin-top: 8px;
  }
}

.dossier-tag {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1;
  cursor: default;
  transition: border-color 150ms ease, background-color 150ms ease;

  &.is-cert {
    border-color: var(--ds-title-sponsor-border);
    background: var(--ds-title-sponsor-bg);
    color: var(--ds-title-sponsor-text);
    box-shadow: var(--ds-title-sponsor-glow);
    font-weight: 600;
  }

  &.is-career {
    border-color: var(--ds-title-rare-border);
    background: var(--ds-title-rare-bg);
    color: var(--ds-title-rare-text);
  }

  &.is-engineering {
    border-color: var(--ds-title-advanced-border);
    background: var(--ds-title-advanced-bg);
    color: var(--ds-title-advanced-text);
  }
}

.dossier-tag-icon {
  flex: 0 0 auto;
}

.dossier-tag-dot {
  width: 4px;
  height: 4px;
  flex: 0 0 auto;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.72;
}

.crew-list {
  margin-top: 10px;
  border-top: 1px solid var(--ds-border-default);
}

.crew-row {
  position: relative;
  display: grid;
  grid-template-columns: 60px 140px minmax(0, 1fr) 170px;
  gap: 16px;
  align-items: center;
  padding: 14px 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: background-color 140ms ease;

  &::before {
    position: absolute;
    top: 10px;
    bottom: 10px;
    left: 0;
    width: 2px;
    background: var(--crew-accent, var(--ds-brand));
    opacity: 0;
    transition: opacity 160ms ease;
    content: '';
  }

  &:hover {
    background: var(--about-ink-soft);

    &::before {
      opacity: 1;
    }
  }
}

.crew-avatar {
  position: relative;
  width: 58px;
  height: 58px;
}

.crew-avatar-ring {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  overflow: visible;
}

.crew-avatar-img {
  position: absolute;
  inset: 4px;
  overflow: hidden;
  border-radius: 50%;
}

.crew-name {
  color: var(--ds-text-primary);
  font-size: 14.5px;
  font-weight: 700;
}

.crew-role {
  display: inline-block;
  margin-top: 4px;
  padding: 1px 7px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  color: var(--crew-accent, var(--ds-brand));
  font-size: 10.5px;
  font-weight: 600;
}

.crew-bio {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 12px;
  line-height: 1.65;
}

.crew-contrib {
  color: var(--ds-text-muted);
  font-size: 11px;
}

.crew-contrib-top {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  margin-bottom: 5px;

  strong {
    color: var(--ds-text-primary);
    font-size: 13px;
    font-weight: 600;
  }
}

.crew-contrib-note {
  color: var(--ds-text-primary);
}

.crew-bar {
  position: relative;
  height: 3px;
  background: var(--ds-border-subtle);

  i {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    background: var(--crew-accent, var(--ds-brand));
  }
}

.crew-bar-ticks {
  display: flex;
  justify-content: space-between;
  margin-top: 3px;

  span {
    width: 1px;
    height: 3px;
    background: var(--ds-border-default);
  }
}

.is-motion-off .lead-card:hover .lead-reticle-spin {
  transform: none;
}

@media (max-width: 760px) {
  .lead-card {
    grid-template-columns: minmax(0, 1fr);
    align-items: start;
  }

  .crew-row {
    grid-template-columns: 58px minmax(0, 1fr);
  }

  .crew-body,
  .crew-contrib {
    grid-column: 1 / -1;
  }
}
</style>
