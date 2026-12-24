import {petPalettes, type PetTheme} from '../../../packages/orb-pet'

// =============== 点阵字模 ===============
// 说明：按行用五位二进制描述一个数字。以圆点复用宠物眼睛的材质，字模只在换肤时绘制。
const digits = [
  [14, 17, 19, 21, 25, 17, 14], [4, 12, 4, 4, 4, 4, 14],
  [14, 17, 1, 2, 4, 8, 31], [30, 1, 1, 14, 1, 1, 30],
  [2, 6, 10, 18, 31, 2, 2], [31, 16, 16, 30, 1, 1, 30],
  [6, 8, 16, 30, 17, 17, 14], [31, 1, 2, 4, 8, 8, 8],
  [14, 17, 17, 14, 17, 17, 14], [14, 17, 17, 15, 1, 2, 12],
]
const cell = 48
const dotRadius = 2.25

export function digitAtlas(theme: PetTheme) {
  const atlas = document.createElement('canvas')
  atlas.width = (digits.length + 1) * cell
  atlas.height = cell * 3
  const ctx = atlas.getContext('2d')
  if (!ctx) return
  const palette = petPalettes[theme]
  const [ink, core, glow] = palette.inks.primary
  const colors = theme === 'dark' ? [glow, ink, core] : [palette.dim, palette.dim, glow]
  colors.forEach((color, index) => {
    ctx.fillStyle = color
    ctx.shadowColor = glow
    ctx.shadowBlur = theme === 'dark' ? [0, 2, 6][index] : 0
    digits.forEach((rows, digit) => {
      ctx.beginPath()
      rows.forEach((row, y) => {
        for (let x = 0; x < 5; x++) {
          if (!(row & (16 >> x))) continue
          const cx = cell * digit + 24 + (x - 2) * 5
          const cy = cell * index + 24 + (y - 3) * 5
          ctx.moveTo(cx + dotRadius, cy)
          ctx.arc(cx, cy, dotRadius, 0, Math.PI * 2)
        }
      })
      ctx.fill()
    })
  })
  // 最近的几列才有微弱的纵向余光，复用最后一格，避免在逐帧绘制时模糊整张画布。
  if (theme === 'dark') {
    ctx.shadowBlur = 0
    const x = digits.length * cell
    const light = ctx.createRadialGradient(x + 24, 24, 0, x + 24, 24, 24)
    light.addColorStop(0, glow)
    light.addColorStop(1, 'transparent')
    ctx.fillStyle = light
    ctx.fillRect(x, 0, cell, cell)
  }
  return atlas
}

// =============== 数字雨 ===============
// 说明：每一列拥有独立的长度、间距和相位。远景更小更慢，明亮的前端经过后只留下渐隐的尾迹。
function noise(n: number) {
  n = Math.imul(n ^ (n >>> 16), 0x21f0aaad)
  n = Math.imul(n ^ (n >>> 15), 0x735a2d97)
  return ((n ^ (n >>> 15)) >>> 0) / 4294967296
}

export interface RainScene {
  width: number
  height: number
  x: number
  y: number
  radius: number
  theme: PetTheme
  time: number
  pulse: number
  energy: number
  lift: number
}

export function paintRain(ctx: CanvasRenderingContext2D, atlas: HTMLCanvasElement, scene: RainScene) {
  const {width, height, radius, energy, pulse, time, theme} = scene
  const dark = theme === 'dark'
  const centerY = scene.y - scene.lift * radius
  const density = Math.min(1.3, Math.max(.92, width / 1160))
  const pitch = 13 * density
  ctx.clearRect(0, 0, width, height)
  for (let column = 0; column < width / pitch; column++) {
    const seed = 53 + column * 113
    const depth = noise(seed + 1)
    const x = (column + .41 + noise(seed) * .18) * pitch
    const size = (11 + 7.5 * depth) * density
    const step = size * .98
    const count = 8 + Math.floor(noise(seed + 3) * 17)
    const span = height / step + count + noise(seed + 4) * 9
    const progress = time * (3.3 + depth * 3.5 + noise(seed + 5) * 2) + noise(seed + 6) * span
    const head = progress % span
    const strength = (.24 + .76 * depth) * (dark ? .7 : .42) * (.48 + energy * .52)
    const dx = (x - scene.x) / radius
    // 发送演示消息时，一束短暂的高光依次经过各列，不改变宠物的睡眠状态。
    const wave = Math.max(0, 1 - Math.abs(x / width - pulse) * 6)
    for (let row = 0; row < count; row++) {
      const y = (head - row) * step
      if (y < -size) break
      if (y > height + size) continue
      const dy = (y - centerY) / radius
      const clearance = Math.min(1, Math.max(0, (dx * dx + dy * dy - 1.12) / 2.6))
      const id = seed + row * 71 + Math.floor(progress / span) * 389
      const brightness = noise(id + 7)
      const alpha = strength * clearance * (1 - row / count) ** 1.65 * (.52 + brightness * .7)
      if (alpha < .012) continue
      const tip = row === 0 && (dark || depth > .74)
      const tone = tip ? 2 : row < count * .54 ? 1 : 0
      const code = noise(id + Math.floor(time * (row < 2 ? 6 : 1.25) + brightness))
      const digit = Math.floor(code * digits.length)
      if (tip && dark && depth > .67) {
        ctx.globalAlpha = alpha * .24
        ctx.drawImage(atlas, digits.length * cell, 0, cell, cell, x - size, y - size * 3.6, size * 2, size * 5)
      }
      ctx.globalAlpha = Math.min(.86, alpha * (tip ? 1.48 : 1) * (1 + wave * 1.8))
      ctx.drawImage(atlas, digit * cell, tone * cell, cell, cell, x - size / 2, y - size / 2, size, size)
    }
  }
  ctx.globalAlpha = 1
}
