<script setup lang="ts">
import {
  Bookmark,
  ChevronDown,
  ChevronRight,
  Download,
  Ellipsis,
  Filter,
  RotateCcw,
  Trash2,
  Upload,
} from '@lucide/vue'
import {computed, ref} from 'vue'
import type {SearchGroup} from '../../../types/seed'
import {newGroup, type Mode} from '../../../composables/dysonSphere/useSeedScanner'
import {SEED_RULE_PRESETS, describeRuleDraft, type SeedRulePreset} from '../../../services/dysonSphere/seed-presentation'
import AndOrRows from './and-or-rows.vue'
import RuleGroupEditor from './rule-group-editor.vue'

// =============== 观测台紧凑规则构造器 ===============
// 说明：将模式切换、预设配方与导入/导出/清空收拢至单行标题栏与轻量弹层，主体只聚焦逻辑导轨规则本身；
//       星系模式下仍支持零嵌套弹窗的行内折叠编辑，规则为空时在空态展示快捷配方。
// 边界：只修改传入的 conditionGroups 草稿，不直接执行搜索或写档案。
const props = defineProps<{
  mode: Mode
  blocked: boolean
  conditionGroups: SearchGroup[][]
  starCount: number
  disabled: boolean
  hasError: boolean
  maxGroups: number
  maxLeaves: number
  canPreviewOnGalaxy: boolean
  previewBusy: boolean
}>()

const emit = defineEmits<{
  (event: 'update:mode', mode: Mode): void
  (event: 'update:conditionGroups', groups: SearchGroup[][]): void
  (event: 'reset', preset: boolean): void
  (event: 'importRule'): void
  (event: 'exportRule'): void
  (event: 'previewOnGalaxy'): void
}>()

const expandedGroupKey = ref<string>('0:0')
const presetPopoverOpen = ref(false)
const toolsPopoverOpen = ref(false)

const isGalaxy = computed(() => props.mode === 'galaxy')
const availablePresets = computed(() => SEED_RULE_PRESETS.filter((item) => item.mode === 'both' || item.mode === props.mode))
const groupRowSizes = computed(() => props.conditionGroups.map((row) => row.length))
const atGroupLimit = computed(() => groupRowSizes.value.reduce((total, size) => total + size, 0) >= props.maxGroups)

const isStarRuleEmpty = computed(() => (
  !isGalaxy.value
  && (props.conditionGroups[0]?.[0]?.draft.conditions.length ?? 0) === 0
))

const comparisons = [
  {label: '至少', value: 'Gte'},
  {label: '恰好', value: 'Eq'},
  {label: '至多', value: 'Lte'},
]

function cloneGroups(): SearchGroup[][] {
  return JSON.parse(JSON.stringify(props.conditionGroups)) as SearchGroup[][]
}

function applyPreset(preset: SeedRulePreset): void {
  if (props.disabled) return
  emit('update:conditionGroups', preset.build(props.mode))
  expandedGroupKey.value = '0:0'
  presetPopoverOpen.value = false
}

function updateStarDraft(draft: SearchGroup['draft']): void {
  const next = cloneGroups()
  if (!next[0]?.[0]) {
    emit('update:conditionGroups', [[{...newGroup(), draft}]])
    return
  }
  next[0][0].draft = draft
  emit('update:conditionGroups', next)
}

function addGalaxyGroup(row?: number): void {
  if (props.disabled || atGroupLimit.value) return
  const next = cloneGroups()
  if (row === undefined) {
    next.push([newGroup()])
    expandedGroupKey.value = `${next.length - 1}:0`
  } else {
    next[row].push(newGroup())
    expandedGroupKey.value = `${row}:${next[row].length - 1}`
  }
  emit('update:conditionGroups', next)
}

function removeGalaxyGroup(row: number, column: number): void {
  if (props.disabled) return
  const next = cloneGroups()
  next[row].splice(column, 1)
  if (!next[row].length) next.splice(row, 1)
  if (!next.length) next.push([newGroup()])
  emit('update:conditionGroups', next)
}

function updateGalaxyGroup(row: number, column: number, patch: Partial<SearchGroup>): void {
  if (props.disabled) return
  const next = cloneGroups()
  const target = next[row]?.[column]
  if (!target) return
  next[row][column] = {...target, ...patch}
  emit('update:conditionGroups', next)
}

function toggleGroupExpanded(row: number, column: number): void {
  const key = `${row}:${column}`
  expandedGroupKey.value = expandedGroupKey.value === key ? '' : key
}

function triggerImportRule(): void {
  toolsPopoverOpen.value = false
  emit('importRule')
}

function triggerExportRule(): void {
  toolsPopoverOpen.value = false
  emit('exportRule')
}

function triggerClearRule(): void {
  toolsPopoverOpen.value = false
  emit('reset', false)
}

</script>

<template>
  <!-- ~ 紧凑规则构造器 -->
  <!-- * 说明：单行顶部承载模式切换、配方弹层与 JSON 工具菜单，下方直接展示轻量化逻辑导轨规则 -->
  <!-- * 交互：点击配方快速套用热门开局条件；点击导轨底部「+ 添加条件」与「星图试筛」即时预演 -->
  <!-- * 依赖：conditionGroups、SEED_RULE_PRESETS 与 RuleGroupEditor -->
  <!-- * 边界：扫描或保存期间锁定修改，空规则态就地提供快捷配方入口 -->
  <section class="rule-builder" aria-label="筛选规则配置">


    <!-- 单行指令头：找恒星/找星系 + 配方弹层 + 更多工具 -->
    <div class="builder-bar">
      <div class="scope-switch" role="tablist" aria-label="搜索目标">
        <span
          class="scope-thumb"
          :style="{transform: isGalaxy ? 'translateX(100%)' : 'translateX(0)'}"
          aria-hidden="true"
        />
        <button
          type="button"
          role="tab"
          :class="{'is-active': !isGalaxy}"
          :aria-selected="!isGalaxy"
          @click="emit('update:mode', 'star')"
        >
          找恒星
        </button>
        <button
          type="button"
          role="tab"
          :class="{'is-active': isGalaxy}"
          :aria-selected="isGalaxy"
          @click="emit('update:mode', 'galaxy')"
        >
          找星系
        </button>
      </div>

      <div class="builder-tools">
        <n-popover
          v-model:show="presetPopoverOpen"
          trigger="click"
          placement="bottom-end"
          :show-arrow="false"
        >
          <template #trigger>
            <button
              type="button"
              class="bar-btn"
              :disabled="props.disabled"
              title="套用常用开局配方"
            >
              <Bookmark :size="11" />
              <span>配方</span>
              <ChevronDown :size="11" />
            </button>
          </template>
          <div class="preset-menu">
            <div class="pop-caption">常用开局配方</div>
            <button
              v-for="preset in availablePresets"
              :key="preset.id"
              type="button"
              class="preset-item"
              :disabled="props.disabled"
              @click="applyPreset(preset)"
            >
              <strong>{{ preset.label }}</strong>
              <span>{{ preset.description }}</span>
            </button>
          </div>
        </n-popover>

        <n-popover
          v-model:show="toolsPopoverOpen"
          trigger="click"
          placement="bottom-end"
          :show-arrow="false"
        >
          <template #trigger>
            <button
              type="button"
              class="bar-icon-btn"
              aria-label="规则导入、导出与清空"
              title="规则更多操作"
            >
              <Ellipsis :size="14" />
            </button>
          </template>
          <div class="tools-menu">
            <button type="button" class="menu-row" :disabled="props.disabled" @click="triggerImportRule">
              <Upload :size="12" />
              <span>导入规则 JSON</span>
            </button>
            <button type="button" class="menu-row" :disabled="props.disabled || props.hasError" @click="triggerExportRule">
              <Download :size="12" />
              <span>导出规则 JSON</span>
            </button>
            <button type="button" class="menu-row is-danger" :disabled="props.disabled" @click="triggerClearRule">
              <RotateCcw :size="12" />
              <span>清空当前规则</span>
            </button>
            <p class="menu-note">
              {{ isGalaxy ? '导轨块间「且」同时满足，块内「或」任一即可；同颗恒星可计入多个统计组。' : '导轨块间「且」同时满足，块内「或」任一即可；右侧色点对应引擎剪枝快慢（绿最快）。' }}
            </p>
          </div>
        </n-popover>
      </div>
    </div>

    <div v-if="props.blocked" class="blocked-banner">另一模式扫描中，暂不可启动本模式</div>

    <!-- 空规则快捷引导（仅当无任何条件时显现） -->
    <div v-if="isStarRuleEmpty" class="empty-presets">
      <span class="empty-tip">选择配方快速起手，或点击下方添加条件</span>
      <div class="empty-chips">
        <button
          v-for="preset in availablePresets"
          :key="preset.id"
          type="button"
          class="empty-chip"
          :disabled="props.disabled"
          :title="preset.description"
          @click="applyPreset(preset)"
        >
          {{ preset.label }}
        </button>
      </div>
    </div>

    <!-- 找恒星：紧凑逻辑导轨条件集 -->
    <RuleGroupEditor
      :max-leaves="props.maxLeaves"
      v-if="!isGalaxy && props.conditionGroups[0]?.[0]"
      compact
      :draft="props.conditionGroups[0][0].draft"
      :disabled="props.disabled"
      @update:draft="updateStarDraft"
    >
      <template #actions>
        <button
          type="button"
          class="preview-inline-btn"
          :disabled="props.disabled || !props.canPreviewOnGalaxy || props.hasError || props.previewBusy"
          title="用当前规则立即在三维星图中筛选并高亮命中恒星"
          @click="emit('previewOnGalaxy')"
        >
          <Filter :size="11" />
          <span>{{ props.previewBusy ? '筛选中…' : '星图试筛' }}</span>
        </button>
      </template>
    </RuleGroupEditor>

    <!-- 找星系：紧凑行内折叠统计组 -->
    <AndOrRows
      v-else-if="isGalaxy"
      :rows="groupRowSizes"
      :disabled="props.disabled"
      :at-limit="atGroupLimit"
      add-and-label="添加统计组"
      @add-and="addGalaxyGroup()"
      @add-or="addGalaxyGroup"
    >
      <template #default="{row, column}">
        <div class="galaxy-group-card">
          <div class="galaxy-group-bar">
            <button
              type="button"
              class="expand-toggle"
              :aria-expanded="expandedGroupKey === `${row}:${column}`"
              @click="toggleGroupExpanded(row, column)"
            >
              <ChevronDown v-if="expandedGroupKey === `${row}:${column}`" :size="13" />
              <ChevronRight v-else :size="13" />
            </button>
            <span class="group-prefix">有</span>
            <n-select
              size="tiny"
              class="cmp-select"
              :value="props.conditionGroups[row][column].compare"
              :options="comparisons"
              :disabled="props.disabled"
              aria-label="匹配数量关系"
              @update:value="updateGalaxyGroup(row, column, {compare: $event})"
            />
            <n-input-number
              size="tiny"
              class="cnt-input"
              :show-button="false"
              :min="0"
              :max="props.starCount"
              :precision="0"
              :value="props.conditionGroups[row][column].count"
              :disabled="props.disabled"
              aria-label="匹配恒星数"
              @update:value="updateGalaxyGroup(row, column, {count: $event ?? 0})"
            />
            <span class="group-prefix">颗符合</span>
            <button
              type="button"
              class="group-del"
              :disabled="props.disabled"
              aria-label="删除统计组"
              @click="removeGalaxyGroup(row, column)"
            >
              <Trash2 :size="12" />
            </button>
          </div>
          <button
            type="button"
            class="group-summary-line"
            @click="toggleGroupExpanded(row, column)"
          >
            {{ describeRuleDraft(props.conditionGroups[row][column].draft) }}
          </button>
          <div v-if="expandedGroupKey === `${row}:${column}`" class="group-nested-editor">
            <RuleGroupEditor
              :max-leaves="props.maxLeaves"
              compact
              :draft="props.conditionGroups[row][column].draft"
              :disabled="props.disabled"
              @update:draft="updateGalaxyGroup(row, column, {draft: $event})"
            />
          </div>
        </div>
      </template>
    </AndOrRows>
  </section>
</template>

<style scoped lang="scss">
.rule-builder {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.builder-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.scope-switch {
  position: relative;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  padding: 2px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-bg-shell) 62%, var(--ds-bg-panel));

  button {
    position: relative;
    z-index: 1;
    padding: 2px 9px;
    border: 0;
    border-radius: 3px;
    background: transparent;
    color: var(--ds-text-secondary);
    font-size: 11px;
    line-height: 1.5;
    cursor: pointer;
    transition: color 140ms ease;

    &.is-active {
      color: var(--ds-text-primary);
      font-weight: 600;
    }
  }
}

.scope-thumb {
  position: absolute;
  top: 2px;
  bottom: 2px;
  left: 2px;
  width: calc(50% - 2px);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.14);
  transition: transform 180ms cubic-bezier(0.23, 1, 0.32, 1);
  pointer-events: none;
}

.builder-tools {
  display: flex;
  align-items: center;
  gap: 4px;
}

.bar-btn,
.bar-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  height: 24px;
  padding: 0 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11px;
  cursor: pointer;
  transition:
    transform 130ms cubic-bezier(0.23, 1, 0.32, 1),
    border-color 140ms ease,
    color 140ms ease,
    background-color 140ms ease;

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

@media (hover: hover) and (pointer: fine) {
  .bar-btn:hover:not(:disabled),
  .bar-icon-btn:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.ds-page-animations-off {
  .scope-thumb,
  .bar-btn,
  .bar-icon-btn,
  .preview-inline-btn {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .scope-thumb {
    transition: none;
  }
  .bar-btn:active:not(:disabled),
  .bar-icon-btn:active:not(:disabled),
  .preview-inline-btn:active:not(:disabled) {
    transform: none;
  }
}

.bar-icon-btn {
  width: 24px;
  padding: 0;
}

.preset-menu {
  display: flex;
  flex-direction: column;
  gap: 3px;
  width: 244px;
}

.pop-caption {
  padding: 2px 4px 4px;
  color: var(--ds-text-muted);
  font-size: 10.5px;
  font-weight: 600;
}

.preset-item {
  display: flex;
  flex-direction: column;
  gap: 1px;
  padding: 6px 8px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;

  strong {
    font-size: 11.5px;
    font-weight: 600;
  }

  span {
    color: var(--ds-text-muted);
    font-size: 10.5px;
    line-height: 1.4;
  }

  &:hover:not(:disabled) {
    border-color: var(--ds-border-subtle);
    background: var(--ds-hover-bg);
  }
}

.tools-menu {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 210px;
}

.menu-row {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 6px 8px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 11.5px;
  text-align: left;
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
  }

  &.is-danger:hover:not(:disabled) {
    color: var(--ds-error);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

.menu-note {
  margin: 4px 0 0;
  padding: 6px 8px 2px;
  border-top: 1px solid var(--ds-border-subtle);
  color: var(--ds-text-muted);
  font-size: 10.5px;
  line-height: 1.5;
}

.blocked-banner {
  padding: 4px 7px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 3px;
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-size: 10.5px;
}

.empty-presets {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 6px 8px;
  border: 1px dashed var(--ds-border-subtle);
  border-radius: 4px;
}

.empty-tip {
  color: var(--ds-text-muted);
  font-size: 10.5px;
}

.empty-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.empty-chip {
  padding: 2px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    color: var(--ds-text-primary);
  }
}

.preview-inline-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11px;
  cursor: pointer;
  transition: border-color 120ms ease, color 120ms ease, background-color 120ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

.galaxy-group-card {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.galaxy-group-bar {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.expand-toggle,
.group-del {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;

  &:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.group-del {
  margin-left: auto;

  &:hover:not(:disabled) {
    color: var(--ds-error);
  }
}

.group-prefix {
  color: var(--ds-text-secondary);
  font-size: 11px;
  white-space: nowrap;
}

.cmp-select {
  width: 64px;
}

.cnt-input {
  width: 44px;
}

.group-summary-line {
  padding: 3px 6px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 50%, var(--ds-bg-panel));
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  line-height: 1.45;
  text-align: left;
  cursor: pointer;
  overflow-wrap: anywhere;

  &:hover {
    border-color: var(--ds-border-default);
    color: var(--ds-text-primary);
  }
}

.group-nested-editor {
  padding-top: 4px;
  border-top: 1px dashed var(--ds-border-subtle);
}
</style>
