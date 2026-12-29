// =============== 工厂工作流快照 ===============
// 说明：还原大图中复用的静态节点定义。使用同一任务的模板、路径与顺序，不用当前配置补全历史任务。
// 边界：仅读取查询结果，错误引用必须明确失败。前端不运行工作流工具，不持有后端实体。
import {workflowjournal} from '../../../../wailsjs/go/models'
import {DescribeWorkflow, GetWorkflowTask} from '../../../../wailsjs/go/factory/Service'

/** 将有界图展开为原节点契约。旧图按原格式返回。每一条路径都保留原来的父节点和完整子节点列表。 */
export function expandFactoryWorkflowGraph(graph: workflowjournal.PlanDescription): workflowjournal.PlanDescription {
  const refs = graph.templateIndices
  const templates = graph.templates
  if (!templates && !refs) return graph
  if (!templates?.length || !refs || refs.length !== graph.nodes.length) throw new Error('工作流节点与共享定义不完整')
  const nodes = graph.nodes.map((row, i) => {
    const index = refs[i]
    const shared = index !== undefined && Number.isInteger(index) ? templates[index] : undefined
    if (!shared || shared.id !== row.id || !row.path || shared.path || shared.parentPath || shared.children?.length)
      throw new Error('工作流节点引用无效')
    // 不能用展开运算符覆盖模板。Wails 构造函数会为实例上未提供的静态字段写入 undefined。
    return new workflowjournal.NodeDescription({
      ...shared, path: row.path, parentPath: row.parentPath, children: row.children?.slice(),
    })
  })
  return new workflowjournal.PlanDescription({...graph, nodes, templates: undefined, templateIndices: undefined})
}

/** 查询当前生成器的配置，只读展示，不代替已运行任务的图。 */
export async function describeFactoryWorkflow() {
  const current = await DescribeWorkflow()
  if (current.graph) current.graph = expandFactoryWorkflowGraph(current.graph)
  return current
}

/** 查询指定任务的实际快照。保留失效、未绑定或超过预算的诊断信息。 */
export async function getFactoryWorkflowTask(taskId: string) {
  const snapshot = await GetWorkflowTask(taskId)
  if (snapshot.graph) snapshot.graph = expandFactoryWorkflowGraph(snapshot.graph)
  return snapshot
}
