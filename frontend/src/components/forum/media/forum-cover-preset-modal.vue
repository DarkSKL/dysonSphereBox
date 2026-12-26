<script setup lang="ts">
import {
  Check,
  FileArchive,
  FileCode2,
  Film,
  LayoutGrid,
  Moon,
  Package,
  RotateCcw,
  Sparkles,
  Sun,
  X,
} from '@lucide/vue'
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {
  forumCoverFallback,
  resolveForumCoverPresetUrl,
} from '../../../composables/forum/useForumCoverPresets'
import {useThemeMode} from '../../../composables/useThemeMode'
import {serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import type {ForumCoverPresetItem} from '../../../types/forum'

// =============== 15 款官方微浮雕预选封面选盘 ===============
// 说明：按 5 组（蓝图 / 视频 / 模组 / 存档 / 图文综合）展示每组 3 款 16:9 官方预选封面，
//       随应用昼/夜主题自动切换浅灰/午夜蓝底图，选用不消耗账号存储配额。
// 交互：宽屏编辑器内紧邻右侧检查器悬浮展开，方便实时对照右侧自动封面预览；支持 5 组 Tab 切换或一键浏览全部 15 款。
// 边界：加载失败时静默回退同主题 card-loading-*.webp 哑光底图，杜绝破图与闪烁；Escape 键可即时关闭。

interface PresetGroupMeta {
  readonly key: string
  readonly label: string
}

const PRESET_GROUPS: readonly PresetGroupMeta[] = [
  {key: 'blueprint', label: '蓝图'},
  {key: 'video', label: '视频'},
  {key: 'mod', label: '模组'},
  {key: 'save', label: '存档'},
  {key: 'general', label: '图文综合'},
]

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly presets: readonly ForumCoverPresetItem[]
  readonly selectedPresetId: string
  readonly autoPresetId?: string
  readonly recommendedGroup?: string
  /** 推荐分组右侧说明文案（论坛发帖与资源发布可按场景定制，默认通用文案） */
  readonly recommendedNote?: string
  /** 未手选预设时的底部状态说明 */
  readonly emptyStatusText?: string
  /** 已选预设时的底部清除按钮文案 */
  readonly clearActionLabel?: string
  readonly disabled?: boolean
  /** 宽屏停靠在右侧检查器左侧，窄屏自动居中弹层展示 */
  readonly docked?: boolean
}>(), {
  autoPresetId: '',
  recommendedGroup: 'general',
  recommendedNote: '契合当前作品类型',
  emptyStatusText: '当前未手动锁定预设 · 随查看者昼/夜主题自动切换',
  clearActionLabel: '恢复自动',
  disabled: false,
  docked: true,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'select', presetId: string): void
  (event: 'restore-auto'): void
}>()

const {themeMode} = useThemeMode()
const activeGroup = ref<string>('blueprint')
const showAllGroups = ref(false)
const failedUrls = ref<Record<string, boolean>>({})

const resolvedRecommendedGroup = computed(() => {
  if (props.recommendedGroup && PRESET_GROUPS.some((g) => g.key === props.recommendedGroup)) {
    return props.recommendedGroup
  }
  const matched = props.presets.find((item) => item.id === props.autoPresetId)
  if (matched?.group) return matched.group
  return 'general'
})

// 按预设分组归类，保持官方白名单的 5 组固定顺序。
const groupedSections = computed(() => {
  const byGroup = new Map<string, ForumCoverPresetItem[]>()
  for (const item of props.presets) {
    const key = item.group || 'general'
    const list = byGroup.get(key) ?? []
    list.push(item)
    byGroup.set(key, list)
  }
  return PRESET_GROUPS
    .map((meta) => ({
      key: meta.key,
      label: byGroup.get(meta.key)?.[0]?.groupName || meta.label,
      items: byGroup.get(meta.key) ?? [],
      recommended: meta.key === resolvedRecommendedGroup.value,
    }))
    .filter((section) => section.items.length > 0)
})

const visibleSections = computed(() => {
  if (showAllGroups.value) {
    // 全部视图下将推荐分组置顶，方便创作者第一时间看到当前帖子最匹配的封面。
    return [...groupedSections.value].sort((a, b) => Number(b.recommended) - Number(a.recommended))
  }
  const found = groupedSections.value.find((section) => section.key === activeGroup.value)
  return found ? [found] : groupedSections.value.slice(0, 1)
})

const selectedPresetItem = computed(() => (
  props.presets.find((item) => item.id === props.selectedPresetId) ?? null
))

function resolvePresetThumbUrl(item: ForumCoverPresetItem): string {
  const theme = themeMode.value
  const key = `${item.id}:${theme}`
  if (failedUrls.value[key]) return forumCoverFallback(theme)
  return resolveForumCoverPresetUrl(
    item.id,
    theme,
    serverEffectiveAddress.value,
    serverAddressReady.value,
  )
}

function handleThumbError(item: ForumCoverPresetItem): void {
  const key = `${item.id}:${themeMode.value}`
  if (!failedUrls.value[key]) {
    failedUrls.value = {...failedUrls.value, [key]: true}
  }
}

watch([themeMode, serverEffectiveAddress, serverAddressReady], () => {
  failedUrls.value = {}
})

watch(() => props.show, (open) => {
  if (!open) return
  failedUrls.value = {}
  const selectedItem = props.presets.find((item) => item.id === props.selectedPresetId)
  activeGroup.value = selectedItem?.group || resolvedRecommendedGroup.value
  showAllGroups.value = false
})

function handleSelectTab(groupKey: string): void {
  showAllGroups.value = false
  activeGroup.value = groupKey
}

function toggleShowAll(): void {
  showAllGroups.value = !showAllGroups.value
}

function handlePickPreset(id: string): void {
  if (props.disabled) return
  emit('select', id)
}

function handleRestoreAuto(): void {
  if (props.disabled) return
  emit('restore-auto')
}

function closePanel(): void {
  emit('update:show', false)
}

function handleWindowKeydown(event: KeyboardEvent): void {
  if (!props.show) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closePanel()
  }
}

watch(() => props.show, (open) => {
  if (typeof window === 'undefined') return
  if (open) {
    window.addEventListener('keydown', handleWindowKeydown, true)
  } else {
    window.removeEventListener('keydown', handleWindowKeydown, true)
  }
}, {immediate: true})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleWindowKeydown, true)
  }
})
</script>

<template>
  <!-- ~ 官方 15 款微浮雕预选封面选盘 -->
  <!-- * 说明：紧邻右侧检查器展开（窄屏自动居中弹层），按 5 组 Tab 或全部视图展示 16:9 昼夜自适应微浮雕封面 -->
  <!-- * 交互：点击缩略图即刻应用为帖子封面并同步右侧预览；支持一键恢复自动封面或切换分组/全部浏览 -->
  <!-- * 依赖：ForumCoverPresetItem、useThemeMode 与 resolveForumCoverPresetUrl -->
  <!-- * 边界：封面加载失败时静默回退至同主题压印底图；选用预设封面不计入账号存储空间 -->
  <Transition name="preset-panel-fade">
    <div
      v-if="show"
      class="cover-preset-layer"
      :class="{'is-docked': docked, 'is-centered': !docked}"
      role="dialog"
      aria-label="选择官方预选封面"
    >
      <div v-if="!docked" class="cover-preset-backdrop" @click="closePanel" />

      <section class="cover-preset-panel" @click.stop>
        <header class="preset-head">
          <div class="preset-head-left">
            <Sparkles :size="14" class="preset-head-icon" aria-hidden="true" />
            <h3 class="preset-head-title">官方预选封面</h3>
            <span class="preset-free-tag">选用不占存储空间</span>
          </div>

          <div class="preset-head-right">
            <span class="preset-theme-pill" :title="themeMode === 'dark' ? '当前跟随夜间主题展示午夜蓝版本' : '当前跟随日间主题展示浅灰版本'">
              <Moon v-if="themeMode === 'dark'" :size="11.5" aria-hidden="true" />
              <Sun v-else :size="11.5" aria-hidden="true" />
              <span>{{ themeMode === 'dark' ? '午夜蓝' : '浅灰昼版' }}</span>
            </span>

            <button
              type="button"
              class="preset-close-btn"
              aria-label="关闭预选封面选盘"
              @click="closePanel"
            >
              <X :size="14" :stroke-width="2" />
            </button>
          </div>
        </header>

        <!-- 5 组分类标签栏 + 全部 15 款切换 -->
        <nav class="preset-tabs-bar" role="tablist" aria-label="预选封面分组">
          <div class="preset-tabs-list">
            <button
              v-for="section in groupedSections"
              :key="section.key"
              type="button"
              role="tab"
              class="preset-tab"
              :class="{
                'is-active': !showAllGroups && activeGroup === section.key,
                'is-recommended': section.recommended,
              }"
              :aria-selected="!showAllGroups && activeGroup === section.key"
              @click="handleSelectTab(section.key)"
            >
              <FileCode2 v-if="section.key === 'blueprint'" :size="12.5" aria-hidden="true" />
              <Film v-else-if="section.key === 'video'" :size="12.5" aria-hidden="true" />
              <Package v-else-if="section.key === 'mod'" :size="12.5" aria-hidden="true" />
              <FileArchive v-else-if="section.key === 'save'" :size="12.5" aria-hidden="true" />
              <Sparkles v-else :size="12.5" aria-hidden="true" />
              <span>{{ section.label }}</span>
              <span v-if="section.recommended" class="tab-rec-tag">推荐</span>
            </button>
          </div>

          <button
            type="button"
            class="preset-all-toggle"
            :class="{'is-active': showAllGroups}"
            :aria-pressed="showAllGroups"
            @click="toggleShowAll"
          >
            <LayoutGrid :size="12.5" aria-hidden="true" />
            <span>{{ showAllGroups ? '按组浏览' : `全部 ${presets.length}` }}</span>
          </button>
        </nav>

        <!-- 缩略图网格主体 -->
        <div class="preset-scroll">
          <div
            v-for="section in visibleSections"
            :key="section.key"
            class="preset-group-block"
          >
            <div v-if="showAllGroups || section.recommended" class="preset-group-head">
              <span class="group-title">{{ section.label }}</span>
              <span v-if="section.recommended" class="group-rec-note">{{ recommendedNote }}</span>
            </div>

            <div class="preset-grid">
              <button
                v-for="item in section.items"
                :key="item.id"
                type="button"
                class="preset-card"
                :class="{
                  'is-selected': selectedPresetId === item.id,
                  'is-auto-match': !selectedPresetId && autoPresetId === item.id,
                }"
                :disabled="disabled"
                :aria-pressed="selectedPresetId === item.id"
                @click="handlePickPreset(item.id)"
              >
                <div class="preset-thumb-wrap">
                  <div class="preset-thumb-base" aria-hidden="true" />
                  <img
                    class="preset-thumb-img"
                    :src="resolvePresetThumbUrl(item)"
                    :alt="item.name"
                    loading="eager"
                    decoding="async"
                    referrerpolicy="no-referrer"
                    draggable="false"
                    @error="handleThumbError(item)"
                  />
                  <span v-if="selectedPresetId === item.id" class="preset-check-badge" aria-hidden="true">
                    <Check :size="11" :stroke-width="2.6" />
                  </span>
                  <span
                    v-else-if="!selectedPresetId && autoPresetId === item.id"
                    class="preset-auto-badge"
                  >
                    自动
                  </span>
                </div>
                <span class="preset-card-name" :title="item.name">{{ item.name }}</span>
              </button>
            </div>
          </div>
        </div>

        <!-- 底部状态与操作条 -->
        <footer class="preset-foot">
          <div class="preset-foot-status">
            <template v-if="selectedPresetItem">
              已选 <strong>{{ selectedPresetItem.groupName }} · {{ selectedPresetItem.name }}</strong> · 随昼/夜自动切换
            </template>
            <template v-else>
              {{ emptyStatusText }}
            </template>
          </div>

          <div class="preset-foot-actions">
            <button
              v-if="selectedPresetId"
              type="button"
              class="preset-foot-btn"
              :disabled="disabled"
              @click="handleRestoreAuto"
            >
              <RotateCcw :size="12" aria-hidden="true" />
              <span>{{ clearActionLabel }}</span>
            </button>
            <n-button size="tiny" type="primary" @click="closePanel">完成</n-button>
          </div>
        </footer>
      </section>
    </div>
  </Transition>
</template>

<style scoped lang="scss">
.cover-preset-layer {
  position: absolute;
  z-index: 30;
  pointer-events: none;

  &.is-docked {
    top: 12px;
    right: 348px;
    bottom: 12px;
    display: flex;
    align-items: flex-start;
    justify-content: flex-end;
    max-width: calc(100% - 364px);
  }

  &.is-centered {
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 16px;
    pointer-events: auto;
  }
}

.cover-preset-backdrop {
  position: absolute;
  inset: 0;
  background: rgb(0 0 0 / 0.34);
}

.cover-preset-panel {
  position: relative;
  z-index: 1;
  pointer-events: auto;
  display: flex;
  flex-direction: column;
  width: min(560px, 100%);
  max-height: 100%;
  border-radius: 4px;
  border: 1px solid var(--ds-border-default);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: 0 12px 32px rgb(0 0 0 / 0.16);
  overflow: hidden;
}

:root[data-theme='dark'] .cover-preset-panel {
  box-shadow: 0 16px 40px rgb(0 0 0 / 0.48);
}

.preset-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  height: 40px;
  padding: 0 10px 0 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.preset-head-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.preset-head-icon {
  color: var(--ds-brand);
  flex-shrink: 0;
}

.preset-head-title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
  white-space: nowrap;
}

.preset-free-tag {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  line-height: 1;
  white-space: nowrap;
}

.preset-head-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.preset-theme-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-size: 11px;
  white-space: nowrap;
}

.preset-close-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.preset-tabs-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 36px;
  padding: 0 10px 0 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel-elevated);
  flex-shrink: 0;
}

.preset-tabs-list {
  display: flex;
  align-items: stretch;
  gap: 14px;
  overflow-x: auto;
  scrollbar-width: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.preset-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 36px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &.is-active {
    color: var(--ds-text-primary);
    font-weight: 600;

    &::after {
      opacity: 1;
      transform: scaleX(1);
    }
  }

  &::after {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 1.5px;
    background: var(--ds-brand);
    opacity: 0;
    transform: scaleX(0.45);
    transition: opacity 150ms ease, transform 160ms ease;
  }
}

.tab-rec-tag {
  padding: 1px 4px;
  border-radius: 2px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  font-size: 9.5px;
  font-weight: 600;
  line-height: 1.2;
}

.preset-all-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11px;
  white-space: nowrap;
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
    font-weight: 600;
  }
}

.preset-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  scrollbar-width: thin;
  scrollbar-color: var(--ds-border-default) transparent;
}

.preset-group-block {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.preset-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.group-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ds-text-secondary);
}

.group-rec-note {
  font-size: 11px;
  color: var(--ds-brand);
}

.preset-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.preset-card {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);

    .preset-thumb-wrap {
      border-color: var(--ds-border-strong);
    }

    .preset-thumb-img {
      transform: scale(1.03);
    }
  }

  &.is-selected {
    color: var(--ds-brand);

    .preset-thumb-wrap {
      border-color: var(--ds-brand);
      box-shadow: 0 0 0 1px var(--ds-brand);
    }

    .preset-card-name {
      color: var(--ds-brand);
      font-weight: 600;
    }
  }

  &.is-auto-match:not(.is-selected) .preset-thumb-wrap {
    border-color: var(--ds-border-strong);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.preset-thumb-wrap {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  overflow: hidden;
  transition: border-color 140ms ease, box-shadow 140ms ease;
}

.preset-thumb-base {
  position: absolute;
  inset: 0;
  background-image: url('../../../assets/images/community/card-loading-light.webp');
  background-size: cover;
  background-position: center;
}

:root[data-theme='dark'] .preset-thumb-base {
  background-image: url('../../../assets/images/community/card-loading-dark.webp');
}

.preset-thumb-img {
  position: relative;
  z-index: 1;
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
}

.preset-check-badge {
  position: absolute;
  top: 5px;
  right: 5px;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 3px;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
}

.preset-auto-badge {
  position: absolute;
  top: 5px;
  right: 5px;
  z-index: 2;
  padding: 1px 5px;
  border-radius: 3px;
  border: 1px solid var(--ds-border-default);
  background: color-mix(in srgb, var(--ds-bg-panel-elevated) 88%, transparent);
  color: var(--ds-text-secondary);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.3;
}

.preset-card-name {
  font-size: 11.5px;
  line-height: 1.3;
  color: var(--ds-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.preset-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 40px;
  padding: 6px 12px 6px 14px;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.preset-foot-status {
  flex: 1;
  min-width: 0;
  font-size: 11.5px;
  color: var(--ds-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  strong {
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.preset-foot-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.preset-foot-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.preset-panel-fade-enter-active,
.preset-panel-fade-leave-active {
  transition: opacity 160ms ease, transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
}

.preset-panel-fade-enter-from,
.preset-panel-fade-leave-to {
  opacity: 0;
  transform: translateX(8px);
}

@media (prefers-reduced-motion: reduce) {
  .preset-panel-fade-enter-active,
  .preset-panel-fade-leave-active,
  .preset-thumb-img {
    transition: none;
    transform: none;
  }
}
</style>
