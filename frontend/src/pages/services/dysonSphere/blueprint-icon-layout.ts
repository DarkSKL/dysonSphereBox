// =============== 蓝图图标布局 ===============
// 资源库与独立建造工作区共用槽位，贴图分别取自各自已有的本地资源。
export interface SlotGeometry {
  readonly left: number
  readonly top: number
  readonly size: number
  readonly zIndex?: number
}

// =============== 布局几何定义 ===============
// 说明：基于游戏 EIconLayout 规则定义各槽位在 44x44 徽章内的中心坐标（百分比）与尺寸（百分比）。
export const LAYOUT_SLOTS: Readonly<Record<number, readonly SlotGeometry[]>> = {
  10: [{left: 50, top: 50, size: 80}],
  11: [{left: 50, top: 50, size: 64}],
  20: [
    {left: 28, top: 50, size: 46},
    {left: 72, top: 50, size: 46},
  ],
  21: [
    {left: 31, top: 31, size: 46},
    {left: 69, top: 69, size: 46},
  ],
  22: [
    {left: 50, top: 28, size: 46},
    {left: 50, top: 72, size: 46},
  ],
  23: [
    {left: 42, top: 43, size: 62},
    {left: 76, top: 76, size: 38, zIndex: 2},
  ],
  24: [
    {left: 58, top: 43, size: 62},
    {left: 24, top: 76, size: 38, zIndex: 2},
  ],
  30: [
    {left: 50, top: 27, size: 44},
    {left: 27, top: 73, size: 44},
    {left: 73, top: 73, size: 44},
  ],
  31: [
    {left: 27, top: 27, size: 44},
    {left: 73, top: 27, size: 44},
    {left: 50, top: 73, size: 44},
  ],
  32: [
    {left: 50, top: 35, size: 56, zIndex: 2},
    {left: 26, top: 76, size: 38},
    {left: 74, top: 76, size: 38},
  ],
  33: [
    {left: 35, top: 50, size: 56, zIndex: 2},
    {left: 76, top: 28, size: 38},
    {left: 76, top: 72, size: 38},
  ],
  40: [
    {left: 27, top: 27, size: 43},
    {left: 73, top: 27, size: 43},
    {left: 27, top: 73, size: 43},
    {left: 73, top: 73, size: 43},
  ],
  50: [
    {left: 22, top: 22, size: 34},
    {left: 78, top: 22, size: 34},
    {left: 22, top: 78, size: 34},
    {left: 78, top: 78, size: 34},
    {left: 50, top: 50, size: 54, zIndex: 2},
  ],
  51: [
    {left: 27, top: 26, size: 40},
    {left: 73, top: 26, size: 40},
    {left: 20, top: 73, size: 36},
    {left: 50, top: 73, size: 36},
    {left: 80, top: 73, size: 36},
  ],
}
