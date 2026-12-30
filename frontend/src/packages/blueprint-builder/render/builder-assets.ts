import {
  algorithmVizMaskUrls,
  algorithmVizModelUrls,
  algorithmVizTranscoderUrls,
} from '../../../pages/services/dysonSphere/algorithm-viz-assets'
import standby from '../../../data/models/energy-exchanger-1.glb?url'
import discharge from '../../../data/models/energy-exchanger-2.glb?url'

// =============== 桌面端共用模型 ===============
// 独立预览构建以同一接口注入压缩后的 62 个模型。盒子直接使用现有 GLB 和涂装表，按需获取材质所需的遮罩。
export const modelUrls = {
  ...algorithmVizModelUrls,
  'energy-exchanger-1': standby,
  'energy-exchanger-2': discharge,
}
export const maskUrls = Object.fromEntries(
  Object.entries(algorithmVizMaskUrls).filter(([id]) => !id.startsWith('light-')),
)
export const transcoder = algorithmVizTranscoderUrls
