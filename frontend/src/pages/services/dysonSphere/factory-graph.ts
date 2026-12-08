import type {quant} from '../../../../wailsjs/go/models'

// =============== 规范物料图展示 ===============
// 说明：只把后端守恒流图映射为画板节点、端口和坐标，不再根据产线供需另行猜测连接。
// 边界：节点拖动仅影响展示；缺少规范图的旧快照必须重新量化，由后端重建流边。

export type FlowNodeKind = 'source' | 'production' | 'target' | 'leftover'
export interface FlowPort {id: string; itemId: number; name: string; rate: number}
export interface FlowNodeData {
  kind: FlowNodeKind
  itemId: number
  title: string
  expectedRate: number
  related?: boolean
  dimmed?: boolean
  inputs: FlowPort[]
  outputs: FlowPort[]
  productionIndex?: number
  production?: quant.Production
  capacity?: quant.ProductionCapacity
  group?: {blocks: number; machines: number; machineId: number}
  externalSource?: boolean
}
export interface FlowLayoutNode {id: string; position: {x: number; y: number}; data: FlowNodeData}
export interface FlowLayoutEdge {id: string; source: string; target: string; sourceHandle: string; targetHandle: string; itemId: number; name: string; rate: number; cycle: boolean}
export interface FlowLayout {nodes: FlowLayoutNode[]; edges: FlowLayoutEdge[]; notice: string}

// relatedFlowElements 职责：返回所选节点的有向上游和下游闭包；使用：画布关联高亮；边界：不把下游节点的其它独立上游支路纳入。
export const relatedFlowElements = (edges: FlowLayoutEdge[], selectedNode: string | null): {edgeIds: Set<string>; nodeIds: Set<string>} | null => {
  if (!selectedNode) return null
  const edgeIds = new Set<string>()
  const nodeIds = new Set<string>([selectedNode])
  const incoming = new Map<string, FlowLayoutEdge[]>()
  const outgoing = new Map<string, FlowLayoutEdge[]>()
  const addConnection = (map: Map<string, FlowLayoutEdge[]>, key: string, edge: FlowLayoutEdge): void => {
    const connections = map.get(key)
    if (connections) connections.push(edge)
    else map.set(key, [edge])
  }
  for (const edge of edges) {
    addConnection(incoming, edge.target, edge)
    addConnection(outgoing, edge.source, edge)
  }
  for (const direction of ['upstream', 'downstream'] as const) {
    const visited = new Set<string>([selectedNode])
    const queue = [selectedNode]
    while (queue.length) {
      const node = queue.shift()!
      const connections = direction === 'upstream' ? incoming.get(node) : outgoing.get(node)
      for (const edge of connections ?? []) {
        edgeIds.add(edge.id)
        const next = direction === 'upstream' ? edge.source : edge.target
        if (visited.has(next)) continue
        visited.add(next)
        nodeIds.add(next)
        queue.push(next)
      }
    }
  }
  return {edgeIds, nodeIds}
}

const COLUMN_GAP = 300
const ROW_GAP = 28
const PORT_HEIGHT = 22
const NODE_BASE = {source: 70, production: 195, target: 110, leftover: 70}

export const portId = (side: 'in' | 'out', itemId: number): string => `${side}-${itemId}`
const estimateHeight = (node: FlowLayoutNode): number => NODE_BASE[node.data.kind] + Math.max(node.data.inputs.length, node.data.outputs.length, 1) * PORT_HEIGHT

/** 职责：仅接收完整的配置满负荷数据；使用：节点映射；边界：不替旧快照推算缺失值，不把未提供显示成零产能。 */
function configuredCapacity(production: quant.Production | undefined): quant.ProductionCapacity | undefined {
  const capacity = production?.capacity
  if (capacity?.basis !== 'configured-full-load') return undefined
  const rates = [capacity.outputPerMinute, capacity.outputPerMachinePerMinute, capacity.cyclesPerMinute]
  const totals = [capacity.utilization, capacity.powerMw]
  return rates.every(value => Number.isFinite(value) && value > 0)
    && totals.every(value => Number.isFinite(value) && value >= 0) ? capacity : undefined
}

/**
 * buildFlowGraph 展示后端的唯一规范物料图。
 * 逻辑流：1. 读取稳定节点与精确流边 => 2. 汇总边速率作为端口标签 => 3. 按 SCC 排布。
 * measure 只修正节点视觉高度，不参与后端路线、流量分配或蓝图坐标计算。
 * align 控制从来源还是产出端阅读，工厂工作台保留后端的来源层级。
 */
export function buildFlowGraph(plan: Pick<quant.Result, 'flowGraph' | 'productions'>, itemName: (id: number) => string, measure?: (id: string) => number | undefined, align: 'sources' | 'outputs' = 'sources'): FlowLayout {
  const graph = plan.flowGraph
  if (!graph) return {nodes: [], edges: [], notice: '此方案没有规范物流图，请重新计算；前端不会推测供需连接。'}

  const nodeIds = new Set(graph.nodes.map(node => node.id))
  const edgeIds = new Set(graph.edges.map(edge => edge.edgeId))
  if (nodeIds.size !== graph.nodes.length || edgeIds.size !== graph.edges.length || graph.nodes.some(node => node.kind === 'production' && !plan.productions[node.productionIndex]) || graph.edges.some(edge => !nodeIds.has(edge.sourceNodeId) || !nodeIds.has(edge.targetNodeId) || !Number.isFinite(edge.ratePerMinute) || edge.ratePerMinute <= 0)) {
    return {nodes: [], edges: [], notice: '规范物流图不完整或含无效流量，请重新计算；未显示推测连线。'}
  }
  const cyclicComponents = new Set((graph.components ?? []).filter(component => component.cyclic).map(component => component.id))
  const componentOf = new Map(graph.nodes.map(node => [node.id, node.componentId]))
  const edges: FlowLayoutEdge[] = graph.edges.map(edge => ({
    id: edge.edgeId,
    source: edge.sourceNodeId,
    target: edge.targetNodeId,
    sourceHandle: portId('out', edge.itemId),
    targetHandle: portId('in', edge.itemId),
    itemId: edge.itemId,
    name: itemName(edge.itemId),
    rate: edge.ratePerMinute,
    cycle: componentOf.get(edge.sourceNodeId) === componentOf.get(edge.targetNodeId) && cyclicComponents.has(componentOf.get(edge.sourceNodeId) ?? ''),
  }))

  const ports = new Map<string, {inputs: Map<number, number>; outputs: Map<number, number>}>()
  for (const node of graph.nodes) ports.set(node.id, {inputs: new Map(), outputs: new Map()})
  // 上面的完整性检查保证所有边端点都有端口容器，断言不用于接受缺失节点。
  for (const edge of edges) {
    const inputs = ports.get(edge.target)!.inputs
    const outputs = ports.get(edge.source)!.outputs
    inputs.set(edge.itemId, (inputs.get(edge.itemId) ?? 0) + edge.rate)
    outputs.set(edge.itemId, (outputs.get(edge.itemId) ?? 0) + edge.rate)
  }
  const toPorts = (rates: Map<number, number>, side: 'in' | 'out'): FlowPort[] => [...rates.entries()].sort(([a], [b]) => a - b).map(([itemId, rate]) => ({id: portId(side, itemId), itemId, name: itemName(itemId), rate}))
  const nodes: FlowLayoutNode[] = graph.nodes.map(node => {
    const production = node.kind === 'production' ? plan.productions[node.productionIndex] : undefined
    const nodePorts = ports.get(node.id)!
    const inputs = toPorts(nodePorts.inputs, 'in')
    const outputs = toPorts(nodePorts.outputs, 'out')
    const kind: FlowNodeKind = node.kind === 'production' ? 'production' : node.kind === 'target-sink' ? 'target' : node.kind === 'leftover-sink' ? 'leftover' : 'source'
    return {id: node.id, position: {x: 0, y: 0}, data: {
      kind,
      itemId: node.itemId,
      title: itemName(node.itemId),
      expectedRate: production?.outputCount ?? (kind === 'source' ? outputs : inputs).reduce((sum, port) => sum + port.rate, 0),
      inputs,
      outputs,
      productionIndex: production ? node.productionIndex : undefined,
      production,
      // 容量是单产线在配置条件下的理论值，不向目标或外部来源节点推算吞吐。
      capacity: configuredCapacity(production),
      externalSource: node.kind === 'external-source',
    }}
  })

  const levels = align === 'outputs' && graph.components?.length
    ? outputAlignedLevels(graph, componentOf)
    : new Map(graph.nodes.map(node => [node.id, node.level]))
  layout(nodes, edges, levels, node => measure?.(node.id) ?? estimateHeight(node))
  return {nodes, edges, notice: ''}
}

// =============== 跨星工序总览 ===============
// 说明：按同一层级、配方、设备与增产设置折叠制造块，沿原始边汇总每种物料；详细画布与施工数据共用原图。
export function groupProductionBlocks(flow: FlowLayout): FlowLayout {
  const groups = new Map<string, FlowLayoutNode[]>()
  const alias = new Map<string, string>()
  for (const node of flow.nodes) {
    const p = node.data.production
    const id = p ? ['process', node.position.x, node.data.itemId, p.recipeId, p.machineId, p.machineType, p.machineLv,
      p.proliferatorMode, p.productionMode, p.increaseLv, p.increasePoints].join(':') : node.id
    alias.set(node.id, id)
    const group = groups.get(id)
    if (group) group.push(node)
    else groups.set(id, [node])
  }
  if (groups.size === flow.nodes.length) return flow

  const mergePorts = (group: FlowLayoutNode[], side: 'inputs' | 'outputs'): FlowPort[] => {
    const totals = new Map<number, FlowPort>()
    for (const node of group) for (const port of node.data[side]) {
      const current = totals.get(port.itemId)
      if (current) current.rate += port.rate
      else totals.set(port.itemId, {...port})
    }
    return [...totals.values()].sort((a,b) => a.itemId - b.itemId)
  }
  const nodes: FlowLayoutNode[] = []
  const levels = new Map<string, number>()
  for (const [id, group] of groups) {
    const first = group[0]!
    let data = first.data
    if (group.length > 1 && data.production) {
      data = {...data, production: undefined, productionIndex: undefined, capacity: undefined,
        inputs: mergePorts(group, 'inputs'), outputs: mergePorts(group, 'outputs'),
        expectedRate: group.reduce((sum, n) => sum + n.data.expectedRate, 0),
        group: {blocks: group.length, machines: group.reduce((sum, n) => sum + n.data.production!.machineCount, 0), machineId: data.production.machineId}}
    }
    levels.set(id, first.position.x / COLUMN_GAP)
    nodes.push({id, data, position: {x: 0, y: 0}})
  }
  const links = new Map<string, FlowLayoutEdge>()
  for (const original of flow.edges) {
    const source = alias.get(original.source)!, target = alias.get(original.target)!
    const id = `${source}>${target}:${original.itemId}:${Number(original.cycle)}`
    const prior = links.get(id)
    if (prior) prior.rate += original.rate
    else links.set(id, {...original, id, source, target})
  }
  const edges = [...links.values()]
  layout(nodes, edges, levels, () => 72)
  return {nodes, edges, notice: flow.notice}
}

// =============== 画板分层 ===============
// 说明：复用后端 SCC 拓扑；列内按已知上游的流量重心排序，减少视觉交叉。
// 边界：循环边完整保留并用虚线标识，不以 DFS 回边删除真实依赖，不把坐标回传为生成输入。

/** 跨星总览从产出端反推最晚列位。通往多个工序的物料以最靠左的下游为准，避免回头。 */
function outputAlignedLevels(graph: quant.FlowGraph, componentOf: ReadonlyMap<string, string>): Map<string, number> {
  const parents = new Map<string, Set<string>>()
  for (const edge of graph.edges) {
    const from = componentOf.get(edge.sourceNodeId)!, to = componentOf.get(edge.targetNodeId)!
    if (from === to) continue
    const incoming = parents.get(to)
    if (incoming) incoming.add(from)
    else parents.set(to, new Set([from]))
  }
  const rightmost = graph.components.reduce((max, component) => Math.max(max, component.level), 0)
  const columns = new Map<string, number>()
  for (const {id} of graph.components.slice().reverse()) {
    const column = columns.get(id) ?? rightmost
    columns.set(id, column)
    for (const parent of parents.get(id) ?? []) {
      columns.set(parent, Math.min(columns.get(parent) ?? rightmost, column - 1))
    }
  }
  return new Map(graph.nodes.map(node => [node.id, columns.get(node.componentId) ?? node.level]))
}

function layout(nodes: FlowLayoutNode[], edges: FlowLayoutEdge[], levels: Map<string, number>, nodeHeight: (node: FlowLayoutNode) => number): void {
  const columns = new Map<number, FlowLayoutNode[]>()
  for (const node of nodes) {
    const column = levels.get(node.id) ?? 0
    const entries = columns.get(column)
    if (entries) entries.push(node)
    else columns.set(column, [node])
  }
  const incoming = new Map<string, FlowLayoutEdge[]>()
  for (const edge of edges) if (!edge.cycle) {
    const entries = incoming.get(edge.target)
    if (entries) entries.push(edge)
    else incoming.set(edge.target, [edge])
  }
  const centerY = new Map<string, number>()
  for (const column of [...columns.keys()].sort((a, b) => a - b)) {
    const list = columns.get(column) ?? []
    const weight = (node: FlowLayoutNode, order: number): number => {
      const parents = (incoming.get(node.id) ?? []).filter(edge => centerY.has(edge.source))
      const total = parents.reduce((sum, edge) => sum + edge.rate, 0)
      return total > 0 ? parents.reduce((sum, edge) => sum + centerY.get(edge.source)! * edge.rate, 0) / total : order * 1000
    }
    const sorted = list.map((node, order) => ({node, key: weight(node, order), order})).sort((a, b) => a.key - b.key || a.order - b.order).map(entry => entry.node)
    let y = 0
    for (const node of sorted) {
      const height = nodeHeight(node)
      node.position = {x: column * COLUMN_GAP, y}
      centerY.set(node.id, y + height / 2)
      y += height + ROW_GAP
    }
    const offset = y / 2
    for (const node of sorted) {
      node.position.y -= offset
      centerY.set(node.id, (centerY.get(node.id) ?? 0) - offset)
    }
  }
}
