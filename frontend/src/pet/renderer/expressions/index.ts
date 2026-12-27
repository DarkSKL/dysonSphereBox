import type { PetState } from '../catalog'
import type { Expression } from './context'
import { emotion } from './emotion'
import { daily } from './daily'
import { sleep } from './sleep'
import { working } from './working'
import { special } from './special'

import { mischief } from './mischief'
import { affection } from './affection'
import { feedback } from './feedback'
import { dyson } from './dyson'
// =============== 表情实现注册 ===============
// 说明：完整映射让新增状态遗漏姿态实现时直接触发类型错误，不用默认表情掩盖缺失。
export const expressions: Record<PetState, Expression> = {
  ...emotion,
  ...daily,
  ...sleep,
  ...working,
  ...special,
  ...dyson,
  ...feedback,
  ...affection,
  ...mischief,
}
