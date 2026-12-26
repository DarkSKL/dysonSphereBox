import {Orbit, Boxes, FileWarning} from '@lucide/vue'

// =============== 主控快捷提问 ===============
// 说明：只预填问题，具体工具由助手按权限选择。
export const examples = {
  catalog: {
    label: '图鉴查询',
    icon: Orbit,
    question: '太阳帆有什么用？',
  },
  recipe: {
    label: '配方查询',
    icon: Boxes,
    question: '电磁矩阵怎么做？',
  },
  blueprint: {
    label: '蓝图查询',
    icon: FileWarning,
    question: '列出我的本地蓝图',
  },
} as const

export type ExampleKey = keyof typeof examples
