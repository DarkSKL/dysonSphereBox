<script setup lang="ts">
import {AlertTriangle, ArrowUpRight, Check, ChevronDown, HelpCircle, Minus} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {environment} from '../../../../wailsjs/go/models'
import {modDependencyLabel} from '../../../pages/services/dysonSphere/environment'

// =============== 模组兼容与依赖面板契约 ===============
// 说明：统一承接社区市场详情与本机资源库模组详情的 BepInEx 5 落位规格与本机前置检测展示。
// 使用：传入 modPackage、原始依赖清单及只读检测报告；点击缺失/待核实依赖的搜索入口时抛出 search-dependency 事件。
// 边界：纯展示组件，不主动发起检测请求或安装动作；无任何落位与依赖信息时按 emptyText 决定降级文案或隐藏。
export interface ModCompatPreviewEntry {
  source: string
  target: string
  bucket?: string
  tracked?: boolean
}

export interface ModCompatPackage {
  buckets?: string[]
  bucketCounts?: Record<string, number>
  dllCount?: number
  subModCount?: number
  isMultiMod?: boolean
  hasConfig?: boolean
  unwrappedDepth?: number
  bepinexRequired?: string
  dependencies?: string[]
  previewEntries?: ModCompatPreviewEntry[]
}

interface ParsedDependencyToken {
  owner: string
  name: string
  version: string
  raw: string
}

interface DependencyDisplayRow {
  key: string
  kind: 'framework' | 'dependency'
  primary: string
  secondary: string
  raw: string
  tone: 'ok' | 'warning' | 'muted' | 'disabled'
  statusText: string
  statusMeta: string
  statusMetaMono?: boolean
  searchQuery: string
}

const props = withDefaults(defineProps<{
  modPackage?: ModCompatPackage | null
  rawDependencies?: string[]
  report?: environment.ModDependencyReport | null
  loading?: boolean
  variant?: 'editorial' | 'compact'
  emptyText?: string
}>(), {
  modPackage: null,
  rawDependencies: () => [],
  report: null,
  loading: false,
  variant: 'editorial',
  emptyText: '',
})

const emit = defineEmits<{
  (e: 'search-dependency', query: string): void
}>()

// =============== 常量与解析辅助 ===============
// 说明：固定落位桶排序与来源中文标签，并将 Thunderstore 三段式依赖标识拆分为主名称与次要元信息。
const BUCKET_ORDER = ['plugins', 'patchers', 'monomod', 'core', 'config'] as const

const SOURCE_LABELS: Record<string, string> = {
  thunderstore: 'Thunderstore',
  library: '本机库',
  game: '游戏目录',
}

/** 拆解 Owner-Name-Version 依赖串；非标准格式保留原串作为主标识，避免误切分。 */
function parseDependencyToken(rawValue: string): ParsedDependencyToken {
  const raw = rawValue.trim()
  const match = raw.match(/^([^-]+)-(.+)-(\d+\.\d+(?:\.\d+)*(?:-[0-9A-Za-z.-]+)?)$/)
  if (!match) {
    return {owner: '', name: raw, version: '', raw}
  }
  return {
    owner: match[1] ?? '',
    name: match[2] ?? raw,
    version: match[3] ?? '',
    raw,
  }
}

/** 拼接去空的次要信息片段，以中点分隔。 */
function joinMetaParts(parts: Array<string | undefined | null>): string {
  return parts.map((item) => (item ?? '').trim()).filter(Boolean).join(' · ')
}

// =============== 落位路径展开状态 ===============
// 说明：切换查看不同模组时自动收起落位路径预览，避免沿用上一条模组的展开状态。
const pathsExpanded = ref(false)

watch(
  () => [props.modPackage, props.rawDependencies.join('\n')],
  () => {
    pathsExpanded.value = false
  },
)

// =============== 落位规格与依赖行派生 ===============
// 说明：将落位桶、DLL 数量、剥离层级与实时依赖状态规整为平铺规格行与对齐表格行。
const orderedBuckets = computed<Array<{bucket: string; count: number}>>(() => {
  const pkg = props.modPackage
  if (!pkg) return []
  const counts = pkg.bucketCounts ?? {}
  const bucketSet = new Set<string>(pkg.buckets ?? [])
  for (const [key, count] of Object.entries(counts)) {
    if (count > 0) bucketSet.add(key)
  }
  const ordered: string[] = []
  for (const bucket of BUCKET_ORDER) {
    if (bucketSet.has(bucket)) {
      ordered.push(bucket)
      bucketSet.delete(bucket)
    }
  }
  for (const rest of bucketSet) {
    ordered.push(rest)
  }
  return ordered.map((bucket) => ({bucket, count: counts[bucket] ?? 0}))
})

const previewEntries = computed<ModCompatPreviewEntry[]>(() => props.modPackage?.previewEntries ?? [])

const fallbackDependencies = computed<string[]>(() => {
  const fromPkg = (props.modPackage?.dependencies ?? []).map((item) => item.trim()).filter(Boolean)
  if (fromPkg.length > 0) return fromPkg
  return props.rawDependencies.map((item) => item.trim()).filter(Boolean)
})

const bepinexRequired = computed(() => props.modPackage?.bepinexRequired?.trim() || '')

const packageFactItems = computed<Array<{text: string; mono?: boolean}>>(() => {
  const pkg = props.modPackage
  if (!pkg) return []
  const items: Array<{text: string; mono?: boolean}> = []
  items.push({
    text: pkg.isMultiMod ? `多模组合集（${pkg.subModCount || 0} 项）` : '单模组',
  })
  if ((pkg.dllCount ?? 0) > 0) {
    items.push({text: `${pkg.dllCount} 个 DLL`, mono: true})
  }
  if (orderedBuckets.value.length > 0) {
    const bucketText = orderedBuckets.value
      .map((entry) => (entry.count > 0 ? `${entry.bucket} (${entry.count})` : entry.bucket))
      .join(' / ')
    items.push({text: `落位 ${bucketText}`, mono: true})
  }
  if ((pkg.unwrappedDepth ?? 0) > 0) {
    items.push({text: `已剥离 ${pkg.unwrappedDepth} 层外壳`})
  }
  if (pkg.hasConfig) {
    items.push({text: '默认配置不覆盖已有设置'})
  }
  return items
})

const dependencyRows = computed<DependencyDisplayRow[]>(() => {
  const rows: DependencyDisplayRow[] = []

  if (bepinexRequired.value) {
    const parsed = parseDependencyToken(bepinexRequired.value)
    const secondary = parsed.version ? `运行框架 · ${parsed.version}` : '运行框架'
    let tone: DependencyDisplayRow['tone'] = 'muted'
    let statusText = '需 BepInEx 5'
    let statusMeta = ''

    if (props.loading) {
      statusText = '检测中…'
    } else if (props.report) {
      if (props.report.bepinexInstalled) {
        tone = 'ok'
        statusText = '已就绪'
        statusMeta = props.report.bepinexVersion || ''
      } else {
        tone = 'warning'
        statusText = '未检测到框架'
      }
    }

    rows.push({
      key: `framework:${bepinexRequired.value}`,
      kind: 'framework',
      primary: parsed.name || bepinexRequired.value,
      secondary,
      raw: bepinexRequired.value,
      tone,
      statusText,
      statusMeta,
      statusMetaMono: Boolean(statusMeta),
      searchQuery: '',
    })
  }

  if (props.report?.items?.length) {
    for (const dep of props.report.items) {
      const parsed = parseDependencyToken(dep.raw)
      const primary = dep.name?.trim() || parsed.name || dep.raw
      const owner = dep.owner?.trim() || parsed.owner
      const version = dep.version?.trim() || parsed.version
      const secondary = joinMetaParts([owner, version])

      let tone: DependencyDisplayRow['tone'] = 'disabled'
      let statusText = modDependencyLabel(dep.status)
      let statusMeta = ''
      let searchQuery = ''

      if (dep.status === 'installed') {
        tone = 'ok'
        statusText = '已安装'
        statusMeta = dep.source ? (SOURCE_LABELS[dep.source] ?? '') : ''
      } else if (dep.status === 'disabled') {
        tone = 'disabled'
        statusText = '库中未启用'
      } else if (dep.status === 'missing' || dep.status === 'versionMismatch') {
        tone = 'warning'
        searchQuery = dep.name?.trim() || parsed.name || dep.raw
      } else {
        tone = 'muted'
        searchQuery = dep.name?.trim() || parsed.name || dep.raw
      }

      rows.push({
        key: `dep:${dep.raw}`,
        kind: 'dependency',
        primary,
        secondary,
        raw: dep.raw,
        tone,
        statusText,
        statusMeta,
        searchQuery,
      })
    }
  } else {
    for (const rawDep of fallbackDependencies.value) {
      const parsed = parseDependencyToken(rawDep)
      rows.push({
        key: `raw:${rawDep}`,
        kind: 'dependency',
        primary: parsed.name || rawDep,
        secondary: joinMetaParts([parsed.owner, parsed.version]),
        raw: rawDep,
        tone: 'muted',
        statusText: props.loading ? '检测中…' : '前置依赖',
        statusMeta: '',
        searchQuery: '',
      })
    }
  }

  return rows
})

const hasAnySearchAction = computed(() => dependencyRows.value.some((row) => Boolean(row.searchQuery)))

const hasContent = computed(() => Boolean(props.modPackage || dependencyRows.value.length > 0))

const summaryVerdict = computed<{tone: 'ok' | 'warning' | 'muted'; text: string} | null>(() => {
  if (dependencyRows.value.length === 0) return null
  if (props.loading) {
    return {tone: 'muted', text: '正在检测本机环境…'}
  }
  if (!props.report) return null

  const bepinexMissing = Boolean(bepinexRequired.value && !props.report.bepinexInstalled)
  const items = props.report.items ?? []
  const missingOrMismatch = items.filter((item) => item.status === 'missing' || item.status === 'versionMismatch').length
  const unverified = items.filter((item) => item.status === 'unverified').length
  const disabled = items.filter((item) => item.status === 'disabled').length

  if (!bepinexMissing && missingOrMismatch === 0 && unverified === 0 && disabled === 0) {
    return {tone: 'ok', text: '本机环境已就绪'}
  }
  if (bepinexMissing && missingOrMismatch === 0 && unverified === 0 && disabled === 0) {
    return {tone: 'warning', text: '未检测到 BepInEx 5'}
  }
  const attentionCount = (bepinexMissing ? 1 : 0) + missingOrMismatch + unverified + disabled
  if (bepinexMissing || missingOrMismatch > 0) {
    return {tone: 'warning', text: `${attentionCount} 项待处理`}
  }
  if (disabled > 0 && unverified === 0) {
    return {tone: 'muted', text: `${disabled} 项库中未启用`}
  }
  return {tone: 'muted', text: `${attentionCount} 项需确认`}
})

/** 判断落位来源路径是否与目标路径不同，避免冗余展示同一路径。 */
function shouldShowSourcePath(entry: ModCompatPreviewEntry): boolean {
  const src = entry.source.replace(/\\/g, '/').replace(/^\/+/, '')
  const dst = entry.target.replace(/\\/g, '/').replace(/^\/+/, '')
  return Boolean(src && src !== dst && src !== `BepInEx/${dst}`)
}

function handleSearch(query: string): void {
  const trimmed = query.trim()
  if (!trimmed) return
  emit('search-dependency', trimmed)
}
</script>

<template>
  <!-- ~ 模组运行环境与前置依赖平铺分区 -->
  <!-- * 说明：采用无套框平铺排版 + 对齐表格列呈现 BepInEx 5 落位规格、可选落位路径与本机前置检测结果 -->
  <!-- * 交互：有路径预览时支持展开/收起；缺失、版本不匹配或未能核实的依赖提供右侧轻量搜索跳转 -->
  <!-- * 依赖：依赖 modPackage、rawDependencies、report 与 loading 属性 -->
  <!-- * 边界：无任何包结构及依赖信息时，仅在提供 emptyText 时展示轻量空态文案，否则不占位渲染 -->
  <section
    v-if="hasContent || emptyText"
    class="mod-compat"
    :class="`is-${variant}`"
    aria-label="运行环境与前置依赖"
  >
    <div class="mod-compat__head">
      <h3 class="mod-compat__title">运行环境与前置</h3>
      <span
        v-if="summaryVerdict"
        class="mod-compat__verdict"
        :class="`is-${summaryVerdict.tone}`"
      >
        <Check v-if="summaryVerdict.tone === 'ok'" :size="13" :stroke-width="2.1" aria-hidden="true" />
        <AlertTriangle v-else-if="summaryVerdict.tone === 'warning'" :size="12.5" :stroke-width="2" aria-hidden="true" />
        <span>{{ summaryVerdict.text }}</span>
      </span>
    </div>

    <div v-if="packageFactItems.length > 0 || previewEntries.length > 0" class="mod-compat__facts-row">
      <div v-if="packageFactItems.length > 0" class="mod-compat__facts">
        <template v-for="(item, idx) in packageFactItems" :key="`${item.text}-${idx}`">
          <span v-if="idx > 0" class="mod-compat__sep" aria-hidden="true">·</span>
          <span :class="{'type-mono': item.mono}">{{ item.text }}</span>
        </template>
      </div>

      <button
        v-if="previewEntries.length > 0"
        type="button"
        class="mod-compat__path-toggle"
        :aria-expanded="pathsExpanded"
        @click="pathsExpanded = !pathsExpanded"
      >
        <span>落位路径</span>
        <span class="type-mono">({{ previewEntries.length }})</span>
        <ChevronDown
          :size="13"
          :stroke-width="1.9"
          class="mod-compat__chevron"
          :class="{'is-open': pathsExpanded}"
          aria-hidden="true"
        />
      </button>
    </div>

    <!-- ~ 可折叠落位路径明细 -->
    <!-- * 说明：展示压缩包内文件到 BepInEx 目录的实际落位映射，默认配置标注保留旧配置提示 -->
    <!-- * 边界：条目较多时内部独立滚动，不撑破外层详情弹窗 -->
    <ul v-if="previewEntries.length > 0 && pathsExpanded" class="mod-compat__paths">
      <li
        v-for="(entry, idx) in previewEntries"
        :key="`${entry.target}-${idx}`"
        class="mod-compat__path-item"
        :title="`${entry.source} → BepInEx/${entry.target}`"
      >
        <div class="mod-compat__path-main">
          <span class="mod-compat__path-dst type-mono">BepInEx/{{ entry.target }}</span>
          <span v-if="!entry.tracked || entry.bucket === 'config'" class="mod-compat__path-note">
            保留已有配置
          </span>
        </div>
        <span v-if="shouldShowSourcePath(entry)" class="mod-compat__path-src type-mono">
          {{ entry.source }}
        </span>
      </li>
    </ul>

    <!-- ~ 对齐式前置依赖状态表 -->
    <!-- * 说明：使用原生表格锁定名称、状态与操作三列垂直对齐线，消除点状徽标错位与重复前缀框 -->
    <!-- * 边界：全部依赖均无需搜索时省略操作列，为长模组名留出完整宽度 -->
    <table v-if="dependencyRows.length > 0" class="mod-compat__table">
      <tbody>
        <tr
          v-for="row in dependencyRows"
          :key="row.key"
          class="mod-compat__row"
          :class="{'is-framework': row.kind === 'framework'}"
        >
          <td class="mod-compat__cell is-name" :title="row.raw">
            <div class="mod-compat__ident">
              <span class="mod-compat__name type-mono">{{ row.primary }}</span>
              <span v-if="row.secondary" class="mod-compat__sub type-mono">{{ row.secondary }}</span>
            </div>
          </td>
          <td class="mod-compat__cell is-status">
            <span class="mod-compat__status" :class="`is-${row.tone}`">
              <Check v-if="row.tone === 'ok'" :size="13" :stroke-width="2.1" class="mod-compat__icon" aria-hidden="true" />
              <AlertTriangle
                v-else-if="row.tone === 'warning'"
                :size="12.5"
                :stroke-width="2"
                class="mod-compat__icon"
                aria-hidden="true"
              />
              <Minus
                v-else-if="row.tone === 'disabled'"
                :size="12.5"
                :stroke-width="2"
                class="mod-compat__icon"
                aria-hidden="true"
              />
              <HelpCircle
                v-else-if="!loading && report"
                :size="12.5"
                :stroke-width="1.9"
                class="mod-compat__icon"
                aria-hidden="true"
              />
              <span>{{ row.statusText }}</span>
              <span
                v-if="row.statusMeta"
                class="mod-compat__status-meta"
                :class="{'type-mono': row.statusMetaMono}"
              >
                {{ row.statusMeta }}
              </span>
            </span>
          </td>
          <td v-if="hasAnySearchAction" class="mod-compat__cell is-action">
            <button
              v-if="row.searchQuery"
              type="button"
              class="mod-compat__action"
              :title="`去模组页搜索 ${row.searchQuery}`"
              @click="handleSearch(row.searchQuery)"
            >
              <span>搜索</span>
              <ArrowUpRight :size="12" :stroke-width="1.9" aria-hidden="true" />
            </button>
          </td>
        </tr>
      </tbody>
    </table>

    <p v-else-if="emptyText" class="mod-compat__empty">{{ emptyText }}</p>
  </section>
</template>

<style scoped lang="scss">
// =============== 平铺分区骨架（去嵌套卡片与徽标堆叠） ===============
.mod-compat {
  display: flex;
  flex-direction: column;
  min-width: 0;

  &.is-editorial {
    padding-bottom: 16px;
    border-bottom: 1px solid var(--ds-border-subtle);
  }

  &.is-compact {
    padding-top: 14px;
    border-top: 1px solid var(--ds-border-subtle);
  }
}

.mod-compat__head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 14px;
}

.mod-compat__title {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.4;
}

.mod-compat__verdict {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;

  &.is-ok {
    color: var(--ds-success);
  }

  &.is-warning {
    color: var(--ds-warning);
  }

  &.is-muted {
    color: var(--ds-text-muted);
    font-weight: 400;
  }
}

// =============== 纯文字技术规格行 ===============
.mod-compat__facts-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px 14px;
  margin-top: 5px;
}

.mod-compat__facts {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 6px;
  min-width: 0;
  color: var(--ds-text-muted);
  font-size: 12px;
  line-height: 1.5;
  font-variant-numeric: tabular-nums;
}

.mod-compat__sep {
  opacity: 0.45;
  user-select: none;
}

.mod-compat__path-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  cursor: pointer;
  white-space: nowrap;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 2px;
    border-radius: 3px;
  }
}

.mod-compat__chevron {
  flex-shrink: 0;
  transition: transform 160ms ease;

  &.is-open {
    transform: rotate(180deg);
  }
}

// =============== 落位路径明细列表 ===============
.mod-compat__paths {
  margin: 10px 0 0;
  padding: 4px 0 2px;
  list-style: none;
  min-width: 0;
  max-height: 176px;
  overflow-y: auto;
  overflow-x: hidden;
  border-top: 1px solid var(--ds-border-subtle);
  display: flex;
  flex-direction: column;
}

.mod-compat__path-item {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  padding: 6px 2px;

  & + & {
    border-top: 1px solid color-mix(in srgb, var(--ds-border-subtle) 65%, transparent);
  }
}

.mod-compat__path-main {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
}

.mod-compat__path-dst {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-size: 11.5px;
  line-height: 1.45;
}

.mod-compat__path-note {
  flex-shrink: 0;
  color: var(--ds-warning);
  font-size: 11px;
  line-height: 1.4;
  white-space: nowrap;
}

.mod-compat__path-src {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.4;
}

// =============== 对齐式依赖状态表 ===============
.mod-compat__table {
  width: 100%;
  margin-top: 10px;
  border-collapse: collapse;
  border-top: 1px solid var(--ds-border-subtle);
}

.mod-compat__row {
  transition: background-color 120ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }

  & + & .mod-compat__cell {
    border-top: 1px solid var(--ds-border-subtle);
  }
}

.mod-compat__cell {
  padding: 8px 0;
  vertical-align: middle;

  &.is-name {
    width: 100%;
    max-width: 0;
    padding-left: 4px;
    padding-right: 12px;
  }

  &.is-status {
    white-space: nowrap;
    padding-left: 8px;
    padding-right: 4px;
  }

  &.is-action {
    white-space: nowrap;
    padding-left: 16px;
    padding-right: 4px;
    text-align: right;
  }
}

.mod-compat__ident {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.mod-compat__name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.4;
}

.mod-compat__sub {
  flex-shrink: 0;
  max-width: 48%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.4;
}

.mod-compat__status {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;

  &.is-ok {
    color: var(--ds-success);
  }

  &.is-warning {
    color: var(--ds-warning);
  }

  &.is-disabled {
    color: var(--ds-text-secondary);
    font-weight: 400;
  }

  &.is-muted {
    color: var(--ds-text-muted);
    font-weight: 400;
  }
}

.mod-compat__icon {
  flex-shrink: 0;
}

.mod-compat__status-meta {
  margin-left: 2px;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  font-weight: 400;
}

.mod-compat__action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  cursor: pointer;
  white-space: nowrap;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-focus-ring);
    outline-offset: 2px;
    border-radius: 3px;
  }
}

.mod-compat__empty {
  margin: 8px 0 0;
  color: var(--ds-text-muted);
  font-size: 12px;
  line-height: 1.5;
}

@media (max-width: 520px) {
  .mod-compat__ident {
    flex-direction: column;
    align-items: flex-start;
    gap: 1px;
  }

  .mod-compat__sub {
    max-width: 100%;
  }

  .mod-compat__cell.is-action {
    padding-left: 10px;
  }
}
</style>
