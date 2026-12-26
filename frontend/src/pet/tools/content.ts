import { h, render, type VNode } from 'vue'
import { tools, type ToolId } from '../catalog'
import ToolTip from './tool-tip.vue'

// =============== 内置工具正文 ===============
// 说明：按稳定标识注册占位正文。接入独立 .vue 卡片时，只需将对应项换成返回该组件的渲染函数。
type Card = () => VNode

function tip(lead: string, detail: string): Card {
  return () => h(ToolTip, { lead, detail })
}

const cards: Record<ToolId, Card> = {
  calculator: tip('先定每分钟的目标产量。', '比较两套方案时，记得把原料消耗和成品产量换成同一个时间单位。'),
  encyclopedia: tip('查配方也可以从原料入手。', '先看手上的材料能做成哪些零件，再从中挑出下一条产线的目标。'),
  blueprint: tip('先对齐进出料口。', '铺设蓝图时，记得检查传送带的方向，在产线末端留出几格空地，方便以后再接一组制造台。'),
  brain: tip('哪一段传送带堆满了材料？', '沿着传送带往下游看，找到第一台停工的设备，再检查它的进出料口。'),
  monitor: tip('产量下降时先检查供电。', '如果供电正常，再顺着传送带往上游找，看看从哪一台设备开始缺料。'),
  notes: tip('离开前记下待办事项。', '哪条传送带还没接好，下次要带回哪些建筑，都可以记在一起。'),
}

// =============== 外壳生命周期 ===============
// 说明：Vue 只管理正文，收起或销毁时卸载卡片。拖动、翻转和缩放由外壳处理。
interface ToolContent {
  show(index: number | null): void
  destroy(): void
}

export function mountToolContent(element: HTMLElement): ToolContent {
  let destroyed = false
  return {
    show(index) {
      if (destroyed) return
      const id = index === null ? undefined : tools[index]?.[2]
      render(id ? cards[id]() : null, element)
    },
    destroy() {
      if (destroyed) return
      destroyed = true
      render(null, element)
    },
  }
}
