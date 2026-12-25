<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {Copy} from '@lucide/vue'
import {formatSeed, maxConcurrency, type SearchHit, type SearchPlan} from '../../../packages/DSP-Seed-Finder/index'
import {newGroup, type Mode, type useSeedSearch} from '../../../composables/dysonSphere/useSeedSearch'
import {pageSize} from '../../../services/seed-profiles'
import {describeRuleDraft, spectrOptions} from '../../../pages/services/dysonSphere/seed-presentation'
import RuleEditor from './rule-editor.vue'
import SeedForm from './seed-form.vue'

// =============== 当前标签的搜索状态 ===============
// 每个标签固定对应一份搜索状态，查看命中时始终使用已保存参数。
const props = defineProps<{
  mode: Mode
  search: ReturnType<typeof useSeedSearch>
  blocked: boolean
  viewerBusy: boolean
  showingResults: boolean
}>()
const emit = defineEmits<{
  (event: 'open', hit: SearchHit, plan: SearchPlan): void
  (event: 'copy', seed: number): void
  (event: 'show-results'): void
  (event: 'show-conditions'): void
}>()
const {name, start, end, concurrency, params, combine, groups, profiles, current, rows, page, ready, running,
  saving, done, error, runError, select, remove, save, run, pause, cancel, reset} = props.search
const galaxy = props.mode === 'galaxy'
const locked = computed(() => running.value || !ready.value)
const checked = computed(() => current.value ? current.value.next - current.value.plan.start : 0)
const total = computed(() => current.value ? current.value.plan.end - current.value.plan.start + 1 : 0)
const options = computed(() => profiles.value.map(p => ({
  label: `${p.name} · ${formatSeed(p.plan.start)}–${formatSeed(p.plan.end)} · ${new Date(p.updated).toLocaleString()}`, value: p.id,
})))
const comparisons = [{label: '至少', value: 'Gte'}, {label: '恰好', value: 'Eq'}, {label: '至多', value: 'Lte'}]
const combinations = [{label: '全部组满足', value: 'And'}, {label: '任一组满足', value: 'Or'}]
const threads = Array.from({length: maxConcurrency}, (_, i) => ({value: i + 1, label: `${i + 1} 路`}))
const conditionsOpen = ref(false)

watch(locked, (value) => {
  if (value) conditionsOpen.value = false
})

// 搜索成功启动后直接进入结果区；校验失败时留在表单旁显示原因。
function startSearch(resume = false): void {
  run(resume)
  if (running.value) emit('show-results')
}

function compareLabel(value: string): string {
  return comparisons.find((item) => item.value === value)?.label ?? value
}

// 条件设置弹窗关闭后，主面板仍直接展示当前规则摘要，便于不打开弹窗核对条件。
const ruleSummary = computed(() => {
  if (!galaxy) {
    const group = groups.value[0]
    if (!group) return '未设置条件'
    const rule = describeRuleDraft(group.draft)
    return group.nearby ? `${rule} · 含周围恒星条件` : rule
  }
  const joiner = combine.value === 'And' ? ' 且 ' : ' 或 '
  const groupsText = groups.value.map((group, index) => {
    const rule = describeRuleDraft(group.draft)
    const nearby = group.nearby ? ' · 含周围恒星条件' : ''
    return `第 ${index + 1} 组：${compareLabel(group.compare)} ${group.count} 颗恒星符合「${rule}」${nearby}`
  }).join(joiner)
  return `${combine.value === 'And' ? '全部组满足' : '任一组满足'}：${groupsText}`
})

// 条件组重排后，展开状态跟随组对象，避免删除一组时误打开另一组。
const groupKeys = new WeakMap<object, number>()
let nextGroupKey = 0
function groupKey(group: object): number {
  if (!groupKeys.has(group)) groupKeys.set(group, ++nextGroupKey)
  return groupKeys.get(group)!
}
</script>

<template>
  <!-- ~ 搜索配置 -->
  <!-- * 交互：读取、保存或删除搜索档案；在两栏内调整游戏参数和搜索范围 -->
  <section class="seed-track search-panel" :class="{'is-results': props.showingResults}">
    <section :id="`seed-conditions-${props.mode}`" class="seed-stage search-conditions" tabindex="-1"
      :inert="props.showingResults" aria-label="搜索参数与条件">
    <div class="profile-bar">
      <h2>搜索档案</h2>
      <n-select class="profile-select" :value="current?.id" :options="options" placeholder="选择已保存档案" size="small" filterable
        :disabled="locked || !profiles.length" aria-label="读取搜索档案" @update:value="id => select(profiles.find(p => p.id === id))" />
      <n-button size="small" :loading="saving" :disabled="locked || !current || saving" @click="save">保存档案</n-button>
      <n-popconfirm @positive-click="remove">
        <template #trigger><n-button size="small" :disabled="locked || !current">删除档案</n-button></template>
        删除此档案及所有命中结果？此操作无法撤销。
      </n-popconfirm>
    </div>
    <div class="settings-grid">
      <div class="settings-column">
        <label class="setting"><span>新档案名称</span><n-input v-model:value="name" size="small" :maxlength="64" placeholder="留空按搜索时间命名" :disabled="locked" /></label>
        <SeedForm params-only seed-text="" :params="params" :loading="false" :disabled="locked" :error="null" :stale="false"
          @update:param="(key, value) => params[key] = value" />
      </div>
      <div class="settings-column">
        <div class="setting">
          <span>种子范围</span>
          <div class="seed-range">
            <n-input v-model:value="start" size="small" class="type-mono" :disabled="locked" aria-label="起始种子" />
            <span>至</span>
            <n-input v-model:value="end" size="small" class="type-mono" :disabled="locked" aria-label="结束种子" />
          </div>
        </div>
        <label class="setting"><span>并发数</span><n-select v-model:value="concurrency" class="thread-count" size="small" :options="threads" :disabled="locked" /></label>
        <p class="range-note">范围包含首尾，支持 00000000 至 99999999。</p>
      </div>
    </div>

    <!-- ~ 搜索条件 -->
    <!-- * 说明：主面板仅显示设置按钮和当前规则摘要；完整规则与统计组在弹窗内编辑 -->
    <!-- * 交互：点击“设置条件”打开弹窗，修改即时写回当前草稿 -->
    <!-- * 边界：搜索运行或档案未就绪时禁止编辑；摘要随草稿同步更新 -->
    <div class="condition-section">
      <div class="section-heading">
        <h2>{{ galaxy ? '星系条件' : '恒星条件' }}</h2>
        <n-button size="tiny" :disabled="locked" @click="reset(true)">载入示例</n-button>
        <n-button size="tiny" :disabled="locked" @click="reset(false)">从空白开始</n-button>
      </div>
      <p>{{ galaxy ? '每组单独统计；同一颗恒星可计入多个组。' : '逐颗判断恒星；「且」要求同一颗恒星满足所有条件。' }}</p>
      <div class="condition-summary-block">
        <n-button type="primary" size="small" :disabled="locked" @click="conditionsOpen = true">设置条件</n-button>
        <p class="condition-summary" aria-live="polite">
          <span class="summary-label">当前规则</span>
          <span class="summary-text">{{ ruleSummary }}</span>
        </p>
      </div>

      <n-modal v-model:show="conditionsOpen" preset="card" title="设置条件" class="seed-conditions-modal" style="width: min(760px, calc(100vw - 32px))">
        <div class="condition-modal">
          <div v-if="galaxy" class="condition-modal-heading">
            <span>组间关系</span>
            <n-select v-model:value="combine" class="group-combine" :options="combinations" size="small" :disabled="locked" aria-label="组间关系" />
          </div>
          <div class="condition-frame">
            <div v-for="(group, index) in groups" :key="groupKey(group)" class="condition-group">
              <div v-if="galaxy" class="group-count">
                <strong>第 {{ index + 1 }} 组</strong>
                <span>有</span>
                <n-select v-model:value="group.compare" size="small" class="count-compare" :options="comparisons" :disabled="locked" aria-label="数量关系" />
                <n-input-number v-model:value="group.count" size="small" class="count-value" :show-button="false" :min="0" :max="params.starCount" :precision="0" :disabled="locked" aria-label="匹配恒星数" />
                <span>颗恒星符合以下条件</span>
                <n-button size="tiny" quaternary :disabled="locked || groups.length === 1" @click="groups.splice(index, 1)">移除组</n-button>
              </div>
              <div class="rule-detail">
                <div class="rule-body">
                  <RuleEditor search :draft="group.draft" :disabled="locked" :busy="false" :error="null"
                    :summary="describeRuleDraft(group.draft)" :can-apply="false" :filter-applied="false" :filter-source="null"
                    :filter-rule-matches-draft="false" @update:draft="group.draft = $event" @clear="group.draft = newGroup().draft" />
                  <n-checkbox :checked="!!group.nearby" :disabled="locked"
                    @update:checked="group.nearby = $event ? {spectr: 'O', count: 1, distance: 4} : undefined">按周围恒星光谱和距离筛选</n-checkbox>
                  <div v-if="group.nearby" class="nearby-settings">
                    <label>光谱<n-select v-model:value="group.nearby.spectr" size="small" :options="spectrOptions" :disabled="locked" /></label>
                    <label>最远（光年）<n-input-number v-model:value="group.nearby.distance" size="small" :min="0.01" :disabled="locked" :show-button="false" /></label>
                    <label>至少（颗）<n-input-number v-model:value="group.nearby.count" size="small" :min="1" :precision="0" :disabled="locked" :show-button="false" /></label>
                  </div>
                </div>
              </div>
            </div>
            <n-button v-if="galaxy" size="small" :disabled="locked || groups.length >= 16" @click="groups.push(newGroup())">添加统计组</n-button>
          </div>
        </div>
        <template #footer>
          <div class="modal-footer">
            <n-button size="small" type="primary" @click="conditionsOpen = false">完成</n-button>
          </div>
        </template>
      </n-modal>
    </div>

    <!-- ~ 搜索操作 -->
    <!-- * 边界：续搜采用原档案条件，提交校验失败时保留输入 -->
    <div class="search-actions">
      <span v-if="blocked">请先暂停另一标签页中的搜索</span>
      <n-button v-if="current" size="small" @click="emit('show-results')">查看结果</n-button>
      <template v-if="!running">
        <n-button type="primary" size="small" :disabled="locked || blocked" @click="startSearch()">新建并搜索</n-button>
        <n-button v-if="current && !done && !current.cancelled" size="small" :disabled="locked || blocked" @click="startSearch(true)">按原档案续搜</n-button>
      </template>
    </div>
      <p v-if="error" role="alert">{{ error }}</p>
    </section>

    <!-- ~ 搜索结果 -->
    <!-- * 说明：独立展示搜索进度和已提交命中；点击种子进入星系查看 -->
    <section :id="`seed-results-${props.mode}`" class="seed-stage seed-results results" tabindex="-1"
      :inert="!props.showingResults" aria-label="搜索结果">
      <div class="result-title">
        <h2>搜索结果<span v-if="current"> · {{ current.totalHits }} 个种子</span></h2>
        <template v-if="current">
          <span>{{ running ? '搜索中' : done ? '已完成' : current.cancelled ? '已取消' : '已暂停' }}</span>
          <span class="type-mono">{{ checked }} / {{ total }}</span>
        </template>
        <template v-if="running">
          <n-button type="primary" size="small" @click="pause">暂停</n-button>
          <n-button size="small" @click="cancel">取消搜索</n-button>
        </template>
        <n-button size="small" @click="emit('show-conditions')">返回条件</n-button>
      </div>
      <p v-if="runError" role="alert">{{ runError }}</p>
      <template v-if="current">
        <n-progress type="line" :percentage="Math.floor(checked * 100 / total)" :show-indicator="false" />
        <p>本机档案 · {{ current.name }} · {{ formatSeed(current.plan.start) }}–{{ formatSeed(current.plan.end) }}</p>
        <p v-if="!current.totalHits">{{ done ? '区间内没有匹配的种子，可调整筛选条件后重新搜索。' : '暂无命中结果' }}</p>
        <n-pagination v-if="current.totalHits > pageSize" v-model:page="page" :item-count="current.totalHits" :page-size="pageSize" :page-slot="5" size="small" />
        <div v-if="rows.length" class="result-grid">
          <div v-for="hit in rows" :key="hit.seed" class="result-cell">
            <button type="button" class="result-seed" :disabled="viewerBusy" :aria-label="`查看种子 ${formatSeed(hit.seed)}`" @click="emit('open', hit, current.plan)">
              <strong class="type-mono">{{ formatSeed(hit.seed) }}</strong>
              <small v-if="!galaxy" :title="`恒星 #${hit.indexes.map(i => i + 1).join('、#')}`">{{ hit.indexes.length }} 颗匹配恒星</small>
            </button>
            <n-button size="tiny" quaternary :aria-label="`复制种子 ${formatSeed(hit.seed)}`" title="复制种子" @click="emit('copy', hit.seed)">
              <template #icon><Copy :size="13" /></template>
            </n-button>
          </div>
        </div>
      </template>
      <p v-else>开始搜索后，命中的种子会显示在这里。</p>
    </section>
  </section>
</template>

<style scoped lang="scss">
.search-panel { font-size: 13px; }
.search-conditions { display: grid; align-content: start; gap: 18px; }
h2 { margin: 0; font-size: 15px; font-weight: 600; }
p { margin: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.profile-bar, .section-heading, .group-count, .search-actions, .result-title { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.profile-select { width: min(100%, 380px); }
.settings-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 20px 36px; }
.settings-column { display: grid; align-content: start; gap: 8px; }
.setting { display: grid; grid-template-columns: 90px minmax(0, 1fr); align-items: center; gap: 8px; }
.setting > span { color: var(--ds-text-secondary); }
.seed-range { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); align-items: center; gap: 8px; }
.thread-count { max-width: 144px; }
.range-note { padding-left: 98px; font-size: 12px; }
.condition-section, .condition-frame, .rule-body, .results { display: grid; gap: 10px; min-width: 0; }
.condition-summary-block { display: grid; justify-items: start; gap: 8px; }
.condition-summary { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; width: 100%; font-size: 12px; line-height: 1.7; }
.condition-summary .summary-label { flex: 0 0 auto; color: var(--ds-text-muted); }
.condition-summary .summary-text { min-width: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.condition-modal { display: grid; gap: 10px; min-width: 0; }
.condition-modal-heading { display: flex; align-items: center; gap: 8px; }
.condition-modal-heading > span { color: var(--ds-text-secondary); }
.modal-footer { display: flex; justify-content: flex-end; }
.group-combine { width: 124px; }
.condition-frame { justify-items: start; border: 1px solid var(--ds-border-default); border-radius: 4px; padding: 10px; }
.condition-group { width: 100%; min-width: 0; padding: 10px; border-radius: 4px; background: var(--ds-bg-panel); }
.count-compare { width: 84px; }
.count-value { width: 64px; }
.group-count strong { margin-right: 4px; }
.nearby-settings { display: grid; grid-template-columns: repeat(auto-fit, minmax(104px, 144px)); gap: 8px; }
.nearby-settings label { display: grid; gap: 4px; }
.search-actions { justify-content: flex-end; }
.results { align-content: start; }
.result-title h2 { margin-right: auto; }
.result-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 128px), 1fr)); gap: 8px; }
.result-cell { display: flex; align-items: center; gap: 2px; min-width: 0; padding-right: 4px; border: 1px solid var(--ds-border-subtle); border-radius: 4px; background: var(--ds-bg-panel); }
.result-seed { flex: 1; display: grid; gap: 3px; min-width: 0; padding: 7px 0 7px 8px; border: 0; background: transparent; color: var(--ds-text-primary); text-align: left; cursor: pointer; }
.result-seed:not(:disabled):hover strong { color: var(--ds-brand); text-decoration: underline; }
.result-seed:disabled { cursor: wait; }
.result-seed:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: 1px; }
.result-seed small { color: var(--ds-text-secondary); }
[role="alert"] { color: var(--ds-error); }
@container seed-finder (max-width: 620px) { .settings-grid { grid-template-columns: 1fr; gap: 12px; } }
</style>
