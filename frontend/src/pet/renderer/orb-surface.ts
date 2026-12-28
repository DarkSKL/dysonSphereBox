import { orbPalettes, type PetTheme, type Tone } from './palette'

export const TAU = Math.PI * 2
export const clamp = (x: number) => Math.max(0, Math.min(1, x))
export const mix = (a: number, b: number, t: number) => a + (b - a) * t
export function ease(a: number, b: number, x: number) {
  const u = clamp((x - a) / (b - a))
  return u * u * (3 - 2 * u)
}

// =============== 球面环境光 ===============
// 说明：只在首次使用该主题和分辨率时烘焙球壳。光源固定在场景中，眼睛随视线和动作转动。
const materials = new Map<string, HTMLCanvasElement>()
function shellMaterial(size: number, theme: PetTheme): HTMLCanvasElement {
  const n = size <= 128 ? 128 : size <= 256 ? 256 : size <= 512 ? 512 : 896
  const cacheKey = theme + ':' + n
  const known = materials.get(cacheKey)
  if (known) return known
  const { base, sky, key, rim, bounce } = orbPalettes[theme]
  const rimStrength = theme === 'dark' ? .5 : .29
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = n
  const ctx = canvas.getContext('2d')!
  const pixels = ctx.createImageData(n, n)
  const data = pixels.data
  for (let row = 0; row < n; row++) {
    const y = (2 * row + 1) / n - 1
    for (let col = 0; col < n; col++) {
      const x = (2 * col + 1) / n - 1
      const r2 = x * x + y * y
      if (r2 > 1.038) continue
      const z = Math.sqrt(Math.max(0, 1 - r2))
      // 用球面法线计算左上方的柔光。控制高光和边缘反射，让眼睛始终是视觉焦点。
      const facing = -.52 * x - .854 * y
      const ambient = clamp(.37 + .57 * facing) ** 2
      const v = .854 * x - .52 * y
      const strip = (facing - .905 + .39 * v * v) / .018
      const specular = .085 * clamp(.82 * facing + .57 * z) ** 19
        + .42 * Math.exp(-strip * strip - (v / .31) ** 4)
      const edge = rimStrength * (1 - z) ** 2.35 * (.64 + .29 * facing + .22 * facing ** 2)
      const under = .11 * clamp(.45 * x + .865 * y + .22 * z) ** 14
      const i = 4 * (row * n + col)
      for (let channel = 0; channel < 3; channel++) {
        data[i + channel] = base[channel] + sky[channel] * ambient + key[channel] * specular
          + rim[channel] * edge + bounce[channel] * under
      }
      data[i + 3] = 255
    }
  }
  ctx.putImageData(pixels, 0, 0)
  materials.set(cacheKey, canvas)
  return canvas
}

// =============== 仪表镜片 ===============
// 说明：黑色球壳与镜片反光分别烘焙，按分辨率复用。反光固定在屏幕坐标系，眼睛在镜片下转动。
type InstrumentGlass = { shell: HTMLCanvasElement, lens: HTMLCanvasElement }
const instrumentMaterials = new Map<string, InstrumentGlass>()
function instrumentGlass(size: number, theme: PetTheme): InstrumentGlass {
  const n = size <= 256 ? 256 : size <= 512 ? 512 : 896
  const key = theme + ':' + n
  const known = instrumentMaterials.get(key)
  if (known) return known

  const dark = theme === 'dark'
  const shell = document.createElement('canvas')
  const lens = document.createElement('canvas')
  shell.width = shell.height = lens.width = lens.height = n
  const body = shell.getContext('2d')!
  const coat = lens.getContext('2d')!
  const bodyPixels = body.createImageData(n, n)
  const coatPixels = coat.createImageData(n, n)
  for (let row = 0; row < n; row++) {
    const y = (2 * row + 1) / n - 1
    for (let col = 0; col < n; col++) {
      const x = (2 * col + 1) / n - 1
      const r2 = x * x + y * y
      if (r2 > 1.032) continue
      const z = Math.sqrt(Math.max(0, 1 - r2))
      // 对角坐标沿球面弯折光带，边缘和底部保留较弱的反射。
      const u = .6 * x + .8 * y
      const v = .8 * x - .6 * y
      const top = clamp(-u)
      const underside = clamp(y)
      const ambient = 4 + 19 * clamp(.35 - .6 * u) ** 2
        + (1 - z) ** 3 * (4 + 18 * top + 11 * underside)
      const color = 4 * (row * n + col)
      bodyPixels.data[color] = ambient * .85
      bodyPixels.data[color + 1] = ambient
      bodyPixels.data[color + 2] = ambient * (dark ? 1.29 : 1.12) + 3
      bodyPixels.data[color + 3] = 255

      const rim = Math.exp(-(((z - .145) / .097) ** 2)) * ((dark ? .15 : .075) + .46 * top ** 3 + .073 * underside)
      const strip = .51 * Math.exp(-(((u + .908 - .40 * v * v) / .017) ** 2) - (v / .34) ** 4)
      const reflection = .059 * Math.exp(-(((u + .79 - .30 * v * v) / .067) ** 2) - ((v + .02) / .29) ** 2)
      const bounce = .08 * underside ** 3 * Math.exp(-(((z - .29) / .17) ** 2))
      coatPixels.data[color] = 159
      coatPixels.data[color + 1] = 193
      coatPixels.data[color + 2] = 233
      coatPixels.data[color + 3] = 255 * clamp(rim + strip + reflection + bounce)
    }
  }
  body.putImageData(bodyPixels, 0, 0)
  coat.putImageData(coatPixels, 0, 0)
  const material = { shell, lens }
  instrumentMaterials.set(key, material)
  return material
}

// =============== 球面投影 ===============
// 说明：经纬度以弧度传入，画布变换处理滚转，只绘制朝向观察者的半球。
export class Surface {
  readonly ctx: CanvasRenderingContext2D
  palette = orbPalettes.light
  radius = 0
  cssRadius = 0
  small = false
  private patch?: { ctx: CanvasRenderingContext2D, pixels: ImageData }
  private shell?: HTMLCanvasElement
  private lens?: HTMLCanvasElement
  private roll = 0
  private yaw = 0
  private sinPitch = 0
  private cosPitch = 1
  private halos = new Map<Tone, HTMLCanvasElement>()

  constructor(canvas: HTMLCanvasElement, readonly instrument = false) {
    const context = canvas.getContext('2d', { alpha: true })
    if (!context) throw new Error('Canvas 2D is unavailable')
    this.ctx = context
  }

  begin(theme: PetTheme, lift: number, yaw: number, tilt: number, roll: number, light: number, backingScale: number) {
    const c = this.ctx
    const { width, height } = c.canvas
    const r = Math.min(width, height) * .4
    const resized = r !== this.radius
    if (r * 2 < this.radius) this.patch = undefined
    this.radius = r
    this.cssRadius = r / backingScale
    this.small = this.cssRadius < 50
    const palette = orbPalettes[theme]
    if (this.palette !== palette) {
      this.palette = palette
      this.halos.clear()
      this.shell = undefined
    }
    if (!this.shell || resized) {
      if (this.instrument) {
        const material = instrumentGlass(2 * r, theme)
        this.shell = material.shell
        this.lens = material.lens
      } else {
        this.shell = shellMaterial(2 * r, theme)
      }
    }
    this.yaw = yaw
    this.roll = roll
    this.sinPitch = Math.sin(tilt)
    this.cosPitch = Math.cos(tilt)
    c.save()
    c.resetTransform()
    c.clearRect(0, 0, width, height)
    c.setTransform(r, 0, 0, r, width * .5, height * .5 - lift * r)
    c.beginPath()
    c.arc(0, 0, 1, 0, TAU)
    c.clip()
    c.drawImage(this.shell, -1, -1, 2, 2)
    if (light < 1) {
      c.fillStyle = this.instrument ? '#03050b' : this.palette.dim
      c.globalAlpha = 1 - light
      c.fillRect(-1, -1, 2, 2)
    }
    c.rotate(roll)
    c.globalCompositeOperation = this.instrument ? 'lighter' : 'screen'
    c.globalAlpha = 1
  }

  /** 球缘装饰与镜片共用固定的屏幕方向。 */
  unroll() {
    this.ctx.rotate(-this.roll)
  }

  /** 在屏幕上方叠加镜片高光。 */
  reflect(light: number): void {
    if (!this.lens) return
    const c = this.ctx
    c.save()
    this.unroll()
    c.globalCompositeOperation = 'screen'
    c.globalAlpha = .55 + .45 * light
    c.drawImage(this.lens, -1, -1, 2, 2)
    c.restore()
  }

  end() {
    this.ctx.restore()
  }

  // =============== 连续发光面 ===============
  // 说明：仅在眼睛覆盖的小块内反算经纬度。沿用球壳滚转和可见半球，避免点阵孔隙及背面穿透。
  screen(lon: number, lat: number, w: number, h: number,
         paint: (x: number, y: number, pixel: number, rgba: Uint8ClampedArray, offset: number) => void) {
    const a = lon + this.yaw
    const sin = this.sinPitch, cos = this.cosPitch
    const z = Math.cos(a) * Math.cos(lat)
    if (z * cos - Math.sin(lat) * sin < -w - h) return
    const cx = Math.sin(a) * Math.cos(lat), cy = Math.sin(lat) * cos + z * sin
    const dx = w + h * (Math.abs(Math.sin(lat)) + h * .5)
    const dy = h + Math.abs(sin) * w
    // 小球超采样，预览限制最高采样密度。左右眼共用一次分配的像素缓冲。
    const r = Math.ceil(Math.max(48, Math.min(180, this.radius * 1.15)))
    const left = Math.max(-r, Math.floor((cx - dx) * r) - 2)
    const top = Math.max(-r, Math.floor((cy - dy) * r) - 2)
    const width = Math.min(r, Math.ceil((cx + dx) * r) + 2) - left
    const height = Math.min(r, Math.ceil((cy + dy) * r) + 2) - top
    if (width <= 0 || height <= 0) return
    // 缩放滤波会读取源矩形外的像素。四周留透明边，宽高分别扩容，每眼清空整个旧缓冲。
    const border = 4
    const sw = width + border * 2, sh = height + border * 2
    if (!this.patch || this.patch.pixels.width < sw || this.patch.pixels.height < sh) {
      const old = this.patch?.pixels
      const canvas = document.createElement('canvas')
      canvas.width = Math.max(old?.width ?? 0, Math.ceil(sw / 16) * 16)
      canvas.height = Math.max(old?.height ?? 0, Math.ceil(sh / 16) * 16)
      const ctx = canvas.getContext('2d')!
      this.patch = { ctx, pixels: ctx.createImageData(canvas.width, canvas.height) }
    }
    const { ctx, pixels } = this.patch
    const data = pixels.data
    data.fill(0)
    const angle = Math.atan2(Math.sin(a), Math.cos(a))
    for (let j = 0; j < height; j++) {
      const y = (top + j + .5) / r
      let i = ((j + border) * pixels.width + border) * 4
      for (let col = 0; col < width; col++, i += 4) {
        const x = (left + col + .5) / r
        const depth = 1 - x * x - y * y
        if (depth <= 0) continue
        const front = Math.sqrt(depth)
        const u = Math.atan2(x, front * cos + y * sin) - angle
        if (Math.abs(u) > w) continue
        const v = Math.asin(y * cos - front * sin) - lat
        if (Math.abs(v) <= h) paint(u, v, 1 / r, data, i)
      }
    }
    ctx.putImageData(pixels, 0, 0)
    this.ctx.globalAlpha = 1
    this.ctx.imageSmoothingEnabled = true
    this.ctx.imageSmoothingQuality = this.small ? 'high' : 'low'
    this.ctx.drawImage(ctx.canvas, 0, 0, sw, sh, (left - border) / r, (top - border) / r, sw / r, sh / r)
  }

  // 朝球缘逐渐压扁发光点，短轴始终沿投影半径方向。
  led(lon: number, lat: number, size: number) {
    if (size <= .0001 || Math.abs(lat) >= Math.PI / 2) return
    const a = lon + this.yaw
    const cos = Math.cos(lat)
    const z0 = cos * Math.cos(a)
    const y0 = Math.sin(lat)
    const z = z0 * this.cosPitch - y0 * this.sinPitch
    if (z <= 0) return
    const x = cos * Math.sin(a)
    const y = y0 * this.cosPitch + z0 * this.sinPitch
    const c = this.ctx
    if (z > .96) {
      c.moveTo(x + size, y)
      c.arc(x, y, size, 0, TAU)
    } else {
      const angle = Math.atan2(y, x)
      const rx = size * z
      c.moveTo(x + rx * Math.cos(angle), y + rx * Math.sin(angle))
      c.ellipse(x, y, rx, size, angle, 0, TAU)
    }
  }

  fill(color: string, opacity = 1) {
    const c = this.ctx
    c.fillStyle = color
    c.globalAlpha = clamp(opacity)
    c.fill()
  }

  dot(x: number, y: number, size: number, color: string, alpha = 1) {
    if (alpha <= .005) return
    this.ctx.beginPath()
    this.led(x, y, size)
    this.fill(color, alpha)
  }

  // 两种尺寸共用暖金色发光层，仪表只改变镜片材质。
  ink(tone: Tone) {
    return this.palette.inks[tone]
  }

  // 用光斑中心的两条切向量变换光晕，保证它随球面转动。
  glow(lon: number, lat: number, width: number, height: number, tone: Tone, strength: number) {
    const a = this.yaw + lon
    const x = Math.sin(a), z = Math.cos(a)
    const y = Math.sin(lat), r = Math.cos(lat)
    const depth = r * z * this.cosPitch - y * this.sinPitch
    if (depth <= 0 || strength < .002) return
    let sprite = this.halos.get(tone)
    if (!sprite) {
      sprite = document.createElement('canvas')
      sprite.width = sprite.height = 128
      const ctx = sprite.getContext('2d')!
      const g = ctx.createRadialGradient(64, 64, 0, 64, 64, 64)
      for (const [p, a] of [[0, 'ff'], [.23, 'a4'], [.48, '3b'], [.72, '0e'], [1, '00']] as const)
        g.addColorStop(p, this.ink(tone)[2] + a)
      ctx.fillStyle = g
      ctx.fillRect(0, 0, 128, 128)
      this.halos.set(tone, sprite)
    }
    const c = this.ctx
    c.save()
    const bloom = this.palette.bloom
    c.globalAlpha = clamp(strength * bloom * ease(0, .42, depth))
    c.transform(r * z, -r * x * this.sinPitch, -x * y, r * this.cosPitch - y * z * this.sinPitch,
      x * r, y * this.cosPitch + z * r * this.sinPitch)
    c.drawImage(sprite, -width, -height, 2 * width, 2 * height)
    c.restore()
  }
}
