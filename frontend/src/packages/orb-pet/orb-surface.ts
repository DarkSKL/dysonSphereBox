import { petPalettes, type PetTheme, type Tone } from './palette'

export const TAU = Math.PI * 2
export const clamp = (x: number) => Math.max(0, Math.min(1, x))
export const mix = (a: number, b: number, t: number) => a + (b - a) * t
export function ease(a: number, b: number, x: number) {
  const u = clamp((x - a) / (b - a))
  return u * u * (3 - 2 * u)
}

// =============== 球面环境光 ===============
// 说明：只在首次使用该主题和分辨率时烘焙球壳。光源固定在场景中，点阵随视线和动作转动。
const materials = new Map<string, HTMLCanvasElement>()
function shellMaterial(size: number, theme: PetTheme): HTMLCanvasElement {
  const n = size <= 128 ? 128 : size <= 256 ? 256 : size <= 512 ? 512 : 896
  const cacheKey = theme + ':' + n
  const known = materials.get(cacheKey)
  if (known) return known
  const { base, sky, key, rim, bounce } = petPalettes[theme]
  const rimStrength = theme === 'dark' ? .4 : .14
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
      const specular = .12 * clamp(.82 * facing + .57 * z) ** 13
      const edge = rimStrength * (1 - z) ** 1.8 * (.64 + .29 * facing + .22 * facing ** 2)
      const under = .065 * clamp(.45 * x + .865 * y + .22 * z) ** 14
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

type Ring = { y: number, r: number }

// =============== 点阵投影 ===============
// 说明：经纬度以弧度传入，画布变换处理滚转，仅投影朝向观察者的点阵。
export class Surface {
  readonly ctx: CanvasRenderingContext2D
  palette = petPalettes.light
  radius = 0
  small = false
  pitch = .032
  private shell?: HTMLCanvasElement
  private rings: Ring[] = []
  private longitudeX = new Float32Array(0)
  private longitudeZ = new Float32Array(0)
  private yaw = 0
  private sinPitch = 0
  private cosPitch = 1
  private halos = new Map<Tone, HTMLCanvasElement>()

  constructor(canvas: HTMLCanvasElement) {
    const context = canvas.getContext('2d', { alpha: true })
    if (!context) throw new Error('Canvas 2D is unavailable')
    this.ctx = context
  }

  begin(theme: PetTheme, lift: number, yaw: number, tilt: number, roll: number, light: number) {
    const c = this.ctx
    const { width, height } = c.canvas
    const r = Math.min(width, height) * .4
    const palette = petPalettes[theme]
    if (this.palette !== palette) {
      this.palette = palette
      this.halos.clear()
      this.shell = undefined
    }
    if (!this.shell || r !== this.radius) {
      this.shell = shellMaterial(2 * r, theme)
    }
    if (r !== this.radius) {
      this.radius = r
      // 快捷栏球径只有 38～45 个 CSS 像素，高分屏也无需逐帧投影数千个背板暗点。
      const cssRadius = r / (c.canvas.ownerDocument.defaultView?.devicePixelRatio || 1)
      this.small = r < 80 || cssRadius < 50
      if (!this.small) this.prepareGrid()
    }
    this.yaw = yaw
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
      c.fillStyle = this.palette.dim
      c.globalAlpha = 1 - light
      c.fillRect(-1, -1, 2, 2)
    }
    c.rotate(roll)
    if (!this.small) this.texture(light)
    c.globalCompositeOperation = 'screen'
    c.globalAlpha = 1
  }

  end() {
    this.ctx.restore()
  }

  private prepareGrid(): void {
    const columns = this.radius < 105 ? 168 : 204
    this.pitch = TAU / columns
    this.longitudeX = new Float32Array(columns)
    this.longitudeZ = new Float32Array(columns)
    this.rings = []
    for (let i = 0; i < Math.PI / (2 * this.pitch); i++) {
      const rowRadius = Math.cos(i * this.pitch)
      const y = Math.sin(i * this.pitch)
      this.rings.push({ y, r: rowRadius })
      if (i) this.rings.push({ y: -y, r: rowRadius })
    }
  }

  private texture(light: number) {
    const c = this.ctx
    const step = this.pitch
    const dot = step * .29
    const offset = ((this.yaw % step) + step) % step - Math.PI
    for (let k = 0; k < this.longitudeX.length; k++) {
      this.longitudeX[k] = Math.sin(offset + k * step)
      this.longitudeZ[k] = Math.cos(offset + k * step)
    }
    c.beginPath()
    for (const row of this.rings) {
      // 俯仰会露出极区，按可见半球计算每行的起止经度。
      const horizon = (.09 + row.y * this.sinPitch) / (row.r * this.cosPitch)
      if (horizon >= 1) continue
      const half = Math.acos(Math.max(-1, horizon))
      const first = Math.max(0, Math.ceil((-half - offset) / step))
      const end = Math.min(this.longitudeX.length, Math.ceil((half - offset) / step))
      for (let k = first; k < end; k++) {
        const z0 = row.r * this.longitudeZ[k]
        const z = z0 * this.cosPitch - row.y * this.sinPitch
        const x = row.r * this.longitudeX[k]
        const y = row.y * this.cosPitch + z0 * this.sinPitch
        const size = dot * Math.sqrt(row.r * z * ease(.09, .44, z))
        c.moveTo(x + size, y)
        c.arc(x, y, size, 0, TAU)
      }
    }
    c.fillStyle = this.palette.lattice
    c.globalAlpha = .105 * light * ease(48, 104, this.radius)
    c.fill()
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
        g.addColorStop(p, this.palette.inks[tone][2] + a)
      ctx.fillStyle = g
      ctx.fillRect(0, 0, 128, 128)
      this.halos.set(tone, sprite)
    }
    const c = this.ctx
    c.save()
    c.globalAlpha = clamp(strength * this.palette.bloom * ease(0, .42, depth))
    c.transform(z, -x * this.sinPitch, -x * y, r * this.cosPitch - y * z * this.sinPitch,
      x * r, y * this.cosPitch + z * r * this.sinPitch)
    c.drawImage(sprite, -width, -height, 2 * width, 2 * height)
    c.restore()
  }
}
