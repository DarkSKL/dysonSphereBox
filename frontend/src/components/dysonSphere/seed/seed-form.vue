<script setup lang="ts">
import {AlertCircle, Copy, Dices, Search} from '@lucide/vue'
import {
  hiveInitialColonizeOptions,
  hiveMaxDensityOptions,
  resourceMultiplierOptions,
  starCountOptions,
} from '../../../pages/services/dysonSphere/seed-presentation'
import type {SeedParamDraft} from '../../../composables/dysonSphere/useSeedFinder'

// =============== 种子与参数表单 ===============
// 说明：只编辑页面草稿，提交按钮触发校验与计算；输入框允许录入非法值以便在提交前给出明确错误。
const props = defineProps<{
  paramsOnly?: boolean
  seedText: string
  params: SeedParamDraft
  loading: boolean
  disabled: boolean
  error: string | null
  stale: boolean
}>()

const emit = defineEmits<{
  (event: 'update:seedText', value: string): void
  (event: 'update:param', key: keyof SeedParamDraft, value: number): void
  (event: 'random'): void
  (event: 'copy'): void
  (event: 'submit'): void
}>()
</script>

<template>
  <!-- ~ 种子与参数 -->
  <!-- * 说明：固定版本引擎需要显式传入全部参数；界面只提供受支持取值 -->
  <!-- * 交互：输入/随机/复制种子，选择四项参数并提交生成；随机和复制不自动启动计算 -->
  <!-- * 边界：估算矿量口径固定，不提供实际矿量与 HiveCount 等当前产物不支持的能力 -->
  <section class="seed-panel form-panel" :class="{'params-only': props.paramsOnly}" aria-label="游戏参数">
    <header v-if="!props.paramsOnly" class="panel-heading">
      <div>
        <h2>星系种子</h2>
        <p class="panel-subtitle">离线本地计算 · 估算矿量口径</p>
      </div>
    </header>

    <div v-if="!props.paramsOnly" class="seed-input-row">
      <label class="field-label" for="seed-text-input">种子（1–8 位数字）</label>
      <div class="seed-input-controls">
        <n-input
          id="seed-text-input"
          :value="props.seedText"
          class="seed-input type-mono"
          placeholder="例如 00000001"
          :input-props="{inputmode: 'numeric', autocomplete: 'off', spellcheck: false}"
          :disabled="props.disabled"
          @update:value="emit('update:seedText', $event)"
          @keyup.enter="emit('submit')"
        />
        <n-tooltip>
          <template #trigger>
            <n-button size="small" quaternary class="icon-button" aria-label="随机种子" :disabled="props.disabled" @click="emit('random')">
              <template #icon><Dices :size="16" /></template>
            </n-button>
          </template>
          随机生成 0–99,999,999 的种子
        </n-tooltip>
        <n-tooltip>
          <template #trigger>
            <n-button size="small" quaternary class="icon-button" aria-label="复制种子" :disabled="props.disabled" @click="emit('copy')">
              <template #icon><Copy :size="15" /></template>
            </n-button>
          </template>
          复制补齐八位的种子
        </n-tooltip>
      </div>
    </div>

    <div class="param-grid">
      <label class="field">
        <span class="field-label">恒星数量</span>
        <n-select
          size="small"
          :value="props.params.starCount"
          :options="starCountOptions"
          :disabled="props.disabled"
          aria-label="恒星数量"
          @update:value="emit('update:param', 'starCount', $event)"
        />
      </label>
      <label class="field">
        <span class="field-label">资源倍率</span>
        <n-select
          size="small"
          :value="props.params.resourceMultiplier"
          :options="resourceMultiplierOptions"
          :disabled="props.disabled"
          aria-label="资源倍率"
          @update:value="emit('update:param', 'resourceMultiplier', $event)"
        />
      </label>
      <label class="field">
        <span class="field-label">初始殖民</span>
        <n-select
          size="small"
          :value="props.params.hiveInitialColonize"
          :options="hiveInitialColonizeOptions"
          :disabled="props.disabled"
          aria-label="巢穴初始殖民"
          @update:value="emit('update:param', 'hiveInitialColonize', $event)"
        />
      </label>
      <label class="field">
        <span class="field-label">巢穴最大密度</span>
        <n-select
          size="small"
          :value="props.params.hiveMaxDensity"
          :options="hiveMaxDensityOptions"
          :disabled="props.disabled"
          aria-label="巢穴最大密度"
          @update:value="emit('update:param', 'hiveMaxDensity', $event)"
        />
      </label>
    </div>

    <div v-if="props.error" class="inline-error" role="alert">
      <AlertCircle :size="14" />
      <span>{{ props.error }}</span>
    </div>

    <div v-if="!props.paramsOnly" class="form-footer">
      <span class="form-hint">{{ props.stale ? '草稿已修改，重新查看以刷新结果' : '所有参数会随查询完整传给固定引擎' }}</span>
      <n-button type="primary" size="small" :loading="props.loading" :disabled="props.disabled" @click="emit('submit')">
        <template #icon><Search :size="14" /></template>
        {{ props.loading ? '计算中…' : '查看星系' }}
      </n-button>
    </div>
  </section>
</template>

<style scoped lang="scss">
.seed-panel { border-top: 1px solid var(--ds-border-default); padding-top: 12px; }
.panel-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; margin-bottom: 10px; }
h2 { margin: 0; font-size: 14px; font-weight: 600; }
.panel-subtitle { margin: 3px 0 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.field-label { display: block; margin-bottom: 4px; color: var(--ds-text-secondary); font-size: 12px; }
.seed-input-row { margin-bottom: 10px; }
.seed-input-controls { display: flex; align-items: center; gap: 4px; }
.seed-input { min-width: 0; flex: 1; }
.icon-button { width: 28px; height: 28px; flex-shrink: 0; }
.param-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 10px; }
.field { min-width: 0; }
.params-only { border: 0; padding: 0; }
.params-only .param-grid { grid-template-columns: 1fr; }
.params-only .field { display: grid; grid-template-columns: 90px minmax(0, 144px); align-items: center; gap: 8px; }
.params-only .field-label { margin: 0; font-size: 13px; }
.inline-error { display: flex; align-items: flex-start; gap: 6px; margin-top: 10px; border-left: 2px solid var(--ds-danger, #b45454); padding: 6px 8px; background: var(--ds-danger-bg, rgb(180 84 84 / 0.08)); color: var(--ds-danger, #b45454); font-size: 12px; line-height: 1.5; }
.inline-error svg { flex-shrink: 0; margin-top: 2px; }
.form-footer { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-top: 12px; }
.form-hint { min-width: 0; color: var(--ds-text-muted); font-size: 11px; line-height: 1.5; }
.type-mono { font-family: var(--ds-font-mono); }
</style>
