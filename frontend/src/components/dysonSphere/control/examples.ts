import {Orbit, Boxes, FileWarning} from '@lucide/vue'

// =============== 主控演示脚本 ===============
// 说明：固定片段只用于预览对话和工具动画，不检索图鉴、不解析输入、不发送请求。
export const examples = {
  catalog: {
    label: '图鉴查询',
    icon: Orbit,
    question: '太阳帆有什么用？',
    reply: '太阳帆能收集恒星能量。把它们发射到恒星轨道上，就能组成戴森云。',
  },
  recipe: {
    label: '配方查询',
    icon: Boxes,
    question: '电磁矩阵怎么做？',
    reply: '把磁线圈和电路板送进矩阵研究站，就能生产电磁矩阵。',
  },
  failure: {
    label: '蓝图解析（失败演示）',
    icon: FileWarning,
    question: '检查一段不完整的蓝图代码',
    reply: '这段示例代码缺少蓝图结尾，无法解析。请重新复制完整的蓝图代码。',
  },
} as const

export type ExampleKey = keyof typeof examples
