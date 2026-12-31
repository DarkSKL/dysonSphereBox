// =============== 宠物显示档位 ===============
// 球径与轮盘直径使用 CSS 像素。菜单、卡片和工具尺寸记忆均以大档为基准，切档时只做一次投影。
export type PetSize = 'small' | 'medium' | 'large'

export const petSizes = [
  { value: 'small', label: '小', ball: 48, ring: 204, scale: 204 / 276 },
  { value: 'medium', label: '中', ball: 64, ring: 236, scale: 236 / 276 },
  { value: 'large', label: '大', ball: 88, ring: 276, scale: 1 },
] as const

// 仅接受已登记的档位，宿主或本地偏好缺失时由显示端使用中档。
export function isPetSize(value: unknown): value is PetSize {
  return petSizes.some(size => size.value === value)
}
