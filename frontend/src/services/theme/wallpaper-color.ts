import type {Surface} from './types'
import {inject, type CSSProperties, type InjectionKey} from 'vue'

// =============== 整窗背景上的文字颜色 ===============
// 根据相对亮度选择对比度较高的黑或白。显式设定的前景色只用于推导反色阴影。
function luminance(red: number, green: number, blue: number) {
  function linear(value: number) {
    const v = value / 255
    return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4
  }
  return .2126 * linear(red) + .7152 * linear(green) + .0722 * linear(blue)
}
export function contrastingColor(ink: string) {
  const hex = ink.length === 4 ? ink.slice(1).split('').map(c => c+c).join('') : ink.slice(1)
  const part = (index: number) => parseInt(hex.slice(index,index+2),16)
  return luminance(part(0),part(2),part(4)) > .179 ? '#000000' : '#FFFFFF'
}

// 主窗与预览各自采样，避免外层壁纸影响嵌套预览。亮壁纸采用日间球壳，防止夜间叠加发光过曝。
export type WallpaperTone = 'light' | 'dark'
export const wallpaperToneKey: InjectionKey<() => WallpaperTone | undefined> = Symbol('wallpaper-tone')
export const useWallpaperTone = () => inject(wallpaperToneKey, () => undefined)
export function wallpaperTone(ink?: string): WallpaperTone | undefined {
  if (!ink) return
  return contrastingColor(ink) === '#000000' ? 'dark' : 'light'
}

// 把自动配色限制在透明的导航与无独立底色的首页，其他模块仍沿用日夜模式。
export function wallpaperText(ink?: string): CSSProperties | undefined {
  if (ink) return {'--wallpaper-ink':ink,'--wallpaper-edge':contrastingColor(ink)}
}

// 仅对当前已解码的本地素材做小尺寸采样，不额外请求文件，不对视频逐帧读取。
// 将两层背景、遮罩和亮度近似合成后，看靠近窗口边缘的区域。不能读取像素时仍允许正常显示壁纸。
export function wallpaperColor(host: HTMLElement, theme: Surface, page?: Surface): string | undefined {
  const layers = host.querySelectorAll<HTMLElement>('[data-wallpaper]')
  if (!layers.length) return
  try {
    const canvas = document.createElement('canvas')
    const w = canvas.width = 32, h = canvas.height = 20
    const ctx = canvas.getContext('2d',{willReadFrequently:true})
    if (!ctx) return
    ctx.fillStyle = getComputedStyle(host).getPropertyValue('--ds-bg-app').trim()
    ctx.fillRect(0,0,w,h)
    layers.forEach(layer => {
      const surface = layer.dataset.wallpaper === 'page' ? page : theme
      const style = surface?.style, spec = surface?.background
      const alpha = style?.backgroundOpacity ?? 1
      ctx.globalAlpha = alpha
      if (style?.backgroundColor || style?.gradientTo) {
        const fill = ctx.createLinearGradient(0,0,w,h)
        fill.addColorStop(0,style.backgroundColor ?? 'transparent')
        fill.addColorStop(1,style.gradientTo ?? style.backgroundColor ?? 'transparent')
        ctx.fillStyle = fill
        ctx.fillRect(0,0,w,h)
      }
      const media = layer.querySelector<HTMLImageElement | HTMLVideoElement>('img, video')
      if (media && (media instanceof HTMLImageElement ? media.naturalWidth : media.readyState >= 2)) {
        ctx.globalAlpha = alpha * (spec?.opacity ?? 1)
        ctx.filter = `brightness(${spec?.brightness ?? 1})`
        ctx.drawImage(media,0,0,w,h)
        ctx.filter = 'none'
      }
      if (spec?.overlay) {
        ctx.globalAlpha = alpha
        ctx.fillStyle = spec.overlay
        ctx.fillRect(0,0,w,h)
      }
    })
    const data = ctx.getImageData(0,0,w,h).data
    let dark = 0, total = 0
    for (let y=0; y<h; y++) for (let x=0; x<w; x++) {
      if (y>=4 && y<h-2 && x>=5 && x<w-5) continue
      const index = (y*w+x)*4
      const weight = y<3 ? 3 : 1
      if (luminance(data[index],data[index+1],data[index+2]) < .179) dark += weight
      total += weight
    }
    return dark*2 >= total ? '#FFFFFF' : '#19191C'
  } catch { return undefined }
}
