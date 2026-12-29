import type {Frame, Layer, Theme, ThemePage} from './types'

// =============== 独立戴森球 ===============
// 独立图层的选框中心就是球心。横向和纵向分别随父层变化，渲染器按选框长宽比取景，球本身不会拉伸。
const percent = (n: number) => Math.round(n * 10000) / 100
const fit = (n: number, extent: number) => Math.min(1 - extent / 2, Math.max(extent / 2, n))

export function initialSphereX(layers: Layer[] = []) {
  return layers.some(n => !n.hidden && n.type === 'game.control.results') ? .77 : .5
}

export function sphereFrame(x = .5, y = .5, width = .44, height = .8): Frame {
  return {position: 'absolute', unit: '%', width: percent(width), height: percent(height),
    x: percent(fit(x, width) - width / 2), y: percent(fit(y, height) - height / 2)}
}

// 早期设计器把移到主控上方的大球体留在第二行。它仍占整行高度，缩小窗口时还会撑出滚动条。
// 只识别这一种两行叠放。按原设计稿和旧首页的 64% 焦点还原球心，并保留主控对话区的相对中心。
// 仅处理刚解析的内存副本。普通排列、已有锚点、等比页面和用户的文件、历史版本不随打开而改写。
function recoverOverlay(page: ThemePage) {
  const layout = page.layout
  if (page.adapt === 'scale' || layout?.type !== 'column' || layout.wrap || (layout.align && layout.align !== 'stretch')) return
  const rows = page.children?.filter(n => !n.hidden && n.frame?.position !== 'absolute')
  if (rows?.length !== 2) return
  const [panel, scene] = rows
  if (panel.type !== 'game.control.results' || scene.type !== 'game.home.scene') return
  const box = scene.frame
  const width = page.width ?? 1280, height = page.height ?? 760
  const gap = layout.gap ?? 8
  if (!box?.width || !box.height || box.anchorX || box.anchorY || (box.y ?? 0) >= -gap ||
      (box.width <= width && box.height <= height) || panel.frame?.height != null || panel.frame?.grow === 0) return
  const rowHeight = Math.max(320, height - gap - box.height)
  const cx = ((box.x ?? 0) + box.width * .64) / width
  const cy = (rowHeight + gap + (box.y ?? 0) + box.height / 2) / height
  const w = Math.min(.48, box.width / width, Math.max(.3, 2 * Math.min(cx, 1 - cx)))
  const h = Math.min(.9, box.height / height, Math.max(.6, 2 * Math.min(cy, 1 - cy)))
  scene.frame = sphereFrame(cx, cy, w, h)
  if (panel.frame?.y) {
    // 主控在模块内部居中。尽量撑满可用高度，给窄窗换行留出空间，不让原来的像素偏移撑出第二条滚动轴。
    const center = fit((panel.frame.y + rowHeight / 2) / height, .7)
    const dx = Math.max(-.04, Math.min(.9, (panel.frame.x ?? 0) / width))
    const span = Math.min(1 - Math.max(0,dx), (panel.frame.width ?? width) / width)
    panel.frame = {position:'absolute', unit:'%', x:percent(dx), y:percent(Math.max(0,2 * center - 1)),
      width:percent(span), height:percent(2 * Math.min(center, 1 - center))}
  }
}

export function recoverSphereFrames(doc: Theme) {
  for (const page of doc.pages ?? []) recoverOverlay(page)
}
