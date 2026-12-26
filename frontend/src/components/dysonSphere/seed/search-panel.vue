<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {CircleHelp, Copy, Trash2} from '@lucide/vue'
import {compileSearch, formatSeed, maxConcurrency, MAX_SEARCH_GROUPS, scanBounds, type SearchGroup, type SearchHit, type SearchPlan} from '../../../packages/DSP-Seed-Finder/index'
import {newGroup, type Mode, type useSeedSearch} from '../../../composables/dysonSphere/useSeedSearch'
import {pageSize, readHitRange} from '../../../services/seed-profiles'
import {exportSeedRule, readSeedFiles, readSeedRule, seedListText} from '../../../services/seed-exchange'
import {downloadBlob, downloadJson} from '../../../utils/download-json'
import {describeRuleDraft} from '../../../pages/services/dysonSphere/seed-presentation'
import AndOrRows from './and-or-rows.vue'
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
  (event: 'open', hit: SearchHit, plan: SearchPlan, useSavedMatches: boolean): void
  (event: 'copy', seed: number): void
  (event: 'show-results'): void
  (event: 'show-conditions'): void
}>()
const {name, start, end, seeds, concurrency, params, conditionGroups, profiles, current, rows, page, ready, running,
  saving, done, canResume, isLegacyProfile, error, runError, select, remove, save, run, pause, cancel, reset} = props.search
const galaxy = props.mode === 'galaxy'
const fileBusy = ref(false)
const exportingHits = ref(false)
const seedInput = ref<HTMLInputElement>()
const ruleInput = ref<HTMLInputElement>()
const locked = computed(() => running.value || !ready.value || saving.value || fileBusy.value || exportingHits.value)
const bounds = computed(() => current.value ? scanBounds(current.value.plan) : null)
const checked = computed(() => current.value && bounds.value ? current.value.next - bounds.value.start : 0)
const total = computed(() => bounds.value ? bounds.value.end - bounds.value.start + 1 : 0)
function scanLabel(plan: SearchPlan): string {
  return plan.seeds ? `${plan.seeds.length} 个指定种子` : `${formatSeed(plan.start)}–${formatSeed(plan.end)}`
}
const options = computed(() => profiles.value.map(p => ({
  label: `${p.name} · ${scanLabel(p.plan)} · ${new Date(p.updated).toLocaleString()}`, value: p.id,
})))
const comparisons = [{label: '至少', value: 'Gte'}, {label: '恰好', value: 'Eq'}, {label: '至多', value: 'Lte'}]
const threads = Array.from({length: maxConcurrency}, (_, i) => ({value: i + 1, label: `${i + 1} 路`}))
const conditionsOpen = ref(false)
const editedGroup = ref<SearchGroup | null>(null)
const groupRowSizes = computed(() => conditionGroups.value.map((row) => row.length))
const atGroupLimit = computed(() => groupRowSizes.value.reduce((total, size) => total + size, 0) >= MAX_SEARCH_GROUPS)

watch(running, (value) => {
  if (value) conditionsOpen.value = false
})
watch(conditionsOpen, (value) => {
  if (!value) editedGroup.value = null
})

// =============== 星系统计编辑 ===============
// 每一行独立打开条件集，增删「或」只修改所在块。
function addGroup(row?: number): void {
  if (locked.value || atGroupLimit.value) return
  if (row === undefined) conditionGroups.value.push([newGroup()])
  else conditionGroups.value[row].push(newGroup())
}

function removeGroup(row: number, column: number): void {
  if (locked.value) return
  const group = conditionGroups.value[row]
  group.splice(column, 1)
  if (!group.length) conditionGroups.value.splice(row, 1)
}

// =============== 文件交换 ===============
// 文件校验通过才替换当前草稿。规则文件只交换规则，不覆盖生成参数、扫描范围或已有档案。
function rulesOnlyPlan(): SearchPlan {
  return {mode: props.mode, start: 0, end: 0, params: params.value, conditionGroups: conditionGroups.value}
}

const ruleSetupError = computed(() => {
  try {
    compileSearch(rulesOnlyPlan())
    return ''
  } catch (reason) {
    return reason instanceof Error ? reason.message : String(reason)
  }
})

async function importFile(event: Event, kind: 'seeds' | 'rule'): Promise<void> {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (locked.value || !files.length) return
  fileBusy.value = true
  error.value = ''
  try {
    if (kind === 'seeds') {
      seeds.value = await readSeedFiles(files)
    } else {
      const imported = await readSeedRule(files[0], props.mode)
      compileSearch({mode: props.mode, start: 0, end: 0, params: params.value, conditionGroups: imported.conditionGroups})
      conditionGroups.value = imported.conditionGroups
    }
  } catch (reason) {
    error.value = `导入失败：${reason instanceof Error ? reason.message : String(reason)}`
  } finally {
    fileBusy.value = false
  }
}

function exportRules(): void {
  error.value = ''
  try {
    downloadJson(exportSeedRule(props.mode, compileSearch(rulesOnlyPlan())), `seed-rules-${props.mode}.json`)
  } catch (reason) {
    error.value = `规则导出失败：${reason instanceof Error ? reason.message : String(reason)}`
  }
}

function exportList(): void {
  if (seeds.value?.length) downloadBlob(new Blob([seedListText(seeds.value)], {type: 'text/plain'}), 'seed-list.txt')
}

async function exportHits(): Promise<void> {
  const profile = current.value
  if (!profile?.totalHits || exportingHits.value) return
  exportingHits.value = true
  error.value = ''
  runError.value = ''
  try {
    const parts: string[] = []
    for (let offset = 0; offset < profile.totalHits; offset += 4096) {
      const rows = await readHitRange(profile.id, offset, Math.min(offset + 4096, profile.totalHits))
      parts.push(seedListText(rows.map((hit) => hit.seed)))
    }
    downloadBlob(new Blob(parts, {type: 'text/plain'}), `matched-seeds-${props.mode}.txt`)
  } catch (reason) {
    runError.value = `命中种子导出失败：${reason instanceof Error ? reason.message : String(reason)}`
  } finally {
    exportingHits.value = false
  }
}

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
    const group = conditionGroups.value[0]?.[0]
    if (!group) return '未设置条件'
    return describeRuleDraft(group.draft)
  }
  return conditionGroups.value.map((row) => {
    const summary = row.map((group) => (
      `${compareLabel(group.compare)} ${group.count} 颗恒星符合「${describeRuleDraft(group.draft)}」`
    )).join(' 或 ')
    return row.length > 1 ? `（${summary}）` : summary
  }).join(' 与 ') || '未设置条件'
})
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
      <n-button size="small" :loading="saving" :disabled="locked || !current || !!ruleSetupError" @click="save">保存档案</n-button>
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
        <div v-if="!seeds" class="setting">
          <span>种子范围</span>
          <div class="seed-range">
            <n-input v-model:value="start" size="small" class="type-mono" :disabled="locked" aria-label="起始种子" />
            <span>至</span>
            <n-input v-model:value="end" size="small" class="type-mono" :disabled="locked" aria-label="结束种子" />
          </div>
        </div>
        <div v-else class="setting"><span>种子范围</span><span>指定种子 · {{ seeds.length }} 个</span></div>
        <div class="setting">
          <span class="setting-label">
            导入种子
            <n-tooltip>
              <template #trigger>
                <button type="button" class="setting-help" aria-label="导入种子说明">
                  <CircleHelp :size="13" :stroke-width="1.8" aria-hidden="true" />
                </button>
              </template>
              限制搜索范围为所提供的种子。<br />文件格式必须为 .txt / .csv / .tsv。<br />每行一个种子。文件合计最大 10MB。
            </n-tooltip>
          </span>
          <div class="file-actions">
            <input ref="seedInput" type="file" hidden multiple accept=".txt,.csv,.tsv" @change="importFile($event, 'seeds')" />
            <n-button size="tiny" type="primary" :disabled="locked" @click="seedInput?.click()">选择文件</n-button>
            <n-button v-if="seeds" size="tiny" :disabled="locked" @click="exportList">导出种子列表</n-button>
            <n-button v-if="seeds" size="tiny" :disabled="locked" @click="seeds = undefined">恢复连续区间</n-button>
          </div>
        </div>
        <div class="setting">
          <span class="setting-label">
            并发数
            <n-tooltip>
              <template #trigger>
                <button type="button" class="setting-help" aria-label="并发数说明">
                  <CircleHelp :size="13" :stroke-width="1.8" aria-hidden="true" />
                </button>
              </template>
              并行搜索使用的 Worker 数量。<br />数值越高扫描越快，但会占用更多 CPU 和内存；<br />可设置 1–32 路。设备可用线程数上限12路。
            </n-tooltip>
          </span>
          <n-select v-model:value="concurrency" class="thread-count" size="small" :options="threads" :disabled="locked" aria-label="并发数" />
        </div>
        <p class="range-note">{{ seeds ? '只扫描列表内的种子；已去重并按升序排列。' : '范围包含首尾，支持 00000000 至 99999999。' }}</p>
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
        <input ref="ruleInput" type="file" hidden accept=".json,application/json" @change="importFile($event, 'rule')" />
        <n-button size="tiny" :disabled="locked" @click="ruleInput?.click()">导入规则 JSON</n-button>
        <n-button size="tiny" :disabled="locked || !!ruleSetupError" @click="exportRules">导出规则 JSON</n-button>
      </div>
      <p>{{ galaxy ? '每行单独统计；同一颗恒星可计入多行。' : '逐颗判断恒星；块之间用「与」，块内用「或」。' }}</p>
      <div class="condition-summary-block">
        <n-button type="primary" size="small" :disabled="locked" @click="conditionsOpen = true">设置条件</n-button>
        <p class="condition-summary" aria-live="polite">
          <span class="summary-label">当前规则</span>
          <span class="summary-text">{{ ruleSummary }}</span>
        </p>
      </div>

      <!-- ~ 星系统计条件组与叶子条件集 -->
      <!-- * 交互：从统计行打开独立条件集，关闭后回到同一统计行；找恒星直接编辑条件集 -->
      <n-modal v-model:show="conditionsOpen" preset="card" :title="galaxy ? '条件组' : '条件集'" :close-on-esc="!editedGroup" class="seed-conditions-modal" style="width: min(900px, calc(100vw - 32px))">
        <div v-if="galaxy" class="condition-frame">
          <p>块之间用「与」，必须同时满足；块内行之间用「或」，满足任一行即可。</p>
          <AndOrRows :rows="groupRowSizes" :disabled="locked" :at-limit="atGroupLimit" @add-and="addGroup()" @add-or="addGroup">
            <template #default="{row, column}">
              <div class="group-count">
                <span>有</span>
                <n-select v-model:value="conditionGroups[row][column].compare" size="small" class="count-compare" :options="comparisons" :disabled="locked" aria-label="数量关系" />
                <n-input-number v-model:value="conditionGroups[row][column].count" size="small" class="count-value" :show-button="false"
                  :min="0" :max="params.starCount" :precision="0" :disabled="locked" aria-label="匹配恒星数" />
                <span>颗恒星符合</span>
                <n-button size="tiny" :type="conditionGroups[row][column].draft.conditions.length ? 'default' : 'error'"
                  :disabled="locked" @click="editedGroup = conditionGroups[row][column]">此条件集</n-button>
                <span class="group-summary">{{ describeRuleDraft(conditionGroups[row][column].draft) }}</span>
                <n-button size="tiny" quaternary :disabled="locked" aria-label="删除统计规则" @click="removeGroup(row, column)">
                  <template #icon><Trash2 :size="14" /></template>
                </n-button>
              </div>
            </template>
          </AndOrRows>
        </div>
        <RuleEditor v-else-if="conditionGroups[0]?.[0]" search embedded :draft="conditionGroups[0][0].draft" :disabled="locked" :busy="false" :error="null"
          :summary="describeRuleDraft(conditionGroups[0][0].draft)" :can-apply="false" :filter-applied="false" :filter-source="null"
          :filter-rule-matches-draft="false" @update:draft="conditionGroups[0][0].draft = $event" @clear="conditionGroups[0][0].draft = newGroup().draft" />
        <template #footer>
          <div class="modal-footer">
            <n-button size="small" type="primary" @click="conditionsOpen = false">完成</n-button>
          </div>
        </template>
      </n-modal>
      <n-modal v-if="galaxy" :show="!!editedGroup" preset="card" title="条件集" class="seed-conditions-modal" style="width: min(860px, calc(100vw - 32px))"
        @update:show="value => { if (!value) editedGroup = null }">
        <RuleEditor v-if="editedGroup" search embedded :draft="editedGroup.draft" :disabled="locked" :busy="false" :error="null"
          :summary="describeRuleDraft(editedGroup.draft)" :can-apply="false" :filter-applied="false" :filter-source="null"
          :filter-rule-matches-draft="false" @update:draft="editedGroup.draft = $event" @clear="editedGroup.draft = newGroup().draft" />
        <template #footer>
          <div class="modal-footer">
            <n-button size="small" type="primary" @click="editedGroup = null">返回条件组</n-button>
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
        <n-button type="primary" size="small" :disabled="locked || blocked || !!ruleSetupError" @click="startSearch()">新建并搜索</n-button>
        <n-button v-if="canResume" size="small" :disabled="locked || blocked" @click="startSearch(true)">按原档案续搜</n-button>
      </template>
    </div>
      <p v-if="ruleSetupError && !running">{{ ruleSetupError }}</p>
      <p v-if="isLegacyProfile">该档案由旧引擎扫描。可查看和导出历史命中；按当前规则新建搜索可获得新版结果。</p>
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
        <n-button v-if="current?.totalHits" size="small" :loading="exportingHits" @click="exportHits">导出命中种子</n-button>
        <n-button size="small" @click="emit('show-conditions')">返回条件</n-button>
      </div>
      <p v-if="runError" role="alert">{{ runError }}</p>
      <template v-if="current">
        <n-progress type="line" :percentage="Math.floor(checked * 100 / total)" :show-indicator="false" />
        <p>本机档案 · {{ current.name }} · {{ scanLabel(current.plan) }}</p>
        <p v-if="!current.totalHits">{{ done ? '扫描范围内没有匹配的种子，可调整筛选条件后重新搜索。' : '暂无命中结果' }}</p>
        <n-pagination v-if="current.totalHits > pageSize" v-model:page="page" :item-count="current.totalHits" :page-size="pageSize" :page-slot="5" size="small" />
        <div v-if="rows.length" class="result-grid">
          <div v-for="hit in rows" :key="hit.seed" class="result-cell">
            <button type="button" class="result-seed" :disabled="viewerBusy" :aria-label="`查看种子 ${formatSeed(hit.seed)}`" @click="emit('open', hit, current.plan, !isLegacyProfile)">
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
.profile-bar, .section-heading, .group-count, .search-actions, .result-title, .file-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.profile-select { width: min(100%, 380px); }
.settings-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 20px 36px; }
.settings-column { display: grid; align-content: start; gap: 8px; }
.setting { display: grid; grid-template-columns: 90px minmax(0, 1fr); align-items: center; gap: 8px; }
.setting > span { color: var(--ds-text-secondary); }
.setting-label { display: inline-flex; align-items: center; gap: 3px; }
.setting-help { display: inline-flex; align-items: center; justify-content: center; width: 16px; height: 16px; padding: 0; border: 0; border-radius: 50%; background: transparent; color: var(--ds-text-muted); cursor: help; }
.setting-help:hover, .setting-help:focus-visible { color: var(--ds-brand); }
.setting-help:focus-visible { outline: 2px solid var(--ds-focus-ring); outline-offset: 1px; }
.seed-range { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); align-items: center; gap: 8px; }
.thread-count { max-width: 144px; }
.range-note { padding-left: 98px; font-size: 12px; }
.condition-section, .condition-frame, .results { display: grid; gap: 10px; min-width: 0; }
.condition-summary-block { display: grid; justify-items: start; gap: 8px; }
.condition-summary { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; width: 100%; font-size: 12px; line-height: 1.7; }
.condition-summary .summary-label { flex: 0 0 auto; color: var(--ds-text-muted); }
.condition-summary .summary-text { min-width: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.modal-footer { display: flex; justify-content: flex-end; }
.condition-frame, :deep(.search-rules) { max-height: min(65vh, 620px); overflow: auto; overscroll-behavior: contain; }
.condition-frame { padding-inline-end: 2px; }
.group-summary { flex: 1 1 60px; min-width: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
.count-compare { width: 84px; }
.count-value { width: 64px; }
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
