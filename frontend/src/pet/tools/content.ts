import { h, render, type VNode } from 'vue'
import { tools, type ToolId } from '../catalog'
import ToolTip from './tool-tip.vue'
import BrainCard from './brain-card.vue'
import MonitorCard from './monitor-card.vue'
import NotesCard from './notes-card.vue'
import {focusCard} from '../overlay/surface'
import './live-card.css'

// =============== 内置工具正文 ===============
// 说明：实时卡片与简明提示统一按稳定标识挂载，离开时销毁正文和旧会话数据。
type Card = () => VNode

function tip(lead: string, detail: string): Card {
  return () => h(ToolTip, { lead, detail })
}

const cards: Record<ToolId, Card> = {
  calculator: tip('先定每分钟的目标产量。', '比较两套方案时，记得把原料消耗和成品产量换成同一个时间单位。'),
  encyclopedia: tip('查配方也可以从原料入手。', '先看手上的材料能做成哪些零件，再从中挑出下一条产线的目标。'),
  blueprint: tip('先对齐进出料口。', '铺设蓝图时，记得检查传送带的方向，在产线末端留出几格空地，方便以后再接一组制造台。'),
  brain: () => h(BrainCard),
  monitor: () => h(MonitorCard),
  notes: () => h(NotesCard),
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
      focusCard(id ?? '')
      render(id ? cards[id]() : null, element)
    },
    destroy() {
      if (destroyed) return
      destroyed = true
      render(null, element)
    },
  }
}
