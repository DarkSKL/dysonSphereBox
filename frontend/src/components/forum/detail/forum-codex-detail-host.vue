<script setup lang="ts">
import {Icon} from '@iconify/vue'
import trophyIcon from '@iconify-icons/game-icons/trophy-cup'
import {ArrowLeft, ChevronRight} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, ref} from 'vue'
import {useRouter} from 'vue-router'
import {useForumCodex} from '../../../composables/forum/useForumCodex'
import {resolveCatalogEntry} from '../../../services/encyclopedia/catalog'
import {atResearchLevel, researchLevel} from '../../../utils/encyclopedia/research'
import type {EncyclopediaAchievement, EncyclopediaEntry, EncyclopediaKey} from '../../../types/encyclopedia'
import type {ForumCodexRef} from '../../../types/forum'
import EntryDetail from '../../dysonSphere/encyclopedia/entry-detail.vue'
import EntryIcon from '../../dysonSphere/encyclopedia/entry-icon.vue'
import {findForumAchievement, getForumAchievementGroupLabel} from '../content/forum-codex-meta'

// =============== 帖子图鉴详情统一弹窗宿主 ===============
// 说明：在帖子阅读页原地响应正文与回复中的游戏图鉴点击事件，6 类图鉴（建筑/物品/配方/科技/资源/成就）
//       统一以同尺寸居中弹窗呈现，并维护跨条目与成就的连续返回历史栈，绝不离开当前帖子。
// 边界：不修改路由 query；遇到当前离线图鉴尚未收录的未来版本编号时温和提示。

type CodexTrailItem =
  | {readonly kind: 'entity'; readonly key: EncyclopediaKey; readonly level?: number}
  | {readonly kind: 'achievement'; readonly achievement: EncyclopediaAchievement}

const router = useRouter()
const message = useMessage()
const {load} = useForumCodex()

const entityModalOpen = ref(false)
const activeKey = ref<EncyclopediaKey | null>(null)
const activeLevel = ref<number | undefined>(undefined)
const historyTrail = ref<CodexTrailItem[]>([])

const achievementOpen = ref(false)
const activeAchievement = ref<EncyclopediaAchievement | null>(null)

const activePrototype = computed<EncyclopediaEntry | undefined>(() => (
  activeKey.value ? resolveCatalogEntry(activeKey.value) : undefined
))

const resolvedLevel = computed<number | undefined>(() => {
  const research = activePrototype.value?.research
  return research ? researchLevel(research, activeLevel.value) : undefined
})

const activeEntry = computed<EncyclopediaEntry | undefined>(() => (
  activePrototype.value ? atResearchLevel(activePrototype.value, resolvedLevel.value) : undefined
))

const achievementGroupLabel = computed(() => (
  activeAchievement.value ? getForumAchievementGroupLabel(activeAchievement.value.group) : ''
))

const achievementRelatedEntries = computed<Array<{key: EncyclopediaKey; entry: EncyclopediaEntry}>>(() => {
  const related = activeAchievement.value?.related ?? []
  return related.flatMap((key) => {
    const entry = resolveCatalogEntry(key)
    return entry ? [{key, entry}] : []
  })
})

function openEntityKey(key: EncyclopediaKey, level?: number, remember = true): void {
  const entry = resolveCatalogEntry(key)
  if (!entry) {
    message.warning('当前离线图鉴暂未收录该条目')
    return
  }
  const targetLevel = entry.research ? researchLevel(entry.research, level) : undefined
  if (activeKey.value === key && resolvedLevel.value === targetLevel && entityModalOpen.value) return
  if (remember) {
    if (entityModalOpen.value && activeKey.value) {
      historyTrail.value.push({kind: 'entity', key: activeKey.value, level: resolvedLevel.value})
    } else if (achievementOpen.value && activeAchievement.value) {
      historyTrail.value.push({kind: 'achievement', achievement: activeAchievement.value})
    }
  }
  achievementOpen.value = false
  activeKey.value = key
  activeLevel.value = targetLevel
  entityModalOpen.value = true
}

function handleBack(): void {
  const prev = historyTrail.value.pop()
  if (!prev) return
  if (prev.kind === 'achievement') {
    entityModalOpen.value = false
    activeAchievement.value = prev.achievement
    achievementOpen.value = true
    return
  }
  openEntityKey(prev.key, prev.level, false)
}

function handleSelectLevel(value: number | null): void {
  const research = activePrototype.value?.research
  if (!research) return
  activeLevel.value = researchLevel(research, value ?? research.level)
}

function closeEntityModal(): void {
  entityModalOpen.value = false
  historyTrail.value = []
}

function closeAchievementModal(): void {
  achievementOpen.value = false
  historyTrail.value = []
}

function handleNavigate(path: string): void {
  closeEntityModal()
  closeAchievementModal()
  void router.push(path)
}

async function open(refItem: ForumCodexRef): Promise<void> {
  await load()
  if (refItem.kind === 'achievement') {
    const achievement = findForumAchievement(refItem.id)
    if (!achievement) {
      message.warning(`当前离线图鉴暂未收录成就「${refItem.label}」`)
      return
    }
    entityModalOpen.value = false
    historyTrail.value = []
    activeAchievement.value = achievement
    achievementOpen.value = true
    return
  }
  historyTrail.value = []
  openEntityKey(`${refItem.kind}:${refItem.id}` as EncyclopediaKey, undefined, false)
}

function close(): void {
  closeEntityModal()
  closeAchievementModal()
}

defineExpose({open, close})
</script>

<template>
  <!-- ~ 游戏图鉴实体详情弹窗（与成就详情弹窗保持统一居中尺寸与顶栏骨架） -->
  <!-- * 说明：复用 EntryDetail 的 modal 形态，支持关联条目弹窗内跳转、研究等级调节与历史返回 -->
  <!-- * 边界：不改动当前论坛路由，关闭后直接回到帖子阅读位置 -->
  <EntryDetail
    presentation="modal"
    :show="entityModalOpen"
    :entry="activeEntry"
    :level="resolvedLevel"
    :can-go-back="historyTrail.length > 0"
    @close="closeEntityModal"
    @back="handleBack"
    @open="(key, level) => openEntityKey(key, level, true)"
    @level="handleSelectLevel"
    @navigate="handleNavigate"
  />

  <!-- ~ 游戏成就详情弹窗（与图鉴实体详情弹窗统一尺寸、顶栏与滚动容器） -->
  <!-- * 说明：展示成就编号、名称、分组、特殊模式要求、达成条件、提示与关联图鉴条目 -->
  <!-- * 交互：点击关联图鉴条目直接切换至对应图鉴详情弹窗，并可通过左上角返回按钮回到当前成就 -->
  <n-modal
    :show="achievementOpen"
    preset="card"
    :auto-focus="false"
    :segmented="{content: true}"
    transform-origin="center"
    class="forum-achievement-modal"
    style="width: min(92vw, 560px);"
    :content-style="{padding: '0'}"
    @update:show="value => !value && closeAchievementModal()"
  >
    <template #header>
      <div class="ach-detail-bar">
        <button
          v-if="historyTrail.length > 0"
          type="button"
          aria-label="返回上一条目"
          class="ach-back-button"
          @click="handleBack"
        >
          <ArrowLeft :size="17" />
        </button>
        <span>游戏成就详情</span>
      </div>
    </template>

    <n-scrollbar style="max-height: min(74vh, 620px);" content-style="padding: 20px 24px 24px;">
      <div v-if="activeAchievement" class="ach-detail">
        <div class="ach-head">
          <span class="ach-badge-icon" aria-hidden="true">
            <Icon :icon="trophyIcon" :width="26" :height="26" />
          </span>
          <div class="ach-head-copy">
            <div class="ach-meta-row">
              <span class="ach-id type-display">#{{ String(activeAchievement.id).padStart(3, '0') }}</span>
              <span class="ach-group">{{ achievementGroupLabel }}</span>
              <span v-if="activeAchievement.combat" class="ach-flag is-combat">黑雾模式</span>
              <span v-if="activeAchievement.noMetadata" class="ach-flag">不可使用元数据</span>
            </div>
            <h3 class="ach-name">{{ activeAchievement.name }}</h3>
          </div>
        </div>

        <section class="ach-section">
          <h4 class="ach-section-label">达成条件</h4>
          <p class="ach-condition">{{ activeAchievement.condition }}</p>
        </section>

        <section v-if="activeAchievement.tip" class="ach-section is-tip">
          <h4 class="ach-section-label">达成提示</h4>
          <p class="ach-tip">{{ activeAchievement.tip }}</p>
        </section>

        <section v-if="achievementRelatedEntries.length" class="ach-section">
          <h4 class="ach-section-label">关联图鉴条目</h4>
          <div class="ach-related-list">
            <button
              v-for="item in achievementRelatedEntries"
              :key="item.key"
              type="button"
              class="ach-related-btn ds-bracket-hover"
              @click="openEntityKey(item.key, undefined, true)"
            >
              <EntryIcon :entry="item.entry" :size="24" />
              <span>{{ item.entry.name.zh }}</span>
              <ChevronRight :size="13" aria-hidden="true" />
            </button>
          </div>
        </section>
      </div>
    </n-scrollbar>
  </n-modal>
</template>

<style scoped lang="scss">
.ach-detail-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 15px;
  font-weight: 600;
}

.ach-back-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 4px;
  padding: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.ach-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.ach-head {
  display: flex;
  align-items: center;
  gap: 14px;
}

.ach-badge-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 48px;
  height: 48px;
  border-radius: 4px;
  border: 1px solid var(--ds-warning-border);
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  flex-shrink: 0;
}

.ach-head-copy {
  flex: 1;
  min-width: 0;
}

.ach-meta-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 4px;
}

.ach-id {
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.ach-group {
  padding: 0 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 18px;
}

.ach-flag {
  padding: 0 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  color: var(--ds-text-secondary);
  font-size: 11px;
  line-height: 18px;

  &.is-combat {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.ach-name {
  margin: 0;
  font-size: 17px;
  font-weight: 700;
  color: var(--ds-text-primary);
  line-height: 1.35;
}

.ach-section {
  display: flex;
  flex-direction: column;
  gap: 6px;

  &.is-tip {
    padding: 10px 12px;
    border: 1px solid var(--ds-border-subtle);
    border-radius: 4px;
    background: var(--ds-bg-panel);
  }
}

.ach-section-label {
  margin: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--ds-text-muted);
}

.ach-condition,
.ach-tip {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--ds-text-primary);
}

.ach-tip {
  font-size: 12.5px;
  color: var(--ds-text-secondary);
}

.ach-related-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.ach-related-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  > svg {
    color: var(--ds-text-muted);
  }

  &:hover {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
  }
}
</style>
