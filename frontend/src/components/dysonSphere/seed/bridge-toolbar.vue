<script setup lang="ts">
import {
  Check,
  Copy,
  Dices,
  Eye,
  GitBranch,
  Info,
  PanelLeft,
  PanelRight,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Tag,
} from '@lucide/vue'
import {computed, onBeforeUnmount, ref} from 'vue'
import type {SeedParamDraft} from '../../../composables/dysonSphere/useSeedGalaxy'
import type {GalaxyView, SeedMeta} from '../../../types/seed'

// =============== 观测台顶部星桥指令栏 ===============
// 说明：统一承载 8 位种子直输、随机/复制触觉反馈、四项宇宙参数浮层、当前星系稀缺天体指纹摘要与星图视图开关。
// 边界：不持有业务计算状态；所有参数调整、快捷检索和星图动作均通过事件交由 seed.vue 协调。
const props = defineProps<{
  meta?: SeedMeta
  seedText: string
  params: SeedParamDraft
  galaxy: GalaxyView | null
  paramsLocked: boolean
  loading: boolean
  stale: boolean
  showLinks: boolean
  showLabels: boolean
  highlightOnly: boolean
  canHighlightOnly: boolean
  leftOpen: boolean
  rightOpen: boolean
}>()

// 按设备返回的白名单生成控制项，避免界面与服务各自维护参数档位。
const starCountOptions = computed(() => props.meta?.starCounts.map(value => ({value, label: `${value} 颗`})) ?? [])
const resourceMultiplierOptions = computed(() => props.meta?.resourceMultipliers.map(value => ({value, label: `× ${value}`})) ?? [])
const hiveInitialColonizeOptions = computed(() => props.meta?.hiveInitialColonies.map(value => ({value, label: String(value)})) ?? [])
const hiveMaxDensityOptions = computed(() => props.meta?.hiveMaxDensities.map(value => ({value, label: String(value)})) ?? [])

const emit = defineEmits<{
  (event: 'update:seedText', value: string): void
  (event: 'update:param', key: keyof SeedParamDraft, value: number): void
  (event: 'submit'): void
  (event: 'random'): void
  (event: 'copy'): void
  (event: 'quickFilterStar', keyword: string): void
  (event: 'toggleLinks'): void
  (event: 'toggleLabels'): void
  (event: 'toggleHighlightOnly'): void
  (event: 'resetCamera'): void
  (event: 'toggleLeft'): void
  (event: 'toggleRight'): void
  (event: 'openSource'): void
}>()

const copied = ref(false)
const rolling = ref(false)
let copyTimer: number | null = null
let rollTimer: number | null = null

// 当前星系高价值天体指纹（O 型星、蓝巨星、黑洞、中子星），帮助玩家 1 秒判别种子底子。
const galaxyFingerprint = computed(() => {
  const stars = props.galaxy?.stars ?? []
  if (!stars.length) return []
  let oCount = 0
  let giantCount = 0
  let bhCount = 0
  let nsCount = 0
  for (const star of stars) {
    if (star.type === 'BlackHole') bhCount += 1
    else if (star.type === 'NeutronStar') nsCount += 1
    else if (star.type === 'GiantStar') giantCount += 1
    if (star.spectr === 'O' && star.type === 'MainSeqStar') oCount += 1
  }
  const items: {key: string; label: string; count: number; query: string; color: string}[] = []
  if (oCount > 0) items.push({key: 'o', label: 'O星', count: oCount, query: 'O型', color: '#78b8ff'})
  if (giantCount > 0) items.push({key: 'giant', label: '巨星', count: giantCount, query: '巨星', color: '#ffb067'})
  if (bhCount > 0) items.push({key: 'bh', label: '黑洞', count: bhCount, query: '黑洞', color: '#b48bff'})
  if (nsCount > 0) items.push({key: 'ns', label: '中子星', count: nsCount, query: '中子星', color: '#64e8ff'})
  return items
})

function handleRandom(): void {
  if (props.loading) return
  rolling.value = false
  requestAnimationFrame(() => {
    rolling.value = true
  })
  if (rollTimer !== null) window.clearTimeout(rollTimer)
  rollTimer = window.setTimeout(() => {
    rolling.value = false
    rollTimer = null
  }, 260)
  emit('random')
}

function handleCopy(): void {
  if (props.loading) return
  emit('copy')
  copied.value = true
  if (copyTimer !== null) window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => {
    copied.value = false
    copyTimer = null
  }, 1150)
}

onBeforeUnmount(() => {
  if (copyTimer !== null) window.clearTimeout(copyTimer)
  if (rollTimer !== null) window.clearTimeout(rollTimer)
})
</script>

<template>
  <!-- ~ 星桥顶栏 -->
  <!-- * 说明：浮驻在三维星图顶部，提供无遮挡的高频种子输入、宇宙参数配置、星系稀缺指纹与视图控制 -->
  <!-- * 交互：输入种子回车立即生成；点击参数条弹出四项参数选择器；点击指纹项跳转星表过滤对应天体 -->
  <!-- * 依赖：seedText、paramDraft、galaxy 与各显示布尔态 -->
  <!-- * 边界：扫描运行时宇宙参数选择自动锁定，防止与正在进行的并发池口径冲突 -->
  <header class="bridge-toolbar" aria-label="地图种子工具栏">
    <!-- 左侧：抽屉开关 + 种子直输 -->
    <div class="bridge-group is-left">
      <n-tooltip>
        <template #trigger>
          <button
            type="button"
            class="tool-icon-btn"
            :class="{'is-active': props.leftOpen}"
            :aria-pressed="props.leftOpen"
            aria-label="切换左侧寻种与星表面板"
            @click="emit('toggleLeft')"
          >
            <PanelLeft :size="15" />
          </button>
        </template>
        {{ props.leftOpen ? '收起寻种与星表面板' : '展开寻种与星表面板' }}
      </n-tooltip>

      <div class="seed-input-box" :class="{'is-stale': props.stale}">
        <span class="seed-prefix">种子</span>
        <input
          class="seed-field type-mono"
          :value="props.seedText"
          maxlength="8"
          inputmode="numeric"
          autocomplete="off"
          spellcheck="false"
          placeholder="00000001"
          aria-label="星系种子（1 至 8 位数字）"
          :disabled="props.loading"
          @input="emit('update:seedText', ($event.target as HTMLInputElement).value)"
          @keyup.enter="emit('submit')"
        />
        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="inline-icon-btn"
              :disabled="props.loading"
              aria-label="随机种子并查看"
              @click="handleRandom"
            >
              <Dices :size="14" class="dice-ico" :class="{'is-rolling': rolling}" />
            </button>
          </template>
          随机生成新种子并立即预览星系
        </n-tooltip>
        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="inline-icon-btn"
              :class="{'is-confirmed': copied}"
              :disabled="props.loading"
              aria-label="复制 8 位种子"
              @click="handleCopy"
            >
              <Check v-if="copied" :size="13" />
              <Copy v-else :size="13" />
            </button>
          </template>
          {{ copied ? '已复制 8 位种子' : '复制补齐 8 位的种子编号' }}
        </n-tooltip>
        <button
          type="button"
          class="seed-go-btn"
          :class="{'is-emphasized': props.stale}"
          :disabled="props.loading"
          @click="emit('submit')"
        >
          <RefreshCw :size="12" :class="{'is-spinning': props.loading}" />
          <span>{{ props.loading ? '生成中' : props.stale ? '更新星系' : '查看' }}</span>
        </button>
      </div>
    </div>

    <!-- 中间：宇宙生成参数浮层触发条 + 星系稀缺天体指纹 -->
    <div class="bridge-group is-center">
      <n-popover trigger="click" placement="bottom" :show-arrow="false">
        <template #trigger>
          <button type="button" class="param-trigger" aria-label="配置宇宙生成参数">
            <SlidersHorizontal :size="13" />
            <span class="param-item"><b>{{ props.params.starCount }}</b> 恒星</span>
            <span class="param-sep" aria-hidden="true">·</span>
            <span class="param-item">矿量 <b class="type-mono">×{{ props.params.resourceMultiplier }}</b></span>
            <span class="param-sep" aria-hidden="true">·</span>
            <span class="param-item">黑雾 <b class="type-mono">{{ props.params.hiveInitialColonize }} / {{ props.params.hiveMaxDensity }}</b></span>
          </button>
        </template>

        <div class="param-popover">
          <div class="popover-head">
            <strong>宇宙生成参数</strong>
            <span>{{ props.paramsLocked ? '扫描中已锁定' : '同步用于星图与寻种' }}</span>
          </div>
          <div class="popover-grid">
            <label class="pop-field">
              <span>恒星数量</span>
              <n-select
                size="small"
                :value="props.params.starCount"
                :options="starCountOptions"
                :disabled="props.paramsLocked || props.loading"
                @update:value="emit('update:param', 'starCount', $event)"
              />
            </label>
            <label class="pop-field">
              <span>资源倍率</span>
              <n-select
                size="small"
                :value="props.params.resourceMultiplier"
                :options="resourceMultiplierOptions"
                :disabled="props.paramsLocked || props.loading"
                @update:value="emit('update:param', 'resourceMultiplier', $event)"
              />
            </label>
            <label class="pop-field">
              <span>初始殖民</span>
              <n-select
                size="small"
                :value="props.params.hiveInitialColonize"
                :options="hiveInitialColonizeOptions"
                :disabled="props.paramsLocked || props.loading"
                @update:value="emit('update:param', 'hiveInitialColonize', $event)"
              />
            </label>
            <label class="pop-field">
              <span>巢穴最大密度</span>
              <n-select
                size="small"
                :value="props.params.hiveMaxDensity"
                :options="hiveMaxDensityOptions"
                :disabled="props.paramsLocked || props.loading"
                @update:value="emit('update:param', 'hiveMaxDensity', $event)"
              />
            </label>
          </div>
          <div v-if="props.stale" class="popover-foot">
            <n-button type="primary" size="tiny" :loading="props.loading" @click="emit('submit')">
              应用参数并刷新星图
            </n-button>
          </div>
        </div>
      </n-popover>

      <div v-if="galaxyFingerprint.length" class="fingerprint-strip" aria-label="当前星系关键天体计数">
        <button
          v-for="item in galaxyFingerprint"
          :key="item.key"
          type="button"
          class="fp-pill"
          :title="`在星表中快速筛选「${item.query}」`"
          @click="emit('quickFilterStar', item.query)"
        >
          <span class="fp-dot" :style="{backgroundColor: item.color}" aria-hidden="true" />
          <b class="type-mono">{{ item.count }}</b>
          <span>{{ item.label }}</span>
        </button>
      </div>
    </div>

    <!-- 右侧：三维星图显示开关 + 来源 + 右抽屉开关 -->
    <div class="bridge-group is-right">
      <button
        type="button"
        class="toggle-chip"
        :class="{'is-active': props.showLinks}"
        :aria-pressed="props.showLinks"
        title="切换邻近星际航路导丝与母星测距线"
        @click="emit('toggleLinks')"
      >
        <GitBranch :size="13" />
        <span>航路</span>
      </button>

      <button
        type="button"
        class="toggle-chip"
        :class="{'is-active': props.showLabels}"
        :aria-pressed="props.showLabels"
        title="切换关键恒星名称标注"
        @click="emit('toggleLabels')"
      >
        <Tag :size="13" />
        <span>标注</span>
      </button>

      <button
        v-if="props.canHighlightOnly"
        type="button"
        class="toggle-chip"
        :class="{'is-active': props.highlightOnly}"
        :aria-pressed="props.highlightOnly"
        title="弱化非命中恒星，突出显示匹配目标"
        @click="emit('toggleHighlightOnly')"
      >
        <Eye :size="13" />
        <span>仅突出命中</span>
      </button>

      <n-tooltip>
        <template #trigger>
          <button type="button" class="tool-icon-btn" aria-label="复位三维星图视角" @click="emit('resetCamera')">
            <RotateCcw :size="14" />
          </button>
        </template>
        复位星图总览视角
      </n-tooltip>

      <n-tooltip>
        <template #trigger>
          <button type="button" class="tool-icon-btn" aria-label="规则参考与来源" @click="emit('openSource')">
            <Info :size="14" />
          </button>
        </template>
        规则参考、引擎版本与许可来源
      </n-tooltip>

      <n-tooltip>
        <template #trigger>
          <button
            type="button"
            class="tool-icon-btn"
            :class="{'is-active': props.rightOpen}"
            :aria-pressed="props.rightOpen"
            aria-label="切换右侧天体检验面板"
            @click="emit('toggleRight')"
          >
            <PanelRight :size="15" />
          </button>
        </template>
        {{ props.rightOpen ? '收起天体检验面板' : '展开天体检验面板' }}
      </n-tooltip>
    </div>
  </header>
</template>

<style scoped lang="scss">
.bridge-toolbar {
  --seed-ease-out: cubic-bezier(0.23, 1, 0.32, 1);
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  min-height: 44px;
  padding: 5px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: color-mix(in srgb, var(--ds-bg-panel) 94%, transparent);
  backdrop-filter: blur(6px);
  box-shadow: inset 0 -1px 0 color-mix(in srgb, var(--ds-border-subtle) 60%, transparent);
  color: var(--ds-text-primary);
}

.bridge-group {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.seed-input-box {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 29px;
  padding: 0 3px 0 9px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  transition: border-color 140ms ease;

  &:focus-within {
    border-color: var(--ds-border-strong);
  }

  &.is-stale {
    border-color: var(--ds-warning-border);
  }
}

.seed-prefix {
  color: var(--ds-text-muted);
  font-size: 11px;
  margin-right: 3px;
  user-select: none;
}

.seed-field {
  width: 78px;
  border: 0;
  padding: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 600;
  outline: none;
}

.inline-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-secondary);
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    background-color 140ms ease,
    color 140ms ease;

  &.is-confirmed {
    color: var(--ds-success);
  }

  &:active:not(:disabled) {
    transform: scale(0.92);
  }

  &:disabled {
    color: var(--ds-text-disabled);
    cursor: not-allowed;
  }
}

.dice-ico {
  transition: transform 240ms var(--seed-ease-out);

  &.is-rolling {
    transform: rotate(180deg);
  }
}

.seed-go-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 23px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    background-color 140ms ease;

  &:active:not(:disabled) {
    transform: scale(0.96);
  }

  &.is-emphasized {
    border-color: var(--ds-brand);
    background: color-mix(in srgb, var(--ds-brand) 18%, var(--ds-bg-panel));
    color: var(--ds-text-primary);
  }

  &:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
}

.is-spinning {
  animation: bridge-spin 760ms linear infinite;
}

@keyframes bridge-spin {
  to { transform: rotate(360deg); }
}

.param-trigger {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 29px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    color 140ms ease;

  &:active {
    transform: scale(0.98);
  }

  b {
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.param-sep {
  color: var(--ds-text-disabled);
}

.fingerprint-strip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.fp-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: color-mix(in srgb, var(--ds-bg-shell) 60%, var(--ds-bg-panel));
  color: var(--ds-text-secondary);
  font-size: 10.5px;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    border-color 140ms ease,
    color 140ms ease,
    background-color 140ms ease;

  b {
    color: var(--ds-text-primary);
    font-weight: 600;
  }

  &:active {
    transform: scale(0.96);
  }
}

.fp-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  flex-shrink: 0;
}

.param-popover {
  width: 280px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.popover-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;

  strong { font-size: 12.5px; }
  span { color: var(--ds-text-muted); font-size: 10.5px; }
}

.popover-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.pop-field {
  display: flex;
  flex-direction: column;
  gap: 4px;

  span {
    color: var(--ds-text-secondary);
    font-size: 11px;
  }
}

.popover-foot {
  display: flex;
  justify-content: flex-end;
  padding-top: 2px;
}

.toggle-chip,
.tool-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 28px;
  padding: 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  cursor: pointer;
  transition:
    transform 130ms var(--seed-ease-out),
    background-color 140ms ease,
    border-color 140ms ease,
    color 140ms ease;

  &:active {
    transform: scale(0.96);
  }

  &.is-active {
    border-color: var(--ds-border-strong);
    background: var(--ds-active-bg);
    color: var(--ds-text-primary);
  }
}

.tool-icon-btn {
  width: 28px;
  padding: 0;
}

@media (hover: hover) and (pointer: fine) {
  .inline-icon-btn:hover:not(:disabled) {
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
  .seed-go-btn:hover:not(:disabled) {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
  }
  .param-trigger:hover,
  .fp-pill:hover,
  .toggle-chip:hover,
  .tool-icon-btn:hover {
    border-color: var(--ds-border-default);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }
}

.ds-page-animations-off {
  .dice-ico,
  .inline-icon-btn,
  .seed-go-btn,
  .param-trigger,
  .fp-pill,
  .toggle-chip,
  .tool-icon-btn {
    transition: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dice-ico,
  .inline-icon-btn,
  .seed-go-btn,
  .param-trigger,
  .fp-pill,
  .toggle-chip,
  .tool-icon-btn {
    transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;
  }
  .inline-icon-btn:active,
  .seed-go-btn:active,
  .param-trigger:active,
  .fp-pill:active,
  .toggle-chip:active,
  .tool-icon-btn:active,
  .dice-ico.is-rolling {
    transform: none;
  }
}

@media (max-width: 1260px) {
  .fingerprint-strip {
    display: none;
  }
}

@media (max-width: 960px) {
  .toggle-chip span {
    display: none;
  }
  .toggle-chip {
    width: 28px;
    padding: 0;
  }
}
</style>
