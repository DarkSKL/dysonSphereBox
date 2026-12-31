import type { CapturedOrb } from './host'

// =============== 穿透模式静态球 ===============
// 只从已绘制的本页画布取样。宿主提供物理像素宽高，球的圆形按钮限定裁切范围和放置位置。
// 画布未就绪、像素无效或浏览器拒绝读取时返回空值，重试和超时由原生宿主负责。
export function captureOrb(
  source: HTMLCanvasElement, orb: HTMLButtonElement, width: number, height: number,
): CapturedOrb | null {
  const doc = source.ownerDocument
  const viewport = doc.documentElement
  if (doc.hidden || !orb.inert || !source.isConnected || !orb.isConnected || !source.width || !source.height) return null
  if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width <= 0 || height <= 0 ||
    !viewport.clientWidth || !viewport.clientHeight) return null

  const canvasRect = source.getBoundingClientRect()
  const box = orb.getBoundingClientRect()
  const sx = width / viewport.clientWidth
  const sy = height / viewport.clientHeight
  const x = Math.round(box.left * sx)
  const y = Math.round(box.top * sy)
  const w = Math.round(box.width * sx)
  const h = Math.round(box.height * sy)
  if (!canvasRect.width || !canvasRect.height || !(w > 0 && h > 0 && w <= 1024 && h <= 1024) ||
    x < 0 || y < 0 || x + w > width || y + h > height) return null

  try {
    const image = doc.createElement('canvas')
    image.width = w
    image.height = h
    const ctx = image.getContext('2d')
    if (!ctx) return null
    ctx.beginPath()
    ctx.ellipse(w / 2, h / 2, w / 2, h / 2, 0, 0, Math.PI * 2)
    ctx.clip()
    ctx.filter = getComputedStyle(source).filter
    ctx.drawImage(source, (canvasRect.left - box.left) * sx, (canvasRect.top - box.top) * sy,
      canvasRect.width * sx, canvasRect.height * sy)
    if (!ctx.getImageData(w >> 1, h >> 1, 1, 1).data[3]) return null
    const png = image.toDataURL('image/png')
    return png.startsWith('data:image/png;base64,') ? { x, y, png } : null
  } catch {
    return null
  }
}
