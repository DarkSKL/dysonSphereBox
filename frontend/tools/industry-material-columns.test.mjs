import assert from 'node:assert/strict'
import {test} from 'node:test'
import {buildFlowGraph, groupProductionBlocks} from '../src/pages/services/dysonSphere/factory-graph.ts'

test('跨星物料图对齐同一工序的原料，并保留共用原料和回流', () => {
  const nodes = [
    ['ore', 0, 1001, 'raw-source'],
    ['feed', 1, 1101],
    ['blue-a', 2, 6001],
    ['blue-b', 2, 6001],
    ['cycle-a', 2, 1120, 'production', 'cycle'],
    ['cycle-b', 2, 1114, 'production', 'cycle'],
    ['red', 3, 6002],
    ['white', 4, 6006],
    ['delivery', 5, 6006, 'target-sink'],
  ].map(([id, level, itemId, kind = 'production', componentId = id], productionIndex) =>
    ({id, level, itemId, kind, componentId, productionIndex}))
  const components = [...new Map(nodes.map(node => [node.componentId,
    {id: node.componentId, level: node.level, cyclic: node.componentId === 'cycle'}])).values()]
  const edges = [
    ['ore', 'feed'], ['feed', 'blue-a'], ['feed', 'blue-b'], ['feed', 'cycle-a'],
    ['cycle-a', 'cycle-b'], ['cycle-b', 'cycle-a'], ['cycle-b', 'red'],
    ['blue-a', 'white'], ['blue-b', 'white'], ['red', 'white'], ['white', 'delivery'],
  ].map(([sourceNodeId, targetNodeId]) => ({
    edgeId: `${sourceNodeId}>${targetNodeId}`, sourceNodeId, targetNodeId,
    itemId: nodes.find(node => node.id === sourceNodeId).itemId, ratePerMinute: 1,
  }))
  const plan = {flowGraph: {nodes, edges, components},
    productions: nodes.map(({itemId}) => ({recipeId: itemId, machineId: 2901, machineCount: 1, outputCount: 1}))}
  const factory = buildFlowGraph(plan, String, () => 72)
  assert.notEqual(factory.nodes.find(node => node.id === 'blue-a').position.x, factory.nodes.find(node => node.id === 'red').position.x)

  const detailed = buildFlowGraph(plan, String, () => 72, 'outputs')
  const summary = groupProductionBlocks(detailed)
  assert.equal(summary.nodes.find(node => node.data.itemId === 6001).data.group.blocks, 2)
  for (const flow of [detailed, summary]) {
    assert.equal(new Set(flow.nodes.filter(node => [6001, 6002].includes(node.data.itemId)).map(node => node.position.x)).size, 1)
    assert.equal(flow.edges.reduce((sum, edge) => sum + edge.rate, 0), edges.length)
    assert.equal(flow.edges.filter(edge => edge.cycle).length, 2)
    const columns = new Map(flow.nodes.map(node => [node.id, node.position.x]))
    for (const edge of flow.edges) {
      if (edge.cycle) assert.equal(columns.get(edge.source), columns.get(edge.target))
      else assert.ok(columns.get(edge.source) < columns.get(edge.target), edge.id)
    }
  }
})
