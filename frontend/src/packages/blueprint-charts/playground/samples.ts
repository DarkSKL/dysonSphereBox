import matrixUrl from './fixtures/matrix.txt?url'
import buildingsUrl from './fixtures/vanilla-buildings.txt?url'
import areasUrl from './fixtures/areas.txt?url'
import emptyUrl from './fixtures/empty.txt?url'

// 旧测试页的 ?file= 链接仍可直接打开相应编码。示例和用户粘贴共用同一个公开分析入口。
export const samples = [
  {key: 'matrix', name: '宇宙矩阵', url: matrixUrl},
  {key: 'all', name: '全建筑与朝向', url: buildingsUrl},
  {key: 'areas', name: '跨区传送带', url: areasUrl},
  ...[0, 37, 90, 180, 270].map(angle => ({
    key: `angle${angle}`, name: `精炼厂 · ${angle}°`,
    url: new URL(`./fixtures/angle${angle}.txt`, import.meta.url).href,
  })),
  {key: 'empty', name: '空蓝图', url: emptyUrl},
]
