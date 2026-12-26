import type {BaseNodeStyleProps, NodeData} from '@antv/g6'

// 职责：约束分析图表交给 G6 的图形与数据；使用：渲染适配器和图表组件；边界：不承载后端统计或改变统计口径。
export interface AnalysisNodeStyle extends BaseNodeStyleProps, Record<string, unknown> {
  chartShape: 'path' | 'text' | 'image'
  chartWidth?: number
  chartHeight?: number
  chartPath?: string
  chartText?: string
  chartImage?: string
  chartFont?: string
  chartFontSize?: number
  chartFontWeight?: number
  chartAlign?: 'left' | 'center' | 'right'
  chartDashed?: boolean
}
export interface AnalysisChartNode extends NodeData {
  style: AnalysisNodeStyle
  data?: {tooltip?: string}
}
export type AnalysisSceneBuilder = (width: number, height: number) => AnalysisChartNode[]
