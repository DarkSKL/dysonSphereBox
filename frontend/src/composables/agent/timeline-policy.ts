import type {TimelineBlock} from './chat-message-model'

// =============== 时间轴显示策略 ===============
// 只处理视图副本。正文、通知和异常始终中断精简分组。
interface Section {
  id: string
  summary: boolean
  blocks: TimelineBlock[]
}

export function timelineSections(blocks: TimelineBlock[], detail: number): Section[] {
  const sections: Section[] = []
  for (const original of blocks) {
    let block = original
    if (detail === 1) {
      if (block.kind === 'tools') {
        const steps = block.steps.filter(step => step.isError || !['done', 'canceled'].includes(step.status))
        if (!steps.length) continue
        block = {...block, steps}
      }
      if (block.kind === 'notice' && !block.event.isError && block.event.status === 'done') continue
    }
    const previous = sections.at(-1)
    const last = previous?.blocks.at(-1)
    if (detail === 3 && last?.kind === 'tools' && block.kind === 'tools') {
      last.steps.push(...block.steps)
      continue
    }
    const summary = detail === 2 && block.kind === 'tools'
      && block.steps.every(step => !step.isError && step.status === 'done')
    if (summary && previous?.summary) previous.blocks.push(block)
    else sections.push({id: block.id, summary, blocks: [
      block.kind === 'tools' ? {...block, steps: [...block.steps]} : block,
    ]})
  }
  return sections
}
