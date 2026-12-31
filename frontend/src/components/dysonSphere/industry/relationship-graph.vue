<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onDeactivated, ref, shallowReactive, useId, watch} from 'vue'
import {Background} from '@vue-flow/background'
import {Handle, MarkerType, Position, VueFlow, useVueFlow, type EdgeMouseEvent, type NodeChange, type XYPosition} from '@vue-flow/core'
import '@vue-flow/core/dist/style.css'
import {ArrowDownToLine, ArrowRight, Box, Crosshair, Focus, GitFork, Maximize2, Minimize2, Minus, Orbit, Plus, TriangleAlert} from '@lucide/vue'
import type {industryworkspace, industryplan} from '../../../../wailsjs/go/models'
import {buildFlowGraph, groupProductionBlocks, relatedFlowElements, type FlowNodeData} from '../../../pages/services/dysonSphere/factory-graph'
import type {IndustryReport} from '../../../services/industry-planner'
import {delivered, demand, enteredRate, sumRates} from '../../../utils/industry-quantities'
import ItemIcon from '../factory/item-icon.vue'
import ReciprocalRouteEdge from './reciprocal-route-edge.vue'

// =============== 跨星规划关系图 ===============
// 说明：物料连线使用规范供需图，运输连线只用获选报告。两个视角不混合候选和正式数据。
const props = defineProps<{
  report: IndustryReport | null
  graph: industryworkspace.TraceGraph | null
  taskId?: number
  gapFocus: {itemId: number} | null
  targets: Array<{key: number; item: number | null; rate: number | null; delivery: number | null}>
  itemName: (id: number) => string
  siteName: (id: number) => string
}>()
const emit = defineEmits<{locate: [id: number]}>()
const flowId = `industry-${useId()}`
const {fitView, zoomIn, zoomOut, getNodes, findNode, setCenter, getViewport} = useVueFlow(flowId)
const mode = ref<'materials' | 'routes'>('materials')
const pickedMode = ref(false), allRoutes = ref(false), routeFocus = ref<number | null>(null)
const expanded = ref(false), expandButton = ref<HTMLButtonElement>()
const viewport = ref<HTMLElement>()
const selected = ref<string | null>(null), routeSelected = ref<string | null>(null), gap = ref<number | null>(null)
const number = (n: number) => n.toLocaleString('zh-CN', n > 0 && n < .001 ? {maximumSignificantDigits: 3} : {maximumFractionDigits: 3})
const targets = computed(() => props.targets.filter(t => t.item != null && t.rate != null && t.rate > 0))
const isReport = computed(() => props.report !== null)
const showBlocks = ref(false)
const individual = computed(() => props.graph ? buildFlowGraph(props.graph, props.itemName, () => 72, 'outputs') : null)
const summary = computed(() => individual.value ? groupProductionBlocks(individual.value) : null)
const materials = computed(() => showBlocks.value ? individual.value : summary.value)
const gaps = computed(() => props.report?.resourceGaps ?? [])
const gapIds = computed(() => new Set(gaps.value.map(row => row.itemId)))
const gapData = computed(() => gaps.value.find(row => row.itemId === gap.value))
const related = computed(() => relatedFlowElements(materials.value?.edges ?? [], selected.value))
const activeMaterial = computed(() => materials.value?.nodes.find(row => row.id === selected.value))
const nodeLabels = {source: '原料', production: '制造', target: '计划需求', leftover: '剩余副产物'}

const deliverySites = computed(() => {
  const map = new Map<number, Array<{id: number; rate: number}>>()
  for (const planet of props.report?.planets ?? []) {
    for (const port of planet.ports ?? []) {
      if (port.kind !== 'delivery') continue
      const row = {id: planet.id, rate: port.ratePerMinute}
      const locations = map.get(port.itemId)
      if (locations) locations.push(row)
      else map.set(port.itemId, [row])
    }
  }
  return map
})
// 量化图还包括电站燃料和接收透镜等内部需求。只对净余料和正式交付口的可取量向下取整。
function materialMetric(data: FlowNodeData) {
  const flow = {label: nodeLabels[data.kind], rate: data.expectedRate, net: data.kind === 'leftover'}
  if (data.group) return {...flow, label: `制造 · ${data.group.blocks} 块`}
  if (data.externalSource) return {...flow, label: '外部供应'}
  if (data.kind !== 'target' || !props.report?.exportable || !props.graph?.selected) return flow
  const rate = sumRates((deliverySites.value.get(data.itemId) ?? []).map(site => site.rate))
  if (!rate) return {...flow, label: '产线自用'}
  return rate + 1e-7 < data.expectedRate ? {...flow, label: '总需求 · 含自用'} : {label: '净交付', rate, net: true}
}
const materialMetrics = computed(() => new Map(materials.value?.nodes.map(node => [node.id, materialMetric(node.data)])))
const activeMetric = computed(() => activeMaterial.value && materialMetrics.value.get(activeMaterial.value.id))
const formatFlow = (net: boolean | undefined, rate: number): string => net ? delivered(rate) : demand(rate)
const targetLocations = computed(() => {
  const data = activeMaterial.value?.data
  if (data?.kind !== 'target') return []
  if (isReport.value) return deliverySites.value.get(data.itemId) ?? []
  return targets.value.flatMap(t => t.item === data.itemId && t.delivery && t.rate ? [{id: t.delivery, rate: t.rate}] : [])
})

// ~ 每个有向星球对一个边，保留滤选前的全部物品和速率用于详情。
type RouteGroup = {from: number; to: number; routes: industryplan.Route[]}
const routeGroups = computed(() => {
  const rows = new Map<string, RouteGroup>()
  for (const route of props.report?.routes ?? []) {
    const id = `${route.fromPlanetId}>${route.toPlanetId}`
    const row = rows.get(id)
    if (row) row.routes.push(route)
    else rows.set(id, {from: route.fromPlanetId, to: route.toPlanetId, routes: [route]})
  }
  return rows
})
const routePlanets = computed(() => {
  const ids = new Set((props.report?.planets ?? []).map(row => row.id))
  for (const row of routeGroups.value.values()) { ids.add(row.from); ids.add(row.to) }
  return [...ids].sort((a,b) => a - b)
})
const denseRoutes = computed(() => routePlanets.value.length > 8 || routeGroups.value.size > 16)
const scopedRoutes = computed(() => denseRoutes.value && !allRoutes.value)
const defaultFocus = computed(() => {
  // 用报告里的交付塔口选主目标，不把候选中心星当成已经交付的星球。
  for (const target of props.report?.targets ?? []) {
    const sites = deliverySites.value.get(target.itemId)
    const first = sites?.reduce((best, site) => site.rate > best.rate || site.rate === best.rate && site.id < best.id ? site : best)
    if (first) return first.id
  }
  const center = props.report?.centerPlanetId
  return center && routePlanets.value.includes(center) ? center : routeGroups.value.values().next().value?.to ?? routePlanets.value[0]
})
const focusPlanet = computed(() => routeFocus.value ?? defaultFocus.value)
const focusDeliveries = computed(() => [...deliverySites.value].flatMap(([item, sites]) => {
  const rate = sumRates(sites.filter(row => row.id === focusPlanet.value).map(row => row.rate))
  return rate > 0 ? [{item, rate}] : []
}))
const activePlanet = computed(() => selected.value?.match(/^(?:planet|in|out):(\d+)$/)?.[1])
const selectedPlanetId = computed(() => activePlanet.value ? Number(activePlanet.value) : undefined)
const relevantRoutes = computed(() => [...routeGroups.value.entries()].filter(([id, row]) =>
  routeSelected.value ? id === routeSelected.value : selectedPlanetId.value !== undefined && (row.from === selectedPlanetId.value || row.to === selectedPlanetId.value) &&
    (!scopedRoutes.value || focusGroups.value.some(entry => entry.id === id))))

// ~ 只展示焦点的直接往来。双向的同一邻星分别出现在收货、发货列，避免箭头交叠。
const focusLinks = computed(() => {
  const inbound: Array<{id: string; group: RouteGroup; rate: number}> = []
  const outbound: typeof inbound = []
  for (const [id, group] of routeGroups.value) {
    const direction = group.to === focusPlanet.value ? inbound : group.from === focusPlanet.value ? outbound : null
    if (direction) direction.push({id, group, rate: sumRates(group.routes.map(route => route.ratePerMinute))})
  }
  const order = (a: typeof inbound[number], b: typeof inbound[number]) => b.rate - a.rate || a.group.from - b.group.from || a.group.to - b.group.to
  return {inbound: inbound.sort(order), outbound: outbound.sort(order)}
})
const laneCount = 2
const focusGroups = computed(() => [...focusLinks.value.inbound.slice(0, laneCount), ...focusLinks.value.outbound.slice(0, laneCount)])
const directRouteCount = computed(() => focusLinks.value.inbound.length + focusLinks.value.outbound.length)
const focusNodeId = computed(() => `planet:${focusPlanet.value}`)
const routeNodeWidth = 126
const laneStride = 151
const localRouteNodes = computed(() => {
  const focus = focusPlanet.value
  if (focus === undefined) return []
  const incoming = focusLinks.value.inbound.slice(0, laneCount)
  const outgoing = focusLinks.value.outbound.slice(0, laneCount)
  const centerX = incoming.length ? laneStride : 0
  const node = (id: string, planet: number, x: number, y: number, label: string, flow?: industryplan.Route, routeId?: string, extra = 0) => ({
    id, position: {x, y}, type: 'telemetry', selected: selected.value === id,
    data: {kind: 'planet', title: props.siteName(planet), shortTitle: props.siteName(planet).replace(/^(.+) \/ \1 - /, '$1 · '),
      label, flow, routeId, extra, focal: planet === focus},
  })
  const peer = (entry: typeof incoming[number], i: number, direction: 'in' | 'out') => {
    const receiver = direction === 'in'
    const planet = receiver ? entry.group.from : entry.group.to
    const main = entry.group.routes.reduce((best, row) => row.ratePerMinute > best.ratePerMinute ? row : best)
    return node(`${direction}:${planet}`, planet, receiver ? 0 : centerX + laneStride,
      (i - ((receiver ? incoming.length : outgoing.length) - 1) / 2) * 91,
      receiver ? '供货星' : '收货星', main, entry.id, entry.group.routes.length - 1)
  }
  return [
    ...incoming.map((row, i) => peer(row, i, 'in')),
    node(focusNodeId.value, focus, centerX, 0, focusDeliveries.value.length ? '交付星' : '当前焦点'),
    ...outgoing.map((row, i) => peer(row, i, 'out')),
  ]
})

// ~ 同一套寻路画布显示规范边或实际运输，节点位置稳定，任务状态轮询不触发布局。
const autoNodes = computed(() => mode.value === 'materials'
  ? (materials.value?.nodes ?? []).map(node => ({
    id: node.id, position: node.position, type: 'telemetry', selected: selected.value === node.id,
    data: {title: node.data.title, item: node.data.itemId, ...materialMetrics.value.get(node.id),
      kind: node.data.kind, alert: gapIds.value.has(node.data.itemId),
      dimmed: Boolean(related.value && !related.value.nodeIds.has(node.id)),
    },
  }))
  : scopedRoutes.value ? localRouteNodes.value : routePlanets.value.map((id, index) => ({
    id: `planet:${id}`, position: {x: (index % Math.max(2, Math.ceil(Math.sqrt(routePlanets.value.length)))) * 268, y: Math.floor(index / Math.max(2, Math.ceil(Math.sqrt(routePlanets.value.length)))) * 142}, type: 'telemetry',
    selected: selectedPlanetId.value === id, data: {title: props.siteName(id), label: '施工或运输站点', kind: 'planet'},
  })))

// 只覆盖拖动过的节点；汇总、逐块和各运输焦点分别记住自己的布局。
const layoutKey = computed(() => mode.value === 'materials'
  ? (showBlocks.value ? 'blocks' : 'summary')
  : (scopedRoutes.value ? `focus:${focusPlanet.value}` : 'network'))
const manualPositions = shallowReactive(new Map<string, XYPosition>())
const nodes = computed(() => autoNodes.value.map(node => ({
  ...node, position: manualPositions.get(`${layoutKey.value}/${node.id}`) ?? node.position,
})))
function rememberPositions(changes: NodeChange[]): void {
  // 鼠标拖动结束时从画布取坐标，键盘移动的事件直接带坐标。
  for (const change of changes) {
    if (change.type !== 'position' || change.dragging !== false) continue
    const position = change.position ?? findNode(change.id)?.position
    if (!position) continue
    markManual()
    manualPositions.set(`${layoutKey.value}/${change.id}`, {...position})
  }
}

function edge(id: string, source: string, target: string, label: string, active: boolean, quiet: boolean, dashed = false, side = 0) {
  const color = active ? '#87eeeb' : '#588ca7'
  return {id, source, target, label, type: side ? 'reciprocal' : 'default', data: {side},
    markerEnd: {type: MarkerType.ArrowClosed, color, width: 13, height: 13},
    style: {stroke: color, strokeWidth: active ? 1.8 : 1, opacity: quiet ? .24 : .85, strokeDasharray: dashed ? '5 5' : undefined},
    labelStyle: {fill: active ? '#d9fffc' : '#a2bfcc', fontSize: 10, opacity: quiet ? .2 : 1},
    labelBgStyle: {fill: '#091822', fillOpacity: .94},
  }
}
const edges = computed(() => mode.value === 'materials'
  ? (materials.value?.edges ?? []).map(row => edge(row.id, row.source, row.target,
    related.value?.edgeIds.has(row.id) ? `${row.name} ${formatFlow(materialMetrics.value.get(row.target)?.net, row.rate)} /分` : '',
    related.value?.edgeIds.has(row.id) ?? false, Boolean(related.value && !related.value.edgeIds.has(row.id)), row.cycle))
  : scopedRoutes.value ? focusGroups.value.map(({id, group: row}) => edge(id,
    row.from === focusPlanet.value ? focusNodeId.value : `in:${row.from}`,
    row.to === focusPlanet.value ? focusNodeId.value : `out:${row.to}`,
    '', routeSelected.value === id || selected.value === null, Boolean(routeSelected.value && routeSelected.value !== id)))
  : [...routeGroups.value].map(([id, row]) => {
    const active = relevantRoutes.value.some(([key]) => key === id)
    let label = ''
    if (active || routeGroups.value.size <= routePlanets.value.length) {
      const route = row.routes[0]!
      label = row.routes.length === 1 ? `${props.itemName(route.itemId)} ${demand(route.ratePerMinute)} /分` : `${row.routes.length} 项物料`
    }
    const side = routeGroups.value.has(`${row.to}>${row.from}`) ? (row.from < row.to ? -1 : 1) : 0
    return edge(id, `planet:${row.from}`, `planet:${row.to}`, label, active, Boolean(relevantRoutes.value.length && !active), false, side)
  }))

function selectNode(id: string, item?: number, route?: string): void {
  selected.value = id
  routeSelected.value = route ?? null
  gap.value = mode.value === 'materials' && item !== undefined && gapIds.value.has(item) ? item : null
}
function selectEdge({edge: row}: EdgeMouseEvent): void {
  if (mode.value !== 'routes') return
  selected.value = null; routeSelected.value = row.id
}
function clearSelection(): void { selected.value = null; routeSelected.value = null; gap.value = null }
let fitPending = true
let fitFrame = 0
let manualViewport = false
function cancelFitFrame(): void {
  if (fitFrame) cancelAnimationFrame(fitFrame)
  fitFrame = 0
}
function queueFit(update = onNodesInitialized): void {
  cancelFitFrame()
  fitFrame = requestAnimationFrame(() => {
    fitFrame = 0
    void update()
  })
}
function markManual(): void {
  manualViewport = true
  fitPending = false
  cancelFitFrame()
}
function userMoved({event}: {event?: Event | {sourceEvent?: unknown}}): void {
  if (event && ('sourceEvent' in event ? event.sourceEvent : event instanceof Event)) markManual()
}
function switchMode(next: typeof mode.value, user = true): void {
  if (user) pickedMode.value = true
  if (mode.value === next) return
  clearSelection(); manualViewport = false; fitPending = true; mode.value = next
}
function toggleBlocks(): void {
  clearSelection(); fitPending = true; showBlocks.value = !showBlocks.value
}
function changeRouteScope(): void {
  clearSelection(); manualViewport = false; fitPending = true; allRoutes.value = !allRoutes.value
}
function focusSite(id: number): void {
  clearSelection(); manualViewport = false; fitPending = true; routeFocus.value = id; allRoutes.value = false
}
const fit = () => fitView({padding: mode.value === 'routes' && scopedRoutes.value ? .07 : .18, maxZoom: 1, minZoom: .001})
function manualZoom(inward: boolean): void {
  markManual()
  void (inward ? zoomIn() : zoomOut())
}
function fitFromToolbar(): void {
  manualViewport = false
  fitPending = false
  queueFit(async () => { await fit() })
}
async function toggleExpanded(): Promise<void> {
  expanded.value = !expanded.value
  await nextTick()
  expandButton.value?.focus()
  fitFromToolbar()
}
const shape = computed(() => `${mode.value}:${nodes.value.map(row => row.id).join('|')}`)
watch(shape, () => {
  if (!nodes.value.length) fitPending = true
  if (selected.value && !nodes.value.some(row => row.id === selected.value)) selected.value = null
  if (mode.value === 'routes' && fitPending) queueFit()
})
watch(() => props.taskId, () => { manualPositions.clear(); clearSelection(); manualViewport = false; fitPending = true; pickedMode.value = false; allRoutes.value = false; routeFocus.value = null; mode.value = 'materials' })
// ~ 只重适配局部运输图，且不覆盖玩家已经手动移动或缩放过的画布。
watch([viewport, mode, scopedRoutes], ([element, displayedMode, scoped], _, cleanup) => {
  if (!element || displayedMode !== 'routes' || !scoped) return
  let {width, height} = element.getBoundingClientRect()
  const observer = new ResizeObserver(([entry]) => {
    if (!entry) return
    const next = entry.contentRect
    const resized = Math.abs(width - next.width) >= 1 || Math.abs(height - next.height) >= 1
    width = next.width; height = next.height
    if (resized && width > 0 && height > 0 && !manualViewport) {
      fitPending = true
      queueFit()
    }
  })
  observer.observe(element)
  cleanup(() => {
    observer.disconnect()
    if (mode.value !== 'routes' || !routeGroups.value.size) cancelFitFrame()
  })
}, {flush: 'post'})
onBeforeUnmount(cancelFitFrame)
// 缓存页面离开时收回挂在 body 的图，避免遮住切换后的页面。
onDeactivated(() => { expanded.value = false; cancelFitFrame() })
watch(() => props.report, report => {
  if (!report) switchMode('materials', false)
  else if (report.exportable && denseRoutes.value && routeGroups.value.size && !pickedMode.value && !props.gapFocus) switchMode('routes', false)
}, {immediate: true})
watch(() => props.gapFocus, focus => {
  if (focus) void focusGap(focus.itemId)
}, {immediate: true})

async function onNodesInitialized(): Promise<void> {
  if (gap.value !== null) { centerGapNode(); return }
  if (!fitPending) return
  fitPending = false
  const view = shape.value
  if (!await fit()) {
    if (shape.value === view) fitPending = true
    return
  }
  if (mode.value === 'routes' || shape.value !== view || gap.value !== null || getViewport().zoom >= .82) return
  // 大图从交付目标或中心星开始阅读，工具栏仍可随时查看全图。
  const targetIds = props.report?.targets?.map(row => row.itemId) ?? targets.value.map(row => row.item)
  const sinks = materials.value?.nodes.filter(row => row.data.kind === 'target') ?? []
  const primary = targetIds.map(id => sinks.find(row => row.data.itemId === id)).find(Boolean) ?? sinks[0]
  const node = getNodes.value.find(row => row.id === primary?.id) ?? getNodes.value[0]
  if (node) await setCenter(node.position.x + node.dimensions.width / 2, node.position.y + node.dimensions.height / 2, {zoom: .92})
}

function centerGapNode(): void {
  const node = getNodes.value.find(row => row.id === selected.value)
  if (!node?.dimensions.width) return
  fitPending = false
  const zoom = Math.max(.92, getViewport().zoom)
  void setCenter(node.position.x + node.dimensions.width * .5, node.position.y + node.dimensions.height * .5, {zoom})
}

async function focusGap(itemId: number): Promise<void> {
  switchMode('materials', false)
  gap.value = itemId
  const candidates = materials.value?.nodes.filter(row => row.data.itemId === itemId) ?? []
  const node = candidates.find(row => row.data.kind === 'source') ?? candidates[0]
  selected.value = node?.id ?? null
  if (!node) return
  await nextTick()
  centerGapNode()
}
</script>

<template>
  <!-- ~ 物料、运输分别以已知的数据成图，选中关系后把流量放在边或详情，避免满屏文字。 -->
  <Teleport to="body" :disabled="!expanded">
  <section class="graph" :class="{'graph-expanded':expanded}" aria-label="规划关系图" @keydown.esc.stop="expanded && toggleExpanded()">
    <header class="graph-toolbar">
      <div class="graph-modes" aria-label="关系类型">
        <button type="button" :aria-pressed="mode==='materials'" @click="switchMode('materials')"><GitFork :size="14" aria-hidden="true"/> 物料关系</button>
        <button type="button" :aria-pressed="mode==='routes'" :disabled="!isReport" @click="switchMode('routes')"><Orbit :size="14" aria-hidden="true"/> 星际运输</button>
        <button v-if="mode==='materials' && summary!==individual" type="button" :aria-pressed="showBlocks" @click="toggleBlocks"><Box :size="14" aria-hidden="true"/> 逐块查看</button>
      </div>
      <span v-if="mode==='materials' && graph" class="graph-basis">{{graph.selected?'获选方案':'量化候选 · 尚非施工方案'}}</span>
      <span v-if="mode==='routes'" class="graph-basis">{{report?.exportable?'获选运输计划':'当前报告运输明细'}}</span>
      <div v-if="expanded || nodes.length" class="graph-tools" aria-label="图形视图控制">
        <button ref="expandButton" type="button" :title="expanded?'退出全屏':'全屏'" :aria-label="expanded?'退出全屏':'全屏'" @click="toggleExpanded"><Minimize2 v-if="expanded" :size="15"/><Maximize2 v-else :size="15"/></button>
        <template v-if="nodes.length">
          <button type="button" title="适合画布" aria-label="适合画布" @click="fitFromToolbar"><Focus :size="15"/></button>
          <button type="button" title="放大" aria-label="放大" @click="manualZoom(true)"><Plus :size="16"/></button>
          <button type="button" title="缩小" aria-label="缩小" @click="manualZoom(false)"><Minus :size="16"/></button>
        </template>
      </div>
    </header>
    <div v-if="report?.development?.completed" class="relation-info graph-basis">
      同目标施工星球 {{report.development.baselinePlanets}} → {{report.development.finalPlanets}}
    </div>
    <div v-if="mode==='routes' && denseRoutes" class="route-scope">
      <div class="scope-name">
        <strong>{{scopedRoutes?'直接航路':'全网航路'}}</strong>
        <span v-if="scopedRoutes">{{focusGroups.length}} / {{directRouteCount}} 条 · 按运量选取</span>
        <span v-else>{{routeGroups.size}} 条 · {{routePlanets.length}} 颗星</span>
      </div>
      <button type="button" :aria-pressed="!scopedRoutes" @click="changeRouteScope">{{scopedRoutes?'查看全网':'返回焦点'}}</button>
      <div v-if="scopedRoutes && focusDeliveries.length" class="focus-delivery">
        <span>本星净交付</span><span v-for="row in focusDeliveries" :key="row.item">{{itemName(row.item)}} <b>{{delivered(row.rate)}}</b> 件/分</span>
      </div>
    </div>
    <div ref="viewport" class="graph-viewport">
      <VueFlow v-if="nodes.length" :id="flowId" :nodes="nodes" :edges="edges" :min-zoom=".001" :max-zoom="2" :nodes-connectable="false" :zoom-on-double-click="false" :delete-key-code="null"
        @node-drag-start="markManual" @nodes-change="rememberPositions"
        @edge-click="selectEdge" @pane-click="clearSelection" @nodes-initialized="onNodesInitialized" @move="userMoved" @move-end="userMoved">
        <Background pattern-color="#203f4a" :gap="24" :size="1"/>
        <template #edge-reciprocal="edgeProps"><ReciprocalRouteEdge v-bind="edgeProps"/></template>
        <template #node-telemetry="{id,data,selected:nodeSelected}">
          <button type="button" class="graph-node ds-bracket" :class="[data.kind,{nodeSelected, alert:data.alert, dimmed:data.dimmed, 'route-local':mode==='routes' && scopedRoutes, 'route-focal':data.focal}]"
            :style="mode==='routes' && scopedRoutes ? {width:routeNodeWidth+'px'} : undefined" :aria-pressed="nodeSelected" @click.stop="selectNode(id,data.item,data.routeId)">
            <Handle type="target" :position="Position.Left" :connectable="false"/>
            <div class="node-type"><span>{{data.label}}</span><TriangleAlert v-if="data.alert" :size="12" aria-label="存在资源缺口"/></div>
            <div class="node-title"><ItemIcon v-if="data.item" :name="data.title" :size="21"/><Orbit v-else-if="!data.shortTitle" :size="17" aria-hidden="true"/><strong :title="data.title">{{data.shortTitle ?? data.title}}</strong></div>
            <span v-if="data.rate!==undefined" class="node-rate">{{formatFlow(data.net, data.rate)}} <small>件/分</small></span>
            <span v-if="data.flow" class="node-flow">
              <span>{{itemName(data.flow.itemId)}}</span><small v-if="data.extra">另 {{data.extra}} 项</small>
              <b>{{demand(data.flow.ratePerMinute)}}</b><small>件/分</small>
            </span>
            <span v-else-if="data.focal && !directRouteCount" class="no-local-route">本星无跨星航路</span>
            <Handle type="source" :position="Position.Right" :connectable="false"/>
          </button>
        </template>
      </VueFlow>
      <div v-else class="graph-empty">
        <GitFork :size="34" :stroke-width="1" aria-hidden="true"/>
        <strong>{{mode==='routes'?'没有可展示的运输站点':taskId?'等待物料关系':'从净交付目标出发'}}</strong>
        <p>{{mode==='routes'?'当前报告中没有可连接的星球。':materials?.notice || (taskId?'求解得到物料平衡后，原料、制造与交付会在此连起来。':'选定存档与目标并生成后，这里会显示实际求解的供需关系。')}}</p>
        <div v-if="targets.length && mode==='materials'" class="target-chips"><span v-for="target in targets" :key="target.key"><ItemIcon :name="itemName(target.item!)" :size="15"/>{{itemName(target.item!)}} <b>{{enteredRate(target.rate!)}}/分</b></span></div>
      </div>
    </div>
    <div v-if="mode==='materials' && gaps.length" class="graph-gaps" aria-label="图中资源缺口">
      <span><TriangleAlert :size="14" aria-hidden="true"/> 资源缺口</span>
      <button v-for="row in gaps" :key="row.itemId" type="button" :aria-pressed="row.itemId===gap" @click="focusGap(row.itemId)">{{itemName(row.itemId)}}</button>
    </div>
    <section v-if="mode==='materials' && (activeMaterial || gapData)" class="relation-info" aria-label="物料关系详情">
      <p v-if="gapData">
        <strong>{{itemName(gapData.itemId)}} · {{gapData.pendingPlanets || gapData.unknownPlanets ? '已查矿源每分钟差' : '每分钟至少缺'}} {{demand(gapData.shortfallPerMinute ?? Math.max(0, gapData.requiredPerMinute - gapData.availablePerMinute))}} 件</strong>
        <span>需求 {{demand(gapData.requiredPerMinute)}} 件/分 · 已查采速上限 {{number(gapData.availablePerMinute)}} 件/分<span v-if="gapData.pendingPlanets || gapData.unknownPlanets"> · {{gapData.pendingPlanets}} 颗待精算 · {{gapData.unknownPlanets}} 颗尚无法确认</span></span>
      </p>
      <template v-if="activeMaterial && activeMetric">
        <p><strong>{{activeMaterial.data.title}} · {{activeMetric.label}}</strong><span>物料流量 {{formatFlow(activeMetric.net, activeMetric.rate)}} 件/分<template v-if="activeMaterial.data.group"> · {{demand(activeMaterial.data.group.machines)}} 台 {{itemName(activeMaterial.data.group.machineId)}}</template><template v-else-if="activeMaterial.data.production"> · {{demand(activeMaterial.data.production.machineCount)}} 台 {{itemName(activeMaterial.data.production.machineId)}}</template></span></p>
        <p v-if="activeMaterial.data.inputs.length"><strong>{{activeMetric.net?'净流入':'消耗'}}</strong><span>{{activeMaterial.data.inputs.map(row=>`${row.name} ${formatFlow(activeMetric?.net, row.rate)}`).join(' · ')}} /分</span></p>
        <p v-if="activeMaterial.data.outputs.length"><strong>{{activeMaterial.data.kind === 'source' ? '下游需要' : '计划供给'}}</strong><span>{{activeMaterial.data.outputs.map(row=>`${row.name} ${demand(row.rate)}`).join(' · ')}} /分</span></p>
        <button v-for="location in targetLocations" :key="location.id" type="button" class="relation-locate" @click="emit('locate',location.id)"><ArrowDownToLine :size="13" aria-hidden="true"/> {{isReport?'交付星球':'指定交付星球'}} · {{siteName(location.id)}} · {{isReport?delivered(location.rate):enteredRate(location.rate)}} 件/分</button>
      </template>
    </section>
    <section v-if="mode==='routes' && (selectedPlanetId !== undefined || relevantRoutes.length || !routeGroups.size)" class="relation-info" aria-label="运输关系详情">
      <div v-if="selectedPlanetId !== undefined" class="route-detail-actions">
        <button type="button" class="relation-locate" @click="emit('locate',selectedPlanetId)"><Crosshair :size="13" aria-hidden="true"/> {{siteName(selectedPlanetId)}}</button>
        <button v-if="denseRoutes && selectedPlanetId!==focusPlanet" type="button" class="relation-locate" @click="focusSite(selectedPlanetId)"><Focus :size="13" aria-hidden="true"/> 聚焦此星</button>
      </div>
      <p v-if="!routeGroups.size"><span>报告没有跨星运输路线。</span></p>
      <div v-for="[id,row] in relevantRoutes" :key="id" class="route-info">
        <div><button type="button" class="relation-locate" @click="emit('locate',row.from)">{{siteName(row.from)}}</button><ArrowRight :size="13" aria-label="运输至"/><button type="button" class="relation-locate" @click="emit('locate',row.to)">{{siteName(row.to)}}</button></div>
        <span v-for="(route,i) in row.routes" :key="i">{{itemName(route.itemId)}} {{demand(route.ratePerMinute)}} 件/分</span>
      </div>
    </section>
  </section>
  </Teleport>
</template>

<style scoped lang="scss">
.graph{min-width:0;min-height:0;display:flex;flex-direction:column}
.graph-expanded{position:fixed;inset:0;z-index:2000;background:var(--ds-bg-panel);
  --telemetry-panel:var(--ds-bg-panel);--telemetry-line:var(--ds-border-default);--telemetry-text:var(--ds-text-primary);
  --telemetry-muted:var(--ds-text-secondary);--telemetry-accent:var(--ds-brand);--telemetry-highlight:var(--ds-hover-bg);--telemetry-alert:var(--ds-warning)}
.graph-toolbar{min-height:43px;display:flex;align-items:center;flex-wrap:wrap;gap:4px 10px;padding:5px 12px;border-bottom:1px solid var(--telemetry-line);flex:none}
.graph-modes{display:flex;gap:7px;align-items:center;flex-wrap:wrap}
button{font:inherit}
.graph-modes button,.graph-gaps button{display:inline-flex;align-items:center;gap:5px;border-radius:2px;padding:4px 7px;font-size:11px;color:var(--telemetry-muted)}
.graph-modes button:disabled{opacity:.45}
.graph-modes button[aria-pressed=true],.graph-modes button:hover:not(:disabled){background:var(--telemetry-highlight);color:var(--telemetry-text)}
.graph-basis{font-size:10px;white-space:nowrap;color:var(--telemetry-muted)}
.route-scope{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:center;gap:4px 10px;padding:6px 12px;border-top:1px solid var(--telemetry-line);background:var(--telemetry-panel);color:var(--telemetry-text);font-size:11px;flex:none}
.scope-name,.focus-delivery,.route-detail-actions{display:flex;align-items:baseline;gap:4px 10px;flex-wrap:wrap}
.scope-name span,.focus-delivery>span:first-child{color:var(--telemetry-muted)}
.route-scope button{padding:3px 7px;color:var(--telemetry-accent);border:1px solid var(--telemetry-line);border-radius:3px;white-space:nowrap}
.route-scope button:hover,.route-scope button:focus-visible{background:var(--telemetry-highlight)}
.focus-delivery{grid-column:1/-1}.focus-delivery b{font-family:var(--ds-font-display);font-variant-numeric:tabular-nums}
.graph-viewport{min-height:260px;flex:1;position:relative;isolation:isolate;background:radial-gradient(ellipse at 42% 45%,#10303e 0%,#081923 52%,#07151e 84%);overflow:hidden;--vue-flow-edge-text-bg:#091822}
.graph-viewport :deep(.vue-flow){position:absolute;inset:0}
.graph-empty{height:100%;min-height:260px;display:grid;place-content:center;justify-items:center;gap:9px;padding:20px;text-align:center;color:#dcecf3}
.graph-empty>svg{color:#84e5e4}.graph-empty p{font-size:12px;color:#a2bfcc;max-width:290px}
.target-chips{display:flex;gap:5px;justify-content:center;flex-wrap:wrap}.target-chips span{display:inline-flex;align-items:center;gap:5px;border:1px solid #224b5a;background:#102935;padding:3px 6px;font-size:10px;color:#c8dbe6}.target-chips b{color:#84e5e4;font-weight:500}
.graph-tools{display:flex;margin-left:auto;flex:none;border:1px solid var(--telemetry-line);border-radius:3px;color:var(--telemetry-muted)}
.graph-tools button{display:grid;place-content:center;width:25px;height:24px}.graph-tools button:hover,.graph-tools button:focus-visible{color:var(--telemetry-accent);background:var(--telemetry-highlight)}
.graph-node{position:relative;display:grid;gap:3px;justify-items:start;width:192px;min-height:68px;padding:6px 9px;border:1px solid #2d5164;background:#102534;color:#dbedf5;text-align:left;--bracket-size:7px;box-shadow:0 3px 14px #030b11aa}
.graph-node.target{border-color:#4b8f87;background:#10333b}.graph-node.leftover{border-style:dashed}.graph-node.planet{min-height:55px}
.graph-node{cursor:grab}.graph-node:active{cursor:grabbing}
.graph-node.route-local{min-height:68px;gap:2px;padding:5px 7px}
.graph-node.route-focal{border-color:#72bfb7;background:#12343d}
.graph-node.route-local .node-title strong{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;white-space:normal;overflow-wrap:anywhere;line-height:1.25;font-size:12px}
.node-flow{display:grid;grid-template-columns:minmax(0,auto) auto;justify-content:start;align-items:baseline;column-gap:5px;font-size:11px;color:#dbeef4;line-height:1.2}
.node-flow>span{overflow-wrap:anywhere}
.node-flow b{font:12px var(--ds-font-display);font-variant-numeric:tabular-nums;color:#9ceee4}
.node-flow small,.no-local-route{font-size:10px;color:#a9c5d4}
.graph-node.nodeSelected,.graph-node:hover,.graph-node:focus-visible{border-color:#a3f7ed;color:#fff;outline:0;background:#153b49;box-shadow:0 0 16px #5de7e554}.graph-node.dimmed{opacity:.45}
.graph-node.alert{border-color:#c88745}.graph-node.alert .node-type{color:#f4be7a}
.graph-node :deep(.vue-flow__handle){width:5px;height:5px;background:#86d8de;border:0;pointer-events:none}
.node-type{color:#a9c5d4;display:flex;align-items:center;justify-content:space-between;width:100%;font-size:10px}.node-title{display:flex;align-items:center;gap:6px;min-width:0;width:100%}.node-title strong{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;font-size:13px}.node-title svg{flex:none}
.node-rate{font:12px var(--ds-font-display);color:#8de8e0}.node-rate small{font:10px var(--ds-font-ui);color:#abc6d5;margin-left:2px}
.graph-gaps,.relation-info{padding:7px 12px;background:var(--telemetry-panel);border-top:1px solid var(--telemetry-line);color:var(--telemetry-text)}
.graph-gaps{display:flex;align-items:center;gap:5px;flex-wrap:wrap}.graph-gaps>span{display:flex;align-items:center;gap:5px;font-size:11px;color:var(--telemetry-alert)}.graph-gaps button{color:var(--telemetry-alert);border:1px solid var(--telemetry-line)}.graph-gaps button[aria-pressed=true],.graph-gaps button:hover{background:var(--telemetry-highlight)}
.relation-info{max-height:134px;overflow:auto;display:grid;justify-items:start;gap:5px;font-size:11px}.relation-info p{display:grid;gap:2px}.relation-info p span,.route-info span{color:var(--telemetry-muted)}
.relation-locate{display:inline-flex;align-items:center;gap:5px;color:var(--telemetry-accent);text-align:left}.relation-locate:hover{text-decoration:underline}.route-info{display:flex;gap:5px 10px;flex-wrap:wrap;align-items:center}.route-info div{display:inline-flex;align-items:center;gap:5px}
@container (max-width:520px){.graph-toolbar{padding-inline:8px}.graph-toolbar>.graph-basis{order:1;flex-basis:100%}.graph-viewport{min-height:220px}}
</style>
